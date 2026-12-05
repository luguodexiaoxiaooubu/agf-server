package handler

import (
	"fmt"
	"log"
	"math"
	"sort"
	"time"

	"server/config"
	"server/pb"
	"server/storage"
)

// ---- 新版通行证 M26 ---------------------------------------------------------

// battlePassNewGroupForID 返回新版通行证组配置；组 id 为 0 时动态取当前生效组（GM 覆写优先，默认按配表币种匹配组）。
func (h *PassHandler) battlePassNewGroupForID(groupID int32) (*config.BattlePassNewGroupConfig, int32, bool) {
	if groupID > 0 {
		if g, ok := h.cfg.GetBattlePassNewGroup(groupID); ok && g != nil {
			return g, groupID, true
		}
	}
	res := h.cfg.ResolveBattlePassNewAt(time.Now().Unix())
	if res.Group != nil && res.GroupID > 0 {
		return res.Group, res.GroupID, true
	}
	for _, id := range h.cfg.BattlePassNewGroupIDs() {
		if g, ok := h.cfg.GetBattlePassNewGroup(id); ok && g != nil {
			return g, id, true
		}
	}
	return nil, 0, false
}

// battlePassNewIDs 返回新版通行证组的 (common, high, super) 档位 ID。
func (h *PassHandler) battlePassNewIDs(groupID int32) (common, high, super int32) {
	ids := h.cfg.BattlePassNewIDsForGroup(groupID)
	if len(ids) > 0 {
		common = ids[0]
	}
	if len(ids) > 1 {
		high = ids[1]
	}
	if len(ids) > 2 {
		super = ids[2]
	}
	return
}

// battlePassNewLevelRewards 返回新版通行证的全部等级奖励行（按等级升序）。
func (h *PassHandler) battlePassNewLevelRewards(passID int32) []*pb.PassLevelReward {
	rows := h.cfg.BattlePassNewLevelsForPass(passID)
	out := make([]*pb.PassLevelReward, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		out = append(out, &pb.PassLevelReward{
			ID:         row.ID,
			PassLevel:  row.PassLevel,
			BelongPass: row.BelongPass,
			RequireExp: row.RequireExp,
			WetherBest: row.WetherBest,
			LevelNum:   row.LevelNum,
			Rewards:    passRewardList(row.Reward),
		})
	}
	return out
}

// battlePassNewLevelRow 查新版通行证等级行。
func (h *PassHandler) battlePassNewLevelRow(passID, levelID int32) *config.BattlePassNewLevelConfig {
	for _, row := range h.cfg.BattlePassNewLevelsForPass(passID) {
		if row == nil {
			continue
		}
		if row.ID == levelID || row.LevelNum == levelID {
			return row
		}
	}
	return nil
}

// achievedLevelNew 计算新版累计经验达到的等级（每级消耗 1000 requireExp）。
func (h *PassHandler) achievedLevelNew(passID, exp int32) int32 {
	rows := h.cfg.BattlePassNewLevelsForPass(passID)
	curExp := exp
	level := int32(0)
	for _, row := range rows {
		if row == nil {
			continue
		}
		if curExp >= row.RequireExp {
			level = row.LevelNum
			curExp -= row.RequireExp
		} else {
			break
		}
	}
	return level
}

// claimedLevelNums 返回已领取的 LevelNum 列表（客户端 CheckLvRewardState 直接以 levelNum 查表）。
func claimedLevelNums(st storage.PassState, passID, mask int32, rows []*config.BattlePassNewLevelConfig) []int32 {
	levels := st.Claimed[passID]
	if len(levels) == 0 {
		return nil
	}
	out := make([]int32, 0, len(levels))
	for _, r := range rows {
		if r == nil {
			continue
		}
		if (levels[r.ID]&mask != 0) || (levels[r.LevelNum]&mask != 0) {
			out = append(out, r.LevelNum)
		}
	}
	return out
}

// claimOneNew 领取新版一个等级行的某一档奖励。
func (h *PassHandler) claimOneNew(uid int32, g *config.BattlePassNewGroupConfig, passID, levelID, mask int32) (storage.PassOpStatus, []*pb.Reward) {
	row := h.battlePassNewLevelRow(passID, levelID)
	if row == nil {
		return storage.PassOpUnknown, nil
	}
	if mask != passTierCommon && !h.store.PassBought(uid, passID) {
		return storage.PassOpUnknown, nil
	}
	if h.achievedLevelNew(passID, h.store.PassExpBalance(uid, g.ExpID)) < row.LevelNum {
		return storage.PassOpNoCost, nil
	}
	rewards := passRewardList(row.Reward)
	status, _, _ := h.store.PassClaim(uid, passID, row.ID, mask, rewards)
	return status, rewards
}

