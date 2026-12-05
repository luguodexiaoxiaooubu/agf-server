package handler

// t9 自动战斗目标偏好：6032 SetAutoConfBoss。
//
// 客户端语义（t2/t5 档案，双真源已核）：
//   UIAutoCombatCtrl 只设置两个下拉项——集火偏好（bossFilter）与
//   必杀限制（bossOnly），确认后发 6032；服务端此前无 case，
//   因此客户端配置永远到不了服务端代打逻辑。
//
// 本实现只落库“目标偏好”（t5 的 storage.SetAutoBattleBossFilter，
// 非 1/2 归一到 0=不介入），作用于 tcpRunPlayerAutoTurn 的单目标
// 敌方技能锚点选择；6001 EnterSection 的回包再由
// storage.GetAutoBattleBossFilter 回填 AutoConfig.BossFilter，
// 使客户端 UI 与服务端代打读到同一个值。
//
// bossOnly 解析但不落库：t5 明确它是“必杀只对 BOSS”的技能门控，
// 属技能可用性过滤，不在本任务范围（不增加未证实行为）。
// 1007 AutoSkill 既有存储与 6001 AutoSkill 返回均未触碰。

import (
	"fmt"
	"log"

	"server/pb"
	"server/storage"
)

// HandleSetAutoConfBoss 处理 CmdID 6032（自动战斗目标偏好）。返回已编码 S2C。
func (h *PlayerHandler) HandleSetAutoConfBoss(uid int32, req *pb.SetAutoConfBossReq) ([]byte, error) {
	if req == nil {
		return nil, fmt.Errorf("nil SetAutoConfBossReq")
	}
	if !req.HasAutoConf {
		return pb.MarshalSetAutoConfBossRsp(int32(pb.Err_Success))
	}
	// bossFilter（集火偏好）与 bossOnly（必杀限制）是 6032 的两个独立开关，
	// 必须各自落库：客户端 UIAutoCombatCtrl.ChangeBossAim 每次切换只会改动
	// 其中一个，另一个仍要保留上次的值。
	if err := storage.SetAutoBattleBossFilter(uid, req.AutoConf.BossFilter); err != nil {
		log.Printf("[HANDLER] SetAutoConfBoss persist bossFilter failed uid=%d bossFilter=%d bossOnly=%d err=%v",
			uid, req.AutoConf.BossFilter, req.AutoConf.BossOnly, err)
		return pb.MarshalSetAutoConfBossRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL))
	}
	// bossOnly 落库（2026-11-03 实机修正）：此前只解析不落库，导致玩家在战斗内
	// 打开的「必杀只对 BOSS」开关永远到不了服务端代打，且 6001 回填恒 0 使
	// 下次进图开关又被重置。消费点见 tcpRunPlayerAutoTurn 的必杀门控。
	if err := storage.SetAutoBattleBossOnly(uid, req.AutoConf.BossOnly); err != nil {
		log.Printf("[HANDLER] SetAutoConfBoss persist bossOnly failed uid=%d bossFilter=%d bossOnly=%d err=%v",
			uid, req.AutoConf.BossFilter, req.AutoConf.BossOnly, err)
		return pb.MarshalSetAutoConfBossRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL))
	}
	log.Printf("[HANDLER] SetAutoConfBoss saved uid=%d bossFilter=%d bossOnly=%d",
		uid, req.AutoConf.BossFilter, req.AutoConf.BossOnly)
	return pb.MarshalSetAutoConfBossRsp(int32(pb.Err_Success))
}
