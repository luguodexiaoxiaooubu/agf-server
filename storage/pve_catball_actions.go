package storage

// ============================================================================
// t5 日常作战：猫球难题（Catballproblem*）写操作入口层
// （由原 pve_catball.go 拆分：state / builder / actions）
// ============================================================================

import (
	"time"

	"server/config"
	"server/model"
	"server/pb"
)

// CatBallGetCurProblem 处理 320003：设定/返回当前关卡。
//
// 客户端 UICatBallProblemCtrl.lua:654-658 只在 errorCode==Success 时打开编队面板，
// 回包的 Problem 决定编队面板的全部参数（groupData.problemId/curLevelId/levelAGBeans…）。
func (s *Store) CatBallGetCurProblem(uid int32, groupID, problemID int32) (*pb.Problem, error) {
	resolvedGroupID, resolvedProblemID, err := func() (int32, int32, error) {
		s.mu.Lock()
		defer s.mu.Unlock()

		now := time.Now().Unix()
		cfgMgr := config.GetConfigManager()
		cb := s.catBallEnsureLocked(uid, now)
		if cb == nil {
			return 0, 0, ErrCatBallNoGroup
		}
		group, ok := cfgMgr.GetCatballGroup(cb.GroupID)
		if !ok || group == nil {
			return 0, 0, ErrCatBallNoGroup
		}
		if group.IsOpen == 0 {
			return 0, 0, ErrCatBallNotOpen
		}
		if problemID == 0 {
			problemID = cb.CurProblemID
		}
		if problemID == 0 {
			problemID = group.Start
		}
		problem := cfgCatBallProblem(cfgMgr, problemID)
		if problem == nil {
			return 0, 0, ErrCatBallNoProblem
		}
		if !catBallIsProblemUnlockedLocked(cfgMgr, cb, cb.GroupID, problem.ID) {
			return 0, 0, ErrCatBallNoProblem
		}

		dirty := false
		if problem.ID != cb.CurProblemID {
			// 另一关正在半途时不允许强切目标。
			if cb.CurProblemID != 0 && catBallRoundInProgress(cb.Levels[cb.CurProblemID]) {
				return 0, 0, ErrCatBallNoProblem
			}
			cb.CurProblemID = problem.ID
			dirty = true
		}
		// 若切入的是已完结的关卡且今天还有余次且未开新轮，重置本轮子关状态以备重新开打。
		if lv := cb.Levels[problem.ID]; lv != nil && catBallRoundFinished(lv) && lv.State&catBallFlagRoundPaid == 0 {
			if cb.ChallengeNum < catBallChallengeLimit(group, cb) {
				catBallResetRoundLocked(cb, problem.ID)
				dirty = true
			}
		}
		if catBallEnsureEnemyLineupLocked(cfgMgr, cb, problem) {
			dirty = true
		}
		if dirty {
			cb.UpdatedAt = now
			s.savePlayerLocked(uid)
		}
		return cb.GroupID, problem.ID, nil
	}()
	if err != nil {
		return nil, err
	}
	return s.BuildCatBallProblem(uid, resolvedGroupID, resolvedProblemID), nil
}

