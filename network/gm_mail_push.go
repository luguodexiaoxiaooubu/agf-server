package network

import (
	"context"
	"net"

	"server/gm"
	"server/pb"
)

type gmMailDelivery struct {
	uid    int32
	token  string
	mailID int32
}

// GMNotifyMail returns a short-window transport summary. The legacy pending
// chat flag remains as a fallback when no authenticated live session exists.
func (s *TCPServer) GMNotifyMail(ctx context.Context, uid int32) gm.DeliveryResult {
	result := s.notifyGMLive(ctx, uid, gmPushMail)
	if result.Sent == 0 || result.Failed > 0 {
		s.armLegacyGMMail(uid)
	}
	return result
}

func (s *TCPServer) armLegacyGMMail(uid int32) {
	if s == nil {
		return
	}
	s.chatMu.Lock()
	defer s.chatMu.Unlock()
	if uid > 0 {
		if reg := s.chatConns[uid]; reg != nil {
			reg.gmMailPending = true
		}
		return
	}
	for _, reg := range s.chatConns {
		if reg != nil {
			reg.gmMailPending = true
		}
	}
}

func (s *TCPServer) pushGMMailOutcome(conn net.Conn, state *tcpConnState) gmPushOutcome {
	if s == nil || s.store == nil || s.playerHandler == nil ||
		conn == nil || state == nil || state.uid <= 0 || state.token == "" ||
		!gmTCPIdentityValid(s.store, state) || !s.store.LoginInfoServed(state.uid) {
		return gmPushOutcome{skipped: true}
	}
	push := s.playerHandler.BuildMailPush(state.uid)
	if len(push.Mails) == 0 {
		return gmPushOutcome{skipped: true}
	}
	var newestID int32
	for _, mail := range push.Mails {
		if mail != nil && mail.ID > newestID {
			newestID = mail.ID
		}
	}
	if newestID <= 0 {
		return gmPushOutcome{skipped: true}
	}
	delivered := state.gmMailDelivery
	if delivered.uid == state.uid && delivered.token == state.token && delivered.mailID >= newestID {
		return gmPushOutcome{skipped: true}
	}
	body, err := pb.MarshalMailPushRsp(push)
	if err != nil {
		return gmPushOutcome{failed: true}
	}
	outcome := gmPushOutcome{}
	if !writeGMWireFrame(conn, state, pb.CmdMailPush, body, &outcome) {
		return outcome
	}
	state.gmMailDelivery = gmMailDelivery{
		uid: state.uid, token: state.token, mailID: newestID,
	}
	return outcome
}

func (s *TCPServer) pushPendingGMMail(conn net.Conn, state *tcpConnState) {
	if s == nil || state == nil || state.serverType != 3 || state.uid <= 0 {
		return
	}
	if !gmTCPIdentityValid(s.store, state) || !s.store.LoginInfoServed(state.uid) {
		return
	}
	s.chatMu.Lock()
	reg := s.chatConns[state.uid]
	pending := reg != nil && reg.conn == conn && reg.gmMailPending
	s.chatMu.Unlock()
	if !pending {
		return
	}
	outcome := s.pushGMMailOutcome(conn, state)
	if outcome.failed || (!outcome.sent && !outcome.skipped) {
		return
	}
	s.chatMu.Lock()
	if current := s.chatConns[state.uid]; current != nil && current.conn == conn {
		current.gmMailPending = false
	}
	s.chatMu.Unlock()
}
