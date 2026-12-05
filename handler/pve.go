package handler

import (
	"errors"
	"fmt"
	"log"
	"time"

	"google.golang.org/protobuf/proto"
	"server/config"
	"server/game"
	"server/model"
	"server/pb"
	"server/storage"
)

// enableSectionExpansion 控制 2008/2003 是否把「配表里的全部未隐藏关卡」
// 补进 info.Sections。
//
// 默认 false（最小回退）：只下发存档进度关卡，避免载荷从 594B 膨胀到
// 5944B 并污染客户端章节 open/lastSectionId 逻辑。
const enableSectionExpansion = false

// PveHandler handles PVE stages, battles, chests and sweeps
type PveHandler struct {
	store *storage.Store
}

// NewPveHandler creates a new PveHandler
func NewPveHandler(store *storage.Store) *PveHandler {
	return &PveHandler{store: store}
}

// HandlePve (MsgID: 2005) - Return PVE subsystem mirror with 100% deep nil-safety
func (h *PveHandler) HandlePve(uid int32, req *pb.Pve) (*pb.Pve_S2C, error) {
	pve := h.store.GetPlayerPveState(uid)
	if pve == nil {
		log.Printf("[PVE] Initializing default PVE state for uid %d", uid)
	}

	resp := &pb.Pve_S2C{
		ErrorCode:   proto.Int32(int32(pb.Err_Success)), // 9 (Success)
		BranchStory: &pb.BranchStory{},
		// 觉醒材料：真源表缺失（见文件下部 awakenMateriaSkeleton 的证据注释），
		// 只下发配表 id 列给出的 3 个组骨架，成员保留已核实的首个真实 id。
		// 旧实现只发 group 1，客户端 UIAwakenCtrl.lua:258 对
		// AwakenChapter(bigchapterid).materia 无 nil 守卫，打开「属性2/属性3」
		// 材料页必崩。
		AwakeningMateria: h.store.BuildAwakeningMateria(uid),
		// 热熔裂缝：按 SpiregroupData[2].leves（102 层）与存档进度真实装配。
		// 旧实现写死单层 {1001,false,1,false} + Time=0，客户端 UITowerCtrl.Start
		// 因 Towertime()==0 显示测试文案，且塔面只有 1 层可点。
		ClimbingTowers: h.store.BuildClimbingTowers(uid),
		// 目标歼灭（讨伐）：按存档进度真实装配（t231）。
		// 下发形态 = 「已通关的连续前缀 + 当前这一关」，每条 clear 与存档
		// PlayerPveState.Counterfeits 一一对应：客户端
		// client_dump/lua/Data/PveDataManager.lua:488-521 直接读成员 .clear，
		// client_dump/lua/UI/UICrusade/UICrusadeCtrl.lua:151/477 用
		// #serverData.counterfeit 当「解锁到第几阶」，成员多一条/少一条都会错位。
		// 旧实现发的是 t9 骨架（每组写死 1 条、clear 恒 false），于是无论打多少遍
		// 客户端都显示「第一阶段可打、第二阶段起上锁」，通关也不留痕。
		CounterfeitCopies: h.store.BuildCounterfeitCopies(uid),
		// 区域探索：MazegroupData_Xls 只有 2 行有损导出（leves 被截断），
		// MazeData_Xls 6 行且无 server 副本 ⇒ 不下发任何迷宫组（fail-closed）。
		// 客户端对此安全：UIMazeChapterCtrl.lua:151-176 ShowCell 用
		// #m_AllMazeData.mazaGroup 控制循环，空表只是让 2 个格子的 lock 图标
		// 保持锁定态，不会 nil 崩，也不会伪造任何「已解锁/已通关」状态。
		RegionalExploration: h.store.BuildRegionalExploration(uid),
		// eventGroup.chapters 是「日常作战 / 资源」页签的数据源：
		// 客户端 UICopyMainCtrl.lua:860/892/923/950 对 EventChapter(4..7) 是
		// 无守卫调用（.remainingTime），空数组时整块列表空白、点开页签必 nil 索引。
		EventGroup: &pb.EventQuests{
			Chapters: h.buildEventGroupChapters(uid),
		},
		// 世界BOSS：WeeklybossgroupData/WeeklybossData 同样只有有损客户端导出
		// （15 组 / 100 行），且「本周是哪一组」属于运营数据，工作区内无真源，
		// 因此不发任何关卡（fail-closed，不伪造关卡与奖励）。
		// 但 id 必须是配表里真实存在的组 key：Systemconfig 99900200.data1==1
		// 时主城「世界BOSS」页签可见（UICopyMainCtrl.lua:354），点开走
		// UIWeekBossCtrl.lua:84 group=WeeklybossgroupData.GetExcelData(id)，
		// id=0 时 group 为 nil，:144 group.audioId 直接崩。取 1 与客户端自身的
		// 兜底一致（UICopyMainCtrl.lua:989 wb and wb.id or 1），且 1 是配表
		// 真实存在的组（WeeklybossgroupData_Xls id 1..15）。
		//
		// t244：Time 不能发 0。客户端把它当周 BOSS 刷新计时器
		// （UICopyMainCtrl.lua:288 m_nextRefreshTime_weeklyBoss，:186
		// Now() >= time 就 SendMsg_GetPveData），0 会恒真 ⇒ 每秒一次 2005，
		// 而 RequestCenter.WriteBuffer 默认 _dialog=true ⇒ 每秒弹「通讯中…」。
		// 发真实的「下周一 05:00」后客户端只在到点时刷新一次。
		//
		// t12 起不再发空骨架：BuildWeeklyBoss 按 WeeklybossgroupData/Data/
		// recommendData 三张真源表（server/data/config/Weeklyboss*_Xls.json，
		// 由 client_dump/lua/Game/Excel/*_Xls.lua 完整转换）真实装配本周一组，
		// 含 waypointLevel（id/clear + 注入的 buffId/buffTarget/lId）与
		// ≥3 条 recommendAG（agId + 注入的 buffId）。
		//
		// 配表缺失（部署故障）时 BuildWeeklyBoss 回 nil：此时**必须**退回
		// 非空骨架 —— weeklyBoss 是 opt 字段，nil 会被整体省略，客户端
		// PveDataManager.lua:169-170 只在不为空时覆盖，保留旧值即安全；
		// 但 Systemconfig 99900200.data1==1 时主城「世界BOSS」页签可见
		// （UICopyMainCtrl.lua:354），点开 UIWeekBossCtrl.lua:84 用 id 查
		// WeeklybossgroupData_Xls，id 必须是真实存在的组号（配表 1..15），
		// 少于 1 会让 group=nil 并在 :143 group.audioId 崩。
		WeeklyBoss: h.buildWeeklyBossPayload(uid),
		// 压制暗区：DarkareagroupData_Xls 全表只有 1 组 8 层（battleId
		// 28810001..28810008），旧实现恒发空数组 ⇒ 即使 FunctionOpen 36 放行，
		// 客户端 UICopyMainCtrl.lua:78-82 的 #PveDataManager.darkAreaGroupData()==1
		// 也对 nil/空表取长度崩。state 只发 0（未通关）/2（已通关），
		// 且保证至少一层为 0（见 storage.BuildDarkAreaGroup 的地雷 B 守护）。
		DarkAreaGroup: h.store.BuildDarkAreaGroup(uid),
		// 属性塔 / 猫球争霸：SpiregroupData 里 spireType=2、difficulty=1 的
		// 普通组（1001/1002/1003），每层带 0=锁定/1=可挑战/2=已通关 状态。
		ColorTowerGroup: h.store.BuildColorTowerGroup(uid),
		// 猫球难题：curProblemId 必须存在，否则客户端
		// PveDataManager.lua:204-208 会把整块 catBallGroup 丢弃，
		// 日常作战页 UICopyMainCtrl.InitCatBallProblem 直接 SetActive(false) 隐藏入口。
		CatBallGroup:     h.store.BuildCatBallGroupPB(uid),
		MultiRewardTimes: proto.Int32(0),
	}

	return resp, nil
}