// CatBallStart 处理 320004 CatBallChoiceSection：校验、按轮扣次扣体力、记录出战阵容并建战斗会话。
//
// 关键规则：
//   - 1 轮猫球难题共 3 个子关；只在「本轮尚未付费开打」时校验上限 (DefaultCount + BoughtNum) 并扣 1 次 + 扣 EventQuestCost 体力。
//   - 同轮第 2、3 子关延续本轮，不重复扣 ChallengeNum 与体力。
//   - 若业务校验失败，返回真实业务 error（映射 31001 / 5013 / 320002 / 31004 等），绝不回 9998。
func (s *Store) CatBallStart(uid int32, groupID, problemID, levelID int32, agList []*pb.CatBallAGFormation) (int32, int32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().Unix()
	cfgMgr := config.GetConfigManager()
	cb := s.catBallEnsureLocked(uid, now)
	if cb == nil {
		return 0, 0, ErrCatBallNoGroup
	}
	group, ok := cfgMgr.GetCatballGroup(cb.GroupID)
	if !ok || group == nil {
		return 0, 0, ErrCatBallNoGroup
	}
	if group.IsOpen == 0 {
		return 0, 0, ErrCatBallNotOpen
	}
	if problemID == 0 {
		problemID = cb.CurProblemID
	}
	if problemID == 0 {
		problemID = group.Start
	}
	problem := cfgCatBallProblem(cfgMgr, problemID)
	if problem == nil {
		return 0, 0, ErrCatBallNoProblem
	}
	if !catBallIsProblemUnlockedLocked(cfgMgr, cb, cb.GroupID, problem.ID) {
		return 0, 0, ErrCatBallNoProblem
	}
	if cb.CurProblemID != 0 && cb.CurProblemID != problem.ID && catBallRoundInProgress(cb.Levels[cb.CurProblemID]) {
		return 0, 0, ErrCatBallNoProblem
	}

	if lv, ok := cb.Levels[problem.ID]; !ok || lv == nil {
		cb.Levels[problem.ID] = &model.PlayerCatBallLevelAG{LevelID: problem.ID, State: 0, AGIDs: []int32{}}
	}
	lv := cb.Levels[problem.ID]
	if lv.State&catBallFlagRoundPaid == 0 && catBallRoundFinished(lv) {
		// 上一轮三子关已全部结算完毕；新一轮开始前清本轮子关状态（保留通关解锁位）。
		catBallResetRoundLocked(cb, problem.ID)
		lv = cb.Levels[problem.ID]
		if lv == nil {
			lv = &model.PlayerCatBallLevelAG{LevelID: problem.ID, State: 0, AGIDs: []int32{}}
			cb.Levels[problem.ID] = lv
		}
	}

	// 验证上阵阵容（先于扣次扣费，避免参数非法白扣资源）。
	usedSet := make(map[int32]bool, len(cb.UsedAGs))
	for _, id := range cb.UsedAGs {
		usedSet[id] = true
	}
	selected := make([]int32, 0, len(agList))
	activeTriples := make([]int32, 0, len(agList)*3)
	seenInSquad := make(map[int32]bool, len(agList))
	for idx, f := range agList {
		if f == nil || f.GetStrengthId() == 0 {
			continue
		}
		tpl, ok := cfgMgr.GetCatballStrength(f.GetStrengthId())
		if !ok || tpl == nil || tpl.AGid == 0 {
			return 0, 0, ErrCatBallNoProblem
		}
		if usedSet[tpl.AGid] || seenInSquad[tpl.AGid] {
			return 0, 0, ErrCatBallNoProblem
		}
		seenInSquad[tpl.AGid] = true
		equipID := f.GetEquipId()
		if equipID != 0 {
			eq, ok := cfgMgr.GetCatballEquip(equipID)
			if !ok || eq == nil || len(eq.PropID) != 5 {
				return 0, 0, ErrCatBallNoProblem
			}
		} else {
			equipID = catBallResolveEquipID(tpl, catBallSavedEquipLocked(cb, tpl.ID))
		}
		pos := f.GetPosition()
		if pos <= 0 {
			pos = int32(idx + 1)
		}
		selected = append(selected, tpl.AGid)
		activeTriples = append(activeTriples, pos, tpl.ID, equipID)
	}
	if len(agList) > 0 && len(selected) == 0 {
		return 0, 0, ErrCatBallNoProblem
	}

	// 仅在开启新一轮时校验 DefaultCount + BoughtNum 并扣除 1 次 + EventQuestCost 体力。
	if lv.State&catBallFlagRoundPaid == 0 {
		limit := catBallChallengeLimit(group, cb)
		if cb.ChallengeNum >= limit {
			return 0, 0, ErrCatBallNoTimes
		}
		// 先全量预校验，再扣款。
		for _, cost := range problem.EventQuestCost {
			if cost.ItemID <= 0 || cost.Count <= 0 {
				continue
			}
			if s.currencyBalanceLocked(uid, cost.ItemID) < cost.Count {
				if cost.ItemID == 1009 {
					return 0, 0, ErrCatBallPowerShort
				}
				return 0, 0, ErrCatBallCostShort
			}
		}
		for _, cost := range problem.EventQuestCost {
			if cost.ItemID <= 0 || cost.Count <= 0 {
				continue
			}
			if !s.deductCurrencyLocked(uid, cost.ItemID, cost.Count) {
				if cost.ItemID == 1009 {
					return 0, 0, ErrCatBallPowerShort
				}
				return 0, 0, ErrCatBallCostShort
			}
		}
		cb.ChallengeNum++
		lv.State |= catBallFlagRoundPaid
	}

	cb.CurProblemID = problem.ID
	if levelID <= 0 || levelID > catballLevelCount {
		levelID = CatBallCurLevelID(lv)
	}
	catBallEnsureEnemyLineupLocked(cfgMgr, cb, problem)
	if len(activeTriples) > 0 {
		cb.Levels[catBallActiveSquadKey] = &model.PlayerCatBallLevelAG{
			LevelID: catBallActiveSquadKey,
			State:   levelID,
			AGIDs:   activeTriples,
		}
		cb.SelectedAGs = selected
		cb.ShowAGID = selected[0]
	} else {
		cb.Levels[catBallActiveSquadKey] = &model.PlayerCatBallLevelAG{
			LevelID: catBallActiveSquadKey,
			State:   levelID,
			AGIDs:   []int32{},
		}
	}
	cb.UpdatedAt = now
	s.savePlayerLocked(uid)
	return problem.BattleID, problem.ID, nil
}

