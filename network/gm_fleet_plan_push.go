package network

import (
	"context"
	"log"
	"net"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/gm"
	"server/handler"
	"server/pb"
	"server/storage"
)

// GMNotifyFleetPlan 向所有在线已登录 TCP 会话推送最新舰队计划（310000）与舰队计划补给商店（3004）。
func (s *TCPServer) GMNotifyFleetPlan(ctx context.Context) gm.DeliveryResult {
	return s.notifyGMLive(ctx, 0, gmPushFleetPlan)
}

func (s *TCPServer) enqueueGMFleetPlanRefresh() {
	s.gmLiveMu.Lock()
	sessions := make([]*gmLiveSession, 0)
	for _, bucket := range s.gmLiveSessions {
		for session := range bucket {
			sessions = append(sessions, session)
		}
	}
	s.gmLiveMu.Unlock()
	for _, session := range sessions {
		session.enqueue(session.identitySnapshot(), gmPushFleetPlan, nil)
	}
}

func buildGMFleetPlanPushes(store *storage.Store, uid int32) ([]*pb.PushBody, error) {
	cfg := config.GetConfigManager()
	pushes := make([]*pb.PushBody, 0, 2)
	if passBytes, ok := handler.NewPassHandler(store, cfg).BuildBattlePassPush(uid); ok && len(passBytes) > 0 {
		pushes = append(pushes, &pb.PushBody{
			Header:    proto.Int32(int32(pb.CmdEnum_CmdEnum_BattlePassPush)),
			BodyBytes: passBytes,
		})
	}
	ext := handler.NewStoreExtHandler(store)
	storeBytes, err := ext.BuildFleetPlanStoreListPush(uid)
	if err != nil {
		return nil, err
	}
	if len(storeBytes) > 0 {
		pushes = append(pushes, &pb.PushBody{
			Header:    proto.Int32(int32(pb.CmdEnum_CmdEnum_StorePush)),
			BodyBytes: storeBytes,
		})
	}
	return pushes, nil
}

func (s *TCPServer) pushGMFleetPlanOutcome(session *gmLiveSession, conn net.Conn, state *tcpConnState) gmPushOutcome {
	if s == nil || s.store == nil || session == nil || state == nil ||
		conn == nil || !gmTCPIdentityValid(s.store, state) || !s.store.LoginInfoServed(state.uid) {
		return gmPushOutcome{skipped: true}
	}
	if session.gmFleetPlanUID != state.uid || session.gmFleetPlanToken != state.token {
		session.gmFleetPlanUID = state.uid
		session.gmFleetPlanToken = state.token
		session.gmFleetPlanRevision = 0
		session.gmFleetPlanPending = nil
	}
	revision := config.GetConfigManager().FleetPlanRevision()
	if revision == 0 || session.gmFleetPlanRevision == revision {
		return gmPushOutcome{skipped: true}
	}
	batch := session.gmFleetPlanPending
	if batch == nil || batch.revision != revision {
		pushes, err := buildGMFleetPlanPushes(s.store, state.uid)
		if err != nil {
			log.Printf("[GM] failed to build fleet plan refresh for uid=%d: %v", state.uid, err)
			return gmPushOutcome{failed: true}
		}
		if revision != config.GetConfigManager().FleetPlanRevision() {
			return gmPushOutcome{failed: true}
		}
		batch = &gmOperationBatch{revision: revision, pushes: pushes}
		session.gmFleetPlanPending = batch
	}
	outcome := gmPushOutcome{}
	for batch.next < len(batch.pushes) {
		if revision != config.GetConfigManager().FleetPlanRevision() {
			session.gmFleetPlanPending = nil
			return outcome
		}
		if !s.store.GMHasCurrentPlayerToken(state.uid, state.token) {
			outcome.skipped = true
			return outcome
		}
		push := batch.pushes[batch.next]
		outcome.protocols = append(outcome.protocols, push.GetHeader())
		written, err := writeTCPPacket(conn, state, push.GetHeader(), push.BodyBytes)
		if err != nil {
			log.Printf("[GM] fleet plan refresh write failed uid=%d cmd=%d: written=%d err=%v", state.uid, push.GetHeader(), written, err)
			outcome.failed = true
			return outcome
		}
		batch.next++
		outcome.sent = true
		outcome.frames++
	}
	if revision != config.GetConfigManager().FleetPlanRevision() {
		session.gmFleetPlanPending = nil
		return outcome
	}
	session.gmFleetPlanRevision = revision
	session.gmFleetPlanPending = nil
	return outcome
}

func (g *HTTPGateway) appendGMFleetPlanPush(call *httpCall) *gmOperationDelivery {
	if g == nil || g.store == nil || call == nil || call.req == nil {
		return nil
	}
	if call.req.MsgID == int32(pb.Cmd_PlayerLogin) || call.req.MsgID == int32(pb.Cmd_PlayerRegist) {
		return nil
	}
	uid, ok := g.store.GetPlayerByToken(call.req.Token)
	if !ok || !g.store.GMHasCurrentPlayerToken(uid, call.req.Token) {
		return nil
	}
	revision := config.GetConfigManager().FleetPlanRevision()
	if call.req.MsgID == int32(pb.Cmd_PlayerLoginGetInfo) {
		if revision != 0 {
			return &gmOperationDelivery{uid: uid, token: call.req.Token, revision: revision}
		}
		return nil
	}
	if !g.store.LoginInfoServed(uid) || revision == 0 {
		return nil
	}
	if delivered, ok := g.gmFleetPlanDeliveries.Load(uid); ok {
		previous := delivered.(gmOperationDelivery)
		if previous.token == call.req.Token && previous.revision == revision {
			return nil
		}
	}
	pushes, err := buildGMFleetPlanPushes(g.store, uid)
	if err != nil {
		log.Printf("[GM] failed to build HTTP fleet plan refresh for uid=%d: %v", uid, err)
		return nil
	}
	if len(pushes) == 0 {
		return nil
	}
	if call.trailingPushes == nil {
		call.trailingPushes = &pb.PushMsg2Client{}
	}
	call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, pushes...)
	return &gmOperationDelivery{uid: uid, token: call.req.Token, revision: revision}
}

func (g *HTTPGateway) markGMFleetPlanDelivered(delivery *gmOperationDelivery) {
	if g != nil && delivery != nil {
		g.gmFleetPlanDeliveries.Store(delivery.uid, *delivery)
	}
}
