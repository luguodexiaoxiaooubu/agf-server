package network

import (
	"context"
	"net"
	"sync"
	"time"

	"server/config"
	"server/gm"
)

const gmLiveNotifyWait = 750 * time.Millisecond

type gmPushFlags uint8

const (
	gmPushRewards gmPushFlags = 1 << iota
	gmPushMail
	gmPushOperations
	gmPushFleetPlan
)

type gmLiveTarget struct {
	uid        int32
	token      string
	serverType int32
}

type gmLiveQueue struct {
	mu        sync.Mutex
	target    gmLiveTarget
	flags     gmPushFlags
	waiters   []chan gm.DeliverySession
	scheduled bool
	closed    bool
}

type gmLiveSession struct {
	server *TCPServer
	conn   net.Conn
	state  *tcpConnState

	opMu sync.Mutex

	identityMu sync.RWMutex
	identity   gmLiveTarget

	queue gmLiveQueue
	wake  chan struct{}
	done  chan struct{}

	stopOnce   sync.Once
	workerDone chan struct{}

	gmFleetPlanUID      int32
	gmFleetPlanToken    string
	gmFleetPlanRevision uint64
	gmFleetPlanPending  *gmOperationBatch
}

func (s *TCPServer) startGMLiveSession(conn net.Conn, state *tcpConnState) *gmLiveSession {
	session := &gmLiveSession{
		server:     s,
		conn:       conn,
		state:      state,
		wake:       make(chan struct{}, 1),
		done:       make(chan struct{}),
		workerDone: make(chan struct{}),
	}
	state.gmLive = session
	go session.run()
	return session
}

func (session *gmLiveSession) run() {
	defer close(session.workerDone)
	retry := time.NewTimer(gmOperationPollInterval)
	retry.Stop()
	defer retry.Stop()
	var retryTarget gmLiveTarget
	var retryFlags gmPushFlags
	var retryArmed bool
	stopRetry := func() {
		if !retryArmed {
			return
		}
		retry.Stop()
		select {
		case <-retry.C:
		default:
		}
		retryArmed = false
	}
	setRetry := func(target gmLiveTarget, flags gmPushFlags, result gm.DeliverySession) {
		if retryFlags != 0 && retryTarget != target {
			retryFlags = 0
			stopRetry()
		}
		retryable := flags & (gmPushOperations | gmPushFleetPlan)
		if result.State == "failed" || result.State == "partial" || result.State == "pending" {
			retryTarget = target
			retryFlags |= retryable
		} else {
			retryFlags &^= retryable
		}
		if retryFlags == 0 {
			stopRetry()
		} else if !retryArmed {
			retry.Reset(gmOperationPollInterval)
			retryArmed = true
		}
	}
	for {
		select {
		case <-session.wake:
			target, flags, waiters := session.take()
			if flags == 0 {
				continue
			}
			result := session.process(target, flags)
			if flags&(gmPushOperations|gmPushFleetPlan) != 0 {
				setRetry(target, flags, result)
			}
			for _, waiter := range waiters {
				select {
				case waiter <- result:
				default:
				}
			}
		case <-retry.C:
			retryArmed = false
			pendingFlags := retryFlags
			retryFlags = 0
			if pendingFlags != 0 {
				result := session.process(retryTarget, pendingFlags)
				setRetry(retryTarget, pendingFlags, result)
			}
		case <-session.done:
			return
		}
	}
}

func (session *gmLiveSession) process(target gmLiveTarget, flags gmPushFlags) gm.DeliverySession {
	session.opMu.Lock()
	defer session.opMu.Unlock()

	result := gm.DeliverySession{ServerType: target.serverType}
	current := session.identitySnapshot()
	if current != target || !gmTCPIdentityValid(session.server.store, session.state) {
		result.State = "skipped"
		return result
	}

	var sent, skipped, failed, pending bool
	appendOutcome := func(outcome gmPushOutcome) {
		if outcome.sent {
			sent = true
		}
		if outcome.skipped {
			skipped = true
		}
		if outcome.failed {
			failed = true
		}
		result.FramesSent += outcome.frames
		result.Protocols = append(result.Protocols, outcome.protocols...)
	}

	if flags&gmPushRewards != 0 {
		appendOutcome(session.server.pushGMRewardsOutcome(session.conn, session.state))
	}
	if flags&gmPushMail != 0 {
		appendOutcome(session.server.pushGMMailOutcome(session.conn, session.state))
	}
	if flags&gmPushOperations != 0 {
		outcome := session.server.pushGMOperationsOutcome(session.conn, session.state)
		appendOutcome(outcome)
		pending = !session.server.store.LoginInfoServed(target.uid) ||
			(!outcome.failed && session.state.gmOperationsRevision != config.GetConfigManager().OperationRevision())
	}
	if flags&gmPushFleetPlan != 0 {
		outcome := session.server.pushGMFleetPlanOutcome(session, session.conn, session.state)
		appendOutcome(outcome)
		if !session.server.store.LoginInfoServed(target.uid) ||
			(!outcome.failed && session.gmFleetPlanRevision != config.GetConfigManager().FleetPlanRevision()) {
			pending = true
		}
	}
	switch {
	case failed && sent:
		result.State = "partial"
	case failed:
		result.State = "failed"
	case pending:
		result.State = "pending"
	case sent:
		result.State = "sent"
	case skipped:
		result.State = "skipped"
	default:
		result.State = "skipped"
	}
	result.Protocols = uniqueProtocols(result.Protocols)
	return result
}

