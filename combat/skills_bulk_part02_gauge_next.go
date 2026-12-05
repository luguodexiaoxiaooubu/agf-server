package combat

func init() {
	SkillAllRegisterPartition("bulk_part02_gauge_next", skillsBulkPart02GaugeNextRules)
}

func skillsBulkPart02GaugeNextRules(key SkillFWSkillKey, _ CombatSkill) (SkillAllRule, bool) {
	if key.Space != SkillFWSpaceSkillOverview {
		return SkillAllRule{}, false
	}
	switch key.ID {
	case 15003703:
		// The L1-L3/L5 clauses remain owned by t103. The exact L4 I18n cell has
		// split damage wording, so t103 rejects the whole sentence.
		if key.Level == 4 {
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:    skillAllPart02I18nEvidence(15003703, 4, "同时推进自身行动条50%"),
				Phase:     "after-action",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpGauge,
				Value:     SkillAllValue{Basis: "flat", Numerator: 500, Denominator: 1},
			}}}, true
		}
	case 15012702:
		if key.Level < 1 || key.Level > 8 {
			return SkillAllRule{}, false
		}
		stateID, _, _ := representativeStateForItemShowWithHint(50999701, nil)
		if stateID <= 0 {
			return SkillAllRule{}, false
		}
		shields := []int64{80, 80, 100, 100, 100, 100, 120, 120}
		cooldowns := []int32{3, 3, 3, 3, 2, 2, 2, 2}
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:       skillAllPart02I18nEvidence(15012702, key.Level, "自身受到群体攻击时，为全体己方目标赋予防护罩，持续2回合"),
			Phase:        "event",
			Event:        "hit",
			OwnerRole:    "target",
			Audience:     "allies",
			Condition:    SkillAllCondition{Subject: "self", Kind: "normal-group-attack"},
			Chance:       1000,
			Action:       SkillFWOpApplyStatus,
			StateID:      stateID,
			Value:        SkillAllValue{Basis: "actor-maxhp", Numerator: shields[key.Level-1], Denominator: 1000},
			Duration:     2,
			Cooldown:     cooldowns[key.Level-1],
			TriggerClock: "round",
		}}}, true
	}
	return SkillAllRule{}, false
}
