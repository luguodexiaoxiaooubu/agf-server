package storage

// ============================================================================
// t92 2010 SettleSpecialSection：跳过剧情后的故事节点结算。
//
// 与 2003 SettleBattle 的分工：
//   - 2003 是战斗结算：体力-8、金币+1000、经验+100、全 AG 经验+150、
//     通关固定奖励包（1001×1000 + 60000030×2，展示用）。
//   - 2010 是故事跳过：无战斗、无体力消耗、无经验、无固定奖励包；
//     只做「节点标记通关 + 章节推进 + 星条件结算 + 星奖励入库」。
//     首达奖励 = SectionData 族真源的星奖励（sectionStar/starRewardId），
//     经 GrantRewardsLocked 单次入库（幂等：Stars[].Achieved 持久化，
//     重复 2010 不再新建达成 → 零发放 → 零入库）。
// ============================================================================

import (
	"fmt"
	"log"
	"sort"
	"time"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/model"
	"server/pb"
)

// ErrSpecialSectionNotStory 表示 2010 主线分支收到的是不支持的节点类型。
// 严格入口只接受普通 sectionType=2 剧情和已核困难 type=5 真间章，不能用
// 战斗关或假间章跳过进度并凭空拿首通奖励。
var ErrSpecialSectionNotStory = fmt.Errorf("special section is not a story section")

// ErrSpecialSectionLocked means an ordinary main-story 2010 settlement was
// requested before the server-authoritative chapter topology unlocked it.
var ErrSpecialSectionLocked = fmt.Errorf("special section is locked")

// SettleSpecialSection 兼容入口（LT 活动 type1≠0 的纯奖励弹窗仍走旧语义）。
// 主线 type1=0 必须走 SettleStorySection，严格拒绝战斗关。
//
// 返回：所属章节、首达奖励（重复结算恒为空）、累计已达成星 id、是否首达。
func (s *Store) SettleSpecialSection(uid, sectionID int32) (*model.PlayerChapter, []*pb.Reward, []int32, bool, error) {
	return s.settleSpecialSection(uid, sectionID, false)
}

// SettleStorySection 主线剧情 2010 的严格入口：允许 sectionType=2，以及
// 已由原表 Chapterbreaklock/newsectioncheck 证实前置的四个困难 type=5 间章。
func (s *Store) SettleStorySection(uid, sectionID int32) (*model.PlayerChapter, []*pb.Reward, []int32, bool, error) {
	return s.settleSpecialSection(uid, sectionID, true)
}

func ordinaryStoryExplicitPrerequisitesLocked(target *config.SectionConfig) ([]int32, bool) {
	if target == nil {
		return nil, false
	}
	if len(target.SectionRoad) > 0 {
		return target.SectionRoad, true
	}
	if target.PlotLock > 0 {
		return []int32{target.PlotLock}, true
	}
	return nil, false
}

func ordinaryStoryPrerequisitesPassedLocked(cfg *config.ConfigManager, chapter *model.PlayerChapter, target *config.SectionConfig) bool {
	prerequisites, explicit := ordinaryStoryExplicitPrerequisitesLocked(target)
	if cfg == nil || chapter == nil || target == nil || !explicit {
		return false
	}
	for _, predecessorID := range prerequisites {
		predecessorCfg, ok := cfg.GetSection(predecessorID)
		if !ok || predecessorCfg == nil || predecessorCfg.Chapter != chapter.ChapterID {
			return false
		}
		predecessor := chapter.Sections[predecessorID]
		if predecessor == nil || predecessor.State != model.SectionStatePass {
			return false
		}
	}
	return true
}

// unlockOrdinaryStoryExplicitTargetsLocked only exposes configured story nodes
// whose original SectionRoad/plotlock prerequisites are real Pass entries. It
// never creates a section and never converts Unlock to Pass.
func unlockOrdinaryStoryExplicitTargetsLocked(ch *model.PlayerChapter, completedSectionID int32, now int64) bool {
	if ch == nil || ch.Sections == nil {
		return false
	}
	cfg := config.GetConfigManager()
	if cfg == nil || !isNormalMainStoryChapter(cfg, ch.ChapterID) {
		return false
	}
	reqPlots := requiredMainlinePlotLocks(cfg, ch.ChapterID)
	changed := false
	for _, targetID := range cfg.GetChapterSectionIDs(ch.ChapterID) {
		targetCfg, ok := cfg.GetSection(targetID)
		if !ok || targetCfg == nil || targetCfg.Chapter != ch.ChapterID || targetCfg.SectionType != 2 || (targetCfg.BranchType != 0 && !reqPlots[targetID]) {
			continue
		}
		prerequisites, explicit := ordinaryStoryExplicitPrerequisitesLocked(targetCfg)
		if !explicit {
			continue
		}
		if completedSectionID != 0 {
			dependsOnCompleted := false
			for _, predecessorID := range prerequisites {
				if predecessorID == completedSectionID {
					dependsOnCompleted = true
					break
				}
			}
			if !dependsOnCompleted {
				continue
			}
		}
		target := ch.Sections[targetID]
		if target == nil || target.State != model.SectionStateLock {
			continue
		}
		if !ordinaryStoryPrerequisitesPassedLocked(cfg, ch, targetCfg) {
			continue
		}
		target.State = model.SectionStateUnlock
		target.UpdatedAt = now
		changed = true
		log.Printf("[PVE] chapter=%d 剧情关 %d 的 sectionRoad/plotlock 前驱已完成，解锁等待 2010", ch.ChapterID, targetID)
	}
	return changed
}

func ordinaryStorySettlementEligibleLocked(chapter *model.PlayerChapter, sectionID int32) bool {
	if chapter == nil {
		return false
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return false
	}
	targetCfg, ok := cfg.GetSection(sectionID)
	if !ok || targetCfg == nil || targetCfg.Chapter != chapter.ChapterID {
		return false
	}
	if _, explicit := ordinaryStoryExplicitPrerequisitesLocked(targetCfg); explicit {
		return ordinaryStoryPrerequisitesPassedLocked(cfg, chapter, targetCfg)
	}
	if targetCfg.SectionType == 2 && targetCfg.BranchType != 0 && isNormalMainStoryChapter(cfg, chapter.ChapterID) {
		for _, depID := range cfg.GetChapterSectionIDs(chapter.ChapterID) {
			depCfg, ok := cfg.GetSection(depID)
			if !ok || depCfg == nil || depCfg.Chapter != chapter.ChapterID || depCfg.BranchType != 0 || depCfg.PlotLock != sectionID {
				continue
			}
			if depSec := chapter.Sections[depID]; depSec != nil && depSec.State != model.SectionStateLock {
				return true
			}
			if len(depCfg.SectionRoad) > 0 {
				allPassed := true
				for _, roadID := range depCfg.SectionRoad {
					rs := chapter.Sections[roadID]
					if rs == nil || rs.State != model.SectionStatePass {
						allPassed = false
						break
					}
				}
				if allPassed {
					return true
				}
			}
		}
		return false
	}
	order, ok := chapterSectionOrder(chapter.ChapterID)
	if !ok {
		return false
	}
	targetIndex := -1
	for index, orderedSectionID := range order {
		if orderedSectionID == sectionID {
			targetIndex = index
			break
		}
	}
	if targetIndex < 0 {
		return false
	}
	reqPlots := requiredMainlinePlotLocks(cfg, chapter.ChapterID)
	for index := 0; index < targetIndex; index++ {
		orderedSectionID := order[index]
		sectionCfg, ok := cfg.GetSection(orderedSectionID)
		if !ok || sectionCfg == nil || (sectionCfg.BranchType != 0 && !reqPlots[orderedSectionID]) {
			return false
		}
		// Ordinary story progression requires main battles and story nodes.
		// Optional experience nodes stay visible on the map but do not become
		// mandatory predecessors for a later story settlement.
		if sectionCfg.SectionType != 1 && sectionCfg.SectionType != 2 {
			continue
		}
		predecessor := chapter.Sections[orderedSectionID]
		if predecessor == nil || predecessor.State != model.SectionStatePass {
			return false
		}
	}
	return true
}

