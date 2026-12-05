package combat

// t122：紫苑菖蒲 S3（15007303）「不可强化 / 不可恢复」的逐级**发动概率**接入。
//
// 【为什么需要这个文件】配表 SkilloverviewData_Xls 15007303 的 lvNDesc 全空（只有
// lvNDesc2 的 itemshow 列），ActiveDescFor 因此回落到 skilltext 的 I18n 原文，
// 而回落值经 MaskNumbers 屏蔽了数字 —— parseActiveProbabilities 一个百分号都拿不到，
// 于是一律给默认 100。t120 实测 L1 挂载率 ≈0.86（≈抵抗上限 87%），而原文是 75%。
//
// 【原文（work/device_lua_all/I18nData_Xls.lua，Skilloverview_lvNDesc_15007303）】
//
//	L1 75% / L2 75% / L3 85% / L4 85% / L5 100% / L6 100%（持续 2 回合，两条状态）
//
// 本文件只做两件事：
//  1. 从**未屏蔽原文**（skilltext.DescFor）里抽出「施加〈不可强化〉/〈不可恢复〉状态的
//     概率」，抽不出或有歧义就 fail-open（保持旧值），绝不猜；
//  2. 按名单（shobuProbabilityT122Skills）把该概率绑到本技能 Desc2 解析出的**两条状态**上。
//
// 数值永远来自原文解析，本文件不写任何技能系数；名单只是灰度开关（与 t115 同构）。
// 效果抵抗（t119 的 debuffResisted / 87% 上限）是**另一阶段**，这里不触碰。

import (
	"regexp"
	"strconv"
	"strings"

	"server/config"
	"server/skilltext"
)

// shobuProbabilityT122Skills 灰度名单：按原文接入发动概率的技能。
// 放量必须逐技能实测（同 t115 纪律），不得批量打开。
var shobuProbabilityT122Skills = map[int32]bool{
	15007303: true, // 紫苑菖蒲 S3：不可强化 + 不可恢复
}

