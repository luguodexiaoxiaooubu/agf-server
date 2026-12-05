package combat

// skillsBulkPart03SelfGainProbabilityRules is the exact authoring table for
// PART03 clauses shaped as "when self has a gain, raise this state's chance by
// N percentage points". The table stores the source probability and the bonus,
// while the actual clause predicate is evaluated at the live cast boundary.
//
// The admitted rows are:
//
// 15401504 (沙耶香S1科技3), Desc2 50999202:
//
//	有 60/60/65/65/75/75% 的概率造成〈防御力下降〉状态...
//	自身处于增益状态时，造成〈防御力下降〉状态的概率提升 25%。
//
// 15405101, Desc2 50451110 (Itemshow "裂电激雷"):
//
//	有 50/50/50/70/70/70% 概率对目标造成〈裂电激雷〉状态，持续 2 回合。
//	自身处于增益状态时，〈裂电激雷〉的发生概率提升 30%。
//
// The shared active-state pipeline already resolves each state, duration,
// resistance and application. This file changes only Probability immediately
// before that pipeline's roll, and only when the caster already holds a real
// Type==1 Buffstate.
var skillsBulkPart03SelfGainProbabilityRules = map[int32]map[int32]bulkPart03SelfGainProbabilityRule{
	15401504: {
		1: {ItemShowID: 50999202, Base: 60, Bonus: 25},
		2: {ItemShowID: 50999202, Base: 60, Bonus: 25},
		3: {ItemShowID: 50999202, Base: 65, Bonus: 25},
		4: {ItemShowID: 50999202, Base: 65, Bonus: 25},
		5: {ItemShowID: 50999202, Base: 75, Bonus: 25},
		6: {ItemShowID: 50999202, Base: 75, Bonus: 25},
	},
	15405101: {
		1: {ItemShowID: 50451110, Base: 50, Bonus: 30},
		2: {ItemShowID: 50451110, Base: 50, Bonus: 30},
		3: {ItemShowID: 50451110, Base: 50, Bonus: 30},
		4: {ItemShowID: 50451110, Base: 70, Bonus: 30},
		5: {ItemShowID: 50451110, Base: 70, Bonus: 30},
		6: {ItemShowID: 50451110, Base: 70, Bonus: 30},
	},
}

type bulkPart03SelfGainProbabilityRule struct {
	ItemShowID int32
	Base       int32
	Bonus      int32
}

// skillsBulkPart03ApplySelfGainProbability changes only the matching spec's
// probability when the caster has a real gain. Without a gain, an unknown level,
// a different item, or a non-positive parsed probability, the slice is returned
// unchanged so existing fail-open behavior remains intact.
func skillsBulkPart03ApplySelfGainProbability(actor *CombatFighter, overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	levels, ok := skillsBulkPart03SelfGainProbabilityRules[overviewID]
	if !ok {
		return specs
	}
	rule, ok := levels[level]
	if !ok || actor == nil || !t216HasBuffState(actor) {
		return specs
	}
	for i := range specs {
		if specs[i].ItemShowID != rule.ItemShowID || specs[i].Probability <= 0 {
			continue
		}
		// The base is part of the exact-level source row. Keeping the parsed value
		// when it differs prevents this narrow correction from hiding a future
		// parser/configuration regression.
		if int32(specs[i].Probability) != rule.Base {
			continue
		}
		specs[i].Probability = clampPct(rule.Base + rule.Bonus)
	}
	return specs
}
