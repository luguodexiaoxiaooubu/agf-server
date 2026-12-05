package network

// 由 http_gateway.go 按功能域机械切分产生（纯搬运，零语义变更）。
// 承载域：抽卡与卡池（7001-7011）
// 共 8 个 case 子句 / 8 个 CmdID。

import (
	"log"
	"server/pb"

	"google.golang.org/protobuf/proto"
)

// serveDrawCard 处理 CmdID 7002。
func (g *HTTPGateway) serveDrawCard(call *httpCall) {
	// TCP 侧在成功后显式再推一条 10011（新 AG + 扣券）；HTTP 侧 appendPlayerDelta
	// 只覆盖货币/道具/体力差值，新 AG 必须沿 TCP 语义显式补推，否则战姬不进包。
	puid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	drawReq, derr := pb.UnmarshalDrawCardReq(call.req.BodyBytes)
	if derr != nil {
		call.logBodyDecodeFail("DrawCard", derr)
		drawReq = &pb.DrawCardReq{}
	}
	before := g.snapshotPlayerDelta(puid)
	drawRsp, drawSync, _ := g.gachaHandler.HandleDrawCard(puid, drawReq)
	rspBytes, merr := pb.MarshalDrawCardRsp(drawRsp)
	if merr != nil {
		log.Printf("[HTTP] DrawCard marshal 失败: %v", merr)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = rspBytes
	if homeOK(call.mainMsgBody) {
		if drawSync != nil && (len(drawSync.AGInfos) > 0 || len(drawSync.Equips) > 0) {
			if pcBytes, perr := pb.MarshalPlayerChangeInfo(&pb.PlayerChangeInfo{ArmorGirls: drawSync.AGInfos, Equips: drawSync.Equips}); perr == nil && len(pcBytes) > 0 {
				call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, &pb.PushBody{
					Header:    proto.Int32(int32(pb.CmdEnum_CmdEnum_PlayerChangeInfo)),
					BodyBytes: pcBytes,
				})
			}
		}
		g.appendPlayerDelta(call.trailingPushes, puid, before)
		if ptBytes, pterr := g.gachaHandler.BuildPoolTypePush(puid); pterr == nil && len(ptBytes) > 0 {
			call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, &pb.PushBody{
				Header:    proto.Int32(int32(pb.CmdEnum_CmdEnum_PoolTypePush)),
				BodyBytes: ptBytes,
			})
		}
	}

	g.finish(call)
}

