package combat

// CombatFormChange 返回自动战斗方案选择使用的「当前形态」：0=基础形态，1=变身形态。
//
// 形态真源：CombatFighter.MorphOriginSkills（t21 组06）。变身首次写入非 nil
// 变形前技能快照（special_skills.go morphLocked），退出修罗/变身时清回 nil
// （hero_batch06_residual.go 退出形态路径），因此它是战斗内唯一可靠且双向翻转的形态标志。
//
// 只读 helper：不改 CombatFighter（types.go 是高冲突结构体），不做任何副作用；
// 未变身/空单位恒返回 0，保证普通战姬的自动战斗行为逐字节不变。
func CombatFormChange(f *CombatFighter) int32 {
	if f != nil && f.MorphOriginSkills != nil {
		return 1
	}
	return 0
}
