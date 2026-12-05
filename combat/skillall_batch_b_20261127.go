package combat

func skillAllBatchBLookup(key SkillFWSkillKey, _ CombatSkill) (SkillAllRule, bool) {
	if key.Level < 1 {
		return SkillAllRule{}, false
	}

	// Dual-space player/enemy skills (configured in SkilloverviewData_Xls.json,
	// also usable on enemy fighters via SkillFWSpaceEnemy at level 1).
	if key.Space == SkillFWSpaceSkillOverview || (key.Space == SkillFWSpaceEnemy && key.Level == 1) {
		switch key.ID {
		case 15003103:
			if key.Space == SkillFWSpaceSkillOverview && key.Level > 7 {
				return SkillAllRule{}, false
			}
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:       skillAllPart02I18nEvidence(key.ID, key.Level, "对目标造成电击引爆效果"),
				Phase:        "after-state",
				Audience:     "enemies",
				Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:       1000,
				Action:       SkillFWOpDetonate,
				DetonateKind: "shock",
				Count:        -1,
				Value:        SkillAllValue{Basis: "flat", Numerator: 1000, Denominator: 1},
			}}}, true
		// 15003104 and 15003183 belong to part04 (which owns self SpdUp + Detonate Shock).
		case 15005603:
			if key.Space == SkillFWSpaceSkillOverview && key.Level > 6 {
				return SkillAllRule{}, false
			}
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:       skillAllPart02I18nEvidence(15005603, key.Level, "之后对目标造成电击引爆效果"),
				Phase:        "after-action",
				Audience:     "primary",
				Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:       1000,
				Action:       SkillFWOpDetonate,
				DetonateKind: "shock",
				Count:        -1,
				Value:        SkillAllValue{Basis: "flat", Numerator: 1000, Denominator: 1},
			}}}, true
		case 15002682:
			if key.Level != 1 {
				return SkillAllRule{}, false
			}
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:       skillAllPart02I18nEvidence(15002682, 1, "引爆全体敌方目标的烧伤效果"),
				Phase:        "after-action",
				Audience:     "enemies",
				Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:       1000,
				Action:       SkillFWOpDetonate,
				DetonateKind: "burn",
				Count:        -1,
				Value:        SkillAllValue{Basis: "flat", Numerator: 1000, Denominator: 1},
			}}}, true
		case 15900910:
			if key.Level != 1 {
				return SkillAllRule{}, false
			}
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:       skillAllPart02I18nEvidence(15900910, 1, "对目标造成电击引爆效果"),
				Phase:        "after-hit",
				Audience:     "enemies",
				Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:       1000,
				Action:       SkillFWOpDetonate,
				DetonateKind: "shock",
				Count:        -1,
				Value:        SkillAllValue{Basis: "flat", Numerator: 1000, Denominator: 1},
			}}}, true
		case 15904201:
			if key.Level != 1 {
				return SkillAllRule{}, false
			}
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:       skillAllPart02I18nEvidence(15904201, 1, "对全体目标造成电击引爆效果"),
				Phase:        "after-hit",
				Audience:     "enemies",
				Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:       1000,
				Action:       SkillFWOpDetonate,
				DetonateKind: "shock",
				Count:        -1,
				Value:        SkillAllValue{Basis: "flat", Numerator: 1000, Denominator: 1},
			}}}, true
		case 15016676:
			if key.Level != 1 {
				return SkillAllRule{}, false
			}
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:    skillAllPart02I18nEvidence(15016676, 1, "对全体敌方目标造成伤害，根据造成伤害，为自身赋予防护罩状态，持续 3 回合"),
				Phase:     "after-hit",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "enemy-damage-positive"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   50001320,
				Duration:  3,
			}}}, true
		case 15016696:
			if key.Level != 1 {
				return SkillAllRule{}, false
			}
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:       skillAllPart02I18nEvidence(15016696, 1, "对全体敌方目标造成伤害，根据造成伤害，为自身赋予攻击力上升、暴击率上升、暴击伤害上升、状态抵抗上升、免疫状态中的 2 种，持续 2 回合"),
				Phase:        "after-hit",
				Audience:     "self",
				Condition:    SkillAllCondition{Subject: "self", Kind: "enemy-damage-positive"},
				Chance:       1000,
				Action:       SkillFWOpApplyStatus,
				StateChoices: []int32{50166863, 50166864, 50166865, 50166866, 50166867},
				ChoiceCount:  2,
				Duration:     2,
			}}}, true
		case 15000681, 15005881:
			if key.Level != 1 {
				return SkillAllRule{}, false
			}
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:     skillAllPart02I18nEvidence(key.ID, 1, "使随机1名可行动的己方目标发动援护攻击"),
				Phase:      "after-action",
				Audience:   "primary",
				Condition:  SkillAllCondition{Subject: "self", Kind: "normal-action"},
				Chance:     1000,
				Action:     SkillFWOpAllyAssist,
				AssistMode: "t125-random",
			}}}, true
		case 15016483:
			if key.Level != 1 {
				return SkillAllRule{}, false
			}
			cond := SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}
			return SkillAllRule{Effects: []SkillAllEffect{
				{
					Source:    skillAllPart02I18nEvidence(15016483, 1, "清除全体敌方目标 1 个增益状态"),
					Phase:     "after-hit",
					Audience:  "enemies",
					Condition: cond,
					Chance:    1000,
					Action:    SkillFWOpDispel,
					Count:     1,
					Replaces:  "active-dispel",
				},
				{
					Source:    skillAllPart02I18nEvidence(15016483, 1, "其后对全体目标造成速度下降状态，持续 2 回合"),
					Phase:     "after-hit",
					Audience:  "enemies",
					Condition: cond,
					Chance:    1000,
					Action:    SkillFWOpApplyStatus,
					StateID:   50000049,
					Duration:  2,
					Debuff:    true,
				},
				{
					Source:    skillAllPart02I18nEvidence(15016483, 1, "其后对全体目标造成束缚状态，持续 2 回合"),
					Phase:     "after-hit",
					Audience:  "enemies",
					Condition: cond,
					Chance:    1000,
					Action:    SkillFWOpApplyStatus,
					StateID:   50999040,
					Duration:  2,
					Debuff:    true,
				},
			}}, true
		case 15017682:
			if key.Level != 1 {
				return SkillAllRule{}, false
			}
			cond := SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}
			return SkillAllRule{Effects: []SkillAllEffect{
				{
					Source:    skillAllPart02I18nEvidence(15017682, 1, "清除目标 2 个增益状态"),
					Phase:     "after-hit",
					Audience:  "primary",
					Condition: cond,
					Chance:    1000,
					Action:    SkillFWOpDispel,
					Count:     2,
					Replaces:  "active-dispel",
				},
				{
					Source:    skillAllPart02I18nEvidence(15017682, 1, "对目标造成攻击力下降状态，持续 2 回合"),
					Phase:     "after-hit",
					Audience:  "primary",
					Condition: cond,
					Chance:    1000,
					Action:    SkillFWOpApplyStatus,
					StateID:   50000017,
					Duration:  2,
					Debuff:    true,
				},
			}}, true
		case 15017686:
			if key.Level != 1 {
				return SkillAllRule{}, false
			}
			cond := SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}
			return SkillAllRule{Effects: []SkillAllEffect{
				{
					Source:    skillAllPart02I18nEvidence(15017686, 1, "清除目标 2 个增益状态"),
					Phase:     "after-hit",
					Audience:  "primary",
					Condition: cond,
					Chance:    1000,
					Action:    SkillFWOpDispel,
					Count:     2,
					Replaces:  "active-dispel",
				},
				{
					Source:    skillAllPart02I18nEvidence(15017686, 1, "对目标造成攻击力下降状态，持续 2 回合"),
					Phase:     "after-hit",
					Audience:  "primary",
					Condition: cond,
					Chance:    1000,
					Action:    SkillFWOpApplyStatus,
					StateID:   50000017,
					Duration:  2,
					Debuff:    true,
				},
				{
					Source:    skillAllPart02I18nEvidence(15017686, 1, "对目标造成暴击率下降状态，持续 2 回合"),
					Phase:     "after-hit",
					Audience:  "primary",
					Condition: cond,
					Chance:    1000,
					Action:    SkillFWOpApplyStatus,
					StateID:   50000081,
					Duration:  2,
					Debuff:    true,
				},
			}}, true
		case 15017692, 15017696:
			if key.Level != 1 {
				return SkillAllRule{}, false
			}
			dur := int32(1)
			durText := "1"
			if key.ID == 15017696 {
				dur = 2
				durText = "2"
			}
			cond := SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}
			return SkillAllRule{Effects: []SkillAllEffect{
				{
					Source:    skillAllPart02I18nEvidence(key.ID, 1, "无视抗性清除目标全部个增益状态"),
					Phase:     "after-hit",
					Audience:  "primary",
					Condition: cond,
					Chance:    1000,
					Action:    SkillFWOpDispel,
					Count:     -1,
					Replaces:  "active-dispel",
				},
				{
					Source:    skillAllPart02I18nEvidence(key.ID, 1, "对目标造成眩晕状态，持续 "+durText+" 回合"),
					Phase:     "after-hit",
					Audience:  "primary",
					Condition: cond,
					Chance:    1000,
					Action:    SkillFWOpApplyStatus,
					StateID:   50000201,
					Duration:  dur,
					Debuff:    true,
				},
			}}, true
		}
	}

	// Enemy-only skills (configured in SkilloverviewData_Xls_1.json / _2.json).
	if key.Space != SkillFWSpaceEnemy || key.Level != 1 {
		return SkillAllRule{}, false
	}
	switch key.ID {
	case 15100308, 15100310:
		dispelCount := 1
		countText := "1"
		if key.ID == 15100310 {
			dispelCount = 2
			countText = "2"
		}
		cond := SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}
		return SkillAllRule{Effects: []SkillAllEffect{
			{
				Source:    skillAllPart02I18nEvidence(key.ID, 1, "解除全体目标 "+countText+" 个增益状态"),
				Phase:     "after-hit",
				Audience:  "enemies",
				Condition: cond,
				Chance:    1000,
				Action:    SkillFWOpDispel,
				Count:     dispelCount,
				Replaces:  "active-dispel",
			},
			{
				Source:    skillAllPart02I18nEvidence(key.ID, 1, "对全体目标造成 1 个烧伤状态，持续 2 回合"),
				Phase:     "after-hit",
				Audience:  "enemies",
				Condition: cond,
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   50000351,
				Duration:  2,
				Debuff:    true,
			},
		}}, true
	// 15106902 / 15106904 属 part04 家族（skillAllPart04Families[151069]），在 skillall_part04.go 收编 100% 速度下降 + 15% 追加回合，避免 2945 重复认领。
	case 15107307:
		downID := int32(50000221)
		if activeID, ok := batchAPhase3BActiveStateByItem(15107307, 1, 50999601); ok {
			downID = activeID
		}
		effects := []SkillAllEffect{
			{
				Source:    skillAllPart02I18nEvidence(15107307, 1, "赋予自身防御力提升状态，持续2回合"),
				Phase:     "after-action",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   50000005,
				Duration:  2,
			},
			{
				Source:   skillAllPart02I18nEvidence(15107307, 1, "对带有电击状态的目标造成宕机状态，持续1回合"),
				Phase:    "after-state",
				Audience: "enemies",
				Condition: SkillAllCondition{
					Subject: "target",
					Kind:    "has-influence",
					Value:   10002,
					And:     &SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"},
				},
				Chance:   1000,
				Action:   SkillFWOpApplyStatus,
				StateID:  downID,
				Duration: 1,
				Debuff:   true,
				Replaces: "active-state:" + itoa32(downID),
			},
		}
		if elID, ok := batchAPhase3BActiveStateByItem(15107307, 1, 50999802); ok {
			effects = append(effects, SkillAllEffect{
				Source:    skillAllPart02I18nEvidence(15107307, 1, "电击条件引用(不附加电击)"),
				Phase:     "after-state",
				Audience:  "enemies",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    0,
				Action:    SkillFWOpApplyStatus,
				StateID:   elID,
				Duration:  1,
				Debuff:    true,
				Replaces:  "active-state:" + itoa32(elID),
			})
		}
		return SkillAllRule{Effects: effects}, true
	case 15110001:
		return SkillAllRule{Effects: []SkillAllEffect{
			{
				Source:    skillAllPart02I18nEvidence(15110001, 1, "攻击前若目标处于速度下降状态，则对目标造成攻击力下降状态，持续 1 回合"),
				Phase:     "before-hit",
				Audience:  "primary",
				Condition: SkillAllCondition{Subject: "target", Kind: "has-influence", Value: 109},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   50000017,
				Duration:  1,
				Debuff:    true,
			},
			{
				Source:    skillAllPart02I18nEvidence(15110001, 1, "对单体敌方目标造成伤害，造成速度下降状态，持续 1 回合"),
				Phase:     "after-hit",
				Audience:  "primary",
				Condition: SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   50000049,
				Duration:  1,
				Debuff:    true,
			},
		}}, true
	case 15101603:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillAllPart02I18nEvidence(15101603, 1, "有50%概率造成嘲讽状态，持续1回合"),
			Phase:     "after-hit",
			Audience:  "primary",
			Condition: SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"},
			Chance:    500,
			Action:    SkillFWOpApplyStatus,
			StateID:   50000211,
			Duration:  1,
			Debuff:    true,
		}}}, true
	case 15107206, 15107208, 15107309, 15107311, 15107313, 15107315:
		return skillAllBatchBMultiDOTRule(key.ID), true
	case 15900704:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillAllPart02I18nEvidence(15900704, 1, "且对目标添加标记状态，持续 2 回合"),
			Phase:     "after-hit",
			Audience:  "primary",
			Condition: SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   50000251,
			Duration:  2,
			Debuff:    true,
		}}}, true
	case 15902604, 15910703, 15910706:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:     skillAllPart02I18nEvidence(key.ID, 1, "使1名己方目标发动援助攻击"),
			Phase:      "after-action",
			Audience:   "primary",
			Condition:  SkillAllCondition{Subject: "self", Kind: "normal-action"},
			Chance:     1000,
			Action:     SkillFWOpAllyAssist,
			AssistMode: "random",
		}}}, true
	}
	return SkillAllRule{}, false
}

