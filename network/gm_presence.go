package network

import (
	"sync"
	"time"

	"server/storage"
)

// gmPresenceTTL matches the client socket heartbeat timeout. A player remains
// online while at least one current-token HTTP request or authenticated socket
// has refreshed presence within this window.
const gmPresenceTTL = 15 * time.Second

type gmPresenceLease struct {
	uid       int32
	token     string
	expiresAt time.Time
}

// gmPresenceTracker is shared by the HTTP and TCP gateways through their common
// Store. UID is the counting key, while each lease carries the concrete token
// so rotated or historical tokens stop counting immediately.
type gmPresenceTracker struct {
	store *storage.Store
	ttl   time.Duration
	now   func() time.Time

	mu   sync.Mutex
	http map[int32]gmPresenceLease
	tcp  map[*tcpConnState]gmPresenceLease
}

var gmPresenceTrackers sync.Map // map[*storage.Store]*gmPresenceTracker

func gmPresenceForStore(store *storage.Store) *gmPresenceTracker {
	if store == nil {
		return nil
	}
	if existing, ok := gmPresenceTrackers.Load(store); ok {
		return existing.(*gmPresenceTracker)
	}
	tracker := &gmPresenceTracker{
		store: store,
		ttl:   gmPresenceTTL,
		now:   time.Now,
		http:  make(map[int32]gmPresenceLease),
		tcp:   make(map[*tcpConnState]gmPresenceLease),
	}
	actual, _ := gmPresenceTrackers.LoadOrStore(store, tracker)
	return actual.(*gmPresenceTracker)
}

func (p *gmPresenceTracker) touchHTTP(token string) {
	if p == nil || p.store == nil || token == "" {
		return
	}
	uid, ok := p.store.GetPlayerByToken(token)
	if !ok || !p.store.GMHasCurrentPlayerToken(uid, token) {
		return
	}
	lease := gmPresenceLease{
		uid:       uid,
		token:     token,
		expiresAt: p.now().Add(p.ttl),
	}
	p.mu.Lock()
	p.http[uid] = lease
	p.mu.Unlock()
}

func (p *gmPresenceTracker) touchTCP(state *tcpConnState) {
	if p == nil || p.store == nil || state == nil {
		return
	}
	if state.uid <= 0 || !p.store.GMHasCurrentPlayerToken(state.uid, state.token) {
		p.removeTCP(state)
		return
	}
	lease := gmPresenceLease{
		uid:       state.uid,
		token:     state.token,
		expiresAt: p.now().Add(p.ttl),
	}
	p.mu.Lock()
	p.tcp[state] = lease
	p.mu.Unlock()
}

func (p *gmPresenceTracker) removeTCP(state *tcpConnState) {
	if p == nil || state == nil {
		return
	}
	p.mu.Lock()
	delete(p.tcp, state)
	p.mu.Unlock()
}

func (p *gmPresenceTracker) count() int {
	if p == nil || p.store == nil {
		return 0
	}
	now := p.now()

	p.mu.Lock()
	leases := make([]gmPresenceLease, 0, len(p.http)+len(p.tcp))
	for uid, lease := range p.http {
		if !now.Before(lease.expiresAt) {
			delete(p.http, uid)
			continue
		}
		leases = append(leases, lease)
	}
	for state, lease := range p.tcp {
		if !now.Before(lease.expiresAt) {
			delete(p.tcp, state)
			continue
		}
		leases = append(leases, lease)
	}
	p.mu.Unlock()

	uids := make(map[int32]struct{}, len(leases))
	for _, lease := range leases {
		if p.store.GMHasCurrentPlayerToken(lease.uid, lease.token) {
			uids[lease.uid] = struct{}{}
		}
	}
	return len(uids)
}

func (s *TCPServer) gmPresenceTouch(state *tcpConnState) {
	if s == nil || s.store == nil {
		return
	}
	gmPresenceForStore(s.store).touchTCP(state)
}

func (s *TCPServer) gmPresenceRemove(state *tcpConnState) {
	if s == nil || s.store == nil {
		return
	}
	gmPresenceForStore(s.store).removeTCP(state)
}
