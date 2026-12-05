package storage

// 活动任务（EventtaskData_Xls）的进度推进与领奖。
//
// 为什么单开一个文件、不复用 task_progress.go / task_store.go：
//   - TaskData_Xls（519 行，日常/周常/主线任务）与 EventtaskData_Xls（1043 行，
//     活动任务）**id 完全不相交**（交集 0），但共用同一个 playerTasks 存档域
//     （8002 与 12005 的 TASKINFO 结构完全一致，客户端也共用 MissionData 结构）；
//   - 两者取奖励的来源不同：TaskData.rewards → config.TaskRewardEntry，
//     EventtaskData.rewards → config.EventTaskReward（键名 itemid/rewardnum）；
//   - 两者进度口径不同：TaskData 的 funType（42 种）由 task_progress.go 映射到
//     持久计数器；活动任务的 funType 只有 1/2/3 三种，且都以「活动期内的行为」
//     为口径（见下方 activityTaskObserved）。
//
// 共用存档域是安全的：verify playerTasks[uid] 以 taskID 为键，两表不相交就不会串味。

import (
	"sort"

	"server/config"
	"server/model"
	"server/pb"
)

// ActivityTaskObserved 计算一条活动任务当前观测到的进度值。
//
// 真源：server/data/config/EventtaskData_Xls.json 1043 行，funType 只有三种：
//
//	funType=1（196 行，desc「消灭任意怪物N个」，parameter=[0,4,100]）
//	  -> 口径 = 累计击杀数（TaskCounterEnemyKill，与主线任务共用同一计数器）
//	funType=2（567 行，desc「完成N次"阿修罗道"关卡」，parameter=[0,0,10]）
//	  -> 口径按 parameter[1] 分三种（t35 复审 M-2 已修，不再用全局近似）：
//	     · 0（451 行）：任意非主线关卡通关都算 -> TaskCounterChallengeStage；
//	     · 具体 sectionID（10 个值，如 16400794）：只算该关 -> 分键计数器
//	       section_win:<sectionID>（TaskEventsForBattle 每场胜利都写一条）；
//	     · 不可解析 id（105101/690101 等 106 个值，106 张配表 JSON 里全不存在）：
//	       无权威数据源 -> (0,false)，宁可不动也不编造。
//	funType=3（280 行，desc「收集勾玉/灰羽N个」，parameter=[1043,250]）
//	  -> 口径 = 活动货币累计入库量（TaskCounterActivityCollect，见
//	     task_activity_currency.go 与 p0_store.go 的 addItemLockedNoSave 埋点）。
//
// 返回 (0,false) 表示**没有权威数据源**：宁可让进度不动，也不编造 —— 编造会让
// 客户端点亮「领取」而服务端拒绝，比不亮更糟（t22/t27 的教训）。
func activityTaskObserved(cfg *config.EventTaskConfig, counters taskCounterSet) (int32, bool) {
	if cfg == nil {
		return 0, false
	}
	get := func(key string) int32 {
		if counters == nil {
			return 0
		}
		return counters[key]
	}
	switch cfg.FunType {
	case 1:
		return get(TaskCounterEnemyKill), true
	case 2:
		// t35 复审 M-2：parameter[1] 语义分三种，必须分开处理。
		//
		//   0             -> 全局口径（451/567 行），任意非主线关卡通关都算；
		//   具体 sectionID -> 只统计该关（10 个不同值，如 16400794 存在于
		//                    SectionData_Xls，属活动章 5703/7003/7503/7703/7903）；
		//   其他不可解析 id -> 无权威数据源，返回未映射。
		//
		// 第三类是 105101/690101/790101 这类：**106 个配表 JSON 里全都不存在**
		// （活动关卡组 id 没有落进服务端导出的任何一张表），因此既无法换算成
		// sectionID 也无法反查成员，只能如实返回 (0,false) —— 宁可不动也不编造。
		if len(cfg.Parameter) < 2 {
			return 0, false
		}
		groupID := cfg.Parameter[1]
		if groupID == 0 {
			return get(TaskCounterChallengeStage), true
		}
		if _, ok := config.GetConfigManager().GetSection(groupID); !ok {
			return 0, false
		}
		return get(taskCounterSectionWinKey(groupID)), true
	case 3:
		// t63：parameter[0] 是活动货币 itemID（280 行里 56 个不同币种），必须按币种
		// 分键；只读全局 activity_collect 会让「收集 1043」被「收集 1047」的入库量
		// 点亮。缺参/非正币种 fail-closed —— 拿全局量顶替就是编造进度。
		if len(cfg.Parameter) < 2 || cfg.Parameter[0] <= 0 {
			return 0, false
		}
		return get(taskCounterCurrencyCollectKey(cfg.Parameter[0])), true
	}
	return 0, false
}

