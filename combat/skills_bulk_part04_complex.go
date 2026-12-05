package combat

// Compacted static PART04 complex/conditional/passive rules (100% lossless AST compaction).

func skillsFullPart04ComplexRule(key SkillFWSkillKey, sk CombatSkill) []SkillAllEffect {
	var out []SkillAllEffect
	if effs, ok := lookupSkillEffects(skillsFullPart04ComplexTable, key); ok {
		out = append(out, effs...)
	}
	if w2 := skillsFullPart04Wave2DynamicRule(key, sk); len(w2) > 0 {
		out = append(out, w2...)
	}
	return out
}

func skillsFullPart04Wave2DynamicRule(key SkillFWSkillKey, _ CombatSkill) []SkillAllEffect {
	switch {
	case key.Space == SkillFWSpaceEnemy && key.ID == 15901008 && key.Level == 1:
		suppressState := int32(50000291)
		for _, sp := range ActiveBuffSpecsForSkill(15901008, 1) {
			if sp.ItemShowID == 50999606 && sp.StateID > 0 {
				suppressState = sp.StateID
				break
			}
		}
		return []SkillAllEffect{
			{Source: skillsFullExactSource(15901008, 1, "屏蔽 lv1Desc2 误配的 不可恢复(50999606)"), Phase: "after-state", Audience: "enemies", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 0, Action: SkillFWOpApplyStatus, StateID: suppressState, Duration: 2, Debuff: true, Replaces: "active-state:" + itoa32(suppressState)},
			{Source: skillsFullExactSource(15901008, 1, "解除敌方全体全部增益状态"), Phase: "after-hit", Audience: "enemies", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 1000, Action: SkillFWOpDispel, Count: -1, Replaces: "active-dispel"},
			{Source: skillsFullExactSource(15901008, 1, "并造成 不可强化 状态，持续 2 回合"), Phase: "after-hit", Audience: "enemies", Condition: SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}, Chance: 1000, Action: SkillFWOpApplyStatus, StateID: 50000271, Duration: 2, Debuff: true},
		}
	case key.Space == SkillFWSpaceEnemy && (key.ID == 15900711 || key.ID == 15900714) && key.Level == 1:
		pickN := int32(1)
		if key.ID == 15900714 {
			pickN = 2
		}
		return []SkillAllEffect{
			{Source: skillsFullExactSource(key.ID, 1, "对目标造成 速度下降、命中率下降、不可恢复、电击、腐蚀 中的随机 N 种，持续 2 回合"), Phase: "after-hit", Audience: "primary", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 1000, Action: SkillFWOpApplyStatus, Duration: 2, Debuff: true, StateChoices: []int32{50000049, 50000065, 50000291, 50000331, 50000311}, ChoiceCount: pickN},

			{Source: skillsFullExactSource(key.ID, 1, "接管 Desc2 速度下降(21000031)"), Phase: "after-hit", Audience: "primary", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 0, Action: SkillFWOpApplyStatus, StateID: 50000049, Duration: 2, Replaces: "active-state:21000031"},
			{Source: skillsFullExactSource(key.ID, 1, "接管 Desc2 速度下降(50000049)"), Phase: "after-hit", Audience: "primary", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 0, Action: SkillFWOpApplyStatus, StateID: 50000049, Duration: 2, Replaces: "active-state:50000049"},
			{Source: skillsFullExactSource(key.ID, 1, "接管 Desc2 命中率下降(50000065)"), Phase: "after-hit", Audience: "primary", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 0, Action: SkillFWOpApplyStatus, StateID: 50000065, Duration: 2, Replaces: "active-state:50000065"},
			{Source: skillsFullExactSource(key.ID, 1, "接管 Desc2 不可恢复(50000291)"), Phase: "after-hit", Audience: "primary", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 0, Action: SkillFWOpApplyStatus, StateID: 50000291, Duration: 2, Replaces: "active-state:50000291"},
			{Source: skillsFullExactSource(key.ID, 1, "接管 Desc2 电击(40400005)"), Phase: "after-hit", Audience: "primary", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 0, Action: SkillFWOpApplyStatus, StateID: 50000331, Duration: 2, Replaces: "active-state:40400005"},
			{Source: skillsFullExactSource(key.ID, 1, "接管 Desc2 电击(50000331)"), Phase: "after-hit", Audience: "primary", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 0, Action: SkillFWOpApplyStatus, StateID: 50000331, Duration: 2, Replaces: "active-state:50000331"},
			{Source: skillsFullExactSource(key.ID, 1, "接管 Desc2 腐蚀(50000311)"), Phase: "after-hit", Audience: "primary", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 0, Action: SkillFWOpApplyStatus, StateID: 50000311, Duration: 2, Replaces: "active-state:50000311"},
		}
	case key.Space == SkillFWSpaceEnemy && (key.ID == 15980316 || key.ID == 15980317) && key.Level == 1:
		shock := SkillAllEffect{
			Source:                skillsFullExactSource(key.ID, 1, "基础电击一层，持续两回合"),
			Phase:                 "after-state",
			Audience:              "selected",
			Condition:             SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:                1000,
			Action:                SkillFWOpApplyStatus,
			StateID:               50000331,
			Duration:              2,
			Debuff:                true,
			SameCastMultiInstance: true,
			Replaces:              "active-state:50000331",
		}
		effects := []SkillAllEffect{shock}
		for layer := int32(1); layer <= 3; layer++ {
			extra := shock
			extra.Source = skillsFullExactSource(key.ID, 1, "按自身减益数量施加第 "+itoa32(layer)+" 层额外电击")
			extra.Condition = SkillAllCondition{Subject: "self", Kind: "self-debuff-count-at-least", Value: layer}
			effects = append(effects, extra)
		}
		return effects
	default:
		return nil
	}
}

var skillsFullPart04ComplexTable = newSkillCompactTable(embeddedCombatRules().Part04Complex)
