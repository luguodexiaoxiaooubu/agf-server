package network

import (
	"log"
	"math"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultSlowTCPPacketMS  = 500
	maxTrackedCmdIDsPerSide = 1024
	overflowCmdBucketID     = int32(-1)
)

// Fixed millisecond histogram bucket upper bounds for lock-free P95 approximation.
var latencyBucketBoundsMS = [...]int64{1, 2, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000}

const numLatencyBuckets = len(latencyBucketBoundsMS) + 1

type cmdMetricCounter struct {
	count   atomic.Uint64
	errors  atomic.Uint64
	slow    atomic.Uint64
	totalNS atomic.Int64
	maxNS   atomic.Int64
	buckets [numLatencyBuckets]atomic.Uint64
}

func (c *cmdMetricCounter) record(dur time.Duration, isErr, isSlow bool) {
	if dur < 0 {
		dur = 0
	}
	ns := dur.Nanoseconds()
	c.count.Add(1)
	if isErr {
		c.errors.Add(1)
	}
	if isSlow {
		c.slow.Add(1)
	}
	c.totalNS.Add(ns)
	for {
		prev := c.maxNS.Load()
		if ns <= prev || c.maxNS.CompareAndSwap(prev, ns) {
			break
		}
	}
	c.buckets[latencyBucketIndex(dur)].Add(1)
}

func latencyBucketIndex(dur time.Duration) int {
	if dur <= 0 {
		return 0
	}
	for i, bound := range latencyBucketBoundsMS {
		if dur <= time.Duration(bound)*time.Millisecond {
			return i
		}
	}
	return numLatencyBuckets - 1
}

func (c *cmdMetricCounter) snapshot(transport string, cmdID int32) CmdMetricSnapshot {
	cnt := c.count.Load()
	errs := c.errors.Load()
	slow := c.slow.Load()
	totalNS := c.totalNS.Load()
	maxNS := c.maxNS.Load()

	totalMS := round2(float64(totalNS) / float64(time.Millisecond))
	maxMS := round2(float64(maxNS) / float64(time.Millisecond))
	avgMS := 0.0
	if cnt > 0 {
		avgMS = round2(float64(totalNS) / float64(cnt) / float64(time.Millisecond))
	}

	var bucketCounts [numLatencyBuckets]uint64
	var bucketSum uint64
	for i := range bucketCounts {
		v := c.buckets[i].Load()
		bucketCounts[i] = v
		bucketSum += v
	}
	p95MS := estimateP95MS(bucketCounts, bucketSum, maxMS)

	return CmdMetricSnapshot{
		Transport: transport,
		CmdID:     cmdID,
		Count:     cnt,
		Errors:    errs,
		SlowCount: slow,
		TotalMS:   totalMS,
		AvgMS:     avgMS,
		MaxMS:     maxMS,
		P95MS:     p95MS,
	}
}

