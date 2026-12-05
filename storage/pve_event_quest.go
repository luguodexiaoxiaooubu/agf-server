package storage

// 资源本（EventquestData_Xls / EventquestgroupData_Xls）进度与次数账本。
//
// ---- 客户端契约（逐条实证）----
//
//  1. 2005 Pve_S2C.eventGroup.chapters[g].section 的**条数**决定「当前可打关」：
//     client_dump/lua/UI/Misc/UIExpDungeonsCtrl.lua:384-523 LaySectionCell 里
//     `curChapter = #m_EventQuestChapterData`（= 下发且 CheckIsDisplay 通过的
//     section 数），index < curChapter 为已完成、index == curChapter 为当前关、
//     index > curChapter 为未解锁（点击弹 flytext）。全量下发 4 关会让玩家永远
//     停在「第 4 关之后的未解锁」，首通角标也永不亮。
//  2. remainingTime 是**当日剩余次数**，客户端 UIExpDungeonsCtrl.lua:216-230
//     Refresh 直接拿它拼 `剩余/上限`，并在 type==2 时于 0 次拦截进图
//     （:642-648 SectionConfirmBtn 转去 Ontext_remainCountAddBtnClick）。
//  3. buyTime 是「今日已买次数」，UIExpDungeonsCtrl.lua:205 用
//     `limitBuy - buyTime` 显示还能买几次。
//  4. 6027 回包必须带 eventGroup（字段 2），否则 PveDataManager.lua:214-226
//     UpdateEventQuestTimes 因为 `Utility.GetStringLength(tostring(msg.eventGroup))>0`
//     不成立而丢弃刷新。
//
// ---- 配表真源 ----
//
//   * EventquestgroupData_Xls：id 4/5/6/7，type 1=每日次数 2=可购买次数，
//     defaultCount=每日免费次数（组 6 为 0 属合法）、limitBuy=每日可买上限
//     （只有组 7 为 6）、itemCostId=66300601。
//   * ItemcostData_Xls[66300601].moneyCost = [{itemid:1002(钻石),costnum:90}]。
//   * EventquestData_Xls：每关一行，eventQuestGroup 指向组 id，battleId/scene
//     是进图真源（见 network.buildSectionContent 的 eventQuest 分支）。
//
// ---- 与主线的关系 ----
//
//   资源本 section（11000100 等）既不在 MapData_Xls 也不在 SectionData_Xls，
//   因此**不能**用 Chapters 记账；进度单独存在 PlayerPveState.EventQuests。
//   SettleBattle 里主线那套「找不到章节就挂 30010001」的兜底仍会跑，但那只
//   影响章节列表，资源本自身的解锁完全由本文件决定。

import (
	"errors"
	"log"
	"sort"
	"time"

	"server/config"
	"server/model"
	"server/pb"
)

const EventQuestMultipleRewardGroupID int32 = 7

var ErrEventQuestMultipleTimes = errors.New("insufficient event-quest attempts for multiple reward")

// eventQuestMultipleRewardLocked returns the accepted multiplier bound to the active battle session.
// Old sessions and every non-weapon EventQuest retain the historical single-reward behavior.
// Caller must hold s.mu.
func (s *Store) eventQuestMultipleRewardLocked(uid, sectionID, battleType int32) int32 {
	if s == nil || uid <= 0 || sectionID <= 0 || battleType != BattleTypeEventQuest {
		return 1
	}
	pve := s.playerPveStates[uid]
	if pve == nil || pve.ActiveSession == nil {
		return 1
	}
	session := pve.ActiveSession
	if session.SectionID != sectionID || session.BattleType != battleType || session.MultipleReward <= 1 {
		return 1
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return 1
	}
	eq, ok := cfg.GetEventQuest(sectionID)
	if !ok || eq == nil || eq.EventQuestGroup != EventQuestMultipleRewardGroupID {
		return 1
	}
	group, ok := cfg.GetEventQuestGroup(eq.EventQuestGroup)
	if !ok || group == nil || group.Type != 2 {
		return 1
	}
	return session.MultipleReward
}

func eventQuestIsMultipleRewardGroup(cfg *config.ConfigManager, sectionID, battleType int32) bool {
	if cfg == nil || battleType != BattleTypeEventQuest {
		return false
	}
	eq, ok := cfg.GetEventQuest(sectionID)
	if !ok || eq == nil || eq.EventQuestGroup != EventQuestMultipleRewardGroupID {
		return false
	}
	group, ok := cfg.GetEventQuestGroup(eq.EventQuestGroup)
	return ok && group != nil && group.Type == 2
}

