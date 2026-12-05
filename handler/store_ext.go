// M03 商店/礼包域扩展 handler：3013 SetGoods、3014 GetGoods、3010 BeginPack，
// 以及 3004/3009/3011/3012 四条 S2C 推送 + 3006 月卡的构造器。
//
// 【接入形态】与 m08_domain.go / m04_domain.go 同构，网络层不在此文件改动
// （公共路由属串行任务）。见 m03_domain.go 的 M03Domain.Handle。
//
// 【证据边界（诚实标注）】
//   - 3013 SetGoods：客户端零发送点，回调只 ParseFromString+日志
//     （DataManager.lua:1836），属服务端/历史协议。本实现做真实校验 + 持久化：
//     位置 0..23、奖励池必须存在于 RewardpoolData_Xls，落盘后由 3001/3002/3004
//     的货架渲染即时生效（见 applySlotOverrides）。
//   - 3014 GetGoods：按 RewardpoolData_Xls 真实行回 GETITEM{id,num,rewardId}。
//     池不存在 → 1001 失败，不回空成功。
//   - 3010 BeginPack：BeginPack_s2c 的 store 字段来自真实存档商店快照；
//     item(RECHARGEXLS) 由 config.AllPaymentData / h.cfg.AllPayments()（PaymentData_Xls）
//     填充 id/falseCost/goodsId(string)；客户端回调 DataManager.OnBeginPack_s2cCallBack
//     （DataManager.lua:4740-4751）仅消费 errorCode/store/item，pushGiftList 零读取故不下发。
//   - 3006 MonthCardPush：由持久化 Store.MonthCards(uid) 与 MonthcardData_Xls
//     （h.monthCardCfg / recharge.go 购买与 sign.go 每日结算驱动）真实构造；
//     未激活月卡返回空，绝不造假。
package handler

import (
	"server/config"
	"server/pb"
	"server/storage"
	"time"
)

// StoreExtHandler 处理 M03 的商店读写与礼包推送。
type StoreExtHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
	sh    *StoreHandler
}

// NewStoreExtHandler 构造 M03 扩展 handler。
func NewStoreExtHandler(store *storage.Store) *StoreExtHandler {
	cfg := config.GetConfigManager()
	return &StoreExtHandler{store: store, cfg: cfg, sh: NewStoreHandler(store, cfg)}
}

// applySlotOverrides 把 3013 SetGoods 持久化的槽位覆盖应用到货架。
//
// 语义与证据：SetGoods{id=storeId, item[{pos,rewardId}]} 让玩家用刷新道具把某个
// 货架位置换成指定奖励池。货架上的一件商品必须是 GoodsData 中真实存在的行
// （客户端 3003 购买时上传 goods.id，服务端按 goods.id 查表定价扣费），所以覆盖
// 只能落到「奖励池里某条奖励的 ItemID 恰好等于某件 GoodsData 商品 ItemID」的
// 那件商品上；找不到对应商品时保持原货架不动（不合成假 goods.id、不臆造价格）。
func (h *StoreHandler) applySlotOverrides(uid int32, storeCfg *config.StoreConfig, out []*pb.Goods) []*pb.Goods {
	if len(out) == 0 {
		return out
	}
	overrides := h.store.StoreSlots(uid)
	if len(overrides) == 0 {
		return out
	}
	for _, ov := range overrides {
		if ov == nil {
			continue
		}
		idx := int(ov.Pos)
		if idx < 0 || idx >= len(out) {
			continue
		}
		rows := h.cfg.RewardPoolRows(ov.RewardPoolID)
		if len(rows) == 0 {
			continue
		}
		var pick *config.GoodsConfig
		for _, row := range rows {
			g, ok := h.goodsByItemID(row.RewardID)
			if !ok {
				continue
			}
			// B 方案：槽位覆盖同样必须过「本店货源 + 点击路径安全」两道闸门，
			// 否则 3013 会把任意 GoodsData 行塞进货架，绕过 shelfPool 的过滤
			// （典型事故：把 180 件装备解析箱塞进月卡礼包店，点开就崩）。
			if !h.shelfItemBelongsToStore(storeCfg, g) {
				continue
			}
			pick = g
			break
		}
		if pick == nil {
			continue
		}
		out[idx] = h.goodsPb(uid, storeCfg.ID, pick, out[idx].Position)
	}
	return out
}

