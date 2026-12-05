package storage

import (
	"time"

	"server/model"
)

// Chapter 1 section ordering
var Chapter1SectionOrder = []int32{
	16100101, 16100102, 16900101, 16100103, 16100104,
	16900102, 16100105, 16900103, 16100106, 16100107,
	16900104, 16100108, 16100109, 16900105, 16100110,
}

// Chapter 2 section ordering (play order; S2-1~3 specials excluded, mirroring ch1).
// 真源：客户端 ChapterData_Xls 第 2 章 sections（t1 §5.2）去支线 special 后的 16 关：
// 10 战斗 + 6 剧情，首节点即 16910201「2-故事1 寒州」（plotlock=0，可直接点）。
var Chapter2SectionOrder = []int32{
	16910201, 16110201, 16110202, 16910202, 16110203, 16110204,
	16910203, 16110205, 16910204, 16110206, 16110207, 16910205,
	16110208, 16110209, 16910206, 16110210,
}

// Chapter3SectionOrder 第三章（30010003）游玩顺序表（t217 补齐章节解锁链）。
//
// 【真源】不写死数组，由 chapter3SectionOrder 从配表现算：
//   - 关卡集合 = SectionData_Xls.chapter==30010003 的全部行（config.GetChapterSectionIDs，
//     已是 id 升序；第三章实测 = 16100201..16100210 战斗关 + 16900201.. 剧情关）；
//   - 顺序 = 按地图节点横坐标 sectionPosX 升序（同 x 再按 sectionPosY、id）：
//     3-故事1(0) → 3-1(300) → 3-故事2(550) → 3-2(700) → 3-3(1100) → …。
//     第三章 id 与游玩顺序不一致（169002xx 剧情关全部大于 161002xx 战斗关），
//     纯 id 升序会把 3-故事2 排到 3-2 之后（t245 实机：3-1 通关后服务端点亮
//     3-2，前置剧情关 3-故事2 仍 Lock 且客户端不渲染 Lock 节点，点 3-2 只弹
//     「请先阅读前置剧情关：3-故事2」）。
//   - 支线/特殊关不进主线顺序：branchType!=0 的行排除（第三章 16100221..16100223
//     「特殊关3-1..3-3」branchType=1；反证：第二章同规则 19 行 → 16 关字面量数组）；
//   - 配表缺坐标列时退回旧口径：[剧情首关] + 其余主线关 id 升序。
//
// 【边界】配表未加载时为空；chapterSectionOrder 返回 false，调用方沿用既有
// 「未收录章节退回 id 升序」约定（见 chapterSectionOrder 注释）。
// 【刷新】Chapter3SectionOrderIDs 每次按配表重算并刷新本快照（幂等）。
var Chapter3SectionOrder []int32

// Chapter4SectionOrder 第四章（30010004）游玩顺序表。
// 【刷新】Chapter4SectionOrderIDs 每次按配表重算并刷新本快照（幂等）。
var Chapter4SectionOrder []int32

