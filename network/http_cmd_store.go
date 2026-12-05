package network

// 由 http_gateway.go 按功能域机械切分产生（纯搬运，零语义变更）。
// 承载域：商店 / 随机商店 / 活动商店 / 充值（3001-3014、12006-12027 段、10040-10041、10115）
// 共 15 个 case 子句 / 17 个 CmdID。

import (
	"log"
	"server/pb"

	"google.golang.org/protobuf/proto"
)

// serveRechargeItem 处理 CmdID 10115。
func (g *HTTPGateway) serveRechargeItem(call *httpCall) {
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	if g.m03Handler == nil || g.m03Handler.Ext == nil {
		g.sendError(call.w, 9998)
		return
	}
	rspBytes, err := g.m03Handler.Ext.HandleRechargeItem(uid)
	if err != nil {
		log.Printf("[HTTP] HandleRechargeItem error: %v", err)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = rspBytes

	g.finish(call)
}

// serveStartRecharge 处理 CmdID 10040。
func (g *HTTPGateway) serveStartRecharge(call *httpCall) {
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	rechargeRsp, err := g.rechargeHandler.Handle(uid, pb.CmdEnum(call.req.MsgID), call.req.BodyBytes)
	if err != nil {
		log.Printf("[HTTP] HandleStartRecharge error: %v", err)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = rechargeRsp

	g.finish(call)
}

// serveGoogleExchange 处理 CmdID 10041。
func (g *HTTPGateway) serveGoogleExchange(call *httpCall) {
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	googleRsp, err := g.rechargeHandler.Handle(uid, pb.CmdEnum(call.req.MsgID), call.req.BodyBytes)
	if err != nil {
		log.Printf("[HTTP] HandleGoogleExchange error: %v", err)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = googleRsp

	g.finish(call)
}

// serveGroup3BeginPack 处理 CmdID 3010, 3013, 3014。
func (g *HTTPGateway) serveGroup3BeginPack(call *httpCall) {
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	h03Reply, h03Handled := g.m03Handler.Handle(uid, pb.CmdEnum(call.req.MsgID), call.req.BodyBytes)
	if !h03Handled {
		log.Printf("[HTTP] M03 unhandled cmd %d", call.req.MsgID)
		g.sendError(call.w, 9998)
		return
	}
	for _, ps := range h03Reply.Pushes {
		call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, &pb.PushBody{
			Header:    proto.Int32(ps.CmdID),
			BodyBytes: ps.Body,
		})
	}
	call.mainMsgBody = h03Reply.Rsp

	g.finish(call)
}

// serveStoreAllList 处理 CmdID 3005。
func (g *HTTPGateway) serveStoreAllList(call *httpCall) {
	// 切分前本 case 直接复用 handleAppInterface 的 err（进入 switch 时必为 nil）；
	// 搬进方法后在此等价重建同一变量。
	var err error

	if _, err := pb.UnmarshalStoreAllListReq(call.req.BodyBytes); err != nil {
		call.logBodyDecodeFail("StoreAllList", err)
		g.sendError(call.w, 9998)
		return
	}
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	storeRsp := g.playerHandler.HandleStoreAllList(uid)
	call.mainMsgBody, err = pb.MarshalStoreAllListRsp(storeRsp)
	if err != nil {
		log.Printf("[HTTP] Failed to marshal StoreAllList_S2C: %v", err)
		g.sendError(call.w, 9998)
		return
	}

	g.finish(call)
}

// serveStoreList 处理 CmdID 3001。
func (g *HTTPGateway) serveStoreList(call *httpCall) {
	listReq, err := pb.UnmarshalStoreListReq(call.req.BodyBytes)
	if err != nil {
		call.logBodyDecodeFail("StoreList", err)
		g.sendError(call.w, 9998)
		return
	}
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	listRsp, err := g.storeHandler.HandleStoreList(uid, listReq)
	if err != nil {
		log.Printf("[HTTP] HandleStoreList error: %v", err)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody, err = pb.MarshalStoreListRsp(listRsp)
	if err != nil {
		log.Printf("[HTTP] Failed to marshal StoreList_S2C: %v", err)
		g.sendError(call.w, 9998)
		return
	}

	g.finish(call)
}

// serveStoreRefresh 处理 CmdID 3003。
func (g *HTTPGateway) serveStoreRefresh(call *httpCall) {
	refreshReq, err := pb.UnmarshalStoreRefreshReq(call.req.BodyBytes)
	if err != nil {
		call.logBodyDecodeFail("StoreRefresh", err)
		g.sendError(call.w, 9998)
		return
	}
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	before := g.snapshotPlayerDelta(uid)
	refreshRsp, err := g.storeHandler.HandleStoreRefresh(uid, refreshReq)
	if err != nil {
		log.Printf("[HTTP] HandleStoreRefresh error: %v", err)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody, err = pb.MarshalStoreRefreshRsp(refreshRsp)
	if err != nil {
		log.Printf("[HTTP] Failed to marshal StoreRefresh_S2C: %v", err)
		g.sendError(call.w, 9998)
		return
	}
	g.appendPlayerDelta(call.trailingPushes, uid, before)

	g.finish(call)
}

// serveBuyGoods 处理 CmdID 3002。
func (g *HTTPGateway) serveBuyGoods(call *httpCall) {
	buyReq, err := pb.UnmarshalBuyGoods(call.req.BodyBytes)
	if err != nil {
		call.logBodyDecodeFail("BuyGoods", err)
		g.sendError(call.w, 9998)
		return
	}
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	before := g.snapshotPlayerDelta(uid)
	buyRsp, err := g.storeHandler.HandleBuyGoods(uid, buyReq)
	if err != nil {
		log.Printf("[HTTP] HandleBuyGoods error: %v", err)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody, err = pb.MarshalBuyGoodsS2C(buyRsp)
	if err != nil {
		log.Printf("[HTTP] Failed to marshal BuyGoods_S2C: %v", err)
		g.sendError(call.w, 9998)
		return
	}
	if buyRsp.ErrorCode == int32(pb.ErrorEnum_ErrorEnum_Success) && g.storeHandler.IsBattlePassGoods(buyReq.GetGoodID()) {
		// UINewPassportCtrl.OnBuyGoodsCallBack 在收到 3002 主回包时同步调用 Refresh()，
		// 检查 m_HighId/m_SuperId 与 1701 经验。把 10011 与 310000 放进 initialPushes，
		// 让客户端在 3002 回调执行前完成状态更新，无需重登即可实时解锁档位与等级。
		if call.initialPushes == nil {
			call.initialPushes = &pb.PushMsg2Client{PushBodys: []*pb.PushBody{}}
		}
		g.appendPlayerDelta(call.initialPushes, uid, before)
		if g.passHandler != nil {
			if peBytes, ok := g.passHandler.BuildBattlePassPush(uid); ok && len(peBytes) > 0 {
				call.initialPushes.PushBodys = append(call.initialPushes.PushBodys, &pb.PushBody{
					Header:    proto.Int32(int32(pb.CmdEnum_CmdEnum_BattlePassPush)),
					BodyBytes: peBytes,
				})
			}
		}
	} else {
		g.appendPlayerDelta(call.trailingPushes, uid, before)
	}
	if buyRsp.ErrorCode == int32(pb.ErrorEnum_ErrorEnum_Success) && g.m03Handler != nil && g.m03Handler.Ext != nil {
		if g.storeHandler.IsMonthCardGoods(buyReq.GetGoodID()) {
			for _, ps := range g.m03Handler.Ext.BuildMonthCardPushes(uid) {
				call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, &pb.PushBody{
					Header:    proto.Int32(ps.CmdID),
					BodyBytes: ps.Body,
				})
			}
		}
	}

	g.finish(call)
}

// serveActivityStoreList 处理 CmdID 12019。
func (g *HTTPGateway) serveActivityStoreList(call *httpCall) {
	asReq, err := pb.UnmarshalActivityStoreList(call.req.BodyBytes)
	if err != nil {
		call.logBodyDecodeFail("ActivityStoreList", err)
		g.sendError(call.w, 9998)
		return
	}
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	asRsp := g.activityHandler.HandleActivityStoreList(uid, asReq)
	call.mainMsgBody, err = pb.MarshalActivityStoreListS2C(asRsp)
	if err != nil {
		log.Printf("[HTTP] Failed to marshal ActivityStoreList_S2C: %v", err)
		g.sendError(call.w, 9998)
		return
	}

	g.finish(call)
}

// serveBuyActGoods 处理 CmdID 12010。
func (g *HTTPGateway) serveBuyActGoods(call *httpCall) {
	bagReq, err := pb.UnmarshalBuyActGoods(call.req.BodyBytes)
	if err != nil {
		call.logBodyDecodeFail("BuyActGoods", err)
		g.sendError(call.w, 9998)
		return
	}
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	before := g.snapshotPlayerDelta(uid)
	bagRsp := g.activityHandler.HandleBuyActGoods(uid, bagReq)
	call.mainMsgBody, err = pb.MarshalBuyActGoodsS2C(bagRsp)
	if err != nil {
		log.Printf("[HTTP] Failed to marshal BuyActGoods_S2C: %v", err)
		g.sendError(call.w, 9998)
		return
	}
	g.appendPlayerDelta(call.trailingPushes, uid, before)

	g.finish(call)
}

// serveBuyTicketBossTimes 处理 CmdID 12027。
func (g *HTTPGateway) serveBuyTicketBossTimes(call *httpCall) {
	btbReq, err := pb.UnmarshalBuyTicketBossTimes(call.req.BodyBytes)
	if err != nil {
		call.logBodyDecodeFail("BuyTicketBossTimes", err)
		g.sendError(call.w, 9998)
		return
	}
	uid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	before := g.snapshotPlayerDelta(uid)
	btbRsp := g.activityHandler.HandleBuyTicketBossTimes(uid, btbReq)
	call.mainMsgBody, err = pb.MarshalBuyTicketBossTimesS2C(btbRsp)
	if err != nil {
		log.Printf("[HTTP] Failed to marshal BuyTicketBossTimes_S2C: %v", err)
		g.sendError(call.w, 9998)
		return
	}
	g.appendPlayerDelta(call.trailingPushes, uid, before)

	g.finish(call)
}

// serveGetRandomStore 处理 CmdID 12006。
func (g *HTTPGateway) serveGetRandomStore(call *httpCall) {
	g.serveRawSyncCall(call, false, g.m12Handler.HandleGetRandomStore)
}

// serveBuyRandomGoods 处理 CmdID 12007。
func (g *HTTPGateway) serveBuyRandomGoods(call *httpCall) {
	g.serveRawSyncCall(call, true, g.m12Handler.HandleBuyRandomGoods)
}

// serveRefreshRandomStore 处理 CmdID 12008。
func (g *HTTPGateway) serveRefreshRandomStore(call *httpCall) {
	g.serveRawSyncCall(call, true, g.m12Handler.HandleRefreshRandomStore)
}

// serveEventStoreList 处理 CmdID 12009。
func (g *HTTPGateway) serveEventStoreList(call *httpCall) {
	g.serveRawSyncCall(call, false, g.m12Handler.HandleEventStoreList)
}