func ordinaryStorySettlementGateLocked(pve *model.PlayerPveState, chapterID, sectionID int32) error {
	if pve == nil {
		return ErrSpecialSectionLocked
	}
	chapter := pve.Chapters[chapterID]
	if chapter == nil {
		return ErrSpecialSectionLocked
	}
	section := chapter.Sections[sectionID]
	if section == nil {
		cfg := config.GetConfigManager()
		if cfg != nil {
			if secCfg, ok := cfg.GetSection(sectionID); ok && secCfg != nil && secCfg.SectionType == 2 && secCfg.BranchType != 0 && ordinaryStorySettlementEligibleLocked(chapter, sectionID) {
				return nil
			}
		}
		return ErrSpecialSectionLocked
	}
	if section.State == model.SectionStatePass {
		return nil
	}
	if section.State != model.SectionStateUnlock && section.State != model.SectionStateLock {
		return ErrSpecialSectionLocked
	}
	if !ordinaryStorySettlementEligibleLocked(chapter, sectionID) {
		return ErrSpecialSectionLocked
	}
	return nil
}

func (s *Store) settleSpecialSection(uid, sectionID int32, strictStory bool) (*model.PlayerChapter, []*pb.Reward, []int32, bool, error) {
	cfgMgr := config.GetConfigManager()
	secCfg, ok := cfgMgr.GetSection(sectionID)
	if !ok || secCfg == nil {
		return nil, nil, nil, false, fmt.Errorf("unknown section %d", sectionID)
	}
	interludeRule, verifiedInterlude := config.HardChapterInterludeRule(sectionID)
	if verifiedInterlude && (secCfg.SectionType != 5 || secCfg.Chapter != interludeRule.ChapterID) {
		verifiedInterlude = false
	}
	isStory := secCfg.SectionType == 2 || verifiedInterlude
	if strictStory && !isStory {
		return nil, nil, nil, false, fmt.Errorf("%w: section=%d sectionType=%d", ErrSpecialSectionNotStory, sectionID, secCfg.SectionType)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	pve, ok := s.playerPveStates[uid]
	if !ok || pve == nil {
		pve = s.initDefaultPveState(uid)
		s.playerPveStates[uid] = pve
	}
	if verifiedInterlude {
		if err := hardChapterSectionEntryErrorLocked(pve, sectionID); err != nil {
			return nil, nil, nil, false, err
		}
	}
	if strictStory && secCfg.SectionType == 2 {
		if err := ordinaryStorySettlementGateLocked(pve, secCfg.Chapter, sectionID); err != nil {
			return nil, nil, nil, false, err
		}
	}

	actChapter, isActivity := activitySectionChapter(sectionID)
	var targetChapter *model.PlayerChapter
	var targetSection *model.PlayerSection
	now := time.Now().Unix()

	if isActivity {
		// Migrate any legacy polluted activity chapter bucket (e.g. pve.Chapters[4501])
		// into the dedicated ActivitySections container so 2003 and 2010 stay unified.
		if legacyCh := pve.Chapters[actChapter]; legacyCh != nil {
			if pve.ActivitySections == nil {
				pve.ActivitySections = make(map[int32]*model.PlayerSection)
			}
			for sid, lsec := range legacyCh.Sections {
				if lsec == nil {
					continue
				}
				if chID, okAct := activitySectionChapter(sid); okAct && chID == actChapter {
					cur, exists := pve.ActivitySections[sid]
					if !exists || cur == nil || lsec.State > cur.State {
						pve.ActivitySections[sid] = lsec
					}
				}
			}
			delete(pve.Chapters, actChapter)
		}
		if sectionInMainChapters(pve, sectionID) {
			for _, ch := range pve.Chapters {
				if ch != nil && ch.Sections[sectionID] != nil {
					targetChapter = ch
					targetSection = ch.Sections[sectionID]
					break
				}
			}
		} else {
			ensureActivitySectionsLocked(pve, actChapter, sectionID, now)
			targetChapter = activityChapterView(pve, actChapter, now)
			targetSection = pve.ActivitySections[sectionID]
		}
	}

	if targetChapter == nil {
		chapterID := secCfg.Chapter
		targetChapter = pve.Chapters[chapterID]
		if targetChapter == nil {
			targetChapter = &model.PlayerChapter{
				ChapterID: chapterID,
				Sections:  make(map[int32]*model.PlayerSection),
				UpdatedAt: now,
			}
			pve.Chapters[chapterID] = targetChapter
		}
		targetSection = targetChapter.Sections[sectionID]
		if targetSection == nil {
			targetSection = &model.PlayerSection{
				SectionID: sectionID,
				ChapterID: chapterID,
				State:     model.SectionStateUnlock,
				PassCount: 0,
				StarBits:  0,
				Stars:     initSectionStars(sectionID),
				UpdatedAt: now,
			}
			targetChapter.Sections[sectionID] = targetSection
		}
	}

	achievedTasks := cumulativeAchievedStars(targetSection)
	if targetSection.State == model.SectionStatePass {
		// 幂等：已通关 → 零 mutation（连 PassCount 都不动），零奖励。
		log.Printf("[SPECIAL] uid=%d section=%d 重复结算，零发放", uid, sectionID)
		return targetChapter, nil, achievedTasks, false, nil
	}

	targetSection.State = model.SectionStatePass
	targetSection.PassCount++
	if targetSection.FirstPassTime == 0 {
		targetSection.FirstPassTime = now
	}
	targetSection.UpdatedAt = now

	// 星条件结算（与 SettleBattle 同口径：剧情关无战斗链时 ClearAll 即达成，
	// NoDeath 无遥测则不达成；判定细节见 evaluateStarLocked）。
	s.ensureSectionStarsLocked(targetSection, sectionID)
	var newly []int32
	for i, star := range targetSection.Stars {
		v := s.evaluateStarLocked(uid, sectionID, true, star.StarID)
		if v.Achieved {
			if !star.Achieved {
				newly = append(newly, star.StarID)
			}
			star.Achieved = true
			targetSection.StarBits |= 1 << uint(i)
		}
	}
	achievedTasks = cumulativeAchievedStars(targetSection)
	var rewards []*pb.Reward
	// 剧情关首通固定奖励：SectionData.firstRewardDisplay 是扁平物品 id 列表，
	// 无数量列，按 2003 buildSettleDropsLocked 同口径每 id×1；活动剧情关另有
	// residentFirstRewairdId 奖励池（如 90001 → 1002×10 钻石）。只有首次 2010
	// （PassCount 从 0 变 1）发放；重复结算在函数早退处直接零发放。
	if isStory && targetSection.PassCount == 1 {
		if firstPoolID := cfgMgr.MainlineFirstClearPoolID(sectionID); firstPoolID > 0 {
			covered := make(map[int32]bool)
			if fixedRows, fixed := cfgMgr.FixedRewardPoolRows(firstPoolID); fixed {
				for _, row := range fixedRows {
					if row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
						continue
					}
					covered[row.RewardID] = true
					rewards = append(rewards, &pb.Reward{
						DefId: proto.Int32(row.RewardID),
						Count: proto.Int32(row.RewardValue),
						Type:  proto.Int32(1),
					})
				}
			}
			for _, defID := range secCfg.FirstRewardDisplay {
				if defID > 0 && !covered[defID] {
					rewards = append(rewards, &pb.Reward{
						DefId: proto.Int32(defID),
						Count: proto.Int32(1),
						Type:  proto.Int32(1),
					})
				}
			}
		} else {
			for _, defID := range secCfg.FirstRewardDisplay {
				if defID <= 0 {
					continue
				}
				rewards = append(rewards, &pb.Reward{
					DefId: proto.Int32(defID),
					Count: proto.Int32(1),
					Type:  proto.Int32(1),
				})
			}
		}
		if len(secCfg.ResidentFirst) > 0 {
			rnd := newDropRand()
			for _, poolID := range secCfg.ResidentFirst {
				if fixedRows, fixed := cfgMgr.FixedRewardPoolRows(poolID); fixed {
					for _, row := range fixedRows {
						if row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
							continue
						}
						rwType := row.Type
						if rwType <= 0 {
							rwType = 2
						}
						rewards = append(rewards, &pb.Reward{
							DefId: proto.Int32(row.RewardID),
							Count: proto.Int32(row.RewardValue),
							Type:  proto.Int32(rwType),
						})
					}
					continue
				}
				if row, rok := cfgMgr.RollRewardPool(poolID, rnd); rok && row != nil && row.RewardID > 0 && row.RewardValue > 0 {
					rwType := row.Type
					if rwType <= 0 {
						rwType = 2
					}
					rewards = append(rewards, &pb.Reward{
						DefId: proto.Int32(row.RewardID),
						Count: proto.Int32(row.RewardValue),
						Type:  proto.Int32(rwType),
					})
				}
			}
		}
	}
	var starRewards []*pb.Reward
	for _, starID := range newly {
		def, ok := cfgMgr.GetSectionStar(starID)
		if !ok || def == nil {
			log.Printf("[SPECIAL] uid=%d section=%d star=%d 配表缺失，跳过", uid, sectionID, starID)
			continue
		}
		if rw := starRewardFor(def); rw != nil {
			appendMergedStarReward(&starRewards, rw)
		}
	}
	rewards = append(rewards, starRewards...)
	// 单次入库（14 域分发桥接，兼容道具/货币/名片装扮/战姬等所有域）。
	if len(rewards) > 0 {
		s.GrantPVERewardsLocked(uid, rewards)
		log.Printf("[SPECIAL] uid=%d section=%d 首达发放 %d 条", uid, sectionID, len(rewards))
	}

	// 章节星数重计 + 下一关解锁（与 SettleBattle 同规则；按本章顺序表推进）。
	recountChapterStars(targetChapter)
	unlockNextSection(targetChapter, sectionID)

	if !isActivity {
		// t3：1-10 通关当刻播种第二章（幂等；非终关零改动）。
		s.ensureChapter2UnlockLocked(pve, now)
		// t217：2-10 通关当刻播种第三章（幂等；非终关零改动）。
		s.ensureChapter3UnlockLocked(pve, now)
		// 第四章解锁：3-10 或 3-故事9 通关当刻播种第四章（幂等；非终关零改动）。
		s.ensureChapter4UnlockLocked(pve, now)
		s.ensureMainStoryChapterUnlocksLocked(pve, now)
		s.repairHardChapterUnlockChainLocked(pve, now)
	}

	s.savePlayerLocked(uid)
	return targetChapter, rewards, achievedTasks, true, nil
}