// initDefaultPveState initializes fresh PVE progress
func (s *Store) initDefaultPveState(uid int32) *model.PlayerPveState {
	now := time.Now().Unix()

	// 1. Chapter 1 (30010001)
	ch1 := &model.PlayerChapter{
		ChapterID: 30010001,
		StarCount: 0,
		// 宝箱一律按 ChapterData_chapterChest ↔ ChapterchestData_Xls 建
		// （t69：旧实现写死 1001/1002/1003 且把活动族 81001001..3 错挂本章，
		// 阈值与奖励也与配表不符 —— 1003 真实奖励是 1018×2，不是钻石 100）。
		Chests:        initChapterChests(30010001),
		Sections:      make(map[int32]*model.PlayerSection),
		LastSectionID: 16100101,
		IsNew:         true,
		UpdatedAt:     now,
	}

	// 1-1 is unlocked by default
	for idx, secID := range Chapter1SectionOrder {
		state := model.SectionStateLock // 0: locked
		if idx == 0 {
			state = model.SectionStateUnlock // 1: unlocked
		}
		ch1.Sections[secID] = &model.PlayerSection{
			SectionID: secID,
			ChapterID: 30010001,
			State:     state,
			PassCount: 0,
			StarBits:  0,
			// 星位按 SectionData_Xls.sectionStar 建（配表未加载时为 nil，
			// 由 SettleBattle 里的 ensureSectionStarsLocked 补齐）
			Stars:         initSectionStars(secID),
			FirstPassTime: 0,
			UpdatedAt:     now,
		}
	}

	// 2. Spire
	spire := &model.PlayerSpire{
		CurrentFloor:   1001,
		MaxFloor:       1001,
		MopUpFloor:     1001,
		IsDailyRaided:  false,
		DailyResetTime: now,
		RewardedFloors: []int32{},
		UpdatedAt:      now,
	}

	// 3. Counterfeit Copies
	counterfeits := map[int32]*model.PlayerCounterfeit{
		10101: {
			GroupID:        1,
			DungeonID:      10101,
			ClearedToday:   false,
			DisplayState:   1, // Unlocked
			DailyPassCount: 0,
			ResetTime:      now,
		},
		10201: {
			GroupID:        2,
			DungeonID:      10201,
			ClearedToday:   false,
			DisplayState:   1, // Unlocked
			DailyPassCount: 0,
			ResetTime:      now,
		},
		10301: {
			GroupID:        3,
			DungeonID:      10301,
			ClearedToday:   false,
			DisplayState:   1, // Unlocked
			DailyPassCount: 0,
			ResetTime:      now,
		},
		10501: {
			GroupID:        4,
			DungeonID:      10501,
			ClearedToday:   false,
			DisplayState:   1, // Unlocked
			DailyPassCount: 0,
			ResetTime:      now,
		},
		10601: {
			GroupID:        5,
			DungeonID:      10601,
			ClearedToday:   false,
			DisplayState:   1, // Unlocked
			DailyPassCount: 0,
			ResetTime:      now,
		},
	}

	return &model.PlayerPveState{
		UID:          uid,
		Chapters:     map[int32]*model.PlayerChapter{30010001: ch1},
		Spire:        spire,
		Counterfeits: counterfeits,
	}
}

// GetPlayerPveState returns or initializes player PVE state
func (s *Store) GetPlayerPveState(uid int32) *model.PlayerPveState {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, ok := s.playerPveStates[uid]
	if !ok || state == nil {
		state = s.initDefaultPveState(uid)
		s.playerPveStates[uid] = state
	} else if s.alignExistingChapterChestsLocked(state) {
		// G3（存档侧）：已有章节的宝箱列与配表对齐（补缺、剔幻影 id、刷新阈值）。
		// 章节记录本身按需创建（见 alignExistingChapterChestsLocked 注释：
		// 预建全 34 章会漂移「当前章」并撑破 2008 的 800B 预算）。
		s.savePlayerLocked(uid)
	}
	// t5 日常作战：补齐热熔裂缝 / 属性塔 / 猫球难题的进度字段并执行每日刷新。
	// 旧存档（t5 之前）没有这些字段，不补齐会让 2005 只能下发写死的单层与空数组，
	// 客户端 UITowerCtrl/UICatBallProblemCtrl 直接崩或入口隐藏。
	if s.ensureT5PveLocked(state, time.Now().Unix()) {
		s.savePlayerLocked(uid)
	}
	// t72 日常作战：补齐「压制暗区」进度结构（旧存档没有 dark_areas 字段）。
	// 只补结构、不预填 ClearFloors —— 新玩家必须 8 层全未通关，
	// 否则客户端 GetDarkAreaDisplayData 过滤后 serverData 为空，
	// UIDarkAreaCtrl.Start 的 chapterlevels[0] 取 nil 直接崩。
	if s.ensureDarkAreaLocked(state, time.Now().Unix()) {
		s.savePlayerLocked(uid)
	}
	// t2 日常作战：补齐「资源本（捕获猫球/赏金/晶片/专武）」的次数与通关账本。
	// 只补结构、不预填通关 —— 新玩家必须一关未通，否则 2005 会把整组下发成
	// 已完成（客户端用 section 条数当游标，见 storage/pve_event_quest.go 文件头）。
	if s.ensureEventQuestLocked(state, time.Now().Unix()) {
		s.savePlayerLocked(uid)
	}
	// t3 章节解锁：已通关 1-10 的老存档回填第二章（上报用户已三星通关 1-10 但
	// 第二章仍锁定；不回填则必须重打 1-10 才能解锁）。新存档 1-10 未通关时
	// 直接返回 false，零副作用。
	if s.ensureChapter2UnlockLocked(state, time.Now().Unix()) {
		s.savePlayerLocked(uid)
	}
	// t217 第三章解锁：已通关 2-10 的老存档回填 30010003（口径同第二章，幂等）。
	if s.ensureChapter3UnlockLocked(state, time.Now().Unix()) {
		s.savePlayerLocked(uid)
	}
	// 第四章解锁：已通关 3-10 或 3-故事9 的老存档回填 30010004（幂等）。
	if s.ensureChapter4UnlockLocked(state, time.Now().Unix()) {
		s.savePlayerLocked(uid)
	}
	// 剧情关解锁回补：老存档里剧情关停在 Lock(0) 时玩家看不到「待看」节点，
	// 后面 plotlock 指向它的战斗关也就永远起不来。此处只在每次载入存档时把
	// **前一战斗关已 Pass 的 Lock 剧情关回升到 Unlock(1)**，绝不代打 Pass：
	// 客户端只有 Play 播完/跳过才发 2010（work/_apk_uisection.lua:2043），
	// 服务端置 Pass 等于替玩家跳过剧情。
	// 必须放在 ensureChapter2/3 之后：那两步只建 Lock 的骨架，此处才按
	// "前一关已 Pass" 点亮第一格，二者顺序颠倒也能收敛，但一次到位更省一次落盘。
	if s.ensureMainStoryChapterUnlocksLocked(state, time.Now().Unix()) {
		s.savePlayerLocked(uid)
	}
	// 困难 1-17：按已核 Functionopen、普通前置和前一困难末战幂等建章；
	// 已有章再按 sectionRoad 补齐真实 Unlock，不复制普通 Pass。
	if s.repairHardChapterUnlockChainLocked(state, time.Now().Unix()) {
		s.savePlayerLocked(uid)
	}
	if s.repairChapterUnlockChainLocked(state, time.Now().Unix()) {
		s.savePlayerLocked(uid)
	}
	return state
}

