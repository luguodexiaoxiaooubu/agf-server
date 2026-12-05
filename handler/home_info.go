package handler

import (
	"log"
	"time"

	"server/model"
	"server/pb"
	"server/storage"
)

// ---- 状态播种 ----

// nowSeconds 返回当前 Unix 秒（int32，与 proto 的 int32 时间戳对齐）。
func nowSeconds() int32 { return int32(time.Now().Unix()) }

// ensureHomeSeeded 在首次访问时按配表播种家园状态（调用者须在 WithHomeState 的 fn 内）。
//
// 播种真源全部来自客户端的 13 张 Lua 重建表，不发明任何数值：
//   - 猫球工厂：1 级、exp 0、maxLevel=CatfactorylevelData_Xls 最大等级、unlock=true；
//   - 资源舰：1 级、gold/diamond 0、maxLevel=ResourceshiplevelData_Xls 最大等级；
//   - 家园舰：按 HomeshiplevelData_Xls[1].defaultOpen 播种（当前表 defaultOpen=1 ⇒
//     level=1, unlock=true；UIHomeShipUpgradeCtrl 直接从 Lv.1 升 Lv.2）；
//   - 房间列表：HomeroomData_Xls 全表，armorGirl 空，maxArmorGirlCount=roompeople；
//   - 远征舰：1 级、exp 0、区域=ExpeditionareaData_Xls 全表（mission 空）。
func (h *HomeHandler) ensureHomeSeeded(st *storage.HomeState) {
	// 老存档补丁：Initialized 已为 true 但 RoomState.Suit 仍是 0（播种逻辑当初
	// 漏填默认套装）。这里按配表把 0 补成 defaultfurnituresuitid 首项，
	// 不动玩家已通过 14015 选过的非零套装。必须在 Initialized 早退之前执行。
	h.repairRoomSuits(st)
	if st.Initialized {
		// 老档/残缺档兼容：若 CatFactory 尚未按表播种（Level<=0 或 MaxLevel<=0），
		// 幂等补齐默认等级与 Unlock，不覆盖已有进度或显式锁定状态。
		if st.CatFactory.Level <= 0 || st.CatFactory.MaxLevel <= 0 {
			if st.CatFactory.Level <= 0 {
				st.CatFactory.Level = 1
				if c, ok := h.cfg.GetCatFactoryLevel(1); ok && c.Level > 0 {
					st.CatFactory.Level = c.Level
				}
			}
			if st.CatFactory.MaxLevel <= 0 {
				st.CatFactory.MaxLevel = h.cfg.CatFactoryMaxLevel()
			}
			st.CatFactory.Unlock = true
		}
		// 老档自愈：HomeshiplevelData_Xls[1].defaultOpen == 1 时，补齐 MasterShip.Unlock=true
		// （不改动已有高于 1 级的等级、不伪造房间等级或额外奖励）。
		storage.RepairMasterShipUnlockLocked(st, h.cfg)
		storage.RecalcHomeComfortLocked(st, h.cfg)
		return
	}
	// 猫球工厂
	st.CatFactory = storage.CatFactoryState{
		Level:    1,
		MaxLevel: h.cfg.CatFactoryMaxLevel(),
		Unlock:   true,
	}
	if c, ok := h.cfg.GetCatFactoryLevel(1); ok && c.Level > 0 {
		st.CatFactory.Level = c.Level
	}
	// 资源舰
	st.ResourceShip = storage.ResourceShipState{
		Level:    1,
		MaxLevel: h.cfg.ResourceShipMaxLevel(),
		Unlock:   true,
	}
	if c, ok := h.cfg.GetResourceShipLevel(1); ok && c.Level > 0 {
		st.ResourceShip.Level = c.Level
	}
	// 家园舰 + 房间
	//
	// t8 修正：这里原本是整块重建 st.MasterShip（MasterShipState{Level:1, Unlock:false}），
	// 会把玩家在商店刚买到的套装从 FurnishSuit 里抹掉——播种与「买」的先后顺序不受控
	// （14007/14001 与 3002 可能任意先行；实测买完 91116004 后首次进家园，70000809
	// 被清成默认 6 套 70000802/803/805/804/810/811，14015 立即回 ParamError 1001）。
	// 套装是花钱买到的固定资产，播种只允许「补齐」，不允许「重置」原已有条目。
	carriedSuit := append([]int32(nil), st.MasterShip.FurnishSuit...)
	carriedOwned := append([]int32(nil), st.MasterShip.OwnedFurnishings...)
	seedLevel := int32(1)
	seedUnlock := false
	if c, ok := h.cfg.GetHomeShipLevel(1); ok && c != nil {
		if c.Level > 0 {
			seedLevel = c.Level
		}
		seedUnlock = c.DefaultOpen == 1
	}
	st.MasterShip = storage.MasterShipState{
		Level:            seedLevel,
		Unlock:           seedUnlock,
		FurnishSuit:      carriedSuit,
		OwnedFurnishings: carriedOwned,
	}
	for _, rc := range h.cfg.HomeRooms() {
		if rc == nil {
			continue
		}
		// Suit 必须播种：客户端 HomeDataManager.InitRoomsInfo:712 room.cursuit =
		// data.suit，HomeFurnitureControl.InitRoom:417
		//   local suitdata = FurnituresuitsData_Xls.GetExcelData(data.cursuit)
		//   :420 for k = 1, #suitdata.pointdefaultId   ← 无 nil 守卫
		// 下发 suit=0 时 GetExcelData(0) 返回 nil ⇒ 点母舰卡 90% 并抛
		// 「attempt to index local 'suitdata' (a nil value)」（00:09:37 实测）。
		// 默认套装取 HomeroomData_Xls.defaultfurnituresuitid 首项（6 个房间
		// 全部非空：70000802/803/805/804/810/811，均存在于 FurnituresuitsData_Xls）。
		room := &storage.RoomState{
			ID:                rc.ID,
			MaxArmorGirlCount: rc.RoomPeople,
		}
		if len(rc.DefaultFurnitureSuitID) > 0 {
			room.Suit = rc.DefaultFurnitureSuitID[0]
		}
		st.MasterShip.Rooms = append(st.MasterShip.Rooms, room)
	}
	st.SortRoomsByID()
	// t11：播种已拥有套装 = 各房间默认套装（客户端 InitFurntureSuitData 用
	// masterShip.furnishSuit 建拥有列表；seed 为 null 时客户端认为一件没有，
	// 14015 永远 ParamError。商店购买的套装由 member-1 BuyGoods 经
	// AddFurnitureSuit 追加登记）。
	seen := make(map[int32]bool, 8+len(carriedSuit))
	for _, sid := range carriedSuit {
		if sid > 0 {
			seen[sid] = true
		}
	}
	for _, room := range st.MasterShip.Rooms {
		if room == nil || room.Suit <= 0 || seen[room.Suit] {
			continue
		}
		seen[room.Suit] = true
		st.MasterShip.FurnishSuit = append(st.MasterShip.FurnishSuit, room.Suit)
	}
	// 远征舰：幂等补全，不覆盖未初始化/迁移存档上既有的 Area / Mission / Exp。
	if st.ExpeditionShip.Level <= 0 {
		st.ExpeditionShip.Level = 1
	}
	if len(st.ExpeditionShip.Area) == 0 {
		for _, ac := range h.cfg.ExpeditionAreas() {
			if ac == nil {
				continue
			}
			st.ExpeditionShip.Area = append(st.ExpeditionShip.Area, &storage.ExpeditionAreaState{
				AreaID: ac.ID,
			})
		}
	}
	st.Initialized = true
	storage.RecalcHomeComfortLocked(st, h.cfg)
}