// CatBallExtraBuy 处理 320002：买一次额外挑战次数（组配置 limitBuy 上限），并重置当前轮选关状态。
func (s *Store) CatBallExtraBuy(uid int32, groupID int32) (*pb.CatBallProblemGroup, error) {
	if err := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()

		now := time.Now().Unix()
		cfgMgr := config.GetConfigManager()
		cb := s.catBallEnsureLocked(uid, now)
		if cb == nil {
			return ErrCatBallNoGroup
		}
		group, ok := cfgMgr.GetCatballGroup(cb.GroupID)
		if !ok || group == nil {
			return ErrCatBallNoGroup
		}
		if cb.BoughtNum >= group.LimitBuy {
			return ErrCatBallBuyLimit
		}
		// 先全量校验余额，再原子扣款。
		for _, cost := range group.ItemCostID {
			if cost.ItemID <= 0 || cost.Count <= 0 {
				continue
			}
			if s.currencyBalanceLocked(uid, cost.ItemID) < cost.Count {
				return ErrCatBallCostShort
			}
		}
		for _, cost := range group.ItemCostID {
			if cost.ItemID <= 0 || cost.Count <= 0 {
				continue
			}
			if !s.deductCurrencyLocked(uid, cost.ItemID, cost.Count) {
				return ErrCatBallCostShort
			}
		}
		cb.BoughtNum++
		// 买次开启新一轮：重置当前选关、已用战姬与各关本轮子关状态（保留通关解锁标记）。
		cb.CurProblemID = 0
		for _, pid := range cfgMgr.CatballProblems(cb.GroupID) {
			if pid != nil {
				catBallResetRoundLocked(cb, pid.ID)
			}
		}
		cb.UpdatedAt = now
		s.savePlayerLocked(uid)
		return nil
	}(); err != nil {
		return nil, err
	}
	return s.BuildCatBallGroupPB(uid), nil
}

// CatBallSettleResult 是 320005 的结算产物。
type CatBallSettleResult struct {
	IsWin     bool
	Rewards   []*pb.Reward
	CoinCount int32
	ShowID    int32
	NewGroup  *pb.CatBallProblemGroup
}

