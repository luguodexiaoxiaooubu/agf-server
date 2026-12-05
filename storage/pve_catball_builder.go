package storage

// ============================================================================
// t5 日常作战：猫球难题（Catballproblem*）视图与战斗规格组装层
// （由原 pve_catball.go 拆分：state / builder / actions）
// ============================================================================

import (
	"sort"
	"time"

	"google.golang.org/protobuf/proto"
	"server/config"
	"server/game"
	"server/model"
	"server/pb"
)

// ---------------------------------------------------------------------------
// 视图组装（2005 / 各 S2C 的 newGroupIndo 共用）
// ---------------------------------------------------------------------------

// BuildCatBallGroupPB 把存档进度 + 配表装配成 2005 的 catBallGroup。
//
// 字段真源（client_dump/protos/CatBallProblemData.proto:4-14）：
//
//	id(1) curProblemId(2) winCount(3) catBallProblemList(4) selectAGIdInfoList(5)
//	levelAgIdInfoList(6) usedAgIdList(7) problem(8) challengeNum(9)
func (s *Store) BuildCatBallGroupPB(uid int32) *pb.CatBallProblemGroup {
	cfg := config.GetConfigManager()
	s.mu.RLock()
	defer s.mu.RUnlock()

	pve := s.playerPveStates[uid]
	if pve == nil || pve.CatBall == nil {
		// 早退（冷态/未迁移）也必须显式带 CurProblemId：
		// 客户端 PveDataManager.lua:204-208 只在 catBallGroup.curProblemId 非空时
		// 才整块 SetCatBallGroup，缺字段＝整块丢弃，随后 320003 的 SetCurProblem
		// 静默失效、编队面板解引用 nil（实机表现为「猫球打不了」）。
		// 取值与 newDefaultCatBall 一致：默认玩法组的起始关，语义上等于「当前关」。
		groupID := cfg.CatballDefaultGroupID()
		var startProblemID int32
		if group, ok := cfg.GetCatballGroup(groupID); ok && group != nil {
			startProblemID = group.Start
		}
		return &pb.CatBallProblemGroup{
			Id:                 proto.Int32(groupID),
			CurProblemId:       proto.Int32(startProblemID),
			CatBallProblemList: []*pb.CatBallProblemInfo{},
			SelectAGIdInfoList: []int32{},
			LevelAgIdInfoList:  []*pb.LevelAgIdInfo{},
			UsedAgIdList:       []int32{},
			ChallengeNum:       proto.Int32(0),
		}
	}
	cb := pve.CatBall
	groupID := cb.GroupID
	if groupID == 0 {
		groupID = cfg.CatballDefaultGroupID()
	}
	group, _ := cfg.GetCatballGroup(groupID)

	out := &pb.CatBallProblemGroup{
		Id:                 proto.Int32(groupID),
		CurProblemId:       proto.Int32(cb.CurProblemID),
		WinCount:           proto.Int32(cb.WinCount),
		CatBallProblemList: []*pb.CatBallProblemInfo{},
		SelectAGIdInfoList: append([]int32{}, cb.SelectedAGs...),
		LevelAgIdInfoList:  []*pb.LevelAgIdInfo{},
		UsedAgIdList:       append([]int32{}, cb.UsedAGs...),
		ChallengeNum:       proto.Int32(cb.ChallengeNum),
	}
	if out.SelectAGIdInfoList == nil {
		out.SelectAGIdInfoList = []int32{}
	}
	if out.UsedAgIdList == nil {
		out.UsedAgIdList = []int32{}
	}

	// 1) 关卡网格：CatballproblemgroupData.leves 是关卡 id 列表，按配表顺序下发。
	//    isUnlock：首关默认解锁；后续关卡需前一关曾全胜通关（catBallFlagProblemCleared），
	//    或者已是当前进行关/已通关。
	//    canSkip ：已解锁、未处于本轮中途且今日仍有挑战次数（具体扣券校验在 320007）。
	limit := catBallChallengeLimit(group, cb)
	hasTimes := cb.ChallengeNum < limit
	probs := cfg.CatballProblems(groupID)
	prevCleared := true
	for idx, pid := range probs {
		if pid == nil {
			continue
		}
		lv := cb.Levels[pid.ID]
		cleared := catBallProblemIsCleared(lv)
		unlock := idx == 0 || prevCleared || cleared || pid.ID == cb.CurProblemID
		roundInProgress := catBallRoundInProgress(lv)
		canSkip := unlock && hasTimes && !roundInProgress && !catBallRoundFinished(lv)
		out.CatBallProblemList = append(out.CatBallProblemList, &pb.CatBallProblemInfo{
			Id:       proto.Int32(pid.ID),
			IsUnlock: proto.Bool(unlock),
			CanSkip:  proto.Bool(canSkip),
		})
		prevCleared = cleared
	}

	// 2) 当前关的三档评价（levelAgIdInfoList）：state 1=胜 2=负 0=未打。
	//    当 curProblemId==0（如 ExtraBuy 重置选关态）时下发 1..3 state=0，使客户端
	//    ShowFightPanel 判 isFinish=false 而展示"前往"，而不是误弹购买次数提示。
	cur := cfgCatBallProblem(cfg, cb.CurProblemID)
	if cur != nil {
		var lv *model.PlayerCatBallLevelAG
		if cb.Levels != nil {
			lv = cb.Levels[cur.ID]
		}
		for i := int32(1); i <= catballLevelCount; i++ {
			st := int32(0)
			if sts, ok := catBallLevelState(lv, i); ok {
				st = sts
			}
			var subAGs []int32
			if cb.Levels != nil {
				if sub := cb.Levels[catBallSublevelAGKey(cur.ID, i)]; sub != nil && len(sub.AGIDs) > 0 {
					subAGs = append([]int32(nil), sub.AGIDs...)
				}
			}
			if subAGs == nil {
				subAGs = []int32{}
			}
			out.LevelAgIdInfoList = append(out.LevelAgIdInfoList, &pb.LevelAgIdInfo{
				LevelId:  proto.Int32(i),
				AgIdList: subAGs,
				State:    proto.Int32(st),
			})
		}
	} else {
		for i := int32(1); i <= catballLevelCount; i++ {
			out.LevelAgIdInfoList = append(out.LevelAgIdInfoList, &pb.LevelAgIdInfo{
				LevelId:  proto.Int32(i),
				AgIdList: []int32{},
				State:    proto.Int32(0),
			})
		}
	}

	return out
}

