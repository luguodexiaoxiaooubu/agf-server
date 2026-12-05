package storage

// snapshotTaskCounters 把内部 taskCounterSet 转成快照用的 map[int32]map[string]int32。
//
// 存在的理由：taskCounterSet 是包内类型别名，直接放进 storeSnapshot 会让
// JSON 域与 sqlite kv 域都依赖它；转成普通 map 后快照结构体保持「只用
// 基本类型 + model 结构体」的既有约定，解码端也不必认识包内类型。
//
// 做的是**深拷贝**：saveLocked 在持锁路径上调用，若直接返回内部 map，
// 后续业务写入会与「已交给持久化层的数据」共享底层桶，导致落盘内容被
// 并发改写（历史上有过同类踩坑）。
func (s *Store) snapshotTaskCounters() map[int32]map[string]int32 {
	if len(s.taskCounters) == 0 {
		return nil
	}
	out := make(map[int32]map[string]int32, len(s.taskCounters))
	for uid, bucket := range s.taskCounters {
		if len(bucket) == 0 {
			continue
		}
		cp := make(map[string]int32, len(bucket))
		for k, v := range bucket {
			cp[k] = v
		}
		out[uid] = cp
	}
	return out
}