// buyLevelsNew 购买新版等级（310005）。
//
// 全部数值来自真实配表，不写死 40 级 / 1000 经验 / 200 钻石：
//   - 封顶等级 = 该档位等级表最后一行的 levelNum（实测 40）；
//   - 每级经验 = 该级行 requireExp 的累计值（实测 1000/级），买 N 级 = 累计到 target 级 - 当前经验；
//   - 单价 = BattlepassnewgroupData_Xls.levelCost（实测 66300612）在 ItemcostData_Xls 里的
//     moneyCost（实测 钻石 1002 × 200/级）。配表缺行时 fail-closed 返回 -1，绝不按默认值白送。
//
// 返回 >=0 是买完后应下发的经验值（客户端 BuyLevelS2C.exp），-1 表示失败且零改动。
func (h *PassHandler) buyLevelsNew(uid int32, g *config.BattlePassNewGroupConfig, passID, addLevel int32) int32 {
	if h.store == nil || h.cfg == nil || g == nil || passID <= 0 || addLevel <= 0 || g.LevelCost <= 0 || g.ExpID <= 0 {
		return -1
	}
	rows := h.cfg.BattlePassNewLevelsForPass(passID)
	if len(rows) == 0 {
		return -1
	}
	maxLevel := int32(0)
	cum := make(map[int32]int32, len(rows))
	var running int64
	for _, row := range rows {
		if row == nil || row.RequireExp < 0 {
			continue
		}
		running += int64(row.RequireExp)
		if running > math.MaxInt32 {
			return -1
		}
		cum[row.LevelNum] = int32(running)
		if row.LevelNum > maxLevel {
			maxLevel = row.LevelNum
		}
	}
	if maxLevel <= 0 {
		return -1
	}
	costItemID, unitCost, ok := h.passLevelCost(g.LevelCost)
	if !ok || costItemID <= 0 || unitCost <= 0 {
		log.Printf("[NEWPASS] 310005 fail-closed: levelCost=%d 不在 ItemcostData_Xls（uid=%d group=%d）", g.LevelCost, uid, g.ID)
		return -1
	}
	cur := h.store.PassExpBalance(uid, g.ExpID)
	curLevel := h.achievedLevelNew(passID, cur)
	target64 := int64(curLevel) + int64(addLevel)
	if target64 > int64(maxLevel) {
		target64 = int64(maxLevel)
	}
	target := int32(target64)
	if target <= curLevel {
		return -1 // 已封顶
	}
	need := cum[target]
	if need <= cur {
		return -1
	}
	levels := target - curLevel
	totalCost64 := int64(unitCost) * int64(levels)
	if totalCost64 <= 0 || totalCost64 > math.MaxInt32 {
		return -1
	}
	status, _, _ := h.store.PassBuyLevelExp(uid, costItemID, int32(totalCost64), g.ExpID, need-cur)
	if status != storage.PassOpOK {
		return -1
	}
	return need
}

// passLevelCost 解析 levelCost（ItemcostData_Xls 行 id）为「货币 id × 每级单价」。
//
// 配表同时存在 itemCost 与 moneyCost 两种列：通行证升级实测走 moneyCost（钻石）。
// 两者都为空或该行不存在时返回 ok=false，由调用方 fail-closed。
func (h *PassHandler) passLevelCost(levelCostID int32) (itemID, count int32, ok bool) {
	if levelCostID <= 0 {
		return 0, 0, false
	}
	// ItemcostData_Xls 由 config.GetAGGrowth() 单例加载（config/ag_growth.go:276），
	// 不是 ConfigManager 的字段；缺表时返回 error，本函数按 fail-closed 处理。
	ag, err := config.GetAGGrowth()
	if err != nil || ag == nil {
		return 0, 0, false
	}
	row, found := ag.ItemCost(levelCostID)
	if !found || row == nil {
		return 0, 0, false
	}
	if len(row.MoneyCost) > 0 && row.MoneyCost[0].ItemID > 0 && row.MoneyCost[0].CostNum > 0 {
		return row.MoneyCost[0].ItemID, row.MoneyCost[0].CostNum, true
	}
	if len(row.ItemCost) > 0 && row.ItemCost[0].ItemID > 0 && row.ItemCost[0].CostNum > 0 {
		return row.ItemCost[0].ItemID, row.ItemCost[0].CostNum, true
	}
	return 0, 0, false
}

