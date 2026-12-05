package combat

import (
	"math"
	"strings"
)

// skillFWBattleSeedOverrideForTest 仅供测试固定某场/全部场战斗 RNG 种子；
// 生产恒为 nil（#21 的独立每场种子派生语义丝毫不动）。
var skillFWBattleSeedOverrideForTest func(*CombatEngine) (uint64, bool)

// SetBattleSeedForTest 仅供 server/tests 使用：注入固定 RNG 种子钩子，返回恢复闭包
// （t.Cleanup/defer 调用还原）。nil 钩子 / 钩子返回 ok=false 时完全走原
// skillFWBattleSeed 派生（SessionID+BattleID+UID+playerSide，Batch 5 #21 语义不变）。
func SetBattleSeedForTest(fn func(*CombatEngine) (uint64, bool)) func() {
	prev := skillFWBattleSeedOverrideForTest
	skillFWBattleSeedOverrideForTest = fn
	return func() { skillFWBattleSeedOverrideForTest = prev }
}

// skillFWBattleSeed binds a battle RNG to the real battle identity. SessionID is
// the opaque battle/session identity supplied by the entry point. BattleID and
// UID keep simultaneous battles from sharing a seed.
func skillFWBattleSeed(e *CombatEngine) uint64 {
	if fn := skillFWBattleSeedOverrideForTest; fn != nil {
		if seed, ok := fn(e); ok {
			return seed
		}
	}
	h := uint64(1469598103934665603)
	mix := func(v uint64) {
		h ^= v
		h *= 1099511628211
	}
	mix(skillFWStringHash(e.SessionID))
	mix(uint64(int64(e.BattleID)))
	mix(uint64(int64(e.UID)))
	mix(skillFWStringHash(string(e.playerSide)))
	return h
}

// currentRollKeyLocked builds the identity for a draw from the currently
// committed operation. Compatibility callbacks that are not executing an
// operation receive a stable Wave/Round identity instead of a fixed value.
// The caller must hold Engine.mu.
func (rt *SkillFWLiveRuntime) currentRollKeyLocked(target *CombatFighter, axis, cause string, ordinal uint16) SkillFWRollKey {
	key := SkillFWRollKey{
		BattleID: int64(rt.Engine.BattleID),
		Scope:    SkillFWIdemScopeCast,
		Axis:     axis,
		Ordinal:  ordinal,
		Cause:    cause,
	}
	if frame := rt.currentResult; frame != nil && len(frame.Operations) > 0 {
		operation := frame.Operations[len(frame.Operations)-1]
		key.Effect = operation.Effect
		key.InvocationID = operation.InvocationID
		key.CastOrSettlementID = frame.CastID
		if frame.SettlementID != 0 {
			key.CastOrSettlementID = frame.SettlementID
			key.Scope = SkillFWIdemScopeSettlement
		}
	} else if strings.HasPrefix(cause, "legacy:random-targets:") {
		key.AmbientID = uint64(uint32(rt.Engine.Wave))<<32 | uint64(uint32(rt.Engine.Round))
	} else {
		key.AmbientID = rt.RNG.nextAmbientID()
	}
	if target != nil {
		ref := rt.ActorLocked(target)
		key.Target = &ref
	}
	return key
}

func (rt *SkillFWLiveRuntime) rollBasisPointsLocked(target *CombatFighter, chance int32, axis, cause, source string, ordinal uint16) bool {
	if rt == nil || rt.RNG == nil {
		return false
	}
	switch {
	case chance < 0:
		chance = 0
	case chance > 10000:
		chance = 10000
	}
	record, issues := rt.RNG.SkillFWDrawBasisPoints(rt.currentRollKeyLocked(target, axis, cause, ordinal), chance, source)
	return !skillFWHasBlockingIssue(issues) && record.Outcome
}

func (rt *SkillFWLiveRuntime) rollPermilleLocked(target *CombatFighter, chance int32, axis, cause, source string, ordinal uint16) bool {
	if rt == nil || rt.RNG == nil {
		return false
	}
	switch {
	case chance < 0:
		chance = 0
	case chance > 1000:
		chance = 1000
	}
	record, issues := rt.RNG.SkillFWDraw(rt.currentRollKeyLocked(target, axis, cause, ordinal), chance, source)
	return !skillFWHasBlockingIssue(issues) && record.Outcome
}

func (rt *SkillFWLiveRuntime) rollPercentLocked(target *CombatFighter, chance int32, axis, cause, source string, ordinal uint16) bool {
	switch {
	case chance <= 0:
		return rt.rollBasisPointsLocked(target, 0, axis, cause, source, ordinal)
	case chance >= 100:
		return rt.rollBasisPointsLocked(target, 10000, axis, cause, source, ordinal)
	default:
		return rt.rollBasisPointsLocked(target, chance*100, axis, cause, source, ordinal)
	}
}

func (rt *SkillFWLiveRuntime) rollChanceLocked(target *CombatFighter, chance float64, cause, source string, ordinal uint16) bool {
	if math.IsNaN(chance) || chance <= 0 {
		return rt.rollBasisPointsLocked(target, 0, SkillFWRollAxisTrigger, cause, source, ordinal)
	}
	if chance >= 1 {
		return rt.rollBasisPointsLocked(target, 10000, SkillFWRollAxisTrigger, cause, source, ordinal)
	}
	return rt.rollBasisPointsLocked(target, int32(math.Round(chance*10000)), SkillFWRollAxisTrigger, cause, source, ordinal)
}

