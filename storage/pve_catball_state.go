package storage

// ============================================================================
// t5 日常作战：猫球难题（Catballproblem*）状态与规则辅助层
// （由原 pve_catball.go 拆分：state / builder / actions）
// ============================================================================

import (
	"fmt"

	"server/config"
	"server/model"
)

// catballLevelCount 是每关的子关卡数。
//
// CatballproblemData 没有显式字段，但客户端
// UICatBallProblemCtrl.lua:169-183 / :311-334 恒遍历 levelAgIdInfoList[1..3]，
// 且 CatballproblemequipData 的站位 propId 恒 3 项（pos1..3），故真源是 3。
const catballLevelCount = 3

const (
	// 存档 PlayerCatBallLevelAG.State 位布局（兼容旧 1..3 胜利位 / 9..11 失败位）：
	//   bits 1..3  : 子关 1..3 本轮胜利
	//   bits 9..11 : 子关 1..3 本轮失败
	//   bit 16     : 本轮已扣除 ChallengeNum 与 EventQuestCost（防止第 2/3 子关重复扣次/扣体力）
	//   bit 17     : 该难题曾三子关全胜通关（用于解锁下一难度，跨 ExtraBuy 保留，每日重置清零）
	//   bit 18     : 本轮三子关结束的评价宝箱(reward1..4)已发放（防重发）
	catBallFlagRoundPaid      int32 = 1 << 16
	catBallFlagProblemCleared int32 = 1 << 17
	catBallFlagRoundRewarded  int32 = 1 << 18

	// 复用 cb.Levels 的保留负键持久化附加状态（不改 model.PlayerCatBall 结构体；每日重置会自动清零）：
	catBallActiveSquadKey     int32 = -1   // 当前进图子关(State)与选定阵容 [pos,strengthId,equipId,...](AGIDs)
	catBallSavedEquipKey      int32 = -3   // 320001 保存的装备选择 [strengthId,equipId,...](AGIDs)
	catBallEnemyLineupBaseKey int32 = -100 // -100 - problemID -> 4 个敌方 strengthId
	catBallSublevelAGBaseKey  int32 = -200 // -200 - problemID*10 - subLevel -> 本子关出战 AG tableId
)

// CatBallProgress 取（并按需初始化）玩家猫球进度。
func (s *Store) CatBallProgress(uid int32) *model.PlayerCatBall {
	pve := s.GetPlayerPveState(uid)
	if pve == nil {
		return nil
	}
	return pve.CatBall
}

// catBallEnsureLocked 在持锁路径里取猫球进度（找不到时按配表建）。
func (s *Store) catBallEnsureLocked(uid int32, now int64) *model.PlayerCatBall {
	pve := s.playerPveStates[uid]
	if pve == nil {
		return nil
	}
	cfg := config.GetConfigManager()
	if pve.CatBall == nil {
		gid := cfg.CatballDefaultGroupID()
		if gid == 0 {
			return nil
		}
		pve.CatBall = newDefaultCatBall(cfg, gid, now)
	}
	if pve.CatBall.Levels == nil {
		pve.CatBall.Levels = map[int32]*model.PlayerCatBallLevelAG{}
	}
	return pve.CatBall
}

func catBallSublevelAGKey(problemID, subLevel int32) int32 {
	return catBallSublevelAGBaseKey - problemID*10 - subLevel
}

func catBallChallengeLimit(group *config.CatballGroupConfig, cb *model.PlayerCatBall) int32 {
	if group == nil {
		return 1
	}
	bought := int32(0)
	if cb != nil {
		bought = cb.BoughtNum
	}
	if bought < 0 {
		bought = 0
	}
	return group.DefaultCount + bought
}

// catBallLevelState 从 PlayerCatBallLevelAG 里解出第 i 个子关的状态（1=胜 2=负 0=未打）。
func catBallLevelState(lv *model.PlayerCatBallLevelAG, level int32) (int32, bool) {
	if lv == nil || level < 1 || level > catballLevelCount {
		return 0, false
	}
	mask := int32(1) << uint(level)
	if lv.State&mask != 0 {
		return 1, true
	}
	if lv.State&(int32(1)<<uint(level+8)) != 0 {
		return 2, true
	}
	return 0, true
}

