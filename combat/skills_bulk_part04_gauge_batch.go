package combat

// part04GaugeBatchRule is one exact legal skill/level gauge clause. The table
// is authoring input for SkillAllRule and is frozen into the normal SkillFW
// definition by the partition provider.
type part04GaugeBatchRule struct {
	OverviewID int32
	Level      int32
	Clause     string
	Audience   string
	Permille   int64
}

// The first six proven action-bar families in PART04. All entries cite the
// exact per-level I18n text captured in gauge40_evidence.json.
var skillAllPart04GaugeBatch = [...]part04GaugeBatchRule{
	{15015601, 1, "击退目标行动条5%", "selected", -50},
	{15015601, 2, "击退目标行动条5%", "selected", -50},
	{15015601, 3, "击退目标行动条7%", "selected", -70},
	{15015601, 4, "击退目标行动条7%", "selected", -70},
	{15015601, 5, "击退目标行动条10%", "selected", -100},
	{15015601, 6, "击退目标行动条10%", "selected", -100},
	{15015604, 1, "击退目标行动条5%", "selected", -50},
	{15015604, 2, "击退目标行动条5%", "selected", -50},
	{15015604, 3, "击退目标行动条7%", "selected", -70},
	{15015604, 4, "击退目标行动条7%", "selected", -70},
	{15015604, 5, "击退目标行动条10%", "selected", -100},
	{15015604, 6, "击退目标行动条10%", "selected", -100},
	{15018501, 1, "击退目标行动条5%", "selected", -50},
	{15018501, 2, "击退目标行动条5%", "selected", -50},
	{15018501, 3, "击退目标行动条6%", "selected", -60},
	{15018501, 4, "击退目标行动条6%", "selected", -60},
	{15018501, 5, "击退目标行动条8%", "selected", -80},
	{15018501, 6, "击退目标行动条8%", "selected", -80},
	{15018504, 1, "击退目标行动条5%", "selected", -50},
	{15018504, 2, "击退目标行动条5%", "selected", -50},
	{15018504, 3, "击退目标行动条6%", "selected", -60},
	{15018504, 4, "击退目标行动条6%", "selected", -60},
	{15018504, 5, "击退目标行动条8%", "selected", -80},
	{15018504, 6, "击退目标行动条8%", "selected", -80},
	{15012801, 1, "推进自身行动条10%", "self", 100},
	{15012801, 2, "推进自身行动条10%", "self", 100},
	{15012801, 3, "推进自身行动条12%", "self", 120},
	{15012801, 4, "推进自身行动条12%", "self", 120},
	{15012801, 5, "推进自身行动条15%", "self", 150},
	{15012801, 6, "推进自身行动条15%", "self", 150},
	{15014401, 1, "推进自身行动条5%", "self", 50},
	{15014401, 2, "推进自身行动条5%", "self", 50},
	{15014401, 3, "推进自身行动条7%", "self", 70},
	{15014401, 4, "推进自身行动条7%", "self", 70},
	{15014401, 5, "推进自身行动条10%", "self", 100},
	{15014401, 6, "推进自身行动条10%", "self", 100},
}

func skillAllPart04GaugeBatchRuleFor(overviewID, level int32) (SkillAllEffect, bool) {
	for _, row := range skillAllPart04GaugeBatch {
		if row.OverviewID != overviewID || row.Level != level {
			continue
		}
		replaces := "cast-gauge"
		if row.Permille < 0 {
			replaces = "cast-enemy-knock"
		}
		cond := SkillAllCondition{Subject: "self", Kind: "always"}
		if row.Audience == "self" {
			cond = SkillAllCondition{Subject: "self", Kind: "normal-action"}
		}
		return SkillAllEffect{
			Source: SkillFWSourceRef{
				Kind: SkillFWSrcI18nExact,
				Path: "i18n:SkilloverviewData_Xls.json:" + itoa32(row.OverviewID) + " lv" + itoa32(row.Level) + "Desc_" + itoa32(row.OverviewID) + ":" + row.Clause,
				Hash: "sha256-bound-by-gauge40_evidence.json", Version: "scratch/skills_bulk_20261117/part04/gauge40_evidence.json", ModifiedStatus: "unknown",
				AdoptedInterpretation: row.Clause, State: SkillFWEvVerified,
			},
			Phase: "after-action", Audience: row.Audience,
			Condition: cond,
			Chance:    1000, Action: SkillFWOpGauge,
			Value:    SkillAllValue{Basis: "flat", Numerator: row.Permille, Denominator: 1},
			Replaces: replaces,
		}, true
	}
	return SkillAllEffect{}, false
}

// SkillAllPart04OwnsSelfGaugeLocked reports whether this exact committed cast
// holds the verified part04 self-push clause. Delegates to SkillAllOwnsSelfGaugeLocked.
func (rt *SkillFWLiveRuntime) SkillAllPart04OwnsSelfGaugeLocked(skill SkillFWSkillKey, amount int64) bool {
	return rt.SkillAllOwnsSelfGaugeLocked(skill, amount)
}