func (session *gmLiveSession) enqueue(
	target gmLiveTarget,
	flags gmPushFlags,
	waiter chan gm.DeliverySession,
) bool {
	session.queue.mu.Lock()
	defer session.queue.mu.Unlock()
	if session.queue.closed {
		return false
	}

	if session.queue.scheduled && session.queue.target != target {
		old := gm.DeliverySession{
			ServerType: session.queue.target.serverType,
			State:      "skipped",
		}
		for _, previous := range session.queue.waiters {
			select {
			case previous <- old:
			default:
			}
		}
		session.queue.waiters = nil
		session.queue.flags = 0
	}

	session.queue.target = target
	session.queue.flags |= flags
	if waiter != nil {
		session.queue.waiters = append(session.queue.waiters, waiter)
	}
	if !session.queue.scheduled {
		session.queue.scheduled = true
		select {
		case session.wake <- struct{}{}:
		default:
		}
	}
	return true
}

func (session *gmLiveSession) take() (gmLiveTarget, gmPushFlags, []chan gm.DeliverySession) {
	session.queue.mu.Lock()
	defer session.queue.mu.Unlock()
	if !session.queue.scheduled {
		return gmLiveTarget{}, 0, nil
	}
	target := session.queue.target
	flags := session.queue.flags
	waiters := session.queue.waiters
	session.queue.flags = 0
	session.queue.waiters = nil
	session.queue.scheduled = false
	return target, flags, waiters
}

func (session *gmLiveSession) close() {
	session.stopOnce.Do(func() {
		session.queue.mu.Lock()
		session.queue.closed = true
		waiters := session.queue.waiters
		target := session.queue.target
		session.queue.waiters = nil
		session.queue.flags = 0
		session.queue.mu.Unlock()
		for _, waiter := range waiters {
			select {
			case waiter <- gm.DeliverySession{
				ServerType: target.serverType,
				State:      "pending",
			}:
			default:
			}
		}
		close(session.done)
	})
	session.opMu.Lock()
	session.server.removeGMLiveSessionLocked(session)
	session.opMu.Unlock()
	<-session.workerDone
}

func (session *gmLiveSession) setIdentity(state *tcpConnState) {
	target := gmLiveTarget{}
	if state != nil {
		target = gmLiveTarget{
			uid:        state.uid,
			token:      state.token,
			serverType: state.serverType,
		}
	}
	session.identityMu.Lock()
	session.identity = target
	session.identityMu.Unlock()
}

func (session *gmLiveSession) identitySnapshot() gmLiveTarget {
	session.identityMu.RLock()
	defer session.identityMu.RUnlock()
	return session.identity
}

func (s *TCPServer) syncGMLiveSession(state *tcpConnState) {
	if s == nil || state == nil || state.gmLive == nil {
		return
	}
	session := state.gmLive
	previous := session.identitySnapshot()
	session.setIdentity(state)

	s.gmLiveMu.Lock()
	if s.gmLiveSessions == nil {
		s.gmLiveSessions = make(map[int32]map[*gmLiveSession]struct{})
	}
	for uid, bucket := range s.gmLiveSessions {
		delete(bucket, session)
		if len(bucket) == 0 {
			delete(s.gmLiveSessions, uid)
		}
	}
	if gmTCPIdentityValid(s.store, state) {
		bucket := s.gmLiveSessions[state.uid]
		if bucket == nil {
			bucket = make(map[*gmLiveSession]struct{})
			s.gmLiveSessions[state.uid] = bucket
		}
		bucket[session] = struct{}{}
	}
	s.gmLiveMu.Unlock()
	s.connMu.Lock()
	running := s.listener != nil && !s.stopping
	s.connMu.Unlock()
	if running && previous != session.identitySnapshot() && gmTCPIdentityValid(s.store, state) {
		session.enqueue(session.identitySnapshot(), gmPushOperations, nil)
	}
}

func (s *TCPServer) removeGMLiveSessionLocked(session *gmLiveSession) {
	if s == nil || session == nil {
		return
	}
	s.gmLiveMu.Lock()
	defer s.gmLiveMu.Unlock()
	for uid, bucket := range s.gmLiveSessions {
		delete(bucket, session)
		if len(bucket) == 0 {
			delete(s.gmLiveSessions, uid)
		}
	}
}

