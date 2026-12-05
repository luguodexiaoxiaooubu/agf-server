package handler

import (
	"log"

	"server/config"
	"server/model"
	"server/pb"
	"server/storage"
)

// ---- 14008 / 14009 / 14010 / 14011 房间 ----

// HandleSetRoomArmorGirl 14008 SetRoomArmorGirl{armorGirl, roomId} →
// {errorCode, room[]}（repeated）。
func (h *HomeHandler) HandleSetRoomArmorGirl(uid int32, body []byte) []byte {
	req, perr := pb.ParseSetRoomArmorGirlReq(body)
	if perr != nil {
		log.Printf("[HOME] 14008 uid=%d 解析失败: %v", uid, perr)
		return pb.MarshalSetRoomArmorGirlRsp(int32(pb.Err_ParamError), nil)
	}
	var out []byte
	_, err := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
		h.ensureHomeSeeded(st)
		h.store.PruneMissingRoomArmorGirlsLocked(uid, st)
		room := st.FindRoom(req.RoomID)
		if room == nil {
			out = pb.MarshalSetRoomArmorGirlRsp(int32(pb.Err_ParamError), nil)
			return errAbort
		}
		if room.MaxArmorGirlCount > 0 && int32(len(req.ArmorGirl)) > room.MaxArmorGirlCount {
			out = pb.MarshalSetRoomArmorGirlRsp(int32(pb.Err_ParamError), nil)
			return errAbort
		}
		// t11/batch4：房间角色归属校验。列表同时承载普通 AG 实例 GUID 与
		// 已拥有支援战姬的 SupportagData.id（客户端「支援战姬」页签发来的就是后者）；
		// 未拥有的 id（含任意数字冒充）仍整包拒绝。
		if !h.store.RoomGirlsOwnedLocked(uid, req.ArmorGirl) {
			out = pb.MarshalSetRoomArmorGirlRsp(int32(pb.Err_ParamError), nil)
			return errAbort
		}
		// 同一战姬不能同时出现在两个房间：先从其它房间摘除。
		keep := make(map[int32]bool, len(req.ArmorGirl))
		for _, id := range req.ArmorGirl {
			keep[id] = true
		}
		for _, other := range st.MasterShip.Rooms {
			if other == nil || other.ID == room.ID {
				continue
			}
			filtered := other.ArmorGirl[:0]
			for _, id := range other.ArmorGirl {
				if !keep[id] {
					filtered = append(filtered, id)
				}
			}
			other.ArmorGirl = filtered
		}
		room.ArmorGirl = append([]int32(nil), req.ArmorGirl...)
		// 客户端 HomeDataManager.RefreshRoomList(msg.room) 先清零全员 homeRoomId 再遍历 msg.room 恢复，
		// 因此必须返回全部房间列表，避免其他房间的驻留战姬 homeRoomId 被误清为 0 或跨房挪人不同步。
		rooms := make([]*pb.RoomInfoWire, 0, len(st.MasterShip.Rooms))
		for _, r := range st.MasterShip.Rooms {
			if r != nil {
				rooms = append(rooms, roomWire(r))
			}
		}
		out = pb.MarshalSetRoomArmorGirlRsp(int32(pb.Err_Success), rooms)
		return nil
	})
	if err != nil && out == nil {
		log.Printf("[HOME] 14008 uid=%d: %v", uid, err)
		return pb.MarshalSetRoomArmorGirlRsp(int32(pb.Err_TokenError), nil)
	}
	return out
}

