package combat

// alice_target_n15c.go — N15-C：15006302（AG10000063 爱丽丝 S2，L1..4）
// 「高举魔杖，使除自身以外单体己方目标获得〈追加回合〉；并推进自身行动条
//  20%/30%/30%/40%。」（I18nData_Xls.lua:24698-24701；maxLevel=4/isPassive=0/pos=2）
//
// 本文件只补「除自身以外」的**目标选择一致性**，不重复既有实现：
//   - TargetMarkList（6014/6016 marklist）把施法者从可选位置里去掉；
//   - 施放准备（skillFWCastPrepareLocked）收到 self（自动或手选）时，沿既有
//     SelectSkillTargets 的同一语义回退到有效非自身同侧存活友方；正常指定保留。
// 追加回合入队（t39QueueExtraTurnLocked → extraTurnQueue）、11026 表现、
// 自身行动条（b3L03AliceSelfGauge → postActionProceeding，20/30/30/40%）、
// CD 全部走既有实现，本文件一处不改。
//
// 边界（原版未知，不臆造）：场上没有其他存活友方时 targets 置空——0 次入队、
// 不伪造对 self 的授予，保留既有自身推条与 CD；不添加「拒绝施放」分支。

const n15cAliceOverview int32 = 15006302

// n15cAliceSkill 精确判定 15006302 的 L1..L4（maxLevel=4）。
// L0/L-1 等非法等级一律不接管：不借任何默认等级、不扩大本 consumer 的权限，
// 保持这些行的既有行为（marklist 不排除 self、施放目标选择不变）。
func n15cAliceSkill(sk *CombatSkill) bool {
	if sk == nil || (sk.OverviewID != n15cAliceOverview && sk.OverviewID != 15006304) {
		return false
	}
	lv := sk.SkillLevel
	return lv >= 1 && lv <= 4
}

// n15cAliceExcludesSelfMarklist：marklist 与施放同源的排除 self 判据。
func n15cAliceExcludesSelfMarklist(sk *CombatSkill) bool { return n15cAliceSkill(sk) }

// n15cAliceResolveCastTargets 解析 15006302 的实际施放对象。
//
// 口径（与 SelectSkillTargets 同源，不另造启发式）：
//   - targetPos 是有效非自身存活同侧单位 ⇒ 正常指定，直接保留（amount==1 时）；
//   - self（targetPos==施法者站位）或自动（targetPos<=0/无效）⇒ 从去掉自身的
//     同侧池按原 SelectSkillTargets 回退到有效非自身存活友方；
//   - 没有有效非自身友方 ⇒ (nil, 0)：不伪造对 self 的选中。
func n15cAliceResolveCastTargets(pool map[int32]*CombatFighter, actor *CombatFighter, amount, targetOnly, targetPos int32) ([]*CombatFighter, int32) {
	if actor == nil || len(pool) == 0 {
		return nil, 0
	}
	if amount == 1 && targetOnly != 1 && targetPos > 0 && targetPos != actor.Position {
		if u := pool[targetPos]; u != nil && !u.IsDead {
			return []*CombatFighter{u}, targetPos
		}
	}
	filtered := make(map[int32]*CombatFighter, len(pool))
	for pos, u := range pool {
		if pos == actor.Position {
			continue
		}
		filtered[pos] = u
	}
	targets := SelectSkillTargets(filtered, amount, targetOnly, targetPos)
	if len(targets) == 0 {
		return nil, 0
	}
	return targets, targets[0].Position
}