// GetPlayerChapter returns chapter progress
func (s *Store) GetPlayerChapter(uid, chapterID int32) (*model.PlayerChapter, bool) {
	pve := s.GetPlayerPveState(uid)
	s.mu.RLock()
	defer s.mu.RUnlock()

	ch, ok := pve.Chapters[chapterID]
	return ch, ok
}

// GetPlayerSection returns section progress
func (s *Store) GetPlayerSection(uid, sectionID int32) (*model.PlayerSection, bool) {
	pve := s.GetPlayerPveState(uid)
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, ch := range pve.Chapters {
		if sec, ok := ch.Sections[sectionID]; ok {
			return sec, true
		}
	}
	// t54：活动关进度在独立容器里（不属于任何主线章节）。
	if sec, ok := pve.ActivitySections[sectionID]; ok && sec != nil {
		return sec, true
	}
	return nil, false
}

// PassedSections 返回该玩家已通关关卡的 id -> 首次通关时间（秒）快照。
//
// t9 图鉴门控用：图鉴解锁组的 id 与关卡 sectionId 同一编号体系（组 id == 关卡 id），
// 只有 State==Pass 的组才允许下发给客户端。这里一次性返回快照，避免登录组装里对
// 759 个解锁组逐一加锁（GetPlayerSection 每次都会走 GetPlayerPveState 的写锁与
// 存档迁移检查，759 次代价过高）。
//
// 只收 State==Pass：State==Unlock（已开放未通关）绝不能算解锁图鉴，
// 否则第一次进 1-1 就会把 1-1 的剧情图鉴标成已完成。
func (s *Store) PassedSections(uid int32) map[int32]int64 {
	pve := s.GetPlayerPveState(uid)
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make(map[int32]int64, len(Chapter1SectionOrder))
	if pve == nil {
		return out
	}
	for _, ch := range pve.Chapters {
		if ch == nil {
			continue
		}
		for id, sec := range ch.Sections {
			if sec == nil || sec.State != model.SectionStatePass {
				continue
			}
			out[id] = sec.FirstPassTime
		}
	}
	// t54/t68：活动关进度存在独立容器 ActivitySections，不在任何章节的
	// Sections 里；12003 活动面板、图鉴与任务门控读 PassedSections，漏掉会
	// 让活动通关不可见（t68 回归）。
	for id, sec := range pve.ActivitySections {
		if sec == nil || sec.State != model.SectionStatePass {
			continue
		}
		out[id] = sec.FirstPassTime
	}
	return out
}
