package config

import "sort"

// BuildActiveSuitBuffsBySuitIDs 按实例 suitId 列表计算激活的机制型套装 Buff ID 列表。
//
// 规则（EquipsuitData_Xls）：
//   - 件数 >= baseNum 激活套装；
//   - prop == "buff" 为机制型套装（如 1208 免疫 50501002、1212 掠能 50501001、1215 反应装甲 50501007）；
//   - 件数 / baseNum = 层数，取对应档位的 propVal[层数-1]（如 1216 反应引擎 [50501009, 50501010, 50501011]）；
//   - 排序按 suitID 升序，保证输出顺序确定性。
func (m *ConfigManager) BuildActiveSuitBuffsBySuitIDs(suitIDs []int32) []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	counts := make(map[int32]int32, len(suitIDs))
	for _, id := range suitIDs {
		if id > 0 {
			counts[id]++
		}
	}
	sortedSuitIDs := make([]int32, 0, len(counts))
	for suitID := range counts {
		sortedSuitIDs = append(sortedSuitIDs, suitID)
	}
	sort.Slice(sortedSuitIDs, func(i, j int) bool {
		return sortedSuitIDs[i] < sortedSuitIDs[j]
	})

	var buffs []int32
	for _, suitID := range sortedSuitIDs {
		n := counts[suitID]
		suit, ok := m.equipSuits[suitID]
		if !ok || suit.BaseNum <= 0 || len(suit.PropVal) == 0 {
			continue
		}
		if suit.Prop != "buff" {
			continue
		}
		layers := n / suit.BaseNum
		if layers <= 0 {
			continue
		}
		idx := int(layers) - 1
		if idx >= len(suit.PropVal) {
			idx = len(suit.PropVal) - 1
		}
		buffs = append(buffs, suit.PropVal[idx])
	}
	return buffs
}
