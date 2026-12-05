package storage

import "sort"

// 本次进图「已清战斗事件」持久化（t15，2026-11-09）。
//
// 权威副本：model.Player.SectionClearedEvents，随 storeSnapshot(players) →
// SQLite kv_docs(domainPlayers) 全量快照落盘，Load/进程重载由它恢复。
//
// 语义（与 6001 的 SaveEventIds 一一对应）：
//   - 显式进图（EnterSection.sectionId != 0）= 新的一次游玩 → 清空该 section；
//   - 重连（sectionId == 0）与进程重载 → 保留，6001 下发给客户端，
//     让地图把已清事件标成「不再生成」，避免回图后重复触发（5017 现场）。
//
// 只记录 COMBAT 地图事件 id（BattleEvtPoint.eventId），不记 battleId：
// 同一事件可能映射多波次 battleId（6014 连战），事件才是地图进度的单位。

// ClearSectionClearedEvents 清空某关卡的已清事件（显式进图/重刷时调用）。
// 返回 false 表示无玩家记录或本来就没有该 section 的条目。
func (s *Store) ClearSectionClearedEvents(uid, sectionID int32) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.players[uid]
	if !ok || p.SectionClearedEvents == nil {
		return false
	}
	if _, exists := p.SectionClearedEvents[sectionID]; !exists {
		return false
	}
	delete(p.SectionClearedEvents, sectionID)
	if len(p.SectionClearedEvents) == 0 {
		p.SectionClearedEvents = nil
	}
	s.savePlayerLocked(uid)
	return true
}

// RecordSectionClearedEvent 记录某个地图事件已清（幂等，重复写入不落库）。
// 返回 false 表示无玩家记录（登录前/测试夹具）或参数非法。
func (s *Store) RecordSectionClearedEvent(uid, sectionID, eventID int32) bool {
	if s == nil || sectionID == 0 || eventID == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.players[uid]
	if !ok {
		return false
	}
	if p.SectionClearedEvents == nil {
		p.SectionClearedEvents = map[int32][]int32{}
	}
	list := p.SectionClearedEvents[sectionID]
	for _, v := range list {
		if v == eventID {
			return true
		}
	}
	list = append(list, eventID)
	sort.Slice(list, func(i, j int) bool { return list[i] < list[j] })
	p.SectionClearedEvents[sectionID] = list
	s.savePlayerLocked(uid)
	return true
}

// SectionClearedEvents 返回某关卡本次进图已清的事件 id（升序副本；无记录返回 nil）。
func (s *Store) SectionClearedEvents(uid, sectionID int32) []int32 {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.players[uid]
	if !ok || p.SectionClearedEvents == nil {
		return nil
	}
	list := p.SectionClearedEvents[sectionID]
	if len(list) == 0 {
		return nil
	}
	out := make([]int32, len(list))
	copy(out, list)
	return out
}
