package config

// Source: SkilloverviewData_Xls_1.lua:259-262,267-270; SkillsumData_Xls.lua:5515-5532;
// SkillbranchData_Xls.lua:5586-5603. One overview owns normal/active-exit sums.
// Source version/extraction/modification are unknown; these are reviewed level-1 cells.
type reviewedFloatingStages struct{ normalSum, normalBranch, exitSum, exitBranch int32 }

var reviewedFloatingSupportStages = map[int32]reviewedFloatingStages{
	15700181: {11700181, 13700181, 11700182, 13700182},
	15700182: {11700183, 13700183, 11700184, 13700184},
	15700183: {11700181, 13700181, 11700182, 13700182},
	15700184: {11700181, 13700181, 11700182, 13700182},
	15700281: {11700281, 13700281, 11700282, 13700282},
	15700282: {11700283, 13700283, 11700284, 13700284},
	15700283: {11700285, 13700285, 11700286, 13700286},
	15700284: {11700281, 13700281, 11700282, 13700282},
}

// SupportFloatingVariantStage resolves only the reviewed eight, keeping entry
// identity even when several variants reuse a sum. Missing rows never borrow a
// mainline group. It does not admit a support or change open/check/cost.
func (m *ConfigManager) SupportFloatingVariantStage(entryOverviewID int32, activeExit bool) (ov, sumID, branchID, targetNum int32, ok bool) {
	if m == nil {
		return 0, 0, 0, 0, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.supportFloatingVariantStageLocked(entryOverviewID, activeExit)
}

func (m *ConfigManager) supportFloatingVariantStageLocked(entryOverviewID int32, activeExit bool) (ov, sumID, branchID, targetNum int32, ok bool) {
	ids, known := reviewedFloatingSupportStages[entryOverviewID]
	if !known {
		return 0, 0, 0, 0, false
	}
	sumID, branchID = ids.normalSum, ids.normalBranch
	if activeExit {
		sumID, branchID = ids.exitSum, ids.exitBranch
	}
	sum, exists := m.skillSums[sumID]
	if !exists || sum == nil || sum.FloorBranch != branchID || sum.BoxType != 1 || sum.TargetOnly != 1 || sum.TargetAmount != 1 {
		return 0, 0, 0, 0, false
	}
	if branch, exists := m.skillBranches[branchID]; !exists || branch == nil {
		return 0, 0, 0, 0, false
	}
	return entryOverviewID, sumID, branchID, sum.TargetAmount, true
}
