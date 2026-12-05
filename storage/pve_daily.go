package storage

// ============================================================================
// t5 日常作战：热熔裂缝 / 属性塔（三色塔）/ 猫球难题 —— 存储层每日刷新与初始化
//
// 真源：
//   - client_dump/lua/Game/Excel/SpiregroupData_Xls.lua  [2]=热熔裂缝(102 层, time=3)、
//     [1001]/[1002]/[1003]=属性塔普通组(floorLimit=3, unlockDay)、[1101]/[1102]/[1006]=困难组(open=0)
//   - client_dump/lua/Game/Excel/CatballproblemgroupData_Xls.lua [1]
//     defaultCount=1 / limitBuy=1 / leves={1,2,3} / winSessionDemand=15 / winSessionMax=30
//
// 客户端硬约束：
//   - client_dump/lua/Data/PveDataManager.lua:726-739 GetTowerDisplayData = clearCount+1
//     ⇒ 2005 的 Spires 必须「按配表顺序、从头连续 clear」
//   - client_dump/lua/UI/UITower/UITowerCtrl.lua:281-324 Time==0 会显示
//     「策划为了测试临时改的不刷新」⇒ Time 必须是下一次刷新的真实时间点
//   - client_dump/lua/Data/PveDataManager.lua:204-208 catBallGroup 必须带 curProblemId
//     否则整块被丢弃、日常作战页入口直接隐藏
// ============================================================================

import (
	"time"

	"server/config"
	"server/model"
)

// dailyResetHour 是日常作战的刷新小时（与 handler.nextDailyRefreshUnix 的 05:00 同源）。
const dailyResetHour = 5

// nextDailyResetUnix 返回 now 之后的下一个北京时间 05:00 的 Unix 秒。
func nextDailyResetUnix(now int64) int64 {
	t := config.UnixCST(now)
	next := time.Date(t.Year(), t.Month(), t.Day(), dailyResetHour, 0, 0, 0, config.CSTLocation())
	if !next.After(t) {
		next = next.Add(24 * time.Hour)
	}
	return next.Unix()
}

// ensureT5PveLocked 给旧存档补齐 t5 新增字段并执行每日刷新。
// 返回 true 表示状态被修改过（调用方负责 saveLocked）。
func (s *Store) ensureT5PveLocked(state *model.PlayerPveState, now int64) bool {
	if state == nil {
		return false
	}
	changed := false
	cfg := config.GetConfigManager()

	// --- 1. 热熔裂缝 ---
	if state.Spire == nil {
		start := heatCrackStartFloor(cfg)
		state.Spire = &model.PlayerSpire{
			CurrentFloor:   start,
			MaxFloor:       start,
			MopUpFloor:     start,
			ClearFloors:    []int32{},
			RewardedFloors: []int32{},
			DailyResetTime: now,
			Time:           nextDailyResetUnix(now),
			UpdatedAt:      now,
		}
		changed = true
	}
	sp := state.Spire
	if sp.ClearFloors == nil {
		sp.ClearFloors = []int32{}
		changed = true
	}
	if sp.RewardedFloors == nil {
		sp.RewardedFloors = []int32{}
		changed = true
	}
	if restoreHeatCrackNextFloor(cfg, sp) {
		changed = true
	}
	if sp.Time <= now {
		// Time 是「下一次刷新时间」，过期即滚动到下一个刷新点，
		// 保证客户端 UITowerCtrl.Start 永远拿到未来时间（不显示测试文案）。
		sp.Time = nextDailyResetUnix(now)
		changed = true
	}

	// --- 2. 属性塔（三色塔）---
	normal, _ := cfg.ThreeColorTowerGroups()
	if len(normal) > 0 {
		if state.ThreeColorTowers == nil {
			state.ThreeColorTowers = map[int32]*model.PlayerThreeColorTower{}
			changed = true
		}
		for _, gid := range normal {
			tw, ok := state.ThreeColorTowers[gid]
			if !ok || tw == nil {
				tw = &model.PlayerThreeColorTower{
					GroupID:     gid,
					ClearFloors: []int32{},
					Times:       threeColorMaxTimes(cfg, gid),
					RefreshTime: nextDailyResetUnix(now),
					UpdatedAt:   now,
				}
				state.ThreeColorTowers[gid] = tw
				changed = true
				continue
			}
			if tw.ClearFloors == nil {
				tw.ClearFloors = []int32{}
				changed = true
			}
			if tw.RefreshTime <= 0 || tw.RefreshTime <= now {
				// Times 语义来自 SpiregroupData.floorLimit（三色塔每组 3 次）。
				tw.Times = threeColorMaxTimes(cfg, gid)
				tw.RefreshTime = nextDailyResetUnix(now)
				tw.UpdatedAt = now
				changed = true
			}
		}
	}

	// --- 3. 猫球难题 ---
	groupID := cfg.CatballDefaultGroupID()
	if groupID != 0 {
		if state.CatBall == nil {
			state.CatBall = newDefaultCatBall(cfg, groupID, now)
			changed = true
		} else if state.CatBall.RefreshTime <= 0 || state.CatBall.RefreshTime <= now {
			resetCatBallDaily(cfg, state.CatBall, now)
			changed = true
		}
		if state.CatBall.Levels == nil {
			state.CatBall.Levels = map[int32]*model.PlayerCatBallLevelAG{}
			changed = true
		}
		// 补齐配表里所有关卡（CatballproblemgroupData.leves = {1,2,3}）。
		for _, pid := range cfg.CatballProblems(groupID) {
			if _, ok := state.CatBall.Levels[pid.ID]; !ok {
				state.CatBall.Levels[pid.ID] = &model.PlayerCatBallLevelAG{
					LevelID: pid.ID,
					State:   0,
					AGIDs:   []int32{},
				}
				changed = true
			}
		}
	}

	return changed
}

