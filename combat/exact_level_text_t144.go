package combat

// t144 —— 公共技能文本的 exact-level 契约（唯一取源口）。
//
// 背景（docs/analysis/complete_skill_repair_v2/exact_level_text/）：
//   combat 侧 41 个「原文 → 数值」解析点（t12/t35/t47/t50/t54/t87/f8…）全部经
//   t12SkillTexts 取原文，而它的两个取源层过去都会**就近填补**：
//     - config.ActiveDescFor → jsonDescFor（缺级取 ≤n 最大级、全缺取最小级）；
//     - config.ActiveDescFor → i18nDescFor → skilltext.DescForNear（同口径）。
//   于是「overview + 不存在的等级」也能拿到最高级的原文，数值解析读出别的等级的
//   百分比（实测 15009302/lv7 maxLevel=6 读到 20%/16%；15000402/lv6 maxLevel=5
//   读到 192.9%/50%/40）。这不是原版规则，是取源层的兜底语义。
//
// 本文件把「合法等级 + 精确原文」做成唯一入口：等级超出配表 maxLevel、或该级既无
// lvNDesc 也无 I18n 精确键时，返回空 → 调用方 fail-closed（不启用/取默认），
// 不借邻级、不借别的技能、不借别的形态（形态技能的等级继承由配表 InheritLv 表达，
// 与本闸门无关）。

import (
	"strings"
	"sync"
	"sync/atomic"

	"server/config"
	"server/skilltext"
)

var t144AngleStrip = strings.NewReplacer("〈", "", "〉", "", "<", "", ">", "")

type t144TextCacheKey struct {
	mgr             *config.ConfigManager
	ov              *config.SkillOverviewConfig
	descTbl         *skilltext.DescTable
	textDescEnabled bool
	overviewID      int32
	level           int32
}

var t144ExactTextsCache sync.Map // t144TextCacheKey -> []string

// t144IllegalLevelQueries 统计被闸门拒绝的「overview + 超合法等级」查询次数。
var t144IllegalLevelQueries atomic.Int64

// T144IllegalLevelQueries 返回进程内累计的拒绝次数（诊断与用例用，只读）。
func T144IllegalLevelQueries() int64 { return t144IllegalLevelQueries.Load() }

// ResetT144IllegalLevelQueriesForTest 归零计数器（仅测试用）。
func ResetT144IllegalLevelQueriesForTest() { t144IllegalLevelQueries.Store(0) }

// enterTextDescScopeLocked samples skilltext.TextDescEnabled() once for the
// duration of a locked CombatEngine operation, avoiding repeated os.Getenv /
// Windows syscall.Getenv overhead across hot combat loops while still
// reflecting env changes between calls (including test t.Setenv).
func (e *CombatEngine) enterTextDescScopeLocked() {
	if e == nil {
		return
	}
	if e.textDescScopeDepth == 0 {
		e.textDescCachedValue = skilltext.TextDescEnabled()
	}
	e.textDescScopeDepth++
}

func (e *CombatEngine) exitTextDescScopeLocked() {
	if e == nil || e.textDescScopeDepth <= 0 {
		return
	}
	e.textDescScopeDepth--
}

func (e *CombatEngine) textDescEnabledLocked() bool {
	if e != nil && e.textDescScopeDepth > 0 {
		return e.textDescCachedValue
	}
	return skilltext.TextDescEnabled()
}

// t144ExactTexts 是 combat 侧唯一的「原文 → 数值」取源口。
//
// 优先级：真机 I18n 精确键（skilltext.DescFor，需 TextDescEnabled）优先；
// 仅当 I18n 精确键缺失或关闭时，才回退配表 JSON 的 lvNDesc[n]（经 ActiveDescForExactParse）。
// 去富文本标签；两者都没有 ⇒ 空列表（调用方 fail-closed）。
func t144ExactTexts(overviewID, level int32) []string {
	cached := t144ExactTextsReadOnly(overviewID, level, skilltext.TextDescEnabled())
	if len(cached) == 0 {
		return nil
	}
	cp := make([]string, len(cached))
	copy(cp, cached)
	return cp
}

// t144ExactTextsReadOnly returns the cached exact-level texts without copying.
// Callers MUST treat the returned slice as read-only.
func t144ExactTextsReadOnly(overviewID, level int32, textDescEnabled bool) []string {
	if overviewID <= 0 || level <= 0 {
		return nil
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return nil
	}
	ov, ok := mgr.GetSkillOverview(overviewID)
	if !ok || ov == nil {
		return nil
	}
	if !ov.TextLevelLegal(level) {
		t144IllegalLevelQueries.Add(1)
		return nil
	}
	return t144ExactTextsReadOnlyResolved(mgr, ov, skilltext.DefaultDescTable(), overviewID, level, textDescEnabled)
}

// t144ExactTextsReadOnlyResolved assumes mgr, ov, and legal level are already validated.
func t144ExactTextsReadOnlyResolved(mgr *config.ConfigManager, ov *config.SkillOverviewConfig, descTbl *skilltext.DescTable, overviewID, level int32, textDescEnabled bool) []string {
	key := t144TextCacheKey{
		mgr:             mgr,
		ov:              ov,
		descTbl:         descTbl,
		textDescEnabled: textDescEnabled,
		overviewID:      overviewID,
		level:           level,
	}
	if v, hit := t144ExactTextsCache.Load(key); hit {
		return v.([]string)
	}
	out := make([]string, 0, 1)
	add := func(v string) {
		if v == "" {
			return
		}
		for _, prev := range out {
			if prev == v {
				return
			}
		}
		out = append(out, v)
	}
	addVariants := func(raw string) {
		plain := config.StripDescTags(raw)
		if plain == "" {
			return
		}
		norm := config.NormalizeParseText(plain)
		add(norm)
		add(t144AngleStrip.Replace(norm))
	}
	if textDescEnabled {
		if v, ok := skilltext.DescFor(overviewID, level); ok && v != "" {
			addVariants(v)
		}
	}
	if len(out) == 0 {
		addVariants(ov.ActiveDescForExactParse(level))
	}
	if len(out) == 0 {
		out = nil
	}
	t144ExactTextsCache.Store(key, out)
	return out
}