func catBallEquipBonusAndSuitBuffs(equipID int32) (map[int32]int32, []int32) {
	if equipID <= 0 {
		return nil, nil
	}
	cfgMgr := config.GetConfigManager()
	eq, ok := cfgMgr.GetCatballEquip(equipID)
	if !ok || eq == nil || len(eq.PropID) != 5 {
		return nil, nil
	}
	bonus := map[int32]int32{}
	var suitBuffs []int32

	// propId[0..1] = 两套 EquipsuitData 套装 id
	for i := 0; i < 2; i++ {
		suitID := eq.PropID[i]
		if suitID <= 0 {
			continue
		}
		suit, ok := cfgMgr.GetEquipSuit(suitID)
		if !ok || suit == nil || len(suit.PropVal) == 0 {
			continue
		}
		if suit.Prop == "buff" {
			suitBuffs = append(suitBuffs, suit.PropVal[0])
			continue
		}
		if enum, ok := config.PropStringEnum[suit.Prop]; ok && enum > 0 {
			bonus[enum] += suit.PropVal[0]
		}
	}

	// 左三件（武器/引擎/装甲）标准 6★+15 基础主属性 + propId[2..4] 右三件主属性。
	bonus[1] += 98  // atk
	bonus[3] += 493 // hp
	bonus[2] += 56  // def
	for i := 2; i < 5; i++ {
		enum := eq.PropID[i]
		switch enum {
		case 1: // atk
			bonus[enum] += 98
		case 2: // def
			bonus[enum] += 56
		case 3: // hp
			bonus[enum] += 493
		case 4: // spd
			bonus[enum] += 40
		case 5: // crit
			bonus[enum] += 500
		case 6: // cMul
			bonus[enum] += 600
		case 7, 8: // acc, res
			bonus[enum] += 500
		case 14, 15, 16: // atkVary, defVary, hpVary
			bonus[enum] += 450
		case 17: // spdVary
			bonus[enum] += 150
		}
	}
	return bonus, suitBuffs
}