func (rt *SkillFWLiveRuntime) rollCriticalLocked(target *CombatFighter, chance int32, cause, source string, ordinal uint16) bool {
	return rt.rollBasisPointsLocked(target, chance, SkillFWRollAxisCritical, cause, source, ordinal)
}

func (e *CombatEngine) rollCriticalLocked(target *CombatFighter, chance int32, cause string) bool {
	if e == nil || chance <= 0 {
		return false
	}
	return e.SkillFWLiveLocked().rollCriticalLocked(target, chance, cause, cause, 0)
}

func (e *CombatEngine) rollChanceLocked(target *CombatFighter, chance float64, cause string) bool {
	if e == nil {
		return false
	}
	return e.SkillFWLiveLocked().rollChanceLocked(target, chance, cause, cause, 0)
}

func (e *CombatEngine) rollActiveBuffProbabilityLocked(target *CombatFighter, chance int32, cause string, ordinal uint16) bool {
	if probabilityRollerCustom {
		return probabilityRoller(chance)
	}
	return e.SkillFWLiveLocked().rollPercentLocked(target, chance, SkillFWRollAxisTrigger, cause, cause, ordinal)
}

func (e *CombatEngine) debuffResistedLocked(caster, target *CombatFighter, spec ActiveBuffSpec, cause string, ordinal uint16) bool {
	if caster == nil || target == nil {
		return false
	}
	if debuffResistanceHookForTest != nil {
		return debuffResistanceHookForTest(caster, target, spec)
	}
	chance := EffectHitPermille(caster, target)
	if outcome, known := effectHitRollForTest(chance); known {
		return outcome
	}
	rt := e.SkillFWLiveLocked()
	record, issues := rt.RNG.SkillFWDrawBasisPoints(
		rt.currentRollKeyLocked(target, SkillFWRollAxisStatusHit, cause, ordinal),
		chance,
		cause+":EffectHitPermille",
	)
	if skillFWHasBlockingIssue(issues) {
		return true
	}
	// SkillFWDrawBasisPoints.Outcome means "hit". This function's true result
	// means "resisted", matching effectHitRoller and the test hook.
	return !record.Outcome
}

func (e *CombatEngine) rollUniformIndexLocked(target *CombatFighter, population int32, axis, cause, source string, ordinal uint16) int32 {
	if e == nil || population <= 1 {
		return 0
	}
	rt := e.SkillFWLiveLocked()
	idx, issues := rt.RNG.SkillFWDrawIndex(rt.currentRollKeyLocked(target, axis, cause, ordinal), population, source)
	if skillFWHasBlockingIssue(issues) || idx < 0 || idx >= population {
		return 0
	}
	return idx
}

func (e *CombatEngine) chooseRandomFightersLocked(pool []*CombatFighter, count int32, cause, source string) []*CombatFighter {
	if e == nil || len(pool) == 0 || count <= 0 {
		return nil
	}
	if int(count) >= len(pool) {
		out := make([]*CombatFighter, len(pool))
		copy(out, pool)
		return out
	}
	rt := e.SkillFWLiveLocked()
	refs := make([]SkillFWActorRef, 0, len(pool))
	byRef := make(map[SkillFWActorRef]*CombatFighter, len(pool))
	for _, f := range pool {
		if f == nil {
			continue
		}
		ref := rt.ActorLocked(f)
		if _, exists := byRef[ref]; exists {
			continue
		}
		refs = append(refs, ref)
		byRef[ref] = f
	}
	if len(refs) == 0 {
		return nil
	}
	key := rt.currentRollKeyLocked(nil, SkillFWRollAxisTargetSelection, cause, 0)
	selected, issues := rt.RNG.SkillFWChooseTargets(key, refs, count, source)
	if skillFWHasBlockingIssue(issues) {
		return nil
	}
	out := make([]*CombatFighter, 0, len(selected))
	for _, ref := range selected {
		if f := byRef[ref]; f != nil {
			out = append(out, f)
		}
	}
	return out
}

func (e *CombatEngine) rollPermIndicesLocked(target *CombatFighter, population, count int, axis, cause, source string) []int {
	if population <= 0 || count <= 0 {
		return nil
	}
	if count > population {
		count = population
	}
	pool := make([]int, population)
	for i := range pool {
		pool[i] = i
	}
	out := make([]int, 0, count)
	for i := 0; i < count; i++ {
		rem := len(pool) - i
		pick := i + int(e.rollUniformIndexLocked(target, int32(rem), axis, cause, source, uint16(i)))
		pool[i], pool[pick] = pool[pick], pool[i]
		out = append(out, pool[i])
	}
	return out
}

func (e *CombatEngine) rollT52PercentLocked(target *CombatFighter, percent int32, cause string, ordinal uint16) bool {
	if percent >= 100 {
		return true
	}
	if percent <= 0 {
		return false
	}
	if t52RollCustom && t52RollFn != nil {
		return t52RollFn(percent)
	}
	return e.SkillFWLiveLocked().rollPercentLocked(target, percent, SkillFWRollAxisTrigger, cause, cause, ordinal)
}

func (e *CombatEngine) superCatRollPermilleLocked(target *CombatFighter, permille int32, cause string, ordinal uint16) bool {
	if permille <= 0 {
		return false
	}
	if permille >= 1000 {
		return true
	}
	if probabilityRollerCustom && probabilityRoller != nil {
		pct := (permille + 5) / 10
		if pct <= 0 {
			pct = 1
		}
		return probabilityRoller(pct)
	}
	return e.SkillFWLiveLocked().rollPermilleLocked(target, permille, SkillFWRollAxisTrigger, cause, cause, ordinal)
}
