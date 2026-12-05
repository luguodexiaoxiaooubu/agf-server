// 新版舰队计划（Battlepassnew* / 310000s）服务端权威状态域。
//
// 与 storage/pass_store.go 的分工：
//   - pass_store.go 放「旧+新共用的通行证状态骨架」（Bought / Claimed / 快照与原子领取）；
//   - 本文件放新版专属语义：任务进度的权威观测、日/周窗口领取、旧档一次性平移。
//
// 三条铁律（对应 t14 契约）：
//  1. 任务进度只能来自工程既有持久化计数器（task_progress.go 的 taskProgressObserved），
//     绝不为某一 funType 另编一套「在线即满足」的假进度；
//  2. 未购买档位 / 未达等级 / 本窗口已领 一律拒绝，重复请求不发奖；
//  3. 旧档平移必须有一次性的持久化版本号，绝不以「新经验余额为 0」之类可被消费清零
//     的余额条件判断是否迁移过。
package storage

import (
	"fmt"
	"time"

	"server/config"
	"server/model"
	"server/pb"
)

// 三个档位在领取位图里的位（1 普通 / 2 高级 / 4 超级），与客户端
// NewPassportDataManager.m_BasicAcquired/m_AdvancedAcquired/m_SuperfineAcquired 一一对应。
const (
	PassTierCommon int32 = 1
	PassTierHigh   int32 = 2
	PassTierSuper  int32 = 4
)

// NewPassMigrationPlan 是一次「旧通行证 → 新版舰队计划」平移的完整输入。
//
// 所有 id 都由 handler 从真实配表读出后传入，本层不假设任何固定档位号：
//   - OldCommon/OldHigh/OldSuper：EventpassgroupData_Xls.containPass（实测 7001/7002/7003）
//   - NewCommon/NewHigh/NewSuper：BattlepassnewgroupData_Xls.containPass（实测 7011/7012/7013）
//   - OldCoinID：旧组 coinId（实测 1029，旧经验货币，只读不扣）
//   - NewExpID：新组 expId（实测 1701，新经验货币）
//   - ExpGrant：按旧账号已达等级在新表折算出的累计经验（handler 用新表 requireExp 求和）
//   - OldLevelNumByID / NewLevelIDByNum：两侧等级行 id 与 levelNum 的映射。两张表的等级行
//     id 命名空间相同（都存在 18110101），因此位图迁移必须经 levelNum 中转，不能按 id。
type NewPassMigrationPlan struct {
	Version         int32
	OldCommon       int32
	OldHigh         int32
	OldSuper        int32
	NewCommon       int32
	NewHigh         int32
	NewSuper        int32
	OldCoinID       int32
	NewExpID        int32
	ExpGrant        int32
	OldLevelNumByID map[int32]int32
	NewLevelIDByNum map[int32]int32
}

// NewPassMigrationResult 报告一次平移的结论。
type NewPassMigrationResult struct {
	Already    bool  // 该版本之前已迁移过，本次零改动
	Migrated   bool  // 本次确实执行了平移
	ExpGranted int32 // 本次补发的新经验（= ExpGrant - 迁移前新经验余额，最小 0）
	OldCoin    int32 // 迁移时刻旧经验货币余额快照（审计用）
}

