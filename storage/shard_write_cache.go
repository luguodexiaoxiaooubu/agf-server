package storage

import (
	"sync"
)

// shard_write_cache.go — 脏分片判定（方案A：只写变化过的玩家分片）。
//
// 语义：分片内容 hash 与本进程上次写盘一致，且文件（含 .db 与 -wal）
// size/mtime 指纹及 SQLite data_version / 文件头 changeCounter 与写盘后记录的一致，
// 才跳过写盘。外部动过文件（人工修复、恢复备份、测试改写或外部 SQLite 连接写盘）时，
// 即使内存内容没变也必须重写，否则会静默跳过外部改动。

type shardWriteMark struct {
	sum             [32]byte
	fp              dbFileFingerprint
	connID          uint64
	dataVersion     int64
	hasHeaderVer    bool
	changeCounter   uint32
	versionValidFor uint32
}

var (
	shardWriteMu    sync.Mutex
	shardWriteMarks = map[string]map[int32]shardWriteMark{}
)

// shardDigestUnchanged 判断某分片摘要与磁盘文件指纹是否一致，一致则跳过写盘。
func shardDigestUnchanged(path string, uid int32, sum [32]byte) bool {
	key := cleanDBPath(path)
	shardWriteMu.Lock()
	mark, ok := shardWriteMarks[key][uid]
	shardWriteMu.Unlock()
	if !ok {
		return false
	}
	if mark.sum != sum {
		return false
	}
	fp, exists := statDBFingerprint(path)
	if !exists || !mark.fp.valid || fp != mark.fp {
		return false
	}
	if mark.connID != 0 {
		unlock := lockDBPathKey(key)
		db, connID, pooled := getExistingPooledSQLiteLocked(path)
		if pooled {
			if connID != mark.connID {
				unlock()
				return false
			}
			dv, err := querySQLiteDataVersion(db)
			unlock()
			if err != nil || dv != mark.dataVersion {
				return false
			}
		} else {
			unlock()
			return false
		}
	} else if mark.hasHeaderVer {
		cc, vvf, hvOK := readSQLiteHeaderVersion(path)
		if !hvOK || cc != mark.changeCounter || vvf != mark.versionValidFor {
			return false
		}
	}
	return true
}

// rememberShardDigest 记下写盘后的内容摘要、文件指纹与 SQLite 版本号。
func rememberShardDigest(path string, uid int32, sum [32]byte) {
	key := cleanDBPath(path)
	mark := shardWriteMark{sum: sum}
	if fp, ok := statDBFingerprint(path); ok {
		mark.fp = fp
	}
	if rc := getRowCacheKey(key); rc != nil {
		mark.connID = rc.connID
		mark.dataVersion = rc.dataVersion
		mark.hasHeaderVer = rc.hasHeaderVer
		mark.changeCounter = rc.changeCounter
		mark.versionValidFor = rc.versionValidFor
		if rc.fingerprint.valid {
			mark.fp = rc.fingerprint
		}
	} else if mark.fp.valid && !mark.fp.walExists {
		if cc, vvf, hvOK := readSQLiteHeaderVersion(path); hvOK {
			mark.hasHeaderVer = true
			mark.changeCounter = cc
			mark.versionValidFor = vvf
		}
	}
	shardWriteMu.Lock()
	defer shardWriteMu.Unlock()
	if shardWriteMarks[key] == nil {
		shardWriteMarks[key] = map[int32]shardWriteMark{}
	}
	shardWriteMarks[key][uid] = mark
}

// forgetShardPayload 清掉某分片的判定记录与行级写缓存（删除分片时用）。
func forgetShardPayload(path string, uid int32) {
	key := cleanDBPath(path)
	shardWriteMu.Lock()
	if m := shardWriteMarks[key]; m != nil {
		delete(m, uid)
		if len(m) == 0 {
			delete(shardWriteMarks, key)
		}
	}
	shardWriteMu.Unlock()
	forgetRowCacheKey(key)
}

// ForgetShardWriteCacheForTest 清空脏分片判定缓存与行级差异缓存（测试/运维切库时用）。
func ForgetShardWriteCacheForTest() {
	shardWriteMu.Lock()
	shardWriteMarks = map[string]map[int32]shardWriteMark{}
	shardWriteMu.Unlock()
	forgetAllRowCache()
}
