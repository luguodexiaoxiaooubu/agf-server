// t3 M08 九宫格任务（Ninetask）服务端权威状态。
//
// 协议：
//
//	8008 GetNineTaskReward{taskId} -> _S2C{errorCode, NINETASKINFO task, repeated REWARD rewards}
//	8009 GetNineGroupReward{groupId} -> _S2C{errorCode, NINEGROUPINFO group, rewards, libraryId}
//	(S2C) GetNineTaskList -> GetNineTaskList_S2C{errorCode, repeated NINELIBRARYINFO libraryList}
//	8010 NineTaskListPush{repeated NINETASKINFO task}（任务进度变化推送）
//
// 结构（客户端 NineTasksDataManager.lua:1-275 + UINineTasksCtrl.lua:205-287 精读）：
//
//	库(library) → 有序组(group，NinetaskgroupData.libraryId 反查) → 每组 9 条任务。
//	当前组 = 已领取组数 + 1；组奖励领取后组前进一组；库内组全领完 → 组 state=2（客户端
//	视为「已领取/已通关」并隐藏领取按钮）。
//
// 只持久化两个事实：
//   - Claimed: 哪些任务 id 已领（任务不可重复领）
//   - Groups : 每个库已领组数（组进度的唯一权威）
//
// 进度本身**不持久化**：由 taskCounters（任务计数器）+ taskProgressFacts（存量事实）
// 经 taskProgressObserved 反算，与 8001 主任务族同源，重复计算幂等。
//
// 【标注】NinetaskData_Xls 没有奖励列（只有 id/type/funType/parameter），
// 单条任务的 8008 回包 rewards 因此恒为空——这不是省略实现：配表里确实没有
// 单条任务的奖励数据，客户端 UINineTasksCtrl 也不为单条任务渲染奖励图标，
// 只按 state 绘制「可领/已领」。真实的资源产出在 8009 组奖励（NinetaskgroupData.rewards）。
package storage

import (
	"server/config"
	"server/model"
	"server/pb"
)

// NineTaskState 是一个账号的九宫格任务状态（整体进快照 JSON）。
type NineTaskState struct {
	// Claimed: taskID -> 1（只记录已领；未领的键不存在）。
	Claimed map[int32]int32 `json:"claimed,omitempty"`
	// Groups: libraryID -> 已领取组数（0 表示还在第一组）。
	Groups map[int32]int32 `json:"groups,omitempty"`
}

// NineTaskOpStatus 是九宫格写操作的业务结论。
type NineTaskOpStatus int

const (
	// NineTaskOpOK 操作生效。
	NineTaskOpOK NineTaskOpStatus = iota
	// NineTaskOpAlready 已领取过（幂等，零改动）。
	NineTaskOpAlready
	// NineTaskOpNotReady 条件未达成（进度不满 / 前置组未领）。
	NineTaskOpNotReady
	// NineTaskOpUnknown 账号、配表或参数不满足（零改动）。
	NineTaskOpUnknown
	// NineTaskOpNoReward 配表奖励不可确定（rewards 行残缺，拒绝编造发奖）。
	NineTaskOpNoReward
)

// nineTaskGroupDoneState 是「库内组全部领完」的组 state。
//
// 与客户端一致：UINineTasksCtrl.RefreshCurGroupView 里 state>=ACQUIRED(2)
// 视作已领取，隐藏领取按钮。
const nineTaskGroupDoneState int32 = 2

// NineTaskView 是一页库的当前视图（handler 拼 NINELIBRARYINFO 用）。
type NineTaskView struct {
	LibraryID  int32
	GroupID    int32
	GroupState int32
	UnlockTime int64
	// GroupIndex/GroupCount 供客户端 GetGroupProgress（当前组位次 1..N）。
	GroupIndex int32
	GroupCount int32
	Tasks      []*model.PlayerTaskProgress
}

func (s *Store) nineTaskStateLocked(uid int32) *NineTaskState {
	if s.nineTaskStates == nil {
		s.nineTaskStates = make(map[int32]*NineTaskState)
	}
	st := s.nineTaskStates[uid]
	if st == nil {
		st = &NineTaskState{Claimed: map[int32]int32{}, Groups: map[int32]int32{}}
		s.nineTaskStates[uid] = st
	}
	if st.Claimed == nil {
		st.Claimed = map[int32]int32{}
	}
	if st.Groups == nil {
		st.Groups = map[int32]int32{}
	}
	return st
}

// nineTaskCountersLocked 取该账号的计数器与存量事实（调用方持锁）。
func (s *Store) nineTaskCountersLocked(uid int32) (taskCounterSet, taskProgressFacts) {
	return s.taskCounters[uid], s.taskProgressFactsLocked(uid)
}

