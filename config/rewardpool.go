package config

// ============================================================================
// t2 主线掉落：RewardpoolData_Xls（服务端掉落骰子表）
//
// 真源纪律：server/data/config/RewardpoolData_Xls.json 由 work/_gen_rewardpool.py
// 从 client_dump/lua/Game/Excel/RewardpoolData_Xls.lua **按 Lua 重建**
// （15417 行 / 3665 个 rewardPool 分组），禁止拷贝损坏的 configs JSON。
//
// 表形态：{ id, rewardPool, type, rewardId, rewardValue, weight, extra }。
//   - rewardPool 是分组键：一次抽取 = 在同组内按 weight 加权随机取一行。
//   - type 是明细行种类标记（实测 0/1/2/3/5，如 5=战姬类；见 RewardpoolData
//     62010001 组），**不是** S2C Reward.Type。S2C Type 沿既有约定：
//     货币类 id -> 1，其余 -> 2（见 storage/chapter_chest.go:170）。
//   - 空奖行（rewardId=0，如 21007 组的 weight=91 空行）原样保留，命中即
//     本次无掉落（与客户端预览把 0 行也展开一致）。
//
// 权重算法逐字镜像客户端 Utility.GetRandomByWeight（Utility.lua:15655）：
//   total = sum(weight); r = random(1, total); 遍历相减，r<=0 命中。
// ============================================================================

import (
	"fmt"
	mathrand "math/rand"
	"path/filepath"
	"sort"
)

// RewardPoolConfig 对应 RewardpoolData_Xls 的一行。
type RewardPoolConfig struct {
	ID          int32 `json:"id"`
	PoolID      int32 `json:"rewardPool"`
	Type        int32 `json:"type"`
	RewardID    int32 `json:"rewardId"`
	RewardValue int32 `json:"rewardValue"`
	Weight      int32 `json:"weight"`
	Extra       int32 `json:"extra"`
}

func (m *ConfigManager) loadRewardPoolTablesLocked(dir string) error {
	rows := map[int32]*RewardPoolConfig{}
	if err := loadJSONMap(filepath.Join(dir, "RewardpoolData_Xls.json"), &rows); err != nil {
		return fmt.Errorf("failed to load RewardpoolData: %w", err)
	}
	m.rewardPools = rows
	return m.rebuildRewardPoolGroupsFromRowsLocked()
}

func (m *ConfigManager) rebuildRewardPoolGroupsFromRowsLocked() error {
	rows := m.rewardPools
	if len(rows) == 0 {
		return fmt.Errorf("RewardpoolData is empty: 2003 drop rolls have no ground truth")
	}
	groups := make(map[int32][]*RewardPoolConfig)
	for _, r := range rows {
		if r == nil || r.PoolID <= 0 {
			continue
		}
		groups[r.PoolID] = append(groups[r.PoolID], r)
	}
	if len(groups) == 0 {
		return fmt.Errorf("RewardpoolData has no pool groups: 2003 drop rolls have no ground truth")
	}
	for _, list := range groups {
		sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	}
	m.rewardPoolGroups = groups
	return nil
}

