package combat

import "server/skilltext"

func init() {
	SkillAllRegisterPartition("skills_parallel_b02_lowest_speed", skillsParallelB02Rules)
}

// skillsParallelB02Rules moves the exact 15110002/L1 lowest-speed knock into
// the replayable SkillAll path. The parser remains the source of the percentage;
// this provider does not infer the base damage or speed-scaling formula.
func skillsParallelB02Rules(key SkillFWSkillKey, _ CombatSkill) (SkillAllRule, bool) {
	if key.Space != SkillFWSpaceSkillOverview || key.ID != 15110002 || key.Level != 1 {
		return SkillAllRule{}, false
	}
	// Keep the existing rollback switch authoritative when SkillAll is installed.
	// With the switch off no typed rule is compiled, and the t113 fallback also
	// exits before applying the gauge change.
	if t113Disabled() {
		return SkillAllRule{}, false
	}
	pct, selector, ok := skilltext.LowestSpdKnockFor(key.ID, key.Level)
	if !ok || selector != "lowest_spd" || pct <= 0 || pct > 1 {
		return SkillAllRule{}, false
	}
	amount := -int64(pct*1000 + 0.5)
	return SkillAllRule{Effects: []SkillAllEffect{{
		Source: SkillFWSourceRef{
			Kind:           SkillFWSrcI18nExact,
			Path:           "client_dump/configs_lua/I18nData_Xls_1.lua:6405/Skilloverview_lv1Desc_15110002",
			Hash:           "unknown",
			Version:        "device I18n exact index 2026-11-14",
			ModifiedStatus: "unknown",
			State:          SkillFWEvVerified,
		},
		Phase:     "after-action",
		Audience:  "lowest-spd-enemy",
		Condition: SkillAllCondition{Subject: "self", Kind: "normal-action"},
		Chance:    1000,
		Action:    SkillFWOpGauge,
		Value:     SkillAllValue{Basis: "flat", Numerator: amount, Denominator: 1},
		Replaces:  "cast-enemy-knock",
	}}}, true
}

// skillsParallelB02LowestSpeedOpponent is the single selector used by both the
// SkillAll typed path and the t113 compatibility fallback. It reads EffectiveSpd,
// excludes dead/same-side units, and keeps the established position tie-break.
// The original tie rule is unknown, so this preserves the existing engineering
// convention instead of claiming an original behavior.
func skillsParallelB02LowestSpeedOpponent(owner *CombatFighter, fighters []*CombatFighter) *CombatFighter {
	if owner == nil {
		return nil
	}
	var lowest *CombatFighter
	var lowestSpeed int32
	for _, fighter := range fighters {
		if fighter == nil || fighter.IsDead {
			continue
		}
		if (fighter.Side == SideEnemy) == (owner.Side == SideEnemy) {
			continue
		}
		speed := fighter.EffectiveSpd()
		if lowest == nil ||
			speed < lowestSpeed ||
			(speed == lowestSpeed && fighter.Position < lowest.Position) {
			lowest = fighter
			lowestSpeed = speed
		}
	}
	return lowest
}