// nineTaskMaxSchedule 返回九宫格任务的 maxSchedule（目标次数）。
//
// 【为什么不能直接用 taskProgressMaxOf】
// 那个函数的约定是「parameter 末位 = 目标次数」，这对 TaskData 成立，因为
// 主任务的 parameter 布局统一以次数收尾。但 NinetaskData 的 14 个 funType 里
// 有一半是 [目标对象id, 阈值] 布局，末位是**阈值**而不是次数：
//
//	100017 ft63 [10000043, 3]      desc「风魔忍科技提升至3层」
//	  max 取末位 = 3，而匹配的战姬只有 1 个 ⇒ cur 恒 1 < 3，永不可领；
//	100018 ft64 [10000043, 1]      desc「风魔忍技能升级1次」
//	  max 取末位 = 1（此处碰巧正确）。
//
// 因此按 funType 逐个给出「次数在哪一位」，缺参时 fail-closed 返回 1
// （与 taskProgressMaxOf 的兜底一致），绝不把阈值当次数。
func nineTaskMaxSchedule(n *config.NinetaskConfig) int32 {
	if n == nil {
		return 1
	}
	p := n.Params
	if len(p) == 0 {
		// Lua 未补齐：回落既有口径，保持与修复前完全一致（不改变旧行为）。
		return taskProgressMaxOf(n.AsTaskConfig())
	}
	pick := func(i int) int32 {
		if i >= 0 && i < len(p) && p[i] > 0 {
			return p[i]
		}
		return 1
	}
	switch n.FunType {
	case 18: // [强化等级, 件数]
		return pick(1)
	case 31: // [战姬TableID, 等级, 件数]
		return pick(2)
	case 37: // [累计天数] —— 判据是「累计登录达到该天数」，达成即 1 次
		// 【为什么不是 pick(0)】九宫格 ft37 的 parameter 是**门槛**不是次数：
		// 100014 [2] 的文案是「累计登录1天」，达成后状态就该是可领（恒 1 次）。
		// 若把 max 取成 2，progress 返回 1 就永远差一格，任务卡死。
		return 1
	case 46: // [演习次数]
		return pick(0)
	case 55: // [科技层, 件数]
		return pick(1)
	case 56: // [战姬TableID, 星级, 件数]
		return pick(2)
	case 63: // [战姬TableID, 目标科技层] —— 判据是「达到该层」，次数恒 1
		return 1
	case 64: // [战姬TableID, 升级次数]
		return pick(1)
	}
	// 其余 funType（8/10/11/14/59/66/73…）：末位就是次数，与主任务同口径。
	return taskProgressMaxOf(n.AsTaskConfig())
}

// NineTaskMaxSchedule 是 nineTaskMaxSchedule 的导出包装。
//
// 跨包一致性测试（handler 侧 TestT77_AllTasksMaxScheduleSane）需要遍历全表
// 校验 maxSchedule 是否落在合理区间，以证明「参数截断导致的目标次数荒谬值」已消除。
func NineTaskMaxSchedule(n *config.NinetaskConfig) int32 {
	return nineTaskMaxSchedule(n)
}

// nineTaskProgressLocked 计算单条九宫格任务的进度与状态。
func (s *Store) nineTaskProgressLocked(uid int32, n *config.NinetaskConfig, claimed bool,
	counters taskCounterSet, facts taskProgressFacts) *model.PlayerTaskProgress {
	tc := n.AsTaskConfig()
	max := nineTaskMaxSchedule(n)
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
	return &model.PlayerTaskProgress{
		TaskID: n.ID,
		Cur:    cur,
		Max:    max,
		State:  state,
		Type:   n.Type,
	}
}

// nineTaskViewsLocked 拼出全部页库视图（调用方持锁）。
func (s *Store) nineTaskViewsLocked(uid int32) []*NineTaskView {
	cfg := config.GetConfigManager()
	if cfg == nil {
		return nil
	}
	st := s.nineTaskStates[uid]
	claimed := map[int32]int32{}
	groupsDone := map[int32]int32{}
	if st != nil {
		claimed = st.Claimed
		groupsDone = st.Groups
	}
	counters, facts := s.nineTaskCountersLocked(uid)
	libs := cfg.NineTaskLibraryIDs()
	out := make([]*NineTaskView, 0, len(libs))
	for _, libID := range libs {
		groupIDs := cfg.NineTaskGroupIDsOfLibrary(libID)
		if len(groupIDs) == 0 {
			continue
		}
		done := groupsDone[libID]
		if done < 0 {
			done = 0
		}
		if done > int32(len(groupIDs)) {
			done = int32(len(groupIDs))
		}
		v := &NineTaskView{
			LibraryID:  libID,
			GroupCount: int32(len(groupIDs)),
		}
		if done >= int32(len(groupIDs)) {
			// 库内组全部领完：客户端按 state>=2 显示「已领取」并隐藏按钮。
			v.GroupID = groupIDs[len(groupIDs)-1]
			v.GroupState = nineTaskGroupDoneState
			v.GroupIndex = int32(len(groupIDs))
			out = append(out, v)
			continue
		}
		groupID := groupIDs[done]
		v.GroupID = groupID
		v.GroupIndex = done + 1
		taskIDs := cfg.NineTaskIDsOfGroup(groupID)
		tasks := make([]*model.PlayerTaskProgress, 0, len(taskIDs))
		for _, taskID := range taskIDs {
			n, ok := cfg.GetNinetask(taskID)
			if !ok || n == nil {
				continue
			}
			tasks = append(tasks, s.nineTaskProgressLocked(uid, n, claimed[taskID] != 0, counters, facts))
		}
		v.Tasks = tasks
		out = append(out, v)
	}
	return out
}