// HandleRoomAck 处理 14009 SetRoomFurnish / 14010 UnlockRoom / 14011 UnlockRoomPoint。
//
// 三条在客户端都是「点了就刷新面板」的轻交互，回包只有 errorCode + 可选的 room
// （14009 字段名 roomInfo、14010/14011 字段名 room，但 tag 都是 1/2）。按验收 C，
// 必须先回 Err_Success 防客户端挂起，真值一致性靠 14007 重拉。
//
// 语义：
//   - 14009 摆家具：furniture 是要摆的家具 id 列表，写回 room 但不改动 Suit；
//   - 14010 解锁房间：置 room.MaxArmorGirlCount（按 HomeroomData.roompeople）；
//   - 14011 解锁点位：点位只影响家具摆放位置，状态不落 room（OPEN 登记）。
func (h *HomeHandler) HandleRoomAck(uid int32, cmd pb.CmdEnum, body []byte) []byte {
	switch cmd {
	case pb.Cmd_FurnishUpgrade:
		// 14002 FURNISHUPGRADE：客户端只等回包不看内容，必须回 Err_Success
		// 防挂起；家具等级无配表真源（OPEN 登记），一致性靠 14007 重拉。
		if _, err := pb.ParseFurnishUpgradeReq(body); err != nil {
			log.Printf("[HOME] 14002 uid=%d 解析失败: %v（仍回成功防挂起）", uid, err)
		}
		var room *storage.RoomState
		_, werr := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
			h.ensureHomeSeeded(st)
			room = st.FindRoom(1)
			return nil
		})
		if werr != nil {
			log.Printf("[HOME] 14002 uid=%d: %v", uid, werr)
			room = nil
		}
		return pb.MarshalRoomAckRsp(int32(pb.Err_Success), roomWire(room))
	case pb.Cmd_SetRoomFurnish:
		req, err := pb.ParseSetRoomFurnishReq(body)
		if err != nil {
			log.Printf("[HOME] 14009 uid=%d 解析失败: %v", uid, err)
			return pb.MarshalRoomAckRsp(int32(pb.Err_ParamError), nil)
		}
		return h.roomAckApply(uid, cmd, func(st *storage.HomeState, p *model.Player) (*storage.RoomState, int32) {
			room := st.FindRoom(req.RoomID)
			if room == nil {
				return nil, int32(pb.Err_ParamError)
			}
			for _, fid := range req.Furniture {
				if fid <= 0 {
					continue
				}
				if _, ok := config.GetFurnishingConfig(fid); !ok {
					return nil, int32(pb.Err_ParamError)
				}
			}
			storage.RecalcHomeComfortLocked(st, h.cfg)
			return room, 0
		})
	case pb.Cmd_UnlockRoom:
		req, err := pb.ParseUnlockRoomReq(body)
		if err != nil {
			log.Printf("[HOME] 14010 uid=%d 解析失败: %v", uid, err)
			return pb.MarshalRoomAckRsp(int32(pb.Err_ParamError), nil)
		}
		return h.roomAckApply(uid, cmd, func(st *storage.HomeState, p *model.Player) (*storage.RoomState, int32) {
			room := st.FindRoom(req.RoomID)
			if room == nil {
				return nil, int32(pb.Err_ParamError)
			}
			// t11：14010 解锁房间扣解锁费（HomeroomData.unlockCost，当前行口径）。
			// fail-closed：扣费失败不变更容量。
			if cfgRow, ok := h.cfg.GetHomeRoom(room.ID); ok {
				if !h.store.DeductHomeCostLocked(uid, p, homeItemCost(cfgRow.UnlockCost)) {
					return nil, int32(pb.Err_Insufficient)
				}
				if cfgRow.RoomPeople > 0 {
					room.MaxArmorGirlCount = cfgRow.RoomPeople
				}
			}
			return room, 0
		})
	case pb.Cmd_UnlockRoomPoint:
		req, err := pb.ParseUnlockRoomPointReq(body)
		if err != nil {
			log.Printf("[HOME] 14011 uid=%d 解析失败: %v", uid, err)
			return pb.MarshalRoomAckRsp(int32(pb.Err_ParamError), nil)
		}
		return h.roomAckApply(uid, cmd, func(st *storage.HomeState, p *model.Player) (*storage.RoomState, int32) {
			room := st.FindRoom(req.RoomID)
			if room == nil {
				return nil, int32(pb.Err_ParamError)
			}
			ptRow, ok := h.cfg.GetHomeRoomPoint(req.PointID)
			if !ok {
				return nil, int32(pb.Err_ParamError)
			}
			// t11：14011 点位解锁扣解锁费（HomeroompointData.unlockCost）；
			// 点位本身不落 room 状态（服务端从未跟踪点位，加状态会锁死老用户）。
			if !h.store.DeductHomeCostLocked(uid, p, homeItemCost(ptRow.UnlockCost)) {
				return nil, int32(pb.Err_Insufficient)
			}
			return room, 0
		})
	}
	log.Printf("[HOME] roomAck 收到未知 cmd=%d uid=%d", cmd, uid)
	return pb.MarshalRoomAckRsp(int32(pb.Err_ParamError), nil)
}