type CatBallBattleUnitSpec struct {
	Position   int32
	StrengthID int32
	EquipID    int32
	AgInfo     *pb.ArmorGirlInfo
	SuitBuffs  []int32
	Weapon     *model.ArmorGirlWeapon
	CatBall    *model.SuperCatBall
}

// catBallBuildUnitLocked 按模板 + 装备 + 玩家超级猫球（若有）构造模型、面板与战斗附加依赖。
// 调用方须持有 s.mu（RLock 或 Lock），且提前调过 ensureSuperCatBallsMigrated。
func (s *Store) catBallBuildUnitLocked(uid int32, tpl *config.CatballStrengthConfig, owned *model.ArmorGirl, equipID int32, includePlayerBall bool, now int64) (*pb.ArmorGirlInfo, []int32, *model.ArmorGirlWeapon, *model.SuperCatBall, int32, int32, int32) {
	if tpl == nil {
		return nil, nil, nil, nil, 0, 0, 0
	}
	cfgMgr := config.GetConfigManager()
	resolvedEquip := catBallResolveEquipID(tpl, equipID)
	bonus, suitBuffs := catBallEquipBonusAndSuitBuffs(resolvedEquip)

	guid := tpl.ID
	fashionID := int32(0)
	var scb *model.SuperCatBall
	if len(tpl.CatBall) > 0 && tpl.CatBall[0] > 0 {
		scb = &model.SuperCatBall{
			TableID:  tpl.CatBall[0],
			Enhanced: tpl.CatBallLevel,
		}
	}
	if owned != nil {
		guid = owned.GUID
		fashionID = owned.FashionID
		if includePlayerBall && scb == nil && uid > 0 {
			if bound := s.superCatBallByAgIDNoLock(uid, owned.GUID); bound != nil {
				scb = bound
			}
		}
	}

	var skills []*model.ArmorGirlSkill
	if agCfg, ok := cfgMgr.GetArmorGirl(tpl.AGid); ok && agCfg != nil {
		for idx, sid := range agCfg.SkillInfo {
			lv := int32(1)
			if idx < len(tpl.SkillLevel) && tpl.SkillLevel[idx] > 0 {
				lv = tpl.SkillLevel[idx]
			}
			skills = append(skills, &model.ArmorGirlSkill{
				ID:         sid,
				Level:      lv,
				UpdateTime: "0",
			})
		}
	}
	if steps := config.SPRankSkillSteps(tpl.AGid, tpl.Rank); len(steps) > 0 {
		for _, step := range steps {
			for _, sk := range skills {
				if sk != nil && sk.ID == step[0] {
					sk.ID = step[1]
				}
			}
		}
	}

	weaponID, levelID, levelUnlockID := cfgMgr.ResolveCatballExclusiveWeapon(tpl.AGid, tpl.Exclusive)
	var weaponW *model.ArmorGirlWeapon
	if weaponID > 0 && levelID > 0 {
		weaponW = &model.ArmorGirlWeapon{
			ID:            guid,
			WeaponID:      weaponID,
			LevelID:       levelID,
			LevelUnlockID: levelUnlockID,
		}
	}

	lvVal := tpl.Level
	if lvVal <= 0 {
		lvVal = 60
	}
	starVal := tpl.Star
	if starVal <= 0 {
		starVal = 6
	}
	synthetic := &model.ArmorGirl{
		GUID:       guid,
		TableID:    tpl.AGid,
		Level:      lvVal,
		Star:       starVal,
		AwakeLevel: tpl.Awake,
		Rank:       tpl.Rank,
		FashionID:  fashionID,
		IsLock:     true,
		Skills:     skills,
		GetTime:    now,
		UpdateTime: "0",
	}
	if scb != nil && scb.ID != 0 {
		synthetic.SuperCatBallId = scb.ID
	}
	deps := game.AttrDeps{
		Bonus:           bonus,
		SuperCatBall:    scb,
		ExclusiveWeapon: game.WeaponPanelBonus(tpl.AGid, weaponW),
	}
	info := game.BuildArmorGirlInfo(synthetic, deps)
	return info, suitBuffs, weaponW, scb, weaponID, levelID, levelUnlockID
}