// taskScheduleFromCounter 读取一条新版舰队计划任务的真实进度。
//
// 【t14 复审的教训】旧实现把「每日登录」直接返回 5、把「蓝雾禁区」读成全局
// eventquest_win 总量，属于为凑满进度编造的映射（玩家不做任何事也能领奖）。
// 现在只有一个原则：进度必须来自**真实事实**，映射不到就 fail-closed 保持未完成。
//
// 事实来源分两类：
//  1. 通用计数器 —— storage.TaskProgressObserved（storage/task_progress.go:taskProgressObserved
//     这套与日常任务 12002/12012 完全同源、带 fail-closed 的权威映射）；
//  2. 三个本域专有事实（t14 rev7 补齐，缺口与证据见实施报告 §14）：
//     - funType=27「每日登录」：本服务日是否真的登录过。事实由
//     storage.PassRecordLoginDay 在 HTTP/TCP 真实登录成功后写入（5 点刷新去重），
//     parameter [5,5] 是时间窗（start==end 即全天语义），目标取末位 1，
//     **不能**把参数 5 当成「登录 5 次」。
//     - funType=37「累计登陆N天」：type=702 周任务取本周登录天数，其余取生涯累计；
//     两者都由同一份登录事实（按服务日去重）派生，绝不凭空补过去的日子。
//     - funType=73「蓝雾禁区」：按 eventQuestGroup 分桶的真实通关次数
//     （storage.TaskCounterEventQuestWinKey(group)，组 7=专武副本/蓝雾禁区，
//     组 4=捕获猫球），组 7 与组 4 互不串味（server/storage/charhire_producers_t8_test.go:36-66）。
func (h *PassHandler) taskScheduleFromCounter(uid int32, t *config.BattlePassNewTaskConfig) int32 {
	if h.store == nil || t == nil {
		return 0
	}
	switch t.FunType {
	case 27: // 每日登录（当日登舰）
		if _, _, today := h.store.PassLoginDayStats(uid, time.Now()); today {
			return 1
		}
		return 0
	case 37: // 累计登陆 N 天
		lifetime, week, _ := h.store.PassLoginDayStats(uid, time.Now())
		if t.Type == 702 {
			if week < 0 {
				return 0
			}
			return week
		}
		if lifetime < 0 {
			return 0
		}
		return lifetime
	case 73: // 蓝雾禁区：按 eventQuestGroup 分桶的真实通关次数
		if len(t.Parameter) < 1 || t.Parameter[0] <= 0 {
			return 0
		}
		cur := h.store.TaskCounterValue(uid, storage.TaskCounterEventQuestWinKey(t.Parameter[0]))
		if cur < 0 {
			return 0
		}
		return cur
	}
	cur, ok := h.store.TaskProgressObserved(uid, t.FunType, t.Parameter)
	if !ok {
		return 0
	}
	if cur < 0 {
		return 0
	}
	return cur
}

// newPassTaskPeriodKey 生成任务的领取周期键（客户端时区口径与工程既有日/周窗口一致）。
//
//	type=701 每日：yyyyMMdd（跨日自动失效，等同于「日跨界重置」）
//	type=702 每周：yyyyWww（ISO 周，跨周自动失效）
//
// 领取记录按「任务+周期」持久化（storage.PassState.TaskClaimedPeriod），因此
// 跨日/跨周后同一任务可以重新完成并再次领取，而同一周期内重复请求被拒。
func newPassTaskPeriodKey(t *config.BattlePassNewTaskConfig, now time.Time) string {
	if t == nil {
		return ""
	}
	now = now.In(config.CSTLocation())
	if t.Type == 702 {
		year, week := now.ISOWeek()
		return fmt.Sprintf("%04dW%02d", year, week)
	}
	if t.Type == 701 {
		return now.Format("20060102")
	}
	// 未知周期类型（配表异常）按「永久」处理，宁可少发也不重复发。
	return ""
}

// newPassTaskMaxSchedule 返回一条新版舰队计划任务的完成目标数。
//
// 绝大多数任务取 parameter 末位（[分组,目标] 形态，713003=[7,1]、713101=[4]）。
// 但 funType=27「每日登录」的 parameter 是**时间窗** [startHour,endHour]：
// 713001 实测 [5,5]，客户端按 start==end=全天口径解释（storage/p0_store.go:434-462
// taskWindowOf/inWindow），语义是「这个服务日登舰过一次」，目标恒为 1。
// 若照搬末位，5 会被当成「登录 5 次」，任务永远差 4 次（t14 rev7 明确禁止）。
func newPassTaskMaxSchedule(t *config.BattlePassNewTaskConfig) int32 {
	if t == nil {
		return 1
	}
	if t.FunType == 27 {
		return 1
	}
	if len(t.Parameter) > 0 && t.Parameter[len(t.Parameter)-1] > 0 {
		return t.Parameter[len(t.Parameter)-1]
	}
	return 1
}

// buildNewPassTaskList 构建新版通行证 13 个任务的实时进度与状态。
func (h *PassHandler) buildNewPassTaskList(uid int32, taskGroupID int32) []*pb.BattlePassTaskInfo {
	tasks := h.cfg.BattlePassNewTasksForGroup(taskGroupID)
	out := make([]*pb.BattlePassTaskInfo, 0, len(tasks))
	now := time.Now()
	nowUnix := int32(now.Unix())
	for _, t := range tasks {
		if t == nil {
			continue
		}
		maxSchedule := newPassTaskMaxSchedule(t)
		curSchedule := h.taskScheduleFromCounter(uid, t)
		if curSchedule > maxSchedule {
			curSchedule = maxSchedule
		}
		state := int32(0) // NOT_FINISHED
		if h.store.PassTaskClaimedWindow(uid, t.ID, newPassTaskPeriodKey(t, now)) {
			state = 2 // ACQUIRED
			curSchedule = maxSchedule
		} else if curSchedule >= maxSchedule {
			state = 1 // FINISHED
		}
		out = append(out, &pb.BattlePassTaskInfo{
			TaskID:      t.ID,
			CurSchedule: curSchedule,
			MaxSchedule: maxSchedule,
			State:       state,
			Time:        nowUnix,
			Type:        t.Type,
		})
	}
	return out
}