// PassMigrateNewPass 在写锁内执行无损、幂等、带版本的旧档平移。
//
// 幂等依据是持久化的 MigratedVersion（>= plan.Version 即 Already），
// 绝不以「新经验余额为 0」判定是否迁移过 —— 玩家把 1701 花完后余额同样是 0。
func (s *Store) PassMigrateNewPass(uid int32, plan NewPassMigrationPlan) NewPassMigrationResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	var res NewPassMigrationResult
	if s.players[uid] == nil || plan.NewCommon <= 0 {
		return res
	}
	if plan.Version <= 0 {
		plan.Version = 1
	}
	st := s.passStateLocked(uid)
	if st.MigratedVersion >= plan.Version {
		res.Already = true
		return res
	}
	if plan.OldCoinID > 0 {
		res.OldCoin = s.currencyBalanceLocked(uid, plan.OldCoinID)
	}

	// 1) 已购档位：只平移玩家**真实买过**的档位，免费账号绝不因此变成付费。
	if plan.OldHigh > 0 && plan.NewHigh > 0 && st.Bought[plan.OldHigh] != 0 {
		if st.Bought[plan.NewHigh] == 0 {
			st.Bought[plan.NewHigh] = 1
		}
	}
	if plan.OldSuper > 0 && plan.NewSuper > 0 && st.Bought[plan.OldSuper] != 0 {
		if st.Bought[plan.NewSuper] == 0 {
			st.Bought[plan.NewSuper] = 1
		}
		if plan.NewHigh > 0 && st.Bought[plan.NewHigh] == 0 {
			st.Bought[plan.NewHigh] = 1
		}
	}

	// 2) 已领位图：旧 passID/levelID/bit -> levelNum -> 新 levelID，逐项写入。
	mapTier := func(oldPass, newPass, mask int32) {
		oldLevels := st.Claimed[oldPass]
		if len(oldLevels) == 0 || newPass <= 0 {
			return
		}
		newLevels := st.Claimed[newPass]
		if newLevels == nil {
			newLevels = make(map[int32]int32)
			st.Claimed[newPass] = newLevels
		}
		for oldLevelID, bits := range oldLevels {
			if bits&mask == 0 {
				continue
			}
			levelNum := oldLevelID
			if num, ok := plan.OldLevelNumByID[oldLevelID]; ok && num > 0 {
				levelNum = num
			}
			newLevelID := levelNum
			if id, ok := plan.NewLevelIDByNum[levelNum]; ok && id > 0 {
				newLevelID = id
			}
			newLevels[newLevelID] |= mask
		}
	}
	mapTier(plan.OldCommon, plan.NewCommon, PassTierCommon)
	mapTier(plan.OldHigh, plan.NewHigh, PassTierHigh)
	mapTier(plan.OldSuper, plan.NewSuper, PassTierSuper)

	// 3) 经验折算：把新经验补足到「旧账号已达等级」在新表对应的累计值。
	//    只补差额，重复调用被版本号挡住；旧经验货币不清零、不扣减。
	if plan.NewExpID > 0 && plan.ExpGrant > 0 {
		cur := s.currencyBalanceLocked(uid, plan.NewExpID)
		if cur < plan.ExpGrant {
			grant := plan.ExpGrant - cur
			s.GrantRewardsLocked(uid, []*pb.Reward{{
				DefId: protoInt32(plan.NewExpID),
				Count: protoInt32(grant),
				Type:  protoInt32(2),
			}})
			res.ExpGranted = grant
		}
	}

	st.Migrated = true
	st.MigratedVersion = plan.Version
	st.MigratedOldCoin = res.OldCoin
	s.savePlayerLocked(uid)
	res.Migrated = true
	return res
}

// TaskProgressObserved 用工程既有的权威 funType→计数器映射观测一条任务的当前进度。
//
// 直接复用 task_progress.go:taskProgressObserved（与日常任务 12002/12012 同一套事实源），
// 因此绝不会出现「通行证任务另编一套进度」的伪造风险；映射不到的 funType 返回 ok=false，
// 调用方必须按未完成处理（fail-closed），不准回退读某个全局计数器。
func (s *Store) TaskProgressObserved(uid int32, funType int32, parameter []int32) (int32, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.players[uid] == nil {
		return 0, false
	}
	cfg := &config.TaskConfig{
		FunType:   funType,
		Parameter: config.LooseIntList(append([]int32(nil), parameter...)),
	}
	counters := s.taskCounters[uid]
	facts := s.taskProgressFactsLocked(uid)
	return taskProgressObserved(cfg, counters, facts)
}

// NewPassTaskClaimKey 是「任务 + 周期」的领取键：同一任务在不同日/周各自独立。
func NewPassTaskClaimKey(taskID int32, periodKey string) string {
	if periodKey == "" {
		return fmt.Sprintf("%d@static", taskID)
	}
	return fmt.Sprintf("%d@%s", taskID, periodKey)
}

// PassTaskClaimedWindow 报告某任务在指定周期内是否已领取。
func (s *Store) PassTaskClaimedWindow(uid, taskID int32, periodKey string) bool {
	if taskID <= 0 {
		return false
	}
	key := NewPassTaskClaimKey(taskID, periodKey)
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.passStates[uid]
	if st == nil {
		return false
	}
	if st.TaskClaimedPeriod[key] != 0 {
		return true
	}
	// 兼容历史（无周期键）存档：老记录只在「永久」口径下视为已领。
	return periodKey == "" && st.TaskClaimed[taskID] != 0
}

// PassTaskClaimWindow 在写锁内原子领取「某周期」的任务奖励。
//
// 校验 → 发奖 → 落周期键 → 一次 saveLocked：状态要么全发生，要么都没发生。
// 同一任务同一周期重复请求返回 PassOpAlready 且不发奖。
func (s *Store) PassTaskClaimWindow(uid, taskID int32, periodKey string, rewards []*pb.Reward) (PassOpStatus, []*pb.PlayerChangeReward, []*model.PlayerItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil || taskID <= 0 {
		return PassOpUnknown, nil, nil
	}
	st := s.passStateLocked(uid)
	key := NewPassTaskClaimKey(taskID, periodKey)
	if st.TaskClaimedPeriod[key] != 0 || (periodKey == "" && st.TaskClaimed[taskID] != 0) {
		return PassOpAlready, nil, nil
	}
	currency, items := grantActivityRewardsSliceLocked(s, uid, rewards)
	st.TaskClaimedPeriod[key] = 1
	s.savePlayerLocked(uid)
	return PassOpOK, currency, items
}

