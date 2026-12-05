package combat

import "server/config"

func init() {
	SkillAllRegisterPartition("bulk_part02_support_gauge", skillsBulkPart02SupportGaugeRules)
}

// skillsBulkPart02SupportGaugeRules authors pure-support self-gauge clauses that
// t103 cannot own because its source sentence must also contain damage or healing.
func skillsBulkPart02SupportGaugeRules(key SkillFWSkillKey, _ CombatSkill) (SkillAllRule, bool) {
	if key.Space != SkillFWSpaceSkillOverview &&
		!(key.Space == SkillFWSpaceEnemy && (key.ID == 15107404 || key.ID == 15107406)) {
		return SkillAllRule{}, false
	}
	switch key.ID {
	case 15107404:
		if key.Level == 1 {
			return skillsBulkPart02OneGauge(key, 200, "after-action", "self", "", "", SkillAllCondition{Subject: "self", Kind: "always"})
		}
	case 15107406:
		if key.Level == 1 {
			return skillsBulkPart02OneGauge(key, 500, "after-action", "self", "", "", SkillAllCondition{Subject: "self", Kind: "always"})
		}
	case 15401101:
		values := []int64{70, 70, 90, 90, 120, 120}
		if key.Level >= 1 && key.Level <= 6 {
			return skillsBulkPart02OneGauge(key, values[key.Level-1], "after-action", "self", "", "", SkillAllCondition{Subject: "self", Kind: "has-any-gain"})
		}
	case 15402611, 15402612, 15402613, 15402614:
		if key.Level == 1 || key.Level == 2 {
			condition := SkillAllCondition{Subject: "self", Kind: "normal-action", And: &SkillAllCondition{Subject: "self", Kind: "basic-attack"}}
			return skillsBulkPart02OneGauge(key, 150, "event", "self", "after-cast", "actor", condition)
		}
	case 15404101:
		if key.Level >= 1 && key.Level <= 6 {
			condition := SkillAllCondition{Subject: "self", Kind: "normal-action", And: &SkillAllCondition{Subject: "self", Kind: "deflected"}}
			return skillsBulkPart02OneGauge(key, 50, "after-action", "self", "", "", condition)
		}
	case 15404111, 15404112, 15404113, 15404114:
		if key.Level >= 1 && key.Level <= 6 {
			condition := SkillAllCondition{Subject: "self", Kind: "design-single", And: &SkillAllCondition{Subject: "event-actor", Kind: "deflected"}}
			effect := skillsBulkPart02GaugeEffect(key, 100, "event", "self", "hit", "actor-other-ally", condition)
			effect.MaxTriggers = 1
			effect.TriggerClock = "owner-turn"
			baseAcc := int64(-300)
			baseClause := "自身命中率降低 30%"
			if key.ID == 15404113 || key.ID == 15404114 {
				baseAcc = -500
				baseClause = "自身命中率降低 50%"
			}
			effects := []SkillAllEffect{
				effect,
				{Source: skillsFullExactSource(key.ID, key.Level, baseClause), Phase: "event", OwnerRole: "actor", Event: "battle-start", Audience: "self", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 1000, Action: SkillFWOpDeriveAttr, ApplyTag: "s154041-baseacc", AttrEnum: config.BuffAttrAcc, Value: SkillAllValue{Basis: "flat", Numerator: baseAcc, Denominator: 1}},
				{Source: skillsFullExactSource(key.ID, key.Level, "自身普通攻击后叠加提升自身命中率 30%"), Phase: "event", OwnerRole: "actor", Event: "after-cast", Audience: "self", Condition: SkillAllCondition{Subject: "self", Kind: "basic-attack"}, Chance: 1000, Action: SkillFWOpDeriveAttr, ApplyTag: "s154041-stepacc", AttrEnum: config.BuffAttrAcc, Value: SkillAllValue{Basis: "flat", Numerator: 300, Denominator: 1}},
				{Source: skillsFullExactSource(key.ID, key.Level, "自身技能攻击后叠加提升自身命中率 50%"), Phase: "event", OwnerRole: "actor", Event: "after-cast", Audience: "self", Condition: SkillAllCondition{Subject: "self", Kind: "non-basic-attack"}, Chance: 1000, Action: SkillFWOpDeriveAttr, ApplyTag: "s154041-stepacc", AttrEnum: config.BuffAttrAcc, Value: SkillAllValue{Basis: "flat", Numerator: 500, Denominator: 1}},
				{Source: skillsFullExactSource(key.ID, key.Level, "任意目标回合结束时将清除命中率提升效果"), Phase: "event", OwnerRole: "any", Event: "turn-end", Audience: "self", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 1000, Action: SkillFWOpClearDerived, ApplyTag: "s154041-stepacc"},
			}
			return SkillAllRule{Effects: effects}, true
		}
	}
	return SkillAllRule{}, false
}

func skillsBulkPart02OneGauge(key SkillFWSkillKey, value int64, phase, audience, event, ownerRole string, condition SkillAllCondition) (SkillAllRule, bool) {
	return SkillAllRule{Effects: []SkillAllEffect{
		skillsBulkPart02GaugeEffect(key, value, phase, audience, event, ownerRole, condition),
	}}, true
}

func skillsBulkPart02GaugeEffect(key SkillFWSkillKey, value int64, phase, audience, event, ownerRole string, condition SkillAllCondition) SkillAllEffect {
	clause := "推进自身行动条" + itoa32(int32(value/10)) + "%"
	return SkillAllEffect{
		Source:    skillAllPart02I18nEvidence(key.ID, key.Level, clause),
		Phase:     phase,
		Event:     event,
		OwnerRole: ownerRole,
		Audience:  audience,
		Condition: condition,
		Chance:    1000,
		Action:    SkillFWOpGauge,
		Value:     SkillAllValue{Basis: "flat", Numerator: value, Denominator: 1},
	}
}