// recountChapterStars 重计章节星数（SettleBattle/2010 共用，提炼自
// pve_store.go，避免两处手写同一循环漂移）。
func recountChapterStars(ch *model.PlayerChapter) {
	if ch == nil {
		return
	}
	total := int32(0)
	for _, sec := range ch.Sections {
		for _, st := range sec.Stars {
			if st != nil && st.Achieved {
				total++
			}
		}
	}
	ch.StarCount = total
	ch.UpdatedAt = time.Now().Unix()
}

// unlockNextSection 按本章游玩顺序表解锁下一关（SettleBattle/2010 共用）。
// t3 之前只认 Chapter1SectionOrder，非第一章关卡无匹配即 no-op；现在按
// ch.ChapterID 取表（第一章行为逐字不变），第二章内部故事→战斗链随之走通。
// 未收录章节仍 no-op。
//
// 【剧情关不代打 —— 2026-11-04 按客户端契约重写】
// 顺序表里夹着剧情关（16900103「1-ST3」这类 hide=1 / sectionType=2 的节点）。
// 旧实现（AGF_PLOT_AUTOPASS，已删除）遇到剧情关会直接置 Pass 并继续推进——那是
// 伪造通关，与客户端行为不符：
//   - 客户端**会**把 Unlock 的剧情节点画出来：RefreshSectionGrid 只为
//     not IsSectionLocked 的节点建格子（work/_apk_uisection.lua:645-654），
//     LaySectionCell 只在 hide==1 **且 IsSectionCompleted** 时才 return
//     （:680-693）——「还没看过的剧情关」正是玩家该点的那一格；
//   - 点开后 Play（:2011）播完/跳过时由 RequestCenter.SendMsg_SettleSpecialSection
//     发 2010（:2043/:2048）：剧情通关的唯一真源是玩家自己的这次结算；
//   - RenderPanel 用 plotlock 挡「前一个剧情关没看，不让点」的战斗关
//     （:1435-1444），服务端若提前把战斗关点亮，客户端画出来却点不动。
//
// ⇒ 剧情关只点亮为 Unlock 并停手；后续战斗关保持 Lock，等 2010 结算后由下一次
// unlockNextSection 点亮。
//
// LastSectionID 只写战斗关：客户端拿它当跳转锚点
// （ChapterSectionDataManager.lua:393-403，:404 注释「服务器存的最新解锁的战斗关」），
// JumpUI_Chapter:44 会直接跳进该关卡，指向剧情关就会把玩家自动拖进剧情面板。
// propagateSameChapterPlotLocksLocked 在单章范围内对同章 PlotLock 执行不动点传播。
//
// 规则：凡 order 内已处于 Unlock/Pass 的节点，若其 PlotLock > 0 属于本章节（在 order 内且
// 非跨章节点），且目标节点尚未解锁（nil 且 allowCreate==true，或 State==Lock），则置为 Unlock。
// 移除非必要的 SectionType != 2 限制，仅限制「属于同章且当前未解锁」，带轮次上限防环。
func propagateSameChapterPlotLocksLocked(
	sections map[int32]*model.PlayerSection,
	chapterID int32,
	order []int32,
	now int64,
	allowCreate bool,
	skipCreate func(secID int32) bool,
) bool {
	if sections == nil || len(order) == 0 {
		return false
	}
	cfgMgr := config.GetConfigManager()
	if cfgMgr == nil {
		return false
	}
	return propagateSameChapterPlotLocksWithLookupLocked(
		sections,
		chapterID,
		order,
		now,
		allowCreate,
		skipCreate,
		func(id int32) (int32, int32, bool) {
			secCfg, ok := cfgMgr.GetSection(id)
			if !ok || secCfg == nil {
				return 0, 0, false
			}
			return secCfg.PlotLock, secCfg.Chapter, true
		},
	)
}

