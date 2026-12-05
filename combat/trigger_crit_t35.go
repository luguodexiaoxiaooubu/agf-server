package combat

import "regexp"

// t35 F9 暴击时点子句（RESIDUAL_TRIGGERS.md §6 第 3 组）：
//
//	15106601 / 15106697「对单体敌方目标造成伤害，暴击时推进自身行动条20%」
//
// 与 t12 族 F（15006402）同一原语，但用独立表与独立正则，避免改动 t12 已过审链路。
var t35CritProceedOverview = []int32{15106601, 15106697}

// t35AllyCritCDReduce 115000004「己方目标触发暴击时为自身减少技能冷却1回合」。
const t35AllyCritCDReduce int32 = 115000004

var reT35CritProceed = regexp.MustCompile(`暴击时推进自身行动条\s*(\d{1,3})\s*%`)

// t35OnCritTriggerLocked 施放发生暴击时推进自身行动条（一次施放最多一次，逐技能按原文百分比）。
func (e *CombatEngine) t35OnCritTriggerLocked(actor *CombatFighter, castCritOccurred bool) {
	if e == nil || actor == nil || actor.IsDead || !castCritOccurred {
		return
	}
	for _, ov := range t35CritProceedOverview {
		sk := t12SkillByOverview(actor, ov)
		if sk == nil || sk.SkillLevel <= 0 {
			continue
		}
		pct, ok := t12MatchInt(ov, sk.SkillLevel, reT35CritProceed)
		if !ok || pct <= 0 || pct > 100 {
			continue
		}
		e.addProceedingLocked(actor, float32(pct)/100.0)
	}

	// F9 第 10 组：115000004「己方目标触发暴击时为自身减少技能冷却1回合」
	// 「为自身」= 持有该技能的单位自己；「己方目标」含触发者本人，按 actor.Side 取同侧。
	allies := e.teamForSideLocked(actor.Side)
	for _, pos := range combatPositions() {
		f := allies[pos]
		if f == nil || f.IsDead {
			continue
		}
		if t12SkillByOverview(f, t35AllyCritCDReduce) != nil {
			t12ReduceAllCooldownsLocked(f, 1)
		}
	}
}
