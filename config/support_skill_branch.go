package config

// SupportSkillBranchID resolves a support overview through its dedicated
// support skill sum and returns that sum's configured floor branch. Support
// overviews are not SkilloverviewData_Xls rows and must not use ResolveSkill.
func (m *ConfigManager) SupportSkillBranchID(overviewID int32) (int32, bool) {
	sumID, ok := m.SupportSkillSumID(overviewID)
	if !ok {
		return 0, false
	}
	sum, ok := m.GetSkillSum(sumID)
	if !ok || sum == nil || sum.FloorBranch <= 0 {
		return 0, false
	}
	if branch, ok := m.GetSkillBranch(sum.FloorBranch); !ok || branch == nil {
		return 0, false
	}
	return sum.FloorBranch, true
}
