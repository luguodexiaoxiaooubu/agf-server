package combat

// Compacted static PART03 complex/conditional/passive rules (100% lossless AST compaction).

func skillsFullPart03ComplexRule(key SkillFWSkillKey, _ CombatSkill) []SkillAllEffect {
	if effs, ok := lookupSkillEffects(skillsFullPart03ComplexTable, key); ok {
		return effs
	}
	if effs, ok := skillsFullPart03Wave2ComplexTable[key]; ok {
		return skillsFullMaterializeEffects(key.ID, key.Level, effs)
	}
	return nil
}

var skillsFullPart03ComplexTable = newSkillCompactTable(embeddedCombatRules().Part03Complex)

// WAVE2_PART03_TABLE_START
var skillsFullPart03Wave2ComplexTable = buildSkillLevelRangeMap(embeddedCombatRules().Part03Wave2Complex)