func estimateP95MS(buckets [numLatencyBuckets]uint64, total uint64, maxMS float64) float64 {
	if total == 0 {
		return 0
	}
	target := uint64(math.Ceil(float64(total) * 0.95))
	if target < 1 {
		target = 1
	}
	var cumulative uint64
	for i, v := range buckets {
		cumulative += v
		if cumulative >= target {
			if i < len(latencyBucketBoundsMS) {
				bound := float64(latencyBucketBoundsMS[i])
				if maxMS < bound {
					return maxMS
				}
				return bound
			}
			return maxMS
		}
	}
	return maxMS
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// CmdMetricSnapshot describes aggregated call latency and error statistics for one (transport, cmdId).
type CmdMetricSnapshot struct {
	Transport string  `json:"transport"`
	CmdID     int32   `json:"cmdId"`
	Count     uint64  `json:"count"`
	Errors    uint64  `json:"errors"`
	SlowCount uint64  `json:"slowCount"`
	TotalMS   float64 `json:"totalMs"`
	AvgMS     float64 `json:"avgMs"`
	MaxMS     float64 `json:"maxMs"`
	P95MS     float64 `json:"p95Ms"`
}

// RuntimeMetricsSnapshot is a point-in-time read-only view of gateway traffic and latency metrics.
type RuntimeMetricsSnapshot struct {
	CapturedAt       time.Time           `json:"capturedAt"`
	HTTPTotal        uint64              `json:"httpTotal"`
	HTTPErrors       uint64              `json:"httpErrors"`
	HTTPSlow         uint64              `json:"httpSlow"`
	HTTPRateLimited  uint64              `json:"httpRateLimited"`
	TCPTotal         uint64              `json:"tcpTotal"`
	TCPErrors        uint64              `json:"tcpErrors"`
	TCPSlow          uint64              `json:"tcpSlow"`
	TCPActiveConns   int64               `json:"tcpActiveConns"`
	TCPRejectedConns uint64              `json:"tcpRejectedConns"`
	TCPIdleTimeouts  uint64              `json:"tcpIdleTimeouts"`
	SlowHTTPThreshMS int64               `json:"slowHttpThresholdMs"`
	SlowTCPThreshMS  int64               `json:"slowTcpThresholdMs"`
	TopByLatency     []CmdMetricSnapshot `json:"topByLatency"`
	TopByCount       []CmdMetricSnapshot `json:"topByCount"`
	Commands         []CmdMetricSnapshot `json:"commands"`
}

// RuntimeMetrics collects lightweight, lock-free per-CmdID HTTP & TCP metrics.
type RuntimeMetrics struct {
	httpTotal        atomic.Uint64
	httpErrors       atomic.Uint64
	httpSlow         atomic.Uint64
	httpRateLimited  atomic.Uint64
	tcpTotal         atomic.Uint64
	tcpErrors        atomic.Uint64
	tcpSlow          atomic.Uint64
	tcpActiveConns   atomic.Int64
	tcpRejectedConns atomic.Uint64
	tcpIdleTimeouts  atomic.Uint64

	httpCmdCount atomic.Int32
	httpCmds     sync.Map // int32 -> *cmdMetricCounter
	tcpCmdCount  atomic.Int32
	tcpCmds      sync.Map // int32 -> *cmdMetricCounter
}

var defaultRuntimeMetrics = NewRuntimeMetrics()

// NewRuntimeMetrics creates an isolated metrics collector.
func NewRuntimeMetrics() *RuntimeMetrics {
	return &RuntimeMetrics{}
}

// DefaultRuntimeMetrics returns the process-wide default network metrics collector.
func DefaultRuntimeMetrics() *RuntimeMetrics {
	return defaultRuntimeMetrics
}

// MetricsSnapshot returns a snapshot from the process-wide default network metrics collector.
func MetricsSnapshot() RuntimeMetricsSnapshot {
	return defaultRuntimeMetrics.Snapshot()
}

func getOrCreateCmdCounter(m *sync.Map, count *atomic.Int32, cmdID int32) *cmdMetricCounter {
	if v, ok := m.Load(cmdID); ok {
		return v.(*cmdMetricCounter)
	}
	if count.Load() >= maxTrackedCmdIDsPerSide {
		cmdID = overflowCmdBucketID
		if v, ok := m.Load(cmdID); ok {
			return v.(*cmdMetricCounter)
		}
	}
	fresh := &cmdMetricCounter{}
	actual, loaded := m.LoadOrStore(cmdID, fresh)
	if !loaded {
		count.Add(1)
	}
	return actual.(*cmdMetricCounter)
}

func (m *RuntimeMetrics) RecordHTTP(cmdID int32, dur time.Duration, isErr, isSlow bool) {
	if m == nil {
		return
	}
	m.httpTotal.Add(1)
	if isErr {
		m.httpErrors.Add(1)
	}
	if isSlow {
		m.httpSlow.Add(1)
	}
	getOrCreateCmdCounter(&m.httpCmds, &m.httpCmdCount, cmdID).record(dur, isErr, isSlow)
}

func (m *RuntimeMetrics) RecordHTTPRateLimited() {
	if m == nil {
		return
	}
	m.httpRateLimited.Add(1)
}

func (m *RuntimeMetrics) RecordTCP(cmdID int32, dur time.Duration, isErr, isSlow bool) {
	if m == nil {
		return
	}
	m.tcpTotal.Add(1)
	if isErr {
		m.tcpErrors.Add(1)
	}
	if isSlow {
		m.tcpSlow.Add(1)
	}
	getOrCreateCmdCounter(&m.tcpCmds, &m.tcpCmdCount, cmdID).record(dur, isErr, isSlow)
}

func (m *RuntimeMetrics) IncTCPConn() {
	if m == nil {
		return
	}
	m.tcpActiveConns.Add(1)
}

func (m *RuntimeMetrics) DecTCPConn() {
	if m == nil {
		return
	}
	if m.tcpActiveConns.Add(-1) < 0 {
		m.tcpActiveConns.Store(0)
	}
}

func (m *RuntimeMetrics) RecordTCPRejected() {
	if m == nil {
		return
	}
	m.tcpRejectedConns.Add(1)
}

func (m *RuntimeMetrics) RecordTCPIdleTimeout() {
	if m == nil {
		return
	}
	m.tcpIdleTimeouts.Add(1)
}

// Reset clears all counters and command histograms (intended for tests).
func (m *RuntimeMetrics) Reset() {
	if m == nil {
		return
	}
	m.httpTotal.Store(0)
	m.httpErrors.Store(0)
	m.httpSlow.Store(0)
	m.httpRateLimited.Store(0)
	m.tcpTotal.Store(0)
	m.tcpErrors.Store(0)
	m.tcpSlow.Store(0)
	m.tcpActiveConns.Store(0)
	m.tcpRejectedConns.Store(0)
	m.tcpIdleTimeouts.Store(0)
	m.httpCmds.Range(func(k, _ any) bool {
		m.httpCmds.Delete(k)
		return true
	})
	m.httpCmdCount.Store(0)
	m.tcpCmds.Range(func(k, _ any) bool {
		m.tcpCmds.Delete(k)
		return true
	})
	m.tcpCmdCount.Store(0)
}

// Snapshot builds a sorted, self-contained copy of current runtime metrics.
func (m *RuntimeMetrics) Snapshot() RuntimeMetricsSnapshot {
	snap := RuntimeMetricsSnapshot{
		CapturedAt:       time.Now().UTC(),
		SlowHTTPThreshMS: slowHTTPRequestThreshold().Milliseconds(),
		SlowTCPThreshMS:  slowTCPPacketThreshold().Milliseconds(),
		TopByLatency:     make([]CmdMetricSnapshot, 0),
		TopByCount:       make([]CmdMetricSnapshot, 0),
		Commands:         make([]CmdMetricSnapshot, 0),
	}
	if m == nil {
		return snap
	}
	snap.HTTPTotal = m.httpTotal.Load()
	snap.HTTPErrors = m.httpErrors.Load()
	snap.HTTPSlow = m.httpSlow.Load()
	snap.HTTPRateLimited = m.httpRateLimited.Load()
	snap.TCPTotal = m.tcpTotal.Load()
	snap.TCPErrors = m.tcpErrors.Load()
	snap.TCPSlow = m.tcpSlow.Load()
	snap.TCPActiveConns = m.tcpActiveConns.Load()
	snap.TCPRejectedConns = m.tcpRejectedConns.Load()
	snap.TCPIdleTimeouts = m.tcpIdleTimeouts.Load()

	var cmds []CmdMetricSnapshot
	m.httpCmds.Range(func(k, v any) bool {
		cmdID, ok := k.(int32)
		counter, ok2 := v.(*cmdMetricCounter)
		if ok && ok2 {
			cmds = append(cmds, counter.snapshot("http", cmdID))
		}
		return true
	})
	m.tcpCmds.Range(func(k, v any) bool {
		cmdID, ok := k.(int32)
		counter, ok2 := v.(*cmdMetricCounter)
		if ok && ok2 {
			cmds = append(cmds, counter.snapshot("tcp", cmdID))
		}
		return true
	})

	if len(cmds) == 0 {
		return snap
	}

	sort.Slice(cmds, func(i, j int) bool {
		if cmds[i].Count != cmds[j].Count {
			return cmds[i].Count > cmds[j].Count
		}
		if cmds[i].Transport != cmds[j].Transport {
			return cmds[i].Transport < cmds[j].Transport
		}
		return cmds[i].CmdID < cmds[j].CmdID
	})
	snap.Commands = cmds

	const topN = 10
	nCount := len(cmds)
	if nCount > topN {
		nCount = topN
	}
	snap.TopByCount = append(snap.TopByCount, cmds[:nCount]...)

	byLat := make([]CmdMetricSnapshot, len(cmds))
	copy(byLat, cmds)
	sort.Slice(byLat, func(i, j int) bool {
		if byLat[i].P95MS != byLat[j].P95MS {
			return byLat[i].P95MS > byLat[j].P95MS
		}
		if byLat[i].MaxMS != byLat[j].MaxMS {
			return byLat[i].MaxMS > byLat[j].MaxMS
		}
		if byLat[i].Count != byLat[j].Count {
			return byLat[i].Count > byLat[j].Count
		}
		return byLat[i].CmdID < byLat[j].CmdID
	})
	nLat := len(byLat)
	if nLat > topN {
		nLat = topN
	}
	snap.TopByLatency = append(snap.TopByLatency, byLat[:nLat]...)

	return snap
}

func slowTCPPacketThreshold() time.Duration {
	return time.Duration(slowTCPMSEnvCache.get()) * time.Millisecond
}

func logSlowTCPPacket(cmdID, uid int32, dur time.Duration, errMsg string) bool {
	threshold := slowTCPPacketThreshold()
	if threshold <= 0 || dur < threshold {
		return false
	}
	log.Printf("[SLOW_TCP] cmd_id=%d uid=%d duration_ms=%d err=%q",
		cmdID, uid, dur.Milliseconds(), errMsg)
	return true
}