func propagateSameChapterPlotLocksWithLookupLocked(
	sections map[int32]*model.PlayerSection,
	chapterID int32,
	order []int32,
	now int64,
	allowCreate bool,
	skipCreate func(secID int32) bool,
	lookup func(id int32) (plotLock int32, chapter int32, ok bool),
) bool {
	if sections == nil || len(order) == 0 || lookup == nil {
		return false
	}
	inOrder := make(map[int32]bool, len(order))
	for _, id := range order {
		if id > 0 {
			inOrder[id] = true
		}
	}
	changed := false
	for iter := 0; iter < len(order); iter++ {
		iterChanged := false
		for _, secID := range order {
			sec := sections[secID]
			if sec == nil || sec.State == model.SectionStateLock {
				continue
			}
			plotLock, _, ok := lookup(secID)
			if !ok || plotLock <= 0 || !inOrder[plotLock] {
				continue
			}
			_, targetChapter, targetOK := lookup(plotLock)
			if !targetOK || (targetChapter != 0 && targetChapter != chapterID) {
				continue
			}
			pSec := sections[plotLock]
			if pSec == nil {
				if !allowCreate || (skipCreate != nil && skipCreate(plotLock)) {
					continue
				}
				sections[plotLock] = &model.PlayerSection{
					SectionID: plotLock,
					ChapterID: chapterID,
					State:     model.SectionStateUnlock,
					Stars:     initSectionStars(plotLock),
					UpdatedAt: now,
				}
				iterChanged = true
				changed = true
				continue
			}
			if pSec.State == model.SectionStateLock {
				pSec.State = model.SectionStateUnlock
				pSec.UpdatedAt = now
				iterChanged = true
				changed = true
			}
		}
		if !iterChanged {
			break
		}
	}
	return changed
}

func ensureMainlinePlotLockUnlocked(cfgMgr *config.ConfigManager, ch *model.PlayerChapter, secID int32, now int64) bool {
	if cfgMgr == nil || ch == nil || ch.Sections == nil {
		return false
	}
	nextCfg, nok := cfgMgr.GetSection(secID)
	if !nok || nextCfg == nil || nextCfg.PlotLock <= 0 {
		return false
	}
	plotCfg, pok := cfgMgr.GetSection(nextCfg.PlotLock)
	if !pok || plotCfg == nil || plotCfg.Chapter != ch.ChapterID || plotCfg.SectionType != 2 {
		return false
	}
	pSec := ch.Sections[plotCfg.ID]
	if pSec == nil {
		ch.Sections[plotCfg.ID] = &model.PlayerSection{
			SectionID: plotCfg.ID,
			ChapterID: ch.ChapterID,
			State:     model.SectionStateUnlock,
			Stars:     initSectionStars(plotCfg.ID),
			UpdatedAt: now,
		}
		return true
	}
	if pSec.State == model.SectionStateLock {
		pSec.State = model.SectionStateUnlock
		pSec.UpdatedAt = now
		return true
	}
	return false
}

