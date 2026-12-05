package combat

import "server/config"

const (
	skillsBulkPart01I18n1Hash = "10c924b10b11cb9402e2d83c5885b04e44a5f84b23b8a1640143706edd7573aa"
	skillsBulkPart01I18n3Hash = "e0c62097fe0a8973625cdc128bd20809318b17c8fd4306f798bc82e6cab413f3"
	skillsBulkPart01I18n1     = "client_dump/configs_lua/I18nData_Xls_1.lua"
	skillsBulkPart01I18n3     = "client_dump/configs_lua/I18nData_Xls_3.lua"
)

// skillsBulkPart01EnemyRule owns reviewed clauses from the 159003 enemy
// admission-skill family. The provider runs after config load so each
// Itemshow carrier is resolved through the same active-buff mapping used by
// the normal production chain.
func skillsBulkPart01EnemyRule(key SkillFWSkillKey) (SkillAllRule, bool) {
	if key.Space != SkillFWSpaceEnemy || key.Level != EnemyAdmissionSkillLevel {
		return SkillAllRule{}, false
	}
	switch key.ID {
	case 15900302:
		return skillsBulkPart01EnemyKnockRule(key.ID, skillsBulkPart01I18n1, 6827, "击退目标行动条20%", 200), true
	case 15900323:
		return skillsBulkPart01EnemyKnockRule(key.ID, skillsBulkPart01I18n3, 29559, "击退目标行动条20%", 200), true
	case 15900307:
		return skillsBulkPart01EnemyKnockRule(key.ID, skillsBulkPart01I18n1, 6842, "击退目标行动条30%", 300), true
	case 15900311:
		return skillsBulkPart01Enemy15900311Rule(key), true
	case 15900318:
		return skillsBulkPart01Enemy15900318Rule(key), true
	case 15900319:
		return skillsBulkPart01Enemy15900319Rule(key), true
	default:
		return SkillAllRule{}, false
	}
}

func skillsBulkPart01Source(path string, line int32, hash string, overview int32, clause string) SkillFWSourceRef {
	return SkillFWSourceRef{
		Kind:                  SkillFWSrcI18nExact,
		Path:                  path + ":" + itoa32(line) + " Skilloverview_lv1Desc_" + itoa32(overview) + ":" + clause,
		Hash:                  hash,
		Version:               "client I18n exact key, 2026-11-17 catalog",
		ExtractionTime:        "unknown",
		ModifiedStatus:        "unknown",
		AdoptedInterpretation: clause,
		State:                 SkillFWEvVerified,
	}
}

func skillsBulkPart01EnemyKnockRule(overview int32, path string, line int32, clause string, permille int64) SkillAllRule {
	return SkillAllRule{Effects: []SkillAllEffect{{
		Source:    skillsBulkPart01Source(path, line, skillsBulkPart01I18nHash(path), overview, clause),
		Phase:     "after-action",
		Audience:  "enemies",
		Condition: SkillAllCondition{Subject: "self", Kind: "always"},
		Chance:    1000,
		Action:    SkillFWOpGauge,
		Value:     SkillAllValue{Basis: "flat", Numerator: -permille, Denominator: 1},
		Replaces:  "cast-enemy-knock",
	}}}
}

func skillsBulkPart01I18nHash(path string) string {
	if path == skillsBulkPart01I18n3 {
		return skillsBulkPart01I18n3Hash
	}
	return skillsBulkPart01I18n1Hash
}

func skillsBulkPart01ActiveSpec(overview, level, itemShow int32) (ActiveBuffSpec, bool) {
	for _, spec := range ActiveBuffSpecsForSkill(overview, level) {
		if spec.ItemShowID == itemShow && spec.StateID > 0 {
			return spec, true
		}
	}
	return ActiveBuffSpec{}, false
}