// CatBallSettle 处理 320005 CatBallSettleAccounts（猫球唯一结算入口）。
//
// 口径：
//   - 非中途退出时以 ConsumeLastWonBattleIf 按子关原子核销 6021 胜利记录（绝不复用旧胜场）。
//   - 3 个子关全部打完时（均非 0）按实际胜场数 3/2/1/0 发放一次对应 Reward1..Reward4 评价宝箱。
//   - 若 3 个子关全胜，标记 catBallFlagProblemCleared 解锁下一关卡。
//   - 保持 CurProblemID 指向刚结束的难题，使客户端 CheckFinishRewards / ShowFightPanel 读到真实 3 子关结果。
func (s *Store) CatBallSettle(uid int32, isQuit bool) (*CatBallSettleResult, error) {
	now := time.Now().Unix()
	cfgMgr := config.GetConfigManager()

	sectionID := catBallSectionIDOf(s, uid)
	if sectionID == 0 {
		if g, ok := cfgMgr.GetCatballGroup(cfgMgr.CatballDefaultGroupID()); ok && g != nil {
			sectionID = g.Start
		}
	}
	var wonID int32
	var won bool
	if !isQuit && sectionID != 0 {
		if p := cfgCatBallProblem(cfgMgr, sectionID); p != nil {
			wonID, won = s.ConsumeLastWonBattleIf(uid, sectionID, func(bid int32) bool {
				return bid == p.BattleID
			})
		}
	}

	res, err := func() (*CatBallSettleResult, error) {
		s.mu.Lock()
		defer s.mu.Unlock()

		cb := s.catBallEnsureLocked(uid, now)
		if cb == nil {
			return nil, ErrCatBallNoGroup
		}
		problem := cfgCatBallProblem(cfgMgr, cb.CurProblemID)
		if problem == nil {
			return nil, ErrCatBallNoProblem
		}
		if lv, ok := cb.Levels[problem.ID]; !ok || lv == nil {
			cb.Levels[problem.ID] = &model.PlayerCatBallLevelAG{LevelID: problem.ID, State: 0, AGIDs: []int32{}}
		}
		lv := cb.Levels[problem.ID]

		isWin := !isQuit && won && wonID == problem.BattleID
		levelID := int32(0)
		if active := cb.Levels[catBallActiveSquadKey]; active != nil && active.State >= 1 && active.State <= catballLevelCount {
			if st, _ := catBallLevelState(lv, active.State); st == 0 {
				levelID = active.State
			}
		}
		if levelID < 1 {
			levelID = CatBallCurLevelID(lv)
		}
		if levelID < 1 {
			levelID = 1
		}

		var rewards []*pb.Reward
		if isWin {
			if prev, _ := catBallLevelState(lv, levelID); prev != 1 {
				s.recordTaskEventLocked(uid, TaskCounterCatBallProblem, 1)
			}
			catBallMarkLevel(lv, levelID, 1)
			cb.WinCount++
			rewards = append(rewards, catballRewards(problem.WinReward)...)
		} else {
			catBallMarkLevel(lv, levelID, 2)
			rewards = append(rewards, catballRewards(problem.FailReward)...)
		}

		// 记录本子关出战战姬（同步进 usedAgIdList 与 LevelAgIdInfo[levelID].AgIdList）。
		subAGs := append([]int32(nil), cb.SelectedAGs...)
		for _, id := range subAGs {
			cb.UsedAGs = appendUniqueInt32(cb.UsedAGs, id)
		}
		if len(subAGs) > 0 {
			subKey := catBallSublevelAGKey(problem.ID, levelID)
			cb.Levels[subKey] = &model.PlayerCatBallLevelAG{
				LevelID: subKey,
				State:   levelID,
				AGIDs:   subAGs,
			}
		}

		showID := s.catBallShowAGIDLocked(uid, cb, problem)
		delete(cb.Levels, catBallActiveSquadKey)
		cb.SelectedAGs = []int32{}

		// 三个子关都结束时：清付费态（防重入），并按实际胜场数发放评价宝箱（每轮最多一次）。
		if catBallRoundFinished(lv) {
			lv.State &^= catBallFlagRoundPaid
			wins := catBallRoundWins(lv)
			if wins == catballLevelCount {
				lv.State |= catBallFlagProblemCleared
			}
			if lv.State&catBallFlagRoundRewarded == 0 {
				var chest []config.CatballItemCost
				switch wins {
				case 3:
					chest = problem.Reward1
				case 2:
					chest = problem.Reward2
				case 1:
					chest = problem.Reward3
				default:
					chest = problem.Reward4
				}
				rewards = append(rewards, catballRewards(chest)...)
				lv.State |= catBallFlagRoundRewarded
			}
		}

		cb.UpdatedAt = now

		coinCount := int32(0)
		for _, r := range rewards {
			if r.GetDefId() == 1607 { // 猫球难题活动货币（ItemshowData_Xls_1: type=89）
				coinCount += r.GetCount()
			}
		}

		if len(rewards) > 0 {
			s.GrantPVERewardsLocked(uid, rewards)
		}
		s.savePlayerLocked(uid)

		return &CatBallSettleResult{
			IsWin:     isWin,
			Rewards:   rewards,
			CoinCount: coinCount,
			ShowID:    showID,
		}, nil
	}()
	if err != nil {
		return nil, err
	}
	res.NewGroup = s.BuildCatBallGroupPB(uid)
	return res, nil
}