// newPassEntity 拼 NEWPASSENTERENTITY（310001/310000 共用）。
func (h *PassHandler) newPassEntity(uid int32, g *config.BattlePassNewGroupConfig, gid int32) *pb.NewPassEnterEntity {
	common, high, super := h.battlePassNewIDs(gid)

	// 旧账号无损平移（一次性、带持久化版本号，见 migrateOldPassToNew）。
	h.migrateOldPassToNew(uid, gid, g)

	st := h.store.PassSnapshot(uid)
	commonLevels := h.cfg.BattlePassNewLevelsForPass(common)
	highLevels := h.cfg.BattlePassNewLevelsForPass(high)
	superLevels := h.cfg.BattlePassNewLevelsForPass(super)

	e := &pb.NewPassEnterEntity{
		GroupID:  gid,
		CommonID: common,
		// 客户端以 highId/superId 是否为 0 判定档位是否已购（NewPassportDataManager.lua:62-63、
		// CheckLvRewardState:351-388、GetLvReddot:316-350、UINewPassportCtrl.lua:696-697）。
		// 未购买却下发真实 id ⇒ 额外/特殊档全显示可领取红点，而服务端 claimOneNew:593 因未购买
		// 静默拒绝 ⇒ 一键领取只剩常规档，领完再点就是 NotUpToCondition(12000)。
		HighID:               purchasedPassID(h.store, uid, high),
		SuperID:              purchasedPassID(h.store, uid, super),
		ReceiveLevel:         claimedLevelNums(st, common, passTierCommon, commonLevels),
		HighPassLevel:        claimedLevelNums(st, high, passTierHigh, highLevels),
		SuperfinePassLevel:   claimedLevelNums(st, super, passTierSuper, superLevels),
		ReceiveLevelReward:   h.battlePassNewLevelRewards(common),
		HighLevelReward:      h.battlePassNewLevelRewards(high),
		SuperfineLevelReward: h.battlePassNewLevelRewards(super),
		TaskList:             h.buildNewPassTaskList(uid, g.PassTask),
	}
	return e
}

// purchasedPassID 把「配表档位 id」转成下发给客户端的 highId/superId：只有真实已购才给 id，
// 未购买一律 0。客户端把 0 当「未解锁」（NewPassportDataManager.CheckLvRewardState、GetLvReddot，
// UINewPassportCtrl AdvancedLockObj/PremiumLockObj），据此决定锁标、红点与一键领取列表；
// 未购买却下发真实 id 是 t23 现场「额外/特殊档全亮红点 + 点领取报 12000」的一半根因。
func purchasedPassID(s *storage.Store, uid, passID int32) int32 {
	if s == nil || passID <= 0 || !s.PassBought(uid, passID) {
		return 0
	}
	return passID
}

// migrateOldPassToNew 把旧版通行证（EventpassgroupData_Xls 那一代）的进度一次性平移到
// 新版舰队计划。所有 id 都从真实配表读，不写死 7001/7002/7003 或 7011/7012/7013。
//
// 映射口径（有证据、可复算）：
//  1. 已购档位：旧 containPass[1]/[2] 已购 → 新 containPass[1]/[2] 已购（免费账号不变付费）。
//  2. 等级：旧经验货币（旧组 coinId，实测 1029）余额 ÷ 旧等级表 requireExp（实测 1080/级）
//     ⇒ 旧已达等级；再按新表 requireExp（实测 1000/级）累加，得到新经验折算值。
//     旧 1029/1030 资产一辆不扣、不清零（契约要求），因此这里只补差额。
//  3. 已领位图：旧 (passID, levelID) 位图 → 经 levelNum 中转 → 新 levelID 位图，
//     避免两张表等级行 id 同命名空间（都存在 18110101）造成串味。
//
// 幂等由 storage.PassMigrateNewPass 的 MigratedVersion 保证：玩家把 1701 花光后
// 再次登录不会被重新补发（绝不按「新经验余额为 0」判未迁移）。
func (h *PassHandler) migrateOldPassToNew(uid, gid int32, g *config.BattlePassNewGroupConfig) storage.NewPassMigrationResult {
	var res storage.NewPassMigrationResult
	if h.store == nil || h.cfg == nil || g == nil || gid <= 0 {
		return res
	}
	common, high, super := h.battlePassNewIDs(gid)
	newLevels := h.cfg.BattlePassNewLevelsForPass(common)
	if len(newLevels) == 0 {
		return res
	}
	oldGroupID, oldGroup, ok := h.oldPassGroup(gid)
	if !ok {
		return res
	}
	oldIDs := h.cfg.EventPassIDsForGroup(oldGroupID)
	if len(oldIDs) < 2 {
		return res
	}
	oldLevels := h.cfg.EventPassLevelsForPass(oldIDs[0])
	if len(oldLevels) == 0 {
		return res
	}
	oldExpID := oldGroup.CoinID
	oldBalance := int32(0)
	if oldExpID > 0 {
		oldBalance = h.store.PassExpBalance(uid, oldExpID)
	}
	oldLevel := achievedLevelFromRows(oldLevels, oldBalance)
	expGrant := int32(0)
	for _, row := range newLevels {
		if row == nil || row.LevelNum > oldLevel {
			continue
		}
		expGrant += row.RequireExp
	}
	plan := storage.NewPassMigrationPlan{
		Version:         1,
		OldCommon:       oldIDs[0],
		OldHigh:         oldIDs[1],
		OldSuper:        oldIDs[1],
		NewCommon:       common,
		NewHigh:         high,
		NewSuper:        super,
		OldCoinID:       oldExpID,
		NewExpID:        g.ExpID,
		ExpGrant:        expGrant,
		OldLevelNumByID: map[int32]int32{},
		NewLevelIDByNum: map[int32]int32{},
	}
	if len(oldIDs) > 2 {
		plan.OldSuper = oldIDs[2]
	}
	for _, row := range oldLevels {
		if row != nil {
			plan.OldLevelNumByID[row.ID] = row.LevelNum
		}
	}
	for _, row := range newLevels {
		if row != nil {
			plan.NewLevelIDByNum[row.LevelNum] = row.ID
		}
	}
	res = h.store.PassMigrateNewPass(uid, plan)
	if res.Migrated {
		log.Printf("[NEWPASS] migrated uid=%d oldGroup=%d oldIDs=%v new=%d/%d/%d oldCoin=%d(%d) expGrant=%d",
			uid, oldGroupID, oldIDs, common, high, super, oldExpID, res.OldCoin, res.ExpGranted)
	}
	return res
}

