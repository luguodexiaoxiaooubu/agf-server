package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	defaultGMBackupKeepCount = 10
	defaultGMBackupMaxAge    = 7 * 24 * time.Hour
	gmBackupDirPrefix        = "agf-backup-"
)

// GMBackupOptions 控制热备份的滚动清理策略。
// MaxKeep <= 0 表示使用默认保留份数（10）；MaxAge <= 0 表示使用默认保留天数（7 天）。
// 若要显式关闭某一项限制，可传 DisableKeepLimit / DisableAgeLimit（负值）。
type GMBackupOptions struct {
	MaxKeep int
	MaxAge  time.Duration
}

// GMBackup exports one point-in-time snapshot of the complete in-memory global
// store and every player shard into a unique directory below root using SQLite
// native VACUUM INTO, and applies default rolling retention (10 copies / 7 days).
// It never rewrites the live snapshot path or touches server/data/.
func (s *Store) GMBackup(root string) (string, error) {
	return s.GMBackupWithOptions(root, GMBackupOptions{
		MaxKeep: defaultGMBackupKeepCount,
		MaxAge:  defaultGMBackupMaxAge,
	})
}

// GMBackupWithOptions 使用 SQLite 原生 VACUUM INTO 导出一致性热备份，并对传入专用
// backupDir（root）内由本函数生成的 agf-backup-* 目录执行保留最近 N 份与 7 天滚动清理。
func (s *Store) GMBackupWithOptions(root string, opts GMBackupOptions) (string, error) {
	if s == nil {
		return "", fmt.Errorf("store is nil")
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return "", fmt.Errorf("backup directory is empty")
	}
	if opts.MaxKeep == 0 {
		opts.MaxKeep = defaultGMBackupKeepCount
	}
	if opts.MaxAge == 0 {
		opts.MaxAge = defaultGMBackupMaxAge
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve backup directory: %w", err)
	}
	if err := os.MkdirAll(absoluteRoot, 0700); err != nil {
		return "", fmt.Errorf("create backup directory: %w", err)
	}

	pattern := gmBackupDirPrefix + time.Now().UTC().Format("20060102-150405") + "-*"
	backupDir, err := os.MkdirTemp(absoluteRoot, pattern)
	if err != nil {
		return "", fmt.Errorf("create unique backup directory: %w", err)
	}
	if err := os.Chmod(backupDir, 0700); err != nil {
		_ = os.RemoveAll(backupDir)
		return "", fmt.Errorf("secure backup directory: %w", err)
	}

	if err := s.exportHotBackupVacuum(backupDir); err != nil {
		_ = os.RemoveAll(backupDir)
		return "", err
	}

	absoluteBackup, err := filepath.Abs(backupDir)
	if err != nil {
		_ = os.RemoveAll(backupDir)
		return "", fmt.Errorf("resolve backup result: %w", err)
	}
	_ = pruneGMBackups(absoluteRoot, absoluteBackup, opts.MaxKeep, opts.MaxAge, time.Now())
	return absoluteBackup, nil
}