func (s *TCPServer) closeGMLiveSessions() {
	if s == nil {
		return
	}
	s.gmLiveMu.Lock()
	sessions := make([]*gmLiveSession, 0)
	for _, bucket := range s.gmLiveSessions {
		for session := range bucket {
			sessions = append(sessions, session)
		}
	}
	s.gmLiveMu.Unlock()
	for _, session := range sessions {
		session.stopOnce.Do(func() {
			session.queue.mu.Lock()
			session.queue.closed = true
			session.queue.mu.Unlock()
			close(session.done)
		})
	}
}

func gmTCPIdentityValid(store interface {
	GMHasCurrentPlayerToken(int32, string) bool
}, state *tcpConnState) bool {
	if store == nil || state == nil || state.uid <= 0 || state.token == "" {
		return false
	}
	if state.serverType < 1 || state.serverType > 3 {
		return false
	}
	return store.GMHasCurrentPlayerToken(state.uid, state.token)
}

func (s *TCPServer) GMNotifyRewards(ctx context.Context, uid int32) gm.DeliveryResult {
	return s.notifyGMLive(ctx, uid, gmPushRewards)
}

func (s *TCPServer) notifyGMLive(ctx context.Context, uid int32, flags gmPushFlags) gm.DeliveryResult {
	result := gm.DeliveryResult{State: "unavailable", ClientApplied: "unknown"}
	if s == nil || s.store == nil {
		return result
	}
	if ctx == nil {
		ctx = context.Background()
	}

	s.gmLiveMu.Lock()
	sessions := make([]*gmLiveSession, 0)
	addBucket := func(bucket map[*gmLiveSession]struct{}) {
		for session := range bucket {
			sessions = append(sessions, session)
		}
	}
	if uid > 0 {
		addBucket(s.gmLiveSessions[uid])
	} else {
		for _, bucket := range s.gmLiveSessions {
			addBucket(bucket)
		}
	}
	s.gmLiveMu.Unlock()

	if len(sessions) == 0 {
		result.State = "offline"
		return result
	}

	results := make(chan gm.DeliverySession, len(sessions))
	for _, session := range sessions {
		target := session.identitySnapshot()
		if uid > 0 && target.uid != uid {
			result.Pending++
			result.Sessions = append(result.Sessions, gm.DeliverySession{
				ServerType: target.serverType,
				State:      "pending",
			})
			continue
		}
		if session.enqueue(target, flags, results) {
			result.Scheduled++
		} else {
			result.Pending++
			result.Sessions = append(result.Sessions, gm.DeliverySession{
				ServerType: target.serverType,
				State:      "pending",
			})
		}
	}

	remaining := result.Scheduled
	timer := time.NewTimer(gmLiveNotifyWait)
	defer timer.Stop()
	for remaining > 0 {
		select {
		case sessionResult := <-results:
			result.Sessions = append(result.Sessions, sessionResult)
			addDeliverySession(&result, sessionResult)
			remaining--
		case <-timer.C:
			result.Pending += remaining
			remaining = 0
		case <-ctx.Done():
			result.Pending += remaining
			remaining = 0
		}
	}
	finalizeDeliveryResult(&result)
	return result
}

func finalizeDeliveryResult(result *gm.DeliveryResult) {
	if result == nil {
		return
	}
	result.Protocols = uniqueProtocols(result.Protocols)
	switch {
	case result.Sent > 0 && (result.Pending > 0 || result.Failed > 0):
		result.State = "partial"
	case result.Sent > 0:
		result.State = "sent"
	case result.Failed > 0:
		result.State = "failed"
	case result.Pending > 0:
		result.State = "pending"
	case result.Skipped > 0:
		result.State = "skipped"
	default:
		result.State = "skipped"
	}
}

func addDeliverySession(result *gm.DeliveryResult, session gm.DeliverySession) {
	if result == nil {
		return
	}
	result.FramesSent += session.FramesSent
	result.Protocols = append(result.Protocols, session.Protocols...)
	switch session.State {
	case "sent":
		result.Sent++
	case "partial":
		result.Sent++
		result.Failed++
	case "failed":
		result.Failed++
	case "pending":
		result.Pending++
		if session.FramesSent > 0 {
			result.Sent++
		}
	case "skipped":
		result.Skipped++
	}
}

func uniqueProtocols(protocols []int32) []int32 {
	if len(protocols) == 0 {
		return nil
	}
	seen := make(map[int32]struct{}, len(protocols))
	out := make([]int32, 0, len(protocols))
	for _, protocol := range protocols {
		if protocol <= 0 {
			continue
		}
		if _, ok := seen[protocol]; ok {
			continue
		}
		seen[protocol] = struct{}{}
		out = append(out, protocol)
	}
	return out
}
