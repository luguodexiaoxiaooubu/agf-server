package storage

import (
	"server/config"
	"server/model"
)

// 活动关（活动章）进度的独立容器（t54）。
//
// 真源：TimeeventchapterData_Xls.sections —— 活动章节 4501/4502/4503…各自的关卡序列。
// 活动关 id（1640xxxx / 164011xx / 1650xxxx）与主线关同属 SectionData_Xls，但**绝不能**
// 落进 Chapters[主线章].Sections：12003 活动面板按活动章节读进度，主线章节面板按
// ChapterData 读进度，共用一张表就会互相污染（旧形态：活动关被写进 30010001）。
//
// 本文件提供四件事：
//  1. activitySectionChapter：活动关 -> 所属活动章节 id（落账时定 ChapterID）；
//  2. activitySectionOrder：活动章节 -> 关卡顺序（配表 sections，保序去重）；
//  3. ensureActivitySectionsLocked：**懒展开**落账——只建当前关与其后到第一个战斗关
//     之间的节点（含剧情关，unlockNextSection 要穿过去），让解锁链能继续推进；
//  4. activityChapterView：把容器包成章节视图，复用 recount/unlock/下发同一套代码。

// activitySectionChapter 返回该 section 所属的活动章节 id（非活动关返回 false）。
func activitySectionChapter(sectionID int32) (int32, bool) {
	if sectionID <= 0 {
		return 0, false
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return 0, false
	}
	return cfg.ActivityChapterOfSection(sectionID)
}

