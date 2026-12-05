// t3 M08 家园互动计数（8011 HomeInteractiveNumUp）服务端权威状态。
//
// 复用任务事件计数器（task_progress.go）作为持久事实源：互动次数本身就是
// 「玩家做了 N 次某动作」，与任务计数器的语义完全一致，因此不再新开存档字段，
// 也自动被 8010 任务进度重算消费（若将来有 funType 引用该计数器）。
//
// 存档事实：server/storage 的 taskCounters（已持久化，见 snapshot.go TaskCounters）。
package storage

import "server/model"

// taskCounterHomeInteractive 是家园互动次数的计数器键。
const taskCounterHomeInteractive = "home_interactive"

// HomeInteractiveNumUp 累加一次家园互动，并返回最新计数与本次新变为「可领」的任务。
//
// 调用方（handler）用 newly 决定是否下发 8010 推送；空切片表示无变化。
func (s *Store) HomeInteractiveNumUp(uid int32) (int32, []*model.PlayerTaskProgress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil {
		return 0, nil
	}
	if !s.recordTaskEventLocked(uid, taskCounterHomeInteractive, 1) {
		return 0, nil
	}
	newly := s.recomputeTaskProgressLocked(uid)
	s.savePlayerLocked(uid)
	return s.taskCounters[uid][taskCounterHomeInteractive], newly
}
