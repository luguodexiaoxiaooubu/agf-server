package combat

import (
	"sort"
)

// SkillFW live binding — t2 production adaptation (FULL_REPLACEMENT_DEFINITIONS).
//
// Freezes real fighter bindings (source/display/final) via the unique assembly
// exit SkillFWAssembleLoadout and installs the result on SkillFWLiveRuntime.
// Reuses the existing assembly/binding ownership pipeline; display IDs never
// grant qualification; version/BindingGen updates never rewrite in-flight casts.
//
// Source slots come from the fighter's current CombatSkill table (存档权威 via
// BuildAGSkillsFromIDs/BuildAGSkills/BuildEnemySkills + weaponSwappedSkills);
// morph forms are the current table (origin snapshot stays on
// Fighter.MorphOriginSkills for execution, not duplicated here); exclusive
// versions are the current table entries (fighter.WeaponID proves the mapping).
// Enemy keys keep SpaceEnemy separated from player SpaceSkillOverview (C1).

// SkillFWLiveStageTable maps each live skill key to its [SumID,BranchID] stage
// identity taken directly from CombatSkill (no guessing of sum/branch).
func SkillFWLiveStageTable(fighters []*CombatFighter) map[SkillFWSkillKey][2]int32 {
	out := make(map[SkillFWSkillKey][2]int32)
	for _, f := range fighters {
		if f == nil {
			continue
		}
		isEnemy := f.usesEnemySkillDefinitions()
		for _, sk := range f.Skills {
			if sk == nil || sk.OverviewID <= 0 {
				continue
			}
			key := SkillFWLiveSkillKey(isEnemy, sk.OverviewID, sk.SkillLevel)
			out[key] = [2]int32{sk.SumID, sk.BranchID}
		}
	}
	return out
}

// skillFWLiveFighterSlots returns the fighter skill slots in ascending order.
func skillFWLiveFighterSlots(f *CombatFighter) []int32 {
	if f == nil || len(f.Skills) == 0 {
		return nil
	}
	slots := make([]int32, 0, len(f.Skills))
	return skillFWLiveFighterSlotsInto(f, slots)
}

func skillFWLiveFighterSlotsInto(f *CombatFighter, buf []int32) []int32 {
	if f == nil || len(f.Skills) == 0 {
		return buf[:0]
	}
	slots := buf[:0]
	for slot := range f.Skills {
		slots = append(slots, slot)
	}
	sortInt32s(slots)
	return slots
}

// SkillFWLiveUnitInput builds one assembly unit input from a real fighter.
// Actor must already carry Gen (via rt.ActorLocked after SkillFWLiveLocked);
// a zero Actor keeps Gen 0 and is still assembled (tests may set Gen manually).
// BindingGen defaults to 1 when the fighter has no live revision yet.
func SkillFWLiveUnitInput(f *CombatFighter) SkillFWUnitLoadoutInput {
	isEnemy := f.usesEnemySkillDefinitions()
	space := SkillFWLiveSkillSpace(isEnemy)
	actor := f.skillFWActor
	bindingGen := f.skillFWBindingGen
	if bindingGen == 0 {
		bindingGen = 1
	}
	slots := skillFWLiveFighterSlots(f)
	var main SkillFWCompileSlotProbe
	_ = main
	var source SkillFWSourceSlot
	var sourceSpace SkillFWKeySpace
	var maxLevel int32
	var slotInputs []SkillFWSlotSourceInput
	for idx, slot := range slots {
		sk := f.Skills[slot]
		if sk == nil || sk.OverviewID <= 0 {
			continue
		}
		lvl := sk.SkillLevel
		if lvl <= 0 {
			lvl = 1
		}
		src := SkillFWSourceSlot{OverviewID: sk.OverviewID, Level: lvl}
		ml := SkillFWLiveMaxLevel(sk.OverviewID, isEnemy)
		if idx == 0 {
			source = src
			sourceSpace = space
			maxLevel = ml
		} else {
			slotInputs = append(slotInputs, SkillFWSlotSourceInput{Space: space, Source: src, MaxLevel: ml})
		}
	}
	return SkillFWUnitLoadoutInput{
		Actor:       actor,
		Source:      source,
		SourceSpace: sourceSpace,
		MaxLevel:    maxLevel,
		SlotInputs:  slotInputs,
		Display: SkillFWDisplayInput{
			ShowID:     f.ShowID,
			SkinShowID: 0,
		},
		BindingGen: bindingGen,
	}
}