func skillsBulkPart01LacksInfluence(itemShow int32) (SkillAllCondition, bool) {
	wantDebuff := true
	stateID, _, _ := representativeStateForItemShowWithHint(itemShow, &wantDebuff)
	if stateID <= 0 {
		return SkillAllCondition{}, false
	}
	state, ok := config.GetConfigManager().GetBuffState(stateID)
	if !ok || state == nil || state.Influence == 0 {
		return SkillAllCondition{}, false
	}
	return SkillAllCondition{Subject: "self", Kind: "lacks-influence", Value: state.Influence}, true
}

func skillsBulkPart01ApplyStatus(source SkillFWSourceRef, phase, audience string, condition SkillAllCondition, chance int32, stateID, duration int32, debuff bool, replaces string) SkillAllEffect {
	return SkillAllEffect{
		Source:    source,
		Phase:     phase,
		Audience:  audience,
		Condition: condition,
		Chance:    chance,
		Action:    SkillFWOpApplyStatus,
		StateID:   stateID,
		Duration:  duration,
		Debuff:    debuff,
		Replaces:  replaces,
	}
}

func skillsBulkPart01Enemy15900311Rule(key SkillFWSkillKey) SkillAllRule {
	knock := skillsBulkPart01EnemyKnockRule(key.ID, skillsBulkPart01I18n1, 6854, "击退全体目标行动条20%", 200)
	knock.Effects = append(knock.Effects,
		SkillAllEffect{
			Source:    skillsBulkPart01Source(skillsBulkPart01I18n1, 6854, skillsBulkPart01I18n1Hash, key.ID, "并增加自身行动条50%"),
			Phase:     "after-action",
			Audience:  "self",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpGauge,
			Value:     SkillAllValue{Basis: "flat", Numerator: 500, Denominator: 1},
		},
	)
	return knock
}

func skillsBulkPart01Enemy15900318Rule(key SkillFWSkillKey) SkillAllRule {
	condition, ok := skillsBulkPart01LacksInfluence(50999202)
	if !ok {
		return SkillAllRule{}
	}
	unrecoverable, ok := skillsBulkPart01ActiveSpec(key.ID, key.Level, 50999606)
	if !ok {
		return SkillAllRule{}
	}
	unbuffable, ok := skillsBulkPart01ActiveSpec(key.ID, key.Level, 50999605)
	if !ok {
		return SkillAllRule{}
	}
	source := skillsBulkPart01Source(skillsBulkPart01I18n1, 6875, skillsBulkPart01I18n1Hash, key.ID, "若自身不处于防御力下降状态，则额外对全体目标造成不可恢复和不可强化状态，持续2回合")
	return SkillAllRule{Effects: []SkillAllEffect{
		skillsBulkPart01ApplyStatus(source, "after-state", "enemies", condition, 1000, unrecoverable.StateID, 2, true, "active-state:"+itoa32(unrecoverable.StateID)),
		skillsBulkPart01ApplyStatus(source, "after-state", "enemies", condition, 1000, unbuffable.StateID, 2, true, "active-state:"+itoa32(unbuffable.StateID)),
	}}
}

func skillsBulkPart01Enemy15900319Rule(key SkillFWSkillKey) SkillAllRule {
	condition, ok := skillsBulkPart01LacksInfluence(50999202)
	if !ok {
		return SkillAllRule{}
	}
	stun, ok := skillsBulkPart01ActiveSpec(key.ID, key.Level, 50999602)
	if !ok {
		return SkillAllRule{}
	}
	source := skillsBulkPart01Source(skillsBulkPart01I18n1, 6878, skillsBulkPart01I18n1Hash, key.ID, "若自身不处于防御力下降状态，则额外对全体目标造成眩晕状态，持续1回合")
	return SkillAllRule{Effects: []SkillAllEffect{
		skillsBulkPart01ApplyStatus(source, "after-state", "enemies", condition, 1000, stun.StateID, 1, true, "active-state:"+itoa32(stun.StateID)),
	}}
}