func (s *Store) CatBallClaimWinReward(uid int32) ([]*pb.Reward, int32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().Unix()
	cfgMgr := config.GetConfigManager()
	cb := s.catBallEnsureLocked(uid, now)
	if cb == nil {
		return nil, 0, ErrCatBallNoGroup
	}
	group, ok := cfgMgr.GetCatballGroup(cb.GroupID)
	if !ok || group == nil {
		return nil, 0, ErrCatBallNoGroup
	}
	if group.WinSessionDemand <= 0 || cb.WinCount < group.WinSessionDemand {
		return nil, cb.WinCount, ErrCatBallNoWinReward
	}
	rewards := catballRewards(group.WinSessionReward)
	cb.WinCount -= group.WinSessionDemand
	cb.RewardWinCount = cb.WinCount
	cb.WinRewardClaimed = true
	cb.UpdatedAt = now
	if len(rewards) > 0 {
		s.GrantPVERewardsLocked(uid, rewards)
	}
	s.savePlayerLocked(uid)
	return rewards, cb.WinCount, nil
}

// CatBallSkip 处理 320007 CatBallSkipCouponSettle：扫荡整轮猫球难题（限次、扣体力、扣券、发 3 胜奖励 + 3 胜评价宝箱 + 任务计数）。
func (s *Store) CatBallSkip(uid int32, groupID, problemID int32) ([]*pb.Reward, int32, *pb.CatBallProblemGroup, error) {
	now := time.Now().Unix()
	cfgMgr := config.GetConfigManager()

	rewards, winCount, err := func() ([]*pb.Reward, int32, error) {
		s.mu.Lock()
		defer s.mu.Unlock()

		cb := s.catBallEnsureLocked(uid, now)
		if cb == nil {
			return nil, 0, ErrCatBallNoGroup
		}
		group, ok := cfgMgr.GetCatballGroup(cb.GroupID)
		if !ok || group == nil {
			return nil, 0, ErrCatBallNoGroup
		}
		if group.IsOpen == 0 {
			return nil, 0, ErrCatBallNotOpen
		}
		if problemID == 0 {
			problemID = cb.CurProblemID
		}
		if problemID == 0 {
			problemID = group.Start
		}
		problem := cfgCatBallProblem(cfgMgr, problemID)
		if problem == nil {
			return nil, 0, ErrCatBallNoProblem
		}
		if !catBallIsProblemUnlockedLocked(cfgMgr, cb, cb.GroupID, problem.ID) {
			return nil, 0, ErrCatBallNoProblem
		}

		lv := cb.Levels[problem.ID]
		if catBallRoundInProgress(lv) {
			return nil, 0, ErrCatBallNoTimes
		}
		limit := catBallChallengeLimit(group, cb)
		if cb.ChallengeNum >= limit {
			return nil, 0, ErrCatBallNoTimes
		}

		skipItem := group.SkipItmeID
		if skipItem <= 0 || s.itemCountLocked(uid, skipItem) < 1 {
			return nil, 0, ErrCatBallNoSkipItem
		}

		// 全量预校验 EventQuestCost 体力余额（绝不先扣券再因缺体力报错）。
		for _, cost := range problem.EventQuestCost {
			if cost.ItemID <= 0 || cost.Count <= 0 {
				continue
			}
			if s.currencyBalanceLocked(uid, cost.ItemID) < cost.Count {
				if cost.ItemID == 1009 {
					return nil, 0, ErrCatBallPowerShort
				}
				return nil, 0, ErrCatBallCostShort
			}
		}

		// 原子扣券 + 扣体力 + 扣挑战次数。
		s.takeItemLocked(uid, skipItem, 1)
		for _, cost := range problem.EventQuestCost {
			if cost.ItemID <= 0 || cost.Count <= 0 {
				continue
			}
			if !s.deductCurrencyLocked(uid, cost.ItemID, cost.Count) {
				if cost.ItemID == 1009 {
					return nil, 0, ErrCatBallPowerShort
				}
				return nil, 0, ErrCatBallCostShort
			}
		}
		cb.ChallengeNum++

		catBallResetRoundLocked(cb, problem.ID)
		if lv, ok := cb.Levels[problem.ID]; !ok || lv == nil {
			cb.Levels[problem.ID] = &model.PlayerCatBallLevelAG{LevelID: problem.ID, State: 0, AGIDs: []int32{}}
		}
		lv = cb.Levels[problem.ID]
		for i := int32(1); i <= catballLevelCount; i++ {
			catBallMarkLevel(lv, i, 1)
		}
		lv.State |= catBallFlagProblemCleared | catBallFlagRoundRewarded
		// t179：扫荡记入一次 catball_problem 任务计数（与单测 TestT179SkipCountsOnlyWhenCouponSpent 口径一致）。
		s.recordTaskEventLocked(uid, TaskCounterCatBallProblem, 1)
		cb.WinCount += catballLevelCount
		cb.CurProblemID = problem.ID

		var rewards []*pb.Reward
		for i := 0; i < catballLevelCount; i++ {
			rewards = append(rewards, catballRewards(problem.WinReward)...)
		}
		rewards = append(rewards, catballRewards(problem.Reward1)...)

		cb.UpdatedAt = now
		if len(rewards) > 0 {
			s.GrantPVERewardsLocked(uid, rewards)
		}
		s.savePlayerLocked(uid)
		return rewards, cb.WinCount, nil
	}()
	if err != nil {
		return nil, 0, nil, err
	}
	groupPB := s.BuildCatBallGroupPB(uid)
	return rewards, winCount, groupPB, nil
}