// SkillFWLiveAssembleFighters freezes the battle loadout for real fighters.
// Returns the loadout, the side-aware translator, the stage table, and issues.
// Display/skin/show IDs never enter Final; qualification comes only from Source
// plus proven replace edges (none invented here).
func SkillFWLiveAssembleFighters(fighters []*CombatFighter, defs SkillFWDefinitionSource, rules SkillFWRuleVersion, playerSide, enemySide string) (SkillFWResolvedLoadout, *SkillFWActorTranslator, map[SkillFWSkillKey][2]int32, []SkillFWIssue) {
	units := make([]SkillFWUnitLoadoutInput, 0, len(fighters))
	for _, f := range fighters {
		if f == nil || len(f.Skills) == 0 {
			continue
		}
		units = append(units, SkillFWLiveUnitInput(f))
	}
	sort.Slice(units, func(i, j int) bool {
		a, b := units[i].Actor, units[j].Actor
		if a.Side != b.Side {
			return a.Side < b.Side
		}
		if a.Pos != b.Pos {
			return a.Pos < b.Pos
		}
		return a.Gen < b.Gen
	})
	loadout, issues := SkillFWAssembleLoadout(SkillFWLoadoutInput{
		FrozenAt: SkillFWFrozenAtBattleStart,
		Rules:    rules,
		Defs:     defs,
		Units:    units,
	})
	stage := SkillFWLiveStageTable(fighters)
	translator, trIssues := SkillFWNewActorTranslator(loadout, playerSide, enemySide)
	issues = append(issues, trIssues...)
	return loadout, translator, stage, issues
}

// SkillFWLiveInstallLoadout installs the frozen loadout on the live runtime.
// Caller must hold e.mu; stored in-flight results keep their BindingGen.
func SkillFWLiveInstallLoadout(rt *SkillFWLiveRuntime, loadout SkillFWResolvedLoadout) {
	rt.Loadout = SkillFWCloneResolvedLoadout(loadout)
	rt.eventMaskReady = false
	rt.freezeProgramsLocked()
}

// skillFWLiveInstallLoadoutOwned installs a freshly constructed loadout owned
// exclusively by the caller, avoiding a redundant deep clone.
func skillFWLiveInstallLoadoutOwned(rt *SkillFWLiveRuntime, loadout SkillFWResolvedLoadout) {
	rt.Loadout = loadout
	rt.eventMaskReady = false
	rt.freezeProgramsLocked()
}

// SkillFWLiveBindingGenFor returns the frozen Final binding generation for an
// actor in the installed loadout (0 when the actor is not bound).
func SkillFWLiveBindingGenFor(loadout SkillFWResolvedLoadout, actor SkillFWActorRef) uint32 {
	for _, u := range loadout.Units {
		if SkillFWActorEqual(u.Actor, actor) {
			return u.Final.BindingGen
		}
	}
	return 0
}

// SetLiveSkillChargeForTest updates a fixture's charge flag and rebuilds the
// frozen loadout through the same installer used at battle initialization.
func SetLiveSkillChargeForTest(engine *CombatEngine, actor *CombatFighter, skill *CombatSkill, charged bool) {
	if engine == nil || actor == nil || skill == nil {
		return
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	skill.IsCharge = charged
	skill.CurrentCD = 0
	engine.SkillFWInstallLiveBattleLocked()
}

// SkillFWLiveRefreshBindingForFighter rebuilds the ToSkillSet from the fighter's
// current Skills table and applies SkillFWRefreshBinding with the fighter's live
// BindingGen. Caller must have already mutated f.Skills and bumped the live
// generation via rt.RefreshBindingLocked(f); this only refreshes the frozen
// loadout copy and appends new effect ownership (never rewrites history).
func SkillFWLiveRefreshBindingForFighter(loadout SkillFWResolvedLoadout, rt *SkillFWLiveRuntime, f *CombatFighter, reason string, defs SkillFWDefinitionSource) (SkillFWResolvedLoadout, []SkillFWIssue) {
	isEnemy := f.usesEnemySkillDefinitions()
	slots := skillFWLiveFighterSlots(f)
	to := make([]SkillFWSkillKey, 0, len(slots))
	for _, slot := range slots {
		sk := f.Skills[slot]
		if sk == nil || sk.OverviewID <= 0 {
			continue
		}
		to = append(to, SkillFWLiveSkillKey(isEnemy, sk.OverviewID, sk.SkillLevel))
	}
	var from []SkillFWSkillKey
	for _, u := range loadout.Units {
		if SkillFWActorEqual(u.Actor, f.skillFWActor) {
			from = skillFWFlattenFinalBinding(u.Final)
			break
		}
	}
	change := SkillFWBindingChange{
		Actor:        f.skillFWActor,
		FromSkillSet: from,
		ToSkillSet:   to,
		BindingGen:   f.skillFWBindingGen,
		Reason:       reason,
	}
	if rt != nil {
		_ = rt
	}
	return SkillFWRefreshBinding(loadout, change, defs)
}

// SkillFWCompileSlotProbe keeps the live binding file referencing the compile
// slot convention without duplicating it (Slot == EffectKey.Slot order).
type SkillFWCompileSlotProbe struct{}
