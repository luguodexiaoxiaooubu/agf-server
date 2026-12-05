package network

import (
	"context"
	"log"
	"net"
	"time"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/gm"
	"server/handler"
	"server/pb"
	"server/storage"
)

type gmOperationDelivery struct {
	uid      int32
	token    string
	revision uint64
}

type gmOperationBatch struct {
	revision uint64
	pushes   []*pb.PushBody
	next     int
}

const gmOperationPollInterval = 500 * time.Millisecond

func (s *TCPServer) GMNotifyOperations(ctx context.Context) gm.DeliveryResult {
	return s.notifyGMLive(ctx, 0, gmPushOperations)
}

func (s *TCPServer) monitorGMOperations() {
	defer s.wg.Done()
	ticker := time.NewTicker(gmOperationPollInterval)
	defer ticker.Stop()
	revision := config.GetConfigManager().OperationRevision()
	fleetPlanRev := config.GetConfigManager().FleetPlanRevision()
	s.enqueueGMOperationRefresh()
	for {
		select {
		case <-s.quit:
			return
		case <-ticker.C:
			current := config.GetConfigManager().OperationRevision()
			if current != revision {
				revision = current
				s.enqueueGMOperationRefresh()
			}
			currentFP := config.GetConfigManager().FleetPlanRevision()
			if currentFP != fleetPlanRev {
				fleetPlanRev = currentFP
				s.enqueueGMFleetPlanRefresh()
			}
		}
	}
}

func (s *TCPServer) enqueueGMOperationRefresh() {
	s.gmLiveMu.Lock()
	sessions := make([]*gmLiveSession, 0)
	for _, bucket := range s.gmLiveSessions {
		for session := range bucket {
			sessions = append(sessions, session)
		}
	}
	s.gmLiveMu.Unlock()
	for _, session := range sessions {
		session.enqueue(session.identitySnapshot(), gmPushOperations, nil)
	}
}

func buildGMOperationsPushes(store *storage.Store, uid int32) ([]*pb.PushBody, error) {
	cfg := config.GetConfigManager()
	activity := handler.NewActivityHandler(store, cfg)
	configuration, err := pb.MarshalActivityConfigsS2C(activity.NewActivityConfigsPush(uid))
	if err != nil {
		return nil, err
	}
	pools, err := handler.NewGachaHandler(store, cfg).BuildPoolInfoPush(uid)
	if err != nil {
		return nil, err
	}
	activities := handler.NewActivityM12Handler(store, cfg).BuildActivityPush(uid)
	promotions, err := handler.BuildGMOperationPromotionPush(uid, store)
	if err != nil {
		return nil, err
	}
	return []*pb.PushBody{
		{Header: proto.Int32(int32(pb.CmdEnum_CmdEnum_ActivityConfigsPush)), BodyBytes: configuration},
		{Header: proto.Int32(int32(pb.CmdEnum_CmdEnum_ActivityPush)), BodyBytes: activities},
		{Header: proto.Int32(19002), BodyBytes: promotions},
		{Header: proto.Int32(int32(pb.CmdEnum_CmdEnum_PoolInfoPush)), BodyBytes: pools},
	}, nil
}

func (s *TCPServer) pushGMOperations(conn net.Conn, state *tcpConnState) {
	s.pushGMOperationsOutcome(conn, state)
}

func (s *TCPServer) pushGMOperationsOutcome(conn net.Conn, state *tcpConnState) gmPushOutcome {
	if s == nil || s.store == nil || state == nil ||
		conn == nil || !gmTCPIdentityValid(s.store, state) || !s.store.LoginInfoServed(state.uid) {
		return gmPushOutcome{skipped: true}
	}
	if state.gmOperationsUID != state.uid || state.gmOperationsToken != state.token {
		state.gmOperationsUID = state.uid
		state.gmOperationsToken = state.token
		state.gmOperationsRevision = 0
		state.gmOperationsPending = nil
	}
	revision := config.GetConfigManager().OperationRevision()
	if revision == 0 || state.gmOperationsRevision == revision {
		return gmPushOutcome{skipped: true}
	}
	batch := state.gmOperationsPending
	if batch == nil || batch.revision != revision {
		pushes, err := buildGMOperationsPushes(s.store, state.uid)
		if err != nil {
			log.Printf("[GM] failed to build operation refresh for uid=%d: %v", state.uid, err)
			return gmPushOutcome{failed: true}
		}
		if revision != config.GetConfigManager().OperationRevision() {
			return gmPushOutcome{failed: true}
		}
		batch = &gmOperationBatch{revision: revision, pushes: pushes}
		state.gmOperationsPending = batch
	}
	outcome := gmPushOutcome{}
	for batch.next < len(batch.pushes) {
		if revision != config.GetConfigManager().OperationRevision() {
			state.gmOperationsPending = nil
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
			log.Printf("[GM] operation refresh write failed uid=%d cmd=%d: written=%d err=%v", state.uid, push.GetHeader(), written, err)
			outcome.failed = true
			return outcome
		}
		batch.next++
		switch push.GetHeader() {
		case int32(pb.CmdEnum_CmdEnum_PromotionInfoPush):
			state.promotionPushSent = true
		case int32(pb.CmdEnum_CmdEnum_ActivityConfigsPush):
			state.activityConfigPushSent = true
		}
		outcome.sent = true
		outcome.frames++
	}
	if revision != config.GetConfigManager().OperationRevision() {
		state.gmOperationsPending = nil
		return outcome
	}
	state.gmOperationsRevision = revision
	state.gmOperationsPending = nil
	return outcome
}

func (g *HTTPGateway) appendGMOperationsPush(call *httpCall) {
	if g == nil || g.store == nil || call == nil || call.req == nil ||
		call.req.MsgID == int32(pb.Cmd_PlayerLogin) || call.req.MsgID == int32(pb.Cmd_PlayerRegist) ||
		call.req.MsgID == int32(pb.Cmd_PlayerLoginGetInfo) {
		return
	}
	uid, ok := g.store.GetPlayerByToken(call.req.Token)
	if !ok || !g.store.GMHasCurrentPlayerToken(uid, call.req.Token) ||
		!g.store.LoginInfoServed(uid) {
		return
	}
	revision := config.GetConfigManager().OperationRevision()
	if revision == 0 {
		return
	}
	if delivered, ok := g.gmOperationDeliveries.Load(uid); ok {
		previous := delivered.(gmOperationDelivery)
		if previous.token == call.req.Token && previous.revision == revision {
			return
		}
	}
	delivery := &gmOperationDelivery{uid: uid, token: call.req.Token, revision: revision}
	pushes, err := buildGMOperationsPushes(g.store, uid)
	if err != nil {
		log.Printf("[GM] failed to build HTTP operation refresh for uid=%d: %v", uid, err)
		return
	}
	if call.trailingPushes == nil {
		call.trailingPushes = &pb.PushMsg2Client{}
	}
	call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, pushes...)
	call.gmOperationsDelivery = delivery
}

func (g *HTTPGateway) markGMOperationsDelivered(call *httpCall) {
	if call.gmOperationsDelivery != nil {
		delivery := *call.gmOperationsDelivery
		g.gmOperationDeliveries.Store(delivery.uid, delivery)
	}
}