// catBallEquipAGFromStrengthLocked 用猫球战姬模板（CatballproblemstrengthData）造一条完整 EquipAGInfo。
func (s *Store) catBallEquipAGFromStrengthLocked(uid int32, cb *model.PlayerCatBall, tpl *config.CatballStrengthConfig, ag *model.ArmorGirl, includePlayerBall bool, now int64) *pb.EquipAGInfo {
	if tpl == nil {
		return nil
	}
	savedEquip := catBallSavedEquipLocked(cb, tpl.ID)
	equipID := catBallResolveEquipID(tpl, savedEquip)
	if equipID == 0 {
		return nil
	}
	info, _, _, scb, weaponID, levelID, levelUnlockID := s.catBallBuildUnitLocked(uid, tpl, ag, equipID, includePlayerBall, now)
	if info == nil || info.GetTableId() == 0 {
		return nil
	}
	catBallID := int32(0)
	catBallLv := int32(0)
	if scb != nil && scb.TableID > 0 {
		catBallID = scb.TableID
		catBallLv = scb.Enhanced
	}
	return &pb.EquipAGInfo{
		EquipId:       proto.Int32(equipID),
		CatBallId:     proto.Int32(catBallID),
		CatBallLevel:  proto.Int32(catBallLv),
		LevelId:       proto.Int32(levelID),
		WeaponId:      proto.Int32(weaponID),
		LevelUnlockId: proto.Int32(levelUnlockID),
		StrengthId:    proto.Int32(tpl.ID),
		AgInfo:        info,
		EquipIdList:   catBallEquipPresetList(tpl),
	}
}

func catBallHasAGConflict(chosen []*config.CatballStrengthConfig, candAGID int32) bool {
	if candAGID <= 0 {
		return true
	}
	cfgMgr := config.GetConfigManager()
	var candMeta *config.CatballAGConfig
	for _, entry := range cfgMgr.CatballAGs() {
		if entry != nil && entry.AGid == candAGID {
			candMeta = entry
			break
		}
	}
	for _, existing := range chosen {
		if existing == nil {
			continue
		}
		if existing.AGid == candAGID {
			return true
		}
		if candMeta != nil {
			for _, banned := range candMeta.BanAG {
				if banned == existing.AGid {
					return true
				}
			}
		}
		for _, entry := range cfgMgr.CatballAGs() {
			if entry != nil && entry.AGid == existing.AGid {
				for _, banned := range entry.BanAG {
					if banned == candAGID {
						return true
					}
				}
				break
			}
		}
	}
	return false
}

// catBallPickEnemyTemplatesLocked 为指定猫球难题挑选并持久化 4 名不冲突的敌方模板（需持写锁或已缓存）。
func catBallPickEnemyTemplates(cfgMgr *config.ConfigManager, cb *model.PlayerCatBall, problem *config.CatballProblemConfig) []*config.CatballStrengthConfig {
	if problem == nil {
		return nil
	}
	tpls := cfgMgr.CatballStrengthsByType(problem.Strength)
	if len(tpls) == 0 {
		return nil
	}
	// 优先读取已缓存的该关敌方阵容（保证 320003 预览与 6013 战斗同源）。
	cacheKey := catBallEnemyLineupBaseKey - problem.ID
	if cb != nil && cb.Levels != nil {
		if rec := cb.Levels[cacheKey]; rec != nil && len(rec.AGIDs) > 0 {
			cached := make([]*config.CatballStrengthConfig, 0, len(rec.AGIDs))
			for _, sid := range rec.AGIDs {
				if tpl, ok := cfgMgr.GetCatballStrength(sid); ok && tpl != nil {
					cached = append(cached, tpl)
				}
			}
			if len(cached) > 0 {
				return cached
			}
		}
	}
	start := 0
	if problem.ID > 1 {
		start = ((int(problem.ID) - 1) * 4) % len(tpls)
	}
	out := make([]*config.CatballStrengthConfig, 0, 4)
	for offset := 0; offset < len(tpls) && len(out) < 4; offset++ {
		tpl := tpls[(start+offset)%len(tpls)]
		if tpl == nil || catBallResolveEquipID(tpl, 0) == 0 {
			continue
		}
		if catBallHasAGConflict(out, tpl.AGid) {
			continue
		}
		out = append(out, tpl)
	}
	return out
}