// goodsByItemID 在 GoodsData 中按 ItemID 找一件商品（AllGoods 已按 sort,id 升序 ⇒ 确定性）。
func (h *StoreHandler) goodsByItemID(itemID int32) (*config.GoodsConfig, bool) {
	if itemID <= 0 {
		return nil, false
	}
	for _, g := range h.cfg.AllGoods() {
		if g != nil && g.ItemID == itemID {
			return g, true
		}
	}
	return nil, false
}

// HandleSetGoods 处理 3013 SetGoods：
//   - 若 req.ID 命中 GoodsData 且 goods.ItemID 在 OptiongiftData_Xls（商店自选礼包 UISelfChooseGiftCtrl），
//     则按各槽位奖励池校验选定行主键（RewardpoolData.id）并保存玩家选择；
//   - 否则按 StoreData 主键执行原有货架槽位覆盖逻辑。
func (h *StoreExtHandler) HandleSetGoods(uid int32, body []byte) []byte {
	req, err := pb.UnmarshalSetGoodsReq(body)
	if err != nil || req == nil || req.ID <= 0 {
		return pb.MarshalSetGoodsRsp(int32(pb.Err_ParamError))
	}
	if goodsCfg, ok := h.cfg.GetGoods(req.ID); ok && goodsCfg != nil {
		if opt, isOpt := config.GetOptionGift(goodsCfg.ItemID); isOpt {
			orderedPKs, ok := h.validateOptionGiftSelections(opt, req.Items)
			if !ok {
				return pb.MarshalSetGoodsRsp(int32(pb.Err_ParamError))
			}
			if err := h.store.SetOptionGiftChoices(uid, goodsCfg.ID, orderedPKs); err != nil {
				return pb.MarshalSetGoodsRsp(int32(pb.Err_ParamError))
			}
			return pb.MarshalSetGoodsRsp(int32(pb.Err_Success))
		}
	}
	storeCfg, ok := h.cfg.GetStore(req.ID)
	if !ok || storeCfg == nil {
		return pb.MarshalSetGoodsRsp(int32(pb.Err_ParamError))
	}
	now := int32(time.Now().Unix())
	for _, it := range req.Items {
		if it == nil || it.Pos < 0 || it.Pos >= shelfMaxSize || it.RewardID <= 0 {
			return pb.MarshalSetGoodsRsp(int32(pb.Err_ParamError))
		}
		if rows := h.cfg.RewardPoolRows(it.RewardID); len(rows) == 0 {
			return pb.MarshalSetGoodsRsp(int32(pb.Err_ParamError))
		}
		h.store.SetStoreSlot(uid, it.Pos, it.RewardID, now)
	}
	return pb.MarshalSetGoodsRsp(int32(pb.Err_Success))
}

func (h *StoreExtHandler) validateOptionGiftSelections(opt config.OptionGiftConfig, items []*pb.SetItemWire) ([]int32, bool) {
	if len(items) == 0 || len(items) != len(opt.OptionReward) {
		return nil, false
	}
	rows := make([]*config.RewardPoolConfig, len(items))
	seenRewardID := make(map[int32]bool, len(items))
	for i, it := range items {
		if it == nil || it.RewardID <= 0 {
			return nil, false
		}
		row, ok := h.cfg.RewardPoolRowByID(it.RewardID)
		if !ok || row == nil || row.RewardID <= 0 || row.RewardValue <= 0 || !h.store.IsDeliverableRewardID(row.RewardID, h.cfg) {
			return nil, false
		}
		if opt.Type == 0 {
			if seenRewardID[row.RewardID] {
				return nil, false
			}
			seenRewardID[row.RewardID] = true
		}
		rows[i] = row
	}
	// 按 OptionReward 槽位池逐一匹配（允许客户端任意选择顺序上报）
	used := make([]bool, len(rows))
	ordered := make([]int32, len(opt.OptionReward))
	var dfs func(slot int) bool
	dfs = func(slot int) bool {
		if slot == len(opt.OptionReward) {
			return true
		}
		wantPool := opt.OptionReward[slot]
		for i, r := range rows {
			if used[i] || r.PoolID != wantPool {
				continue
			}
			used[i] = true
			ordered[slot] = r.ID
			if dfs(slot + 1) {
				return true
			}
			used[i] = false
		}
		return false
	}
	if dfs(0) {
		return ordered, true
	}
	return nil, false
}

