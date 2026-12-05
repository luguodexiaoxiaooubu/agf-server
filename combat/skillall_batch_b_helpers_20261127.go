package combat

import (
	"fmt"
)

func (rt *SkillFWLiveRuntime) skillAllExecuteDetonate(owner, target *CombatFighter, e SkillAllEffect, value int64, native *SkillExecutionResult) int {
	if rt == nil || rt.Engine == nil || owner == nil || target == nil || target.IsDead {
		return 0
	}
	var matchFn func(int32) bool
	switch e.DetonateKind {
	case "shock":
		matchFn = isElectricBuffState
	case "burn":
		matchFn = isBurnBuffState
	case "corrosion":
		matchFn = isCorrosionBuffState
	case "any":
		matchFn = nil
	default:
		return 0
	}
	maxCount := e.Count
	if maxCount < 0 {
		maxCount = 0
	}
	factor := float64(value) / 1000.0
	if factor <= 0 {
		return 0
	}
	dmg := skillFullDetonateDOTLocked(rt.Engine, owner, target, matchFn, maxCount, factor, native)
	if dmg > 0 {
		return 1
	}
	return 0
}

func (rt *SkillFWLiveRuntime) skillAllExecuteAllyAssist(owner, target *CombatFighter, step SkillAllStep, e SkillAllEffect, native *SkillExecutionResult) int {
	if rt == nil || rt.Engine == nil || owner == nil || owner.IsDead || target == nil || target.IsDead || target.Side == owner.Side {
		return 0
	}
	eng := rt.Engine
	switch e.AssistMode {
	case "random":
		helper := part04PickAssistAlly(eng, owner, "random")
		if helper == nil {
			return 0
		}
		tag := fmt.Sprintf("skillall:%d:%d:assist", step.Spec.Key.Skill.ID, step.Spec.Key.Skill.Level)
		if part04RunAssistSlot1(eng, helper, target, tag) {
			return 1
		}
		return 0
	case "t125-random":
		sk := rt.skillAllHeldSkill(owner, step.Spec.Key.Skill)
		if sk == nil {
			sk = &CombatSkill{OverviewID: step.Spec.Key.Skill.ID, SkillLevel: step.Spec.Key.Skill.Level}
		}
		before := len(eng.t60Actions)
		eng.t125QueueAssistLocked(owner, sk, []*CombatFighter{target}, native, t125Spec{
			OwnerOv:      step.Spec.Key.Skill.ID,
			Level:        step.Spec.Key.Skill.Level,
			Kind:         t125KindAssistTarget,
			AssistRandom: 1,
		})
		if len(eng.t60Actions) > before {
			return 1
		}
		return 0
	default:
		return 0
	}
}
