package combat

import "sync"

type enemyCatballChaseGoal struct {
	SourceID  int32
	LaserID   int32
	CarrierID int32
}

var enemyCatballChaseGoals = [...]enemyCatballChaseGoal{
	{SourceID: 15100201, LaserID: 15100202, CarrierID: 60000019},
	{SourceID: 15100205, LaserID: 15100206, CarrierID: 20412002},
	{SourceID: 15107001, LaserID: 15107002, CarrierID: 60000020},
	{SourceID: 15107003, LaserID: 15107004, CarrierID: 20412070},
	{SourceID: 15107101, LaserID: 15107102, CarrierID: 20100071},
	{SourceID: 15107103, LaserID: 15107104, CarrierID: 20412071},
}

var (
	enemyCatballChaseGoalInstallOnce sync.Once
	enemyCatballChaseDeadTargetGuard sync.Map
)

func enemyCatballChaseGoalBySource(sourceID int32) (enemyCatballChaseGoal, bool) {
	for _, goal := range enemyCatballChaseGoals {
		if goal.SourceID == sourceID {
			return goal, true
		}
	}
	return enemyCatballChaseGoal{}, false
}

func enemyCatballChaseGoalInstall() {
	for _, goal := range enemyCatballChaseGoals {
		delete(t182G4ProbChaseSkills, goal.SourceID)
	}
	enemyCatballChaseGoalInstallOnce.Do(func() {
		rules := make(map[int32]SkillFullModifierRule, len(enemyCatballChaseGoals))
		for _, goal := range enemyCatballChaseGoals {
			rules[goal.SourceID] = SkillFullModifierRule{
				PostHit: enemyCatballChaseGuardPostHit,
				PostCastPreSnapshot: func(_ *CombatEngine, _ *CombatFighter, _ *CombatSkill, _ []*CombatFighter, _ int, _ bool, res *SkillExecutionResult) {
					enemyCatballChaseClearDeadTargetGuard(res)
				},
				PostCastAfterReset: func(_ *CombatEngine, _ *CombatFighter, _ *CombatSkill, _ []*CombatFighter, _ int, _ bool, res *SkillExecutionResult) {
					enemyCatballChaseClearDeadTargetGuard(res)
				},
			}
		}
		RegisterSkillFullModifierPartition("PART04", rules)
	})
}

func enemyCatballChaseGuardPostHit(_ *CombatEngine, _ *CombatFighter, target *CombatFighter, _ *CombatSkill, _ int32, _ bool, res *SkillExecutionResult) {
	if res == nil || target == nil || !target.IsDead {
		return
	}
	if _, loaded := enemyCatballChaseDeadTargetGuard.LoadOrStore(res, struct{}{}); loaded {
		return
	}
	res.TargetHits = append([]TargetHit{{
		PosIndex:   0,
		DmgType:    DmgTypeOrdinary,
		MainTarget: true,
		Side:       target.Side,
	}}, res.TargetHits...)
}

func enemyCatballChaseClearDeadTargetGuard(res *SkillExecutionResult) {
	if res == nil {
		return
	}
	if _, loaded := enemyCatballChaseDeadTargetGuard.LoadAndDelete(res); !loaded {
		return
	}
	kept := res.TargetHits[:0]
	for _, hit := range res.TargetHits {
		if hit.PosIndex == 0 && hit.MainTarget && hit.DamageValue == 0 && hit.SegCount == 0 {
			continue
		}
		kept = append(kept, hit)
	}
	res.TargetHits = kept
}
