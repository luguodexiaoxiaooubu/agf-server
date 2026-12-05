package combat

import (
	"server/pb"
)

// 本文件是 t10 / B1「技能入口裁决」的引擎侧支撑（只读查询 + 空包构造），
// 不改变任何战斗数值与状态机。

// SkillRequestOwner 报告 6017 上报的 agId 属于哪一方。
//
// agId 的真值是单位配表 ID（TableID）：服务端 fighterByID（engine_push.go:442-461）
// 就是按 `u.ID == agID && !u.IsDead` 在两侧阵位里找第一个命中；客户端发的也是
// currentactor:GetShowData().num_agID（work/device_lua_all/CombatMainController.lua:1932）。
//
// 与 fighterByID 的两处刻意差别，都服务于「归属判定」语义：
//   - 玩家侧要求存活（死单位不可能出招，与引擎一致）；
//   - 敌方不要求存活（已阵亡的敌方 ID 同样不得被玩家驱动，归属检查必须看得见它）。
func (e *CombatEngine) SkillRequestOwner(agID int32) (UnitSide, bool) {
	if e == nil || agID == 0 {
		return "", false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	for pos := int32(1); pos <= int32(len(e.Players))+8; pos++ {
		if u, ok := e.Players[pos]; ok && u != nil && u.ID == agID && !u.IsDead {
			return u.Side, true
		}
	}
	for pos := int32(1); pos <= int32(len(e.Enemies))+8; pos++ {
		if u, ok := e.Enemies[pos]; ok && u != nil && u.ID == agID {
			return u.Side, true
		}
	}
	return "", false
}

// ActedThisRoundSnapshotForTest 返回 actedThisRound 的副本（只读，不改状态）。
//
// t157：网络层永久用例要断言「拒绝死/未知身份不得占回合」，而 actedThisRound 是
// 包内私有状态；与 engine_win.go 的 KillAllPlayersForTest 同款，提供只读快照入口。
func (e *CombatEngine) ActedThisRoundSnapshotForTest() map[string]bool {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make(map[string]bool, len(e.actedThisRound))
	for k, v := range e.actedThisRound {
		out[k] = v
	}
	return out
}

// BuildEmptyRoundSkillPush 构造「本回合没有技能演出」的最小 6018 包。
//
// 用途（t10 B1）：6017 被判为非法时必须补一包 6018 解锁客户端 —— 真机
// DataManager.lua:228-252 的注册表里**没有 6017 回调**，RoundSkill_S2C.errorCode
// 永远不会被读取；CombatMainController.OnSelectTarget(:1917-1941) 发出的 6017 会把
// netsending 置 true，而 netsending 只由 CombatDataManager.ReciveRoundSkillPush(:289)
// 调用的 NetSendCallback 解除。只回错误码不推 6018 ⇒ 技能按钮永久点不动。
//
// 这里**不伪造任何战斗结果**：fightlist 为空、hasresult=false、cdlist/deathlist/
// patchlist/alivelist 均为空表，与「技能零效果」时引擎真实产生的包同形。
func (e *CombatEngine) BuildEmptyRoundSkillPush() *pb.RoundSkill_S2C_Push {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return &pb.RoundSkill_S2C_Push{CombatRoundDataBag: e.emptyRoundSkillBagLocked()}
}
