package config

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const maxConfigLoadWorkers = 8

// runConfigLoadTasks uses a bounded worker pool to execute independent config load tasks concurrently.
// It returns the first non-nil error in task declaration order.
func runConfigLoadTasks(tasks []func() error) error {
	if len(tasks) == 0 {
		return nil
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 2 {
		workers = 2
	}
	maxWorkers := maxConfigLoadWorkers
	if runtime.GOOS == "android" {
		// Limit concurrent large JSON table decodes on mobile to avoid
		// 8x transient heap spikes during startup.
		maxWorkers = 2
	}
	if workers > maxWorkers {
		workers = maxWorkers
	}
	if workers > len(tasks) {
		workers = len(tasks)
	}
	errs := make([]error, len(tasks))
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				idx := int(next.Add(1) - 1)
				if idx >= len(tasks) {
					return
				}
				errs[idx] = tasks[idx]()
			}
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// loadOptionalJSONMap loads a JSON map when present; missing files leave target untouched,
// while read/parse errors are propagated rather than silently swallowed.
func loadOptionalJSONMap[T any](path string, target *map[int32]*T) error {
	err := loadJSONMap(path, target)
	if err != nil && os.IsNotExist(err) {
		return nil
	}
	return err
}

// loadEnemyShards 把分片的 EnemyData_Xls / _1 / _2 / _3 / _4 合并进同一个 map。
//
// 为什么必须合并：客户端 EnemyData 是分片表，30000+ 行拆在 5 个文件里。
// server/data/config 早先只放了主表，导致 _1.._4 中的敌人在服务端"不存在"。
// 后果不是"数值错误"而是**连锁空指针**：
//
//	EnemywaveData 22010102.enemyWaveInfo[0] = 20201041（只在 _1 分片）
//	→ GetEnemy 失败 → InitWave 把 showid 回退成 20201041
//	→ 客户端 ShowenemyData_Xls 只有 20200041，GetExcelData 返回 nil
//	→ MapRoleControl 敌方分支 _xls 索引 nil → 敌方不渲染 / 6014 回调中断
//	→ 同一失败还让 BuildEnemySkills 返回 nil，敌方技能槽全空。
//
// 分片缺失按"可选"处理（与 loadSkillOverviews 一致）：老存档目录只有主表时
// 仍可启动，但要打日志暴露实际覆盖条数，避免再次静默降级。
//
// 主表的行优先于分片（先加载主表，分片只在 key 空缺时补入），
// 因为分片里存在 id 冲突的历史脏数据，主表才是权威版本。
func loadEnemyShards(dir string, target *map[int32]*EnemyConfig, names ...string) error {
	// 敌人表是「主表缺失即硬错误」：空敌人表会让每场战斗都走兜底数值。
	return loadShardedJSONMap(dir, "EnemyData", target, true, names...)
}

// loadShardedJSONMap 通用分片加载器：把 <label>_Xls / <label>_Xls_1 / _2 ... 合并进同一个 map。
//
// 客户端多张表都按 7500 行/文件切片导出（EnemyData、SectionData、ItemcostData、
// ItemshowData、SkilloverviewData ...）。服务端若只加载主表，分片里的行在内存中
// 就是"不存在"，而这类缺失不会报错，只会表现成下游的下标崩溃或无数据。
// 本函数把这些表统一按"主表优先 + 分片补空"的规则合并。
//
// primaryRequired=true 时主表读不到直接返回错误；否则主表缺失只告警。
// 分片缺失一律只告警（老存档目录可能只有主表，仍应能启动）。
func loadShardedJSONMap[T any](dir, label string, target *map[int32]*T, primaryRequired bool, names ...string) error {
	var res map[int32]*T
	loaded := 0
	primaryLoaded := false
	for i, name := range names {
		p := filepath.Join(dir, name+".json")
		rawCount, added, err := streamJSONMapInto(p, &res, i > 0, true)
		if err != nil {
			if os.IsNotExist(err) {
				if i == 0 && primaryRequired {
					return err
				}
				log.Printf("[CONFIG] %s 分片 %s 未找到（%v）：使用已加载分片", label, name, err)
				continue
			}
			// Non-NotExist open errors on optional shards keep previous warning behavior.
			if i > 0 {
				if _, statErr := os.Stat(p); statErr != nil {
					log.Printf("[CONFIG] %s 分片 %s 未找到（%v）：使用已加载分片", label, name, err)
					continue
				}
			}
			return fmt.Errorf("%s: %w", name, err)
		}
		if i == 0 {
			primaryLoaded = true
		}
		loaded++
		log.Printf("[CONFIG] %s loaded: %d rows (+%d new)", name, rawCount, added)
	}
	if loaded == 0 {
		return fmt.Errorf("%s: no shard could be loaded from %s", label, dir)
	}
	if primaryRequired && !primaryLoaded {
		return fmt.Errorf("%s: primary table missing in %s", label, dir)
	}
	if res == nil {
		res = make(map[int32]*T)
	}
	*target = res
	log.Printf("[CONFIG] %s 合计 %d 行（%d 个分片）", label, len(res), loaded)
	return nil
}

func loadJSONMap[T any](path string, target *map[int32]*T) error {
	var res map[int32]*T
	if _, _, err := streamJSONMapInto(path, &res, false, false); err != nil {
		return err
	}
	if res == nil {
		res = make(map[int32]*T)
	}
	*target = res
	return nil
}

// loadJSONMapMerge 把一张 dict<id,row> 分片表**合并**进已有 map（同 id 以分片为准）。
//
// 与 loadJSONMap 的区别：loadJSONMap 是「整表替换」（*target = res），用于主表；
// 分片表必须走这个函数，否则加载 _1 分片会把主表已装好的上千行整片冲掉
// —— ItemshowData_Xls_1 当年就是这么踩的：主表 3780 行被 78 行分片替换，
// 导致大半个商品表 GetItemShow 未命中，商店货架过滤与奖励分类集体降级。
func loadJSONMapMerge[T any](path string, target *map[int32]*T) error {
	if _, _, err := streamJSONMapInto(path, target, false, false); err != nil {
		return err
	}
	if *target == nil {
		*target = make(map[int32]*T)
	}
	return nil
}

// loadItemShowIDs 只取 ItemshowData_Xls 的**主键集合**（不需要其它字段）。
//
// 表是 dict<id, row>，流式读取顶层 key 并复用单一缓冲跳过行值，
// 避免整文件读入堆与为数千行建立用不到的 map[string]json.RawMessage。
func loadItemShowIDs(path string, out *map[int32]bool) error {
	var ids map[int32]bool
	if _, _, err := streamJSONIDSetInto(path, &ids); err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("%s has no integer id keys", filepath.Base(path))
	}
	*out = ids
	return nil
}

