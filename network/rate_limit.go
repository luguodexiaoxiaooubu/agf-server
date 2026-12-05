package network

import (
	"math"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultMaxDeliveryEntries = 4096
	defaultMaxTCPConns        = 512
	defaultTCPReadIdleSec     = 300
	defaultUnauthTCPReadIdle  = 30 * time.Second
	defaultMaxRateLimitIPs    = 4096
)

// envIntCache caches a parsed positive int from an environment variable while
// preserving immediate dynamic updates (e.g., t.Setenv in tests).
type envIntCache struct {
	key        string
	defaultVal int
	cached     atomic.Pointer[cachedEnvInt]
}

type cachedEnvInt struct {
	raw string
	val int
}

func (c *envIntCache) get() int {
	raw, ok := os.LookupEnv(c.key)
	if !ok || raw == "" {
		return c.defaultVal
	}
	if cur := c.cached.Load(); cur != nil && cur.raw == raw {
		return cur.val
	}
	val := c.defaultVal
	if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && parsed > 0 {
		val = parsed
	}
	c.cached.Store(&cachedEnvInt{raw: raw, val: val})
	return val
}

// envFloatCache caches a parsed non-negative float64 from an environment variable
// while preserving immediate dynamic updates (e.g., t.Setenv in tests).
type envFloatCache struct {
	key        string
	defaultVal float64
	cached     atomic.Pointer[cachedEnvFloat]
}

type cachedEnvFloat struct {
	raw string
	val float64
}

func (c *envFloatCache) get() float64 {
	raw, ok := os.LookupEnv(c.key)
	if !ok || raw == "" {
		return c.defaultVal
	}
	if cur := c.cached.Load(); cur != nil && cur.raw == raw {
		return cur.val
	}
	val := c.defaultVal
	if parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed > 0 {
		val = parsed
	}
	c.cached.Store(&cachedEnvFloat{raw: raw, val: val})
	return val
}

var (
	slowHTTPMSEnvCache       = envIntCache{key: "AGF_SLOW_REQ_MS", defaultVal: defaultSlowHTTPRequestMS}
	slowTCPMSEnvCache        = envIntCache{key: "AGF_SLOW_TCP_MS", defaultVal: defaultSlowTCPPacketMS}
	maxTCPConnsEnvCache      = envIntCache{key: "AGF_MAX_TCP_CONNS", defaultVal: defaultMaxTCPConns}
	tcpReadIdleSecEnvCache   = envIntCache{key: "AGF_TCP_READ_IDLE_SEC", defaultVal: defaultTCPReadIdleSec}
	httpRateLimitRPSEnvCache = envFloatCache{key: "AGF_HTTP_RATE_LIMIT_RPS", defaultVal: 0}
	httpRateBurstEnvCache    = envIntCache{key: "AGF_HTTP_RATE_LIMIT_BURST", defaultVal: 0}
)

func resolveMaxTCPConns() int {
	return maxTCPConnsEnvCache.get()
}

func resolveTCPReadIdleTimeout(authenticated bool) time.Duration {
	idle := time.Duration(tcpReadIdleSecEnvCache.get()) * time.Second
	if idle <= 0 {
		idle = defaultTCPReadIdleSec * time.Second
	}
	if !authenticated && defaultUnauthTCPReadIdle < idle {
		return defaultUnauthTCPReadIdle
	}
	return idle
}

func resolveHTTPRateLimitConfig() (rps float64, burst float64) {
	rps = httpRateLimitRPSEnvCache.get()
	if rps <= 0 {
		return 0, 0
	}
	if b := httpRateBurstEnvCache.get(); b > 0 {
		return rps, float64(b)
	}
	burst = math.Ceil(rps * 2)
	if burst < 1 {
		burst = 1
	}
	return rps, burst
}

// boundedDeliveryMap is a drop-in bounded replacement for sync.Map used by
// HTTP GM delivery trackers. It supports zero-value construction, lock-light
// concurrent reads, and deterministic LRU eviction when the entry cap is reached.
type boundedDeliveryMap struct {
	mu         sync.RWMutex
	entries    map[any]*boundedDeliveryEntry
	seq        atomic.Uint64
	maxEntries int
}

type boundedDeliveryEntry struct {
	value     any
	accessSeq atomic.Uint64
}

func (m *boundedDeliveryMap) limit() int {
	if m.maxEntries > 0 {
		return m.maxEntries
	}
	return defaultMaxDeliveryEntries
}

func (m *boundedDeliveryMap) Load(key any) (any, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.RLock()
	e, ok := m.entries[key]
	var val any
	if ok && e != nil {
		val = e.value
	}
	m.mu.RUnlock()
	if !ok || e == nil {
		return nil, false
	}
	e.accessSeq.Store(m.seq.Add(1))
	return val, true
}

