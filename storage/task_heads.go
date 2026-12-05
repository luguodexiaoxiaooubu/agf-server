package storage

// 任务「链头」解析的**唯一**实现（t44）。
//
// 【为什么要有这个文件】
// 「链头」= TaskData 全表里**没有被任何一行 nextTask 引用**的任务 id。
// 这个判定在 t44 之前被抄了两份：
//   - 运行时：p0_store.go 的 cfgTaskHeadsForFunType（惰性物化的粒度来源）；
//   - 守护用例：server/tests/t35_review_fix_test.go 的 t35Fun90Head。
// 两份各自遍历全表建 referenced 集合，语义一旦漂移，用例会「用另一套口径
// 证明运行时正确」—— t35 复审 L-2（funType=59 映射分叉）就是同类事故。
//
// 所以 t44 把口径收成这一个函数：**按 funType 过滤 + 排除链中节点 + 升序**。
// 运行时物化与本包之外的一切断言都只能走它（tests 侧通过导出的
// TaskChainHeadsForFunTypeForTest 引用，不复制算法）。
//
// 与另外两个同族函数的区别（别混用）：
//   - config.ConfigManager.TaskChainHeadsByType(typ) 按**页签 type** 过滤
//     （8003 首屏按页签挑链头，见 handler/task.go 的 taskHeadsForPush）；
//   - config.ConfigManager.TasksByFunType(funType) 返回该 funType 的**全部**行
//     （含链中节点），直接拿去物化会让同一条链的多个节点同时出现在面板上。

import "server/config"

// taskReferencedIDs 返回全表被 nextTask 引用的任务 id 集合（= 链中节点）。
//
// 必须跨 funType 收集：链允许在节点之间更换 funType，只在本 funType 内部
// 统计会把「被别的 funType 行引用」的节点误判成链头。
func taskReferencedIDs(mgr *config.ConfigManager) map[int32]struct{} {
	if mgr == nil {
		return nil
	}
	ids := mgr.AllTaskIDs()
	out := make(map[int32]struct{}, len(ids))
	for _, id := range ids {
		t, ok := mgr.GetTask(id)
		if !ok || t == nil || t.NextTask <= 0 {
			continue
		}
		out[t.NextTask] = struct{}{}
	}
	return out
}

// TaskChainHeadsForFunType 返回某 funType 名下所有链头（升序）。
//
// 返回空表示该 funType 在 TaskData 里没有行。**是否应该物化**不在这里裁决：
// 调用方要先过 taskMaterializable（见 task_progress.go），否则会给
// 「服务端没有权威数据源」的 funType（如 funType=55 科技层）建出永远
// 停在 0 的死槽位。
func TaskChainHeadsForFunType(funType int32) []int32 {
	return TaskChainHeadsForFunTypeIn(config.GetConfigManager(), funType)
}

// TaskChainHeadsForFunTypeIn 是 TaskChainHeadsForFunType 的显式 config 版本，
// 便于测试注入/复用到非全局 ConfigManager 的场景。
func TaskChainHeadsForFunTypeIn(mgr *config.ConfigManager, funType int32) []int32 {
	if mgr == nil || funType < 0 {
		return nil
	}
	all := mgr.TasksByFunType(funType)
	if len(all) == 0 {
		return nil
	}
	referenced := taskReferencedIDs(mgr)
	out := make([]int32, 0, len(all))
	for _, id := range all {
		if _, isRef := referenced[id]; isRef {
			continue
		}
		out = append(out, id)
	}
	return out
}

// TaskChainHeadsForFunTypeForTest 是给 server/tests 用的同源入口。
//
// 存在理由（t44 O-2）：守护用例必须断言「运行时物化出来的槽 == 链头」，
// 断言两侧一旦各写一份算法就会漂移（t35 的 t35Fun90Head 就是这样与
// cfgTaskHeadsForFunType 不同源的）。测试改为引用本函数后，口径只有一份。
func TaskChainHeadsForFunTypeForTest(funType int32) []int32 { return TaskChainHeadsForFunType(funType) }

// TaskCounterKeysForFunTypeForTest 暴露 funType → 计数器键 的正向映射给测试，
// 让「正向表 / 反向索引 / universe」三者能在同一处被交叉验证。
func TaskCounterKeysForFunTypeForTest(funType int32) []string {
	return taskCounterKeysForFunType(funType)
}