func (s *Store) exportHotBackupVacuum(backupDir string) error {
	livePath := snapshotFile()
	liveDB := dbPathFor(livePath)
	liveShardDir := shardDirForSnapshot(livePath)
	dstDB := filepath.Join(backupDir, "agf_save.db")
	dstShardDir := filepath.Join(backupDir, "agf_save.shards")
	if err := os.MkdirAll(dstShardDir, 0700); err != nil {
		return fmt.Errorf("create backup shard dir: %w", err)
	}

	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	_, liveErr := os.Stat(liveDB)
	liveExists := liveErr == nil

	s.mu.RLock()
	useIncremental := liveExists && !s.allShardsDirty
	if useIncremental {
		var (
			globalEnc   *encodedDBSnapshot
			dirtyShards = make(map[int32]*encodedDBSnapshot, len(s.dirtyUIDs))
			buildErr    error
		)
		if s.globalDirty {
			globalEnc, buildErr = s.buildGlobalOnlyEncodedRLocked()
		}
		if buildErr == nil && len(s.dirtyUIDs) > 0 {
			for uid := range s.dirtyUIDs {
				var shardEnc *encodedDBSnapshot
				var hasData bool
				shardEnc, hasData, buildErr = s.buildPlayerShardEncodedRLocked(uid)
				if buildErr != nil {
					break
				}
				if hasData {
					dirtyShards[uid] = shardEnc
				} else {
					dirtyShards[uid] = nil
				}
			}
		}
		s.mu.RUnlock()
		if buildErr != nil {
			return fmt.Errorf("build backup snapshot: %w", buildErr)
		}

		if globalEnc != nil {
			stageGlobal := filepath.Join(backupDir, ".stage_global.db")
			if err := saveEncodedDB(stageGlobal, globalEnc); err != nil {
				_ = removeStaleShardBundle(stageGlobal)
				return fmt.Errorf("stage global backup: %w", err)
			}
			err := vacuumSQLiteInto(stageGlobal, dstDB)
			_ = removeStaleShardBundle(stageGlobal)
			if err != nil {
				return fmt.Errorf("vacuum global backup: %w", err)
			}
		} else {
			if err := vacuumSQLiteInto(liveDB, dstDB); err != nil {
				return fmt.Errorf("vacuum live global backup: %w", err)
			}
		}

		// Clean shards already persisted on disk: VACUUM INTO directly from live shards.
		if entries, err := os.ReadDir(liveShardDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				uid, ok := uidFromShardFileName(e.Name())
				if !ok {
					continue
				}
				if _, isDirty := dirtyShards[uid]; isDirty {
					continue
				}
				srcShard := filepath.Join(liveShardDir, e.Name())
				dstShard := filepath.Join(dstShardDir, e.Name())
				if err := vacuumSQLiteInto(srcShard, dstShard); err != nil {
					return fmt.Errorf("vacuum live shard %d: %w", uid, err)
				}
			}
		}

		// Dirty shards in memory not yet flushed: stage + VACUUM INTO without writing live DB.
		for uid, shardEnc := range dirtyShards {
			if shardEnc == nil || len(shardEnc.docs) == 0 {
				continue
			}
			stageShard := filepath.Join(backupDir, fmt.Sprintf(".stage_%d.db", uid))
			if err := saveEncodedDB(stageShard, shardEnc); err != nil {
				_ = removeStaleShardBundle(stageShard)
				return fmt.Errorf("stage dirty shard %d: %w", uid, err)
			}
			dstShard := filepath.Join(dstShardDir, shardFileNameForUID(uid))
			err := vacuumSQLiteInto(stageShard, dstShard)
			_ = removeStaleShardBundle(stageShard)
			if err != nil {
				return fmt.Errorf("vacuum dirty shard %d: %w", uid, err)
			}
		}
		return nil
	}

	// Full snapshot fallback (live DB missing on disk or allShardsDirty=true).
	globalEnc, shardEncs, uids, snapshotErr := s.buildAllEncodedRLocked()
	s.mu.RUnlock()
	if snapshotErr != nil {
		return fmt.Errorf("build backup snapshot: %w", snapshotErr)
	}

	stageDir := filepath.Join(backupDir, ".stage")
	if err := os.MkdirAll(stageDir, 0700); err != nil {
		return fmt.Errorf("create staging dir: %w", err)
	}
	defer os.RemoveAll(stageDir)

	stageSnapPath := filepath.Join(stageDir, "agf_save.json")
	if err := saveAllEncodedSharded(stageSnapPath, globalEnc, shardEncs, uids); err != nil {
		return fmt.Errorf("write backup staging snapshot: %w", err)
	}
	if err := vacuumSQLiteInto(dbPathFor(stageSnapPath), dstDB); err != nil {
		return fmt.Errorf("vacuum backup global db: %w", err)
	}
	stageShardDir := shardDirForSnapshot(stageSnapPath)
	if entries, err := os.ReadDir(stageShardDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if _, ok := uidFromShardFileName(e.Name()); !ok {
				continue
			}
			if err := vacuumSQLiteInto(filepath.Join(stageShardDir, e.Name()), filepath.Join(dstShardDir, e.Name())); err != nil {
				return fmt.Errorf("vacuum backup shard %s: %w", e.Name(), err)
			}
		}
	}
	return nil
}

type backupDirCandidate struct {
	path    string
	name    string
	modTime time.Time
}

// pruneGMBackups 仅清理 absoluteRoot 内以 agf-backup- 开头的自生成备份目录（绝不碰 server/data/）。
func pruneGMBackups(absoluteRoot, keepCurrent string, maxKeep int, maxAge time.Duration, now time.Time) error {
	if maxKeep < 0 && maxAge < 0 {
		return nil
	}
	entries, err := os.ReadDir(absoluteRoot)
	if err != nil {
		return err
	}
	cleanCurrent := filepath.Clean(keepCurrent)
	var candidates []backupDirCandidate
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), gmBackupDirPrefix) {
			continue
		}
		candidate := filepath.Join(absoluteRoot, e.Name())
		if filepath.Dir(candidate) != absoluteRoot {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		candidates = append(candidates, backupDirCandidate{
			path:    candidate,
			name:    e.Name(),
			modTime: info.ModTime(),
		})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if !candidates[i].modTime.Equal(candidates[j].modTime) {
			return candidates[i].modTime.After(candidates[j].modTime)
		}
		return candidates[i].name > candidates[j].name
	})

	for idx, c := range candidates {
		if filepath.Clean(c.path) == cleanCurrent {
			continue
		}
		tooMany := maxKeep > 0 && idx >= maxKeep
		tooOld := maxAge > 0 && now.Sub(c.modTime) > maxAge
		if tooMany || tooOld {
			_ = os.RemoveAll(c.path)
		}
	}
	return nil
}