// catBallEnemyBeans 取当前关的敌方预览（levelAGBeans）。
//
// 真源：CatballproblemData.strength（1/2/3）对应 CatballproblemstrengthData.type，
// 选出 4 名互不 banAg 冲突的敌方预设战姬。
func (s *Store) catBallEnemyBeansLocked(cb *model.PlayerCatBall, problem *config.CatballProblemConfig, now int64) []*pb.EquipAGInfo {
	cfgMgr := config.GetConfigManager()
	if problem == nil {
		return []*pb.EquipAGInfo{}
	}
	tpls := catBallPickEnemyTemplates(cfgMgr, cb, problem)
	out := make([]*pb.EquipAGInfo, 0, len(tpls))
	for _, tpl := range tpls {
		if bean := s.catBallEquipAGFromStrengthLocked(0, nil, tpl, nil, false, now); bean != nil {
			out = append(out, bean)
		}
	}
	return out
}

// catBallPlayerBeansLocked 取玩家可选战姬（playerSelectAgBaens）。
//
// 口径：对齐 CatballproblemgroupData.partakeLimit1/2/3（6/3/3）与 CatballproblemagData_Xls：
//  1. 优先收入玩家自己持有的同名战姬（按战力降序），遵守 banAg 互斥；
//  2. 若高/中/低星稀有度档位不足 partakeLimit1/2/3，则从 CatballproblemagData_Xls
//     按配表池补足（不再硬截 4 只），保证 3 个子关有足够可用战姬。
func (s *Store) catBallPlayerBeansLocked(uid int32, cb *model.PlayerCatBall, group *config.CatballGroupConfig, problem *config.CatballProblemConfig, now int64) []*pb.EquipAGInfo {
	cfgMgr := config.GetConfigManager()
	if problem == nil {
		return []*pb.EquipAGInfo{}
	}
	byTable := map[int32]*config.CatballStrengthConfig{}
	for _, tpl := range cfgMgr.CatballStrengthsByType(problem.Strength) {
		if tpl == nil {
			continue
		}
		if _, ok := byTable[tpl.AGid]; !ok {
			byTable[tpl.AGid] = tpl
		}
	}
	if len(byTable) == 0 {
		return []*pb.EquipAGInfo{}
	}

	limit1, limit2, limit3 := int32(6), int32(3), int32(3)
	if group != nil {
		if group.PartakeLimit1 > 0 {
			limit1 = group.PartakeLimit1
		}
		if group.PartakeLimit2 > 0 {
			limit2 = group.PartakeLimit2
		}
		if group.PartakeLimit3 > 0 {
			limit3 = group.PartakeLimit3
		}
	}

	var ags []*model.ArmorGirl
	for _, ag := range s.playerArmorGirls[uid] {
		if ag != nil {
			ags = append(ags, ag)
		}
	}
	sort.Slice(ags, func(i, j int) bool {
		if ags[i].CurPower != ags[j].CurPower {
			return ags[i].CurPower > ags[j].CurPower
		}
		return ags[i].GUID < ags[j].GUID
	})

	chosen := make([]*config.CatballStrengthConfig, 0, limit1+limit2+limit3)
	out := make([]*pb.EquipAGInfo, 0, limit1+limit2+limit3)
	var cnt1, cnt2, cnt3 int32
	rareBucket := func(agTableID int32) int {
		if meta, ok := cfgMgr.GetArmorGirl(agTableID); ok && meta != nil {
			if meta.Rare > 4 {
				return 1
			}
			if meta.Rare > 3 {
				return 2
			}
			return 3
		}
		for _, entry := range cfgMgr.CatballAGs() {
			if entry != nil && entry.AGid == agTableID {
				if entry.Rare > 4 {
					return 1
				}
				if entry.Rare > 3 {
					return 2
				}
				return 3
			}
		}
		return 3
	}
	addCount := func(bucket int) {
		switch bucket {
		case 1:
			cnt1++
		case 2:
			cnt2++
		default:
			cnt3++
		}
	}

	// 1. 先加玩家持有战姬（不截断，只要不与已选 banAg 冲突）
	for _, ag := range ags {
		tpl, ok := byTable[ag.TableID]
		if !ok || catBallHasAGConflict(chosen, tpl.AGid) {
			continue
		}
		if bean := s.catBallEquipAGFromStrengthLocked(uid, cb, tpl, ag, true, now); bean != nil {
			chosen = append(chosen, tpl)
			out = append(out, bean)
			addCount(rareBucket(tpl.AGid))
		}
	}

	// 2. 从 CatballproblemagData_Xls 补足各稀有度档位至 partakeLimit1/2/3
	for _, entry := range cfgMgr.CatballAGs() {
		if entry == nil {
			continue
		}
		if cnt1 >= limit1 && cnt2 >= limit2 && cnt3 >= limit3 {
			break
		}
		tpl, ok := byTable[entry.AGid]
		if !ok || catBallHasAGConflict(chosen, tpl.AGid) {
			continue
		}
		bucket := rareBucket(tpl.AGid)
		if (bucket == 1 && cnt1 >= limit1) || (bucket == 2 && cnt2 >= limit2) || (bucket == 3 && cnt3 >= limit3) {
			continue
		}
		if bean := s.catBallEquipAGFromStrengthLocked(uid, cb, tpl, nil, false, now); bean != nil {
			chosen = append(chosen, tpl)
			out = append(out, bean)
			addCount(bucket)
		}
	}
	return out
}