// repairRoomSuits 把历史上漏播种的 RoomState.Suit（0）补齐为配表默认套装。
//
// 为什么需要：播种逻辑早期只写 ID/MaxArmorGirlCount，导致 14007 下发
// RoomInfo.suit=0；客户端 HomeFurnitureControl.InitRoom:417-420 用
// FurnituresuitsData_Xls.GetExcelData(0) 得到 nil 后直接 #suitdata.pointdefaultId
// ⇒ 「attempt to index local 'suitdata' (a nil value)」，点母舰卡 90%（00:09:37 实测）。
// 幂等：只补 0，玩家经 14015 选过的非零套装原样保留。
func (h *HomeHandler) repairRoomSuits(st *storage.HomeState) {
	if h == nil || h.cfg == nil || st == nil {
		return
	}
	for _, room := range st.MasterShip.Rooms {
		if room == nil || room.Suit != 0 {
			continue
		}
		rc, ok := h.cfg.GetHomeRoom(room.ID)
		if !ok || rc == nil || len(rc.DefaultFurnitureSuitID) == 0 {
			continue
		}
		if _, ok := h.cfg.GetFurnitureSuit(rc.DefaultFurnitureSuitID[0]); !ok {
			continue
		}
		room.Suit = rc.DefaultFurnitureSuitID[0]
		log.Printf("[HOME] uid-room %d 补播种默认套装 suit=%d", room.ID, room.Suit)
	}
	// t11：老存档修复已拥有套装（seed 时 furnishSuit 为 null 的存档）：
	// 把各房间当前（已修复非零）套装并入拥有列表，14015 归属校验才能通过。
	have := make(map[int32]bool, len(st.MasterShip.FurnishSuit)+8)
	for _, id := range st.MasterShip.FurnishSuit {
		have[id] = true
	}
	for _, room := range st.MasterShip.Rooms {
		if room == nil || room.Suit <= 0 || have[room.Suit] {
			continue
		}
		have[room.Suit] = true
		st.MasterShip.FurnishSuit = append(st.MasterShip.FurnishSuit, room.Suit)
	}
}