// serveALLPoolInfo 处理 CmdID 7001。
func (g *HTTPGateway) serveALLPoolInfo(call *httpCall) {
	puid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	poolRsp, _ := g.gachaHandler.HandleAllPoolInfo(puid)
	poolBytes, pierr := pb.MarshalAllPoolInfoRsp(poolRsp)
	if pierr != nil {
		log.Printf("[HTTP] ALLPoolInfo marshal 失败: %v", pierr)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = poolBytes

	g.finish(call)
}

// serveCardGetReward 处理 CmdID 7003。
func (g *HTTPGateway) serveCardGetReward(call *httpCall) {
	puid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	cardReq, cerr := pb.UnmarshalCardGetRewardReq(call.req.BodyBytes)
	if cerr != nil {
		log.Printf("[HTTP] CardGetReward 解析失败: %v", cerr)
		cardReq = &pb.CardGetRewardReq{}
	}
	before := g.snapshotPlayerDelta(puid)
	cardRsp, cardSync, _ := g.gachaHandler.HandleCardGetRewardWithSync(puid, cardReq)
	cardBytes, cmerr := pb.MarshalCardGetRewardRsp(cardRsp)
	if cmerr != nil {
		log.Printf("[HTTP] CardGetReward marshal 失败: %v", cmerr)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = cardBytes
	if homeOK(call.mainMsgBody) {
		if cardSync != nil && (len(cardSync.AGInfos) > 0 || len(cardSync.Equips) > 0) {
			if pcBytes, perr := pb.MarshalPlayerChangeInfo(&pb.PlayerChangeInfo{ArmorGirls: cardSync.AGInfos, Equips: cardSync.Equips}); perr == nil && len(pcBytes) > 0 {
				call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, &pb.PushBody{
					Header:    proto.Int32(int32(pb.CmdEnum_CmdEnum_PlayerChangeInfo)),
					BodyBytes: pcBytes,
				})
			}
		}
		g.appendPlayerDelta(call.trailingPushes, puid, before)
	}

	g.finish(call)
}

// serveGetHistoryRecord 处理 CmdID 7005。
func (g *HTTPGateway) serveGetHistoryRecord(call *httpCall) {
	puid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	histReq, hherr := pb.UnmarshalHistoryRecordReq(call.req.BodyBytes)
	if hherr != nil {
		log.Printf("[HTTP] HistoryRecord 解析失败: %v", hherr)
		histReq = &pb.HistoryRecordReq{}
	}
	histRsp, _ := g.gachaHandler.HandleHistoryRecord(puid, histReq)
	histBytes, hmerr2 := pb.MarshalHistoryRecordRsp(histRsp)
	if hmerr2 != nil {
		log.Printf("[HTTP] HistoryRecord marshal 失败: %v", hmerr2)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = histBytes

	g.finish(call)
}

// serveDrawCardNew 处理 CmdID 7007。
func (g *HTTPGateway) serveDrawCardNew(call *httpCall) {
	// 与 TCP 的唯一差别：TCP 显式推的是券消耗（ConsumedItems），HTTP 侧
	// appendPlayerDelta 已经按 before/after 快照把道具增减全算进去了，再推一遍会双扣；
	// 所以这里只补 delta 表达不了的新增战姬。
	puid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	poolID, pderr := pb.UnmarshalDrawCardNewReq(call.req.BodyBytes)
	if pderr != nil {
		log.Printf("[HTTP] DrawCardNew 解析失败: %v", pderr)
	}
	before := g.snapshotPlayerDelta(puid)
	newRspBytes, newSync, _ := g.gachaHandler.HandleDrawCardNew(puid, poolID)
	if newRspBytes == nil {
		log.Printf("[HTTP] DrawCardNew 回包为空")
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = newRspBytes
	if homeOK(call.mainMsgBody) {
		if newSync != nil && len(newSync.AGInfos) > 0 {
			if pcBytes, perr := pb.MarshalPlayerChangeInfo(&pb.PlayerChangeInfo{ArmorGirls: newSync.AGInfos}); perr == nil && len(pcBytes) > 0 {
				call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, &pb.PushBody{
					Header:    proto.Int32(int32(pb.CmdEnum_CmdEnum_PlayerChangeInfo)),
					BodyBytes: pcBytes,
				})
			}
		}
		g.appendPlayerDelta(call.trailingPushes, puid, before)
		if ptBytes, pterr := g.gachaHandler.BuildPoolTypePush(puid); pterr == nil && len(ptBytes) > 0 {
			call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, &pb.PushBody{
				Header:    proto.Int32(int32(pb.CmdEnum_CmdEnum_PoolTypePush)),
				BodyBytes: ptBytes,
			})
		}
	}

	g.finish(call)
}

// serveSelectResult 处理 CmdID 7008。
func (g *HTTPGateway) serveSelectResult(call *httpCall) {
	puid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	selReq, selerr := pb.UnmarshalSelectResultReq(call.req.BodyBytes)
	if selerr != nil {
		log.Printf("[HTTP] SelectResult 解析失败: %v", selerr)
		selReq = &pb.SelectResultReq{}
	}
	before := g.snapshotPlayerDelta(puid)
	selBytes, selSync, _ := g.gachaHandler.HandleSelectResult(puid, selReq.ID, selReq.Times)
	if selBytes == nil {
		log.Printf("[HTTP] SelectResult 回包为空")
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = selBytes
	if homeOK(call.mainMsgBody) {
		if selSync != nil && len(selSync.AGInfos) > 0 {
			if pcBytes, perr := pb.MarshalPlayerChangeInfo(&pb.PlayerChangeInfo{ArmorGirls: selSync.AGInfos}); perr == nil && len(pcBytes) > 0 {
				call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, &pb.PushBody{
					Header:    proto.Int32(int32(pb.CmdEnum_CmdEnum_PlayerChangeInfo)),
					BodyBytes: pcBytes,
				})
			}
		}
		g.appendPlayerDelta(call.trailingPushes, puid, before)
	}

	g.finish(call)
}

// serveBuyCard 处理 CmdID 7009。
func (g *HTTPGateway) serveBuyCard(call *httpCall) {
	puid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	buyReq, buyerr := pb.UnmarshalBuyCardReq(call.req.BodyBytes)
	if buyerr != nil {
		log.Printf("[HTTP] BuyCard 解析失败: %v", buyerr)
		buyReq = &pb.BuyCardReq{}
	}
	before := g.snapshotPlayerDelta(puid)
	buyBytes, buyherr := g.gachaHandler.HandleBuyCard(puid, buyReq)
	if buyherr != nil || buyBytes == nil {
		log.Printf("[HTTP] BuyCard 失败: %v", buyherr)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = buyBytes
	if homeOK(call.mainMsgBody) {
		g.appendPlayerDelta(call.trailingPushes, puid, before)
	}

	g.finish(call)
}

// serveCardCurrencyTransformClear 处理 CmdID 7011。
func (g *HTTPGateway) serveCardCurrencyTransformClear(call *httpCall) {
	puid, ok := g.resolveUID(call.req)
	if !ok {
		g.sendError(call.w, int32(pb.Err_TokenError))
		return
	}
	trReq, trerr := pb.UnmarshalTransformClearReq(call.req.BodyBytes)
	if trerr != nil {
		log.Printf("[HTTP] TransformClear 解析失败: %v", trerr)
		trReq = &pb.TransformClearReq{}
	}
	before := g.snapshotPlayerDelta(puid)
	trBytes, trherr := g.gachaHandler.HandleTransformClear(puid, trReq)
	if trherr != nil || trBytes == nil {
		log.Printf("[HTTP] TransformClear 失败: %v", trherr)
		g.sendError(call.w, 9998)
		return
	}
	call.mainMsgBody = trBytes
	if homeOK(call.mainMsgBody) {
		g.appendPlayerDelta(call.trailingPushes, puid, before)
	}

	g.finish(call)
}
