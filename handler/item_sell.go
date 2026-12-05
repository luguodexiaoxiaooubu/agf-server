package handler

// t130：CmdID 4054 ItemResolve（深研素材出售）。
//
// 客户端链路（t128 已完整精读）：
//   client_dump/lua/UI/Misc/UIBackpackCtrl.lua:661-669 SellResearchResConfirm
//     -> {id=物品id, count=数量}
//   client_dump/lua/Logic/RequestCenter.lua:687-695 SendMsg_ItemResolve
//   client_dump/lua/UI/Misc/UISellItemConfirmCtrl.lua:23-26 OnSellCallback
//     只 Play + 关面板，不读 errorCode/rewards
//
// 三条必须守住的语义：
//  1. 售价**完全由配表驱动**（ItemlistData_Xls.sellswitch / sellreward），
//     本文件不出现任何物品 id 常量，也不内置任何价格猜测。
//  2. 4054 回包 rewards[].count 是**本次增量**；10011 的 currencyInfo 里
//     1601 必须填**出售后余额终值**，items 段填被扣物品**扣后终值**。
//     两者口径不同，混用会让客户端把终值当增量再加一次。
//  3. 1601 深研票据是货币，**绝不进 items 段**：1601 在 ItemlistData_Xls /
//     ItemshowData_Xls 均无行，走 items 会被 ItemDataManager.SetItemFromPushData:69
//     整条丢弃。

import (
	"errors"

	"server/config"
	"server/pb"
	"server/storage"
)

// ItemSellHandler 处理 4054 深研素材出售。
type ItemSellHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
}

// NewItemSellHandler 创建 ItemSellHandler。cfg 为 nil 时一律拒绝出售（宁可不出货）。
func NewItemSellHandler(store *storage.Store, cfg *config.ConfigManager) *ItemSellHandler {
	return &ItemSellHandler{store: store, cfg: cfg}
}

// priceOf 把配表行翻译成 storage.SellPriceFunc。
func (h *ItemSellHandler) priceOf() storage.SellPriceFunc {
	cm := h.cfg
	return func(itemID int32) (int32, int32, bool) {
		if cm == nil {
			return 0, 0, false
		}
		row, ok := cm.GetItemList(itemID)
		if !ok || row == nil {
			return 0, 0, false
		}
		return storage.SellPriceFromItemList(row)
	}
}

// errCodeOf 把存储层错误映射成客户端错误码。
//
// 客户端不读 errorCode（UISellItemConfirmCtrl.lua:23-26），所以这里只需要
// 一个「非成功」的确定值；真正的保证在 SellItemsAtomic 的整单零扣上。
func errCodeOf(err error) int32 {
	switch {
	case err == nil:
		return int32(pb.Err_Success)
	case errors.Is(err, storage.ErrSellNotEnough):
		return int32(pb.Err_ParamError)
	default:
		return int32(pb.Err_ParamError)
	}
}

// HandleItemResolve 处理 4054。
//
// 返回的 *HandlerSync 供 TCP pushHandlerSync / HTTP appendPlayerDelta 下发 10011：
// Currency 段是 1601 的**终值**，Items 段是被扣物品的**终值**。
func (h *ItemSellHandler) HandleItemResolve(uid int32, infos []pb.ItemResolveInfo) (*pb.ItemResolveRsp, *HandlerSync) {
	rsp := &pb.ItemResolveRsp{ErrorCode: int32(pb.Err_ParamError)}
	if h == nil || h.store == nil {
		return rsp, nil
	}
	if len(infos) == 0 {
		return rsp, nil
	}
	orders := make([]storage.SellOrder, 0, len(infos))
	for _, info := range infos {
		orders = append(orders, storage.SellOrder{ItemID: info.ID, Count: info.Count})
	}
	out, err := h.store.SellItemsAtomic(uid, orders, h.priceOf())
	if err != nil {
		// 失败：不发票、不改背包，因此没有任何增量可推。
		rsp.ErrorCode = errCodeOf(err)
		return rsp, nil
	}
	rsp.ErrorCode = int32(pb.Err_Success)
	// 4054 回包：本次增量。
	rsp.Rewards = out.Rewards
	// 10011：货币终值 + 物品终值。
	sync := &HandlerSync{Currency: out.Currency}
	for _, it := range out.Items {
		if it == nil {
			continue
		}
		// 被扣光的物品终值是 0，客户端以 count=0 upsert 即清空，仍需下发。
		sync.Items = append(sync.Items, pb.PlayerChangeItem{
			ID:         it.ID,
			Count:      it.Count,
			UpdateTime: it.UpdateTime,
		})
	}
	return rsp, sync
}