// eventQuestBuyTimesPerRequest 单次购买上限（客户端只会发 1..6，这里放宽到 10，
// 超过即视为非法请求，避免一次请求把 limitBuy 全买光）。
const eventQuestBuyTimesPerRequest int32 = 10

// eventQuestLevels 返回某组的关卡 id 列表（升序）。
//
// 真源是 EventquestData_Xls 的全部行（config 索引 m.eventQuestSections），
// 而不是 EventquestgroupData.leves —— 导出 JSON 把 leves 截断成 "{11000100"，
// 只能恢复第一个 id。leves 仅在加载期做交叉校验（见 validateChapters）。
func eventQuestLevels(cfg *config.ConfigManager, groupID int32) []int32 {
	if cfg == nil {
		return nil
	}
	ids := cfg.GetEventQuestIDs(groupID)
	out := make([]int32, 0, len(ids))
	for _, id := range ids {
		if id != 0 {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ensureEventQuestLocked 补齐资源本进度结构并执行每日滚动。
//
// 返回是否发生改动（调用方决定是否落盘）。
// 注意：**不**预填 ClearedSections —— 新玩家必须一关未通，否则 2005 会下发
// 全通集合，客户端会认为整组已打完。
func (s *Store) ensureEventQuestLocked(pve *model.PlayerPveState, now int64) bool {
	if pve == nil {
		return false
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return false
	}
	groupIDs := cfg.EventQuestGroupIDs()
	if len(groupIDs) == 0 {
		return false
	}
	changed := false
	if pve.EventQuests == nil {
		pve.EventQuests = map[int32]*model.PlayerEventQuest{}
		changed = true
	}
	for _, gid := range groupIDs {
		g, ok := cfg.GetEventQuestGroup(gid)
		if !ok || g == nil {
			continue
		}
		eq, ok := pve.EventQuests[gid]
		if !ok || eq == nil {
			eq = &model.PlayerEventQuest{
				GroupID:         gid,
				RemainTimes:     g.DefaultCount,
				ResetTime:       nextDailyResetUnix(now),
				UpdatedAt:       now,
				ClearedSections: []int32{},
			}
			pve.EventQuests[gid] = eq
			changed = true
			continue
		}
		if eq.GroupID == 0 {
			eq.GroupID = gid
			changed = true
		}
		if eq.ResetTime <= now {
			// 每日 05:00 滚动：次数与已买次数归零，**通关进度保留**。
			eq.RemainTimes = g.DefaultCount
			eq.BuyTimes = 0
			eq.ResetTime = nextDailyResetUnix(now)
			eq.UpdatedAt = now
			changed = true
		}
	}
	return changed
}

// recordEventQuestClearLocked 在资源本战斗胜利后记账。
//
// 调用点：SettleBattle 的 isWin 分支，紧跟 recordDarkAreaClearLocked 之后。
// 非资源本 sectionID 直接返回 false，零副作用（与 recordSpireClearLocked 同构）。
// 通关记录与挑战次数扣减均只在胜利分支发生（失败/撤退不扣次数）。
func (s *Store) recordEventQuestClearLocked(pve *model.PlayerPveState, sectionID int32, now int64) bool {
	if pve == nil || sectionID == 0 {
		return false
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return false
	}
	q, ok := cfg.GetEventQuest(sectionID)
	if !ok || q == nil || q.EventQuestGroup == 0 {
		return false
	}
	s.ensureEventQuestLocked(pve, now)
	eq := pve.EventQuests[q.EventQuestGroup]
	if eq == nil {
		return false
	}
	if eq.ClearedSections == nil {
		eq.ClearedSections = []int32{}
	}
	eq.ClearedSections = appendUniqueInt32(eq.ClearedSections, sectionID)
	eq.UpdatedAt = now
	return true
}

// eventQuestClearedSetLocked 返回某组已通关集合。Caller must hold s.mu.
func (s *Store) eventQuestClearedSetLocked(pve *model.PlayerPveState, gid int32) map[int32]bool {
	out := map[int32]bool{}
	if pve == nil || pve.EventQuests == nil {
		return out
	}
	eq := pve.EventQuests[gid]
	if eq == nil {
		return out
	}
	for _, id := range eq.ClearedSections {
		out[id] = true
	}
	return out
}

// BuildEventQuestGroups 组装 2005 的 eventGroup.chapters。
//
// 每组下发「已通关 + 当前这一关」，最多到当前可打关为止：
// 客户端用条数当游标（见文件头契约 1），多下一关就会让整组显示成未解锁。
// 已全通时停在最后一关（仍下发该关，客户端把它显示成已完成）。
// 客户端 UICopyMainCtrl 对 4~7 是硬编码无守卫访问 .remainingTime ⇒ 每组必须有条目。
func (s *Store) BuildEventQuestGroups(uid int32) []*pb.EventQuestGroup {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg := config.GetConfigManager()
	groupIDs := cfg.EventQuestGroupIDs()
	if len(groupIDs) == 0 {
		log.Printf("[EVENTQUEST] 配表缺失：EventquestgroupData_Xls 无分组，2005 eventGroup 回空")
		return []*pb.EventQuestGroup{}
	}
	now := time.Now().Unix()
	state := s.playerPveStates[uid]
	if state == nil {
		state = s.initDefaultPveState(uid)
		s.playerPveStates[uid] = state
	}
	s.ensureEventQuestLocked(state, now)
	refresh := int32(nextDailyResetUnix(now))

	out := make([]*pb.EventQuestGroup, 0, len(groupIDs))
	for _, gid := range groupIDs {
		g, ok := cfg.GetEventQuestGroup(gid)
		if !ok || g == nil {
			continue
		}
		levels := eventQuestLevels(cfg, gid)
		if len(levels) == 0 {
			// 配置期已 fail-fast，这里只是防御：绝不下发空 section，
			// 否则客户端 chapterlevels 取 nil 直接崩。
			log.Printf("[EVENTQUEST] 组 %d 没有 EventquestData 关卡，跳过", gid)
			continue
		}
		cleared := s.eventQuestClearedSetLocked(state, gid)
		// curChapter = 第一条未通关的关卡下标；全通则停在最后一关。
		cur := len(levels) - 1
		for i, id := range levels {
			if !cleared[id] {
				cur = i
				break
			}
		}
		sections := make([]*pb.EventQuest, 0, cur+1)
		for i := 0; i <= cur && i < len(levels); i++ {
			id := levels[i]
			sections = append(sections, &pb.EventQuest{
				Id:      protoInt32(id),
				Clear:   protoBool(cleared[id]),
				Display: protoInt32(1),
			})
		}
		eq := state.EventQuests[gid]
		remain := g.DefaultCount
		bought := int32(0)
		if eq != nil {
			remain = eq.RemainTimes
			bought = eq.BuyTimes
		}
		out = append(out, &pb.EventQuestGroup{
			Id:              protoInt32(gid),
			Section:         sections,
			RemainingTime:   protoInt32(remain),
			BuyTime:         protoInt32(bought),
			NextRefreshTime: protoInt32(refresh),
		})
	}
	return out
}

func (s *Store) eventQuestEffectiveRemainLocked(uid, sectionID int32, now int64) (remain int32, groupType int32, isEventQuest bool, hasGroup bool) {
	cfg := config.GetConfigManager()
	if cfg == nil || sectionID == 0 {
		return 0, 0, false, false
	}
	q, found := cfg.GetEventQuest(sectionID)
	if !found || q == nil {
		return 0, 0, false, false
	}
	g, okGroup := cfg.GetEventQuestGroup(q.EventQuestGroup)
	if !okGroup || g == nil {
		return 0, 0, true, false
	}
	state := s.playerPveStates[uid]
	if state == nil || state.EventQuests == nil {
		return g.DefaultCount, g.Type, true, true
	}
	eq := state.EventQuests[q.EventQuestGroup]
	if eq == nil || eq.ResetTime <= now {
		return g.DefaultCount, g.Type, true, true
	}
	return eq.RemainTimes, g.Type, true, true
}

func (s *Store) eventQuestUseNoTimeLocked(uid, sectionID int32, now int64) (useNoTime bool, isEventQuest bool) {
	remain, gType, isEQ, hasGroup := s.eventQuestEffectiveRemainLocked(uid, sectionID, now)
	if !isEQ || !hasGroup {
		return false, isEQ
	}
	// type==1（超额奖励次数）剩余次数耗尽时继续允许挑战，消耗与掉落切换到 NoTime* 口径。
	return gType == 1 && remain <= 0, true
}

func (s *Store) eventQuestCanEnterLocked(uid, sectionID int32, now int64) (remain int32, isEventQuest bool, ok bool) {
	remain, gType, isEQ, hasGroup := s.eventQuestEffectiveRemainLocked(uid, sectionID, now)
	if !isEQ {
		return 0, false, true
	}
	if !hasGroup {
		return 0, true, false
	}
	if gType == 1 {
		return remain, true, true
	}
	return remain, true, remain > 0
}

// HasEventQuestRemainTimes 是 2002/2003 的只读入口校验：返回 (remain, isEventQuest, ok)。
//
// 口径（EventquestgroupData_Xls.type）：
//   - 非资源本 section ⇒ isEventQuest=false、ok=true（放行，主线/日常/塔全走这条）；
//   - type==1（猫球/赏金/晶片）：remain==0 时依然返回 ok=true（允许继续进图并切 NoTime 体力/掉落）；
//   - type==2（专武本组 7 等可挑战次数）：remain>0 返回 ok=true，remain<=0 返回 ok=false（拦截 5022）。
func (s *Store) HasEventQuestRemainTimes(uid, eventID int32) (remain int32, isEventQuest bool, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.eventQuestCanEnterLocked(uid, eventID, time.Now().Unix())
}

// TryTakeEventQuestTimes 扣减资源本当日剩余次数（2003 胜利分支调用）。
//
// 返回 (remain, isEventQuest, ok)：
//   - 非资源本 section ⇒ isEventQuest=false、ok=true；
//   - 资源本且 RemainTimes > 0 ⇒ 扣 1 并 ok=true；
//   - RemainTimes <= 0 且 type==1 ⇒ 不再扣减（保持 0），仍返回 ok=true；
//   - RemainTimes <= 0 且 type!=1（如 type==2 专武本）⇒ ok=false。
//
// 只对 EventquestData_Xls 里存在的 section 生效，绝不误伤 16100101 之类主线/日常关。
func (s *Store) TryTakeEventQuestTimes(uid, sectionID int32) (remain int32, isEventQuest bool, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tryTakeEventQuestTimesLocked(uid, sectionID, time.Now().Unix(), true)
}

func (s *Store) tryTakeEventQuestTimesLocked(uid, sectionID int32, now int64, persist bool) (remain int32, isEventQuest bool, ok bool) {
	return s.tryTakeEventQuestTimesCountLocked(uid, sectionID, 1, now, persist)
}

// tryTakeEventQuestTimesCountLocked consumes count daily attempts under the caller's store lock.
// Type 1 retains its historical no-time single-entry behavior; type 2 must cover the full count.
func (s *Store) tryTakeEventQuestTimesCountLocked(uid, sectionID, count int32, now int64, persist bool) (remain int32, isEventQuest bool, ok bool) {
	if count <= 0 {
		count = 1
	}
	cfg := config.GetConfigManager()
	if cfg == nil || sectionID == 0 {
		return 0, false, true
	}
	q, found := cfg.GetEventQuest(sectionID)
	if !found || q == nil {
		return 0, false, true
	}
	g, hasGroup := cfg.GetEventQuestGroup(q.EventQuestGroup)
	if !hasGroup || g == nil {
		return 0, true, false
	}
	state := s.playerPveStates[uid]
	if state == nil {
		state = s.initDefaultPveState(uid)
		s.playerPveStates[uid] = state
	}
	s.ensureEventQuestLocked(state, now)
	eq := state.EventQuests[q.EventQuestGroup]
	if eq == nil {
		return 0, true, false
	}
	if eq.RemainTimes < count {
		if g.Type == 1 && count == 1 {
			return 0, true, true
		}
		log.Printf("[EVENTQUEST] uid=%d section=%d group=%d 次数不足 need=%d remain=%d",
			uid, sectionID, q.EventQuestGroup, count, eq.RemainTimes)
		return 0, true, false
	}
	eq.RemainTimes -= count
	eq.UpdatedAt = now
	if persist {
		s.savePlayerLocked(uid)
	}
	return eq.RemainTimes, true, true
}

// EventQuestBuyTimes 处理 6027 BuyEventQuest：花钻石买某组的当日挑战次数。
//
// 返回 (remain, bought, errCode)：errCode 是 pb.ErrorDefine 里的数值，
// Success(9) 表示成功。成本真源是 EventquestgroupData.itemCostId →
// ItemcostData_Xls.moneyCost（66300601 ⇒ 钻石 1002 × 90）。
func (s *Store) EventQuestBuyTimes(uid, groupID, times int32) (remain int32, bought int32, errCode int32) {
	if times <= 0 || times > eventQuestBuyTimesPerRequest {
		return 0, 0, int32(pb.ErrorEnum_ErrorEnum_InsufficientTimes)
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return 0, 0, int32(pb.Err_ParamError)
	}
	g, ok := cfg.GetEventQuestGroup(groupID)
	if !ok || g == nil {
		return 0, 0, int32(pb.ErrorEnum_ErrorEnum_SectionIsNull)
	}
	if g.LimitBuy <= 0 {
		return 0, 0, int32(pb.ErrorEnum_ErrorEnum_BuyTimeLimit)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()
	state := s.playerPveStates[uid]
	if state == nil {
		state = s.initDefaultPveState(uid)
		s.playerPveStates[uid] = state
	}
	s.ensureEventQuestLocked(state, now)
	eq := state.EventQuests[groupID]
	if eq == nil {
		return 0, 0, int32(pb.ErrorEnum_ErrorEnum_SectionIsNull)
	}
	if eq.BuyTimes+times > g.LimitBuy {
		log.Printf("[EVENTQUEST] uid=%d group=%d 购买超限 buy=%d times=%d limit=%d", uid, groupID, eq.BuyTimes, times, g.LimitBuy)
		return eq.RemainTimes, eq.BuyTimes, int32(pb.ErrorEnum_ErrorEnum_BuyTimeLimit)
	}
	costID, costNum, cok := eventQuestBuyCost(cfg, g.ItemCostID)
	if !cok || costNum <= 0 {
		log.Printf("[EVENTQUEST] 组 %d itemCostId=%d 没有可用 moneyCost", groupID, g.ItemCostID)
		return eq.RemainTimes, eq.BuyTimes, int32(pb.Err_ParamError)
	}
	total := costNum * times
	if s.currencyBalanceLocked(uid, costID) < total {
		log.Printf("[EVENTQUEST] uid=%d group=%d 货币不足 coin=%d need=%d have=%d", uid, groupID, costID, total, s.currencyBalanceLocked(uid, costID))
		return eq.RemainTimes, eq.BuyTimes, int32(pb.Err_NoGold)
	}
	if !s.deductCurrencyLocked(uid, costID, total) {
		return eq.RemainTimes, eq.BuyTimes, int32(pb.Err_NoGold)
	}
	eq.RemainTimes += times
	eq.BuyTimes += times
	eq.UpdatedAt = now
	s.savePlayerLocked(uid)
	log.Printf("[EVENTQUEST] uid=%d group=%d 购买次数 x%d 成功：remain=%d buy=%d 花费 coin=%d x%d", uid, groupID, times, eq.RemainTimes, eq.BuyTimes, costID, total)
	return eq.RemainTimes, eq.BuyTimes, int32(pb.Err_Success)
}

// eventQuestBuyCost 从 ItemcostData_Xls 取「买次数」的货币与单价。
// moneyCost 为空时回落到 itemCost，两者都空则视为配置错误。
func eventQuestBuyCost(cfg *config.ConfigManager, itemCostID int32) (coinID int32, costNum int32, ok bool) {
	if itemCostID == 0 {
		return 0, 0, false
	}
	growth, err := config.GetAGGrowth()
	if err != nil || growth == nil {
		return 0, 0, false
	}
	c, found := growth.ItemCost(itemCostID)
	if !found || c == nil {
		return 0, 0, false
	}
	for _, e := range c.MoneyCost {
		if e.ItemID != 0 && e.CostNum > 0 {
			return e.ItemID, e.CostNum, true
		}
	}
	for _, e := range c.ItemCost {
		if e.ItemID != 0 && e.CostNum > 0 {
			return e.ItemID, e.CostNum, true
		}
	}
	return 0, 0, false
}

// EventQuestGroupSnapshot 是 6027 回包用的组快照（含 section 列表）。
//
// 客户端 PveDataManager.UpdateEventQuestTimes 会把回包里的 eventGroup
// **整组替换**到 EventChapter(id) 上，所以这里必须给出与 2005 完全一致的
// section 集合，否则买完次数后关卡列表会跳动。
func (s *Store) EventQuestGroupSnapshot(uid, groupID int32) *pb.EventQuestGroup {
	for _, g := range s.BuildEventQuestGroups(uid) {
		if g.GetId() == groupID {
			return g
		}
	}
	return nil
}

func protoBool(v bool) *bool { return &v }
