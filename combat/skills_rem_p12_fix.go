package combat

// skills_rem_p12_fix.go 集中放置 Part 01/02 剩余可证条款的补充实装（2026-11-21）。

const skillsRemP12ShockStateID int32 = 50000331

// skillsRemP12Part02Rule 返回本批在 Part 02 敌方命名空间落地的可证规则。
//
// 当前条目：
//   - 15904205 L1（EnemyData_Xls_3.lua:1781-1786，30000405..30000410 黄章鱼P2/P3 admissionSkill）：
//     I18nData_Xls_1.lua:862 Skilloverview_lv1Desc_15904205：
//     「对单体敌方目标造成伤害，优先攻击编队 1 号位的目标。攻击后若目标生命值比例低于 50% ，
//     则对全体敌方目标造成 电击 状态，持续 2 回合。」
//   - 编队 1 号位优先已由 ai.go:117 承担；
//   - 半血电击在此以 after-hit / enemies / selected hp-below(500) / StateID 50000331 / Duration 2 落地
//     （严格小于 50%，等于 50% 不触发；Debuff=true 走正常效果命中/抵抗门与 SourceAtkSnapshot）。
func skillsRemP12Part02Rule(key SkillFWSkillKey, _ CombatSkill) (SkillAllRule, bool) {
	if key != SkillFWLiveSkillKey(true, 15904205, 1) {
		return SkillAllRule{}, false
	}
	src := SkillFWSourceRef{
		Kind:                  SkillFWSrcI18nExact,
		Path:                  "work/device_lua_all/I18nData_Xls_1.lua:862/Skilloverview_lv1Desc_15904205",
		Hash:                  "unknown",
		Version:               "work/device_lua_all I18nData_Xls_1 + EnemyData_Xls_3:1781-1786 (30000405..30000410)",
		ModifiedStatus:        "unknown",
		AdoptedInterpretation: "攻击后若目标生命值比例低于50%（严格<500‰），则对全体敌方目标造成电击(50000331)状态，持续2回合",
		State:                 SkillFWEvVerified,
	}
	return SkillAllRule{
		Effects: []SkillAllEffect{{
			Source:    src,
			Phase:     "after-hit",
			Audience:  "enemies",
			Condition: SkillAllCondition{Subject: "selected", Kind: "hp-below", Value: 500},
			Chance:    1000,
			Action:    SkillFWOpApplyStatus,
			StateID:   skillsRemP12ShockStateID,
			Duration:  2,
			Debuff:    true,
		}},
	}, true
}