// HandleGetGoods 处理 3014 GetGoods：按奖励池 id 回真实池内条目。
//
// GETITEM.RewardID(field 3) 必须回填 RewardpoolData_Xls 行主键 row.ID（不是 poolID）：
// UISelfChooseGiftCtrl.lua:295/510 以 RewardPoolId 区分同池不同格，回传 poolID 会导致全格高亮且无法提交独立选项。
func (h *StoreExtHandler) HandleGetGoods(uid int32, body []byte) []byte {
	_ = uid
	req, err := pb.UnmarshalGetGoodsReq(body)
	if err != nil || req == nil || len(req.RewardPoolIDs) == 0 {
		return mustGetGoodsRsp(int32(pb.Err_ParamError), nil)
	}
	pools := make([]*pb.GetRewardPoolWire, 0, len(req.RewardPoolIDs))
	for _, poolID := range req.RewardPoolIDs {
		rows := h.cfg.RewardPoolRows(poolID)
		if len(rows) == 0 {
			continue
		}
		pool := &pb.GetRewardPoolWire{RewardPoolID: poolID}
		for _, row := range rows {
			if row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
				continue
			}
			pool.Items = append(pool.Items, &pb.GetItemWire{
				ID:       row.RewardID,
				Num:      row.RewardValue,
				RewardID: row.ID,
			})
		}
		if len(pool.Items) > 0 {
			pools = append(pools, pool)
		}
	}
	if len(pools) == 0 {
		// 请求的所有池都不在配表里：明确失败，不空成功。
		return mustGetGoodsRsp(int32(pb.Err_ParamError), nil)
	}
	return mustGetGoodsRsp(int32(pb.Err_Success), pools)
}

func mustGetGoodsRsp(code int32, pools []*pb.GetRewardPoolWire) []byte {
	raw, err := pb.MarshalGetGoodsRsp(code, pools)
	if err != nil {
		return pb.MarshalSetGoodsRsp(code)
	}
	return raw
}

func (h *StoreExtHandler) allPayments() []*config.PaymentDataEntry {
	if h != nil && h.cfg != nil {
		if rows := h.cfg.AllPayments(); len(rows) > 0 {
			return rows
		}
	}
	return config.AllPaymentData()
}

func (h *StoreExtHandler) monthCardCfg(cardID int32) (*config.MonthCardDataEntry, bool) {
	if h != nil && h.cfg != nil {
		if mc, ok := h.cfg.GetMonthCard(cardID); ok && mc != nil {
			return mc, true
		}
	}
	return config.GetMonthCardData(cardID)
}

// HandleRechargeItem 处理 10115 RechargeItem：返回真实 PaymentData_Xls 档位与全部真实商店快照。
func (h *StoreExtHandler) HandleRechargeItem(uid int32) ([]byte, error) {
	if h == nil || h.store == nil || h.cfg == nil {
		return pb.MarshalRechargeItemRsp(&pb.RechargeItemRsp{
			ErrorCode: int32(pb.Err_ParamError),
		})
	}
	payments := h.allPayments()
	var stores []*pb.Store
	if h.sh != nil {
		for _, storeCfg := range h.cfg.AllStores() {
			if storeCfg == nil {
				continue
			}
			if s := h.sh.storePb(uid, storeCfg); s != nil {
				stores = append(stores, s)
			}
		}
	}
	b := pb.NewWireBuf(64 + 32*len(payments) + 128*len(stores))
	b.Varint(1, int64(pb.Err_Success))
	for _, p := range payments {
		if p == nil || p.ID <= 0 {
			continue
		}
		inner := pb.NewWireBuf(32)
		inner.Varint(1, int64(p.ID))
		inner.Varint(3, int64(p.FalseCost))
		inner.String(5, "")
		inner.String(6, p.GoodsID)
		inner.String(7, "")
		b.Msg(2, inner.Bytes())
	}
	for _, s := range stores {
		if s == nil {
			continue
		}
		if raw := pb.MarshalStore(s); len(raw) > 0 {
			b.Msg(3, raw)
		}
	}
	return b.Bytes(), nil
}