func unlockNextSection(ch *model.PlayerChapter, sectionID int32) {
	if ch == nil {
		return
	}
	now := time.Now().Unix()
	if _, ok := config.HardChapterUnlockRule(ch.ChapterID); ok {
		unlockHardChapterNextSections(ch, sectionID, now)
		return
	}
	unlockOrdinaryStoryExplicitTargetsLocked(ch, sectionID, now)
	order, ok := chapterSectionOrder(ch.ChapterID)
	if !ok {
		return
	}
	cfgMgr := config.GetConfigManager()
	// 玩家刚刚通关的战斗关就是「当前作战前沿」的锚点；剧情关结算（2010）和支线关（branchType!=0）不写这里。
	if !isPlotSection(cfgMgr, sectionID) && !isBranchSection(cfgMgr, sectionID) {
		ch.LastSectionID = sectionID
	}
	_, isActivity := activitySectionOrder(ch.ChapterID)
	orderIndex := make(map[int32]int, len(order))
	for idx, id := range order {
		if _, exists := orderIndex[id]; !exists {
			orderIndex[id] = idx
		}
	}
	for i, secID := range order {
		if secID != sectionID {
			continue
		}
		// 从下一关开始逐格推进：战斗关与剧情关都最多点亮一格就停
		// （保持「一次通关只开一关」的原语义；剧情关必须玩家自己点开）。
		for j := i + 1; j < len(order); j++ {
			nextSecID := order[j]
			nextSec, ok := ch.Sections[nextSecID]
			if !ok {
				if !isActivity {
					break
				}
				// 活动容器采用懒展开，且 SettleBattle 对已建档的 Unlock 关卡不会再次调 ensureActivitySectionsLocked；
				// 若下一格尚未建档，按 Lock 补建以便后续推进/守护逻辑统一执行。
				nextSec = &model.PlayerSection{
					SectionID: nextSecID,
					ChapterID: ch.ChapterID,
					State:     model.SectionStateLock,
					Stars:     initSectionStars(nextSecID),
					UpdatedAt: now,
				}
				ch.Sections[nextSecID] = nextSec
			}
			if nextSec.State != model.SectionStateLock {
				if (isPlotSection(cfgMgr, nextSecID) && nextSec.State == model.SectionStatePass) || isHiddenTrialBattleSection(cfgMgr, nextSecID) {
					if isHiddenTrialBattleSection(cfgMgr, nextSecID) {
						if isActivity {
							propagateSameChapterPlotLocksLocked(ch.Sections, ch.ChapterID, order, now, true, nil)
						} else {
							ensureMainlinePlotLockUnlocked(cfgMgr, ch, nextSecID, now)
						}
					}
					continue // 玩家已看过的剧情关（历史 Pass）或可跳过隐藏体验战斗关，链可以继续往后走
				}
				// 已解锁关卡若前置 plotlock 节点仍未建档或处于 Lock（如 4501 中 16401101 -> 16500102），幂等补开。
				if isActivity {
					propagateSameChapterPlotLocksLocked(ch.Sections, ch.ChapterID, order, now, true, nil)
				} else {
					ensureMainlinePlotLockUnlocked(cfgMgr, ch, nextSecID, now)
				}
				break // 已解锁/已通关的节点就是当前前沿，不越级点亮
			}
			if isActivity && cfgMgr != nil {
				// 若当前结算节点是靠同章倒挂 plotlock 提前点亮的节点（如 9203 的 NY-08、4501 的 1-HES2），
				// 且其前序 0..i-1 任一关卡尚未通关（如 4501 中 1-2=Pass 但 1-3=Unlock），
				// 或 nextSecID 的同章 sectionRoad 前驱尚未通关，则不越级提前点亮后一关。
				blocked := false
				isInvertedTarget := false
				for k := 0; k < i; k++ {
					kCfg, kok := cfgMgr.GetSection(order[k])
					if kok && kCfg != nil && kCfg.PlotLock == sectionID {
						isInvertedTarget = true
						break
					}
				}
				if isInvertedTarget {
					for k := 0; k < i; k++ {
						if kSec := ch.Sections[order[k]]; kSec == nil || kSec.State != model.SectionStatePass {
							blocked = true
							break
						}
					}
				}
				if !blocked {
					if nextCfg, nok := cfgMgr.GetSection(nextSecID); nok && nextCfg != nil {
						for _, roadID := range nextCfg.SectionRoad {
							if rIdx, inCh := orderIndex[roadID]; inCh && rIdx < j {
								if rSec := ch.Sections[roadID]; rSec == nil || rSec.State != model.SectionStatePass {
									blocked = true
									break
								}
							}
						}
					}
				}
				if blocked {
					break
				}
			}
			nextSec.UpdatedAt = now
			if isPlotSection(cfgMgr, nextSecID) {
				// 剧情关只点亮，不代打：客户端渲染该格，玩家点开播完后由 2010 置 Pass。
				nextSec.State = model.SectionStateUnlock
				log.Printf("[PVE] chapter=%d 剧情关 %d 解锁（等玩家点开，2010 结算）", ch.ChapterID, nextSecID)
				if isActivity {
					propagateSameChapterPlotLocksLocked(ch.Sections, ch.ChapterID, order, now, true, nil)
				}
				break
			}
			nextSec.State = model.SectionStateUnlock
			// 主线第5章（branchType=1 的 16900452/481/483）与活动章（如 4501 中 16401101 的 plotlock=16500102，branchType=0）
			// 均可能把前置剧情节点放在本关之后，解锁本关时一并建档并解锁对应 plotlock 剧情关。
			if isActivity {
				propagateSameChapterPlotLocksLocked(ch.Sections, ch.ChapterID, order, now, true, nil)
			} else {
				ensureMainlinePlotLockUnlocked(cfgMgr, ch, nextSecID, now)
			}
			if isHiddenTrialBattleSection(cfgMgr, nextSecID) {
				if ch.LastSectionID == 0 {
					ch.LastSectionID = nextSecID
				}
				continue // 可选隐藏体验战斗关只解锁并补开前置 plotlock，不得覆写主线 LastSectionID，继续向后点亮主线下一节点
			}
			ch.LastSectionID = nextSecID
			break
		}
		if isActivity {
			propagateSameChapterPlotLocksLocked(ch.Sections, ch.ChapterID, order, now, true, nil)
		}
		break
	}
	repairOrdinaryBranchUnlocksLocked(ch, now)
}

