package combat

import "strings"

// B04: 15981803 "双子白变黑" has a complete semantic sentence only in the
// exact-level I18n row. Its server-side lv1Desc is the short title "双子白变黑".
// Keep this effect id/level gated and require both exact clauses before changing
// state, so a missing or divergent row fails closed.
const b04TwinWhiteToBlack int32 = 15981803

func b04TwinWhiteToBlackClauses(sk *CombatSkill) (cleanseAllDebuffs, extraTurn bool) {
	if sk == nil || sk.OverviewID != b04TwinWhiteToBlack || sk.SkillLevel != 1 {
		return false, false
	}
	for _, text := range t144ExactTexts(sk.OverviewID, sk.SkillLevel) {
		cleanseAllDebuffs = cleanseAllDebuffs ||
			containsB04Clause(text, "解除自身", "全部", "减益状态")
		extraTurn = extraTurn ||
			containsB04Clause(text, "获得", "追加回合")
	}
	return cleanseAllDebuffs, extraTurn
}

func containsB04Clause(text string, fragments ...string) bool {
	if text == "" {
		return false
	}
	for _, fragment := range fragments {
		if !strings.Contains(text, fragment) {
			return false
		}
	}
	return true
}

// b04TwinWhiteToBlackAfterMorphLocked adds only the proven extra turn after the
// form table has actually been replaced. morphLocked already performs the
// existing all-debuff dispersal and 11002 presentation before form replacement,
// so this helper must not dispatch that action a second time.
func (e *CombatEngine) b04TwinWhiteToBlackAfterMorphLocked(actor *CombatFighter, sk *CombatSkill) {
	cleanseAllDebuffs, extraTurn := b04TwinWhiteToBlackClauses(sk)
	if e == nil || actor == nil || actor.IsDead || !cleanseAllDebuffs || !extraTurn {
		return
	}
	e.t39QueueExtraTurnLocked(actor)
}