// HandleBeginPack 处理 3010 BeginPack：回真实商店快照 + PaymentData_Xls RECHARGEXLS（string goodsId）。
func (h *StoreExtHandler) HandleBeginPack(uid int32, body []byte) []byte {
	if h == nil || h.store == nil || h.cfg == nil || h.sh == nil {
		raw, _ := pb.MarshalBeginPackRspWithRecharge(int32(pb.Err_ParamError), nil, nil, nil)
		return raw
	}
	if _, err := pb.UnmarshalBeginPackReq(body); err != nil {
		raw, _ := pb.MarshalBeginPackRspWithRecharge(int32(pb.Err_ParamError), nil, nil, nil)
		return raw
	}
	stores := make([]*pb.Store, 0, 4)
	for _, storeCfg := range h.cfg.AllStores() {
		if storeCfg == nil {
			continue
		}
		if s := h.sh.storePb(uid, storeCfg); s != nil {
			stores = append(stores, s)
		}
	}
	payments := h.allPayments()
	items := make([]*pb.RechargeXlsStringWire, 0, len(payments))
	for _, p := range payments {
		if p == nil || p.ID <= 0 {
			continue
		}
		items = append(items, &pb.RechargeXlsStringWire{
			ID:        p.ID,
			FalseCost: p.FalseCost,
			ItemDes:   "",
			GoodsID:   p.GoodsID,
			GoodsName: "",
		})
	}
	raw, err := pb.MarshalBeginPackRspWithRecharge(int32(pb.Err_Success), nil, stores, items)
	if err != nil {
		raw, _ = pb.MarshalBeginPackRspWithRecharge(int32(pb.Err_ParamError), nil, nil, nil)
	}
	return raw
}

// BuildStoreListPush 构造 3004 StoreList_S2C_Push（全部有配表货架的商店）。
func (h *StoreExtHandler) BuildStoreListPush(uid int32) ([]byte, error) {
	stores := make([]*pb.Store, 0, 8)
	for _, storeCfg := range h.cfg.AllStores() {
		if storeCfg == nil {
			continue
		}
		if s := h.sh.storePb(uid, storeCfg); s != nil {
			stores = append(stores, s)
		}
	}
	return pb.MarshalStoreListPush(stores)
}

// BuildFleetPlanStoreListPush 构造仅包含舰队计划商店（63000021/63000022）的 3004 StoreList_S2C_Push，
// 供 GM 切换舰队计划/限时补给期数时向在线客户端局部刷新货架（客户端 StoreDataManager.SetAllData 仅覆写出现项）。
func (h *StoreExtHandler) BuildFleetPlanStoreListPush(uid int32) ([]byte, error) {
	stores := make([]*pb.Store, 0, 2)
	for _, storeID := range []int32{config.FleetPlanStoreIDLimited, config.FleetPlanStoreIDRegular} {
		storeCfg, ok := h.cfg.GetStore(storeID)
		if !ok || storeCfg == nil {
			continue
		}
		if s := h.sh.storePb(uid, storeCfg); s != nil {
			stores = append(stores, s)
		}
	}
	if len(stores) == 0 {
		return nil, nil
	}
	return pb.MarshalStoreListPush(stores)
}

// BuildPushPackPush 构造 3009 PushPackPush{repeated PUSHGIFT pushGiftList}。
//
// id 来源：PromotionconfigData_Xls 中 isSupplyPack 的行所绑定的礼包 itemId
// （server/config 的 SupplyPackItemID，全表仅 id=17 命中）。refreshTime 无配表
// 字段来源，保持 0（客户端 PushPack 逻辑用它做过期比较，0 = 不刷新）。
func (h *StoreExtHandler) BuildPushPackPush(uid int32) []byte {
	_ = uid
	gifts := make([]*pb.PushGiftWire, 0, 2)
	seen := make(map[int32]bool, 2)
	for _, promo := range h.cfg.SupplyPackPromotions() {
		if promo == nil {
			continue
		}
		itemID, ok := promo.SupplyPackItemID()
		if !ok || itemID <= 0 || seen[itemID] {
			continue
		}
		seen[itemID] = true
		gifts = append(gifts, &pb.PushGiftWire{ID: itemID, RefreshTime: 0})
	}
	if len(gifts) == 0 {
		return nil
	}
	raw, err := pb.MarshalPushPackPush(gifts)
	if err != nil {
		return nil
	}
	return raw
}