// ---------------------------------------------------------------------------
// t14 rev7：登录事实（funType=27 每日登录 / funType=37 累计登陆）的权威生产者。
//
// 缺口证据：全仓 grep login_days 只命中常量与映射（storage/task_progress.go 的
// TaskCounterLoginDays 与 case 37），**没有任何生产端写入**，于是：
//   - 713001（funType=27「每日登录」，parameter [5,5]，目标 1）恒不可完成；
//   - 713101（funType=37「累计登陆」，type=702 周窗口 [4]）恒为 0。
// 本段补的就是这一环：只在**真实登录成功**的路径上记一次「这个服务日登录过」，
// 按 taskServiceDay（客户端 5 点刷新口径）去重后落在 PassState 里持久化，
// 重登/重启不丢，同一服务日 HTTP + TCP 两条路都走也只算 1 天。
//
// 【为什么不把生涯累计直接给周任务用】713101 是 type=702 周任务，生涯累计只增
// 不减、跨周也不回落，「本周登录 4 天」会被老账号开局即满足；因此同时维护两个
// ISO 周计数，由 handler 按任务周期类型选择口径。
// ---------------------------------------------------------------------------

// PassLoginDayResult 是一次「记录登录事实」的结论（供日志与测试断言）。
type PassLoginDayResult struct {
	// Recorded 本次是否真的新增了一天（同服务日重复登录 = false，零写入）。
	Recorded bool
	// DayKey 服务日键（YYYY-MM-DD，凌晨 5 点前算前一天）。
	DayKey string
	// WeekKey 该服务日所属的 ISO 周键（YYYYWww），与 handler.newPassTaskPeriodKey 同形。
	WeekKey string
	// LoginDays 生涯累计登录天数（按服务日去重）。
	LoginDays int32
	// WeekDays 本 ISO 周登录天数（按服务日去重）。
	WeekDays int32
}

// passLoginWeekKey 返回 ISO 周键（YYYYWww），与 handler.newPassTaskPeriodKey 的周口径一致。
func passLoginWeekKey(now time.Time) string {
	year, week := now.In(config.CSTLocation()).ISOWeek()
	return fmt.Sprintf("%04dW%02d", year, week)
}

// passServiceTime 把时刻归一到「服务日」口径（北京时间 CST）：凌晨 5 点刷新前算前一天。
// 周键也按同一口径，避免周一 0:00-5:00 的登录被算进新的 ISO 周。
func passServiceTime(now time.Time) time.Time {
	now = now.In(config.CSTLocation())
	if now.Hour() < taskRefreshHour {
		return now.Add(-24 * time.Hour)
	}
	return now
}

// PassRecordLoginDay 记录「该账号在当前服务日登录过一次」。
//
// 幂等：同一服务日重复调用（HTTP 登录 + TCP 重连 + 反复重登）只算一天且零写入；
// 跨服务日才 +1。写锁内「判断 → 递增 → saveLocked」一次完成，不存在半写。
func (s *Store) PassRecordLoginDay(uid int32, now time.Time) PassLoginDayResult {
	res := PassLoginDayResult{
		DayKey:  taskServiceDay(now),
		WeekKey: passLoginWeekKey(passServiceTime(now)),
	}
	if uid <= 0 {
		return res
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil {
		return res
	}
	st := s.passStateLocked(uid)
	res.LoginDays = st.LoginDays
	res.WeekDays = st.LoginWeekDays
	if st.LoginDayKey == res.DayKey {
		// 同服务日重复登录：保持既有事实，不重复计数、不落盘。
		return res
	}
	st.LoginDayKey = res.DayKey
	st.LoginDays++
	if st.LoginWeekKey != res.WeekKey {
		st.LoginWeekKey = res.WeekKey
		st.LoginWeekDays = 1
	} else {
		st.LoginWeekDays++
	}
	res.Recorded = true
	res.LoginDays = st.LoginDays
	res.WeekDays = st.LoginWeekDays
	s.savePlayerLocked(uid)
	return res
}

// PassLoginDayStats 只读返回登录天数事实：
//
//	loginDays 生涯累计；weekDays 本 ISO 周；today 当前服务日是否已记录登录。
func (s *Store) PassLoginDayStats(uid int32, now time.Time) (loginDays, weekDays int32, today bool) {
	if uid <= 0 {
		return 0, 0, false
	}
	dayKey := taskServiceDay(now)
	weekKey := passLoginWeekKey(passServiceTime(now))
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.passStates[uid]
	if st == nil {
		return 0, 0, false
	}
	loginDays = st.LoginDays
	if st.LoginWeekKey == weekKey {
		weekDays = st.LoginWeekDays
	}
	return loginDays, weekDays, st.LoginDayKey == dayKey
}
