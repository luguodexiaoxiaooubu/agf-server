package config

import "log"

// ActivityOpenAt applies the published GM schedule to the activity's normal
// availability rule.
//
// Before Load, callers retain the original resident/TimeeventData result (random-store
// activities default open unless explicitly disabled). After Load, the GM snapshot
// is authoritative. Activity windows use inclusive endpoints to match the current
// client's activity checks.
func (m *ConfigManager) ActivityOpenAt(id int32, now int64) bool {
	if m == nil || id <= 0 {
		return false
	}

	event, ok := m.GetActivityEvent(id)
	if !ok || event == nil {
		return false
	}

	defaultOpen := GetActivityFullManager().IsResidentActivity(id) || activityHasRandomGroup(event)
	if !defaultOpen {
		defaultOpen = event.StartTime > 0 &&
			event.EndTime > 0 &&
			now >= event.StartTime &&
			now <= event.EndTime
	}
	return m.OperationEnabledAt(operationKindActivity, id, now, defaultOpen)
}

func activityHasRandomGroup(event *ActivityEventConfig) bool {
	if event == nil {
		return false
	}
	for _, rg := range event.RandomGroup {
		if rg > 0 {
			return true
		}
	}
	return false
}

// AlchemyExploreOpenAt maps the client's alchemy system id to its Timeevent
// activity. AlchemyData_Xls has one row: id=1, timeEventId=36.
func (m *ConfigManager) AlchemyExploreOpenAt(alchemyID int32, now int64) bool {
	if m == nil || alchemyID != 1 {
		log.Printf("[ACTIVITY] AlchemyExploreOpenAt denied: alchemyID=%d reason=invalid_alchemy_id now=%d", alchemyID, now)
		return false
	}
	if !m.ActivityOpenAt(36, now) {
		sched, hasSched := m.OperationSchedule(operationKindActivity, 36)
		log.Printf("[ACTIVITY] AlchemyExploreOpenAt denied: alchemyID=%d eventID=36 now=%d hasSchedule=%t schedule=%+v",
			alchemyID, now, hasSched, sched)
		return false
	}
	return true
}