// ---- 线格式转换 ----

func catWire(s *storage.CatFactoryState) *pb.CatFactoryInfoWire {
	if s == nil {
		return &pb.CatFactoryInfoWire{}
	}
	return &pb.CatFactoryInfoWire{
		Level: s.Level, LastReceiveTime: s.LastReceiveTime, State: s.State,
		UpgradeStartTime: s.UpgradeStartTime, UpgradeEndTime: s.UpgradeEndTime,
		Exp: s.Exp, MaxLevel: s.MaxLevel, Unlock: s.Unlock,
	}
}

func shipWire(s *storage.ResourceShipState) *pb.ResourceShipInfoWire {
	if s == nil {
		return &pb.ResourceShipInfoWire{}
	}
	return &pb.ResourceShipInfoWire{
		Level: s.Level, LastReceiveTime: s.LastReceiveTime, State: s.State,
		UpgradeStartTime: s.UpgradeStartTime, UpgradeEndTime: s.UpgradeEndTime,
		Gold: s.Gold, Diamond: s.Diamond, MaxLevel: s.MaxLevel, Unlock: s.Unlock,
	}
}

func roomWire(r *storage.RoomState) *pb.RoomInfoWire {
	if r == nil {
		return &pb.RoomInfoWire{}
	}
	return &pb.RoomInfoWire{
		ID: r.ID, ArmorGirl: append([]int32(nil), r.ArmorGirl...),
		MaxArmorGirlCount: r.MaxArmorGirlCount, Suit: r.Suit,
	}
}

func masterWire(m *storage.MasterShipState) *pb.MasterShipWire {
	if m == nil {
		return &pb.MasterShipWire{}
	}
	out := &pb.MasterShipWire{
		Level: m.Level, Unlock: m.Unlock, Conformable: m.Conformable,
		FurnishSuit:      append([]int32(nil), m.FurnishSuit...),
		TriggeredEventID: append([]int32(nil), m.TriggeredEventID...),
		Rooms:            make([]*pb.RoomInfoWire, 0, len(m.Rooms)),
	}
	for _, r := range m.Rooms {
		out.Rooms = append(out.Rooms, roomWire(r))
	}
	return out
}

