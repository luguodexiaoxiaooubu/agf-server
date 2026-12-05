package combat

// skillsBulkPart01T216KnifeData is the exact per-level data of the
// successful-knock self-push family. The t216 consumer still performs the
// knockback and the independently written fixed 30% post-action push. For
// 15011211/13/14, the per-success amount moved to the SkillAll typed
// knockback-landed-count effect in skills_bulk_part02_complex.go.
type skillsBulkPart01T216KnifeData struct {
	KnockPercent          float64
	PerKnockPushPercent   float64
	ExtraAfterPushPercent float64
	SingleAfterPercent    float64
	NonBasicAfterPercent  float64
	SourceLine            int32
	SourceHash            string
}

var skillsBulkPart01T216KnifePerLevel = [...]float64{20, 20, 25, 25, 30, 30}

func skillsBulkPart01T216KnifeIDs() []int32 {
	return []int32{15011211, 15011213, 15011214}
}

func skillsBulkPart01T216KnifeDataFor(overview, level int32) (skillsBulkPart01T216KnifeData, bool) {
	if level < 1 || level > int32(len(skillsBulkPart01T216KnifePerLevel)) {
		return skillsBulkPart01T216KnifeData{}, false
	}
	var sourceLine int32
	single, nonBasic := 0.0, 0.0
	switch overview {
	case 15011211:
		sourceLine = 28052
	case 15011213:
		sourceLine = 28078
		single, nonBasic = 10, 20
	case 15011214:
		sourceLine = 28091
		single, nonBasic = 10, 20
	default:
		return skillsBulkPart01T216KnifeData{}, false
	}
	return skillsBulkPart01T216KnifeData{
		KnockPercent:          20,
		PerKnockPushPercent:   skillsBulkPart01T216KnifePerLevel[level-1],
		ExtraAfterPushPercent: 30,
		SingleAfterPercent:    single,
		NonBasicAfterPercent:  nonBasic,
		SourceLine:            sourceLine + level - 1,
		SourceHash:            "3be0e296b9c36427409ae2ac34f63ce593ddc4c6b9142f07d301ab843cea3958",
	}, true
}

func skillsBulkPart01T216KnifeTypedPerKnockPush(overview, level int32) (int64, bool) {
	data, ok := skillsBulkPart01T216KnifeDataFor(overview, level)
	return int64(data.PerKnockPushPercent * 10), ok
}

// skillsBulkPart01T216KnifeSelfPush returns the post-action self push for the
// actual number of targets whose Proceeding decreased. A zero-knock cast still
// receives the unconditional post-attack 30% clause.
func skillsBulkPart01T216KnifeSelfPush(overview, level, successfulKnocks int32) (float32, bool) {
	if successfulKnocks < 0 {
		return 0, false
	}
	data, ok := skillsBulkPart01T216KnifeDataFor(overview, level)
	if !ok {
		return 0, false
	}
	percent := data.ExtraAfterPushPercent + float64(successfulKnocks)*data.PerKnockPushPercent
	return float32(percent) / 100, true
}
