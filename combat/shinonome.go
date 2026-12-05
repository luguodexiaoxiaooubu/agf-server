package combat

import (
	"math"

	"server/config"
)

// 赤鬼东云「内敛之鬼」（SkilloverviewData 15003802，isPassive=1，skillPos=2）的战斗内实现。
//
// 【原版逐级原文】work/device_lua_all/I18nData_Xls.lua:22721-22726（lv1..lv6）：
//
//	东云的攻击将不会触发暴击，自身每 1% 暴击率提高 X% 攻击力，
//	每 1% 暴击伤害提高 Y% 攻击力，该效果在任意目标回合开始时刷新。
//	自身暴击抗性提高 80%。
//
// 三件事分别落在：
//  1. 「不会触发暴击」→ CombatFighter.CritForbidden（消费点 engine_skill.go 的暴击掷骰）；
//  2. 「按暴击率/暴伤提高攻击力」→ CombatFighter.CritConvAtkPctMilli，由
//     EffectiveAtk 乘进攻击力；**刷新是覆盖写**，不是叠加写，因此重复刷新不会叠乘；
//  3. 「暴击抗性提高80%」→ CombatFighter.CritResPassivePermyriad，由 EffectiveCritRes 加和。
//
// 【为什么不做成 buff】配表里这条被动只有 BuffstateData 标记位（5003821x/50038220，
// bsInfluence 20101/1026），没有任何数值列，做成 buff 只能凭空调值；而它是**派生量**
// （随暴击率/暴伤属性变化而重算），与 rankAuraMods 同类，走私有派生字段更贴合语义：
// 既不进 f.Buffs 污染下发列表，也不会与同名真实 buff 走「同名刷新」互相覆盖。
//
// 【转换基准】刷新瞬间读 EffectiveCrit（含 buff，万分比）与 EffectiveCritMul（含 buff，
// 千分比）：文案说「自身暴击率属性和暴击伤害属性」，包含临时加成，但**只在刷新时**取一次，
// 中途加的临时 buff 不会立刻改变攻击力，而是等下一次「任意目标回合开始」再刷新 ——
// 这正是「该效果在任意目标回合开始时刷新」的语义。

// critConvertPassiveLevel 返回该单位身上「内敛之鬼」被动的技能等级（1..6）。
// 找不到该被动时返回 (0, false)。
func critConvertPassiveLevel(f *CombatFighter) (int32, bool) {
	if f == nil || len(f.Skills) == 0 {
		return 0, false
	}
	for _, sk := range f.Skills {
		if sk == nil || !sk.IsPassive || sk.OverviewID != config.ShinonomePassiveOverviewID {
			continue
		}
		lv := sk.SkillLevel
		if lv < 1 {
			lv = 1
		}
		return lv, true
	}
	return 0, false
}

// initCritPassivesLocked 在构建期（以及换波重挂被动时）按技能表初始化被动状态。
// 没有该被动时显式清零，保证「合成单位/其它战姬」不会被上一场残留污染。
// 调用方必须已持有 e.mu。
func (e *CombatEngine) initCritPassivesLocked(f *CombatFighter) {
	if f == nil {
		return
	}
	lv, ok := critConvertPassiveLevel(f)
	// t54：被动暴击抗性改为**多来源合成**（本字段只有一份，谁都不能覆盖别人）：
	//   ① 赤鬼东云「内敛之鬼」  +80%（config.ShinonomeCritResPermyriad = 8000）
	//   ② 15006482「生存本能」  +30%（supplement_t54.go，原文解析 → 3000）
	// 合成方式是**每次重算覆盖写**（不是累加写），因此换波重挂 / 复活重挂 / 任意次
	// 重复初始化都幂等；没有任一来源时显式清零，绝不残留上一场/上一形态的值。
	if !ok {
		// t114 G5：15014302「攻击将不会触发暴击」（与东云同消费点）+ 常驻攻击加成。
		f.CritForbidden = t12SkillByOverview(f, t114NoCritIDs[0]) != nil
		t114ApplyNoCritPassiveLocked(f)
		f.CritConvAtkPctMilli = 0
		// b3-lane03：15006402「自身暴击率**和**暴击抗性上升 N%」的**两半**。
		// 抗性那一半不能只靠 t54：t54 的模板是「自身暴击抗性提升N%」（15006482 周回的措辞），
		// 对本句实测零命中 ⇒ 15006402 的抗性此前同样缺失。两半按同一数值分别加和。
		f.CritResPassivePermyriad = t54CritResPassivePermyriad(f) + b3L03CritResPassivePermyriad(f)
		// 与抗性同一点覆盖写，因此换波重挂/复活重挂/重复初始化都幂等，不残留上一场值。
		f.CritRatePassivePermyriad = b3L03CritRatePassivePermyriad(f) + plainCritPassivePermyriad(f)
		return
	}
	f.CritForbidden = true
	f.CritResPassivePermyriad = config.ShinonomeCritResPermyriad() + t54CritResPassivePermyriad(f) + b3L03CritResPassivePermyriad(f)
	f.CritRatePassivePermyriad = b3L03CritRatePassivePermyriad(f) + plainCritPassivePermyriad(f)
	e.refreshCritConversionLocked(f, lv)
}

// refreshCritConversionsLocked 刷新双方全体持有者的转换值（「任意目标回合开始时刷新」）。
// 调用方必须已持有 e.mu。
func (e *CombatEngine) refreshCritConversionsLocked() {
	for _, m := range []map[int32]*CombatFighter{e.Players, e.Enemies} {
		for _, f := range m {
			if f == nil || f.IsDead {
				continue
			}
			lv, ok := critConvertPassiveLevel(f)
			if !ok {
				continue
			}
			e.refreshCritConversionLocked(f, lv)
		}
	}
}

// RefreshCritConversions 是 refreshCritConversionsLocked 的加锁入口（供 6019/换波等外部路径使用）。
func (e *CombatEngine) RefreshCritConversions() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.refreshCritConversionsLocked()
}

// refreshCritConversionLocked 重算单个单位的攻击转换值（覆盖写，天然不叠加）。
// 调用方必须已持有 e.mu。
func (e *CombatEngine) refreshCritConversionLocked(f *CombatFighter, lv int32) {
	if f == nil {
		return
	}
	rate, dmgRate, ok := config.ShinonomeConversion(lv)
	if !ok {
		f.CritConvAtkPctMilli = 0
		return
	}
	// 万分比 ⇒ 百分点：Crit=1200 表示 12%。
	critPct := float64(f.EffectiveCrit()) / 100.0
	critDmgPermille := float64(f.EffectiveCritMul())
	var critDmgPct float64
	if config.ShinonomeCritDmgCountsBase() {
		// 千分比 ⇒ 百分点：1500 ⇒ 150%（含基值的总倍率）。
		critDmgPct = critDmgPermille / 10.0
	} else {
		// 仅增量：1500 ⇒ 50%。
		critDmgPct = (critDmgPermille - 1000.0) / 10.0
		if critDmgPct < 0 {
			critDmgPct = 0
		}
	}
	bonusPct := critPct*rate + critDmgPct*dmgRate
	if bonusPct < 0 {
		bonusPct = 0
	}
	// 单位：百分比×1000（1% = 1000），整数毫百分点足够精度且便于断言。
	f.CritConvAtkPctMilli = int32(math.Round(bonusPct * 1000.0))
}