func missionWire(m *storage.ExpeditionMissionState) *pb.ExpeditionMissionWire {
	if m == nil {
		return nil
	}
	w := &pb.ExpeditionMissionWire{
		MissionID: m.MissionID, CompleteTime: m.CompleteTime,
		Bonus: m.Bonus, SlotID: m.SlotID,
	}
	if m.Team != nil {
		w.Team = &pb.ExpeditionTeamWire{
			Slot: m.Team.Slot, ArmorGirlID: append([]int32(nil), m.Team.ArmorGirlID...),
			LeaderID: m.Team.LeaderID,
		}
	}
	return w
}

func expeditionShipWire(s *storage.ExpeditionShipState) *pb.ExpeditionShipInfoWire {
	if s == nil {
		return &pb.ExpeditionShipInfoWire{}
	}
	out := &pb.ExpeditionShipInfoWire{
		Level: s.Level, Exp: s.Exp,
		Area: make([]*pb.ExpeditionAreaWire, 0, len(s.Area)),
	}
	for _, a := range s.Area {
		if a == nil {
			continue
		}
		aw := &pb.ExpeditionAreaWire{
			AreaID:          a.AreaID,
			FinishedMission: append([]int32(nil), a.FinishedMission...),
			Mission:         make([]*pb.ExpeditionMissionWire, 0, len(a.Mission)),
		}
		for _, m := range a.Mission {
			if mw := missionWire(m); mw != nil {
				aw.Mission = append(aw.Mission, mw)
			}
		}
		out.Area = append(out.Area, aw)
	}
	return out
}

// homeInfoWire 组装 HOMEINFO 四子块（全非 nil，客户端无 nil 守卫）。
func homeInfoWire(st *storage.HomeState) *pb.HomeInfoWire {
	if st == nil {
		st = &storage.HomeState{}
	}
	return &pb.HomeInfoWire{
		CatFactoryInfo:     catWire(&st.CatFactory),
		ResourceShipInfo:   shipWire(&st.ResourceShip),
		MasterShip:         masterWire(&st.MasterShip),
		ExpeditionShipInfo: expeditionShipWire(&st.ExpeditionShip),
	}
}

// ---- 14007 全族 bootstrap ----

// HandleGetHomeInfo 14007 GetHomeInfo{} → GetHomeInfo_S2C{errorCode, homeInfo}。
//
// 这是家园族唯一的全量入口，也是所有 ACK-only 协议（14002/14009/14010/14011）
// 数据一致性依赖的「重拉」通道（验收 C）。
func (h *HomeHandler) HandleGetHomeInfo(uid int32) []byte {
	if h.store == nil {
		return pb.MarshalGetHomeInfoRsp(int32(pb.Err_Success), homeInfoWire(nil))
	}
	st, err := h.store.WithHomeState(uid, func(st *storage.HomeState, _ *model.Player) error {
		h.ensureHomeSeeded(st)
		if pruned := h.store.PruneMissingRoomArmorGirlsLocked(uid, st); pruned > 0 {
			log.Printf("[HOME] 14007 uid=%d 自动清理失效房间战姬引用 %d 条（防卡 90%%）", uid, pruned)
		}
		return nil
	})
	if err != nil {
		log.Printf("[HOME] 14007 uid=%d 无存档: %v", uid, err)
		return pb.MarshalGetHomeInfoRsp(int32(pb.Err_TokenError), homeInfoWire(nil))
	}
	return pb.MarshalGetHomeInfoRsp(int32(pb.Err_Success), homeInfoWire(st))
}

// proto32 返回 *int32（pb.Reward 的字段都是指针，proto2 required）。
func proto32(v int32) *int32 { return &v }
