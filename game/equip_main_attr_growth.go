package game

// ============================================================================
// 装备主词条强化成长（t6）
//
// 数据来源与授权（用户 m00307 / m00331，队长 m00308 更正）：
//  1. 6★ 成长表是用户给出的【显式权威表】，覆盖 0..15 全档；实现以查表为唯一数据源，
//     公式 floor(base*(4+L)/4) 只作校验/回归，【不得】用公式生成覆盖表值。
//  2. 【例外不可抹平】HP L13=2597、SPD L13=30、攻/防/命中% L1=13 三处取表值，
//     与 floor 公式(2596/29/12) 差 1，属用户表权威值。
//  3. L15 = base*5（不是 floor(base*19/4)）。
//  4. 暴伤 cMul 用户仅给 L0=11 / L10=38 / L11=41 / L15=55，其余档按同一分段比例补全
//     （用户 m00331 确认）。
//  5. 生命%(hpVary) 与 状态抵抗%(res) 6★ 序列用户未单列，按 m00331 约定采用
//     【公共百分比序列】（与攻%/防%/命中% 同列）。
//  6. 1~5★ 按与 6★ 同比例补全（m00331 确认，非官方逐星数据）：
//     floor(base*(4+L)/4)，L15 = base*5。
//
// 量纲（已实证，见 docs/agent_cache/module_notes/equip_mainattr_growth_6star_contract.md §1.1）：
//   - 速度：×1000（client_dump/lua/Common/Utility.lua:1603-1625 按 /1000 显示）
//   - 百分比类（crit/cMul/acc/res/atkVary/defVary/hpVary）：×10（:1551 value*0.001*100）
//   - atk/def/hp：原值
//
// 图标档位（t6 前置核查，模块笔记 §7）：合法域实测 {1..5}（client_dump/lua/Init/ResConst.lua
// 17253-17297），阈值来自 SystemconfigData_Xls 99900118 data2 = [3,6,10,15]；
// tier(L) = 1 + count{t <= L}，L=0 -> 1，L=15 -> 5，单调不减。
// 本文件只提供纯函数；阈值由调用方从配表读取后传入，避免二次硬编码。
// ============================================================================

// MainAttrMaxLevel 装备强化等级上限（SystemconfigData_Xls 99900053 data1 = 15）。
// 仅作公式/表边界常量；运行时上限判定仍走 handler 的 equipMaxIntensifyLevel。
const MainAttrMaxLevel int32 = 15

// mainAttrGrowthPublicPercent 公共百分比序列（攻%/防%/生命%/命中%/抵抗% 共用，
// 用户 m00307 明确给出；m00331 确认也适用于生命%与状态抵抗%）。
var mainAttrGrowthPublicPercent = [16]int32{10, 13, 15, 17, 20, 22, 25, 27, 30, 32, 35, 37, 40, 42, 45, 50}

// mainAttrGrowth6Star 6★ 显式权威成长表（展示量纲，下标 = 强化等级 0..15）。
var mainAttrGrowth6Star = map[int32][16]int32{
	RandomMainAttrAtk:  {125, 156, 187, 218, 250, 281, 312, 343, 375, 406, 437, 468, 500, 531, 562, 625},
	RandomMainAttrHp:   {611, 763, 916, 1069, 1222, 1374, 1527, 1680, 1833, 1985, 2138, 2291, 2444, 2597, 2749, 3055},
	RandomMainAttrDef:  {70, 87, 105, 122, 140, 157, 175, 192, 210, 227, 245, 262, 280, 297, 315, 350},
	RandomMainAttrSpd:  {7, 8, 10, 12, 14, 15, 17, 19, 21, 22, 24, 26, 28, 30, 31, 35},
	RandomMainAttrCrit: {9, 11, 13, 15, 18, 20, 22, 24, 27, 29, 31, 33, 36, 38, 40, 45},
}

