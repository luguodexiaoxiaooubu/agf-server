package logging

import (
	"context"
	"fmt"
	"log"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"
)

// Build metadata injected via -ldflags:
//
//	-X server/logging.BuildVersion=20261204_1337
//	-X server/logging.BuildCommit=aae8a64
//	-X server/logging.BuildTime=2026-12-04T13:37:00+08:00
var (
	BuildVersion = "dev"
	BuildCommit  = "unknown"
	BuildTime    = ""
)

const (
	defaultIdleReclaimAfter = 45 * time.Second
	defaultIdleReclaimTick  = 30 * time.Second
)

var (
	lastRequestActivityNano atomic.Int64

	// Package-internal hooks for deterministic unit tests.
	readMemStatsFn = runtime.ReadMemStats
	freeOSMemoryFn = debug.FreeOSMemory
)

// VersionSummary returns a clean human-readable build version label, e.g.
// "v20261204_1337 (aae8a64)" or "dev".
func VersionSummary() string {
	ver := strings.TrimSpace(BuildVersion)
	if ver == "" {
		ver = "dev"
	} else if !strings.EqualFold(ver, "dev") && !strings.HasPrefix(ver, "v") && !strings.HasPrefix(ver, "V") {
		ver = "v" + ver
	}

	commit := strings.TrimSpace(BuildCommit)
	if commit == "" || strings.EqualFold(commit, "unknown") {
		return ver
	}
	if len(commit) > 12 {
		commit = commit[:7]
	}
	return fmt.Sprintf("%s (%s)", ver, commit)
}

// RecordRequestActivity records the current timestamp as the latest server
// request activity using a lock-free atomic store.
func RecordRequestActivity() {
	lastRequestActivityNano.Store(time.Now().UnixNano())
}

// LastRequestActivity returns the timestamp of the most recent recorded
// request activity, or the zero time if no activity has been recorded yet.
func LastRequestActivity() time.Time {
	ns := lastRequestActivityNano.Load()
	if ns <= 0 {
		return time.Time{}
	}
	return time.Unix(0, ns)
}

// StartIdleMemoryReclaimer starts a lightweight background goroutine bound to
// ctx that periodically checks whether the server has been idle for at least
// idleAfter and has at least minHeapIdleBytes of unreleased idle heap memory
// (HeapIdle - HeapReleased). When both conditions hold, it calls
// debug.FreeOSMemory() at most once per idle period (until new request
// activity occurs).
func StartIdleMemoryReclaimer(ctx context.Context, idleAfter time.Duration, minHeapIdleBytes uint64) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	if idleAfter <= 0 {
		idleAfter = defaultIdleReclaimAfter
	}

	tickInterval := defaultIdleReclaimTick
	if idleAfter < tickInterval {
		tickInterval = idleAfter / 2
		if tickInterval < 10*time.Millisecond {
			tickInterval = 10 * time.Millisecond
		}
	}

	startTime := time.Now()
	debugLog := strings.TrimSpace(os.Getenv("AGF_DEBUG_MEM_RECLAIM")) == "1"

	go func() {
		ticker := time.NewTicker(tickInterval)
		defer ticker.Stop()

		lastReclaimedActNano := int64(-1)
		var ms runtime.MemStats

		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				actNano := lastRequestActivityNano.Load()
				if actNano == lastReclaimedActNano {
					// Already reclaimed during this idle period; wait for new activity.
					continue
				}

				idleSince := startTime
				if actNano > 0 {
					idleSince = time.Unix(0, actNano)
				}
				if now.Sub(idleSince) < idleAfter {
					continue
				}

				readMemStatsFn(&ms)
				var reclaimable uint64
				if ms.HeapIdle > ms.HeapReleased {
					reclaimable = ms.HeapIdle - ms.HeapReleased
				}
				if reclaimable < minHeapIdleBytes {
					continue
				}

				freeOSMemoryFn()
				lastReclaimedActNano = actNano
				if debugLog {
					log.Printf("[MEM_RECLAIM] idle=%s reclaimable=%dMiB -> FreeOSMemory()",
						now.Sub(idleSince).Round(time.Second), reclaimable>>20)
				}
			}
		}
	}()
}
