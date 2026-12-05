package storage

// ============================================================================
// t2 目标歼灭：2005 Pve_S2C 的 counterfeitCopies 真实装配
//
// 客户端硬约束（铁律 4 精读结论）：
//   - client_dump/lua/Data/PveDataManager.lua:488-499 CursadChapter(k).counterfeit
//     直接就是服务端下发的该组成员列表；:515-530 CursadChapterClear(k,n) 与
//     :533-549 CursadChapterLevel() 以成员 .clear 求已通关阶段。
//   - client_dump/lua/UI/UICrusade/UICrusadeCtrl.lua:151 与 :474
//     number = #serverData.counterfeit；:477 index > number 的格子加 LockBG 并
//     显示 Counterfeitcopies_lockdescription ⇒ 条目数本身就是「解锁到第几阶」。
//   - client_dump/lua/UI/UICrusade/UICrusadeLevelCell.lua:51/55/82
//     index < number 恒显示已通关样式，index == number 是当前可打关并在
//     :100-110 回读该条 .clear ⇒ 多一条会让每一格都被当成非当前关（越位），
//     少一条会让当前关变成已通关样式而死锁。
//
// 因此每组下发的形态唯一：**已通关的连续前缀 + 当前这一关**，且 clear 精确对应。
// 通关真源是存档 PlayerPveState.Counterfeits[id]（pve_store.go:1000-1001 由
// SettleBattle -> recordCounterfeitClearLocked 写入 ClearedToday/DailyPassCount）；
// 该结构在 pve_daily.go 的每日刷新里**没有**任何重置分支（那里只刷新热熔裂缝 /
// 三色塔 / 猫球难题），所以它就是永久通关真源，不需要额外的按日判断。
// ============================================================================

import (
	"google.golang.org/protobuf/proto"
	"server/config"
	"server/pb"
)

// BuildCounterfeitCopies 组装 2005 的 counterfeitCopies（目标歼灭）。
//
// 组与阶段顺序完全取自配表 CounterfeitcopiesgroupData_Xls（config.CounterfeitGroups
// 返回稳定升序，加载期 validateCounterfeitTables 已断言 start == leves[0] 且每条
// leves 都有数据行），不写死任何 id。
func (s *Store) BuildCounterfeitCopies(uid int32) *pb.CounterfeitCopies {
	s.mu.Lock()
	defer s.mu.Unlock()

	pve, ok := s.playerPveStates[uid]
	if !ok || pve == nil {
		pve = s.initDefaultPveState(uid)
		s.playerPveStates[uid] = pve
	}

	// cleared 与 IsCounterfeitCleared 同判据（ClearedToday || DailyPassCount > 0）；
	// 这里直读 map 而不调用它，是因为后者会再取 RLock（本函数已持写锁）。
	cleared := func(id int32) bool {
		if pve.Counterfeits == nil {
			return false
		}
		cf := pve.Counterfeits[id]
		return cf != nil && (cf.ClearedToday || cf.DailyPassCount > 0)
	}

	groups := config.GetConfigManager().CounterfeitGroups()
	out := make([]*pb.CounterfeitGroup, 0, len(groups))
	for _, g := range groups {
		// 连续已通关前缀长度。
		expose := 0
		for _, sectionID := range g.Leves {
			if !cleared(sectionID) {
				break
			}
			expose++
		}
		// 再加「当前这一关」；全通时封顶 leves 长度（不再越位到不存在的阶段）。
		if expose < len(g.Leves) {
			expose++
		}

		members := make([]*pb.Counterfeit, 0, expose)
		for _, sectionID := range g.Leves[:expose] {
			members = append(members, &pb.Counterfeit{
				Id:      proto.Int32(sectionID),
				Clear:   proto.Bool(cleared(sectionID)),
				Display: proto.Int32(1),
			})
		}
		out = append(out, &pb.CounterfeitGroup{
			Id:          proto.Int32(g.ID),
			Counterfeit: members,
		})
	}
	return &pb.CounterfeitCopies{CounterfeitGroup: out}
}
