package handler

import (
	"server/pb"
)

// HandleArmorGirlLockOrUnlock (MsgID: 4001→4003) —— 战姬锁定/解锁。
//
// 协议依据：client_dump/protos/ArmorGirlAndEquip.proto
// (ArmorGirlLockOrUnlock / ArmorGirlLockOrUnlock_s2c)。
// 客户端只发 sourceId 不填 lock，收到成功回包后本地取反
// (AGDataManager.UpdateIsLock)，因此服务端同为取反语义。
func (h *ArmorGirlHandler) HandleArmorGirlLockOrUnlock(uid int32, req *pb.ArmorGirlLockOrUnlockReq) *pb.ArmorGirlLockOrUnlockRsp {
	if req == nil || len(req.SourceIDs) == 0 {
		return &pb.ArmorGirlLockOrUnlockRsp{ErrorCode: errAGNull}
	}
	rsp := &pb.ArmorGirlLockOrUnlockRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_Success)}
	first := true
	for _, id := range req.SourceIDs {
		if id <= 0 {
			continue
		}
		newState, ok := h.store.ToggleArmorGirlLock(uid, id)
		if !ok {
			continue
		}
		rsp.SourceIDs = append(rsp.SourceIDs, id)
		if first {
			rsp.IsLock = newState
			first = false
		}
	}
	if len(rsp.SourceIDs) == 0 {
		return &pb.ArmorGirlLockOrUnlockRsp{ErrorCode: errAGNull}
	}
	return rsp
}

// HandleStoreAllList (MsgID: 3005) —— 商店全列表。
//
// 客户端首次打开商店面板时经 ModuleDataManager.CheckOpenPanel 发空
// StoreAllList（RequestCenter.lua:1486-1490），OnStoreAllListCallBack
// (DataManager.lua:1582-1591) 成功后 StoreDataManager.SetAllData 以
// msg.store[] 整表重建 allStore——这是 3001 单店视图之外的全局视图，
// 两边必须同源。实现复用 StoreHandler.storePb（与 3001/3002/3003 同一份
// 货架与刷新计数真源），店序按 config.AllStores() 的 ID 升序。
func (h *PlayerHandler) HandleStoreAllList(uid int32) *pb.StoreAllListRsp {
	sh := NewStoreHandler(h.store, h.cfg)
	storeCfgs := h.cfg.AllStores()
	stores := make([]*pb.Store, 0, len(storeCfgs))
	for _, storeCfg := range storeCfgs {
		stores = append(stores, sh.storePb(uid, storeCfg))
	}
	return &pb.StoreAllListRsp{
		ErrorCode: int32(pb.ErrorEnum_ErrorEnum_Success),
		Stores:    stores,
	}
}