// activityTaskMaxOf 返回活动任务的达标次数：配表 parameter 的末位（兜底 1）。
//
// 与 handler.maxScheduleOf（server/handler/activity.go:387）完全同源 —— 那个
// 函数是**下发**口径，本函数是**存档播种**口径，两处必须一致，否则客户端
// 进度条会显示 maxSchedule=250 而存档 Max=1043（拿首位当上限的经典错误）。
func activityTaskMaxOf(cfg *config.EventTaskConfig) int32 {
	if cfg == nil || len(cfg.Parameter) == 0 {
		return 1
	}
	if v := cfg.Parameter[len(cfg.Parameter)-1]; v > 0 {
		return v
	}
	return 1
}

// ensureActivityTaskLocked 惰性建立一条活动任务进度槽（调用方持写锁）。
func (s *Store) ensureActivityTaskLocked(uid, taskID int32) *model.PlayerTaskProgress {
	if s.playerTasks == nil {
		s.playerTasks = make(map[int32]map[int32]*model.PlayerTaskProgress)
	}
	bucket := s.playerTasks[uid]
	if bucket == nil {
		bucket = make(map[int32]*model.PlayerTaskProgress)
		s.playerTasks[uid] = bucket
	}
	if t := bucket[taskID]; t != nil {
		return t
	}
	max := int32(1)
	if cfgMgr := config.GetConfigManager(); cfgMgr != nil {
		if cfg, ok := cfgMgr.GetEventTask(taskID); ok && cfg != nil {
			max = activityTaskMaxOf(cfg)
		}
	}
	t := &model.PlayerTaskProgress{TaskID: taskID, Cur: 0, Max: max, State: model.TaskStateDoing}
	bucket[taskID] = t
	return t
}

// RecomputeActivityTaskProgressLocked 按计数器重算某个活动任务组下的全部任务
// 进度（调用方持写锁）。
//
// 只处理 groupID 名下的任务（containTask），不遍历全表 1043 行 —— 活动任务
// 量大且分属不同活动，全量重算既慢又会把玩家没参与的活动任务全部物化进存档，
// 让客户端收到成百上千条无关任务。
//
// 返回本次新变成 CanGet 的进度（值拷贝，按 TaskID 升序）。
func (s *Store) recomputeActivityTasksLocked(uid int32, groupID int32) []*model.PlayerTaskProgress {
	cfgMgr := config.GetConfigManager()
	if cfgMgr == nil || groupID == 0 {
		return nil
	}
	group, ok := cfgMgr.GetEventTaskGroup(groupID)
	if !ok || group == nil || len(group.ContainTask) == 0 {
		return nil
	}
	counters := s.taskCounters[uid]
	var newly []*model.PlayerTaskProgress
	for _, taskID := range group.ContainTask {
		taskCfg, has := cfgMgr.GetEventTask(taskID)
		if !has || taskCfg == nil {
			// 上游数据缺口：配表 containTask 引用了不存在的 taskID
			// （实测 26 处，如 8071114..8071117），按客户端同口径跳过。
			continue
		}
		observed, mapped := activityTaskObserved(taskCfg, counters)
		if !mapped {
			continue
		}
		t := s.ensureActivityTaskLocked(uid, taskID)
		if t.State == model.TaskStateClaimed || t.State == TaskStateExpired {
			continue
		}
		max := t.Max
		if max <= 0 {
			max = activityTaskMaxOf(taskCfg)
			t.Max = max
		}
		cur := observed
		if cur > max {
			cur = max
		}
		if cur < 0 {
			cur = 0
		}
		if cur == t.Cur && (cur < max || t.State == model.TaskStateCanGet) {
			continue
		}
		before := t.State
		t.Cur = cur
		if max > 0 && cur >= max {
			t.Cur = max
			t.State = model.TaskStateCanGet
		} else {
			t.State = model.TaskStateDoing
		}
		t.Time = pb.NextSyncUpdateTimeMS()
		if t.State == model.TaskStateCanGet && before != model.TaskStateCanGet {
			cp := *t
			newly = append(newly, &cp)
		}
	}
	sort.Slice(newly, func(i, j int) bool { return newly[i].TaskID < newly[j].TaskID })
	return newly
}

// RecomputeActivityTasks 是 recomputeActivityTasksLocked 的持锁包装。
//
// 调用时机：12003 活动详情与 12005 领奖之前（保证下发的进度与计数器同源）。
func (s *Store) RecomputeActivityTasks(uid int32, groupID int32) []*model.PlayerTaskProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.players[uid]; !found {
		return nil
	}
	newly := s.recomputeActivityTasksLocked(uid, groupID)
	if len(newly) > 0 {
		s.savePlayerLocked(uid)
	}
	return newly
}

// ActivityTaskClaimResult 是 12005 领奖的提交结果。
type ActivityTaskClaimResult struct {
	// Claimed 是本次真正领到的任务 id（升序）。
	Claimed []int32
	// Rejected 是本次被拒的任务 id（不存在 / 不属于该活动 / 状态不可领）。
	Rejected []int32
	// Tasks 是领奖后该活动两组任务的全量进度（值拷贝，升序）。
	Tasks []*model.PlayerTaskProgress
	// Rewards 是本次实发的奖励（已真实入库，供 12005.rewards 回显）。
	Rewards []*pb.Reward
}