// mainAttrGrowth6StarCMul 暴伤 6★ 的显式档位（用户只给这 4 档），其余档按公式补全。
var mainAttrGrowth6StarCMul = map[int32]int32{0: 11, 10: 38, 11: 41, 15: 55}

// MainAttrIntensifyDefaultThresholds 图标/档位阈值的兜底值（= 99900118.data2）。
// 生产路径必须优先从配表读取后传入，本常量只用于缺行兜底与单测。
var MainAttrIntensifyDefaultThresholds = []int32{3, 6, 10, 15}

// mainAttrGrowthDisplayBase 取某星级某枚举的【展示量纲】基础值（用户 m00275 表）。
func mainAttrGrowthDisplayBase(star, enum int32) (int32, bool) {
	row, ok := randomMainAttrBaseByStar[clampRandomMainAttrStar(star)]
	if !ok {
		return 0, false
	}
	v, ok := row[enum]
	if !ok || v <= 0 {
		return 0, false
	}
	return v, true
}

// isPercentMainAttr 报告枚举是否走百分比量纲（×10）。
func isPercentMainAttr(enum int32) bool {
	switch enum {
	case RandomMainAttrCrit, RandomMainAttrCMul, RandomMainAttrAcc, RandomMainAttrRes,
		RandomMainAttrAtkVary, RandomMainAttrDefVary, RandomMainAttrHpVary:
		return true
	}
	return false
}

// MainAttrGrowthDisplayValue 返回某星级、某枚举、某强化等级的【展示值】（未换算量纲）。
//
// 优先级：6★ 显式表 > 公式。ok=false 表示该 (star, enum) 无基础值（不在 11 类）。
func MainAttrGrowthDisplayValue(star, enum, level int32) (int32, bool) {
	if level < 0 {
		level = 0
	}
	if level > MainAttrMaxLevel {
		level = MainAttrMaxLevel
	}
	base, ok := mainAttrGrowthDisplayBase(star, enum)
	if !ok {
		return 0, false
	}
	// 6★：显式表优先（含 cMul 的 4 个显式档；公共百分比列共用一条序列）
	if clampRandomMainAttrStar(star) == 6 {
		switch enum {
		case RandomMainAttrAcc, RandomMainAttrRes, RandomMainAttrAtkVary,
			RandomMainAttrDefVary, RandomMainAttrHpVary:
			return mainAttrGrowthPublicPercent[level], true
		case RandomMainAttrCMul:
			if v, ok := mainAttrGrowth6StarCMul[level]; ok {
				return v, true
			}
		default:
			if row, ok := mainAttrGrowth6Star[enum]; ok {
				return row[level], true
			}
		}
	}
	// 其余（1~5★ 全部档、6★ 未显式给出的档）：同一分段比例（m00331 补全约定）
	if level >= MainAttrMaxLevel {
		return base * 5, true
	}
	return base * (4 + level) / 4, true
}

// MainAttrGrowthValue 返回某星级、某枚举、某强化等级的【存储值】（已换算量纲）。
func MainAttrGrowthValue(star, enum, level int32) (int32, bool) {
	display, ok := MainAttrGrowthDisplayValue(star, enum, level)
	if !ok {
		return 0, false
	}
	if isPercentMainAttr(enum) {
		return display * 10, true
	}
	if enum == RandomMainAttrSpd {
		return display * 1000, true
	}
	return display, true
}

// MainAttrIntensifyTier 返回强化等级对应的图标档位：1 + count{t <= level}。
//
// thresholds 为空时退回 MainAttrIntensifyDefaultThresholds（生产必须传配表值）：
// 值域恒 ⊆ [1, 1+len(thresholds)]，对 level 单调不减，level=0 恒为 1。
func MainAttrIntensifyTier(level int32, thresholds []int32) int32 {
	if len(thresholds) == 0 {
		thresholds = MainAttrIntensifyDefaultThresholds
	}
	tier := int32(1)
	for _, t := range thresholds {
		if t > 0 && level >= t {
			tier++
		}
	}
	return tier
}