// repairChapterUnlockChainLocked 修复既有存档里的解锁链（启动/载入时回调，
// 见 GetPlayerPveState）。**不代打剧情**：剧情关只点亮，等玩家自己 2010 结算。
//
// 背景：unlockNextSection 只在结算时推进，不会修复已经坏掉的老存档；库里曾出现
// 「剧情关 Unlock、后续战斗关 Lock」的链条（work/qpve.py 实测 uid 100001 卡在
// 1-4、uid 100002 卡在 1-5）。客户端契约（2026-11-04 逐行复核）：
//   - ChapterSectionDataManager.lua:486 IsSectionCompleted 要求 state==2；
//   - UISectionCtrl RenderPanel:1435-1444 对 plotlock 未完成直接弹框并 return；
//   - LaySectionCell:680 只在 hide==1 **且已完成** 时隐藏 ⇒ 未观看的剧情关是
//     可见可点的格子，Play 播完/跳过即发 2010（:2043/:2048）把它结算成 Pass。
//
// ⇒ 解锁链应当停在「未观看的剧情关」：把它点亮让玩家点进去，**不得**替玩家置
//
//	Pass（旧版 AGF_PLOT_AUTOPASS 的 Unlock→Pass 升级已删除）。
//
// 修复口径（幂等、只升不降、单趟顺序同步）：沿章节顺序表走一遍——
//   - 战斗关：Pass ⇒ 继续；Unlock ⇒ 当前作战前沿，停手；Lock 且前面全部 Pass ⇒
//     置 Unlock 并停手（一次只点亮一格，不越级）。
//   - 剧情关：Pass ⇒ 继续；Unlock ⇒ 停手（等玩家看）；Lock 且前面全部 Pass ⇒
//     置 Unlock 并停手（同样只点亮一格，把「可点的剧情节点」补出来）。
//
// 调用方必须已持 s.mu 写锁；返回 true 表示存档被改动（调用方负责 saveLocked）。
func (s *Store) repairChapterUnlockChainLocked(pve *model.PlayerPveState, now int64) bool {
	if pve == nil {
		return false
	}
	cfgMgr := config.GetConfigManager()
	changed := false
	for chID, ch := range pve.Chapters {
		if ch == nil {
			continue
		}
		// 困难章按 sectionRoad 分支图修复，不能套用主线的单链逐格推进。
		if _, verifiedHard := config.HardChapterUnlockRule(chID); verifiedHard {
			continue
		}
		order, ok := chapterSectionOrder(chID)
		if !ok {
			continue
		}
		chChanged := unlockOrdinaryStoryExplicitTargetsLocked(ch, 0, now)
		if repairOrdinaryBranchUnlocksLocked(ch, now) {
			chChanged = true
		}
		// 单趟顺序同步：沿顺序表走一遍，边走边把状态对齐到「合法解锁链」。
		// 遇到玩家当前作战前沿（Unlock 的战斗关或未观看的剧情关）就结束本趟 ——
		// 之后的格子必然保持 Lock，不越级解锁，也不需要回头再扫一遍。
		for _, secID := range order {
			sec := ch.Sections[secID]
			if sec == nil {
				break
			}
			if isPlotSection(cfgMgr, secID) {
				switch sec.State {
				case model.SectionStatePass:
					continue // 玩家已看过，链继续往后走
				case model.SectionStateUnlock:
					// 已点亮但没看：这正是前沿，留给玩家点开（2010）。
				case model.SectionStateLock:
					// 前面全部 Pass 却仍锁 ⇒ 点亮它，让玩家能点进去看。
					sec.State = model.SectionStateUnlock
					sec.UpdatedAt = now
					log.Printf("[PVE] 存档修复：章节 %d 剧情关 %d 解锁（等玩家 2010 结算）", chID, secID)
					chChanged = true
				}
				break // 剧情关无论是否点亮都结束本趟（绝不替玩家通关）
			}
			switch sec.State {
			case model.SectionStatePass:
				continue // 已通关，链继续
			case model.SectionStateUnlock:
				// 已解锁未通关 = 玩家当前的作战前沿，本趟到此为止；
				// 若其前置 plotlock 剧情关仍缺失或 Lock（如第 5 章 5-6/5-9/5-10 老存档），同步补开。
				if ensureMainlinePlotLockUnlocked(cfgMgr, ch, secID, now) {
					chChanged = true
				}
				if isHiddenTrialBattleSection(cfgMgr, secID) {
					continue // 可选隐藏体验战斗关不得阻断后续主线推进
				}
			case model.SectionStateLock:
				// 走到这里说明前面全部 Pass 且本格仍锁 ⇒ 就是应该点亮的下一关。
				sec.State = model.SectionStateUnlock
				sec.UpdatedAt = now
				ensureMainlinePlotLockUnlocked(cfgMgr, ch, secID, now)
				log.Printf("[PVE] 存档修复：章节 %d 战斗关 %d 解锁（解锁链回补）", chID, secID)
				chChanged = true
				if isHiddenTrialBattleSection(cfgMgr, secID) {
					if ch.LastSectionID == 0 {
						ch.LastSectionID = secID
					}
					continue // 仅解锁并补开 plotlock，不覆写主线 LastSectionID 且继续向后点亮主线下一节点
				}
				ch.LastSectionID = secID
			}
			break // 战斗关无论解锁与否都结束本趟
		}
		// 存档修复：LastSectionID 若指向剧情关（旧版 unlockNextSection 会把新解锁的
		// 剧情关写进去），回退到它之前最近的战斗关，避免客户端 JumpUI_Chapter 自动
		// 跳进剧情面板、按返回键就把剧情消耗掉。
		if ch.LastSectionID != 0 && isPlotSection(cfgMgr, ch.LastSectionID) {
			stale := ch.LastSectionID
			for k, secID := range order {
				if secID != stale {
					continue
				}
				for back := k - 1; back >= 0; back-- {
					if isPlotSection(cfgMgr, order[back]) {
						continue
					}
					if _, has := ch.Sections[order[back]]; has {
						ch.LastSectionID = order[back]
						chChanged = true
						log.Printf("[PVE] 存档修复：章节 %d LastSectionID 由剧情关 %d 回退到战斗关 %d（防客户端自动跳剧情）", chID, stale, order[back])
					}
					break
				}
				break
			}
		}
		if chChanged {
			ch.UpdatedAt = now
			changed = true
		}
	}
	if len(pve.ActivitySections) > 0 && cfgMgr != nil {
		touched := make(map[int32]bool)
		for secID, sec := range pve.ActivitySections {
			if sec == nil {
				continue
			}
			if chID, ok := activitySectionChapter(secID); ok && chID > 0 {
				touched[chID] = true
			} else if sec.ChapterID > 0 {
				if _, isAct := cfgMgr.GetActivityChapter(sec.ChapterID); isAct {
					touched[sec.ChapterID] = true
				}
			}
		}
		if len(touched) > 0 {
			chIDs := make([]int32, 0, len(touched))
			for chID := range touched {
				chIDs = append(chIDs, chID)
			}
			sort.Slice(chIDs, func(i, j int) bool { return chIDs[i] < chIDs[j] })
			for _, chID := range chIDs {
				order, ok := activitySectionOrder(chID)
				if !ok {
					continue
				}
				for idx, secID := range order {
					sec := pve.ActivitySections[secID]
					if sec == nil {
						if idx > 0 && !sectionInMainChapters(pve, secID) {
							pve.ActivitySections[secID] = &model.PlayerSection{
								SectionID: secID,
								ChapterID: chID,
								State:     model.SectionStateUnlock,
								Stars:     initSectionStars(secID),
								UpdatedAt: now,
							}
							changed = true
							log.Printf("[PVE] 存档修复：活动章节 %d 关卡 %d 解锁（补建并回补）", chID, secID)
						}
						break
					}
					if isPlotSection(cfgMgr, secID) {
						switch sec.State {
						case model.SectionStatePass:
							continue
						case model.SectionStateUnlock:
						case model.SectionStateLock:
							sec.State = model.SectionStateUnlock
							sec.UpdatedAt = now
							changed = true
							log.Printf("[PVE] 存档修复：活动章节 %d 剧情关 %d 解锁（解锁链回补）", chID, secID)
						}
						break
					}
					switch sec.State {
					case model.SectionStatePass:
						continue
					case model.SectionStateUnlock:
					case model.SectionStateLock:
						sec.State = model.SectionStateUnlock
						sec.UpdatedAt = now
						changed = true
						log.Printf("[PVE] 存档修复：活动章节 %d 战斗关 %d 解锁（解锁链回补）", chID, secID)
					}
					break
				}
				if propagateSameChapterPlotLocksLocked(
					pve.ActivitySections,
					chID,
					order,
					now,
					true,
					func(secID int32) bool { return sectionInMainChapters(pve, secID) },
				) {
					changed = true
				}
			}
		}
	}
	return changed
}

// isPlotSection 判定某关卡是否纯剧情关（走 2010 结算，不写 LastSectionID）。
//
// 依据 SectionData_Xls（CONST.SECTION_TYPE.PLOT=2）：仅 sectionType==2 属于纯剧情节点；
// sectionType==3 && hide!=0 的隐藏体验战斗关走 2002->6001->2003 正常更新 LastSectionID。
// 配表缺失时保守返回 false（当作普通战斗关，保持原解锁行为）。
func isPlotSection(cfgMgr *config.ConfigManager, sectionID int32) bool {
	if cfgMgr == nil {
		return false
	}
	sec, ok := cfgMgr.GetSection(sectionID)
	if !ok || sec == nil {
		return false
	}
	return sec.SectionType == 2
}

// isHiddenTrialBattleSection 判定是否为隐藏体验战斗关（sectionType==3 && hide!=0），
// 如第 9 章 16100811、第 10 章 16100904/07/09/12/13。此类关卡走战斗链路，
// 但跳过时不得阻断主线后续剧情或章节解锁。
func isHiddenTrialBattleSection(cfgMgr *config.ConfigManager, sectionID int32) bool {
	if cfgMgr == nil {
		return false
	}
	sec, ok := cfgMgr.GetSection(sectionID)
	if !ok || sec == nil {
		return false
	}
	return sec.SectionType == 3 && sec.Hide != 0
}

func isBranchSection(cfgMgr *config.ConfigManager, sectionID int32) bool {
	if cfgMgr == nil {
		return false
	}
	sec, ok := cfgMgr.GetSection(sectionID)
	return ok && sec != nil && sec.BranchType != 0
}