// HandleChoiceSection (MsgID: 2002) - Validate section, allocate BattleSession, return battle host/port
func (h *PveHandler) HandleChoiceSection(uid int32, req *pb.ChoiceSection) (*pb.ChoiceSection_S2C, error) {
	sectionID := req.GetSectionId()
	squadID := req.GetSquadId()
	bType := req.GetType()
	type1 := req.GetType1()
	type2 := req.GetType2()
	type3 := req.GetType3()

	rejectChoice := func(errCode int32) (*pb.ChoiceSection_S2C, error) {
		if h.store != nil && req.GetIsOfflineBattle() {
			h.store.AbortPendingMOHOnChoiceReject(uid, req.IsOfflineBattle)
		}
		return &pb.ChoiceSection_S2C{
			ErrorCode: proto.Int32(errCode),
			SectionId: proto.Int32(sectionID),
		}, nil
	}

	cfg := config.GetConfigManager()
	isNonActivityType := bType == storage.WeeklyBossBattleType || bType == 2 || bType == 3 || bType == 4 || bType == 5 || bType == 7 || bType == 12 || bType == 15 || bType == 19 || bType == 20
	var actMeta *config.ActivitySectionMeta
	var hasActMeta bool
	if cfg != nil && !isNonActivityType {
		actMeta, hasActMeta = cfg.ResolveActivitySectionMeta(sectionID, type2)
	}
	isActivity := bType == 9 || (hasActMeta && actMeta != nil && actMeta.SourceTable != "SectionData") || (cfg != nil && !isNonActivityType && func() bool { _, ok := cfg.ActivityChapterOfSection(sectionID); return ok }())
	if isActivity && cfg != nil {
		type1, type2 = resolveActivityTypes(cfg, sectionID, type1, type2, type3)
	}

	if known, open := storage.ActivitySectionAccessAt(
		cfg,
		sectionID,
		type1,
		time.Now().Unix(),
	); known && !open {
		log.Printf("[PVE] 2002 rejected: uid=%d section=%d 所属活动已关闭", uid, sectionID)
		return rejectChoice(int32(pb.ErrorEnum_ErrorEnum_NotOpenTime))
	}

	if h.store != nil {
		if err := h.store.HardChapterSectionEntryError(uid, sectionID); errors.Is(err, storage.ErrHardChapterSectionLocked) {
			log.Printf("[PVE] 2002 rejected: uid=%d section=%d 困难章节关卡仍锁定", uid, sectionID)
			return rejectChoice(int32(pb.Err_Locked)) // 1006
		}
		if err := h.store.NormalMainStoryPlotLockEntryError(uid, sectionID); errors.Is(err, storage.ErrNormalMainStoryPlotLocked) {
			log.Printf("[PVE] 2002 rejected: uid=%d section=%d 前置剧情未真实通关", uid, sectionID)
			return rejectChoice(int32(pb.Err_Locked))
		}
		if err := h.store.NormalMainStoryBranchEntryError(uid, sectionID); errors.Is(err, storage.ErrNormalMainStoryBranchLocked) {
			log.Printf("[PVE] 2002 rejected: uid=%d section=%d 普通主线支线前置未达成", uid, sectionID)
			return rejectChoice(int32(pb.Err_Locked))
		}
		if bType == storage.BattleTypeDarkArea && !h.store.IsDarkAreaFloorUnlocked(uid, sectionID) {
			log.Printf("[PVE] 2002 rejected: uid=%d section=%d 压制暗区前置层未通关", uid, sectionID)
			return rejectChoice(int32(pb.Err_Locked))
		}
		if isActivity {
			if errCode := h.store.CheckActivityModeEntry(uid, sectionID, type2, bType); errCode != 0 {
				log.Printf("[PVE] 2002 rejected: uid=%d section=%d 活动关卡门槛/次数校验失败 err=%d", uid, sectionID, errCode)
				return rejectChoice(errCode)
			}
		}
	}

	var trialCustomIDs []int32
	isTrial := false
	if cfg != nil && bType != 7 {
		if cfg.IsTrialSection(sectionID) {
			isTrial = true
			trialCustomIDs, _ = cfg.SectionTrialCustomIDs(sectionID)
		} else if sec, sok := cfg.GetSection(sectionID); sok && sec != nil && sec.SectionType == 4 && len(sec.ExConfigure) > 0 {
			isTrial = true
			for _, id := range sec.ExConfigure {
				if id > 0 {
					trialCustomIDs = append(trialCustomIDs, id)
				}
			}
		}
	}
	if bType == 20 && h.store != nil && cfg != nil {
		cs, hasCS := h.store.CombatSnapshot(uid)
		if !hasCS || cs == nil || cs.Rogue == nil {
			return rejectChoice(int32(pb.Err_ParamError))
		}
		evID, battleID, ok := game.RogueActiveBattleEventID(cfg, cs.Rogue)
		if !ok || evID != sectionID || battleID <= 0 {
			log.Printf("[PVE] 2002 rejected Rogue: uid=%d reqSection=%d activeEv=%d battle=%d ok=%v", uid, sectionID, evID, battleID, ok)
			return rejectChoice(int32(pb.ErrorEnum_ErrorEnum_NodeEventNotExist))
		}
		squadID = game.RogueDefaultSquadID
		f71, ok71 := h.store.GetFormation(uid, squadID)
		if !ok71 || f71 == nil || len(f71.Slots) == 0 {
			return rejectChoice(int32(pb.Err_ParamError))
		}
		hpByAG := make(map[int32]int32, len(cs.Rogue.Ags))
		for _, a := range cs.Rogue.Ags {
			if a != nil {
				hpByAG[a.AgID] = a.HP
			}
		}
		aliveCount := 0
		for _, sl := range f71.Slots {
			if sl == nil || sl.ArmorGirlGUID <= 0 {
				continue
			}
			hp, recorded := hpByAG[sl.ArmorGirlGUID]
			if !recorded || hp > 0 {
				aliveCount++
			}
		}
		if aliveCount == 0 {
			log.Printf("[PVE] 2002 rejected Rogue: uid=%d 71号编队全员已阵亡", uid)
			return rejectChoice(int32(pb.Err_ParamError))
		}
	}
	if !isTrial && bType != 7 && h.store != nil {
		resolvedSquadID, squadErr := h.store.ResolveChoiceSquadForEntry(uid, squadID, bType, type2)
		if squadErr != 0 {
			log.Printf("[PVE] 2002 rejected: uid=%d section=%d bType=%d squad=%d 无可用出战编队 (err=%d)",
				uid, sectionID, bType, squadID, squadErr)
			return rejectChoice(squadErr)
		}
		if resolvedSquadID != squadID {
			log.Printf("[PVE] 2002 squad fallback: uid=%d section=%d bType=%d reqSquad=%d -> resolvedSquad=%d",
				uid, sectionID, bType, squadID, resolvedSquadID)
			squadID = resolvedSquadID
		}
	}
	if isActivity && h.store != nil && hasActMeta && actMeta != nil && actMeta.EnterCostID > 0 {
		if costErr := h.store.CheckSectionEntryCost(uid, actMeta.EnterCostID); costErr != 0 {
			log.Printf("[PVE] 2002 rejected: uid=%d section=%d enterCost=%d 消耗不足 err=%d",
				uid, sectionID, actMeta.EnterCostID, costErr)
			return rejectChoice(costErr)
		}
	}

	// 资源本进图只读校验当日剩余次数，不在此预扣（2003 胜利分支扣次，失败/撤退不亏次数）。
	// type==1（猫球/赏金/晶片）在次数为 0 时仍放行并随后按 NoTime 口径预检体力；type==2（专武本）在 0 次拦截 5022。
	var eventQuestRemain int32
	var isEventQuest bool
	var eventQuestEntryOK = true
	if h.store != nil {
		eventQuestRemain, isEventQuest, eventQuestEntryOK = h.store.HasEventQuestRemainTimes(uid, sectionID)
		if isEventQuest && !eventQuestEntryOK {
			log.Printf("[PVE] 2002 rejected: uid=%d section=%d 资源本当日次数已用尽", uid, sectionID)
			return rejectChoice(int32(pb.ErrorEnum_ErrorEnum_InsufficientTimes)) // 5022
		}
	}

	// multiple_reward=12 已同时承载离线挂机选项。只有普通在线专武副本 group 7
	// 才把它解释为一次结算的奖励倍数；旧客户端缺字段/填 0 继续按单倍，离线请求
	// 与其它玩法保持既有语义。次数和体力上限都按当前账号状态校验，最终在 2003
	// 同一存储锁内再次校验，避免战斗期间被其他请求消耗。
	acceptedMultipleReward := int32(1)
	if h.store != nil && cfg != nil && bType == storage.BattleTypeEventQuest && !req.GetIsOfflineBattle() {
		if eq, ok := cfg.GetEventQuest(sectionID); ok && eq != nil && eq.EventQuestGroup == storage.EventQuestMultipleRewardGroupID {
			if group, ok := cfg.GetEventQuestGroup(eq.EventQuestGroup); ok && group != nil && group.Type == 2 {
				requested := req.GetMultipleReward()
				if req.MultipleReward != nil && requested < 0 {
					return rejectChoice(int32(pb.Err_ParamError))
				}
				if requested > 1 {
					if !isEventQuest || !eventQuestEntryOK || requested > eventQuestRemain {
						log.Printf("[PVE] 2002 rejected: uid=%d section=%d group=%d multiple=%d remain=%d",
							uid, sectionID, eq.EventQuestGroup, requested, eventQuestRemain)
						return rejectChoice(int32(pb.ErrorEnum_ErrorEnum_InsufficientTimes))
					}
					unitCost := h.store.BattleEnergyCost(uid, sectionID, bType)
					totalCost := int64(unitCost) * int64(requested)
					havePower := h.store.CurrencyBalance(uid, pb.CoinStrength)
					if unitCost < 0 || totalCost > int64(havePower) {
						log.Printf("[PVE] 2002 rejected: uid=%d section=%d multiple=%d powerNeed=%d powerHave=%d",
							uid, sectionID, requested, totalCost, havePower)
						return rejectChoice(int32(pb.ErrorEnum_ErrorEnum_NoPower))
					}
					acceptedMultipleReward = requested
				}
			}
		}
	}

	// Check stamina for non-activity/non-trial/non-boss modes using the same uid-aware resolver as 2003 settlement.
	if bType == storage.BattleTypeDarkArea {
		if cost := storage.BaseEnergyCost(sectionID, bType); cost > 0 && h.store != nil && h.store.CurrencyBalance(uid, pb.CoinStrength) < cost {
			log.Printf("[PVE] 2002 rejected: uid=%d section=%d 暗区体力不足 need=%d have=%d",
				uid, sectionID, cost, h.store.CurrencyBalance(uid, pb.CoinStrength))
			return rejectChoice(int32(pb.ErrorEnum_ErrorEnum_NoPower)) // 5013
		}
	} else if !isTrial && !isActivity && bType != storage.WeeklyBossBattleType && bType != 7 && bType != 12 && bType != 15 && bType != 19 && bType != 20 && h.store != nil {
		zeroCost := false
		if cfg != nil {
			if sec, sok := cfg.GetSection(sectionID); sok && sec != nil && sec.MapCost == 0 {
				zeroCost = true
			}
		}
		if !zeroCost {
			cost := h.store.BattleEnergyCost(uid, sectionID, bType)
			totalCost := int64(cost)
			if acceptedMultipleReward > 1 {
				totalCost *= int64(acceptedMultipleReward)
			}
			if cost > 0 && totalCost > int64(h.store.CurrencyBalance(uid, pb.CoinStrength)) {
				log.Printf("[PVE] 2002 rejected: uid=%d section=%d bType=%d 体力不足 need=%d have=%d",
					uid, sectionID, bType, totalCost, h.store.CurrencyBalance(uid, pb.CoinStrength))
				return rejectChoice(int32(pb.ErrorEnum_ErrorEnum_NoPower)) // 5013
			}
		}
	}

	// Host and port for battle TCP server
	host, port := config.PublicBattleEndpointForUID(uid)

	sess := h.store.CreateBattleSessionForChoice(uid, sectionID, squadID, bType, host, port, acceptedMultipleReward)
	if type1 != 0 || type2 != 0 || type3 != 0 {
		h.store.SetBattleSessionTypes(uid, sess.SessionID, type1, type2, type3)
	}
	if isTrial {
		h.store.SetBattleSessionTrial(uid, sess.SessionID, true, trialCustomIDs)
	}
	log.Printf("[PVE] Allocated BattleSession %s for uid %d, section %d, squad %d type=%d types=(%d,%d,%d) isTrial=%v",
		sess.SessionID, uid, sectionID, squadID, bType, type1, type2, type3, isTrial)
	// 新建合法 PVE 会话后解除该玩家的「刚结算 RTA 防误发 2003」守卫，确保 RTA 结束后立刻转打 PVE 不受影响。
	rtaClearSettleGuardUID(uid)
	// 2002 ChoiceSection 按 req.IsOfflineBattle 三态原子对齐代理作战会话与 Options[3008]。
	if h.store != nil {
		h.store.ReconcileMOHOnChoiceSection(
			uid,
			req.IsOfflineBattle,
			sectionID,
			squadID,
			bType,
			type1,
			type2,
			type3,
			sess.SessionID,
			isTrial,
		)
	}

	return &pb.ChoiceSection_S2C{
		ErrorCode: proto.Int32(int32(pb.Err_Success)), // 9
		Host:      proto.String(host),
		Port:      proto.Int32(port),
		SectionId: proto.Int32(sectionID),
	}, nil
}