// roomAckApply 是 14009/14010/14011 共用的「校验后回 room」骨架。
// apply 返回码：0=成功（回 room），其余为错误码（回空 room）。
func (h *HomeHandler) roomAckApply(uid int32, cmd pb.CmdEnum,
	apply func(*storage.HomeState, *model.Player) (*storage.RoomState, int32)) []byte {
	var out []byte
	_, err := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
		h.ensureHomeSeeded(st)
		room, code := apply(st, p)
		if code != 0 {
			out = pb.MarshalRoomAckRsp(code, nil)
			return errAbort
		}
		out = pb.MarshalRoomAckRsp(int32(pb.Err_Success), roomWire(room))
		return nil
	})
	if err != nil && out == nil {
		log.Printf("[HOME] %d uid=%d: %v", cmd, uid, err)
		return pb.MarshalRoomAckRsp(int32(pb.Err_TokenError), nil)
	}
	return out
}

// ---- 14013 家园建造 / 升级 ----

// HandleUpgradeHome 14013 UpgradeHome{unlockRoom[]} → {errorCode, masterShip}。
//
// 客户端 UIHomeShipUpgradeCtrl 按 HomeshiplevelData_Xls[当前等级].upgradeCost 展示与扣费，
// 按 HomeshiplevelData_Xls[当前等级+1] 校验开放条件与 upgraderoomidlist。
func (h *HomeHandler) HandleUpgradeHome(uid int32, body []byte) []byte {
	req, perr := pb.ParseUpgradeHomeReq(body)
	if perr != nil {
		log.Printf("[HOME] 14013 uid=%d 解析失败: %v", uid, perr)
		return pb.MarshalUpgradeHomeRsp(int32(pb.Err_ParamError), masterWire(nil))
	}
	var out []byte
	_, err := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
		h.ensureHomeSeeded(st)
		storage.RepairMasterShipUnlockLocked(st, h.cfg)
		ms := &st.MasterShip
		curLevel := ms.Level
		next := curLevel + 1
		if curLevel <= 0 {
			next = 1
		}
		nextCfg, ok := h.cfg.GetHomeShipLevel(next)
		if !ok || nextCfg == nil {
			out = pb.MarshalUpgradeHomeRsp(int32(pb.Err_Locked), masterWire(ms))
			return errAbort
		}
		if nextCfg.OpenCondition.PlayerLevel > 0 && (p == nil || p.Level < nextCfg.OpenCondition.PlayerLevel) {
			out = pb.MarshalUpgradeHomeRsp(int32(pb.Err_Locked), masterWire(ms))
			return errAbort
		}
		if nextCfg.OpenCondition.Section > 0 && !h.store.IsSectionClearedLocked(uid, nextCfg.OpenCondition.Section) {
			out = pb.MarshalUpgradeHomeRsp(int32(pb.Err_Locked), masterWire(ms))
			return errAbort
		}
		if nextCfg.OpenCondition.HomeShipLevel > 0 && ms.Level < nextCfg.OpenCondition.HomeShipLevel {
			out = pb.MarshalUpgradeHomeRsp(int32(pb.Err_Locked), masterWire(ms))
			return errAbort
		}
		if next > 1 && ms.Level < next-1 {
			out = pb.MarshalUpgradeHomeRsp(int32(pb.Err_Locked), masterWire(ms))
			return errAbort
		}
		// req.unlockRoom 必须是目标等级 nextCfg.upgraderoomidlist 的子集（防伪造房间 id 开房）。
		allowed := make(map[int32]bool, len(nextCfg.Upgraderoomidlist))
		for _, id := range nextCfg.Upgraderoomidlist {
			allowed[id] = true
		}
		for _, id := range req.UnlockRoom {
			if !allowed[id] {
				out = pb.MarshalUpgradeHomeRsp(int32(pb.Err_ParamError), masterWire(ms))
				return errAbort
			}
		}
		// 升级扣当前等级行 curCfg.UpgradeCost（fail-closed：配表缺失或费用为 0/空均拒绝）。
		curCfg, cok := h.cfg.GetHomeShipLevel(curLevel)
		if !cok || curCfg == nil || curCfg.UpgradeCost <= 0 {
			out = pb.MarshalUpgradeHomeRsp(int32(pb.Err_Locked), masterWire(ms))
			return errAbort
		}
		costCfg := homeItemCost(curCfg.UpgradeCost)
		if costCfg == nil || (len(costCfg.MoneyCost) == 0 && len(costCfg.ItemCost) == 0) {
			out = pb.MarshalUpgradeHomeRsp(int32(pb.Err_Locked), masterWire(ms))
			return errAbort
		}
		if !h.store.DeductHomeCostLocked(uid, p, costCfg) {
			out = pb.MarshalUpgradeHomeRsp(int32(pb.Err_Insufficient), masterWire(ms))
			return errAbort
		}
		ms.Level = nextCfg.Level
		ms.Unlock = true
		// 按 HomeDataManager.RefreshComfortable 原版口径重算舒适度（top comfortLimitNum 个套装之和，绝不误钳制为 1..5）。
		storage.RecalcHomeComfortLocked(st, h.cfg)
		// 开放本级新增房间（房间本体已在播种时建好，这里只补配置里的战姬容量）。
		for _, roomID := range nextCfg.Upgraderoomidlist {
			room := st.FindRoom(roomID)
			if room == nil {
				if rc, rok := h.cfg.GetHomeRoom(roomID); rok {
					room = &storage.RoomState{ID: rc.ID, MaxArmorGirlCount: rc.RoomPeople}
					st.MasterShip.Rooms = append(st.MasterShip.Rooms, room)
				}
			}
			if room != nil {
				if rc, rok := h.cfg.GetHomeRoom(room.ID); rok && rc.RoomPeople > 0 {
					room.MaxArmorGirlCount = rc.RoomPeople
				}
			}
		}
		st.SortRoomsByID()
		out = pb.MarshalUpgradeHomeRsp(int32(pb.Err_Success), masterWire(ms))
		return nil
	})
	if err != nil && out == nil {
		log.Printf("[HOME] 14013 uid=%d: %v", uid, err)
		return pb.MarshalUpgradeHomeRsp(int32(pb.Err_TokenError), masterWire(nil))
	}
	return out
}

