package combat

import "strconv"

// SkillAllPart01Rules 是 part01 的唯一入口：按**精确命名空间 + overview + level** 返回本区
// 作者输入，其它键一律 false（不借邻级、不把敌方空间与技能空间合并）。
//
// 敌方单位在真实战斗中使用 SkillFWSpaceEnemy（skillfw_live_compile.go:82-115），因此
// 这里必须按 space 分流到独立键表，而不是一律拒绝敌方空间：拒绝等于让有敌方授予证据的
// 规则在真实敌方身上永不生效；两边同时启用则只允许在**各自**都有授予证据时成立。
// 输入 CombatSkill 是静态深拷贝；本函数不读战内 HP/CP/BUFF、不初始化随机、无副作用。
func SkillAllPart01Rules(key SkillFWSkillKey, sk CombatSkill) (SkillAllRule, bool) {
	var rule SkillAllRule
	var ok bool
	switch key.Space {
	case SkillFWSpaceSkillOverview:
		rule, ok = skillAllPart01Table[key]
	case SkillFWSpaceEnemy:
		rule, ok = skillAllPart01EnemyTable[key]
		if !ok {
			rule, ok = skillsBulkPart01EnemyRule(key)
		}
	default:
		return SkillAllRule{}, false
	}
	if !ok {
		return SkillAllRule{}, false
	}
	return skillAllPart01ResolveEffects(key, rule)
}

// skillAllPart01ResolveEffects 把 init 阶段的 Desc2 解析标记（resolve:<itemShow>）在
// 提供者调用时转成真实 StateID + active-state 接管 token。解析不到即整条规则不登记：
// 宁可不生效，也不用猜测的状态或默认一回合凑一个效果（文档 §D）。
func skillAllPart01ResolveEffects(key SkillFWSkillKey, rule SkillAllRule) (SkillAllRule, bool) {
	const marker = "resolve:"
	out := SkillAllRule{Effects: make([]SkillAllEffect, 0, len(rule.Effects))}
	for _, e := range rule.Effects {
		if len(e.Replaces) > len(marker) && e.Replaces[:len(marker)] == marker {
			item, err := strconv.Atoi(e.Replaces[len(marker):])
			if err != nil {
				return SkillAllRule{}, false
			}
			state, ok := skillAllPart01Desc2State(key.ID, key.Level, int32(item))
			if !ok {
				return SkillAllRule{}, false
			}
			e.StateID = state
			e.Replaces = "active-state:" + itoa32(state)
		}
		out.Effects = append(out.Effects, e)
	}
	return out, true
}

func init() {
	SkillAllRegisterPartition("part01", SkillAllPart01Rules)
}