// An older sweep could overwrite the next floor with the floor it paid out.
// Recover the cursor from actual heat crack clears and their configured exits.
func restoreHeatCrackNextFloor(cfg *config.ConfigManager, spire *model.PlayerSpire) bool {
	if spire.CurrentFloor >= spire.MaxFloor {
		return false
	}
	next := spire.CurrentFloor
	for _, cleared := range spire.ClearFloors {
		floor, ok := cfg.GetSpireData(cleared)
		if !ok || floor == nil || floor.Group != config.SpireGroupHeatCrack {
			continue
		}
		next = maxInt32(next, spinnerNextFloor(cfg, cleared, floor))
	}
	if next == spire.CurrentFloor {
		return false
	}
	spire.CurrentFloor = next
	spire.MaxFloor = maxInt32(spire.MaxFloor, next)
	spire.MopUpFloor = maxInt32(spire.MopUpFloor, next)
	return true
}

// heatCrackStartFloor 返回热熔裂缝首层 id（SpiregroupData[2].start=1001）。
// 配表缺失时返回 0，调用方仍会正常下发空 ClearFloors（客户端按 clearCount+1 显示第 1 层）。
func heatCrackStartFloor(cfg *config.ConfigManager) int32 {
	g, ok := cfg.GetSpireGroup(config.SpireGroupHeatCrack)
	if !ok || g == nil {
		return 0
	}
	if g.Start != 0 {
		return g.Start
	}
	leves := cfg.SpireGroupLeves(config.SpireGroupHeatCrack)
	if len(leves) > 0 {
		return leves[0]
	}
	return 0
}

// threeColorMaxTimes 返回三色塔某组每日次数上限（SpiregroupData.floorLimit）。
func threeColorMaxTimes(cfg *config.ConfigManager, groupID int32) int32 {
	g, ok := cfg.GetSpireGroup(groupID)
	if !ok || g == nil || g.FloorLimit <= 0 {
		return 3
	}
	return g.FloorLimit
}

// newDefaultCatBall 按配表建猫球难题初始进度。
//
// CurProblemID 取 CatballproblemgroupData.start（=1），因为客户端
// UICatBallProblemCtrl.layChapterCell 在 curProblemId~=0 时只放开与该 id 相等的格子，
// 为 0 时回退到 isUnlock 分支（要求每关都带 isUnlock，语义更复杂）。首关 start=1 是真源。
func newDefaultCatBall(cfg *config.ConfigManager, groupID int32, now int64) *model.PlayerCatBall {
	g, _ := cfg.GetCatballGroup(groupID)
	cb := &model.PlayerCatBall{
		GroupID:          groupID,
		Levels:           map[int32]*model.PlayerCatBallLevelAG{},
		SelectedAGs:      []int32{},
		UsedAGs:          []int32{},
		WinRewardClaimed: false,
		RewardWinCount:   0,
		RefreshTime:      nextDailyResetUnix(now),
		UpdatedAt:        now,
	}
	if g != nil {
		cb.CurProblemID = g.Start
	}
	for _, pid := range cfg.CatballProblems(groupID) {
		cb.Levels[pid.ID] = &model.PlayerCatBallLevelAG{LevelID: pid.ID, State: 0, AGIDs: []int32{}}
	}
	return cb
}

// resetCatBallDaily 执行猫球难题的每日重置：挑战次数、购买次数、三档评价、上阵记录。
//
// WinCount **不**随日重置，理由来自客户端真源：
//   - client_dump/lua/UI/Misc/UICatBallProblemCtrl.lua:31-33 用
//     winCount / winSessionDemand(15) 画宝箱进度条，>=15 时亮「可领」；
//   - :627-652 GetWinCountRewardCallBack 在本地把 winCount 减去 winSessionDemand
//     后继续累计（说明它是**跨次累计**的循环计数，不是当日计数）；
//   - :522 只是在 winCount > winSessionMax-3 时弹提示，随后照样
//     OnGoToFormationBtnClick 进战，不是硬阻断。
//
// 若按日归零，玩家的宝箱进度会在每天 05:00 被清空，与上述 UI 语义冲突。
func resetCatBallDaily(cfg *config.ConfigManager, cb *model.PlayerCatBall, now int64) {
	cb.ChallengeNum = 0
	cb.BoughtNum = 0
	cb.UsedAGs = []int32{}
	cb.SelectedAGs = []int32{}
	cb.RefreshTime = nextDailyResetUnix(now)
	cb.UpdatedAt = now
	if cb.Levels == nil {
		cb.Levels = map[int32]*model.PlayerCatBallLevelAG{}
	}
	for _, lv := range cb.Levels {
		if lv == nil {
			continue
		}
		lv.State = 0
		lv.AGIDs = []int32{}
	}
	if g, ok := cfg.GetCatballGroup(cb.GroupID); ok && g != nil && g.Start != 0 {
		cb.CurProblemID = g.Start
	}
}