// ---- 14015 家具套装 ----

// HandleSetRoomFurnishSuit 14015 SetRoomFurnishSuit{roomId, suitId} → {errorCode, roomInfo}。
//
// 套装真源 FurnituresuitsData_Xls：suitId 决定该房间的整套家具与舒适度。
// 校验 suit.RoomID == req.RoomID，通过则该房间 Suit = suitId。
func (h *HomeHandler) HandleSetRoomFurnishSuit(uid int32, body []byte) []byte {
	req, perr := pb.ParseSetRoomFurnishSuitReq(body)
	if perr != nil {
		log.Printf("[HOME] 14015 uid=%d 解析失败: %v", uid, perr)
		return pb.MarshalSetRoomFurnishSuitRsp(int32(pb.Err_ParamError), roomWire(nil))
	}
	var out []byte
	_, err := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
		h.ensureHomeSeeded(st)
		h.store.PruneMissingRoomArmorGirlsLocked(uid, st)
		room := st.FindRoom(req.RoomID)
		if room == nil {
			out = pb.MarshalSetRoomFurnishSuitRsp(int32(pb.Err_ParamError), roomWire(nil))
			return errAbort
		}
		suit, ok := h.cfg.GetFurnitureSuit(req.SuitID)
		if !ok || (suit.RoomID != 0 && suit.RoomID != req.RoomID) {
			out = pb.MarshalSetRoomFurnishSuitRsp(int32(pb.Err_ParamError), roomWire(room))
			return errAbort
		}
		// t11：套装归属校验（furnishSuit 是已拥有列表；商店购买由 member-1
		// BuyGoods 成功路径经 AddFurnitureSuit 登记，老存档由播种/修复补默认套装）。
		ownedSuit := false
		for _, id := range st.MasterShip.FurnishSuit {
			if id == req.SuitID {
				ownedSuit = true
				break
			}
		}
		if !ownedSuit {
			out = pb.MarshalSetRoomFurnishSuitRsp(int32(pb.Err_ParamError), roomWire(room))
			return errAbort
		}
		room.Suit = req.SuitID
		storage.RecalcHomeComfortLocked(st, h.cfg)
		out = pb.MarshalSetRoomFurnishSuitRsp(int32(pb.Err_Success), roomWire(room))
		return nil
	})
	if err != nil && out == nil {
		log.Printf("[HOME] 14015 uid=%d: %v", uid, err)
		return pb.MarshalSetRoomFurnishSuitRsp(int32(pb.Err_TokenError), roomWire(nil))
	}
	return out
}