// oldPassGroup 选出与新版组并存的那一代旧通行证组（按 id 升序取第一个非新版的组）。
func (h *PassHandler) oldPassGroup(newGroupID int32) (int32, *config.EventPassGroupConfig, bool) {
	if h.cfg == nil {
		return 0, nil, false
	}
	for _, id := range h.cfg.EventPassGroupIDs() {
		if id == newGroupID {
			continue
		}
		g, ok := h.cfg.GetEventPassGroup(id)
		if !ok || g == nil {
			continue
		}
		if len(g.ContainPass) < 2 || g.CoinID <= 0 {
			continue
		}
		if len(h.cfg.EventPassLevelsForPass(g.ContainPass[0])) == 0 {
			continue
		}
		return id, g, true
	}
	return 0, nil, false
}

// achievedLevelFromRows 按 requireExp 累计口径算旧版本已达等级（每级扣一次 requireExp）。
func achievedLevelFromRows(rows []*config.EventPassLevelConfig, exp int32) int32 {
	sorted := make([]*config.EventPassLevelConfig, 0, len(rows))
	for _, row := range rows {
		if row != nil {
			sorted = append(sorted, row)
		}
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].LevelNum < sorted[j].LevelNum })
	cur := exp
	level := int32(0)
	for _, row := range sorted {
		if cur < row.RequireExp {
			break
		}
		cur -= row.RequireExp
		level = row.LevelNum
	}
	return level
}

