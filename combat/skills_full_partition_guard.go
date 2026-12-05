package combat

import "strings"

// skillAllPriorPartitionClaims reports whether any previously registered
// partition (other than the 4 full_skills_20261118 partitions) already owns this
// exact SkillFWSkillKey, preventing duplicate-partition panics in skillAllLookup.
func skillAllPriorPartitionClaims(key SkillFWSkillKey, sk CombatSkill) bool {
	for _, p := range skillAllPartitions {
		if p.lookup == nil || strings.HasPrefix(p.name, "full_skills_20261118_") {
			continue
		}
		if _, ok := p.lookup(key, sk); ok {
			return true
		}
	}
	return false
}
