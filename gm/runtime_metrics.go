package gm

import (
	"math"
	"net/http"
	goruntime "runtime"
	"runtime/debug"
	"time"

	"server/logging"
)

// RuntimeCmdStat summarizes traffic, error, and latency statistics for one protocol command.
type RuntimeCmdStat struct {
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

// RuntimeNetworkStats holds gateway throughput, slow packet, and connection counters.
type RuntimeNetworkStats struct {
	HTTPTotal        uint64           `json:"httpTotal"`
	HTTPErrors       uint64           `json:"httpErrors"`
	HTTPSlow         uint64           `json:"httpSlow"`
	HTTPRateLimited  uint64           `json:"httpRateLimited"`
	TCPTotal         uint64           `json:"tcpTotal"`
	TCPErrors        uint64           `json:"tcpErrors"`
	TCPSlow          uint64           `json:"tcpSlow"`
	TCPActiveConns   int64            `json:"tcpActiveConns"`
	TCPRejectedConns uint64           `json:"tcpRejectedConns"`
	TCPIdleTimeouts  uint64           `json:"tcpIdleTimeouts"`
	SlowHTTPThreshMS int64            `json:"slowHttpThresholdMs"`
	SlowTCPThreshMS  int64            `json:"slowTcpThresholdMs"`
	TopByLatency     []RuntimeCmdStat `json:"topByLatency"`
	TopByCount       []RuntimeCmdStat `json:"topByCount"`
}

// RuntimeMemoryStats captures Go heap, GC, and GOMEMLIMIT telemetry.
type RuntimeMemoryStats struct {
	HeapAllocBytes    uint64 `json:"heapAllocBytes"`
	HeapInuseBytes    uint64 `json:"heapInuseBytes"`
	HeapIdleBytes     uint64 `json:"heapIdleBytes"`
	HeapReleasedBytes uint64 `json:"heapReleasedBytes"`
	SysBytes          uint64 `json:"sysBytes"`
	StackInuseBytes   uint64 `json:"stackInuseBytes"`
	NumGC             uint32 `json:"numGC"`
	LastGCPauseNS     uint64 `json:"lastGCPauseNs"`
	TotalGCPauseNS    uint64 `json:"totalGCPauseNs"`
	GoMemLimitBytes   int64  `json:"goMemLimitBytes"`
}

// RuntimeStatsSnapshot is returned by GET /api/runtime/metrics and optionally produced by Options.RuntimeStats.
// Extra provides an extensible slot for optional subsystem telemetry (e.g. "storage", "config")
// without tightly coupling package gm to those packages.
type RuntimeStatsSnapshot struct {
	CapturedAt     string              `json:"capturedAt"`
	UptimeSeconds  int64               `json:"uptimeSeconds"`
	VersionSummary string              `json:"versionSummary"`
	GoVersion      string              `json:"goVersion"`
	GOOS           string              `json:"goos"`
	GOARCH         string              `json:"goarch"`
	NumCPU         int                 `json:"numCPU"`
	NumGoroutine   int                 `json:"numGoroutine"`
	PlayerCount    int                 `json:"playerCount"`
	OnlineCount    int                 `json:"onlineCount"`
	ActiveBattles  int                 `json:"activeBattles"`
	Memory         RuntimeMemoryStats  `json:"memory"`
	Network        RuntimeNetworkStats `json:"network"`
	Extra          map[string]any      `json:"extra,omitempty"`
}

// CollectDefaultMemoryStats samples current Go runtime MemStats and active GOMEMLIMIT.
func CollectDefaultMemoryStats() RuntimeMemoryStats {
	var ms goruntime.MemStats
	goruntime.ReadMemStats(&ms)
	var lastPause uint64
	if ms.NumGC > 0 {
		lastPause = ms.PauseNs[(ms.NumGC+255)%256]
	}
	memLimit := debug.SetMemoryLimit(-1)
	if memLimit == math.MaxInt64 || memLimit < 0 {
		memLimit = 0
	}
	return RuntimeMemoryStats{
		HeapAllocBytes:    ms.HeapAlloc,
		HeapInuseBytes:    ms.HeapInuse,
		HeapIdleBytes:     ms.HeapIdle,
		HeapReleasedBytes: ms.HeapReleased,
		SysBytes:          ms.Sys,
		StackInuseBytes:   ms.StackInuse,
		NumGC:             ms.NumGC,
		LastGCPauseNS:     lastPause,
		TotalGCPauseNS:    ms.PauseTotalNs,
		GoMemLimitBytes:   memLimit,
	}
}

func (s *Server) registerRuntimeMetrics(mux *http.ServeMux) {
	mux.HandleFunc("/api/runtime/metrics", s.handleRuntimeMetrics)
}

func callRuntimeStats(fn func() RuntimeStatsSnapshot) (snap RuntimeStatsSnapshot, ok bool) {
	if fn == nil {
		return RuntimeStatsSnapshot{}, false
	}
	defer func() {
		if recover() != nil {
			snap = RuntimeStatsSnapshot{}
			ok = false
		}
	}()
	return fn(), true
}

func (s *Server) handleRuntimeMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}

	now := time.Now().UTC()
	var uptimeSeconds int64
	if s != nil && s.ops != nil && !s.ops.startedAt.IsZero() {
		uptimeSeconds = int64(now.Sub(s.ops.startedAt.UTC()).Seconds())
		if uptimeSeconds < 0 {
			uptimeSeconds = 0
		}
	}

	var snap RuntimeStatsSnapshot
	if s != nil && s.options.RuntimeStats != nil {
		if provided, ok := callRuntimeStats(s.options.RuntimeStats); ok {
			snap = provided
		}
	}

	if snap.CapturedAt == "" {
		snap.CapturedAt = now.Format(time.RFC3339)
	}
	if snap.UptimeSeconds <= 0 {
		snap.UptimeSeconds = uptimeSeconds
	}
	if snap.VersionSummary == "" {
		snap.VersionSummary = logging.VersionSummary()
	}
	if snap.GoVersion == "" {
		snap.GoVersion = goruntime.Version()
	}
	if snap.GOOS == "" {
		snap.GOOS = goruntime.GOOS
	}
	if snap.GOARCH == "" {
		snap.GOARCH = goruntime.GOARCH
	}
	if snap.NumCPU <= 0 {
		snap.NumCPU = goruntime.NumCPU()
	}
	if snap.NumGoroutine <= 0 {
		snap.NumGoroutine = goruntime.NumGoroutine()
	}
	if snap.PlayerCount == 0 && s != nil && s.store != nil {
		snap.PlayerCount = s.store.PlayerCount()
	}
	if snap.OnlineCount == 0 && s != nil {
		snap.OnlineCount = callCount(s.options.OnlineCount)
	}
	if snap.ActiveBattles == 0 && s != nil {
		snap.ActiveBattles = callCount(s.options.ActiveBattleCount)
	}
	if snap.Memory.HeapAllocBytes == 0 && snap.Memory.SysBytes == 0 {
		snap.Memory = CollectDefaultMemoryStats()
	}
	if snap.Network.TopByLatency == nil {
		snap.Network.TopByLatency = make([]RuntimeCmdStat, 0)
	}
	if snap.Network.TopByCount == nil {
		snap.Network.TopByCount = make([]RuntimeCmdStat, 0)
	}

	writeJSON(w, http.StatusOK, snap)
}