func (m *boundedDeliveryMap) Store(key, value any) {
	if m == nil {
		return
	}
	entry := &boundedDeliveryEntry{value: value}
	entry.accessSeq.Store(m.seq.Add(1))

	m.mu.Lock()
	if m.entries == nil {
		m.entries = make(map[any]*boundedDeliveryEntry, 64)
	}
	if _, exists := m.entries[key]; !exists {
		capLimit := m.limit()
		if len(m.entries) >= capLimit {
			m.evictOldestLocked(capLimit)
		}
	}
	m.entries[key] = entry
	m.mu.Unlock()
}

func (m *boundedDeliveryMap) Delete(key any) {
	if m == nil {
		return
	}
	m.mu.Lock()
	delete(m.entries, key)
	m.mu.Unlock()
}

func (m *boundedDeliveryMap) Len() int {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	n := len(m.entries)
	m.mu.RUnlock()
	return n
}

func (m *boundedDeliveryMap) evictOldestLocked(capLimit int) {
	evictCount := capLimit / 4
	if evictCount < 1 {
		evictCount = 1
	}
	overflow := len(m.entries) - capLimit + 1
	if evictCount < overflow {
		evictCount = overflow
	}
	if evictCount >= len(m.entries) {
		clear(m.entries)
		return
	}
	type keySeq struct {
		key any
		seq uint64
	}
	ranked := make([]keySeq, 0, len(m.entries))
	for k, e := range m.entries {
		var s uint64
		if e != nil {
			s = e.accessSeq.Load()
		}
		ranked = append(ranked, keySeq{key: k, seq: s})
	}
	sort.Slice(ranked, func(i, j int) bool {
		return ranked[i].seq < ranked[j].seq
	})
	for i := 0; i < evictCount; i++ {
		delete(m.entries, ranked[i].key)
	}
}

type ipTokenBucket struct {
	tokens     float64
	lastRefill time.Time
	lastSeen   time.Time
}

// ipRateLimiter implements a bounded per-IP token bucket controlled by
// AGF_HTTP_RATE_LIMIT_RPS (disabled by default when <= 0).
type ipRateLimiter struct {
	mu        sync.Mutex
	buckets   map[string]*ipTokenBucket
	lastRPS   float64
	lastBurst float64
	maxIPs    int
}

func (l *ipRateLimiter) Allow(remoteAddr string, now time.Time) bool {
	if l == nil {
		return true
	}
	rps, burst := resolveHTTPRateLimitConfig()
	if rps <= 0 {
		return true
	}
	ip := clientIPFromRemoteAddr(remoteAddr)

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.buckets == nil || l.lastRPS != rps || l.lastBurst != burst {
		l.buckets = make(map[string]*ipTokenBucket, 64)
		l.lastRPS = rps
		l.lastBurst = burst
	}
	b, ok := l.buckets[ip]
	if !ok {
		maxIPs := l.maxIPs
		if maxIPs <= 0 {
			maxIPs = defaultMaxRateLimitIPs
		}
		if len(l.buckets) >= maxIPs {
			l.evictOldestLocked(maxIPs)
		}
		b = &ipTokenBucket{
			tokens:     burst,
			lastRefill: now,
			lastSeen:   now,
		}
		l.buckets[ip] = b
	} else {
		if elapsed := now.Sub(b.lastRefill).Seconds(); elapsed > 0 {
			b.tokens += elapsed * rps
			if b.tokens > burst {
				b.tokens = burst
			}
			b.lastRefill = now
		}
		b.lastSeen = now
	}
	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}

func (l *ipRateLimiter) evictOldestLocked(maxIPs int) {
	evictCount := maxIPs / 4
	if evictCount < 1 {
		evictCount = 1
	}
	if evictCount >= len(l.buckets) {
		clear(l.buckets)
		return
	}
	type ipTime struct {
		ip string
		at time.Time
	}
	ranked := make([]ipTime, 0, len(l.buckets))
	for ip, b := range l.buckets {
		ranked = append(ranked, ipTime{ip: ip, at: b.lastSeen})
	}
	sort.Slice(ranked, func(i, j int) bool {
		return ranked[i].at.Before(ranked[j].at)
	})
	for i := 0; i < evictCount; i++ {
		delete(l.buckets, ranked[i].ip)
	}
}

func clientIPFromRemoteAddr(remoteAddr string) string {
	addr := strings.TrimSpace(remoteAddr)
	if addr == "" {
		return "unknown"
	}
	if host, _, err := net.SplitHostPort(addr); err == nil && host != "" {
		return host
	}
	return strings.Trim(addr, "[]")
}