// loadIDSet 只取一张 dict<id,row> 表的**主键集合**（不建立行结构体）。
func loadIDSet(path string, out *map[int32]bool) error {
	return loadItemShowIDs(path, out)
}

// loadShardedIDSet 是 loadShardedJSONMap 的"只要主键"版本（不建返回值结构体）。
func loadShardedIDSet(dir, label string, out *map[int32]bool, names ...string) error {
	var res map[int32]bool
	loaded := 0
	for i, name := range names {
		p := filepath.Join(dir, name+".json")
		rawCount, added, err := streamJSONIDSetInto(p, &res)
		if err != nil {
			if os.IsNotExist(err) {
				if i == 0 {
					return err
				}
				log.Printf("[CONFIG] %s 分片 %s 未找到（%v）：使用已加载分片", label, name, err)
				continue
			}
			return fmt.Errorf("%s: %w", name, err)
		}
		loaded++
		log.Printf("[CONFIG] %s ids: %d (+%d new)", name, rawCount, added)
	}
	if loaded == 0 {
		return fmt.Errorf("%s: no shard could be loaded from %s", label, dir)
	}
	if res == nil {
		res = make(map[int32]bool)
	}
	*out = res
	log.Printf("[CONFIG] %s 合计 %d 个 id（%d 个分片）", label, len(res), loaded)
	return nil
}