// HandleSettleAccounts (MsgID: 2003) - Settle battle outcome, update section/chapter, deduct stamina
// granted 透出本次实际入包的道具/装备快照（网关拼 10011 用）；失败时为 nil。
func (h *PveHandler) HandleSettleAccounts(uid int32, req *pb.SettleAccounts) (*pb.SettleAccounts_S2C, *pb.ChapterListPush_S2C, *storage.SettleGrantDetail, error) {
	sectionID := req.GetSectionId()
	isWin := req.GetIsWin()
	tasks := req.GetTasks()
	agExp := req.GetAgExp()
	log.Printf("[PVE] 2003 settle uid=%d section=%d isWin=%v tasks=%d", uid, sectionID, isWin, len(tasks))

	// 纵深防御（RTA 撤退误发空体 2003 事故）：
	// 若玩家当前处于 live RTA 或 60s 内刚结算过 RTA（且未通过 2002 ChoiceSection 开启新 PVE 会话），
	// 收到空体 section=0 的 2003 一律拒绝回放旧 PVE 收据。
	// 已精读客户端 DataManager.OnSettleAccountsCallBack:1549-1574、MapUIControl.OnSettleAccountsCallBack:157-195
	// 与 EventDispatcher.lua:112-116：errorCode=ErrorEnum_DEFAULT(-9999) 时两侧均跳过结算弹窗与断连且静默不弹提示。
	if sectionID == 0 {
		if blocked, reason := rtaSettleGuardReason(uid, time.Now()); blocked {
			log.Printf("[PVE] 2003 settle blocked by RTA defense-in-depth: uid=%d reason=%s", uid, reason)
			return &pb.SettleAccounts_S2C{
				ErrorCode: proto.Int32(int32(pb.ErrorEnum_ErrorEnum_DEFAULT)),
				SectionId: proto.Int32(0),
				IsWin:     proto.Bool(false),
			}, nil, nil, nil
		}
	}

	// ★服务端权威补正（1-1「战斗失败」事故的第二个根因）
	//
	// 客户端 RequestCenter.SendMsg_SettleAccounts 打的是一个**空 protobuf**
	// （section/isWin 都不在包体里，通关状态走 WriteBuffer 第 3 参，不进 pb），
	// 所以服务端收到的恒是 sectionId=0、isWin=false。旧代码直接信任它，
	// 于是主线终战刚打赢也会回 isWin=false，客户端
	// MapUIControl.OnSettleAccountsCallBack 走 else 分支 -> UIBattleSettlement
	// -> OpenLosePanel，实机表现为「战斗失败」（截图 work/shots/b40.png）。
	//
	// 正确来源是服务端自己的战斗会话与胜利账本：
	//   - section：本次通过 ChoiceSection 建立的 BattleSession.SectionID；
	//   - isWin  ：LastWonBattle(uid, section) == FinalBattleForSection(section)，
	//              即该关卡战斗链上最后一场确实由 6019 清场分支记账过。
	// 只有在请求里**明确带了** section/isWin（脚本、测试、旧客户端）时，
	// 才保留请求值，保证 server/tests/pve_test.go 这类直连用例不受影响。
	// t12：本次结算的玩法类型（BattleSession.BattleType）必须一起带走。
	// 异化航点（周BOSS，battleType=10，客户端 Common/Utility.lua:33 weeklyBoss=10）
	// 的关卡 id 1001-1005 / 11001-15005 与 SpireData_Xls 的塔层 id **完全重叠**，
	// 只凭 sectionID 查表会串味 —— 下面所有配置分支都会把它当成塔层/主线关。
	// 0 表示没有活跃会话（脚本/测试直连），此时保持 t12 之前的全部行为。
	var settleBattleType, settleType1, settleType2, settleType3, settleSquadID int32
	if autSess, ok := h.store.GetActiveBattleSessionByUID(uid); ok && autSess != nil {
		settleBattleType = autSess.BattleType
		settleType1 = autSess.Type1
		settleType2 = autSess.Type2
		settleType3 = autSess.Type3
		settleSquadID = autSess.SquadID
	}
	if settleBattleType == 0 && req.GetType() != 0 {
		settleBattleType = req.GetType()
	}
	// 20261130：10110 双表同号且会话未定类型（旧直连/冷启动）时，先按服务端
	// 6019 胜利账本的 battleId 归属定类型，再判断胜与记账；没有可信归属就保留
	// type=0 的历史兜底，绝不按表序猜（否则材料/讨伐会同时记账）。
	// 注意：空 2003 的 sectionID 要到下面才从会话补全，这里先取会话关卡。
	if settleBattleType == 0 {
		resolvedSection := sectionID
		if resolvedSection == 0 {
			if autSess, ok := h.store.GetActiveBattleSessionByUID(uid); ok && autSess != nil {
				resolvedSection = autSess.SectionID
			}
		}
		if resolved := h.store.LedgerResolvedDualBattleType(uid, resolvedSection); resolved != 0 {
			log.Printf("[PVE] 2003 settle: section=%d 双表同号，按胜利账本判定 battleType=%d", resolvedSection, resolved)
			settleBattleType = resolved
		}
	}

	if autSess, ok := h.store.GetActiveBattleSessionByUID(uid); ok && autSess != nil && autSess.SectionID != 0 {
		if sectionID == 0 {
			log.Printf("[PVE] 2003 settle: request carried section=0 (empty body), using authoritative session section=%d", autSess.SectionID)
			sectionID = autSess.SectionID
		}
		if !isWin {
			cfg := config.GetConfigManager()
			// t12 异化航点优先判胜：battleType=10 时关卡 id 由 WeeklybossData_Xls.battleId 唯一确定。
			if settleBattleType == 3 || settleBattleType == storage.BattleTypeCounterfeit || settleBattleType == 5 || settleBattleType == storage.BattleTypeEventQuest || settleBattleType == storage.BattleTypeDarkArea {
				var final int32
				switch settleBattleType {
				case 3:
					if row, ok := cfg.GetMaterialCopy(sectionID); ok && row != nil {
						final = row.BattleID
					}
				case storage.BattleTypeCounterfeit:
					if row, ok := cfg.GetCounterfeitCopy(sectionID); ok && row != nil {
						final = row.BattleID
					}
				case 5:
					if row, ok := cfg.GetSpireData(sectionID); ok && row != nil {
						final = row.BattleID
					}
				case storage.BattleTypeEventQuest:
					if row, ok := cfg.GetEventQuest(sectionID); ok && row != nil {
						final = row.BattleID
					}
				case storage.BattleTypeDarkArea:
					if row, ok := cfg.GetDarkArea(sectionID); ok && row != nil {
						final = row.BattleID
					}
				}
				if last, ok := h.store.LastWonBattle(uid, sectionID); final > 0 && ok && last == final {
					isWin = true
				}
			} else if settleBattleType == storage.WeeklyBossBattleType {
				wlv, wok := cfg.GetWeeklyBossLevel(sectionID)
				if last, rok := h.store.LastWonBattle(uid, sectionID); wok && wlv != nil && wlv.BattleID > 0 && rok && last == wlv.BattleID {
					log.Printf("[PVE] 2003 settle: weekly boss waypoint %d (group=%d battle=%d) cleared by server ledger -> treat as WIN", sectionID, wlv.Group, wlv.BattleID)
					isWin = true
				}
			} else if settleBattleType == 1 || settleBattleType == 2 {
				if final, ok := cfg.FinalBattleForSection(sectionID); ok {
					if last, won := h.store.LastWonBattle(uid, sectionID); won && last == final {
						isWin = true
					}
				}
			} else if settleBattleType == 9 {
				if final, fok := cfg.FinalBattleForSection(sectionID); fok {
					if last, rok := h.store.LastWonBattle(uid, sectionID); rok && last == final {
						log.Printf("[PVE] 2003 settle: activity section %d cleared by server ledger battle %d -> treat as WIN", sectionID, last)
						isWin = true
					}
				} else if actMeta, aok := cfg.ResolveActivitySectionMeta(sectionID, settleType2); aok && actMeta != nil && actMeta.BattleID > 0 {
					if last, rok := h.store.LastWonBattle(uid, sectionID); rok && last == actMeta.BattleID {
						log.Printf("[PVE] 2003 settle: activity %s stage %d (battle=%d) cleared by server ledger -> treat as WIN", actMeta.SourceTable, sectionID, actMeta.BattleID)
						isWin = true
					}
				}
			} else if final, fok := cfg.FinalBattleForSection(sectionID); fok && settleBattleType == 0 {
				if last, rok := h.store.LastWonBattle(uid, sectionID); rok && last == final {
					log.Printf("[PVE] 2003 settle: request isWin=false but server ledger shows final battle %d cleared for section %d -> treat as WIN", last, sectionID)
					isWin = true
				}
			} else if spire, sok := cfg.GetSpireData(sectionID); settleBattleType == 0 && sok && spire != nil && spire.BattleID > 0 {
				// t5 日常作战：热熔裂缝 / 属性塔的层 id（1001..、101001..）不在
				// MapData_Xls 里，FinalBattleForSection 必然未命中，上面的主线
				// 权威判胜不会执行。而客户端 2003 打的是空 protobuf（isWin 恒
				// false），若不管，塔层无论胜负都会记成失败。这里改以配表
				// SpireData.battleId 为唯一真源，比对服务端战斗胜利账本
				// （6019 清场时由 tcp_server 记账），与主线同一机制。
				if last, rok := h.store.LastWonBattle(uid, sectionID); rok && last == spire.BattleID {
					log.Printf("[PVE] 2003 settle: spire floor %d (group battle=%d) cleared by server ledger -> treat as WIN", sectionID, spire.BattleID)
					isWin = true
				}
			} else if settleBattleType == 0 && allowDarkAreaFallback(settleBattleType) && func() bool {
				dark, dok := cfg.GetDarkArea(sectionID)
				return dok && dark != nil && dark.BattleID > 0
			}() {
				dark, _ := cfg.GetDarkArea(sectionID)
				// t72 日常作战：压制暗区的层 id（1..8）既不在 MapData_Xls
				// 也不在 SpireData_Xls，前两条分支都必然未命中。客户端 2003
				// 请求体是空 protobuf（isWin 恒 false），若不补判胜，暗区每层
				// 无论胜负都会被记成失败、进度永远推不动。这里以配表
				// DarkareaData.battleId 为唯一真源，比对服务端战斗胜利账本
				// （6019 清场时由 tcp_server 记账），与主线/塔层同一机制。
				if last, rok := h.store.LastWonBattle(uid, sectionID); rok && last == dark.BattleID {
					log.Printf("[PVE] 2003 settle: dark area floor %d (battle=%d) cleared by server ledger -> treat as WIN", sectionID, dark.BattleID)
					isWin = true
				}
			} else if eq, eok := cfg.GetEventQuest(sectionID); settleBattleType == 0 && eok && eq != nil && eq.BattleID > 0 {
				// t2 资源本（前往作战 -> 资源页签 / 活动资源关）：sectionId 11000100 /
				// 22000100 / 33000100 / 44000100 既不在 MapData_Xls 也不在
				// SectionData_Xls，进图内容走 EventquestData 的 scene+battleId，因此
				// FinalBattleForSection 必然未命中、上面的主线权威判胜不会执行。
				// 客户端 2003 发的是空 protobuf（isWin 恒 false），若不管，资源本每次
				// 结算都会被记成失败、首通与扫荡永远推不动。真源取配表 battleId，
				// 与服务端 6019 记账的胜利账本比对，机制与主线/塔层/暗区一致。
				if last, rok := h.store.LastWonBattle(uid, sectionID); rok && last == eq.BattleID {
					log.Printf("[PVE] 2003 settle: event quest %d (group=%d battle=%d) cleared by server ledger -> treat as WIN", sectionID, eq.EventQuestGroup, eq.BattleID)
					isWin = true
				}
			} else if mat, mok := cfg.GetMaterialCopy(sectionID); settleBattleType == 0 && mok && mat != nil && mat.BattleID > 0 {
				// t166 数据采集（觉醒材料本 10010..10046）：同样不在 MapData_Xls / SectionData_Xls，
				// 进图走 MaterialData.scene + battleId，以服务端 6019 记账的胜利账本比对判胜。
				if last, rok := h.store.LastWonBattle(uid, sectionID); rok && last == mat.BattleID {
					log.Printf("[PVE] 2003 settle: material copy %d (group=%d battle=%d) cleared by server ledger -> treat as WIN", sectionID, mat.Group, mat.BattleID)
					isWin = true
				}
			} else if cf, cok := cfg.GetCounterfeitCopy(sectionID); settleBattleType == 0 && cok && cf != nil && cf.BattleID > 0 {
				if last, rok := h.store.LastWonBattle(uid, sectionID); rok && last == cf.BattleID {
					log.Printf("[PVE] 2003 settle: counterfeit copy %d (group=%d battle=%d) cleared by server ledger -> treat as WIN", sectionID, cf.Group, cf.BattleID)
					isWin = true
				}
			} else if actMeta, aok := cfg.ResolveActivitySectionMeta(sectionID, settleType2); settleBattleType == 0 && aok && actMeta != nil && actMeta.BattleID > 0 {
				if last, rok := h.store.LastWonBattle(uid, sectionID); rok && last == actMeta.BattleID {
					log.Printf("[PVE] 2003 settle: activity %s stage %d (battle=%d) cleared by server ledger -> treat as WIN", actMeta.SourceTable, sectionID, actMeta.BattleID)
					isWin = true
				}
			}
		}
	}

	// t3 战姬试用（trail=7）结算短路：试用战斗不写任何存档（pve_states/章节/掉落/支援解锁/任务计数）。
	// 客户端 2003 是空 protobuf（section=0/isWin=false），服务端自动补正取活跃会话 section(1..8) 时
	// 会命中 DarkareaData 造成暗区污染（junk 状态/假失败），因此 trail 会话必须在 SettleBattle 之前短路。
	if autSess, ok := h.store.GetActiveBattleSessionByUID(uid); ok && autSess != nil && autSess.BattleType == 7 {
		log.Printf("[PVE] 2003 trail settle short-circuit: uid=%d section=%d isWin=%v (no SettleBattle)", uid, sectionID, isWin)
		h.store.UpdateBattleSessionState(autSess.SessionID, model.BattleSessionSettled)
		resp := &pb.SettleAccounts_S2C{
			ErrorCode: proto.Int32(int32(pb.Err_Success)),
			SectionId: proto.Int32(sectionID),
			IsWin:     proto.Bool(isWin),
			Type:      proto.Int32(req.GetType()),
		}
		return resp, nil, nil, nil
	}

	// Premature-win 守卫：链式地图关（有 MapData 战斗链、且不允许跳过战斗）
	// 上报胜利时，必须赢下的是链上最后一场战斗。否则说明客户端在打完
	// 整条链之前就结算了（如 1-1 只打完第一波就 2003），直接拒绝，避免
	// 把未通关的关卡记成胜利。只有「有胜利记录且与终战不符」时才拒绝；
	// 无记录（进程重启后、非战斗关）一律放行。
	if isWin && (settleBattleType == 0 || settleBattleType == 1 || settleBattleType == 2 || settleBattleType == 9) {
		cfg := config.GetConfigManager()
		if final, ok := cfg.FinalBattleForSection(sectionID); ok {
			if sec, sok := cfg.GetSection(sectionID); sok && sec.SkipBattle == 0 {
				if last, rok := h.store.LastWonBattle(uid, sectionID); rok && last != final {
					log.Printf("[PVE] 2003 premature win rejected uid=%d section=%d lastWon=%d final=%d", uid, sectionID, last, final)
					return nil, nil, nil, fmt.Errorf("section %d not cleared: last won battle %d, final battle %d", sectionID, last, final)
				}
			}
		}
	}

	if isWin && !h.store.HasSettledReceiptForActiveSession(uid, sectionID) {
		if _, isEQ, ok := h.store.HasEventQuestRemainTimes(uid, sectionID); isEQ && !ok {
			log.Printf("[PVE] 2003 rejected: uid=%d section=%d 资源本当日次数已用尽", uid, sectionID)
			return &pb.SettleAccounts_S2C{
				ErrorCode: proto.Int32(int32(pb.ErrorEnum_ErrorEnum_InsufficientTimes)),
				SectionId: proto.Int32(sectionID),
				IsWin:     proto.Bool(false),
			}, nil, nil, nil
		}
	}

	outcome, err := h.store.SettleBattleWithReceipt(uid, sectionID, isWin, tasks, agExp, settleBattleType)
	if err != nil {
		if errors.Is(err, storage.ErrNoPower) {
			log.Printf("[PVE] 2003 rejected: uid=%d section=%d 零体力不可白嫖结算", uid, sectionID)
			return &pb.SettleAccounts_S2C{
				ErrorCode: proto.Int32(int32(pb.ErrorEnum_ErrorEnum_NoPower)), // 5013
				SectionId: proto.Int32(sectionID),
				IsWin:     proto.Bool(false),
			}, nil, nil, nil
		}
		if errors.Is(err, storage.ErrSettlementBattleTypeUnknown) {
			log.Printf("[PVE] 2003 rejected: uid=%d section=%d 无可信玩法类型且无胜利账本归属", uid, sectionID)
			return &pb.SettleAccounts_S2C{
				ErrorCode: proto.Int32(int32(pb.Err_ParamError)),
				SectionId: proto.Int32(sectionID),
				IsWin:     proto.Bool(false),
			}, nil, nil, nil
		}
		if errors.Is(err, storage.ErrEventQuestMultipleTimes) {
			return &pb.SettleAccounts_S2C{
				ErrorCode: proto.Int32(int32(pb.ErrorEnum_ErrorEnum_InsufficientTimes)),
				SectionId: proto.Int32(sectionID),
				IsWin:     proto.Bool(false),
			}, nil, nil, nil
		}
		if errors.Is(err, storage.ErrHardChapterSectionLocked) || errors.Is(err, storage.ErrNormalMainStoryPlotLocked) || errors.Is(err, storage.ErrNormalMainStoryBranchLocked) {
			log.Printf("[PVE] 2003 rejected: uid=%d section=%d 入口门槛未满足", uid, sectionID)
			return &pb.SettleAccounts_S2C{
				ErrorCode: proto.Int32(int32(pb.Err_Locked)),
				SectionId: proto.Int32(sectionID),
				IsWin:     proto.Bool(false),
			}, nil, nil, nil
		}
		log.Printf("[PVE] SettleBattle error: %v", err)
		return nil, nil, nil, err
	}
	if outcome == nil {
		return nil, nil, nil, errors.New("SettleBattleWithReceipt returned nil outcome")
	}
	ch := outcome.Chapter
	rewards := outcome.Rewards
	achievedTasks := outcome.AchievedTasks
	agExpList := outcome.AgExp
	granted := outcome.Granted
	// The storage outcome is the authoritative source for the actual charged
	// amount, including the low-power cap and a replayed receipt value.
	settlePowerCost := outcome.PowerCost
	if outcome.Replayed {
		sectionID = outcome.SectionID
		isWin = outcome.IsWin
		if outcome.Receipt != nil {
			log.Printf(
				"[PVE] 2003 receipt replay uid=%d session=%s section=%d isWin=%t",
				uid,
				outcome.Receipt.SessionID,
				sectionID,
				isWin,
			)
		} else if outcome.LegacySettledNoReceipt {
			log.Printf(
				"[PVE] 2003 legacy settled replay without receipt uid=%d session=%s section=%d isWin=%t",
				uid,
				outcome.SessionID,
				sectionID,
				isWin,
			)
		} else {
			return nil, nil, nil, errors.New("replayed settle outcome has no receipt or legacy marker")
		}
	}

	if isWin && !outcome.Replayed && outcome.EventQuestTimesConsumed == 0 {
		if _, isEQ, ok := h.store.TryTakeEventQuestTimes(uid, sectionID); isEQ && !ok {
			log.Printf("[PVE] 2003 warning: uid=%d section=%d EventQuest times exhausted on settle", uid, sectionID)
		}
	}

	// t209：挂机（代理作战）期间逐场记账。The storage outcome carries the
	// exact BattleSessionID captured under the same lock as settlement. Never
	// re-read ActiveSession here: it may already point at a replacement.
	if !outcome.Replayed && outcome.SessionID != "" {
		var mohCurrency []*pb.PlayerChangeReward
		if granted != nil {
			mohCurrency = granted.Currency
		}
		supportList := outcome.SupportIDs
		if len(supportList) == 0 && h.store.SupportsEnabledForBattle(uid, sectionID, settleBattleType) {
			supportList = h.store.SupportIDsForSquad(uid, settleSquadID)
		}
		_ = h.store.RecordMOHSettle(
			uid, outcome.SessionID, sectionID, isWin,
			storage.PlayerExpForSection(sectionID), outcome.Heart,
			storage.BuildMOHSettleCost(settlePowerCost),
			storage.BuildMOHSettleRewardList(rewards, mohCurrency),
			agExpList, supportList,
		)
	}

	// 章节回包用「配表 + 进度」的章节树（t92 提炼与 2010 共用，见 pve_special.go）。
	// t12：异化航点不属于任何章节，settleWeeklyBossLocked 只回只读章节视图
	// （不打标记、不算星、不解锁下一关），这里照旧透传即可；客户端
	// UIBattleSettlement 对 weeklyBoss（BattleType=10）不消费 chapters。
	pbChapters := buildSettleChapters(config.GetConfigManager(), h.store.GetPlayerPveState(uid), ch, sectionID)

	// Replay uses the legal empty fallback and never consumes telemetry for a
	// different gameplay instance.
	var demageInfo []*pb.DemageInfo
	if outcome.Replayed {
		demageInfo = settleDemageInfo()
	} else {
		demageRecords := h.store.ConsumeBattleDamageRecords(uid, sectionID)
		demageInfo = settleDemageInfo(demageRecords...)
	}
	if len(demageInfo) == 0 {
		// 主线/日常 2003 结算客户端 UIBattlePaperCtrl / UIBattleSettlementCtrl 会直接访问
		// demageInfo[1]；当遥测为空或重放回包时补 1 条合法零值占位行，2010 非战斗分支仍保持空切片。
		demageInfo = []*pb.DemageInfo{{
			Id:     proto.Int32(0),
			Demage: proto.Int32(0),
			Suffer: proto.Int32(0),
			Resume: proto.Int32(0),
			Type:   proto.Int32(1),
			Pos:    proto.Int32(1),
			Die:    proto.Int32(0),
		}}
	}

	outType := req.GetType()
	if outType == 0 {
		outType = settleBattleType
	}
	if outType == 0 {
		if cfg := config.GetConfigManager(); cfg != nil {
			if _, ok := cfg.ActivityChapterOfSection(sectionID); ok {
				outType = 9
			} else if meta, ok := cfg.ResolveActivitySectionMeta(sectionID, settleType2); ok && meta != nil && meta.SourceTable != "SectionData" {
				outType = 9
			}
		}
	}
	outType1, outType2 := settleType1, settleType2
	if outType == 9 {
		if cfg := config.GetConfigManager(); cfg != nil {
			outType1, outType2 = resolveActivityTypes(cfg, sectionID, outType1, outType2, settleType3)
		}
	}
	outSquadID := settleSquadID
	if outSquadID <= 0 {
		outSquadID = 1
	}

	outSupport := outcome.SupportIDs
	if outSupport == nil {
		outSupport = []int32{}
	}
	resp := &pb.SettleAccounts_S2C{
		ErrorCode:        proto.Int32(int32(pb.Err_Success)), // 9
		Chapters:         pbChapters,
		SectionId:        proto.Int32(sectionID),
		AgExp:            agExpList,
		Exp:              proto.Int32(outcome.Exp),
		Rewards:          rewards,
		Tasks:            achievedTasks,
		UnlockDictionary: []int32{},
		DemageInfo:       demageInfo,
		Heart:            proto.Int32(outcome.Heart),
		Type:             proto.Int32(outType),
		IsWin:            proto.Bool(isWin),
		Support:          outSupport,
		SquadId:          proto.Int32(outSquadID),
		Power:            proto.Int32(settlePowerCost),
		PromotionReward:  []*pb.Reward{},
	}
	if outType1 > 0 || outType == 9 {
		resp.Type1 = proto.Int32(outType1)
	}
	if outType2 > 0 || outType == 9 {
		resp.Type2 = proto.Int32(outType2)
	}

	var chapterPush *pb.ChapterListPush_S2C
	if len(pbChapters) > 0 || !isDarkAreaSettlement(config.GetConfigManager(), sectionID, outType) {
		chapterPush = h.chapterListPush(uid, pbChapters)
	}
	return resp, chapterPush, granted, nil
}

