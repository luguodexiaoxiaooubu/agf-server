package skilltext

// ============================================================================
// t179：主目标 / 主目标外「两套原文倍率」的只读取数层。
//
// 背景：15000901（修罗 S1）与 15000904（科技3 变体）的原文首句同时给出两个倍率——
// 「对主目标造成 106% 攻击力的伤害，对主目标外全体敌方目标造成 42.4% 攻击力的伤害…」。
// 战斗引擎当前把同一个技能倍率广播给全部目标（t166 实测三目标同值），于是主目标
// 吃不到高倍率、其他目标吃不到低倍率。本文件只回答一个问题：
// **该技能该等级的首句是否恰好给出「主目标」与「主目标外」两个可用的攻击力百分比**。
//
// 纪律（与 skilltext/rates.go、stat_scale.go 同源）：
//  1. 只读：不 import config/combat/network，不改变任何战斗状态；
//  2. 不升格：本层只输出「文案里写了多少」，是否真的接管由 config 层（G1/G7）裁决；
//  3. 不猜：判不出来就返回原因码，绝不返回兜底数值；
//  4. 精确等级：超等级必须 fail-open（禁止回落到最高级系数，那是伪造数值）；
//  5. 只读首句：全文扫描会误伤 15021502/502/505/508/510（两套倍率写在正文末尾的
//     内嵌子技能行「「裂隙箭雨」：…」里，且带「自身每损失 1% 生命值」未建模项）。
// ============================================================================

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// SplitDamage 是一次「主/附目标倍率」解析结果（百分数；Reason 非空表示 fail-open）。
type SplitDamage struct {
	Main   float64
	Out    float64
	Reason string
}

// fail-open 原因码。调用方（config 层）必须把它们写进 TextRateSplitNote 再打日志，
// 避免「没接管」被误读成「已接管但数值相同」。
const (
	// SplitReasonDisabled 环境开关关闭（AGF_SPLIT_MAIN=0），整批回滚用。
	SplitReasonDisabled = "split_disabled_by_env"
	// SplitReasonNoText 该技能该等级没有未屏蔽原文（含超等级/文案表为空）。
	SplitReasonNoText = "split_no_text"
	// SplitReasonMainMissing 首句没有「对主目标造成 N% 攻击力」（含主目标无数字）。
	SplitReasonMainMissing = "split_main_anchor_missing"
	// SplitReasonOutMissing 首句没有「对主目标外…造成 N% 攻击力」。
	SplitReasonOutMissing = "split_offtarget_anchor_missing"
	// SplitReasonMultiAnchor 两个锚点在同一首句里多次命中（同句两种口径 ⇒ 歧义）。
	SplitReasonMultiAnchor = "split_anchor_ambiguous"
	// SplitReasonTermCount 首句「N% 攻击力」伤害项总数不等于 2（多段/贯穿口径）。
	SplitReasonTermCount = "split_damage_term_count"
	// SplitReasonSpeedTerm 首句还带「每 1 点速度…」速度项（15001301；速度乘区未建模）。
	SplitReasonSpeedTerm = "split_plus_speed_term"
	// SplitReasonUnmodeled 首句带防御力/生命值/封顶等未建模乘区关键词。
	SplitReasonUnmodeled = "split_unmodeled_term"
	// SplitReasonConditional 首句带条件词（若/当/如果/每层）。
	SplitReasonConditional = "split_conditional"
	// SplitReasonOutOfRange 数值不在 0 < v <= 1000 内。
	SplitReasonOutOfRange = "split_pct_out_of_range"
)

