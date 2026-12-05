package combat

func init() {
	SkillAllRegisterPartition("full_skills_20261118_part02", skillsFullPart02Rules)
}

func skillsFullPart02Rules(key SkillFWSkillKey, sk CombatSkill) (SkillAllRule, bool) {
	if key.ID < 15007604 || key.ID > 15014403 {
		return SkillAllRule{}, false
	}
	if key.Space != SkillFWSpaceSkillOverview && key.Space != SkillFWSpaceEnemy {
		return SkillAllRule{}, false
	}
	if !skillsFullPart02AdmitsKey(key) {
		return SkillAllRule{}, false
	}
	var merged []SkillAllEffect
	if effs, ok := skillsFullPart02VerifiedTable[key]; ok && len(effs) > 0 {
		merged = append(merged, skillsFullMaterializeEffects(key.ID, key.Level, effs)...)
	}
	if effs, ok := skillsFullPart02ComplexRule(key, sk); ok && len(effs) > 0 {
		merged = append(merged, effs...)
	}
	if len(merged) == 0 && key.Space == SkillFWSpaceEnemy && key.Level == 1 && phase3EnemyOverviewFallbackIDs[key.ID] {
		ovKey := SkillFWSkillKey{Space: SkillFWSpaceSkillOverview, ID: key.ID, Level: 1}
		if effs, ok := skillsFullPart02VerifiedTable[ovKey]; ok && len(effs) > 0 {
			merged = append(merged, skillsFullMaterializeEffects(ovKey.ID, ovKey.Level, effs)...)
		}
		if effs, ok := skillsFullPart02ComplexRule(ovKey, sk); ok && len(effs) > 0 {
			merged = append(merged, effs...)
		}
	}
	if len(merged) == 0 {
		return SkillAllRule{}, false
	}
	if skillAllPriorPartitionClaims(key, sk) {
		return SkillAllRule{}, false
	}
	return SkillAllRule{Effects: merged}, true
}

func skillsFullPart02AdmitsKey(key SkillFWSkillKey) bool {
	if key.ID < 15007604 || key.ID > 15014403 {
		return false
	}
	switch key.Space {
	case SkillFWSpaceSkillOverview:
		maxLv := SkillFWLiveMaxLevel(key.ID, false)
		if maxLv <= 0 {
			maxLv = 1
		}
		if key.Level < 1 || key.Level > maxLv {
			return false
		}
		if _, ok := skillsFullPart02VerifiedTable[key]; ok {
			return true
		}
		_, ok := skillsFullPart02ComplexTable[key]
		return ok
	case SkillFWSpaceEnemy:
		if key.Level != 1 {
			return false
		}
		if _, ok := skillsFullPart02VerifiedTable[key]; ok {
			return true
		}
		if _, ok := skillsFullPart02ComplexTable[key]; ok {
			return true
		}
		if phase3EnemyOverviewFallbackIDs[key.ID] {
			ovKey := SkillFWSkillKey{Space: SkillFWSpaceSkillOverview, ID: key.ID, Level: 1}
			if _, ok := skillsFullPart02VerifiedTable[ovKey]; ok {
				return true
			}
			_, ok := skillsFullPart02ComplexTable[ovKey]
			return ok
		}
		return false
	default:
		return false
	}
}

var skillsFullPart02VerifiedTable = buildSkillLevelRangeMap(embeddedCombatRules().Part02Verified)
