package combat

import "server/config"

// Batch A (Wave2 + Phase2) SkillAll lossless rules migrated out of the
// wave2_* and phase2b_* modifier/hook overlays.
// Registered in skillall_bindings.go via SkillAllRegisterPartition("batch_a_wave2_p2", skillAllBatchAWave2P2Lookup).

func skillAllBatchAWave2P2Lookup(key SkillFWSkillKey, _ CombatSkill) (SkillAllRule, bool) {
	if key.Space != SkillFWSpaceEnemy && key.Space != SkillFWSpaceSkillOverview {
		return SkillAllRule{}, false
	}

	switch key.ID {
	case 15007095:
		if key.Level != 1 {
			return SkillAllRule{}, false
		}
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:       skillsFullExactSource(15007095, 1, "自身每 4 次回合结束时，赋予自身〈隐匿〉状态，持续 2 回合"),
			Phase:        "event",
			OwnerRole:    "actor",
			Event:        "turn-end",
			Audience:     "self",
			Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:       1000,
			Period:       4,
			TriggerClock: "owner-turn-end",
			Action:       SkillFWOpApplyStatus,
			StateID:      50070910,
			Duration:     2,
		}}}, true

	case 15901807:
		if key.Level != 1 {
			return SkillAllRule{}, false
		}
		src := skillsFullExactSource(15901807, 1, "召唤2名敌方单位（20163113 落位 1/2）")
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    src,
			Phase:     "after-state",
			Audience:  "self",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpSummon,
			SummonSpecs: []config.SummonSpec{
				{SummonID: 20163113, PosIndex: 1, Replace: 0},
				{SummonID: 20163113, PosIndex: 2, Replace: 0},
			},
			SummonCooldown: "config",
			SummonSource:   src,
		}}}, true

	case 15910408:
		if key.Level != 1 {
			return SkillAllRule{}, false
		}
		summonSrc := skillsFullExactSource(15910408, 1, "重新召唤自己的部下（20360059/20360060/20360061）")
		return SkillAllRule{Effects: []SkillAllEffect{
			{
				Source:    skillsFullExactSource(15910408, 1, "击退敌方全体行动条10%"),
				Phase:     "after-state",
				Audience:  "enemies",
				Condition: SkillAllCondition{Subject: "self", Kind: "normal-action"},
				Chance:    1000,
				Action:    SkillFWOpGauge,
				Value:     SkillAllValue{Basis: "flat", Numerator: -100, Denominator: 1},
				Replaces:  "cast-enemy-knock",
			},
			{
				Source:    summonSrc,
				Phase:     "after-state",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpSummon,
				SummonSpecs: []config.SummonSpec{
					{SummonID: 20360059, PosIndex: 1, Replace: 1},
					{SummonID: 20360060, PosIndex: 2, Replace: 1},
					{SummonID: 20360061, PosIndex: 3, Replace: 1},
				},
				SummonCooldown: "config",
				SummonSource:   summonSrc,
			},
		}}, true

	case 15910405:
		// #25（Batch 6A / B6-T1 A-2a）：塔 90 层铁笼 phase1 S2「嗜虐」（EnemyData 20361004，
		// skillPos=2，CD 4）。I18n：「对全体敌方目标造成伤害，并击退行动条 25%。
		// 重新召唤自己的部下。」该技能经 wave2NpBIsAttackSummonSkill 白名单放行后，
		// 伤害由主 AOE 段结算；击退与召唤在此 after-state 补齐（召唤本体原本由
		// special 分支执行，白名单绕过后必须由本规则接管，stParam 同款 20360059/60/61）。
		if key.Space != SkillFWSpaceEnemy || key.Level != 1 {
			return SkillAllRule{}, false
		}
		summonSrc := skillsFullExactSource(15910405, 1, "重新召唤自己的部下（20360059/20360060/20360061）")
		return SkillAllRule{Effects: []SkillAllEffect{
			{
				Source:    skillsFullExactSource(15910405, 1, "并击退行动条25%"),
				Phase:     "after-state",
				Audience:  "enemies",
				Condition: SkillAllCondition{Subject: "self", Kind: "normal-action"},
				Chance:    1000,
				Action:    SkillFWOpGauge,
				Value:     SkillAllValue{Basis: "flat", Numerator: -250, Denominator: 1},
				Replaces:  "cast-enemy-knock",
			},
			{
				Source:    summonSrc,
				Phase:     "after-state",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpSummon,
				SummonSpecs: []config.SummonSpec{
					{SummonID: 20360059, PosIndex: 1, Replace: 1},
					{SummonID: 20360060, PosIndex: 2, Replace: 1},
					{SummonID: 20360061, PosIndex: 3, Replace: 1},
				},
				SummonCooldown: "config",
				SummonSource:   summonSrc,
			},
		}}, true

	case 15902004:
		// #25（Batch 6A / B6-T1 A-2b）：裙下笼舍-蔷薇姬（28860920）morph 后 S2「嗜虐」
		// （skillPos=2，CD 3）。I18n：「清除自身全部减益状态，对全体敌方目标造成伤害，
		// 并重新召唤自己的部下，重新召唤的部下回合结束时不再能为自身提供增益状态。
		// 为除自身外全部己方目标赋予防护罩，持续 3 回合。」
		// 白名单放行后：AOE 伤害走主段；本规则接管清减益（沿用 full_skills part04 既有
		// 条款——该分区经 skillAllPriorPartitionClaims 让位本键，故必须在此完整携带）、
		// 召唤（stParam 28860059/60/61）与护盾。
		// 护盾收件人按原文是「除自身外全部己方」（通用 boxType=1 路由会把非减益一律
		// 挂给施法者 Boss 自身）：以 Replaces=active-state:<代表 state> 让位 Desc2 通用
		// 落子后，按 audience=other-allies 施加；排在召唤之后，使 Replace=1 重召出来的
		// 新部下即刻持盾。盾量沿用 ShieldAmountForSkill 的既有「配表无系数 ⇒ 数值待取证
		// 记 0」口径（状态与 3 回合照挂），不臆造数值。
		if key.Space != SkillFWSpaceEnemy || key.Level != 1 {
			return SkillAllRule{}, false
		}
		cleanseSrc := skillsFullExactSource(15902004, 1, "清除自身 全部 减益状态")
		effects := []SkillAllEffect{
			{
				Source:    cleanseSrc,
				Phase:     "after-hit",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpCleanse,
				Count:     -1,
			},
			{
				Source:    skillsFullExactSource(15902004, 1, "重新召唤自己的部下（28860059/28860060/28860061）"),
				Phase:     "after-state",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpSummon,
				SummonSpecs: []config.SummonSpec{
					{SummonID: 28860059, PosIndex: 1, Replace: 1},
					{SummonID: 28860060, PosIndex: 2, Replace: 1},
					{SummonID: 28860061, PosIndex: 3, Replace: 1},
				},
				SummonCooldown: "config",
				SummonSource:   skillsFullExactSource(15902004, 1, "重新召唤自己的部下（28860059/28860060/28860061）"),
			},
		}
		if shieldState, _, _ := representativeStateForItemShow(50999701); shieldState > 0 {
			effects = append(effects, SkillAllEffect{
				Source:    skillsFullExactSource(15902004, 1, "为除自身外全部己方目标赋予防护罩，持续 3 回合"),
				Phase:     "after-state",
				Audience:  "other-allies",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   shieldState,
				Duration:  3,
				Replaces:  "active-state:" + itoa32(shieldState),
			})
		}
		return SkillAllRule{Effects: effects}, true

	case 15016684:
		if key.Level != 1 {
			return SkillAllRule{}, false
		}
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:   skillsFullExactSource(15016684, 1, "常规行动且自身无减益时，追加使用 1 次自身"),
			Phase:    "after-state",
			Audience: "primary",
			Condition: SkillAllCondition{
				Subject: "self",
				Kind:    "normal-action",
				And:     &SkillAllCondition{Subject: "self", Kind: "lacks-debuff"},
			},
			Chance:      1000,
			Action:      SkillFWOpAppendCast,
			AppendSkill: SkillFWLiveSkillKey(key.Space == SkillFWSpaceEnemy, 15016684, 1),
			Count:       1,
			AppendStage: 4,
		}}}, true

	case 15000604:
		if key.Level < 1 || key.Level > 6 {
			return SkillAllRule{}, false
		}
		stateID, ok := batchAWave2P2ActiveStateByItem(15000604, key.Level, 50999009)
		if !ok {
			return SkillAllRule{}, false
		}
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(15000604, key.Level, "赋予自身〈速度上升〉状态，持续 1 回合"),
			Phase:     "after-state",
			Audience:  "self",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   stateID,
			Duration:  1,
			Replaces:  "active-state:" + itoa32(stateID),
		}}}, true

	case 15006903, 15006904:
		if key.Level < 1 || key.Level > 6 {
			return SkillAllRule{}, false
		}
		stateID, ok := batchAWave2P2ActiveStateByItem(key.ID, key.Level, 50999001)
		if !ok {
			return SkillAllRule{}, false
		}
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(key.ID, key.Level, "我方全体获得〈攻击力上升〉状态，持续 2 回合"),
			Phase:     "after-state",
			Audience:  "allies",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   stateID,
			Duration:  2,
			Replaces:  "active-state:" + itoa32(stateID),
		}}}, true

	case 15017803:
		if key.Level < 1 || key.Level > 6 {
			return SkillAllRule{}, false
		}
		atkUpID, ok := batchAWave2P2ActiveStateByItem(15017803, key.Level, 50999001)
		replaces := ""
		if ok {
			replaces = "active-state:" + itoa32(atkUpID)
		} else {
			atkUpID = 40102124
		}
		return SkillAllRule{Effects: []SkillAllEffect{
			{
				Source:    skillsFullExactSource(15017803, key.Level, "为全体己方目标清除全部减益状态"),
				Phase:     "before-hit",
				Audience:  "allies",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpCleanse,
				Count:     -1,
			},
			{
				Source:    skillsFullExactSource(15017803, key.Level, "赋予全体友方目标〈攻击力上升〉状态，持续 2 回合"),
				Phase:     "before-hit",
				Audience:  "allies",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   atkUpID,
				Duration:  2,
				Replaces:  replaces,
			},
		}}, true

	case 15021603, 15021611, 15021612:
		if key.Level < 1 || key.Level > 6 {
			return SkillAllRule{}, false
		}
		replaces := ""
		if batchAWave2P2HasActiveState(key.ID, key.Level, 50216310) {
			replaces = "active-state:50216310"
		}
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(key.ID, key.Level, "赋予全体己方目标〈天狼星之光〉状态，持续 2 回合"),
			Phase:     "after-state",
			Audience:  "allies",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   50216310,
			Duration:  2,
			Replaces:  replaces,
		}}}, true

	case 15981631, 15981632, 15981633, 15981634,
		15981635, 15981636, 15981637, 15981638, 15981639, 15981640, 15981641, 15981642:
		if key.Space != SkillFWSpaceEnemy || key.Level != 1 {
			return SkillAllRule{}, false
		}
		mgr := config.GetConfigManager()
		if mgr == nil {
			return SkillAllRule{}, false
		}
		rs := mgr.ResolveSkill(key.ID, 1)
		if rs == nil || len(rs.SummonSpecs) == 0 {
			return SkillAllRule{}, false
		}
		specs := append([]config.SummonSpec(nil), rs.SummonSpecs...)
		if key.ID <= 15981634 {
			src := skillsFullExactSource(key.ID, 1, "若使用该技能时无其它友军存在，则召唤两名部下")
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:         src,
				Phase:          "after-state",
				Audience:       "self",
				Condition:      SkillAllCondition{Subject: "self", Kind: "other-ally-alive-count-below", Value: 1},
				Chance:         1000,
				Action:         SkillFWOpSummon,
				SummonSpecs:    specs,
				SummonCooldown: "config",
				SummonSource:   src,
			}}}, true
		}
		var chaseID int32
		summonClause := "召唤三名新的部下，将会顶替已存在的部下进行战斗"
		switch key.ID {
		case 15981635, 15981636:
			chaseID = 15981623
			summonClause = "重新召唤已损失的部下，最多召唤两名部下"
		case 15981637, 15981638:
			chaseID = 15981624
		case 15981639:
			chaseID = 15981625
		case 15981640, 15981642:
			chaseID = 15981626
		case 15981641:
			chaseID = 15981627
		}
		summonSrc := skillsFullExactSource(key.ID, 1, summonClause)
		return SkillAllRule{Effects: []SkillAllEffect{
			{
				Source:           skillsFullExactSource(key.ID, 1, "若攻击后有目标处于减益状态，则使用「无人生还」进行追加攻击"),
				Phase:            "after-state",
				Audience:         "lowest-hp-enemy",
				Condition:        SkillAllCondition{Subject: "self", Kind: "enemy-any-has-debuff"},
				Chance:           1000,
				Action:           SkillFWOpReaction,
				ReactionOverview: chaseID,
				ReactionLevel:    1,
				ReactionStage:    4,
			},
			{
				Source:         summonSrc,
				Phase:          "after-state",
				Audience:       "self",
				Condition:      SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:         1000,
				Action:         SkillFWOpSummon,
				SummonSpecs:    specs,
				SummonCooldown: "config",
				SummonSource:   summonSrc,
			},
		}}, true
	}
	return SkillAllRule{}, false
}

func batchAWave2P2ActiveStateByItem(overviewID, level, itemShowID int32) (int32, bool) {
	for _, sp := range ActiveBuffSpecsForSkill(overviewID, level) {
		if sp.ItemShowID == itemShowID && sp.StateID > 0 {
			return sp.StateID, true
		}
	}
	return 0, false
}

func batchAWave2P2HasActiveState(overviewID, level, stateID int32) bool {
	for _, sp := range ActiveBuffSpecsForSkill(overviewID, level) {
		if sp.StateID == stateID {
			return true
		}
	}
	return false
}