// repairOrdinaryBranchUnlocksLocked 按配表真源与已核规则对普通主线支线（branchType=1）
// 做幂等不动点解锁：仅当全部前置均为真实 Pass、且节点属于本章节 ChapterData.sections
// 时才建档或由 Lock 升为 Unlock(1)，绝不伪造 Pass、不发奖、不改 LastSectionID。
func repairOrdinaryBranchUnlocksLocked(ch *model.PlayerChapter, now int64) bool {
	if ch == nil {
		return false
	}
	cfg := config.GetConfigManager()
	if cfg == nil || !isNormalMainStoryChapter(cfg, ch.ChapterID) {
		return false
	}
	rules := config.MainlineBranchUnlockRules(ch.ChapterID)
	if len(rules) == 0 {
		return false
	}
	if ch.Sections == nil {
		ch.Sections = make(map[int32]*model.PlayerSection)
	}
	changed := false
	for {
		stepChanged := false
		for _, rule := range rules {
			if !rule.RenderedInChapterData || !config.MainlineChapterHasRenderedSection(ch.ChapterID, rule.SectionID) {
				continue
			}
			secCfg, sok := cfg.GetSection(rule.SectionID)
			if !sok || secCfg == nil || secCfg.Chapter != ch.ChapterID || secCfg.BranchType != 1 || secCfg.SectionType != 1 {
				continue
			}
			if cur := ch.Sections[rule.SectionID]; cur != nil && cur.State != model.SectionStateLock {
				continue
			}
			if len(rule.Prerequisites) == 0 {
				continue
			}
			allPassed := true
			for _, preID := range rule.Prerequisites {
				preCfg, pok := cfg.GetSection(preID)
				if !pok || preCfg == nil || preCfg.Chapter != ch.ChapterID {
					allPassed = false
					break
				}
				preSec := ch.Sections[preID]
				if preSec == nil || preSec.State != model.SectionStatePass {
					allPassed = false
					break
				}
			}
			if !allPassed {
				continue
			}
			cur := ch.Sections[rule.SectionID]
			if cur == nil {
				ch.Sections[rule.SectionID] = &model.PlayerSection{
					SectionID: rule.SectionID,
					ChapterID: ch.ChapterID,
					State:     model.SectionStateUnlock,
					Stars:     initSectionStars(rule.SectionID),
					UpdatedAt: now,
				}
			} else {
				cur.State = model.SectionStateUnlock
				cur.UpdatedAt = now
			}
			stepChanged = true
			log.Printf("[PVE] 章节 %d 支线关 %d 前置 %v 已完成，解锁为 Unlock", ch.ChapterID, rule.SectionID, rule.Prerequisites)
		}
		if !stepChanged {
			break
		}
		changed = true
	}
	return changed
}

// 第二章解锁的播种参数（配表真源，server SectionData_Xls，query_config.py 已核对）：
//   - 16910201「2-故事1 寒州」{chapter 30010002, sectionType 2, plotlock 0,
//     sectionUnlock="完成1-10后开启", hide 1, branchType 0}；
//   - 16110201「2-1」{plotlock 16910201, sectionUnlock="完成2-ST1后开启"}。
//
// 客户端第二章 open 的唯一条件是 30010002 有 state≠0 的 section
// （ChapterSectionDataManager.lua:214-216）。「1-故事6」(16900106) 在双源配表
// 均不存在（query 返回 null），服务端禁止伪造（客户端 :224 nil 索引崩溃）。
const (
	chapter2ID           = 30010002
	chapter1FinalSection = 16100110 // 1-10：第一章顺序表末关
	chapter2FirstSection = 16910201 // 2-故事1：第二章顺序表首关
)

// ensureChapter2UnlockLocked 在 1-10 已通关时播种第二章（t3 章节解锁核心）。
//
// 语义：第一章终关 16100110.State==Pass ⇒ 第二章记录存在且首节点 16910201
// 处于 Unlock(1)（与章内 unlockNextSection 的解锁态一致）。只把 Lock 升级为
// Unlock，绝不降级已 Pass 的首节点。
//
// 调用方必须已持 s.mu 写锁；返回 true 表示存档被改动（调用方负责 saveLocked）。
// 幂等：重复调用零改动（未通关 1-10 / 已播种 / 首节点已通关均返回 false）。
func (s *Store) ensureChapter2UnlockLocked(pve *model.PlayerPveState, now int64) bool {
	if pve == nil {
		return false
	}
	ch1 := pve.Chapters[30010001]
	if ch1 == nil {
		return false
	}
	final, ok := ch1.Sections[chapter1FinalSection]
	if !ok || final == nil || final.State != model.SectionStatePass {
		return false
	}
	changed := false
	ch2, ok := pve.Chapters[chapter2ID]
	if !ok || ch2 == nil {
		ch2 = &model.PlayerChapter{
			ChapterID:     chapter2ID,
			StarCount:     0,
			Chests:        initChapterChests(chapter2ID),
			Sections:      make(map[int32]*model.PlayerSection),
			LastSectionID: chapter2FirstSection,
			IsNew:         true,
			UpdatedAt:     now,
		}
		pve.Chapters[chapter2ID] = ch2
		changed = true
	}
	// 整表预填 Lock（与 initDefaultPveState 第一章播种同式）：unlockNextSection
	// 只升级已在 map 中的下一关；不预填则第二章链在 2-故事1 之后就断掉。
	// state==0 的预填项会被 2008 裁剪，不影响推送体积与客户端 open 判定。
	for _, secID := range Chapter2SectionOrder {
		if _, ok := ch2.Sections[secID]; !ok {
			ch2.Sections[secID] = &model.PlayerSection{
				SectionID: secID,
				ChapterID: chapter2ID,
				State:     model.SectionStateLock,
				PassCount: 0,
				StarBits:  0,
				Stars:     initSectionStars(secID),
				UpdatedAt: now,
			}
			changed = true
		}
	}
	// 动态路径建出的残缺第二章（无宝箱/入口）补齐：BuildChapterInfoPB 与
	// 合成首关逻辑依赖这两字段；正常播种路径下恒为非空，此处仅为兜底。
	if ch2.Chests == nil {
		ch2.Chests = initChapterChests(chapter2ID)
		changed = true
	}
	if ch2.LastSectionID == 0 {
		ch2.LastSectionID = chapter2FirstSection
		changed = true
	}
	// 首节点只升级不降级：Lock→Unlock；已 Pass 保持不动。
	if first := ch2.Sections[chapter2FirstSection]; first != nil {
		if first.State == model.SectionStateLock {
			first.State = model.SectionStateUnlock
			first.UpdatedAt = now
			changed = true
		}
	}
	if changed {
		ch2.UpdatedAt = now
	}
	return changed
}

// 第三章解锁播种参数（t217，配表真源 SectionData_Xls）：
//   - 第二章末关 = 16110210「2-10」（Chapter2SectionOrder 字面量末元素）；
//   - 第三章首节点 = 16900201「3-ST1」（SectionData_Xls 16100201「3-1」的
//     plotlock=16900201、sectionUnlock="完成3-ST1后开启" ⇒ 剧情关先于战斗关）。
const (
	chapter3ID           = 30010003
	chapter2FinalSection = 16110210
)