// catBallMarkLevel 记录第 level 个子关的结果（1=胜 2=负）。
func catBallMarkLevel(lv *model.PlayerCatBallLevelAG, level int32, result int32) {
	if lv == nil || level < 1 || level > catballLevelCount {
		return
	}
	if result == 1 {
		lv.State |= int32(1) << uint(level)
		lv.State &^= int32(1) << uint(level+8)
		return
	}
	lv.State |= int32(1) << uint(level+8)
	lv.State &^= int32(1) << uint(level)
}

// catBallLevelsCleared 判断本轮三个子关是否全部胜利。
func catBallLevelsCleared(lv *model.PlayerCatBallLevelAG) bool {
	if lv == nil {
		return false
	}
	for i := int32(1); i <= catballLevelCount; i++ {
		if st, _ := catBallLevelState(lv, i); st != 1 {
			return false
		}
	}
	return true
}

// catBallProblemIsCleared 判断该难题本轮或此前已三关全胜通关（用于解锁下一关）。
func catBallProblemIsCleared(lv *model.PlayerCatBallLevelAG) bool {
	if lv == nil {
		return false
	}
	return (lv.State&catBallFlagProblemCleared != 0) || catBallLevelsCleared(lv)
}

// catBallRoundFinished 判断本轮三个子关是否全部结束（1=胜或2=负）。
func catBallRoundFinished(lv *model.PlayerCatBallLevelAG) bool {
	if lv == nil {
		return false
	}
	for i := int32(1); i <= catballLevelCount; i++ {
		if st, _ := catBallLevelState(lv, i); st == 0 {
			return false
		}
	}
	return true
}

// catBallRoundInProgress 判断本轮是否已扣次开打且尚未打完 3 个子关。
func catBallRoundInProgress(lv *model.PlayerCatBallLevelAG) bool {
	if lv == nil {
		return false
	}
	return (lv.State&catBallFlagRoundPaid != 0) && !catBallRoundFinished(lv)
}

// catBallRoundWins 统计本轮三子关中的实际胜场数（0..3）。
func catBallRoundWins(lv *model.PlayerCatBallLevelAG) int32 {
	if lv == nil {
		return 0
	}
	var wins int32
	for i := int32(1); i <= catballLevelCount; i++ {
		if st, _ := catBallLevelState(lv, i); st == 1 {
			wins++
		}
	}
	return wins
}

// catBallResetRoundLocked 清空某难题的一轮状态（子关胜负、付费标记、发奖标记、子关出战记录与己用列表），
// 但保留 catBallFlagProblemCleared 解锁标记。
func catBallResetRoundLocked(cb *model.PlayerCatBall, problemID int32) {
	if cb == nil {
		return
	}
	if cb.Levels == nil {
		cb.Levels = map[int32]*model.PlayerCatBallLevelAG{}
	}
	if lv := cb.Levels[problemID]; lv != nil {
		lv.State &= catBallFlagProblemCleared
		lv.AGIDs = []int32{}
	}
	for i := int32(1); i <= catballLevelCount; i++ {
		delete(cb.Levels, catBallSublevelAGKey(problemID, i))
	}
	delete(cb.Levels, catBallActiveSquadKey)
	cb.UsedAGs = []int32{}
	cb.SelectedAGs = []int32{}
}

// cfgCatBallProblem 安全取关卡配表。
func cfgCatBallProblem(cfg *config.ConfigManager, id int32) *config.CatballProblemConfig {
	if id == 0 {
		return nil
	}
	p, ok := cfg.GetCatballProblem(id)
	if !ok {
		return nil
	}
	return p
}

// CatBallCurLevelID 返回当前关进行中的子关卡号（1..3）。
//
// 语义：第一个未打的子关（state == 0）；三关都打完时返回 catballLevelCount。
func CatBallCurLevelID(lv *model.PlayerCatBallLevelAG) int32 {
	for i := int32(1); i <= catballLevelCount; i++ {
		if st, _ := catBallLevelState(lv, i); st == 0 {
			return i
		}
	}
	return catballLevelCount
}

// ---------------------------------------------------------------------------
// EquipAGInfo 装配（敌方预览 + 玩家可选）与猫球战姬面板构建
// ---------------------------------------------------------------------------