// RewardPoolRowByID 按 RewardpoolData_Xls 行主键 id 精确取一行（3013/3014/3002 自选礼包校验用）。
func (m *ConfigManager) RewardPoolRowByID(rowPK int32) (*RewardPoolConfig, bool) {
	if m == nil || rowPK <= 0 {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.rewardPools[rowPK]
	return r, ok && r != nil
}

// RewardPoolRows 返回掉落池 poolID 的全部明细行（顺序不定，权重抽取与顺序无关）。
// 无此池返回 nil —— 调用方按「该池未配置」处理，不得用幻影行替代。
func (m *ConfigManager) RewardPoolRows(poolID int32) []*RewardPoolConfig {
	if m == nil || poolID <= 0 {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.rewardPoolGroups[poolID]
	if len(src) == 0 {
		return nil
	}
	out := make([]*RewardPoolConfig, len(src))
	copy(out, src)
	return out
}

// randomSingleRollType2Pools 是 ItemlistData_Xls 中 usageRules==1（且非 itemBundleBoxes）
// 的随机单抽宝箱所使用的 type==2 池（如 62000014 三星装备箱、800005 研究密钥补给箱等）。
// 即使单测仅加载 RewardpoolData 而未加载 ItemlistData，仍能准确识别并排除为单抽随机池。
var randomSingleRollType2Pools = map[int32]struct{}{
	800004: {}, 800005: {}, 800006: {}, 800007: {}, 800008: {}, 800009: {},
	800010: {}, 800011: {}, 800015: {}, 800016: {}, 800017: {}, 800018: {},
	800020: {},
	800121: {}, 800122: {}, 800123: {},
	800130: {}, 800131: {}, 800132: {}, 800133: {},
	800140: {}, 800141: {}, 800142: {}, 800143: {},
	62000014: {}, 62000015: {}, 62000016: {},
}

func (m *ConfigManager) isRandomBoxPoolLocked(poolID int32) bool {
	if _, ok := randomSingleRollType2Pools[poolID]; ok {
		return true
	}
	for itemID, list := range m.itemList {
		if list == nil || list.UsageRules != 1 || list.Type == 3 {
			continue
		}
		if _, isBundle := itemBundleBoxes[itemID]; isBundle {
			continue
		}
		for _, pid := range []int32(list.Rewards) {
			if pid == poolID {
				return true
			}
		}
	}
	return false
}

// FixedRewardPoolRows 判定 poolID 是否属于 RewardpoolData_Xls 的 type==2 固定全发池。
//
// 实证口径（RewardpoolData_Xls 3665 组全表核对）：
//   - 全有效行（RewardID > 0 && RewardValue > 0）的 Type 均为 2，且至少存在 1 条有效行
//     （RewardID == 0 为策划模板空槽，如 770041/6880101，固定全发时直接跳过空槽）；
//   - 排除 ItemlistData(usageRules==1 且非整套礼包 itemBundleBoxes) 引用的多行随机单抽宝箱池
//     （如 62000014..62000016 三星装备箱、800004..800020、800121..800143）。
//
// 命中时返回池内全部有效行（按 ID 升序稳定排序）及 true；否则返回 nil, false。
func (m *ConfigManager) FixedRewardPoolRows(poolID int32) ([]*RewardPoolConfig, bool) {
	if m == nil || poolID <= 0 {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.rewardPoolGroups[poolID]
	if len(src) == 0 {
		return nil, false
	}
	valid := make([]*RewardPoolConfig, 0, len(src))
	for _, r := range src {
		if r == nil || r.RewardID <= 0 || r.RewardValue <= 0 {
			continue
		}
		if r.Type != 2 {
			return nil, false
		}
		valid = append(valid, r)
	}
	if len(valid) == 0 {
		return nil, false
	}
	if len(valid) > 1 && m.isRandomBoxPoolLocked(poolID) {
		return nil, false
	}
	sort.Slice(valid, func(i, j int) bool { return valid[i].ID < valid[j].ID })
	return valid, true
}

// RollRewardPool 在池内做一次加权随机抽取（镜像 GetRandomByWeight）。
//
// 返回命中的明细行；命中空奖行（rewardId=0）时同样返回该行，由调用方视为空。
// 池不存在 / 全员权重<=0 时 ok=false。
func (m *ConfigManager) RollRewardPool(poolID int32, rnd *mathrand.Rand) (row *RewardPoolConfig, ok bool) {
	rows := m.RewardPoolRows(poolID)
	if len(rows) == 0 || rnd == nil {
		return nil, false
	}
	var total int64
	for _, r := range rows {
		if r != nil && r.Weight > 0 {
			total += int64(r.Weight)
		}
	}
	if total <= 0 {
		return nil, false
	}
	// math.random(1, total)：闭区间 1..total。
	r := int64(rnd.Intn(int(total))) + 1
	for _, row := range rows {
		if row == nil || row.Weight <= 0 {
			continue
		}
		r -= int64(row.Weight)
		if r <= 0 {
			return row, true
		}
	}
	return nil, false
}