// luaXlsCandidates 返回客户端原始 Lua 配表的候选路径（envOverride 非空时仅探测该路径）。
// 分发包内置的 data/config/lua/<fileName> 优先于开发目录 work/device_lua_all 与 client_dump。
func luaXlsCandidates(dir, envOverride, fileName string) []string {
	if p := strings.TrimSpace(os.Getenv(envOverride)); p != "" {
		return []string{p}
	}
	roots := []string{"", "..", "../..", "../../.."}
	out := standaloneLuaCandidates(dir, fileName)
	for _, r := range roots {
		out = append(out, filepath.Join(r, "work", "device_lua_all", fileName))
	}
	for _, r := range roots {
		out = append(out, filepath.Join(r, "client_dump", "configs_lua", fileName))
	}
	for _, r := range roots {
		out = append(out, filepath.Join(r, "client_dump", "lua", "Game", "Excel", fileName))
	}
	return out
}

// resolveLuaXlsPath 按候选顺序查找存在的 Lua 配表文件。
func resolveLuaXlsPath(dir, envOverride, fileName string) string {
	for _, c := range luaXlsCandidates(dir, envOverride, fileName) {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}

// scanLuaXlsRows 逐行解析 `["<id>"]={...}` 格式的客户端 Lua Xls 表。
func scanLuaXlsRows(path string, fn func(id int32, kv map[string]string)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, `["`) {
			continue
		}
		eqIdx := strings.Index(line, `"]=`)
		if eqIdx <= 2 {
			continue
		}
		id64, err := strconv.ParseInt(line[2:eqIdx], 10, 32)
		if err != nil {
			continue
		}
		rest := strings.TrimSpace(line[eqIdx+3:])
		rest = strings.TrimSuffix(rest, ",")
		if !strings.HasPrefix(rest, "{") || !strings.HasSuffix(rest, "}") {
			continue
		}
		kv := parseLuaTableKV(rest[1 : len(rest)-1])
		fn(int32(id64), kv)
	}
	return scanner.Err()
}

// parseLuaTableKV 解析 Lua 表内部顶层 `key=value` 列表（保留嵌套 `{...}` 与 `"..."`）。
func parseLuaTableKV(body string) map[string]string {
	out := make(map[string]string, 16)
	start := 0
	depth := 0
	inStr := false
	emit := func(seg string) {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			return
		}
		eq := strings.IndexByte(seg, '=')
		if eq <= 0 {
			return
		}
		k := strings.TrimSpace(seg[:eq])
		v := strings.TrimSpace(seg[eq+1:])
		if k != "" {
			out[k] = v
		}
	}
	for i := 0; i < len(body); i++ {
		ch := body[i]
		if inStr {
			if ch == '\\' && i+1 < len(body) {
				i++
				continue
			}
			if ch == '"' {
				inStr = false
			}
			continue
		}
		switch ch {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				emit(body[start:i])
				start = i + 1
			}
		}
	}
	emit(body[start:])
	return out
}

func parseLuaInt32(s string) int32 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if v, err := strconv.ParseInt(s, 10, 32); err == nil {
		return int32(v)
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int32(f)
	}
	return 0
}

func parseLuaFloat64(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func parseLuaString(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return s[1 : len(s)-1]
	}
	return s
}

func parseLuaIntSlice(s string) []int32 {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{") || !strings.HasSuffix(s, "}") {
		return nil
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return nil
	}
	parts := strings.Split(inner, ",")
	out := make([]int32, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if v, err := strconv.ParseInt(p, 10, 32); err == nil {
			out = append(out, int32(v))
		}
	}
	return out
}
