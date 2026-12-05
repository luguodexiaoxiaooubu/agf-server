package skilltext

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// i18nLineRe 匹配 I18nData_Xls.lua 里的一条技能文案行：
//
//	["Skilloverview_lv1Desc_15000403"]={id="Skilloverview_lv1Desc_15000403",value="..."},
//
// 只认 lv1..lv8 的 Desc（lvNDesc 与 lvNDesc2 的键名不同，后者不在本解析器范围）。
var i18nLineRe = regexp.MustCompile("\\[\"Skilloverview_lv([1-8])Desc_([0-9]+)\"\\]=\\{id=\"[^\"]*\",value=\"((?:[^\"\\\\]|\\\\.)*)\"\\}")

// ParseI18nLua 流式扫描 I18nData_Xls.lua（不整篇载入内存、返回前不保留原文件），
// 抽取每条技能的 lvNDesc 并交给 Parse。
//
// 只读取、不写盘；fileName 仅用于错误信息。
func ParseI18nLua(r io.Reader, src Source) ([]Entry, error) {
	if r == nil {
		return nil, fmt.Errorf("skilltext: nil reader")
	}
	sc := bufio.NewScanner(r)
	// 单行最长约 3KB（含 8 级文案的长句），给 1MB 上限足够且防止畸形文件拖死。
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var out []Entry
	for sc.Scan() {
		line := sc.Text()
		if !strings.Contains(line, "Skilloverview_lv") {
			continue
		}
		m := i18nLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		lvl, err1 := strconv.ParseInt(m[1], 10, 32)
		id, err2 := strconv.ParseInt(m[2], 10, 32)
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, Parse(TextKey{Kind: "Skilloverview", ID: int32(id), Level: int32(lvl)}, src, unescapeLuaString(m[3])))
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("skilltext: scan: %w", err)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Key.ID != out[j].Key.ID {
			return out[i].Key.ID < out[j].Key.ID
		}
		return out[i].Key.Level < out[j].Key.Level
	})
	return out, nil
}

// LoadI18nFile 打开并解析一份 I18nData_Xls.lua（只读）。
func LoadI18nFile(path string, src Source) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("skilltext: open %s: %w", path, err)
	}
	defer f.Close()
	return ParseI18nLua(f, src)
}