// BuildCatBallProblem 组装 GetCurProblem_S2C.problem（客户端编队面板的唯一数据源）。
func (s *Store) BuildCatBallProblem(uid int32, groupID, problemID int32) *pb.Problem {
	s.ensureSuperCatBallsMigrated(uid)
	cfgMgr := config.GetConfigManager()
	now := time.Now().Unix()

	s.mu.RLock()
	defer s.mu.RUnlock()

	pve := s.playerPveStates[uid]
	var cb *model.PlayerCatBall
	if pve != nil {
		cb = pve.CatBall
	}
	if problemID == 0 && cb != nil {
		problemID = cb.CurProblemID
	}
	problem := cfgCatBallProblem(cfgMgr, problemID)
	if problem == nil {
		return nil
	}
	var lv *model.PlayerCatBallLevelAG
	if cb != nil && cb.Levels != nil {
		lv = cb.Levels[problemID]
	}
	curLevel := CatBallCurLevelID(lv)
	if groupID == 0 && cb != nil {
		groupID = cb.GroupID
	}
	if groupID == 0 {
		groupID = cfgMgr.CatballDefaultGroupID()
	}
	group, _ := cfgMgr.GetCatballGroup(groupID)
	return &pb.Problem{
		GroupId:             proto.Int32(groupID),
		ProblemId:           proto.Int32(problem.ID),
		CurLevelId:          proto.Int32(curLevel),
		LevelAGBeans:        s.catBallEnemyBeansLocked(cb, problem, now),
		PlayerSelectAgBaens: s.catBallPlayerBeansLocked(uid, cb, group, problem, now),
	}
}