// NineTaskViews 返回全部页库视图（只读）。
func (s *Store) NineTaskViews(uid int32) []*NineTaskView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.players[uid] == nil {
		return nil
	}
	return s.nineTaskViewsLocked(uid)
}

// ClaimNineTask 领取单条九宫格任务（8008）。
//
// 校验 → 落状态 → 一次 saveLocked：要么都没发生，要么全发生。
// 返回更新后的任务进度（客户端 RefreshNineTask(msg.task) 只吃一条）。
func (s *Store) ClaimNineTask(uid, taskID int32) (NineTaskOpStatus, *model.PlayerTaskProgress, []*pb.Reward) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil || taskID <= 0 {
		return NineTaskOpUnknown, nil, nil
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return NineTaskOpUnknown, nil, nil
	}
	n, ok := cfg.GetNinetask(taskID)
	if !ok || n == nil {
		return NineTaskOpUnknown, nil, nil
	}
	st := s.nineTaskStateLocked(uid)
	if st.Claimed[taskID] != 0 {
		counters, facts := s.nineTaskCountersLocked(uid)
		return NineTaskOpAlready, s.nineTaskProgressLocked(uid, n, true, counters, facts), nil
	}
	counters, facts := s.nineTaskCountersLocked(uid)
	task := s.nineTaskProgressLocked(uid, n, false, counters, facts)
	if task.State != model.TaskStateCanGet {
		return NineTaskOpNotReady, task, nil
	}
	// t77：单条任务奖励。修复前这里直接置 Claimed 并返回，**从来不发奖**，
	// 8008 回包的 rewards 恒为空 —— 客户端点「领取」后道具不增加。
	// 根因是导出管线把 NinetaskData.rewards 整列丢掉，旧注释甚至断言
	// 「配表里确实没有单条任务的奖励数据」；实际 Lua 原始行有
	// rewards={{itemid=1002,rewardnum=N}}，已由 config.EnrichNinetaskFromLua 补齐。
	entries := n.TaskRewards
	if len(entries) == 0 {
		// 补齐失败时拒绝发奖，而不是发空包或编造道具。
		return NineTaskOpNoReward, task, nil
	}
	rewards := taskRewardsLocked(s, uid, entries)
	st.Claimed[taskID] = 1
	s.savePlayerLocked(uid)
	task.State = model.TaskStateClaimed
	return NineTaskOpOK, task, rewards
}

// ClaimNineGroup 领取九宫格组奖励（8009）。
//
// 前置：该组是本库当前组（组进度只前进不跳），且本组 9 条任务全部已领。
// 生效时：发奖（NinetaskgroupData 单条奖励）→ 组进度 +1 → 一次 saveLocked。
func (s *Store) ClaimNineGroup(uid, groupID int32) (NineTaskOpStatus, *NineTaskView, []*pb.Reward) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil || groupID <= 0 {
		return NineTaskOpUnknown, nil, nil
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return NineTaskOpUnknown, nil, nil
	}
	g, ok := cfg.GetNinetaskGroup(groupID)
	if !ok || g == nil || g.LibraryID <= 0 {
		return NineTaskOpUnknown, nil, nil
	}
	libID := g.LibraryID
	groupIDs := cfg.NineTaskGroupIDsOfLibrary(libID)
	idx := int32(-1)
	for i, id := range groupIDs {
		if id == groupID {
			idx = int32(i)
			break
		}
	}
	if idx < 0 {
		return NineTaskOpUnknown, nil, nil
	}
	st := s.nineTaskStateLocked(uid)
	done := st.Groups[libID]
	if idx < done {
		return NineTaskOpAlready, nil, nil
	}
	if idx > done {
		// 跳过中间组：组奖励必须按顺序领，否则库进度会凭空跳跃。
		return NineTaskOpNotReady, nil, nil
	}
	for _, taskID := range cfg.NineTaskIDsOfGroup(groupID) {
		if st.Claimed[taskID] == 0 {
			return NineTaskOpNotReady, nil, nil
		}
	}
	entries := g.RewardEntries()
	if len(entries) == 0 {
		return NineTaskOpNoReward, nil, nil
	}
	rewards := taskRewardsLocked(s, uid, entries)
	st.Groups[libID] = done + 1
	s.savePlayerLocked(uid)
	var view *NineTaskView
	for _, v := range s.nineTaskViewsLocked(uid) {
		if v.LibraryID == libID {
			view = v
			break
		}
	}
	return NineTaskOpOK, view, rewards
}