// ClaimActivityTasks 领取一组活动任务奖励（原子提交，失败零改动）。
//
// 校验口径（任一不满足即拒绝该条，不整批失败 —— 客户端 UILTMissionCtrl 批量
// 领取时会把一屏里所有 state==1 的任务一起发上来，其中可能夹着已过期的）：
//  1. taskID 必须在该活动任务组 containTask 里（防越权领别活动的奖）；
//  2. 存档里该任务必须存在且 State==CanGet（防重复领取与提前领取）；
//  3. 配表必须有该任务的 rewards（缺失只记警告，不影响置 Claimed）。
//
// 提交顺序不可交换：先全部校验并收集，再统一置 Claimed 并发放奖励，
// 最后一次 saveLocked —— 中途失败不会出现「置了 Claimed 但没发奖」。
func (s *Store) ClaimActivityTasks(uid int32, groupID int32, taskIDs []int32) (*ActivityTaskClaimResult, bool) {
	res := &ActivityTaskClaimResult{}
	cfgMgr := config.GetConfigManager()
	if cfgMgr == nil {
		return res, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.players[uid]; !found {
		return res, false
	}
	group, ok := cfgMgr.GetEventTaskGroup(groupID)
	if !ok || group == nil {
		return res, false
	}
	allowed := make(map[int32]bool, len(group.ContainTask))
	for _, id := range group.ContainTask {
		allowed[id] = true
	}
	bucket := s.playerTasks[uid]

	// 第一轮：只校验，不改动。
	type pending struct {
		taskID int32
		cfg    *config.EventTaskConfig
	}
	var todo []pending
	seen := make(map[int32]bool, len(taskIDs))
	for _, taskID := range taskIDs {
		if taskID <= 0 || seen[taskID] {
			continue
		}
		seen[taskID] = true
		taskCfg, has := cfgMgr.GetEventTask(taskID)
		if !has || taskCfg == nil || !allowed[taskID] {
			res.Rejected = append(res.Rejected, taskID)
			continue
		}
		var t *model.PlayerTaskProgress
		if bucket != nil {
			t = bucket[taskID]
		}
		if t == nil {
			// 槽不存在说明该任务从未被推到可领：12003/12005 从不物化未达标任务，
			// 这里也不替它建槽（建了就是 Cur=0 的假进度）。
			res.Rejected = append(res.Rejected, taskID)
			continue
		}
		if t.State != model.TaskStateCanGet {
			res.Rejected = append(res.Rejected, taskID)
			continue
		}
		todo = append(todo, pending{taskID: taskID, cfg: taskCfg})
	}

	// 第二轮：统一置 Claimed + 发奖，最后一次落盘。
	for _, item := range todo {
		t := bucket[item.taskID]
		t.Cur = t.Max
		t.State = model.TaskStateClaimed
		t.Time = pb.NextSyncUpdateTimeMS()
		res.Claimed = append(res.Claimed, item.taskID)
		for _, r := range item.cfg.Rewards {
			if r.ItemID <= 0 || r.RewardNum <= 0 {
				continue
			}
			res.Rewards = append(res.Rewards, &pb.Reward{
				DefId: protoInt32(r.ItemID),
				Count: protoInt32(r.RewardNum),
				Type:  protoInt32(2),
			})
			s.grantOneRewardLocked(uid, r.ItemID, r.RewardNum)
		}
	}
	sort.Slice(res.Claimed, func(i, j int) bool { return res.Claimed[i] < res.Claimed[j] })
	if len(res.Claimed) > 0 {
		s.savePlayerLocked(uid)
	}
	res.Tasks = s.activityTaskSnapshotLocked(uid, groupID)
	return res, true
}

// ActivityTaskProgress 读取单条活动任务进度（值拷贝）。
//
// 供 12005 判断「某个链节点是否已经物化」用：已存在就不必再放进 newTask，
// 否则客户端列表里会出现两条同 id 任务（SetNewActivityTask 是 table.insert，
// 不会去重）。
func (s *Store) ActivityTaskProgress(uid int32, taskID int32) (*model.PlayerTaskProgress, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	bucket := s.playerTasks[uid]
	if bucket == nil {
		return nil, false
	}
	t := bucket[taskID]
	if t == nil {
		return nil, false
	}
	cp := *t
	return &cp, true
}

// activityTaskSnapshotLocked 返回某活动任务组下已物化的进度（值拷贝，升序）。
func (s *Store) activityTaskSnapshotLocked(uid int32, groupID int32) []*model.PlayerTaskProgress {
	out := []*model.PlayerTaskProgress{}
	cfgMgr := config.GetConfigManager()
	if cfgMgr == nil {
		return out
	}
	group, ok := cfgMgr.GetEventTaskGroup(groupID)
	if !ok || group == nil {
		return out
	}
	bucket := s.playerTasks[uid]
	if len(bucket) == 0 {
		return out
	}
	for _, taskID := range group.ContainTask {
		t := bucket[taskID]
		if t == nil {
			continue
		}
		cp := *t
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TaskID < out[j].TaskID })
	return out
}