func (s *Store) BuildCatBallBattleSpecs(uid int32, sectionID int32) (playerSpecs, enemySpecs []*CatBallBattleUnitSpec, problemID int32) {
	s.ensureSuperCatBallsMigrated(uid)
	cfgMgr := config.GetConfigManager()
	now := time.Now().Unix()

	s.mu.RLock()
	defer s.mu.RUnlock()

	pve := s.playerPveStates[uid]
	if pve == nil || pve.CatBall == nil {
		return nil, nil, 0
	}
	cb := pve.CatBall
	pid := sectionID
	if pid <= 0 {
		pid = cb.CurProblemID
	}
	problem := cfgCatBallProblem(cfgMgr, pid)
	if problem == nil {
		return nil, nil, 0
	}
	problemID = problem.ID
	ownedByTable := catBallOwnedAGMapLocked(s.playerArmorGirls[uid])

	if active := cb.Levels[catBallActiveSquadKey]; active != nil && len(active.AGIDs) >= 3 {
		for i := 0; i+2 < len(active.AGIDs); i += 3 {
			pos := active.AGIDs[i]
			strengthID := active.AGIDs[i+1]
			equipID := active.AGIDs[i+2]
			tpl, ok := cfgMgr.GetCatballStrength(strengthID)
			if !ok || tpl == nil {
				continue
			}
			if pos <= 0 {
				pos = int32(len(playerSpecs) + 1)
			}
			owned := ownedByTable[tpl.AGid]
			info, suitBuffs, weaponW, scb, _, _, _ := s.catBallBuildUnitLocked(uid, tpl, owned, equipID, true, now)
			if info == nil {
				continue
			}
			playerSpecs = append(playerSpecs, &CatBallBattleUnitSpec{
				Position:   pos,
				StrengthID: strengthID,
				EquipID:    catBallResolveEquipID(tpl, equipID),
				AgInfo:     info,
				SuitBuffs:  suitBuffs,
				Weapon:     weaponW,
				CatBall:    scb,
			})
		}
	}

	enemyTpls := catBallPickEnemyTemplates(cfgMgr, cb, problem)
	for idx, tpl := range enemyTpls {
		if tpl == nil {
			continue
		}
		info, suitBuffs, weaponW, scb, _, _, _ := s.catBallBuildUnitLocked(0, tpl, nil, 0, false, now)
		if info == nil {
			continue
		}
		enemySpecs = append(enemySpecs, &CatBallBattleUnitSpec{
			Position:   int32(idx + 1),
			StrengthID: tpl.ID,
			EquipID:    catBallResolveEquipID(tpl, 0),
			AgInfo:     info,
			SuitBuffs:  suitBuffs,
			Weapon:     weaponW,
			CatBall:    scb,
		})
	}
	return playerSpecs, enemySpecs, problemID
}

// CatBallGetCurProblem 处理 320003：设定/返回当前关卡。
//
// 客户端 UICatBallProblemCtrl.lua:654-658 只在 errorCode==Success 时打开编队面板，
// 回包的 Problem 决定编队面板的全部参数（groupData.problemId/curLevelId/levelAGBeans…）。

// ---------------------------------------------------------------------------
// 320000 / 320001：猫球编队的单条战姬详情与装备保存
// ---------------------------------------------------------------------------

// CatBallStrengthArmorGirlInfoWithEquip 按猫球战姬模板 + 指定猫球装备方案造一份完整 ArmorGirlInfo。
func (s *Store) CatBallStrengthArmorGirlInfoWithEquip(uid int32, tpl *config.CatballStrengthConfig, equipID int32) *pb.ArmorGirlInfo {
	if tpl == nil {
		return nil
	}
	if uid > 0 {
		s.ensureSuperCatBallsMigrated(uid)
	}
	now := time.Now().Unix()

	s.mu.RLock()
	defer s.mu.RUnlock()

	var owned *model.ArmorGirl
	if uid > 0 {
		owned = catBallOwnedAGMapLocked(s.playerArmorGirls[uid])[tpl.AGid]
	}
	if equipID == 0 && uid > 0 {
		if pve := s.playerPveStates[uid]; pve != nil && pve.CatBall != nil {
			equipID = catBallSavedEquipLocked(pve.CatBall, tpl.ID)
		}
	}
	info, _, _, _, _, _, _ := s.catBallBuildUnitLocked(uid, tpl, owned, equipID, uid > 0, now)
	return info
}
