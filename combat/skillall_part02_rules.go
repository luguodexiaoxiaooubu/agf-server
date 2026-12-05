package combat

// Code table for the part02 partition. Authored by t4 from the exact per-level
// original text of each overview row (server config lvNDesc, or the exact I18n key
// Skilloverview_lv<N>Desc_<id> where the json column is empty). Each entry is one
// independently targeted/conditioned typed operation; never a default 100%, never a
// one-turn guess, never a value borrowed from a neighbouring level.
//
// An effect is authored only where the current production consumer does NOT already
// apply that exact clause: every skill dropped from an earlier draft was disproved by
// a real cast probe (scratch/skill_framework_20261114/allskills_part02.md records the
// disabled-rule/enabled-rule measurements).

// skillAllPart02AuthoredRule is one exact (overview, level) authoring input.
type skillAllPart02AuthoredRule struct {
	Overview, Level int32
	Effects         []SkillAllEffect
}

var skillAllPart02AuthoredRules = embeddedCombatRules().Part02Authored

// skillAllPart02LevelGrid freezes the per-level structure of all 686 part02 overviews
// (1974 legal cells) so the engineering test can prove each cell binds its own level
// row and not a neighbour. Fields: overview level compatMax sums cd passive desc2
// (0 = none, ';' separates several ids). Source: survey02 SKILLS.csv (server config
// snapshot 2026-11-14); the test compares it against the live config manager.
var skillAllPart02LevelGrid = embeddedCombatRules().Part02LevelGrid
