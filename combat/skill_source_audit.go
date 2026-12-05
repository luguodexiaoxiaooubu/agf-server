//go:build !slim_combat_meta

package combat

import "strconv"

const (
	combatSlimMeta         = false
	skillsFullExactVersion = "work/device_lua_all I18n exact index + SkilloverviewData_Xls 2026-11-18"
	skillsFullUnknown      = "unknown"
)

// skillsFullExactSource constructs a verified exact-level source reference
// cited from the merged device/client I18n exact key and server config row.
func skillsFullExactSource(id, level int32, clause string) SkillFWSourceRef {
	return SkillFWSourceRef{
		Kind:                  SkillFWSrcI18nExact,
		Path:                  "Skilloverview_lv" + strconv.Itoa(int(level)) + "Desc_" + strconv.Itoa(int(id)) + ":" + clause,
		Hash:                  skillsFullUnknown,
		Version:               skillsFullExactVersion,
		ModifiedStatus:        skillsFullUnknown,
		AdoptedInterpretation: clause,
		State:                 SkillFWEvVerified,
	}
}

// skillsFullExactTemplate constructs a zero-allocation static template source
// reference for compact rule tables. Its exact per-level Path is materialized
// lazily when the rule is looked up for a concrete (id, level).
func skillsFullExactTemplate(clause string) SkillFWSourceRef {
	return SkillFWSourceRef{
		Kind:                  SkillFWSrcI18nExact,
		Hash:                  skillsFullUnknown,
		Version:               skillsFullExactVersion,
		ModifiedStatus:        skillsFullUnknown,
		AdoptedInterpretation: clause,
		State:                 SkillFWEvVerified,
	}
}

// skillsFullMaterializeSource stamps the exact per-level I18n key onto a
// template SourceRef produced by skillsFullExactTemplate.
func skillsFullMaterializeSource(id, level int32, src SkillFWSourceRef) SkillFWSourceRef {
	if src.Path == "" && src.Kind == SkillFWSrcI18nExact && src.State == SkillFWEvVerified {
		src.Path = "Skilloverview_lv" + strconv.Itoa(int(level)) + "Desc_" + strconv.Itoa(int(id)) + ":" + src.AdoptedInterpretation
	}
	return src
}
