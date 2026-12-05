// t3 M08 PVP 活动任务（ActivitytaskData_Xls）服务端权威状态。
//
// 协议：
//
//	8013 ActivityTaskListPush{repeated TASKINFO task, optional bool isLogin}（S2C 推送）
//	8014 GetActivityTaskListReward{taskId} -> _S2C{errorCode, TASKINFO taskInfo, repeated REWARD rewards}
//	8015 RTATask{} -> RTATask_S2C{errorCode}（客户端只读 errorCode，作用是让服务端重发 8013）
//
// 客户端语义（PVPTaskDataManager.lua:1-192 + UIPVPTaskCtrl.lua:110-193 精读）：
//   - isLogin=true 整表替换（登录全量下发），false 按 taskId 合并（增量刷新）；
//   - state 0=前往/进行中、1=可领、2=已领；进度文本 curSchedule/maxSchedule；
//   - 任务按 ActivitytaskData.groupId 分组，红点=存在「state==1 且进度满」的任务。
//
// 只持久化「今日已领」：
//   - Day    : 领取记录所属日期（自然日切换即整体作废）
//   - Claimed: 已领 taskID
//
// 进度不持久化：与九宫格/主任务同源，由任务计数器 + 存量事实经 taskProgressObserved 反算。
// 【标注】ActivitytaskData 没有「每日重置时间」列，重置口径按本地自然日 00:00 处理
// （fresh=1 的每日任务族），这是配表可支持的唯一确定口径。
package storage

import (
	"sort"

	"server/config"
	"server/model"
	"server/pb"
)

// ActivityPvpState 是一个账号的 PVP 活动任务状态（整体进快照 JSON）。
type ActivityPvpState struct {
	Day     string          `json:"day,omitempty"`
	Claimed map[int32]int32 `json:"claimed,omitempty"`
}

// pvpTaskDayKey 返回北京时间自然日键（YYYYMMDD）。
func pvpTaskDayKey() string {
	return config.NowCST().Format("20060102")
}

func (s *Store) activityPvpStateLocked(uid int32) *ActivityPvpState {
	if s.activityPvpStates == nil {
		s.activityPvpStates = make(map[int32]*ActivityPvpState)
	}
	st := s.activityPvpStates[uid]
	if st == nil {
		st = &ActivityPvpState{Claimed: map[int32]int32{}}
		s.activityPvpStates[uid] = st
	}
	if st.Claimed == nil {
		st.Claimed = map[int32]int32{}
	}
	// 自然日切换：作废昨日领取记录（幂等，不额外落盘）。
	if today := pvpTaskDayKey(); st.Day != today {
		st.Day = today
		st.Claimed = map[int32]int32{}
	}
	return st
}

// activityPvpProgressLocked 计算单条 PVP 活动任务的进度与状态。
func (s *Store) activityPvpProgressLocked(uid int32, c *config.ActivityPvpTaskConfig,
	claimed bool, counters taskCounterSet, facts taskProgressFacts) *model.PlayerTaskProgress {
	tc := &config.TaskConfig{ID: c.ID, FunType: c.FunType, Parameter: c.Parameter}
	max := taskProgressMaxOf(tc)
	cur, ok := taskProgressObserved(tc, counters, facts)
	if !ok {
		cur = 0
	}
	if cur > max {
		cur = max
	}
	state := model.TaskStateDoing
	if claimed {
		state = model.TaskStateClaimed
	} else if cur >= max {
		state = model.TaskStateCanGet
	}
	return &model.PlayerTaskProgress{TaskID: c.ID, Cur: cur, Max: max, State: state}
}

// ActivityPvpTasks 返回全部 PVP 活动任务进度（按 groupId、taskSort、id 升序）。
func (s *Store) ActivityPvpTasks(uid int32) []*model.PlayerTaskProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil {
		return nil
	}
	return s.activityPvpTasksLocked(uid)
}

func (s *Store) activityPvpTasksLocked(uid int32) []*model.PlayerTaskProgress {
	cfg := config.GetConfigManager()
	if cfg == nil {
		return nil
	}
	st := s.activityPvpStateLocked(uid)
	counters, facts := s.nineTaskCountersLocked(uid)
	var out []*model.PlayerTaskProgress
	for _, groupID := range cfg.ActivityPvpGroups() {
		for _, taskID := range cfg.ActivityPvpTaskIDsOfGroup(groupID) {
			c, ok := cfg.GetActivityPvpTask(taskID)
			if !ok || c == nil {
				continue
			}
			out = append(out, s.activityPvpProgressLocked(uid, c, st.Claimed[taskID] != 0, counters, facts))
		}
	}
	return out
}

// ClaimActivityPvpTask 领取一条 PVP 活动任务奖励（8014）。
//
// 校验（配表存在 / 未领 / 进度满）→ 发奖 → 落领取记录 → 一次 saveLocked。
func (s *Store) ClaimActivityPvpTask(uid, taskID int32) (NineTaskOpStatus, *model.PlayerTaskProgress, []*pb.Reward) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil || taskID <= 0 {
		return NineTaskOpUnknown, nil, nil
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return NineTaskOpUnknown, nil, nil
	}
	c, ok := cfg.GetActivityPvpTask(taskID)
	if !ok || c == nil {
		return NineTaskOpUnknown, nil, nil
	}
	st := s.activityPvpStateLocked(uid)
	counters, facts := s.nineTaskCountersLocked(uid)
	if st.Claimed[taskID] != 0 {
		return NineTaskOpAlready, s.activityPvpProgressLocked(uid, c, true, counters, facts), nil
	}
	task := s.activityPvpProgressLocked(uid, c, false, counters, facts)
	if task.State != model.TaskStateCanGet {
		return NineTaskOpNotReady, task, nil
	}
	if len(c.Rewards) == 0 {
		return NineTaskOpNoReward, task, nil
	}
	rewards := taskRewardsLocked(s, uid, c.Rewards)
	st.Claimed[taskID] = 1
	s.savePlayerLocked(uid)
	task.State = model.TaskStateClaimed
	return NineTaskOpOK, task, rewards
}

// ActivityPvpPushTasks 返回需要推送的任务进度（8013 增量口径）。
//
// 只推「可领」与「已领」两类变化任务；调用方通常在登录时用 isLogin=true 推全量。
func (s *Store) ActivityPvpPushTasks(uid int32) []*model.PlayerTaskProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil {
		return nil
	}
	var out []*model.PlayerTaskProgress
	for _, t := range s.activityPvpTasksLocked(uid) {
		if t.State != model.TaskStateDoing {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TaskID < out[j].TaskID })
	return out
}
