package combat

import "server/config"

// skillAllBatchAPhase3BLookup is the unified SkillAllRuleProvider for Phase 3 Batch A
// non-player skills migrated from phase3b_nonplayer_s01..04_20261123.go.
// Registered in skillall_bindings.go via SkillAllRegisterPartition("batch_a_phase3b", skillAllBatchAPhase3BLookup).
func skillAllBatchAPhase3BLookup(key SkillFWSkillKey, _ CombatSkill) (SkillAllRule, bool) {
	if key.Level != 1 {
		return SkillAllRule{}, false
	}

	// Skills formerly in phase3bS01SkillAllRules (preserve dual Enemy/SkillOverview space admission).
	if key.Space == SkillFWSpaceEnemy || key.Space == SkillFWSpaceSkillOverview {
		switch key.ID {
		case 15007096, 15007097:
			return SkillAllRule{Effects: []SkillAllEffect{
				{
					Source:       skillsFullExactSource(key.ID, 1, "自身每 3 次回合结束时，赋予自身〈隐匿〉状态，持续 2 回合"),
					Phase:        "event",
					OwnerRole:    "actor",
					Event:        "turn-end",
					Audience:     "self",
					Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
					Chance:       1000,
					Period:       3,
					TriggerClock: "owner-turn-end",
					Action:       SkillFWOpApplyStatus,
					StateID:      phase3bStateStealth,
					Duration:     2,
				},
				{
					Source:       skillsFullExactSource(key.ID, 1, "每当场上有目标倒下，提高自身 5% 攻击力及防御力，最多叠加 99 次"),
					Phase:        "event",
					OwnerRole:    "any",
					Event:        "death",
					Audience:     "self",
					Condition:    SkillAllCondition{Subject: "self", Kind: "hp-positive"},
					Chance:       1000,
					MaxTriggers:  99,
					TriggerClock: "battle",
					Action:       SkillFWOpDeriveAttr,
					ApplyTag:     "p3b:" + itoa32(key.ID) + ":death-atk",
					AttrEnum:     config.BuffAttrAtkVary,
					Value:        SkillAllValue{Basis: "flat", Numerator: 50, Denominator: 1},
				},
				{
					Source:       skillsFullExactSource(key.ID, 1, "每当场上有目标倒下，提高自身 5% 攻击力及防御力，最多叠加 99 次"),
					Phase:        "event",
					OwnerRole:    "any",
					Event:        "death",
					Audience:     "self",
					Condition:    SkillAllCondition{Subject: "self", Kind: "hp-positive"},
					Chance:       1000,
					MaxTriggers:  99,
					TriggerClock: "battle",
					Action:       SkillFWOpDeriveAttr,
					ApplyTag:     "p3b:" + itoa32(key.ID) + ":death-def",
					AttrEnum:     config.BuffAttrDefVary,
					Value:        SkillAllValue{Basis: "flat", Numerator: 50, Denominator: 1},
				},
			}}, true

		case 15016665:
			// Unconditional AtkUp 2t + suppress active_buffs.go unconditional Desc2 CritUp;
			// conditional CritUp (enemy-any-lacks-buff) stays in phase3bS01Part03Rules.
			atkRep, atkOk := batchAPhase3BActiveStateByItem(15016665, 1, 50999001)
			atkReplaces := ""
			if atkOk {
				atkReplaces = "active-state:" + itoa32(atkRep)
			}
			critRep, critOk := batchAPhase3BActiveStateByItem(15016665, 1, 50999003)
			effects := []SkillAllEffect{{
				Source:    skillsFullExactSource(15016665, 1, "为自身赋予 攻击力上升 状态，持续 2 回合"),
				Phase:     "after-state",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   phase3bStateAtkUp,
				Duration:  2,
				Replaces:  atkReplaces,
			}}
			if critOk {
				effects = append(effects, SkillAllEffect{
					Source:    skillsFullExactSource(15016665, 1, "敌方存在没有增益状态的目标时，赋予自身 暴击率上升 状态，持续 2 回合"),
					Phase:     "after-state",
					Audience:  "self",
					Condition: SkillAllCondition{Subject: "self", Kind: "always"},
					Chance:    0,
					Action:    SkillFWOpApplyStatus,
					StateID:   critRep,
					Duration:  2,
					Replaces:  "active-state:" + itoa32(critRep),
				})
			}
			return SkillAllRule{Effects: effects}, true

		case 15100306:
			return SkillAllRule{Effects: []SkillAllEffect{{
				Source:    skillsFullExactSource(15100306, 1, "自身回合结束时若处于 技能干扰 状态，则技能冷却延长 3 回合"),
				Phase:     "event",
				OwnerRole: "actor",
				Event:     "turn-end",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "has-influence", Value: BuffInfluenceSkillLock},
				Chance:    1000,
				Action:    SkillFWOpCD,
				CDMode:    "adjust",
				CDSkill:   key,
				Value:     SkillAllValue{Basis: "flat", Numerator: 3, Denominator: 1},
			}}}, true
		}
	}

	if key.Space != SkillFWSpaceEnemy {
		return SkillAllRule{}, false
	}

	switch key.ID {
	// ---- From phase3b_nonplayer_s02 ----
	case 15107202:
		defRep, defOk := batchAPhase3BActiveStateByItem(15107202, 1, 50999002)
		defReplaces := ""
		if defOk {
			defReplaces = "active-state:" + itoa32(defRep)
		}
		return SkillAllRule{Effects: []SkillAllEffect{
			{
				Source:    skillsFullExactSource(15107202, 1, "赋予自身 攻击力提升 状态，持续 1 回合"),
				Phase:     "after-action",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   phase3bS02StateAtkUp,
				Duration:  1,
			},
			{
				Source:    skillsFullExactSource(15107202, 1, "赋予自身 防御力上升 状态，持续 2 回合"),
				Phase:     "after-action",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   phase3bS02StateDefUp,
				Duration:  2,
				Replaces:  defReplaces,
			},
		}}, true

	case 15109902:
		// Includes the pre-hit burn-gated dispel + preserves skills_bulk_part04's Burn 1t clause.
		return SkillAllRule{Effects: []SkillAllEffect{
			{
				Source:    skillsFullExactSource(15109902, 1, "攻击前若目标处于烧伤状态，则解除目标 2 个增益状态"),
				Phase:     "before-hit",
				Audience:  "primary",
				Condition: SkillAllCondition{Subject: "target", Kind: "has-influence", Value: 10003},
				Chance:    1000,
				Action:    SkillFWOpDispel,
				Count:     2,
			},
			{
				Source:    skillsFullExactSource(15109902, 1, "对单体敌方目标造成伤害，造成 烧伤 状态持续 1 回合"),
				Phase:     "after-hit",
				Audience:  "primary",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   phase3bS04StateBurn,
				Duration:  1,
			},
		}}, true

	case 15110302:
		// Includes self Cleanse all + Invincible 1t + preserves skills_bulk_part04's Immunity 2t clause.
		return SkillAllRule{Effects: []SkillAllEffect{
			{
				Source:    skillsFullExactSource(15110302, 1, "为自身清除 全部 减益状态"),
				Phase:     "after-action",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpCleanse,
				Count:     -1,
				Replaces:  "active-cleanse",
			},
			{
				Source:    skillsFullExactSource(15110302, 1, "赋予自身 无敌 状态，持续 1 回合"),
				Phase:     "after-action",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   phase3bS02StateInvincible,
				Duration:  1,
			},
			{
				Source:    skillsFullExactSource(15110302, 1, "赋予自身免疫状态持续 2 回合"),
				Phase:     "after-action",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   phase3bS02StateImmunity,
				Duration:  2,
			},
		}}, true

	case 15101506, 15105006, 15105206:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:       skillsFullExactSource(key.ID, 1, "随机附加 1 个属性降低减益，持续 1 回合（可抵抗）"),
			Phase:        "after-hit",
			Audience:     "primary",
			Condition:    SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"},
			Chance:       1000,
			Action:       SkillFWOpApplyStatus,
			StateChoices: []int32{150101505, 150101506, 150101507},
			Duration:     1,
			Debuff:       true,
		}}}, true

	case 15500007:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(15500007, 1, "100% 造成 技能干扰 状态，持续 2 回合（可抵抗）"),
			Phase:     "after-hit",
			Audience:  "primary",
			Condition: SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   50000231,
			Duration:  2,
			Debuff:    true,
		}}}, true

	case 15500011:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(15500011, 1, "100% 造成 挑衅 状态，持续 2 回合（可抵抗）"),
			Phase:     "after-hit",
			Audience:  "primary",
			Condition: SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   50000211,
			Duration:  2,
			Debuff:    true,
		}}}, true

	case 15901405:
		effects := []SkillAllEffect{{
			Source:    skillsFullExactSource(15901405, 1, "100% 造成 命中率下降 状态，持续 2 回合（可抵抗）"),
			Phase:     "after-hit",
			Audience:  "primary",
			Condition: SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   50000065,
			Duration:  2,
			Debuff:    true,
		}}
		if rep, ok := batchAPhase3BActiveStateByItem(15901405, 1, 50999202); ok {
			effects = append(effects, SkillAllEffect{
				Source:    skillsFullExactSource(15901405, 1, "屏蔽模板 Desc2 误挂状态:"+itoa32(rep)),
				Phase:     "after-state",
				Audience:  "primary",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    0,
				Action:    SkillFWOpApplyStatus,
				StateID:   rep,
				Duration:  2,
				Debuff:    true,
				Replaces:  "active-state:" + itoa32(rep),
			})
		}
		return SkillAllRule{Effects: effects}, true

	case 15100606, 15100706, 15100806:
		effects := []SkillAllEffect{{
			Source:    skillsFullExactSource(key.ID, 1, "推进首领行动条 5%"),
			Phase:     "after-action",
			Audience:  "allies",
			Candidate: SkillAllCondition{Subject: "target", Kind: "target-is-boss"},
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpGauge,
			Value:     SkillAllValue{Basis: "flat", Numerator: 50, Denominator: 1},
			Replaces:  "cast-ally-push",
		}}
		// 原文仅有「对全体敌方目标造成伤害，并推进首领的行动条 5%」，无状态效果；
		// 屏蔽模板 Desc2 遗留状态（150100602/40403105/40102124 等），防止误挂。
		for _, sp := range ActiveBuffSpecsForSkill(key.ID, 1) {
			if sp.StateID <= 0 {
				continue
			}
			aud := "enemies"
			if !sp.IsDebuff {
				aud = "self"
			}
			effects = append(effects, SkillAllEffect{
				Source:    skillsFullExactSource(key.ID, 1, "屏蔽模板 Desc2 遗留状态:"+itoa32(sp.StateID)),
				Phase:     "after-state",
				Audience:  aud,
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    0,
				Action:    SkillFWOpApplyStatus,
				StateID:   sp.StateID,
				Duration:  1,
				Debuff:    sp.IsDebuff,
				Replaces:  "active-state:" + itoa32(sp.StateID),
			})
		}
		return SkillAllRule{Effects: effects}, true

	case 15109404:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(15109404, 1, "赋予首领敌人〈免疫〉状态，持续 2 回合"),
			Phase:     "after-action",
			Audience:  "allies",
			Candidate: SkillAllCondition{Subject: "target", Kind: "target-is-boss"},
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   phase3bS02StateImmunity,
			Duration:  2,
		}}}, true

	case 15109703:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(15109703, 1, "并使自己进入 反击 状态，持续 1 回合"),
			Phase:     "after-action",
			Audience:  "self",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   phase3bS02StateCounter,
			Duration:  1,
		}}}, true

	// ---- Wave-2 Param Lane 2 (PreloadSkillSubtable pool + user-authorized calibration 2026-11-28) ----
	case 15500016:
		// PreloadSkillSubtable1:20 pool + user-authorized calibration 2026-11-28:
		// 2 distinct buffs from {50080110..50080113} rolled independently per living ally, Duration 2.
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:       skillsFullExactSource(15500016, 1, "对全体友方施放2个随机强化效果(PreloadSkillSubtable1:20 4选2不重复,持续2回合)"),
			Phase:        "after-action",
			Audience:     "allies",
			Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:       1000,
			Action:       SkillFWOpApplyStatus,
			StateChoices: []int32{50080110, 50080111, 50080112, 50080113},
			ChoiceCount:  2,
			Duration:     2,
		}}}, true

	case 15500018:
		// PreloadSkillSubtable1:22 pool + user-authorized calibration 2026-11-28:
		// 1 buff from {50999055 免疫, 50999056 无敌} rolled independently per living ally, Duration 1.
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:       skillsFullExactSource(15500018, 1, "对全体友方施放1个随机增益效果(PreloadSkillSubtable1:22 免疫/无敌2选1,持续1回合)"),
			Phase:        "after-action",
			Audience:     "allies",
			Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:       1000,
			Action:       SkillFWOpApplyStatus,
			StateChoices: []int32{50999055, 50999056},
			ChoiceCount:  1,
			Duration:     1,
		}}}, true

	case 15108002:
		// PreloadSkillSubtable3:40 pool + user-authorized calibration 2026-11-28:
		// 2 distinct self buffs from {150108001..150108004}, Duration 2.
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:       skillsFullExactSource(15108002, 1, "为自身添加2个随机增益状态(PreloadSkillSubtable3:40 150108001..004 4选2不重复,持续2回合)"),
			Phase:        "after-action",
			Audience:     "self",
			Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:       1000,
			Action:       SkillFWOpApplyStatus,
			StateChoices: []int32{150108001, 150108002, 150108003, 150108004},
			ChoiceCount:  2,
			Duration:     2,
		}}}, true

	case 15500001:
		// PreloadSkillSubtable1:5 pool + user-authorized calibration 2026-11-28:
		// All 5 debuffs (50999201->50000017, 50999202->50000033, 50999209->50000057, 50999214->50000065, 50999204->50000082), Duration 2, 100%, resistible.
		cond := SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}
		src := skillsFullExactSource(15500001, 1, "对单体敌方目标施加多种减益状态，持续 2 回合(PreloadSkillSubtable1:5 全5态)")
		states := []int32{50000017, 50000033, 50000057, 50000065, 50000082}
		effs := make([]SkillAllEffect, 0, len(states))
		for _, sid := range states {
			effs = append(effs, SkillAllEffect{
				Source:    src,
				Phase:     "after-hit",
				Audience:  "primary",
				Condition: cond,
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   sid,
				Duration:  2,
				Debuff:    true,
			})
		}
		return SkillAllRule{Effects: effs}, true

	case 15500003:
		// PreloadSkillSubtable1:7 pool + user-authorized calibration 2026-11-28:
		// All 3 DoTs (50000311 腐蚀, 50000331 电击, 50000351 烧伤), Duration 2, 100%, resistible, with caster ATK snapshot.
		cond := SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}
		src := skillsFullExactSource(15500003, 1, "对单体敌方目标施加多种持续伤害效果，持续 2 回合(PreloadSkillSubtable1:7 全3态)")
		states := []int32{50000311, 50000331, 50000351}
		effs := make([]SkillAllEffect, 0, len(states))
		for _, sid := range states {
			effs = append(effs, SkillAllEffect{
				Source:    src,
				Phase:     "after-hit",
				Audience:  "primary",
				Condition: cond,
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   sid,
				Duration:  2,
				Debuff:    true,
			})
		}
		return SkillAllRule{Effects: effs}, true

	case 15500005:
		// PreloadSkillSubtable1:9 pool + user-authorized calibration 2026-11-28:
		// All 3 hindrances (50000271 不可强化, 50000291 不可恢复, 50999040 束缚/50999609), Duration 2, 100%, resistible.
		cond := SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}
		src := skillsFullExactSource(15500005, 1, "对单体敌方目标施加多种妨害效果，持续 2 回合(PreloadSkillSubtable1:9 全3态)")
		states := []int32{50000271, 50000291, 50999040}
		effs := make([]SkillAllEffect, 0, len(states))
		for _, sid := range states {
			effs = append(effs, SkillAllEffect{
				Source:    src,
				Phase:     "after-hit",
				Audience:  "primary",
				Condition: cond,
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   sid,
				Duration:  2,
				Debuff:    true,
			})
		}
		return SkillAllRule{Effects: effs}, true

	case 15007881:
		// PreloadSkillSubtable pool + user-authorized calibration 2026-11-28:
		// 50% post-attack chase (11007884 AoE at 0.60x, non-recursive).
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:      skillsFullExactSource(15007881, 1, "攻击后有 50% 的概率使用削弱的「非常规集束炸弹」进行 1 次追击(0.60x)"),
			Phase:       "after-action",
			Audience:    "self",
			Condition:   SkillAllCondition{Subject: "self", Kind: "normal-action"},
			Chance:      500,
			Action:      SkillFWOpAppendCast,
			Count:       1,
			AppendSkill: SkillFWSkillKey{Space: SkillFWSpaceEnemy, ID: 15007881, Level: 1},
			AppendStage: 4,
		}}}, true

	case 15900205:
		// PreloadSkillSubtable pool + user-authorized calibration 2026-11-28:
		// Extend target's existing finite debuffs by +1t, then apply 1t resistible Shock (50000331) with caster ATK snapshot;
		// bogus Desc2=50193320 is suppressed in active_buffs.go (and via active-state yield if ever present).
		cond := SkillAllCondition{Subject: "target", Kind: "not-deflected-or-dodged"}
		effects := []SkillAllEffect{
			{
				Source:       skillsFullExactSource(15900205, 1, "使目标附带的减益状态延长 1 回合"),
				Phase:        "after-hit",
				Audience:     "primary",
				Condition:    cond,
				Chance:       1000,
				Action:       SkillFWOpExtendStatus,
				StatusFilter: "debuff",
				Value:        SkillAllValue{Basis: "flat", Numerator: 1, Denominator: 1},
			},
			{
				Source:    skillsFullExactSource(15900205, 1, "造成 电击 状态，持续 1 回合"),
				Phase:     "after-hit",
				Audience:  "primary",
				Condition: cond,
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   50000331,
				Duration:  1,
				Debuff:    true,
			},
		}
		if rep, ok := batchAPhase3BActiveStateByItem(15900205, 1, 50193320); ok {
			effects = append(effects, SkillAllEffect{
				Source:    skillsFullExactSource(15900205, 1, "屏蔽模板 Desc2 误挂状态:"+itoa32(rep)),
				Phase:     "after-state",
				Audience:  "primary",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    0,
				Action:    SkillFWOpApplyStatus,
				StateID:   rep,
				Duration:  1,
				Debuff:    true,
				Replaces:  "active-state:" + itoa32(rep),
			})
		}
		return SkillAllRule{Effects: effects}, true

	// ---- From phase3b_nonplayer_s03 ----
	case 15708205:
		// 1st Electric remains on active_buffs.go (Desc2 50999802); 2nd ignore-resist Electric runs in after-state.
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:                skillsFullExactSource(15708205, 1, "造成 1 个无视抗性的〈电击〉状态，持续 2 回合"),
			Phase:                 "after-state",
			Audience:              "primary",
			Condition:             SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:                1000,
			Action:                SkillFWOpApplyStatus,
			StateID:               phase3bS02StateElectric,
			Duration:              2,
			Debuff:                true,
			IgnoreResistance:      true,
			SameCastMultiInstance: true,
		}}}, true

	case 15901406:
		// Suppress bogus template Desc2 buffs (50999001/02/09) and apply random ally -1 CD twice.
		cdReduce := SkillAllEffect{
			Source:      skillsFullExactSource(15901406, 1, "随机减少己方一个单位的技能冷却时间，重复 2 次"),
			Phase:       "after-action",
			Audience:    "random-allies",
			TargetCount: 1,
			Condition:   SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:      1000,
			Action:      SkillFWOpCD,
			CDMode:      "adjust",
			CDSlot:      0,
			Value:       SkillAllValue{Basis: "flat", Numerator: -1, Denominator: 1},
		}
		effects := []SkillAllEffect{cdReduce, cdReduce}
		for _, sp := range ActiveBuffSpecsForSkill(15901406, 1) {
			if sp.StateID <= 0 {
				continue
			}
			effects = append(effects, SkillAllEffect{
				Source:    skillsFullExactSource(15901406, 1, "屏蔽模板 Desc2 误挂状态:"+itoa32(sp.StateID)),
				Phase:     "after-state",
				Audience:  "allies",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    0,
				Action:    SkillFWOpApplyStatus,
				StateID:   sp.StateID,
				Duration:  2,
				Replaces:  "active-state:" + itoa32(sp.StateID),
			})
		}
		return SkillAllRule{Effects: effects}, true

	case 15901504:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(15901504, 1, "受到攻击后，清除自身 1 个减益状态"),
			Phase:     "event",
			Event:     "hit",
			OwnerRole: "target",
			Audience:  "self",
			Condition: SkillAllCondition{Subject: "self", Kind: "attack"},
			Chance:    1000,
			Action:    SkillFWOpCleanse,
			Count:     1,
		}}}, true

	// ---- From phase3b_nonplayer_s04 (formerly phase3bS04SkillAllRule) ----
	case 15902403:
		eff := SkillAllEffect{
			Source:                skillsFullExactSource(15902403, 1, "有 100% 的概率造成 2 个 烧伤 状态，持续 2 回合"),
			Phase:                 "after-state",
			Audience:              "enemies",
			Condition:             SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:                1000,
			Action:                SkillFWOpApplyStatus,
			StateID:               phase3bS04StateBurn,
			Duration:              2,
			Debuff:                true,
			SameCastMultiInstance: true,
		}
		return SkillAllRule{Effects: []SkillAllEffect{eff, eff}}, true

	case 15902407:
		eff := SkillAllEffect{
			Source:                skillsFullExactSource(15902407, 1, "有 100% 的概率造成 3 个 烧伤 状态，持续 2 回合"),
			Phase:                 "after-state",
			Audience:              "enemies",
			Condition:             SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:                1000,
			Action:                SkillFWOpApplyStatus,
			StateID:               phase3bS04StateBurn,
			Duration:              2,
			Debuff:                true,
			SameCastMultiInstance: true,
		}
		return SkillAllRule{Effects: []SkillAllEffect{eff, eff, eff}}, true

	case 15902429, 15902430, 15902431, 15902432:
		gateS3 := key.ID != 15902432
		condApply := SkillAllCondition{Subject: "self", Kind: "always"}
		if gateS3 {
			s3ID := int32(15902403)
			if key.ID == 15902431 {
				s3ID = 15902407
			}
			condApply = SkillAllCondition{Subject: "self", Kind: "cd-on-cooldown", Skill: SkillFWSkillKey{Space: SkillFWSpaceEnemy, ID: s3ID, Level: 1}}
		}
		applyAt := func(ev, role string) SkillAllEffect {
			return SkillAllEffect{
				Source:           skillsFullExactSource(key.ID, 1, "为全体敌方角色添加不可解除的 防御力下降 状态"),
				Phase:            "event",
				Event:            ev,
				OwnerRole:        role,
				Audience:         "enemies",
				Condition:        condApply,
				Chance:           1000,
				Action:           SkillFWOpApplyStatus,
				StateID:          phase3bS04StateDefDownPerm,
				Duration:         0,
				IgnoreResistance: true,
			}
		}
		clearOnDeath := SkillAllEffect{
			Source:      skillsFullExactSource(key.ID, 1, "死亡时解除不可解除的 防御力下降 状态"),
			Phase:       "event",
			Event:       "death",
			OwnerRole:   "target",
			Audience:    "enemies",
			Condition:   SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:      1000,
			Action:      SkillFWOpRemoveStatus,
			StateSource: "any",
			StateID:     phase3bS04StateDefDownPerm,
			Count:       -1,
		}
		effs := []SkillAllEffect{
			applyAt("battle-start", "actor"),
			applyAt("turn-end", "any"),
			applyAt("after-cast", "any"),
			clearOnDeath,
		}
		if gateS3 {
			s3ID := int32(15902403)
			if key.ID == 15902431 {
				s3ID = 15902407
			}
			condReady := SkillAllCondition{Subject: "self", Kind: "cd-ready", Skill: SkillFWSkillKey{Space: SkillFWSpaceEnemy, ID: s3ID, Level: 1}}
			for _, ev := range []struct{ ev, role string }{{"battle-start", "actor"}, {"turn-end", "any"}, {"after-cast", "any"}} {
				effs = append(effs, SkillAllEffect{
					Source:      skillsFullExactSource(key.ID, 1, "自身 3 技能可用时，解除不可解除的 防御力下降 状态"),
					Phase:       "event",
					Event:       ev.ev,
					OwnerRole:   ev.role,
					Audience:    "enemies",
					Condition:   condReady,
					Chance:      1000,
					Action:      SkillFWOpRemoveStatus,
					StateSource: "any",
					StateID:     phase3bS04StateDefDownPerm,
					Count:       -1,
				})
			}
		}
		return SkillAllRule{Effects: effs}, true

	case 15902605, 15902614, 15902615, 15902616:
		applyInv := func(ev, role string) SkillAllEffect {
			return SkillAllEffect{
				Source:    skillsFullExactSource(key.ID, 1, "场上有其他己方目标时，赋予自身无敌状态"),
				Phase:     "event",
				Event:     ev,
				OwnerRole: role,
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "other-ally-alive-count-at-least", Value: 1},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   phase3bS04StateInvinciblePerm,
				Duration:  0,
			}
		}
		removeInv := SkillAllEffect{
			Source:      skillsFullExactSource(key.ID, 1, "场上没有其他己方目标时，解除自身无敌状态"),
			Phase:       "event",
			Event:       "death",
			OwnerRole:   "any",
			Audience:    "self",
			Condition:   SkillAllCondition{Subject: "self", Kind: "other-ally-alive-count-below", Value: 1},
			Chance:      1000,
			Action:      SkillFWOpRemoveStatus,
			StateSource: "any",
			StateID:     phase3bS04StateInvinciblePerm,
			Count:       -1,
		}
		return SkillAllRule{Effects: []SkillAllEffect{
			applyInv("battle-start", "actor"),
			applyInv("death", "any"),
			removeInv,
		}}, true

	case 15902607:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(15902607, 1, "场上其他己方目标死亡时，赋予自身攻击力上升状态，持续 2 回合"),
			Phase:     "event",
			Event:     "death",
			OwnerRole: "target-other-ally",
			Audience:  "self",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   phase3bS04StateAtkUp,
			Duration:  2,
		}}}, true

	case 15902608:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(15902608, 1, "场上其他己方目标死亡时，自身攻击力提升15%"),
			Phase:     "event",
			Event:     "death",
			OwnerRole: "target-other-ally",
			Audience:  "self",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpDeriveAttr,
			ApplyTag:  "part04:15902608:atkup",
			AttrEnum:  config.BuffAttrAtkVary,
			Value:     SkillAllValue{Basis: "flat", Numerator: 150, Denominator: 1},
		}}}, true

	case 15905004:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(15905004, 1, "任意敌人回合结束时，推进自身行动条 10%"),
			Phase:     "event",
			Event:     "turn-end",
			OwnerRole: "actor-enemy",
			Audience:  "self",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpGauge,
			Value:     SkillAllValue{Basis: "flat", Numerator: 100, Denominator: 1},
		}}}, true

	case 15981864, 15981870:
		clearAura := func(ev, role string) SkillAllEffect {
			return SkillAllEffect{
				Source:    skillsFullExactSource(key.ID, 1, "任意角色使用技能后重新判定防御力下降光环"),
				Phase:     "event",
				Event:     ev,
				OwnerRole: role,
				Audience:  "enemies",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpClearDerived,
				ApplyTag:  phase3bS04TwinWhiteAuraTag,
			}
		}
		applyAura := func(ev, role string) SkillAllEffect {
			return SkillAllEffect{
				Source:    skillsFullExactSource(key.ID, 1, "自身处于防御力下降状态时，使全体敌方目标防御力下降 30%"),
				Phase:     "event",
				Event:     ev,
				OwnerRole: role,
				Audience:  "enemies",
				Condition: SkillAllCondition{Subject: "self", Kind: "has-influence", Value: 102},
				Chance:    1000,
				Action:    SkillFWOpDeriveAttr,
				ApplyTag:  phase3bS04TwinWhiteAuraTag,
				AttrEnum:  config.BuffAttrDefVary,
				Value:     SkillAllValue{Basis: "flat", Numerator: -300, Denominator: 1},
			}
		}
		return SkillAllRule{Effects: []SkillAllEffect{
			clearAura("battle-start", "actor"),
			applyAura("battle-start", "actor"),
			clearAura("after-cast", "any"),
			applyAura("after-cast", "any"),
			clearAura("death", "target"),
		}}, true

	case 15980231, 15980232, 15980233, 15980234, 15980235:
		// 15980231..15980235（冥海怒涛）在 skillall_part01 仅登记 SkillOverview 空间；
		// 敌方实机走 SkillFWSpaceEnemy，在此补齐敌方空间全体驱散（召唤由 wave2_np_b 负责）。
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(key.ID, 1, "解除目标 所有 增益状态"),
			Phase:     "after-hit",
			Audience:  "enemies",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpDispel,
			Count:     -1,
		}}}, true

	case 15910407:
		stunID := int32(50000201)
		spdDownID := int32(50000049)
		for _, sp := range ActiveBuffSpecsForSkill(key.ID, key.Level) {
			if sp.ItemShowID == 50999602 && sp.StateID > 0 {
				stunID = sp.StateID
			} else if sp.ItemShowID == 50999209 && sp.StateID > 0 {
				spdDownID = sp.StateID
			}
		}
		return SkillAllRule{Effects: []SkillAllEffect{
			{
				Source:    skillsFullExactSource(15910407, 1, "有 50% 概率对有 速度下降 状态的目标造成 眩晕 ，持续 1 回合"),
				Phase:     "after-state",
				Audience:  "enemies",
				Condition: SkillAllCondition{Subject: "target", Kind: "has-influence", Value: 109},
				Chance:    500,
				Action:    SkillFWOpApplyStatus,
				StateID:   stunID,
				Duration:  1,
				Debuff:    true,
				Replaces:  "active-state:" + itoa32(stunID),
			},
			{
				Source:    skillsFullExactSource(15910407, 1, "有 50% 概率造成 速度下降 状态，持续 2 回合"),
				Phase:     "after-state",
				Audience:  "enemies",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    500,
				Action:    SkillFWOpApplyStatus,
				StateID:   spdDownID,
				Duration:  2,
				Debuff:    true,
				Replaces:  "active-state:" + itoa32(spdDownID),
			},
		}}, true
	}
	return SkillAllRule{}, false
}

func batchAPhase3BActiveStateByItem(overviewID, level, itemShowID int32) (int32, bool) {
	for _, sp := range ActiveBuffSpecsForSkill(overviewID, level) {
		if sp.ItemShowID == itemShowID && sp.StateID > 0 {
			return sp.StateID, true
		}
	}
	return 0, false
}