var (
	// reT122Percent 匹配「N% / N.N%」里的数字本体。允许小数是必要的：
	// 原文伤害是 53% / 61% / 74.2%，若写成 ([0-9]+)% 会把 74.2% 拆成「2%」。
	reT122Percent = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*%`)
	// t122StateKeywords 是状态子句的两个关键词；同一子句里**都必须**出现才认
	// （本技能一次施加两条状态，只提到一条的文本不是本形态）。
	t122StateKeywords = [2]string{"不可强化", "不可恢复"}
	// t122ClauseSeps 子句切分符：原文用全角逗号/句号/分号。
	// 刻意不切半角 "."：那会把 74.2% 这类小数切断。
	t122ClauseSeps = []string{"，", "。", "；", "、", ","}
)

// ShobuStateProbabilityFromText 从未屏蔽原文里抽取「施加〈不可强化〉/〈不可恢复〉状态」的
// 发动概率（百分比整数，0<p<=100）。抽不出、或存在歧义时返回 ok=false（调用方 fail-open）。
//
// 判定口径（三条都满足才算过，顺序不可反）：
//  1. 只看主动段（第一个换行之前），且必须恰好有**一个**含「的概率」的子句；
//  2. 该子句必须同时出现「不可强化」「不可恢复」两个关键词；
//  3. 「的概率」之前的百分号必须**唯一**（多于一个不同取值即为歧义，直接放弃）。
//
// 这样做的目的：绝不把伤害百分比（53%/61%/74.2%）或持续回合数当成发动概率。
func ShobuStateProbabilityFromText(text string) (int32, bool) {
	s := strings.TrimSpace(text)
	if s == "" {
		return 0, false
	}
	if i := strings.Index(s, "\n"); i >= 0 {
		s = s[:i]
	}
	clauses := t122SplitClauses(s)
	var hit string
	hits := 0
	for _, c := range clauses {
		if strings.Contains(c, "的概率") {
			hits++
			hit = c
		}
	}
	if hits != 1 {
		return 0, false
	}
	for _, kw := range t122StateKeywords {
		if !strings.Contains(hit, kw) {
			return 0, false
		}
	}
	pivot := strings.Index(hit, "的概率")
	if pivot <= 0 {
		return 0, false
	}
	head := hit[:pivot]
	var chosen string
	distinct := map[string]bool{}
	for _, m := range reT122Percent.FindAllStringSubmatchIndex(head, -1) {
		if m[2] < 0 || m[3] < 0 {
			continue
		}
		v := head[m[2]:m[3]]
		distinct[v] = true
		chosen = v
	}
	if chosen == "" || len(distinct) != 1 {
		return 0, false
	}
	f, err := strconv.ParseFloat(chosen, 64)
	if err != nil || f <= 0 || f > 100 {
		return 0, false
	}
	p := int32(f + 0.5)
	if p <= 0 {
		return 0, false
	}
	if p > 100 {
		p = 100
	}
	return p, true
}

// t122SplitClauses 按全角/半角标点切子句（不去空白：百分号前可能有空格）。
func t122SplitClauses(s string) []string {
	out := []string{s}
	for _, sep := range t122ClauseSeps {
		next := make([]string, 0, len(out)+2)
		for _, part := range out {
			for _, sub := range strings.Split(part, sep) {
				if strings.TrimSpace(sub) != "" {
					next = append(next, sub)
				}
			}
		}
		out = next
	}
	return out
}

// shobuT122BoundStates 返回该技能该等级 Desc2 解析出的**两条状态 id**（绑定目标）。
// 与 ActiveBuffSpecsForSkill 用的是同一套 itemshow -> state 反查（带 nil 提示），
// 保证「概率只绑到本技能自己的两条状态」，不会外溢到别的条目。
func shobuT122BoundStates(overviewID, level int32) map[int32]bool {
	out := map[int32]bool{}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return out
	}
	ov, ok := mgr.GetSkillOverview(overviewID)
	if !ok || ov == nil {
		return out
	}
	if level <= 0 {
		level = 1
	}
	for _, itemID := range ov.ActiveItemsFor(level) {
		if itemID <= 0 {
			continue
		}
		if stateID, _, _ := representativeStateForItemShowWithHint(itemID, nil); stateID > 0 {
			out[stateID] = true
		}
	}
	return out
}

// shobuApplyT122Probability 把原文概率绑到名单技能的两条状态上（原地修改并返回）。
// 非名单技能、或原文抽不出概率时原样返回（fail-open，保持旧行为）。
func shobuApplyT122Probability(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if len(specs) == 0 || !shobuProbabilityT122Skills[overviewID] {
		return specs
	}
	text, ok := skilltext.DescFor(overviewID, level)
	if !ok {
		return specs
	}
	p, okp := ShobuStateProbabilityFromText(text)
	if !okp {
		return specs
	}
	bound := shobuT122BoundStates(overviewID, level)
	if len(bound) == 0 {
		return specs
	}
	for i := range specs {
		if bound[specs[i].StateID] {
			specs[i].Probability = p
		}
	}
	return specs
}

// ---------------------------------------------------------------------------
// t169：同一技能（15007303）的**持续回合**接入（t163 §4b 的 sibling 门）
//
// 【为什么不能进 flat 覆写表】activeBuffOverrides 没有等级维：7303 的概率是逐级
// 75/75/85/85/100/100，flat 覆写会把概率一起钉死、踩掉 t122 的阶梯（t163 §4b）。
//
// 【原文形态（未屏蔽）】L1「…并有 75% 的概率对目标造成〈不可强化〉和〈不可恢复〉状态，
// 持续 2 回合。」——两状态同句、持续值单值。JSON lvNDesc 全空，ActiveDescFor 回落
// I18n 又被 MaskNumbers 屏蔽 ⇒ parseActiveDurations 恒 miss（默认 1）。
//
// 【三判据（全部满足才接管，任一不满足 fail-open 保 1）】
//  1. 只看主动段（第一个换行之前），且恰好有**一个**「持续…回合」句子；
//  2. 该句子必须同时出现两条状态的关键词（不可强化 + 不可恢复）；
//  3. 该句子内的持续取值唯一（多值即歧义，放弃）。
//
// 【为什么不硬锁全技能统一值】数值永远来自原文解析：抽不出就保持解析器原值（1），
// 只有在文本可精确解析时才把两条状态一起改成原文值。名单只是灰度开关。

var (
	// reT169Duration 匹配「持续 N 回合」的数字本体（N 允许小数，但同一句内必须唯一）。
	reT169Duration = regexp.MustCompile(`持续\s*([0-9]+(?:\.[0-9]+)?)\s*回合`)
	// t169SentenceSeps 句级切分：只用句号/分号，**不切**逗号顿号——状态关键词与
	// 「持续 N 回合」通常被逗号分开，切逗号会把它们拆到两个子句里导致永远匹配不上。
	t169SentenceSeps = []string{"。", "；", ";"}
	// t169MaxDuration 与 parseActiveDurations 的上限保持一致（10）。
	t169MaxDuration = 10
)

// ShobuStateDurationFromText 从未屏蔽原文里抽取「〈不可强化〉/〈不可恢复〉状态」的
// 持续回合数。抽不出或存在歧义时返回 ok=false（调用方 fail-open，保持解析器原值）。
func ShobuStateDurationFromText(text string) (int32, bool) {
	s := strings.TrimSpace(text)
	if s == "" {
		return 0, false
	}
	// 主动段：第一个换行之前（与 t122 概率门、rates 首句口径一致）。
	if i := strings.Index(s, "\n"); i >= 0 {
		s = s[:i]
	}
	// 原文带富文本标签：持续<color=#207cef> 2 </color>回合。去标签只在本解析器内部做，
	// 不动全局 parseActiveDurations、不动 MaskNumbers（t163 §4c 明确暂缓全表去标签）。
	s = skilltext.StripMarkup(s)
	sentences := t169SplitSentences(s)
	var hit string
	hits := 0
	for _, c := range sentences {
		if strings.Contains(c, "持续") {
			hits++
			hit = c
		}
	}
	if hits != 1 {
		return 0, false
	}
	for _, kw := range t122StateKeywords {
		if !strings.Contains(hit, kw) {
			return 0, false
		}
	}
	ms := reT169Duration.FindAllStringSubmatch(hit, -1)
	if len(ms) == 0 {
		return 0, false
	}
	distinct := map[string]bool{}
	for _, m := range ms {
		distinct[m[1]] = true
	}
	if len(distinct) != 1 {
		return 0, false
	}
	f, err := strconv.ParseFloat(ms[0][1], 64)
	if err != nil || f <= 0 || f > float64(t169MaxDuration) {
		return 0, false
	}
	d := int32(f + 0.5)
	if d <= 0 {
		return 0, false
	}
	return d, true
}

// t169SplitSentences 按句号/分号切句（保留逗号内的状态关键词与持续子句同句）。
func t169SplitSentences(s string) []string {
	out := []string{s}
	for _, sep := range t169SentenceSeps {
		next := make([]string, 0, len(out)+2)
		for _, part := range out {
			for _, sub := range strings.Split(part, sep) {
				if strings.TrimSpace(sub) != "" {
					next = append(next, sub)
				}
			}
		}
		out = next
	}
	return out
}

// shobuApplyT122Duration 把原文持续回合绑到名单技能的两条状态上（原地修改并返回）。
// 非名单技能、或原文抽不出持续值时原样返回（fail-open，保持旧值 1）。
func shobuApplyT122Duration(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if len(specs) == 0 || !shobuProbabilityT122Skills[overviewID] {
		return specs
	}
	text, ok := skilltext.DescFor(overviewID, level)
	if !ok {
		return specs
	}
	d, okd := ShobuStateDurationFromText(text)
	if !okd {
		return specs
	}
	bound := shobuT122BoundStates(overviewID, level)
	if len(bound) == 0 {
		return specs
	}
	for i := range specs {
		if bound[specs[i].StateID] {
			specs[i].Duration = d
		}
	}
	return specs
}
