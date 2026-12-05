package combat

import (
	"server/config"
	"server/skilltext"
)

type combatSkillTextParseKey struct {
	mgr             *config.ConfigManager
	ov              *config.SkillOverviewConfig
	descTbl         *skilltext.DescTable
	textDescEnabled bool
	ovID            int32
	level           int32
}

type combatSkillEpochParseKey struct {
	mgr             *config.ConfigManager
	ov              *config.SkillOverviewConfig
	descTbl         *skilltext.DescTable
	epoch           [4]uintptr
	textDescEnabled bool
	ovID            int32
	level           int32
}

// combatSkillTextKey builds a cache key for exact-level text parsers (preserving t144IllegalLevelQueries).
func combatSkillTextKey(ovID, level int32) (combatSkillTextParseKey, bool) {
	if ovID <= 0 || level <= 0 {
		return combatSkillTextParseKey{}, false
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return combatSkillTextParseKey{}, false
	}
	ov, ok := mgr.GetSkillOverview(ovID)
	if !ok || ov == nil {
		return combatSkillTextParseKey{}, false
	}
	if !ov.TextLevelLegal(level) {
		t144IllegalLevelQueries.Add(1)
		return combatSkillTextParseKey{}, false
	}
	return combatSkillTextParseKey{
		mgr:             mgr,
		ov:              ov,
		descTbl:         skilltext.DefaultDescTable(),
		textDescEnabled: skilltext.TextDescEnabled(),
		ovID:            ovID,
		level:           level,
	}, true
}

// combatSkillRawKey builds a cache key for parsers that normalize level <= 0 to 1 without TextLevelLegal gating.
func combatSkillRawKey(ovID, level int32) (combatSkillTextParseKey, bool) {
	if ovID <= 0 {
		return combatSkillTextParseKey{}, false
	}
	if level <= 0 {
		level = 1
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return combatSkillTextParseKey{}, false
	}
	ov, ok := mgr.GetSkillOverview(ovID)
	if !ok || ov == nil {
		return combatSkillTextParseKey{}, false
	}
	return combatSkillTextParseKey{
		mgr:             mgr,
		ov:              ov,
		descTbl:         skilltext.DefaultDescTable(),
		textDescEnabled: skilltext.TextDescEnabled(),
		ovID:            ovID,
		level:           level,
	}, true
}

// combatSkillEpochKey builds a cache key that also tracks Buffstate/Itemshow epochs.
func combatSkillEpochKey(ovID, level int32) (combatSkillEpochParseKey, bool) {
	if ovID <= 0 {
		return combatSkillEpochParseKey{}, false
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return combatSkillEpochParseKey{}, false
	}
	ov, ok := mgr.GetSkillOverview(ovID)
	if !ok || ov == nil {
		return combatSkillEpochParseKey{}, false
	}
	if level <= 0 {
		level = 1
	}
	return combatSkillEpochParseKey{
		mgr:             mgr,
		ov:              ov,
		descTbl:         skilltext.DefaultDescTable(),
		epoch:           mgr.BuffStateCacheEpoch(),
		textDescEnabled: skilltext.TextDescEnabled(),
		ovID:            ovID,
		level:           level,
	}, true
}

// combatSortedSkillSlotsInto returns sorted slot keys of f.Skills using caller-provided stack storage when large enough.
func combatSortedSkillSlotsInto(f *CombatFighter, dst []int32) []int32 {
	if f == nil || len(f.Skills) == 0 {
		return nil
	}
	slots := dst[:0]
	if cap(slots) < len(f.Skills) {
		slots = make([]int32, 0, len(f.Skills))
	}
	for slot := range f.Skills {
		slots = append(slots, slot)
	}
	for i := 1; i < len(slots); i++ {
		v := slots[i]
		j := i
		for j > 0 && slots[j-1] > v {
			slots[j] = slots[j-1]
			j--
		}
		slots[j] = v
	}
	return slots
}

// ResetCombatParseCachesForTest clears all combat skill-text and buff-spec parse caches.
func ResetCombatParseCachesForTest() {
	activeBuffSpecsCache.Clear()
	t144ExactTextsCache.Clear()
	t31DamageHealCache.Clear()
	t31LostHPSelfCache.Clear()
	dispelDescParseCache.Clear()
	t115PierceSpecCache.Clear()
	t115PerLossSpecCache.Clear()
	t238ShieldRatioCache.Clear()
	l03StunGrantIDsCache.Clear()
	l03StunOnlyPayloadCache.Clear()
	l03AccUpStateCache.Clear()
	l03SkillTextSpecCache.Clear()
	b3L03ParseCache.Clear()
	l04PlainTextCache.Clear()
	l04TextHasCache.Clear()
	l04NamedDurCache.Clear()
	l04TextSpecCache.Clear()
	l04EndowSpecCache.Clear()
}
