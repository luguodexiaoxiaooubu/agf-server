package storage

import "server/model"

// RecordWorldBossManualBattleLocked 在调用方已持有 s.mu 写锁的回调内记录 1 次总力手动挑战（推进 funType=78 与 funType=80）并立即重算任务进度。
func (s *Store) RecordWorldBossManualBattleLocked(uid int32) []*model.PlayerTaskProgress {
	if s == nil || uid <= 0 {
		return nil
	}
	return s.RecordTaskEventsLocked(uid, []TaskEvent{
		{Key: TaskCounterWorldBossManual, Delta: 1},
		{Key: TaskCounterWorldBoss, Delta: 1},
	})
}

// RecordWorldBossSweepLocked 在调用方已持有 s.mu 写锁的回调内记录 sweepCount 次总力扫荡（推进 funType=79 与 funType=80）并立即重算任务进度。
func (s *Store) RecordWorldBossSweepLocked(uid, sweepCount int32) []*model.PlayerTaskProgress {
	if s == nil || uid <= 0 || sweepCount <= 0 {
		return nil
	}
	return s.RecordTaskEventsLocked(uid, []TaskEvent{
		{Key: TaskCounterWorldBossSweep, Delta: sweepCount},
		{Key: TaskCounterWorldBoss, Delta: sweepCount},
	})
}