// unescapeLuaString 还原 Lua 字符串里的常见转义：\\\" -> \"、\\n -> 换行、\\\\ -> \\。
// 未知转义原样保留（宁可留着原文，也不要猜）。
func unescapeLuaString(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		switch s[i+1] {
		case '"':
			b.WriteByte('"')
			i++
		case 'n':
			b.WriteByte('\n')
			i++
		case '\\':
			b.WriteByte('\\')
			i++
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// Wave 3A：I18n Lua 单次共享扫描缓存
//
// 收敛 fusion_crit_t16 / itemshow_name_t317 / skill_desc_t16 /
// skill_name_i18n_t280 / skillname_t16 / skillname_t78 六处独立扫盘：
// 按 i18nCandidates() + SHA-256 去重后对每份物理分片只做一次流式扫描，
// 生成不可变只读索引快照，全进程共享，支持测试热切换候选路径与显式复位。
// ---------------------------------------------------------------------------

type sharedI18nData struct {
	candKey          string
	fusionCritPct    map[int32]float64
	itemShowNames    map[int32]string
	itemShowDescs    map[int32]string
	gmTexts          map[string]string
	skillDesc16      map[int32][9]string
	skillDesc280     map[uint64]string
	skillNameByID280 map[int32]string
	skillNameIDsOf   map[string][]int32
	skillNameMap16   map[string][]int32
	t78NameByID      map[int32]string
	t78ActionByID    map[int32]string
	t78IDsByName     map[string][]int32
}

var gmI18nTextPrefixes = []string{
	"Showag_name_",
	"Showag_agIntro_",
	"Equiplist_name_",
	"Equipsuit_name_",
	"Fashion_name_",
	"Fashion_fashionIntro_",
	"Avatar_name_",
	"Avatar_approach_",
	"Avatarframe_name_",
	"Avatarframe_approach_",
	"Namecard_name_",
	"Namecard_approach_",
	"BGCaptain_name_",
	"BGCaptain_approach_",
	"FurnitureSuits_name_",
	"FurnitureSuits_getdescription_",
	"SuperCatball_txt_",
	"SuperCatBallList_Skillname_",
	"SuperCatBallSkill_lv1Desc_",
	"Supportag_supportDesc_",
	"CardPool_showPool_",
	"Chapter_chapterTitle_",
	"Timeeventchapter_chapterTitle_",
	"Timeevent_name_",
	"ui_WorldBoss_name",
	"Arenaseason_worldboss_",
	"Arenaseason_arenaname_",
	"element_",
}

func isGMI18nTextKey(key string) bool {
	for _, prefix := range gmI18nTextPrefixes {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func isSharedI18nKey(key string) bool {
	return strings.HasPrefix(key, "Itemshow_") ||
		strings.HasPrefix(key, "Skilloverview_") ||
		isGMI18nTextKey(key)
}

var (
	sharedI18nMu        sync.RWMutex
	sharedI18nCached    *sharedI18nData
	sharedI18nScanCount atomic.Int64
)

func resetSharedI18nCacheForTest() {
	sharedI18nMu.Lock()
	sharedI18nCached = nil
	sharedI18nMu.Unlock()
}

func getSharedI18n() *sharedI18nData {
	cands := i18nCandidates()
	key := strings.Join(cands, "\x00")

	sharedI18nMu.RLock()
	if cur := sharedI18nCached; cur != nil && cur.candKey == key {
		sharedI18nMu.RUnlock()
		return cur
	}
	sharedI18nMu.RUnlock()

	sharedI18nMu.Lock()
	defer sharedI18nMu.Unlock()
	if cur := sharedI18nCached; cur != nil && cur.candKey == key {
		return cur
	}
	data := buildSharedI18nData(key, cands)
	sharedI18nCached = data
	sharedI18nScanCount.Add(1)
	return data
}

func parseLuaKVLine(line string) (key, rawVal string, ok bool) {
	b := strings.Index(line, `["`)
	if b < 0 {
		return "", "", false
	}
	rest := line[b+2:]
	e := strings.IndexByte(rest, '"')
	if e <= 0 {
		return "", "", false
	}
	key = rest[:e]
	after := rest[e+1:]

	pos := 0
	valStart := -1
	for {
		idx := strings.Index(after[pos:], "value")
		if idx < 0 {
			return "", "", false
		}
		abs := pos + idx
		if abs > 0 {
			prev := after[abs-1]
			if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_' {
				pos = abs + len("value")
				continue
			}
		}
		j := abs + len("value")
		for j < len(after) && (after[j] == ' ' || after[j] == '\t') {
			j++
		}
		if j >= len(after) || after[j] != '=' {
			pos = abs + len("value")
			continue
		}
		j++
		for j < len(after) && (after[j] == ' ' || after[j] == '\t') {
			j++
		}
		if j < len(after) && after[j] == '"' {
			valStart = j + 1
			break
		}
		pos = abs + len("value")
	}

	tail := after[valStart:]
	for i := 0; i < len(tail); i++ {
		switch tail[i] {
		case '\\':
			if i+1 < len(tail) {
				i++
			}
		case '"':
			return key, tail[:i], true
		}
	}
	return "", "", false
}

func buildSharedI18nData(candKey string, candidates []string) *sharedI18nData {
	d := &sharedI18nData{
		candKey:          candKey,
		fusionCritPct:    make(map[int32]float64, 16),
		itemShowNames:    make(map[int32]string, 4096),
		itemShowDescs:    make(map[int32]string, 4096),
		gmTexts:          make(map[string]string, 4096),
		skillDesc16:      make(map[int32][9]string, 4096),
		skillDesc280:     make(map[uint64]string, 32768),
		skillNameByID280: make(map[int32]string, 8192),
		skillNameMap16:   make(map[string][]int32, 4096),
		t78NameByID:      make(map[int32]string, 4096),
		t78ActionByID:    make(map[int32]string, 4096),
	}

	skillName16Seen := make(map[string]map[int32]struct{}, 4096)
	paths, _, _ := dedupI18nShards(candidates)
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			keyStart := strings.Index(line, `["`)
			if keyStart < 0 {
				continue
			}
			keyRest := line[keyStart+2:]
			keyEnd := strings.IndexByte(keyRest, '"')
			if keyEnd <= 0 || !isSharedI18nKey(keyRest[:keyEnd]) {
				continue
			}
			key, rawVal, ok := parseLuaKVLine(line)
			if !ok {
				continue
			}
			switch {
			case strings.HasPrefix(key, "Itemshow_description_"):
				id64, err := strconv.ParseInt(strings.TrimPrefix(key, "Itemshow_description_"), 10, 32)
				if err != nil || id64 <= 0 {
					continue
				}
				id := int32(id64)
				if _, dup := d.itemShowDescs[id]; !dup {
					d.itemShowDescs[id] = unescapeLuaString(rawVal)
				}
				if _, seen := d.fusionCritPct[id]; seen {
					continue
				}
				if strings.Contains(rawVal, "暴击伤害上升") {
					if cm := t16CritUpRe.FindStringSubmatch(rawVal); cm != nil {
						if v, err := strconv.ParseFloat(cm[1], 64); err == nil && v > 0 && v <= 1000 {
							d.fusionCritPct[id] = v
						}
					}
				}

			case strings.HasPrefix(key, itemShowNameKeyPrefix):
				id64, err := strconv.ParseInt(strings.TrimPrefix(key, itemShowNameKeyPrefix), 10, 32)
				if err != nil || id64 <= 0 {
					continue
				}
				id := int32(id64)
				if _, dup := d.itemShowNames[id]; dup {
					continue
				}
				d.itemShowNames[id] = unescapeLuaString(rawVal)

			case strings.HasPrefix(key, skillDescKeyPrefix):
				id, lv, ok := parseDescKey(key)
				if !ok {
					continue
				}
				val := unescapeLuaString(rawVal)
				if lv >= 1 && lv <= 8 {
					cur := d.skillDesc16[id]
					if cur[lv] == "" {
						cur[lv] = val
						d.skillDesc16[id] = cur
					}
				}
				dk := rateIntKey(id, int32(lv))
				if _, dup := d.skillDesc280[dk]; !dup {
					d.skillDesc280[dk] = val
				}

			case strings.HasPrefix(key, skillNameKeyPrefix):
				id64, err := strconv.ParseInt(strings.TrimPrefix(key, skillNameKeyPrefix), 10, 32)
				if err != nil || id64 <= 0 {
					continue
				}
				id := int32(id64)
				if rawVal != "" {
					seen := skillName16Seen[rawVal]
					if seen == nil {
						seen = make(map[int32]struct{}, 2)
						skillName16Seen[rawVal] = seen
					}
					if _, dup := seen[id]; !dup {
						seen[id] = struct{}{}
						d.skillNameMap16[rawVal] = append(d.skillNameMap16[rawVal], id)
					}
				}
				val := unescapeLuaString(rawVal)
				if val != "" {
					if _, dup := d.t78NameByID[id]; !dup {
						d.t78NameByID[id] = val
					}
				}
				if trimmed := strings.TrimSpace(val); trimmed != "" {
					if _, dup := d.skillNameByID280[id]; !dup {
						d.skillNameByID280[id] = trimmed
					}
				}

			case strings.HasPrefix(key, t78SkillActionNamePrefix):
				id64, err := strconv.ParseInt(strings.TrimPrefix(key, t78SkillActionNamePrefix), 10, 32)
				if err != nil || id64 <= 0 {
					continue
				}
				id := int32(id64)
				val := unescapeLuaString(rawVal)
				if val != "" {
					if _, dup := d.t78ActionByID[id]; !dup {
						d.t78ActionByID[id] = val
					}
				}

			case isGMI18nTextKey(key):
				if _, dup := d.gmTexts[key]; !dup {
					d.gmTexts[key] = unescapeLuaString(rawVal)
				}
			}
		}
		f.Close()
	}

	// 由已按 id 去重后的 skillNameByID280 反建 idsOf，彻底杜绝同一 id 重复追加，并保证升序。
	idsOf := make(map[string][]int32, len(d.skillNameByID280))
	seen280 := make(map[string]map[int32]struct{}, len(d.skillNameByID280))
	for id, name := range d.skillNameByID280 {
		norm := normalizeSkillTextName(name)
		if norm == "" {
			continue
		}
		s := seen280[norm]
		if s == nil {
			s = make(map[int32]struct{}, 2)
			seen280[norm] = s
		}
		if _, dup := s[id]; dup {
			continue
		}
		s[id] = struct{}{}
		idsOf[norm] = append(idsOf[norm], id)
	}
	for _, ids := range idsOf {
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	}
	d.skillNameIDsOf = idsOf

	// 由 t78NameByID 与 t78ActionByID 合并反建 t78IDsByName（去重升序）。
	t78IDs := make(map[string][]int32, len(d.t78NameByID))
	seen78 := make(map[string]map[int32]struct{}, len(d.t78NameByID))
	addT78 := func(name string, id int32) {
		key := t78NormalizeName(name)
		if key == "" {
			return
		}
		s := seen78[key]
		if s == nil {
			s = make(map[int32]struct{}, 2)
			seen78[key] = s
		}
		if _, dup := s[id]; dup {
			return
		}
		s[id] = struct{}{}
		t78IDs[key] = append(t78IDs[key], id)
	}
	for id, n := range d.t78NameByID {
		addT78(n, id)
	}
	for id, n := range d.t78ActionByID {
		addT78(n, id)
	}
	for _, lst := range t78IDs {
		sort.Slice(lst, func(i, j int) bool { return lst[i] < lst[j] })
	}
	d.t78IDsByName = t78IDs

	return d
}

// --- Consolidated from skill_desc_t16.go, skillname_t16.go, fusion_crit_t16.go ---

// SkillDescFromI18n 返回 Skilloverview_lvNDesc_<overviewID>（lv1..8）的原文（含颜色标签，未净化）。
// ok=false 表示该等级没有这条文本，调用方不得猜值。
func SkillDescFromI18n(overviewID int32, level int) (string, bool) {
	if overviewID <= 0 || level < 1 || level > 8 {
		return "", false
	}
	s, ok := getSharedI18n().skillDesc16[overviewID]
	if !ok || s[level] == "" {
		return "", false
	}
	return s[level], true
}

// ResetSkillDescCacheForTest 清空缓存（测试换 I18n 输入时用；生产不调用）。
func ResetSkillDescCacheForTest() {
	resetSharedI18nCacheForTest()
}

// SkillNameIDs 返回该显示名在 I18n 里的全部候选 ovID（可能 0/1/多），调用方负责唯一化。
func SkillNameIDs(name string) []int32 {
	if name == "" {
		return nil
	}
	ids := getSharedI18n().skillNameMap16[name]
	if len(ids) == 0 {
		return nil
	}
	out := make([]int32, len(ids))
	copy(out, ids)
	return out
}

var t16CritUpRe = regexp.MustCompile(`暴击伤害上升\s*([0-9]+(?:\.[0-9]+)?)\s*%`)

// CritDamageUpPctByItemShow 返回该 Itemshow 行 I18n 原文写明的「暴击伤害上升 N%」（百分数）。
// ok=false 表示原文没有这句话，调用方必须保持基值（不猜）。
func CritDamageUpPctByItemShow(itemShow int32) (float64, bool) {
	if itemShow <= 0 {
		return 0, false
	}
	v, ok := getSharedI18n().fusionCritPct[itemShow]
	return v, ok
}

// ResetFusionCritCacheForTest 清空缓存（测试切换 I18n 输入时用；生产不调用）。
func ResetFusionCritCacheForTest() {
	resetSharedI18nCacheForTest()
}
