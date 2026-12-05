package config

// 赤鬼东云「内敛之鬼」（SkilloverviewData 15003802）暴击转换被动的数值来源。
//
// 【数值真源】work/device_lua_all/I18nData_Xls.lua:22721-22726（lv1..lv6 逐级原文）：
//
//	东云的攻击将不会触发暴击，自身每 1% 暴击率提高 X% 攻击力，
//	每 1% 暴击伤害提高 Y% 攻击力，该效果在任意目标回合开始时刷新。
//	自身暴击抗性提高 80%。
//
//	lv1 0.20/0.10  lv2 0.21/0.11  lv3 0.22/0.12
//	lv4 0.23/0.13  lv5 0.24/0.14  lv6 0.25/0.15
//
// 【为什么不读 SkilloverviewData.lvNPassive】服务端该列的两行载荷
// （50038210..50038215 / 50038220）是 BuffstateData 标记位：
//   - 5003821x 的 bsInfluence = 20101（特殊标记，配表没有任何数值列）
//   - 50038220 的 bsInfluence = 1026（暴击抗性上升，同样没有列保存 80%）
//
// 配表里不存在「转化率」结构化列 ⇒ 数值只能取客户端逐级原文，逐级表见下。
const (
	ShinonomePassiveOverviewID int32 = 15003802

	// shinonomeCritResPermyriad = 文案「自身暴击抗性提高80%」。
	// 刻度与 combat.EffectiveCritRes 一致（万分比）⇒ +80% = 8000。
	shinonomeCritResPermyriad int32 = 8000
)

// shinonomeRatePct / shinonomeDmgPct 是 lv1..lv6 的逐级转化率（单位：百分比/每 1% 属性）。
var (
	shinonomeRatePct = [6]float64{0.20, 0.21, 0.22, 0.23, 0.24, 0.25}
	shinonomeDmgPct  = [6]float64{0.10, 0.11, 0.12, 0.13, 0.14, 0.15}
)

// ShinonomeConversion 返回 lv 级「每 1% 暴击率 / 每 1% 暴击伤害」的转化率（百分比）。
// 等级超出 1..6 时夹取到端点（配表 maxLevel=6）；lv<=0 返回 ok=false。
func ShinonomeConversion(lv int32) (perCritPct, perDmgPct float64, ok bool) {
	if lv <= 0 {
		return 0, 0, false
	}
	if lv > 6 {
		lv = 6
	}
	return shinonomeRatePct[lv-1], shinonomeDmgPct[lv-1], true
}

// ShinonomeCritResPermyriad 返回被动提供的暴击抗性加成（万分比刻度，8000 = +80%）。
func ShinonomeCritResPermyriad() int32 { return shinonomeCritResPermyriad }

// ShinonomeCritDmgCountsBase 决定「1% 暴击伤害」里的暴击伤害取总倍率还是增量。
//
// 【未证项】文案只写「每 1% 暴击伤害」，没有说明 1.5 倍是按 150%（含基值）
// 还是 50%（仅增量）计入。当前按**含基值**（CritMul/10，1500 ⇒ 150%）实现，
// 因为同名的面板属性通常显示总倍率；若后续实机取证为增量口径，只改这一个开关
// （combat 侧按返回值切换），不得改其它常量化凑数。
func ShinonomeCritDmgCountsBase() bool { return true }