// CatBallSaveEquipAG 处理 320001 SaveCatBallEquipAG：持久化保存玩家为某战姬选定的
// 猫球装备/流派，并回该战姬新装备属性计算后的 ArmorGirlInfo。
func (s *Store) CatBallSaveEquipAG(uid int32, agID, equipID, strengthID int32) (*pb.ArmorGirlInfo, error) {
	now := time.Now().Unix()
	cfgMgr := config.GetConfigManager()

	tpl, ok := cfgMgr.GetCatballStrength(strengthID)
	if !ok || tpl == nil {
		return nil, ErrCatBallNoProblem
	}
	if equipID != 0 {
		eq, ok := cfgMgr.GetCatballEquip(equipID)
		if !ok || eq == nil || len(eq.PropID) != 5 {
			return nil, ErrCatBallNoProblem
		}
	}

	if err := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()

		cb := s.catBallEnsureLocked(uid, now)
		if cb == nil {
			return ErrCatBallNoGroup
		}
		if equipID != 0 {
			catBallSaveEquipChoiceLocked(cb, tpl.ID, equipID)
		}
		target := agID
		if target == 0 {
			target = tpl.AGid
		}
		cb.SelectedAGs = appendUniqueInt32(cb.SelectedAGs, target)
		cb.ShowAGID = target
		cb.UpdatedAt = now
		s.savePlayerLocked(uid)
		return nil
	}(); err != nil {
		return nil, err
	}

	agInfo := s.CatBallStrengthArmorGirlInfoWithEquip(uid, tpl, equipID)
	if agInfo == nil {
		return nil, ErrCatBallNoProblem
	}
	return agInfo, nil
}