func skillAllBatchBMultiDOTRule(id int32) SkillAllRule {
	var stateID int32
	var stacks, dispelCount int
	var dispelClause, dotClause string
	switch id {
	case 15107206:
		stateID, dispelCount, stacks = 50000311, 1, 2
		dispelClause = "解除全体目标 1 个增益状态"
		dotClause = "对全体目标造成 2 个腐蚀状态，持续 2 回合"
	case 15107208:
		stateID, dispelCount, stacks = 50000311, 2, 4
		dispelClause = "解除全体目标 2 个增益状态"
		dotClause = "对全体目标造成 4 个腐蚀状态，持续 2 回合"
	case 15107309:
		stateID, dispelCount, stacks = 50000331, 1, 2
		dispelClause = "解除全体目标 1 个增益状态"
		dotClause = "对全体目标造成 2 个电击状态，持续 2 回合"
	case 15107311:
		stateID, dispelCount, stacks = 50000331, 2, 4
		dispelClause = "解除全体目标 2 个增益状态"
		dotClause = "对全体目标造成 4 个电击状态，持续 2 回合"
	case 15107313:
		stateID, dispelCount, stacks = 50000331, 1, 1
		dispelClause = "无视抗性清除全体目标1个增益状态"
		dotClause = "对全体目标造成电击状态，持续 2 回合"
	case 15107315:
		stateID, dispelCount, stacks = 50000331, 1, 2
		dispelClause = "无视抗性清除全体目标1个增益状态"
		dotClause = "对全体目标造成 2 个电击状态，持续 2 回合"
	}
	cond := SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}
	effects := make([]SkillAllEffect, 0, 1+stacks)
	effects = append(effects, SkillAllEffect{
		Source:    skillAllPart02I18nEvidence(id, 1, dispelClause),
		Phase:     "after-hit",
		Audience:  "enemies",
		Condition: cond,
		Chance:    1000,
		Action:    SkillFWOpDispel,
		Count:     dispelCount,
		Replaces:  "active-dispel",
	})
	for i := 0; i < stacks; i++ {
		effects = append(effects, SkillAllEffect{
			Source:                skillAllPart02I18nEvidence(id, 1, dotClause),
			Phase:                 "after-hit",
			Audience:              "enemies",
			Condition:             cond,
			Chance:                1000,
			Action:                SkillFWOpApplyStatus,
			StateID:               stateID,
			Duration:              2,
			Debuff:                true,
			SameCastMultiInstance: true,
		})
	}
	return SkillAllRule{Effects: effects}
}
