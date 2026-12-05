package handler

import (
	"log"

	"server/pb"
	"server/storage"
)

// OfflineHandler 处理 CmdID 6029 OfflineSettleAccounts（挂机/离线结算）。
//
// 历史沿革（t24 切片三 → t209）：旧实现是「零收益桩」，理由是挂机收益配表
// 在 client_dump/configs 与 client_dump/lua/Game/Excel 里按 OnHook / Offline /
// Idle / Hang 全量搜索均无命中，只能保证协议结构完整。
//
// t209 复核后确认：**不需要那张配表**。挂机期间每打完一场客户端都会发 2003
// （SettleAccounts），服务端 SettleBattle 已经真实扣体力、发奖励、加战姬经验
// 并升级；6029 只是把「已经发生的事实」聚合成面板数据（MultipleOnHookDataManager
// 17 路 setter 全是只读消费）。因此本 handler 改为回放 storage 侧维护的挂机
// 会话流水（storage.MOHSession），无流水时才走兜底回包。
type OfflineHandler struct {
	store *storage.Store
}

// NewOfflineHandler 构造 6029 handler。
func NewOfflineHandler(s *storage.Store) *OfflineHandler {
	return &OfflineHandler{store: s}
}

// HandleOfflineSettleAccounts 返回离线结算回包（CmdID 6029）。
//
// OfflineHistory / OfflineReport 的字段在 proto 里全是 required（proto2），
// 因此 storage 侧两个构造函数都显式填值（不可能是 nil）——否则
// proto.Marshal 会报 required 缺失，客户端 17 路 setter 也会读到 nil。
func (h *OfflineHandler) HandleOfflineSettleAccounts(uid int32) (*pb.OfflineSettleAccounts_S2C, error) {
	rsp, err := h.store.BuildOfflineSettleReply(uid)
	if err != nil || rsp == nil {
		log.Printf("[OFFLINE] uid=%d build reply failed: %v (fallback)", uid, err)
		return h.store.BuildOfflineSettleFallback(uid)
	}
	return rsp, nil
}
