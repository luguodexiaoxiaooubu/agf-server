//go:build slim_combat_meta

package combat

const (
	combatSlimMeta    = true
	skillsFullUnknown = "unknown"
)

// skillsFullExactSource omits audit-only text fields (Path, Version,
// AdoptedInterpretation) under -tags slim_combat_meta while preserving
// verification state and evidence kind required by the rule compiler.
func skillsFullExactSource(_, _ int32, _ string) SkillFWSourceRef {
	return SkillFWSourceRef{
		Kind:           SkillFWSrcI18nExact,
		Hash:           skillsFullUnknown,
		ModifiedStatus: skillsFullUnknown,
		State:          SkillFWEvVerified,
	}
}

// skillsFullExactTemplate omits audit-only text fields under -tags slim_combat_meta.
func skillsFullExactTemplate(_ string) SkillFWSourceRef {
	return SkillFWSourceRef{
		Kind:           SkillFWSrcI18nExact,
		Hash:           skillsFullUnknown,
		ModifiedStatus: skillsFullUnknown,
		State:          SkillFWEvVerified,
	}
}

// skillsFullMaterializeSource is a no-op under -tags slim_combat_meta.
func skillsFullMaterializeSource(_, _ int32, src SkillFWSourceRef) SkillFWSourceRef {
	return src
}