var (
	// splitMainRe 主目标锚点：百分比后必须紧跟「攻击力」，避免把「造成 50% 的伤害」
	// 这类非攻击力倍率当成主目标倍率。
	splitMainRe = regexp.MustCompile(`对主目标造成\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*攻击力`)
	// splitOutRe 主目标外锚点：允许中间插入限定语（全体敌方目标/随机 N 个目标），
	// 但不得跨越逗号句号；上限 24 字，防止跨句误配。
	splitOutRe = regexp.MustCompile(`对主目标外[^，。]{0,24}?造成\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*攻击力`)
	// splitAtkTermRe 伤害项计数口径：只数「N% 攻击力」，**不能**数「造成」——
	// 15000901 首句含「有 25% 概率造成〈攻击力下降〉状态」，数「造成」会把它误判成
	// 第三段伤害而整行拒掉（CONTRACT.md §6.2 的历史坑）。
	splitAtkTermRe = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?\s*%\s*攻击力`)

	// splitUnmodeledTerms 首句未建模乘区关键词（G4）。「生命值」覆盖「已损失/每损失」。
	splitUnmodeledTerms = []string{"防御力", "最大生命值", "生命值", "最多", "上限"}
	// splitConditionalTerms 条件词（G5）：条件伤害不能按单值落地。
	splitConditionalTerms = []string{"若", "当", "如果", "每层"}

	// splitDamageCache key 同 statScaleKey（ovID*100+level）。
	splitDamageCache sync.Map
)

// SplitDamageEnabled 报告「主/附目标分流」通道是否启用（默认启用）。
// AGF_SPLIT_MAIN=0/false/off/no 时整批回退到「全体同倍率」，用于一键回滚。
func SplitDamageEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("AGF_SPLIT_MAIN"))) {
	case "0", "false", "off", "no", "disable", "disabled":
		return false
	}
	return true
}

// ResetSplitDamageCacheForTest 清空缓存（仅供测试在切换文案/环境后重新解析）。
func ResetSplitDamageCacheForTest() {
	splitDamageCache.Range(func(k, _ any) bool {
		splitDamageCache.Delete(k)
		return true
	})
}

// SplitDamagePercents 返回该技能该等级原文首句给出的两套攻击力百分比。
//
// 返回 Reason 非空表示「本层不接管」，调用方必须保持现值（fail-open），并把原因码
// 落进日志，便于区分「文案没写」「写了但半条公式」「超等级」三类情况。
func SplitDamagePercents(ovID, level int32) SplitDamage {
	if ovID <= 0 || level <= 0 {
		return SplitDamage{Reason: SplitReasonNoText}
	}
	key := statScaleKey(ovID, level)
	if v, ok := splitDamageCache.Load(key); ok {
		return v.(SplitDamage)
	}
	res := splitDamageParse(ovID, level)
	splitDamageCache.Store(key, res)
	return res
}

func splitDamageParse(ovID, level int32) SplitDamage {
	// 精确等级取值：Lookup 不回落到别的等级，L7/L8 等超等级由此天然 fail-open。
	raw, ok := DefaultDescTable().Lookup(ovID, level)
	if !ok || strings.TrimSpace(raw) == "" {
		return SplitDamage{Reason: SplitReasonNoText}
	}
	clause := FirstClause(raw)
	if clause == "" {
		return SplitDamage{Reason: SplitReasonNoText}
	}
	// G4 前置：速度项单独给原因码——它代表「半条公式」（15001301 的 0.075%/点速度），
	// 与「防御力/生命值/封顶」这些同样未建模但语义不同的项要分开统计。
	if strings.Contains(clause, "点速度") {
		return SplitDamage{Reason: SplitReasonSpeedTerm}
	}
	for _, term := range splitConditionalTerms {
		if strings.Contains(clause, term) {
			return SplitDamage{Reason: SplitReasonConditional}
		}
	}
	for _, term := range splitUnmodeledTerms {
		if strings.Contains(clause, term) {
			return SplitDamage{Reason: SplitReasonUnmodeled}
		}
	}
	mainM := splitMainRe.FindAllStringSubmatch(clause, -1)
	switch {
	case len(mainM) == 0:
		return SplitDamage{Reason: SplitReasonMainMissing}
	case len(mainM) > 1:
		return SplitDamage{Reason: SplitReasonMultiAnchor}
	}
	outM := splitOutRe.FindAllStringSubmatch(clause, -1)
	switch {
	case len(outM) == 0:
		return SplitDamage{Reason: SplitReasonOutMissing}
	case len(outM) > 1:
		return SplitDamage{Reason: SplitReasonMultiAnchor}
	}
	if n := len(splitAtkTermRe.FindAllString(clause, -1)); n != 2 {
		// 第三项（另一段倍率/贯穿口径）意味着只取半条公式，整行拒。
		return SplitDamage{Reason: SplitReasonTermCount}
	}
	mainV, err := strconv.ParseFloat(mainM[0][1], 64)
	if err != nil {
		return SplitDamage{Reason: SplitReasonOutOfRange}
	}
	outV, err := strconv.ParseFloat(outM[0][1], 64)
	if err != nil {
		return SplitDamage{Reason: SplitReasonOutOfRange}
	}
	if mainV <= 0 || outV <= 0 || mainV > 1000 || outV > 1000 {
		return SplitDamage{Reason: SplitReasonOutOfRange}
	}
	return SplitDamage{Main: mainV, Out: outV}
}
