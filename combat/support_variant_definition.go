package combat

import (
	"strconv"

	"server/config"
)

// Reviewed source: client_dump/configs_lua/I18nData_Xls_3.lua:28566-28587.
// Crit uses 1/10000; CritMul and DefVary use 1/1000. These are pure auras,
// without fabricated Buffstate IDs. Unproved secondary atoms remain separate.
const supportRogueVariantTagPrefix = "support_rogue:"

var supportRogueVariantOverviewIDs = []int32{
	15700181, 15700182, 15700183, 15700184,
	15700281, 15700282, 15700283, 15700284,
}

type supportRogueVariantSpec struct {
	OverviewID         int32
	Mods               []AttrModifier
	StrikeAtkPct       int32
	StrikeAdvancePct   int32
	StrikeTaunt        bool
	StrikeHealDefPct   int32
	StrikeShieldDefPct int32
	EquipDefPct        int32
	Source             SkillFWSourceRef
}

func supportRogueVariantSource() SkillFWSourceRef {
	return SkillFWSourceRef{
		Kind: SkillFWSrcI18nExact,
		Path: "client_dump/configs_lua/I18nData_Xls_3.lua:28566-28587",
		Hash: "unknown", Version: "unknown", ExtractionTime: "unknown", ModifiedStatus: "unknown",
		AdoptedInterpretation: "Crit 1/10000; CritMul and DefVary 1/1000; no invented state carrier",
		State:                 SkillFWEvVerified,
	}
}

var supportRogueVariantSpecs = map[int32]supportRogueVariantSpec{
	15700181: {OverviewID: 15700181, Mods: []AttrModifier{{Enum: config.BuffAttrCrit, Value: 2000}, {Enum: config.BuffAttrCritMul, Value: 400}}, StrikeAtkPct: 10},
	15700182: {OverviewID: 15700182, Mods: []AttrModifier{{Enum: config.BuffAttrCrit, Value: 2000}, {Enum: config.BuffAttrCritMul, Value: 400}}, StrikeAtkPct: 10, StrikeAdvancePct: 50},
	15700183: {OverviewID: 15700183, Mods: []AttrModifier{{Enum: config.BuffAttrCrit, Value: 5000}, {Enum: config.BuffAttrCritMul, Value: 400}}, StrikeAtkPct: 10},
	15700184: {OverviewID: 15700184, Mods: []AttrModifier{{Enum: config.BuffAttrCritMul, Value: 1000}}, StrikeAtkPct: 10},
	15700281: {OverviewID: 15700281, Mods: []AttrModifier{{Enum: config.BuffAttrDefVary, Value: 200}}, StrikeAtkPct: 10, StrikeTaunt: true},
	15700282: {OverviewID: 15700282, Mods: []AttrModifier{{Enum: config.BuffAttrDefVary, Value: 200}}, StrikeAtkPct: 10, StrikeTaunt: true, StrikeHealDefPct: 100},
	15700283: {OverviewID: 15700283, Mods: []AttrModifier{{Enum: config.BuffAttrDefVary, Value: 200}}, StrikeAtkPct: 10, StrikeTaunt: true, StrikeShieldDefPct: 100},
	// EquipDefPct is evidence only: its timing is unproved and is not consumed.
	15700284: {OverviewID: 15700284, Mods: []AttrModifier{{Enum: config.BuffAttrDefVary, Value: 200}}, StrikeAtkPct: 10, StrikeTaunt: true, EquipDefPct: 30},
}

func supportRogueSpecForOverview(overviewID int32) (supportRogueVariantSpec, bool) {
	spec, ok := supportRogueVariantSpecs[overviewID]
	if !ok {
		return supportRogueVariantSpec{}, false
	}
	spec.Mods = append([]AttrModifier(nil), spec.Mods...)
	spec.Source = supportRogueVariantSource()
	return spec, true
}

// The one floating support source is not a fighter. Zero Owner denotes that
// absence; namespace and overview identify it without inventing a side or Gen.
// Real ActorLocked refs have Gen>=1. Never derive this key from CurrentActor.
func supportRogueVariantKey(overviewID int32) SkillAllDerivedKey {
	return SkillAllDerivedKey{Owner: SkillFWActorRef{}, Tag: supportRogueVariantTagPrefix + strconv.Itoa(int(overviewID))}
}

func supportRogueVariantIsRegisteredKey(key SkillAllDerivedKey) bool {
	for _, id := range supportRogueVariantOverviewIDs {
		if key == supportRogueVariantKey(id) {
			return true
		}
	}
	return false
}