// BuildManyPackPushes 构造 3012 ManyPack_S2C_Push（DailypackData_Xls 驱动）。
//
// 客户端 MonthCardDataMananger.UpdataSmallCard 读 pack[i] 的 id/day/nextGetTime
// 与 reward[i].defId/.count；day 取存档真实进度（未购买=0），nextGetTime 无
// 购买链路来源保持 0（客户端 <= now 时才显示可领取，0 不会伪装成可领）。
func (h *StoreExtHandler) BuildManyPackPushes(uid int32) []DomainPush {
	packs := make([]*pb.ManyPackWire, 0, 4)
	for _, dp := range h.cfg.AllDailypacks() {
		if dp == nil || dp.ID <= 0 {
			continue
		}
		pack := &pb.ManyPackWire{ID: dp.ID, Day: h.store.ManyPackDay(uid, dp.ID), NextGetTime: 0}
		for _, rw := range dp.DailyReward {
			pack.Rewards = append(pack.Rewards, &pb.RewardWire{DefID: rw.ItemID, Count: rw.Num})
		}
		packs = append(packs, pack)
	}
	body, err := pb.MarshalManyPackPush(packs)
	if err != nil || len(body) == 0 {
		return nil
	}
	return []DomainPush{{CmdID: int32(pb.CmdEnum_CmdEnum_ManyPackPush), Body: body}}
}

// BuildClearPushPackPush 构造 3011 clearPushPack_S2C_Push。
//
// 客户端按 msg.ids 逐条把对应礼包的推送标记清掉；这里只回真实清理成功的 id
// （ClearPushPacks 返回），无清理则不发包。
func (h *StoreExtHandler) BuildClearPushPackPush(uid int32, itemIDs []int32) []byte {
	cleared := h.store.ClearPushPacks(uid, itemIDs)
	if len(cleared) == 0 {
		return nil
	}
	raw, err := pb.MarshalClearPushPackPush(cleared)
	if err != nil {
		return nil
	}
	return raw
}

// BuildMonthCardPushes 构造 3006 MonthCardPush（基于 MonthcardData_Xls 与持久化 MonthCards 记录）。
func (h *StoreExtHandler) BuildMonthCardPushes(uid int32) []DomainPush {
	if h == nil || h.store == nil || uid <= 0 {
		return nil
	}
	cards := h.store.MonthCards(uid)
	if len(cards) == 0 {
		return nil
	}
	today := signClaimDay()
	pushes := make([]DomainPush, 0, len(cards))
	for _, rec := range cards {
		if rec == nil || rec.MonthCardID <= 0 {
			continue
		}
		if rec.Day <= 0 && (!rec.NeedsOpen || rec.LastClaimDay != today) {
			continue
		}
		var rewards []*pb.RewardWire
		if mc, ok := h.monthCardCfg(rec.MonthCardID); ok && mc != nil {
			for _, rw := range mc.DailyReward {
				if rw.ItemID > 0 && rw.RewardNum > 0 {
					rewards = append(rewards, &pb.RewardWire{DefID: rw.ItemID, Count: rw.RewardNum})
				}
			}
		}
		body, err := pb.MarshalMonthCardPush(rec.MonthCardID, rec.Day, rec.NextGetTime, rec.NeedsOpen, true, rec.FirstBuy, rewards)
		if err != nil || len(body) == 0 {
			continue
		}
		if rec.NeedsOpen {
			h.store.ClearMonthCardNeedsOpen(uid, rec.MonthCardID)
		}
		pushes = append(pushes, DomainPush{CmdID: int32(pb.CmdEnum_CmdEnum_MonthCardPush), Body: body})
	}
	return pushes
}

// BuildMonthCardPush 返回单条 3006 MonthCardPush 载荷；玩家未激活有效月卡时返回 nil, nil（不造假）。
func (h *StoreExtHandler) BuildMonthCardPush(uid int32) ([]byte, error) {
	pushes := h.BuildMonthCardPushes(uid)
	if len(pushes) == 0 {
		return nil, nil
	}
	return pushes[0].Body, nil
}