// ensureChapter3UnlockLocked 在 2-10 已通关时播种第三章（t217，第三章解锁链）。
//
// 与 ensureChapter2UnlockLocked 完全同构：第二章末关 Pass ⇒ 30010003 记录存在、
// 顺序表（Chapter3SectionOrder，由 SectionData_Xls 运行时派生，见 pve_store.go）
// 的每条主线关预填 Lock、首节点 16900201 处于 Unlock(1)。
//
// 只升不降：已 Pass 的首节点保持 Pass；配表未加载（顺序表为空）时不伪造关卡，
// 直接返回 false 等下次调用重试。
//
// 调用方必须已持 s.mu 写锁；返回 true 表示存档被改动（调用方负责 saveLocked）。
// 幂等：未通关 2-10 / 已播种 / 首节点已通关均返回 false。
func (s *Store) ensureChapter3UnlockLocked(pve *model.PlayerPveState, now int64) bool {
	if pve == nil {
		return false
	}
	ch2 := pve.Chapters[chapter2ID]
	if ch2 == nil {
		return false
	}
	final, ok := ch2.Sections[chapter2FinalSection]
	if !ok || final == nil || final.State != model.SectionStatePass {
		return false
	}
	order := Chapter3SectionOrderIDs()
	if len(order) == 0 {
		return false
	}
	first := order[0]
	changed := false
	ch3, ok := pve.Chapters[chapter3ID]
	if !ok || ch3 == nil {
		ch3 = &model.PlayerChapter{
			ChapterID:     chapter3ID,
			StarCount:     0,
			Chests:        initChapterChests(chapter3ID),
			Sections:      make(map[int32]*model.PlayerSection),
			LastSectionID: first,
			IsNew:         true,
			UpdatedAt:     now,
		}
		pve.Chapters[chapter3ID] = ch3
		changed = true
	}
	// 整表预填 Lock（同第二章）：unlockNextSection 只升级已在 map 中的下一关。
	for _, secID := range order {
		if _, ok := ch3.Sections[secID]; !ok {
			ch3.Sections[secID] = &model.PlayerSection{
				SectionID: secID,
				ChapterID: chapter3ID,
				State:     model.SectionStateLock,
				PassCount: 0,
				StarBits:  0,
				Stars:     initSectionStars(secID),
				UpdatedAt: now,
			}
			changed = true
		}
	}
	if ch3.Chests == nil {
		ch3.Chests = initChapterChests(chapter3ID)
		changed = true
	}
	if ch3.LastSectionID == 0 {
		ch3.LastSectionID = first
		changed = true
	}
	// 首节点只升级不降级：Lock→Unlock；已 Pass 保持不动。
	if node := ch3.Sections[first]; node != nil && node.State == model.SectionStateLock {
		node.State = model.SectionStateUnlock
		node.UpdatedAt = now
		changed = true
	}
	if changed {
		ch3.UpdatedAt = now
	}
	return changed
}

// cumulativeAchievedStars 累计已达成星 id（回包 tasks 口径，与 SettleBattle 一致）。
func cumulativeAchievedStars(sec *model.PlayerSection) []int32 {
	var out []int32
	if sec == nil {
		return out
	}
	for _, star := range sec.Stars {
		if star != nil && star.Achieved {
			out = append(out, star.StarID)
		}
	}
	return out
}

// 第四章解锁播种参数（配表真源 SectionData_Xls 与 I18nData_Xls）：
//   - 第三章末关战斗关 = 16100210「3-10」
//   - 第三章收尾剧情关 = 16900209「3-故事9」（3-10 通关后解锁）
//   - 第四章首节点 = 16900301「4-故事1」（SectionData_Xls 16100301「4-1」的
//     plotlock=16900301、sectionUnlock="完成3-10后开启"）
//   - 客户端锁定文案 Chapter_chapterUnlock_30010004 = "完成3-故事9解锁"
const (
	chapter4ID                 = 30010004
	chapter3FinalCombatSection = 16100210
	chapter3FinalPlotSection   = 16900209
)

// ensureChapter4UnlockLocked 在 3-10 或 3-故事9 已通关时播种第四章。
//
// 充分条件：第三章 3-10(16100210) 通关 或 3-故事9(16900209) 通关。
// 配表与证据：
//   - 4-故事1(16900301) 的 sectionUnlock 为 "完成3-10后开启"；
//   - 第四章卡片锁定文案 Chapter_chapterUnlock_30010004 为 "完成3-故事9解锁"；
//   - 3-故事9(16900209) 为 3-10 通关后的章末收尾剧情。
//
// 无论玩家在旧存档中仅通关了 3-10，还是通关了 3-故事9，均满足第四章解锁前置条件。
//
// 播种行为：30010004 记录存在，第四章顺序表（Chapter4SectionOrderIDs）的每条主线关预填 Lock，
// 首节点 16900301（4-故事1）处于 Unlock(1)。
//
// 只升不降：已 Pass 的首节点保持 Pass；配表未加载（顺序表为空）时不伪造关卡。
//
// 调用方必须已持 s.mu 写锁；返回 true 表示存档被改动（调用方负责 saveLocked）。
// 幂等：未通关 3-10/3-故事9、已播种且首节点已解锁/已通关均返回 false。
func (s *Store) ensureChapter4UnlockLocked(pve *model.PlayerPveState, now int64) bool {
	if pve == nil {
		return false
	}
	ch3 := pve.Chapters[chapter3ID]
	if ch3 == nil {
		return false
	}
	cFinal, hasCombat := ch3.Sections[chapter3FinalCombatSection]
	pFinal, hasPlot := ch3.Sections[chapter3FinalPlotSection]
	cPass := hasCombat && cFinal != nil && cFinal.State == model.SectionStatePass
	pPass := hasPlot && pFinal != nil && pFinal.State == model.SectionStatePass
	if !cPass && !pPass {
		return false
	}
	order := Chapter4SectionOrderIDs()
	if len(order) == 0 {
		return false
	}
	first := order[0]
	changed := false
	ch4, ok := pve.Chapters[chapter4ID]
	if !ok || ch4 == nil {
		ch4 = &model.PlayerChapter{
			ChapterID:     chapter4ID,
			StarCount:     0,
			Chests:        initChapterChests(chapter4ID),
			Sections:      make(map[int32]*model.PlayerSection),
			LastSectionID: first,
			IsNew:         true,
			UpdatedAt:     now,
		}
		pve.Chapters[chapter4ID] = ch4
		changed = true
	}
	// 整表预填 Lock（同第二/三章）：unlockNextSection 只升级已在 map 中的下一关。
	for _, secID := range order {
		if _, ok := ch4.Sections[secID]; !ok {
			ch4.Sections[secID] = &model.PlayerSection{
				SectionID: secID,
				ChapterID: chapter4ID,
				State:     model.SectionStateLock,
				PassCount: 0,
				StarBits:  0,
				Stars:     initSectionStars(secID),
				UpdatedAt: now,
			}
			changed = true
		}
	}
	if ch4.Chests == nil {
		ch4.Chests = initChapterChests(chapter4ID)
		changed = true
	}
	if ch4.LastSectionID == 0 {
		ch4.LastSectionID = first
		changed = true
	}
	// 首节点只升级不降级：Lock→Unlock；已 Pass 保持不动。
	if node := ch4.Sections[first]; node != nil && node.State == model.SectionStateLock {
		node.State = model.SectionStateUnlock
		node.UpdatedAt = now
		changed = true
	}
	if changed {
		ch4.UpdatedAt = now
	}
	return changed
}
