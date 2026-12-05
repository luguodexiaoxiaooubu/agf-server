package config

// ============================================================================
// 目标歼灭 B 方案正态掉落（用户最终裁定 t18，非原版规则，不得冒充原版）。
//
// 最终规则：N(0,1)，[-3,3] 等宽分箱。
//   - 同池 n 个配置行（含空奖行）分成 n 个等宽区间
//     [b_i, b_{i+1}]，b_i = -3 + 6*i/n（i = 0..n）；
//   - 每项概率 = 标准正态 CDF 在其区间的质量，两端尾部折入边缘项：
//     首项取 (-∞, b_1]（含左尾 Φ(b_0)），末项取 [b_{n-1}, +∞)（含右尾
//     1-Φ(b_{n-1})），中间项取 Φ(b_{i+1}) - Φ(b_i)；再做归一化（防御性，
//     理论和恒为 1）；
//   - 排序：全部 rewardId=0 空奖移到最左侧，空奖之间保持配表原序；
//     非空奖励严格保持配表原序。配表原序 = 配置行 id 升序（与
//     client_dump/lua/Game/Excel/RewardpoolData_Xls.lua 行序一致，已抽查
//     3010101（90004225/26/27）与 3011003（90010274 起连续升序））；
//   - 无空奖池同样执行（边缘项拿尾部质量）；单项池概率恒为 1；
//     同池在关卡 ServerRewardID 数组重复出现时调用方独立掷骰（本文件无状态）；
//   - 只更换概率选择：rewardValue、装备模板→套装均匀抽取、
//     HasItemShow / 装备守卫 / 支援跳过三道门一律不动；配表权重不修改、
//     不作为概率使用。
//
// 隔离：仅目标歼灭 2003（pve_settle_drops.go counterfeit 分支）与 2013
// （pve_skip.go）调用 RollRewardPoolNormal；全局 RollRewardPool 原样保留，
// 主线 / 资源本 / 数据采集 / 尖塔 / 周 boss / 开箱行为不变。
// ============================================================================

import (
	"math"
	mathrand "math/rand"
	"sort"
)

// 正态分箱区间端点（标准正态 σ 单位）。
const (
	normalBinLo = -3.0
	normalBinHi = 3.0
)

// NormalPhi 是标准正态 CDF：Φ(x) = 0.5*erfc(-x/√2)。
func NormalPhi(x float64) float64 {
	return 0.5 * math.Erfc(-x/math.Sqrt2)
}

// OrderRewardRowsForNormal 是 B 方案排序纯函数（可单测，不读配置）：
// 空奖（rewardId==0）在左（空奖之间 id 升序），随后非空行 id 升序。
// 输入切片不被修改；nil 行被丢弃。
func OrderRewardRowsForNormal(rows []*RewardPoolConfig) []*RewardPoolConfig {
	ordered := make([]*RewardPoolConfig, 0, len(rows))
	for _, r := range rows {
		if r != nil {
			ordered = append(ordered, r)
		}
	}
	if len(ordered) == 0 {
		return nil
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	out := make([]*RewardPoolConfig, 0, len(ordered))
	for _, r := range ordered {
		if r.RewardID == 0 {
			out = append(out, r)
		}
	}
	for _, r := range ordered {
		if r.RewardID != 0 {
			out = append(out, r)
		}
	}
	return out
}

// NormalPoolOrder 返回池内待抽取行的 B 方案顺序（见 OrderRewardRowsForNormal）。
// 返回 nil 表示该池无行。
func (m *ConfigManager) NormalPoolOrder(poolID int32) []*RewardPoolConfig {
	rows := m.RewardPoolRows(poolID)
	if len(rows) == 0 {
		return nil
	}
	return OrderRewardRowsForNormal(rows)
}

// NormalPoolProbs 返回 B 方案顺序下的每项概率（与 NormalPoolOrder 同序）。
// 首项折入左尾、末项折入右尾后归一化；理论和恒为 1。
// ok=false 表示该池无行。
func (m *ConfigManager) NormalPoolProbs(poolID int32) (rows []*RewardPoolConfig, probs []float64, ok bool) {
	rows = m.NormalPoolOrder(poolID)
	if len(rows) == 0 {
		return nil, nil, false
	}
	n := float64(len(rows))
	if len(rows) == 1 {
		return rows, []float64{1}, true
	}
	at := func(i int) float64 {
		return normalBinLo + (normalBinHi-normalBinLo)*float64(i)/n
	}
	probs = make([]float64, len(rows))
	probs[0] = NormalPhi(at(1))
	for i := 1; i < len(rows)-1; i++ {
		probs[i] = NormalPhi(at(i+1)) - NormalPhi(at(i))
	}
	probs[len(rows)-1] = 1 - NormalPhi(at(len(rows)-1))
	var total float64
	for _, p := range probs {
		total += p
	}
	if total > 0 {
		for i := range probs {
			probs[i] /= total
		}
	}
	return rows, probs, true
}

// RollRewardPoolNormal 在目标歼灭专用池上做一次 B 方案正态抽取。
//
// 返回命中的明细行；命中空奖行（rewardId=0）时同样返回该行，由调用方视为空。
// 池无行 / rnd==nil 时 ok=false（与 RollRewardPool 的失败口径一致）。
func (m *ConfigManager) RollRewardPoolNormal(poolID int32, rnd *mathrand.Rand) (row *RewardPoolConfig, ok bool) {
	if rnd == nil {
		return nil, false
	}
	rows, probs, ok := m.NormalPoolProbs(poolID)
	if !ok || len(rows) == 0 {
		return nil, false
	}
	x := rnd.Float64()
	acc := 0.0
	for i := range rows {
		acc += probs[i]
		if x < acc {
			return rows[i], true
		}
	}
	return rows[len(rows)-1], true
}
