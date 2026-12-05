// t3 M08 九宫格任务（Ninetask）派生结构。
//
// 三张原始表由 config/ninetask_config.go 加载（t20 已就绪），但导出管线把
// parameter / rewards / groupIds 截断成残缺 Lua 串（'{4' / '{{itemid=1002' / '{1'），
// 直接使用会得到错误的组归属与奖励数量。本文件只做**可证明的确定派生**：
//
//  1. 组归属：NinetaskData.type 就是组 id（等于 NinetaskgroupData.id）。
//     实测校验（360 行 / 40 组）：40 个不同 type 恰好等于 40 个组 id（1..4 / 22..57），
//     每个 type 恰好 9 条任务，无例外。id/10 只是任务 id 的排序前缀（10001..），
//     **不等于组 id**，不可用于组归属（这是最初推断的错处，已按 type 纠正）。
//     NinetaskgroupData.libraryId 是组 → 库的权威归属（groupIds 已截断，不可用）。
//  2. 组奖励：NinetaskgroupData.rewards 截断成 '{{itemid=XXXX'，
//     rewardnum 仍是完整整数 → 奖励唯一还原为 {ItemID: <itemid>, RewardNum: rewardnum}。
//     40 行全部符合单条奖励模式（若将来出现多奖励行，本函数只取第一条并标注）。
//  3. 任务条件：parameter 截断只保留首个整数 → 作为 taskProgressObserved 的
//     Parameter[0]（目标对象 id），目标次数无从还原时按 1 计（与 「完成 1 次」 口径一致，
//     见 server/storage/nine_task_store.go 的注释）。
package config

import "sort"

// NineTaskGroupIDOfTask 返回任务所属组 id（即 NinetaskConfig.Type）。
//
// 返回 0 表示任务不存在或该行 type 缺失（调用方据此拒绝而不是猜测分组）。
func (m *ConfigManager) NineTaskGroupIDOfTask(taskID int32) int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if n := m.ninetasks[taskID]; n != nil {
		return n.Type
	}
	return 0
}

// NineTaskIDsOfGroup 返回某组下的任务 id（按任务 id 升序，即组内序号升序）。
//
// 分组依据是 NinetaskData.type（见文件头第 1 条实测依据），不是 id/10。
func (m *ConfigManager) NineTaskIDsOfGroup(groupID int32) []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSliceOrNil(m.nineTaskIDsByGroup[groupID])
	}
	var out []int32
	for id, n := range m.ninetasks {
		if n != nil && n.Type == groupID {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// NineTaskGroupIDsOfLibrary 返回某页库下的组 id（升序）。
//
// 依据 NinetaskgroupData.libraryId 反查，不使用已截断的 NinetasklibraryData.groupIds。
func (m *ConfigManager) NineTaskGroupIDsOfLibrary(libraryID int32) []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSliceOrNil(m.nineTaskGroupIDsByLibrary[libraryID])
	}
	var out []int32
	for id, g := range m.ninetaskGroups {
		if g == nil || g.LibraryID != libraryID {
			continue
		}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// NineTaskLibraryIDs 返回全部页库 id（升序）。
func (m *ConfigManager) NineTaskLibraryIDs() []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.nineTaskLibraryIDsSorted)
	}
	out := make([]int32, 0, len(m.ninetaskLibrarys))
	for id := range m.ninetaskLibrarys {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// RewardEntries 把组奖励还原成奖励条目（见文件头第 2 条依据）。
//
// 返回空切片表示该行奖励不可确定（rewards 里没有 itemid），
// 调用方据此拒绝发奖而不是编造道具。
func (g *NinetaskGroupConfig) RewardEntries() []TaskRewardEntry {
	if g == nil || len(g.Rewards) == 0 {
		return nil
	}
	out := make([]TaskRewardEntry, 0, len(g.Rewards))
	for _, r := range g.Rewards {
		if r.ItemID <= 0 {
			continue
		}
		num := r.RewardNum
		if num <= 0 {
			num = g.RewardNum
		}
		if num <= 0 {
			num = 1
		}
		out = append(out, TaskRewardEntry{ItemID: r.ItemID, RewardNum: num})
	}
	return out
}

// AsTaskConfig 把九宫格任务行适配成 taskProgressObserved 的入参形态。
//
// Parameter 只保留截断后仍可确定的首个整数（目标对象 id）；目标次数由
// storage 侧按 taskProgressMaxOf 的同一口径兜底为 1。
func (n *NinetaskConfig) AsTaskConfig() *TaskConfig {
	if n == nil {
		return nil
	}
	// t77：优先用完整 Params（末位才是真正的目标次数）。
	// 只有 Params 为空时才回落到 Parameter。
	params := n.Params
	if len(params) == 0 {
		params = n.Parameter
	}
	return &TaskConfig{
		ID:           n.ID,
		FunType:      n.FunType,
		Parameter:    params,
		FromNineTask: true,
	}
}
