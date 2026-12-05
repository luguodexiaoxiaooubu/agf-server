package storage

import (
	"sync/atomic"
	"time"
)

// PersistenceStats reports read-only runtime metrics for SQLite persistence.
type PersistenceStats struct {
	TotalFlushes      int64   `json:"total_flushes"`
	DeltaFlushes      int64   `json:"delta_flushes"`
	FullFlushes       int64   `json:"full_flushes"`
	ZeroDeltaSkips    int64   `json:"zero_delta_skips"`
	ShardCacheSkips   int64   `json:"shard_cache_skips"`
	LastFlushMs       float64 `json:"last_flush_ms"`
	TotalWrittenRows  int64   `json:"total_written_rows"`
	TotalDeletedRows  int64   `json:"total_deleted_rows"`
	TotalSkippedRows  int64   `json:"total_skipped_rows"`
	OpenShardConns    int     `json:"open_shard_conns"`
	LastFlushUnixNano int64   `json:"last_flush_unix_nano"`
}

type persistenceMetrics struct {
	totalFlushes      atomic.Int64
	deltaFlushes      atomic.Int64
	fullFlushes       atomic.Int64
	zeroDeltaSkips    atomic.Int64
	shardCacheSkips   atomic.Int64
	lastFlushNs       atomic.Int64
	totalWrittenRows  atomic.Int64
	totalDeletedRows  atomic.Int64
	totalSkippedRows  atomic.Int64
	lastFlushUnixNano atomic.Int64
}

var storePersistenceMetrics persistenceMetrics

func recordFlushMetrics(deltaMode, zeroSkip bool, writtenRows, deletedRows, skippedRows int, elapsed time.Duration) {
	storePersistenceMetrics.totalFlushes.Add(1)
	if zeroSkip {
		storePersistenceMetrics.zeroDeltaSkips.Add(1)
	} else if deltaMode {
		storePersistenceMetrics.deltaFlushes.Add(1)
	} else {
		storePersistenceMetrics.fullFlushes.Add(1)
	}
	if writtenRows > 0 {
		storePersistenceMetrics.totalWrittenRows.Add(int64(writtenRows))
	}
	if deletedRows > 0 {
		storePersistenceMetrics.totalDeletedRows.Add(int64(deletedRows))
	}
	if skippedRows > 0 {
		storePersistenceMetrics.totalSkippedRows.Add(int64(skippedRows))
	}
	storePersistenceMetrics.lastFlushNs.Store(elapsed.Nanoseconds())
	storePersistenceMetrics.lastFlushUnixNano.Store(time.Now().UnixNano())
}

func recordShardCacheSkipMetrics(skippedRows int) {
	storePersistenceMetrics.shardCacheSkips.Add(1)
	if skippedRows > 0 {
		storePersistenceMetrics.totalSkippedRows.Add(int64(skippedRows))
	}
}

// GetPersistenceStats returns a point-in-time read-only snapshot of SQLite persistence metrics.
func GetPersistenceStats() PersistenceStats {
	return PersistenceStats{
		TotalFlushes:      storePersistenceMetrics.totalFlushes.Load(),
		DeltaFlushes:      storePersistenceMetrics.deltaFlushes.Load(),
		FullFlushes:       storePersistenceMetrics.fullFlushes.Load(),
		ZeroDeltaSkips:    storePersistenceMetrics.zeroDeltaSkips.Load(),
		ShardCacheSkips:   storePersistenceMetrics.shardCacheSkips.Load(),
		LastFlushMs:       float64(storePersistenceMetrics.lastFlushNs.Load()) / float64(time.Millisecond),
		TotalWrittenRows:  storePersistenceMetrics.totalWrittenRows.Load(),
		TotalDeletedRows:  storePersistenceMetrics.totalDeletedRows.Load(),
		TotalSkippedRows:  storePersistenceMetrics.totalSkippedRows.Load(),
		OpenShardConns:    sqlitePoolCount(),
		LastFlushUnixNano: storePersistenceMetrics.lastFlushUnixNano.Load(),
	}
}

// ResetPersistenceStatsForTest resets process-wide persistence metrics (test only).
func ResetPersistenceStatsForTest() {
	storePersistenceMetrics.totalFlushes.Store(0)
	storePersistenceMetrics.deltaFlushes.Store(0)
	storePersistenceMetrics.fullFlushes.Store(0)
	storePersistenceMetrics.zeroDeltaSkips.Store(0)
	storePersistenceMetrics.shardCacheSkips.Store(0)
	storePersistenceMetrics.lastFlushNs.Store(0)
	storePersistenceMetrics.totalWrittenRows.Store(0)
	storePersistenceMetrics.totalDeletedRows.Store(0)
	storePersistenceMetrics.totalSkippedRows.Store(0)
	storePersistenceMetrics.lastFlushUnixNano.Store(0)
}