// HandleGetNowEventPass 310001 GetNowEventPass{groupId}。
func (h *PassHandler) HandleGetNowEventPass(uid int32, body []byte) ([]byte, *HandlerSync) {
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalGetNowEventPassS2C(&pb.GetNowEventPassS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	g, gid, ok := h.battlePassNewGroupForID(f.Int32(1))
	if !ok {
		return mustMarshalPass(pb.MarshalGetNowEventPassS2C(&pb.GetNowEventPassS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	raw, _ := pb.MarshalGetNowEventPassS2C(&pb.GetNowEventPassS2C{
		ErrorCode:       int32(pb.Err_Success),
		PassEnterEntity: h.newPassEntity(uid, g, gid),
	})
	return raw, nil
}

// HandleNewReceiveLevelReward 310002（客户端使用 NewReceiveLevelReward 消息名，
// 结构为 passId=1, levelId=2）。
func (h *PassHandler) HandleNewReceiveLevelReward(uid int32, body []byte) ([]byte, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalReceiveLevelRewardS2C(&pb.ReceiveLevelRewardS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	passID := f.Int32(1)
	levelID := f.Int32(2)
	g, gid, ok := h.battlePassNewGroupForID(0)
	if !ok {
		return mustMarshalPass(pb.MarshalReceiveLevelRewardS2C(&pb.ReceiveLevelRewardS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	common, high, super := h.battlePassNewIDs(gid)
	mask := passTierCommon
	if passID == high {
		mask = passTierHigh
	} else if passID == super {
		mask = passTierSuper
	} else if passID != common {
		passID = common
	}
	st, rw := h.claimOneNew(uid, g, passID, levelID, mask)
	if st != storage.PassOpOK {
		return mustMarshalPass(pb.MarshalReceiveLevelRewardS2C(&pb.ReceiveLevelRewardS2C{ErrorCode: passStatusError(st)}))
	}
	raw, _ := pb.MarshalReceiveLevelRewardS2C(&pb.ReceiveLevelRewardS2C{
		ErrorCode: int32(pb.Err_Success),
		Rewards:   rw,
		LevelID:   levelID,
	})
	return raw, before.diff(h.store, uid)
}

// HandleNewBatchReceive 310003 NewBatchReceive{groupId,ordinary,high,superfine}。
func (h *PassHandler) HandleNewBatchReceive(uid int32, body []byte) ([]byte, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalBatchReceiveS2C(&pb.BatchReceiveS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	g, gid, ok := h.battlePassNewGroupForID(f.Int32(1))
	if !ok {
		return mustMarshalPass(pb.MarshalBatchReceiveS2C(&pb.BatchReceiveS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	common, high, super := h.battlePassNewIDs(gid)
	var rewards []*pb.Reward
	var claimed []int32
	claimAll := func(levelIDs []int32, passID, mask int32) {
		for _, levelID := range levelIDs {
			if st, rw := h.claimOneNew(uid, g, passID, levelID, mask); st == storage.PassOpOK {
				rewards = append(rewards, rw...)
				claimed = append(claimed, levelID)
			}
		}
	}
	claimAll(f.Int32s(2), common, passTierCommon)
	claimAll(f.Int32s(3), high, passTierHigh)
	claimAll(f.Int32s(4), super, passTierSuper)
	if len(claimed) == 0 {
		return mustMarshalPass(pb.MarshalBatchReceiveS2C(&pb.BatchReceiveS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_NotUpToCondition)}))
	}
	raw, _ := pb.MarshalBatchReceiveS2C(&pb.BatchReceiveS2C{
		ErrorCode: int32(pb.Err_Success),
		Rewards:   rewards,
		LevelIDs:  claimed,
	})
	return raw, before.diff(h.store, uid)
}

// HandleBuyPassNew 310004 BuyPassNew{passId,groupId}。
func (h *PassHandler) HandleBuyPassNew(uid int32, body []byte) ([]byte, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalBuyPassNewS2C(&pb.BuyPassNewS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	_, gid, ok := h.battlePassNewGroupForID(f.Int32(2))
	if !ok {
		return mustMarshalPass(pb.MarshalBuyPassNewS2C(&pb.BuyPassNewS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	_, high, super := h.battlePassNewIDs(gid)
	passID := f.Int32(1)
	if passID <= 0 {
		passID = high
	}
	row, okRow := h.cfg.GetBattlePassNew(passID)
	if !okRow || row == nil || row.PassType == 1 || passID == 0 {
		return mustMarshalPass(pb.MarshalBuyPassNewS2C(&pb.BuyPassNewS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}

	// 成本必须来自真实配表：BattlepassnewData_Xls.purchaseCost 是 ItemcostData_Xls 行 id
	// （实测 7012→66300610=钻石 1002×680，7013→66300611=钻石 1002×1280）。
	// 解析不到就 fail-closed 拒绝 —— 绝不允许「cost 全 0 直接置 Bought」这种零成本白送。
	costItemID := int32(0)
	costCount := int32(0)
	if row.PurchaseCost > 0 {
		itemID, count, ok := h.passLevelCost(row.PurchaseCost)
		if !ok {
			log.Printf("[NEWPASS] 310004 fail-closed: purchaseCost=%d 不在 ItemcostData_Xls（uid=%d pass=%d）", row.PurchaseCost, uid, passID)
			return mustMarshalPass(pb.MarshalBuyPassNewS2C(&pb.BuyPassNewS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ServerStateError)}))
		}
		costItemID, costCount = itemID, count
	} else if row.PassType != 1 {
		// 付费档位却没有成本列：配表异常，宁可拒绝也不白送。
		log.Printf("[NEWPASS] 310004 fail-closed: pass=%d passType=%d 无 purchaseCost（uid=%d）", passID, row.PassType, uid)
		return mustMarshalPass(pb.MarshalBuyPassNewS2C(&pb.BuyPassNewS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ServerStateError)}))
	}
	if costItemID <= 0 || costCount <= 0 {
		// 非免费档位走到这里说明成本无法成立：拒绝，保持未购买。
		return mustMarshalPass(pb.MarshalBuyPassNewS2C(&pb.BuyPassNewS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ServerStateError)}))
	}

	st, _, _ := h.store.PassBuyWithCost(uid, passID, costItemID, costCount)
	if st == storage.PassOpAlready {
		return mustMarshalPass(pb.MarshalBuyPassNewS2C(&pb.BuyPassNewS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_NoRepeatBuy)}))
	}
	if st == storage.PassOpNoCost {
		return mustMarshalPass(pb.MarshalBuyPassNewS2C(&pb.BuyPassNewS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_NotUpToCondition)}))
	}
	if st != storage.PassOpOK {
		return mustMarshalPass(pb.MarshalBuyPassNewS2C(&pb.BuyPassNewS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ServerStateError)}))
	}
	if passID == super {
		h.store.PassBuy(uid, high)
	}
	// 只回真实已购档位：客户端 UpdateBuyPassData（NewPassportDataManager.lua:205-212）以非 0
	// 值置 m_HighId/m_SuperId，把未购档位也回真 id 会让「买进阶」顺带伪装成「精英已解锁」。
	raw, _ := pb.MarshalBuyPassNewS2C(&pb.BuyPassNewS2C{
		ErrorCode: int32(pb.Err_Success),
		HighID:    purchasedPassID(h.store, uid, high),
		SuperID:   purchasedPassID(h.store, uid, super),
	})
	return raw, before.diff(h.store, uid)
}

// HandleBuyLevelNew 310005 BuyLevelNew{levelNum,groupId}。
func (h *PassHandler) HandleBuyLevelNew(uid int32, body []byte) ([]byte, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalBuyLevelS2C(&pb.BuyLevelS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	levelNum := f.Int32(1)
	g, gid, ok := h.battlePassNewGroupForID(f.Int32(2))
	if !ok || levelNum <= 0 {
		return mustMarshalPass(pb.MarshalBuyLevelS2C(&pb.BuyLevelS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	common, _, _ := h.battlePassNewIDs(gid)
	exp := h.buyLevelsNew(uid, g, common, levelNum)
	if exp < 0 {
		return mustMarshalPass(pb.MarshalBuyLevelS2C(&pb.BuyLevelS2C{ErrorCode: passStatusError(storage.PassOpNoCost)}))
	}
	raw, _ := pb.MarshalBuyLevelS2C(&pb.BuyLevelS2C{ErrorCode: int32(pb.Err_Success), Exp: exp})
	return raw, before.diff(h.store, uid)
}

// HandleGetLevelListRewards 310006 GetLevelListRewards{groupId,passId}。
func (h *PassHandler) HandleGetLevelListRewards(uid int32, body []byte) ([]byte, *HandlerSync) {
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalGetLevelListRewardsS2C(&pb.GetLevelListRewardsS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	_, gid, ok := h.battlePassNewGroupForID(f.Int32(1))
	if !ok {
		return mustMarshalPass(pb.MarshalGetLevelListRewardsS2C(&pb.GetLevelListRewardsS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	common, high, super := h.battlePassNewIDs(gid)
	passID := f.Int32(2)
	if passID != common && passID != high && passID != super {
		passID = common
	}
	if passID == 0 {
		return mustMarshalPass(pb.MarshalGetLevelListRewardsS2C(&pb.GetLevelListRewardsS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	raw, _ := pb.MarshalGetLevelListRewardsS2C(&pb.GetLevelListRewardsS2C{
		ErrorCode:        int32(pb.Err_Success),
		LevelListRewards: h.battlePassNewLevelRewards(passID),
	})
	return raw, nil
}

// newPassConfig 拼 310007 / 310000 的配置响应（新版配表列直接映射，窗口采用动态裁决结果）。
func (h *PassHandler) newPassConfig(g *config.BattlePassNewGroupConfig, gid int32, openTime, endTime int64, withError bool) *pb.GetPassNewGroupConfigS2C {
	if openTime <= 0 {
		openTime = g.OpenTime
	}
	if endTime <= 0 {
		endTime = g.EndTime
	}
	out := &pb.GetPassNewGroupConfigS2C{
		GroupID:            gid,
		AdBg:               g.AdBg,
		PassBg:             g.PassBg,
		PassBanner:         g.PassBanner,
		PassRewardBg:       g.PassRewardBg,
		BpShopTopBg:        g.BpShopTopBg,
		SuperReward1:       g.SuperReward1,
		SuperRewardAmount1: g.SuperRewardAmount1,
		SuperReward2:       g.SuperReward2,
		SuperRewardAmount2: g.SuperRewardAmount2,
		SuperReward3:       g.SuperReward3,
		SuperRewardAmount3: g.SuperRewardAmount3,
		SuperRewardI18n:    g.SuperRewardi18n,
		OpenTime:           int32(openTime),
		EndTime:            int32(endTime),
		LevelCost:          g.LevelCost,
		PassTask:           g.PassTask,
		PassbuyStore:       g.PassbuyStore,
		PassStore:          []int32(g.PassStore),
		ExpID:              g.ExpID,
		PassNewConfigs:     nil,
		AchieveLevels:      g.AchieveLevels,
	}
	if withError {
		out.ErrorCode = int32(pb.Err_Success)
	}
	for _, id := range h.cfg.BattlePassNewIDsForGroup(gid) {
		row, ok := h.cfg.GetBattlePassNew(id)
		if !ok || row == nil {
			continue
		}
		out.PassNewConfigs = append(out.PassNewConfigs, &pb.PassNewConfig{
			ID:           row.ID,
			PassTitle:    row.PassTitle,
			PassIcon:     row.PassIcon,
			PurchaseCost: row.PurchaseCost,
			ExtraMoney:   row.ExtraMoney,
			PassType:     row.PassType,
		})
	}
	if out.AchieveLevels == 0 {
		out.AchieveLevels = 40
	}
	return out
}

// HandleGetPassNewGroupConfig 310007 GetPassNewGroupConfig{}。
func (h *PassHandler) HandleGetPassNewGroupConfig(uid int32, body []byte) ([]byte, *HandlerSync) {
	res := h.cfg.ResolveBattlePassNewAt(time.Now().Unix())
	g, gid := res.Group, res.GroupID
	openTime, endTime := res.EffectiveStart, res.EffectiveEnd
	if g == nil || gid <= 0 {
		var ok bool
		g, gid, ok = h.battlePassNewGroupForID(0)
		if !ok {
			return mustMarshalPass(pb.MarshalGetPassNewGroupConfigS2C(&pb.GetPassNewGroupConfigS2C{ErrorCode: int32(pb.Err_ParamError)}))
		}
		openTime, endTime = g.OpenTime, g.EndTime
	}
	_ = uid
	raw, _ := pb.MarshalGetPassNewGroupConfigS2C(h.newPassConfig(g, gid, openTime, endTime, true))
	return raw, nil
}

// HandleGetBattlePassTaskReward 310008 GetBattlePassTaskReward{taskId[]}。
func (h *PassHandler) HandleGetBattlePassTaskReward(uid int32, body []byte) ([]byte, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalGetBattlePassTaskRewardS2C(&pb.GetBattlePassTaskRewardS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	taskIDs := f.Int32s(1)
	if len(taskIDs) == 0 {
		return mustMarshalPass(pb.MarshalGetBattlePassTaskRewardS2C(&pb.GetBattlePassTaskRewardS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}

	var allRewards []*pb.Reward
	var taskInfos []*pb.BattlePassTaskInfo

	for _, tid := range taskIDs {
		tcfg, ok := h.cfg.GetBattlePassNewTask(tid)
		if !ok || tcfg == nil {
			continue
		}
		periodKey := newPassTaskPeriodKey(tcfg, time.Now())
		if h.store.PassTaskClaimedWindow(uid, tid, periodKey) {
			continue
		}
		maxSchedule := newPassTaskMaxSchedule(tcfg)
		curSchedule := h.taskScheduleFromCounter(uid, tcfg)
		if curSchedule < maxSchedule {
			continue
		}
		rwList := passRewardList(tcfg.Rewards)
		st, _, _ := h.store.PassTaskClaimWindow(uid, tid, periodKey, rwList)
		if st == storage.PassOpOK {
			allRewards = append(allRewards, rwList...)
			taskInfos = append(taskInfos, &pb.BattlePassTaskInfo{
				TaskID:      tid,
				CurSchedule: maxSchedule,
				MaxSchedule: maxSchedule,
				State:       2, // ACQUIRED
				Time:        int32(time.Now().Unix()),
				Type:        tcfg.Type,
			})
		}
	}

	if len(taskInfos) == 0 {
		return mustMarshalPass(pb.MarshalGetBattlePassTaskRewardS2C(&pb.GetBattlePassTaskRewardS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_NotUpToCondition)}))
	}

	raw, _ := pb.MarshalGetBattlePassTaskRewardS2C(&pb.GetBattlePassTaskRewardS2C{
		ErrorCode: int32(pb.Err_Success),
		TaskInfo:  taskInfos,
		Rewards:   allRewards,
	})
	return raw, before.diff(h.store, uid)
}

// RecordLoginDay 记录一次「真实登录成功」的事实（funType=27 / funType=37 的唯一来源）。
//
// 由 network 层在**登录成功后的真实入口**调用（HTTP 10002 尾推 310000 之前、
// TCP pushPassHomePush 生成 310000 之前），按服务日去重：同一服务日 HTTP + TCP
// 两条路都走也只算一天，失败登录不调用、因而不记录。
func (h *PassHandler) RecordLoginDay(uid int32, now time.Time) storage.PassLoginDayResult {
	if h == nil || h.store == nil {
		return storage.PassLoginDayResult{}
	}
	return h.store.PassRecordLoginDay(uid, now)
}

// BuildBattlePassPush 生成 310000 BattlePassPush（mainInfo + config，两字段 required）。
func (h *PassHandler) BuildBattlePassPush(uid int32) ([]byte, bool) {
	res := h.cfg.ResolveBattlePassNewAt(time.Now().Unix())
	g, gid := res.Group, res.GroupID
	openTime, endTime := res.EffectiveStart, res.EffectiveEnd
	if g == nil || gid <= 0 {
		var ok bool
		g, gid, ok = h.battlePassNewGroupForID(0)
		if !ok {
			return nil, false
		}
		openTime, endTime = g.OpenTime, g.EndTime
	}
	raw, err := pb.MarshalBattlePassPush(&pb.BattlePassPush{
		MainInfo: h.newPassEntity(uid, g, gid),
		Config:   h.newPassConfig(g, gid, openTime, endTime, true),
	})
	if err != nil {
		return nil, false
	}
	return raw, true
}

// BuildBattlePassTaskPush 生成 310009 BattlePassTaskPush。
func (h *PassHandler) BuildBattlePassTaskPush(uid int32) []byte {
	g, _, ok := h.battlePassNewGroupForID(0)
	if !ok {
		raw, _ := pb.MarshalBattlePassTaskPush(&pb.BattlePassTaskPush{})
		return raw
	}
	raw, _ := pb.MarshalBattlePassTaskPush(&pb.BattlePassTaskPush{
		TaskInfo: h.buildNewPassTaskList(uid, g.PassTask),
	})
	return raw
}