// catBallEquipBonusAndSuitBuffs 从 CatballproblemequipData_Xls 解析预设装备的
// 属性加成与套装效果（propId[0..1] = EquipsuitData ID，propId[2..4] = 3 件主属性 PropEnum）。

func catBallEquipPresetList(tpl *config.CatballStrengthConfig) []int32 {
	if tpl == nil {
		return []int32{}
	}
	cfgMgr := config.GetConfigManager()
	out := make([]int32, 0, len(tpl.EquipPreset))
	for _, eid := range tpl.EquipPreset {
		if eid <= 0 {
			continue
		}
		if eq, ok := cfgMgr.GetCatballEquip(eid); ok && eq != nil && len(eq.PropID) == 5 {
			out = append(out, eid)
		}
	}
	return out
}

func catBallResolveEquipID(tpl *config.CatballStrengthConfig, override int32) int32 {
	if tpl == nil {
		return 0
	}
	cfgMgr := config.GetConfigManager()
	if override > 0 {
		if eq, ok := cfgMgr.GetCatballEquip(override); ok && eq != nil && len(eq.PropID) == 5 {
			return override
		}
	}
	if tpl.DefaultEquip > 0 {
		if eq, ok := cfgMgr.GetCatballEquip(tpl.DefaultEquip); ok && eq != nil && len(eq.PropID) == 5 {
			return tpl.DefaultEquip
		}
	}
	for _, eid := range tpl.EquipPreset {
		if eq, ok := cfgMgr.GetCatballEquip(eid); ok && eq != nil && len(eq.PropID) == 5 {
			return eid
		}
	}
	return 0
}

// catBallSavedEquipLocked 从 cb.Levels[-3] 读 320001 保存的装备选择（需持 s.mu 读/写锁）。
func catBallSavedEquipLocked(cb *model.PlayerCatBall, strengthID int32) int32 {
	if cb == nil || cb.Levels == nil || strengthID <= 0 {
		return 0
	}
	rec := cb.Levels[catBallSavedEquipKey]
	if rec == nil || len(rec.AGIDs) < 2 {
		return 0
	}
	for i := 0; i+1 < len(rec.AGIDs); i += 2 {
		if rec.AGIDs[i] == strengthID {
			return rec.AGIDs[i+1]
		}
	}
	return 0
}

func catBallSaveEquipChoiceLocked(cb *model.PlayerCatBall, strengthID, equipID int32) {
	if cb == nil || strengthID <= 0 || equipID <= 0 {
		return
	}
	if cb.Levels == nil {
		cb.Levels = map[int32]*model.PlayerCatBallLevelAG{}
	}
	rec := cb.Levels[catBallSavedEquipKey]
	if rec == nil {
		rec = &model.PlayerCatBallLevelAG{LevelID: catBallSavedEquipKey, AGIDs: []int32{}}
		cb.Levels[catBallSavedEquipKey] = rec
	}
	for i := 0; i+1 < len(rec.AGIDs); i += 2 {
		if rec.AGIDs[i] == strengthID {
			rec.AGIDs[i+1] = equipID
			return
		}
	}
	rec.AGIDs = append(rec.AGIDs, strengthID, equipID)
}

// CatBallBattleUnitSpec 供 TCP 6001/6013 构造猫球我方与敌方 CombatFighter 快照。

var (
	ErrCatBallNoGroup     = fmt.Errorf("catball group not configured")
	ErrCatBallNoProblem   = fmt.Errorf("catball problem not configured")
	ErrCatBallNotOpen     = fmt.Errorf("catball group closed")
	ErrCatBallCostShort   = fmt.Errorf("catball entry cost not enough")
	ErrCatBallPowerShort  = fmt.Errorf("catball power not enough")
	ErrCatBallNoTimes     = fmt.Errorf("catball challenge times exhausted")
	ErrCatBallBuyLimit    = fmt.Errorf("catball extra buy limit reached")
	ErrCatBallNoSkipItem  = fmt.Errorf("catball skip coupon not enough")
	ErrCatBallNoWinReward = fmt.Errorf("catball win reward not claimable")
)