// activitySectionOrder 返回活动章节的关卡顺序（配表顺序，去重）。
func activitySectionOrder(chapterID int32) ([]int32, bool) {
	cfg := config.GetConfigManager()
	if cfg == nil {
		return nil, false
	}
	ch, ok := cfg.GetActivityChapter(chapterID)
	if !ok || ch == nil || len(ch.Sections) == 0 {
		return nil, false
	}
	out := make([]int32, 0, len(ch.Sections))
	seen := make(map[int32]bool, len(ch.Sections))
	for _, id := range ch.Sections {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// sectionInMainChapters 判断某关是否已挂在某个主线章的 Sections 里。
//
// t54 的「不泛扩迁移」：t53 之前把活动关写进了主线章（30010001），这类历史记录
// 保持原位可读（GetPlayerSection 先查 Chapters），**不**复制进活动容器——复制会
// 产生两条进度记录，一条改动另一条不知道，玩家会看到状态回跳。
func sectionInMainChapters(pve *model.PlayerPveState, sectionID int32) bool {
	if pve == nil {
		return false
	}
	for _, ch := range pve.Chapters {
		if ch == nil {
			continue
		}
		if _, ok := ch.Sections[sectionID]; ok {
			return true
		}
	}
	return false
}

// ensureActivitySectionsLocked 懒展开活动章进度（幂等；调用方已持 s.mu 写锁）。
//
// 只落三类节点：当前关（Unlock）、其后到第一个战斗关之间的剧情关（Lock）与那个
// 战斗关（Lock）。理由：
//   - 整章播种会把玩家从未碰过的活动关也materialize成 Lock，历史污染样本
//     （如 16400102）就被容器「自动收编」，与 t54「不泛扩迁移」相悖；
//   - unlockNextSection 遇到 map 里缺格的节点会直接 break，所以下一格必须存在；
//     剧情关还要连续预置，否则链断在剧情格上。
//
// 预置的下一关置 Lock（不是 Unlock）：失败结算调用本函数时不能把下一关放开，
// 点亮下一关由 unlockNextSection 在胜利分支完成。
func ensureActivitySectionsLocked(pve *model.PlayerPveState, chapterID, currentID int32, now int64) {
	if pve == nil || chapterID <= 0 {
		return
	}
	if pve.ActivitySections == nil {
		pve.ActivitySections = make(map[int32]*model.PlayerSection)
	}
	order, ok := activitySectionOrder(chapterID)
	if !ok {
		// 配表缺失（单测未加载 config）：只保底建当前关，绝不猜顺序。
		order = []int32{currentID}
	}
	has := func(secID int32) bool {
		_, exists := pve.ActivitySections[secID]
		return exists
	}
	seed := func(secID int32, state model.SectionState) {
		if secID <= 0 || has(secID) || sectionInMainChapters(pve, secID) {
			return
		}
		pve.ActivitySections[secID] = &model.PlayerSection{
			SectionID: secID,
			ChapterID: chapterID,
			State:     state,
			Stars:     initSectionStars(secID),
			UpdatedAt: now,
		}
	}

	seed(currentID, model.SectionStateUnlock)

	idx := -1
	for i, id := range order {
		if id == currentID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	cfgMgr := config.GetConfigManager()
	inOrder := make(map[int32]bool, len(order))
	for _, id := range order {
		if id > 0 {
			inOrder[id] = true
		}
	}
	seedPlotLock := func(secID int32, state model.SectionState) {
		if cfgMgr == nil {
			return
		}
		secCfg, ok := cfgMgr.GetSection(secID)
		if !ok || secCfg == nil || secCfg.PlotLock <= 0 || !inOrder[secCfg.PlotLock] {
			return
		}
		plotCfg, pok := cfgMgr.GetSection(secCfg.PlotLock)
		if !pok || plotCfg == nil || (plotCfg.Chapter != 0 && plotCfg.Chapter != chapterID) {
			return
		}
		if curPlot, exists := pve.ActivitySections[plotCfg.ID]; !exists || curPlot == nil {
			seed(plotCfg.ID, state)
		} else if state == model.SectionStateUnlock && curPlot.State == model.SectionStateLock {
			curPlot.State = model.SectionStateUnlock
			curPlot.UpdatedAt = now
		}
	}
	if curSec := pve.ActivitySections[currentID]; curSec != nil && curSec.State != model.SectionStateLock {
		seedPlotLock(currentID, model.SectionStateUnlock)
	}
	for j := idx + 1; j < len(order); j++ {
		nextID := order[j]
		if !has(nextID) && sectionInMainChapters(pve, nextID) {
			// 旧记录挂在线章节里：不复制、也不越过它推进（进度以旧记录为准）。
			break
		}
		seed(nextID, model.SectionStateLock)
		seedPlotLock(nextID, model.SectionStateLock)
		if curNext := pve.ActivitySections[nextID]; curNext != nil && curNext.State != model.SectionStateLock {
			seedPlotLock(nextID, model.SectionStateUnlock)
		}
		if !isPlotSection(cfgMgr, nextID) {
			break
		}
	}
	propagateSameChapterPlotLocksLocked(
		pve.ActivitySections,
		chapterID,
		order,
		now,
		true,
		func(secID int32) bool { return sectionInMainChapters(pve, secID) },
	)
}

// activityChapterView 把活动容器包成「章节视图」，供 unlockNextSection / BuildChapterInfoPB 复用。
// 只共享 Sections 这张 map（值为指针，就地更新即生效）；StarCount/LastSectionID 落在
// 视图上——活动章没有独立的 PlayerChapter 记录，这两个字段对客户端无意义。
func activityChapterView(pve *model.PlayerPveState, chapterID int32, now int64) *model.PlayerChapter {
	if pve == nil || chapterID <= 0 {
		return nil
	}
	return &model.PlayerChapter{
		ChapterID: chapterID,
		Sections:  pve.ActivitySections,
		UpdatedAt: now,
	}
}

func isNonActivityBattleType(battleType int32) bool {
	switch battleType {
	case weeklyBossBattleType, 2, 3, 4, 5, 7, 19:
		return true
	default:
		return false
	}
}

// activityModeInfo resolves whether sectionID belongs to an activity mode (chapter or sub-table).
// It never hijacks mainline or non-activity daily modes.
func activityModeInfo(sectionID, activeSubID, battleType int32) (chapterID int32, sourceTable string, isActivity bool) {
	if sectionID <= 0 || isNonActivityBattleType(battleType) {
		return 0, "", false
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return 0, "", false
	}
	if chID, ok := cfg.ActivityChapterOfSection(sectionID); ok {
		return chID, "SectionData", true
	}
	if meta, ok := cfg.ResolveActivitySectionMeta(sectionID, activeSubID); ok && meta != nil {
		if meta.SourceTable != "SectionData" || battleType == 9 {
			return meta.ChapterID, meta.SourceTable, true
		}
	}
	return 0, "", false
}

func unlockConditionMatchesSection(conds, param1 []int32, clearedID int32) bool {
	if clearedID <= 0 {
		return false
	}
	for i, c := range conds {
		if c == 3 && i < len(param1) && param1[i] == clearedID {
			return true
		}
	}
	if len(conds) > 0 && conds[0] == 3 && len(param1) > 0 && param1[0] == clearedID {
		return true
	}
	return false
}

// unlockNextActivityModeSectionLocked unlocks subsequent stage(s) in Boss/Tower/NOContinuous/TicketBoss groups.
func unlockNextActivityModeSectionLocked(pve *model.PlayerPveState, cfg *config.ConfigManager, sourceTable string, clearedID int32, now int64) {
	if pve == nil || cfg == nil || clearedID <= 0 {
		return
	}
	if pve.ActivitySections == nil {
		pve.ActivitySections = make(map[int32]*model.PlayerSection)
	}
	ensureUnlocked := func(nextID, chapterID int32) {
		if nextID <= 0 {
			return
		}
		sec := pve.ActivitySections[nextID]
		if sec == nil {
			pve.ActivitySections[nextID] = &model.PlayerSection{
				SectionID: nextID,
				ChapterID: chapterID,
				State:     model.SectionStateUnlock,
				Stars:     initSectionStars(nextID),
				UpdatedAt: now,
			}
			return
		}
		if sec.State == model.SectionStateLock {
			sec.State = model.SectionStateUnlock
			sec.UpdatedAt = now
		}
	}

	switch sourceTable {
	case "TimeeventunchainedsectionData":
		for _, gid := range cfg.AllUnchainedSectionGroupIDs() {
			grp, ok := cfg.GetUnchainedSectionGroup(gid)
			if !ok || grp == nil {
				continue
			}
			for i, lvlID := range grp.Levels {
				if lvlID == clearedID && i+1 < len(grp.Levels) {
					ensureUnlocked(grp.Levels[i+1], grp.ID)
				}
				if u, uok := cfg.GetUnchainedSection(lvlID); uok && u != nil && unlockConditionMatchesSection(u.UnlockCondition, u.UnlockParam1, clearedID) {
					ensureUnlocked(lvlID, grp.ID)
				}
			}
		}
	case "TimeeventbossbattleData":
		for _, gid := range cfg.AllActivityBossGroupIDs() {
			grp, ok := cfg.GetActivityBossGroup(gid)
			if !ok || grp == nil {
				continue
			}
			found := false
			for _, lvlID := range grp.Levels {
				if lvlID == clearedID {
					found = true
					break
				}
			}
			if !found {
				continue
			}
			for _, lvlID := range grp.Levels {
				if b, bok := cfg.GetActivityBoss(lvlID); bok && b != nil && unlockConditionMatchesSection(b.UnlockCondition, b.UnlockParam1, clearedID) {
					ensureUnlocked(lvlID, grp.ID)
				}
			}
		}
	case "TimeeventspireData":
		for _, gid := range cfg.AllActivitySpireGroupIDs() {
			grp, ok := cfg.GetActivitySpireGroup(gid)
			if !ok || grp == nil {
				continue
			}
			for i, lvlID := range grp.Levels {
				if lvlID == clearedID && i+1 < len(grp.Levels) {
					ensureUnlocked(grp.Levels[i+1], grp.ID)
				}
				if sp, sok := cfg.GetActivitySpire(lvlID); sok && sp != nil && sp.UnlockID == clearedID {
					ensureUnlocked(lvlID, grp.ID)
				}
			}
		}
	case "TimeeventticketbossbattleData":
		for _, gid := range cfg.AllTicketBossGroupIDs() {
			grp, ok := cfg.GetTicketBossGroup(gid)
			if !ok || grp == nil {
				continue
			}
			for _, lvlID := range grp.Levels {
				if tb, tok := cfg.GetTicketBoss(lvlID); tok && tb != nil && unlockConditionMatchesSection(tb.UnlockCondition, tb.UnlockParam1, clearedID) {
					ensureUnlocked(lvlID, tb.ChaterID)
				}
			}
		}
	}
}

func (s *Store) isActivitySectionClearedLocked(pve *model.PlayerPveState, sectionID int32) bool {
	if pve == nil || sectionID <= 0 {
		return false
	}
	if sec := pve.ActivitySections[sectionID]; sec != nil && sec.State == model.SectionStatePass {
		return true
	}
	for _, ch := range pve.Chapters {
		if ch != nil && ch.Sections != nil {
			if sec := ch.Sections[sectionID]; sec != nil && sec.State == model.SectionStatePass {
				return true
			}
		}
	}
	return false
}

// CheckActivityModeEntry validates unlock prerequisites and remaining attempts for activity sub-mode stages.
// Returns 0 when allowed, or an ErrorEnum / Err code (e.g. 1006 Locked, 5022 InsufficientTimes).
func (s *Store) CheckActivityModeEntry(uid, sectionID, subID, battleType int32) int32 {
	if s == nil || uid <= 0 || sectionID <= 0 || isNonActivityBattleType(battleType) {
		return 0
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return 0
	}
	meta, ok := cfg.ResolveActivitySectionMeta(sectionID, subID)
	if !ok || meta == nil || meta.SourceTable == "SectionData" {
		return 0
	}
	bought := int32(0)
	if meta.SourceTable == "TimeeventticketbossbattleData" {
		bought = s.PurchaseCount(uid, 0, sectionID)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	pve := s.playerPveStates[uid]

	checkUnlock := func(conds, param1 []int32) bool {
		for i, c := range conds {
			if c == 3 && i < len(param1) && param1[i] > 0 {
				if !s.isActivitySectionClearedLocked(pve, param1[i]) {
					return false
				}
			}
		}
		return true
	}

	switch meta.SourceTable {
	case "TimeeventticketbossbattleData":
		tb, tok := cfg.GetTicketBoss(sectionID)
		if !tok || tb == nil {
			return 0
		}
		if !checkUnlock(tb.UnlockCondition, tb.UnlockParam1) {
			return 1006 // Err_Locked
		}
		if tb.IsLimited != 0 {
			used := int32(0)
			if pve != nil && pve.ActivitySections != nil {
				if sec := pve.ActivitySections[sectionID]; sec != nil {
					used = sec.UsedCount
				}
			}
			if tb.MaxBattleNum+bought-used <= 0 {
				return 5022 // ErrorEnum_InsufficientTimes
			}
		}
	case "TimeeventbossbattleData":
		if b, bok := cfg.GetActivityBoss(sectionID); bok && b != nil {
			if !checkUnlock(b.UnlockCondition, b.UnlockParam1) {
				return 1006
			}
		}
	case "TimeeventunchainedsectionData":
		if u, uok := cfg.GetUnchainedSection(sectionID); uok && u != nil {
			if !checkUnlock(u.UnlockCondition, u.UnlockParam1) {
				return 1006
			}
		}
	case "TimeeventspireData":
		if sp, sok := cfg.GetActivitySpire(sectionID); sok && sp != nil && sp.UnlockID > 0 {
			if !s.isActivitySectionClearedLocked(pve, sp.UnlockID) {
				return 1006
			}
		}
	}
	return 0
}

// CheckSectionEntryCost validates whether the player has enough stamina/currency/items for ItemcostData costID.
// Returns 0 when sufficient (or costID <= 0 / player missing), 5013 (NoPower) or 320002 (CostNotEnough) otherwise.
func (s *Store) CheckSectionEntryCost(uid, costID int32) int32 {
	if s == nil || uid <= 0 || costID <= 0 {
		return 0
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return 0
	}
	ag, err := config.GetAGGrowth()
	if err != nil || ag == nil {
		return 0
	}
	costCfg, ok := ag.ItemCost(costID)
	if !ok || costCfg == nil {
		return 0
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.players[uid] == nil {
		return 0
	}
	for _, mc := range costCfg.MoneyCost {
		if mc.ItemID <= 0 || mc.CostNum <= 0 {
			continue
		}
		if s.currencyBalanceLocked(uid, mc.ItemID) < mc.CostNum {
			if mc.ItemID == 1009 {
				return 5013 // ErrorEnum_NoPower
			}
			return 320002 // ErrorEnum_CostNotEnough
		}
	}
	for _, ic := range costCfg.ItemCost {
		if ic.ItemID <= 0 || ic.CostNum <= 0 {
			continue
		}
		if s.itemCountLocked(uid, ic.ItemID) < ic.CostNum {
			return 320002 // ErrorEnum_CostNotEnough
		}
	}
	return 0
}

// ResolveChoiceSquadForEntry validates or falls back the player's squad for a non-trial 2002 ChoiceSection call.
// Returns (resolvedSquadID, errCode). If the player has no formations/girls at all (synthetic fixture),
// preserves requested squadID and returns errCode=0.
func (s *Store) ResolveChoiceSquadForEntry(uid, requestedSquadID, battleType, activitySubID int32) (int32, int32) {
	if s == nil || uid <= 0 || battleType == 7 {
		return requestedSquadID, 0
	}
	cfg := config.GetConfigManager()

	s.mu.RLock()
	defer s.mu.RUnlock()

	formations := s.playerFormations[uid]
	ags := s.playerArmorGirls[uid]
	if len(formations) == 0 && len(ags) == 0 {
		return requestedSquadID, 0
	}

	owned := make(map[int32]*model.ArmorGirl, len(ags))
	for _, ag := range ags {
		if ag != nil && ag.GUID > 0 {
			owned[ag.GUID] = ag
		}
	}
	hasValidSlots := func(f *model.Formation) bool {
		if f == nil || len(f.Slots) == 0 {
			return false
		}
		for _, sl := range f.Slots {
			if sl != nil && sl.ArmorGirlGUID > 0 {
				if _, ok := owned[sl.ArmorGirlGUID]; ok {
					return true
				}
			}
		}
		return false
	}
	allowedID := func(id int32) bool {
		if id <= 0 {
			return false
		}
		if cfg == nil {
			return true
		}
		return cfg.IsValidSquadIDForBattleType(id, battleType, activitySubID)
	}

	if requestedSquadID > 0 && allowedID(requestedSquadID) {
		for _, f := range formations {
			if f != nil && f.SquadID == requestedSquadID && hasValidSlots(f) {
				return requestedSquadID, 0
			}
		}
	}

	// Fallback: check player's DefaultFormation first, then lowest valid non-empty SquadID.
	if p := s.players[uid]; p != nil && p.DefaultFormation > 0 && allowedID(p.DefaultFormation) {
		for _, f := range formations {
			if f != nil && f.SquadID == p.DefaultFormation && hasValidSlots(f) {
				return p.DefaultFormation, 0
			}
		}
	}
	bestID := int32(0)
	for _, f := range formations {
		if f == nil || !allowedID(f.SquadID) || !hasValidSlots(f) {
			continue
		}
		if bestID == 0 || f.SquadID < bestID {
			bestID = f.SquadID
		}
	}
	if bestID > 0 {
		return bestID, 0
	}
	return 0, 5004 // ErrorEnum_NoSquadData
}