func isDarkAreaSettlement(cfg *config.ConfigManager, sectionID, battleType int32) bool {
	if battleType == storage.BattleTypeDarkArea {
		return true
	}
	if cfg == nil || !allowDarkAreaFallback(battleType) {
		return false
	}
	da, ok := cfg.GetDarkArea(sectionID)
	return ok && da != nil && da.BattleID > 0
}

func allowDarkAreaFallback(battleType int32) bool {
	switch battleType {
	case 3, storage.BattleTypeCounterfeit, 5, 7, 8, 9, storage.WeeklyBossBattleType, 19, 20:
		return false
	default:
		return true
	}
}

func resolveActivityTypes(cfg *config.ConfigManager, sectionID, type1, type2, type3 int32) (int32, int32) {
	if cfg == nil || sectionID <= 0 {
		return type1, type2
	}
	r1, r2, _ := cfg.ResolveActivitySectionTypes(sectionID, type1, type2, type3)
	return r1, r2
}

// chapterListPush 组装 2008 推送体：优先用调用方给的（已发生的）章节，
// 否则退回整棵章节树。
//
// t69 契约：**2008 的 body 永不为空**。旧实现在两条路都空时返回 nil，网关就
// 不发推送（客户端仍是旧章节树）；配表异常时更会静默丢更新。现在保证至少带
// 一个合法章节条目（章节 id 取 ChapterData 首章，绝不发脏 id）。
func filterValidChapterInfos(cfg *config.ConfigManager, info []*pb.ChapterInfo) []*pb.ChapterInfo {
	if cfg == nil || len(info) == 0 {
		return nil
	}
	chapterIDs := cfg.ChapterIDs()
	if len(chapterIDs) == 0 {
		return nil
	}
	allowed := make(map[int32]struct{}, len(chapterIDs))
	for _, id := range chapterIDs {
		allowed[id] = struct{}{}
	}
	filtered := make([]*pb.ChapterInfo, 0, len(info))
	for _, item := range info {
		if item == nil {
			continue
		}
		if _, ok := allowed[item.GetChapterId()]; ok {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func (h *PveHandler) chapterListPush(uid int32, info []*pb.ChapterInfo) *pb.ChapterListPush_S2C {
	if filtered := filterValidChapterInfos(config.GetConfigManager(), info); len(filtered) > 0 {
		return &pb.ChapterListPush_S2C{Info: filtered}
	}
	if full := h.BuildChapterListInfo(uid); len(full) > 0 {
		return &pb.ChapterListPush_S2C{Info: full}
	}
	log.Printf("[PVE] WARN 章节配表为空，2008 退回最小非空体（部署故障，请检查 ChapterData_Xls）")
	return &pb.ChapterListPush_S2C{Info: []*pb.ChapterInfo{{
		ChapterId:     proto.Int32(30010001),
		Sections:      []*pb.SectionInfo{},
		Chests:        []*pb.ChestInfo{},
		LastSectionId: proto.Int32(0),
		IsNew:         proto.Int32(0),
		Display:       proto.Int32(1),
	}}}
}

// HandleGetChestReward (MsgID: 2007) - Claim chapter star chest
func (h *PveHandler) HandleGetChestReward(uid int32, req *pb.GetChestReward) (*pb.GetChestReward_S2C, *pb.ChapterListPush_S2C, error) {
	chapterID := req.GetChapterId()
	chestID := req.GetChestId()

	rewards, chests, err := h.store.ClaimChapterChest(uid, chapterID, chestID)
	if err != nil {
		// 错误码口径：仓库暂无「宝箱」专用枚举，客户端
		// DataManager.OnGetChestRewardCallBack 也只判 errorCode==Success，
		// 因此统一回 SysError(1001)；具体分支靠服务端日志与错误串区分
		// （ErrChestNotFound / ErrChestAlreadyClaimed / ErrChestStarNotEnough）。
		code := int32(pb.ErrorEnum_ErrorEnum_SysError)
		switch {
		case errors.Is(err, storage.ErrChestStarNotEnough):
			log.Printf("[PVE] 2007 拒绝：星数不足 chapter=%d chest=%d err=%v", chapterID, chestID, err)
		case errors.Is(err, storage.ErrChestAlreadyClaimed):
			log.Printf("[PVE] 2007 拒绝：重复领取 chapter=%d chest=%d err=%v", chapterID, chestID, err)
		case errors.Is(err, storage.ErrChestNotFound):
			log.Printf("[PVE] 2007 拒绝：宝箱不属于该章 chapter=%d chest=%d err=%v", chapterID, chestID, err)
		default:
			log.Printf("[PVE] 2007 拒绝：%v", err)
		}
		return &pb.GetChestReward_S2C{
			ErrorCode: proto.Int32(code),
			ChapterId: proto.Int32(chapterID),
			ChestId:   proto.Int32(chestID),
			Rewards:   []*pb.Reward{},
			Chests:    []*pb.ChestInfo{},
		}, nil, nil
	}

	resp := &pb.GetChestReward_S2C{
		ErrorCode: proto.Int32(int32(pb.Err_Success)), // 9
		ChapterId: proto.Int32(chapterID),
		ChestId:   proto.Int32(chestID),
		Rewards:   rewards,
		Chests:    chests,
	}

	ch, _ := h.store.GetPlayerChapter(uid, chapterID)
	var pushInfo []*pb.ChapterInfo
	if ch != nil {
		cfg := config.GetConfigManager()
		if _, ok := cfg.GetChapter(ch.ChapterID); ok {
			pushInfo = append(pushInfo, buildChapterInfo(cfg, h.store.GetPlayerPveState(uid), ch.ChapterID))
		} else if info := storage.BuildChapterInfoPB(ch); info != nil {
			pushInfo = append(pushInfo, info)
		}
	}

	return resp, h.chapterListPush(uid, pushInfo), nil
}

// HandleRaidSpire (MsgID: 2011) - Sweep climbing tower floor
func (h *PveHandler) HandleRaidSpire(uid int32, req *pb.RaidSpire) (*pb.RaidSpire_S2C, error) {
	rewards, getRewards, lastId, err := h.store.RaidSpire(uid, req.GetId())
	if err != nil {
		return &pb.RaidSpire_S2C{
			ErrorCode:   proto.Int32(9998),
			Rewards:     []*pb.Reward{},
			GetRewards_: []int32{},
			LastId:      proto.Int32(req.GetId()),
		}, nil
	}

	return &pb.RaidSpire_S2C{
		ErrorCode:   proto.Int32(int32(pb.Err_Success)), // 9
		Rewards:     rewards,
		GetRewards_: getRewards,
		LastId:      proto.Int32(lastId),
	}, nil
}

// HandleSkipReward (MsgID: 2013) - Skip/sweep regular battle
func (h *PveHandler) HandleSkipReward(uid int32, req *pb.SkipReward) (*pb.SkipReward_S2C, error) {
	if req != nil {
		if known, open := storage.ActivitySectionAccessAt(
			config.GetConfigManager(),
			req.GetSectionId(),
			req.GetType1(),
			time.Now().Unix(),
		); known && !open {
			log.Printf("[PVE] 2013 rejected: uid=%d section=%d 所属活动已关闭", uid, req.GetSectionId())
			return &pb.SkipReward_S2C{
				ErrorCode: proto.Int32(int32(pb.ErrorEnum_ErrorEnum_NotOpenTime)),
				History:   []*pb.OfflineBattleHistory{},
			}, nil
		}
	}

	// times 缺省按 1 处理（客户端空包/旧版请求）；显式非法次数（0/超上限）
	// 由 storage 严格拒绝（p1 用例钉死 times<=0 必须报错，不得默认成 1）。
	eff := req
	if eff == nil {
		eff = &pb.SkipReward{}
	}
	if eff.GetTimes() <= 0 {
		clone := proto.Clone(eff).(*pb.SkipReward)
		clone.Times = proto.Int32(1)
		eff = clone
	}
	history, offHistory, offReport, equips, err := h.store.SkipReward(uid, eff)
	if err != nil {
		return &pb.SkipReward_S2C{
			ErrorCode: proto.Int32(9998),
			History:   []*pb.OfflineBattleHistory{},
		}, nil
	}

	// 新铸装备（equips）由网关侧按存档差分拼 10011 field 5 推送；
	// handler 只负责回包，不在此处另开推送通道。
	_ = equips

	return &pb.SkipReward_S2C{
		ErrorCode:      proto.Int32(int32(pb.Err_Success)), // 9
		History:        history,
		OfflineHistory: offHistory,
		OfflineReport:  offReport,
		PromotionId:    proto.Int32(0),
	}, nil
}

// HandleGetMopUpReward (MsgID: 16001) - 异化航点自动扫荡（t12）。
//
// 客户端契约（已精读）：
//   - 触发：UIWeekBossCtrl.lua:257-261，2005 里 mopup>0 时 Start() 立刻发 16001；
//     领完 PveDataManager.ResetTempWeeklyBossMopUp()（PveDataManager.lua:338-340）
//     把本地 mopup 置 -1，服务端下一次 2005 也因 MopupClaimed 命中而发 0。
//   - 消费：DataManager.lua:4403-4413，errorCode==Success 才 ResetTempWeeklyBossMopUp，
//     否则 ErrorMessageHandler(errorCode) 弹错误；rewards 由
//     UIWeekBossCtrl.lua:189-213 ShowMopUpReward 直接展示（#rewards==0 则静默返回）。
//
// 真实语义：把「本周历史最高关」WeeklybossData_Xls.mopupReward 里配的奖池
// 逐池 RollRewardPool 抽取并真实入账（storage.BuildWeeklyBossMopupRewards
// 内部走 GrantRewardsLocked 并落盘），同一关只发一次。
//
// 【t16 D1：拒绝分支回真实错误码，不再一律 Success】
//
// 旧实现在所有拒绝分支都回 Err_Success + 空 rewards，把「配表没配奖池」
// 「本周没进度」「已经领过」这三种完全不同的结果压成同一个「成功但什么都没给」，
// 玩家与日志都无法区分，也无法据此收敛客户端状态。
//
// 现在按真实语义回**非 Success**，每个码在客户端都有现成通路与 i18n 文案：
//   - UIWeekBossCtrl.lua:189-194 OnGetMopUpRewardCallBack 只在 Success 时
//     调 ShowMopUpReward 并 ResetTempWeeklyBossMopUp；非 Success 不开面板
//     （所以不会出现「弹了空奖励面板」）。
//   - DataManager.lua:4403-4413 非 Success 走 ErrorMessageHandler
//     -> NetErrorMsgManager.lua:4-14 ShowErrorMsg -> 弹
//     "Neterrormsg_msg_<code>"，文案见
//     client_dump/lua/Game/Excel/I18nData_Xls.lua:13816(11000 奖励已领取)、
//     :13828(13003 该等级没有奖励)、:13841(14001 数据异常，请重启游戏)。
//
// 本客户端**没有 16001 专用**文案，所以只能用这三个通用码（不发明新码）。
//
// 映射（与 storage 侧哨兵注释一一对应）：
//
//	ErrWeeklyBossNoConfig / NoProgress / NothingToMopup -> 14001 数据异常
//	ErrWeeklyBossMopupClaimed                            -> 11000 奖励已领取
//	ErrWeeklyBossNoMopupPool                             -> 13003 该等级没有奖励
//	    （配表事实：group11-15 的 50 个关卡没配 mopupReward；
//	     是「该组没配奖池」，不是「玩法禁止扫荡」）
//
// 拒绝时**不消耗任何状态**：storage 侧所有 error 分支都在写 MopupClaimed 与
// saveLocked 之前，玩家修正/下周重置后可重试。
func (h *PveHandler) HandleGetMopUpReward(uid int32, req *pb.GetMopUpReward) (*pb.GetMopUpReward_S2C, error) {
	rewards, granted, err := h.store.BuildWeeklyBossMopupRewards(uid)
	if err != nil {
		code := int32(pb.ErrorEnum_ErrorEnum_WeeklyBossNotFind) // 14001 默认：数据异常
		switch {
		case errors.Is(err, storage.ErrWeeklyBossMopupClaimed):
			code = int32(pb.ErrorEnum_ErrorEnum_GetRepeat) // 11000 奖励已领取
			log.Printf("[WEEKLYBOSS] 16001 uid=%d 本周扫荡奖励已领取，回 %d（不重复发放）", uid, code)
		case errors.Is(err, storage.ErrWeeklyBossNoMopupPool):
			code = int32(pb.ErrorEnum_ErrorEnum_NoReward) // 13003 该等级没有奖励
			log.Printf("[WEEKLYBOSS] 16001 uid=%d 历史最高关所在组未配 mopupReward 奖池，回 %d（配表缺池）", uid, code)
		case errors.Is(err, storage.ErrWeeklyBossNoConfig):
			log.Printf("[WEEKLYBOSS] 16001 uid=%d 配表未加载，回 %d（部署故障）", uid, code)
		case errors.Is(err, storage.ErrWeeklyBossNoProgress), errors.Is(err, storage.ErrWeeklyBossNothingToMopup):
			log.Printf("[WEEKLYBOSS] 16001 uid=%d 无历史最高关，回 %d（无进度可扫荡）", uid, code)
		default:
			log.Printf("[WEEKLYBOSS] 16001 uid=%d 扫荡失败，回 %d: %v", uid, code, err)
		}
		return &pb.GetMopUpReward_S2C{
			ErrorCode: proto.Int32(code),
			Rewards:   []*pb.Reward{},
		}, nil
	}

	if len(rewards) == 0 && granted == nil {
		log.Printf("[WEEKLYBOSS] 16001 uid=%d 奖池全为空奖行，零发放", uid)
	}
	return &pb.GetMopUpReward_S2C{
		ErrorCode: proto.Int32(int32(pb.Err_Success)), // 9
		Rewards:   rewards,
	}, nil
}