func catBallIsProblemUnlockedLocked(cfgMgr *config.ConfigManager, cb *model.PlayerCatBall, groupID, problemID int32) bool {
	if problemID <= 0 {
		return false
	}
	probs := cfgMgr.CatballProblems(groupID)
	prevCleared := true
	for idx, pid := range probs {
		if pid == nil {
			continue
		}
		var lv *model.PlayerCatBallLevelAG
		if cb != nil && cb.Levels != nil {
			lv = cb.Levels[pid.ID]
		}
		cleared := catBallProblemIsCleared(lv)
		unlock := idx == 0 || prevCleared || cleared || (cb != nil && pid.ID == cb.CurProblemID)
		if pid.ID == problemID {
			return unlock
		}
		prevCleared = cleared
	}
	return false
}

func catBallEnsureEnemyLineupLocked(cfgMgr *config.ConfigManager, cb *model.PlayerCatBall, problem *config.CatballProblemConfig) bool {
	if cb == nil || problem == nil {
		return false
	}
	if cb.Levels == nil {
		cb.Levels = map[int32]*model.PlayerCatBallLevelAG{}
	}
	cacheKey := catBallEnemyLineupBaseKey - problem.ID
	if rec := cb.Levels[cacheKey]; rec != nil && len(rec.AGIDs) > 0 {
		return false
	}
	picked := catBallPickEnemyTemplates(cfgMgr, cb, problem)
	if len(picked) == 0 {
		return false
	}
	ids := make([]int32, 0, len(picked))
	for _, tpl := range picked {
		if tpl != nil && tpl.ID > 0 {
			ids = append(ids, tpl.ID)
		}
	}
	if len(ids) == 0 {
		return false
	}
	cb.Levels[cacheKey] = &model.PlayerCatBallLevelAG{
		LevelID: cacheKey,
		State:   0,
		AGIDs:   ids,
	}
	return true
}

func catBallOwnedAGMapLocked(ags []*model.ArmorGirl) map[int32]*model.ArmorGirl {
	m := make(map[int32]*model.ArmorGirl, len(ags))
	for _, ag := range ags {
		if ag == nil || ag.TableID == 0 {
			continue
		}
		prev, ok := m[ag.TableID]
		if !ok || ag.CurPower > prev.CurPower || (ag.CurPower == prev.CurPower && ag.GUID < prev.GUID) {
			m[ag.TableID] = ag
		}
	}
	return m
}

// BuildCatBallBattleSpecs 为 TCP 6001/6013 装配猫球难题（battleType=19）的己方与敌方快照数据。

// catBallShowAGIDLocked 解析 320005 回包的 showId —— 必须是**合法 ArmorgirlData 表 id**。
//
// 客户端硬约束：client_dump/lua/UI/Misc/UICatBallSettlementCtrl.lua:24-121 InitVew
// 直接 `ArmorgirlData_Xls.GetExcelData(m_ServerData.showId).showAG`，对 nil 无守卫。
func (s *Store) catBallShowAGIDLocked(uid int32, cb *model.PlayerCatBall, problem *config.CatballProblemConfig) int32 {
	cfgMgr := config.GetConfigManager()
	valid := func(id int32) bool {
		if id <= 0 {
			return false
		}
		ag, ok := cfgMgr.GetArmorGirl(id)
		return ok && ag != nil
	}

	if cb != nil {
		if valid(cb.ShowAGID) {
			return cb.ShowAGID
		}
		for _, id := range cb.SelectedAGs {
			if valid(id) {
				return id
			}
		}
	}

	var best *model.ArmorGirl
	for _, ag := range s.playerArmorGirls[uid] {
		if ag == nil || !valid(ag.TableID) {
			continue
		}
		if best == nil || ag.CurPower > best.CurPower || (ag.CurPower == best.CurPower && ag.GUID < best.GUID) {
			best = ag
		}
	}
	if best != nil {
		return best.TableID
	}

	if problem != nil {
		for _, tpl := range cfgMgr.CatballStrengthsByType(problem.Strength) {
			if tpl != nil && valid(tpl.AGid) {
				return tpl.AGid
			}
		}
	}
	return 0
}

// catBallSectionIDOf 取玩家当前猫球关卡 id（作为战斗 sectionID）。
func catBallSectionIDOf(s *Store, uid int32) int32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	pve := s.playerPveStates[uid]
	if pve == nil || pve.CatBall == nil {
		return 0
	}
	return pve.CatBall.CurProblemID
}

// CatBallClaimWinReward 处理 320006：胜场达到 winSessionDemand 时领取阶段奖。
