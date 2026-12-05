package storage

import "server/config"

// ActivityStoreAccessAt resolves an EventstoreData store id to every
// TimeeventData activity that names it. The first result reports whether the
// store has an activity binding. The second reports whether any bound activity
// is currently open.
func ActivityStoreAccessAt(cfg *config.ConfigManager, storeID int32, now int64) (bool, bool) {
	if cfg == nil || storeID <= 0 {
		return false, false
	}
	var activityIDs []int32
	for _, activityID := range cfg.AllEventIDs() {
		for _, id := range cfg.ActivityStoreIDs(activityID) {
			if id == storeID {
				activityIDs = append(activityIDs, activityID)
				break
			}
		}
	}
	return activityIDsOpenAt(cfg, activityIDs, now)
}

// ActivityRandomGroupAccessAt resolves either a TimeeventData activity id or
// its random-store group id to all bound activities.
func ActivityRandomGroupAccessAt(cfg *config.ConfigManager, activityOrGroupID int32, now int64) (bool, bool) {
	if cfg == nil || activityOrGroupID <= 0 {
		return false, false
	}
	resolvedGroupID := cfg.ResolveRandomGroupID(activityOrGroupID)
	var activityIDs []int32
	for _, activityID := range cfg.AllEventIDs() {
		event, ok := cfg.GetActivityEvent(activityID)
		if !ok || event == nil {
			continue
		}
		if event.ID == activityOrGroupID {
			activityIDs = append(activityIDs, activityID)
			continue
		}
		for _, groupID := range event.RandomGroup {
			if groupID == activityOrGroupID || groupID == resolvedGroupID {
				activityIDs = append(activityIDs, activityID)
				break
			}
		}
	}
	return activityIDsOpenAt(cfg, activityIDs, now)
}

// ActivitySectionAccessAt resolves an activity battle section to its owning
// activity or replay activity. A section without an activity owner is not
// gated, so ordinary mainline requests cannot be blocked by unrelated type
// fields. An explicit activity id is authoritative only when it owns this
// section. A known unrelated id is rejected instead of opening the section.
// A zero or unknown id falls back to the section's owning activity aliases.
func ActivitySectionAccessAt(cfg *config.ConfigManager, sectionID, activityID int32, now int64) (bool, bool) {
	if cfg == nil || sectionID <= 0 {
		return false, false
	}

	activityIDs := activityIDsForSection(cfg, sectionID)
	if len(activityIDs) == 0 {
		return false, false
	}

	if activityID > 0 {
		if event, ok := cfg.GetActivityEvent(activityID); ok && event != nil {
			if !activityIDsContain(activityIDs, activityID) {
				return true, false
			}
			return true, cfg.ActivityOpenAt(activityID, now)
		}
	}

	return activityIDsOpenAt(cfg, activityIDs, now)
}

func activityIDsContain(activityIDs []int32, target int32) bool {
	for _, activityID := range activityIDs {
		if activityID == target {
			return true
		}
	}
	return false
}

// ActivityIDsForSection 返回包含指定关卡的所属活动 eventID 列表（去重，覆盖主线/复刻/时装/Boss/门票Boss/爬塔/非连续挑战）。
func ActivityIDsForSection(cfg *config.ConfigManager, sectionID int32) []int32 {
	if cfg == nil || sectionID <= 0 {
		return nil
	}
	return activityIDsForSection(cfg, sectionID)
}

func activityIDsForSection(cfg *config.ConfigManager, sectionID int32) []int32 {
	seen := make(map[int32]bool)
	var activityIDs []int32
	add := func(activityID int32) {
		if activityID <= 0 || seen[activityID] {
			return
		}
		seen[activityID] = true
		activityIDs = append(activityIDs, activityID)
	}

	for _, eventID := range cfg.AllEventIDs() {
		if activityEventContainsSection(cfg, eventID, sectionID) {
			add(eventID)
		}
	}

	if chapterID, ok := cfg.ActivityChapterOfSection(sectionID); ok {
		if chapter, exists := cfg.GetActivityChapter(chapterID); exists && chapter != nil {
			add(chapter.BelongEvent)
			add(chapter.ReplayBelongEvent)
		}
	}
	return activityIDs
}

func activityEventContainsSection(cfg *config.ConfigManager, eventID, sectionID int32) bool {
	event, ok := cfg.GetActivityEvent(eventID)
	if !ok || event == nil {
		return false
	}
	for _, subID := range event.SubEvent {
		sub, hasSub := cfg.GetActivitySub(subID)
		if !hasSub || sub == nil {
			continue
		}
		switch sub.Type {
		case 1, 3, 4, 8:
			for _, groupID := range sub.ExtraID {
				for _, boundSectionID := range cfg.ActivityGroupLevels(sub.Type, groupID) {
					if boundSectionID == sectionID {
						return true
					}
				}
			}
		default:
			for _, chapterID := range cfg.ActivityChapterIDsForSub(subID, eventID) {
				chapter, ok := cfg.GetActivityChapter(chapterID)
				if !ok || chapter == nil {
					continue
				}
				for _, boundSectionID := range chapter.Sections {
					if boundSectionID == sectionID {
						return true
					}
				}
			}
		}
	}
	return false
}

func activityIDsOpenAt(cfg *config.ConfigManager, activityIDs []int32, now int64) (bool, bool) {
	if len(activityIDs) == 0 {
		return false, false
	}
	for _, activityID := range activityIDs {
		if cfg.ActivityOpenAt(activityID, now) {
			return true, true
		}
	}
	return true, false
}
