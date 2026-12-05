package combat

// t201（依据 t194 合同 A）——第六批「原文概率」与「指定状态持续回合」最小修复。
//
// 两个**互不依赖**的 sibling 门：
//   1. 概率门：只修 15001501（雀蚀）「不可恢复」状态的发动概率（掩码缺省 100 → 原文 40/40/50/50/60/60）。
//   2. 时长门：修 5 个技能的**指定状态**持续回合（掩码缺省 1 → 原文 2/3/4），逐技能独立关键词。
// 任一门的解析失败只保该门旧值，不影响另一门（t194 §6 失败保留）。
//
// 为什么必须另起 sibling 而不能复用：
//   - 通用解析器 parseActiveProbabilities/parseActiveDurations 跑在 ActiveDescFor（可能被 MaskNumbers
//     屏蔽）上，抓不到数字就只能给缺省值；改它会波及全表（1396+745 风险，t163 冻结令）。
//   - t122 门按「的概率」切子句并要求「不可强化+不可恢复」双关键词，与本批技能文案不同形；
//     t178 门写死单关键词「攻击力下降」并与 901/904 名单绑定。跨任务代码隔离，各门独立。
//
// 取数纪律：skilltext.DescFor(精确等级)，**禁止 DescForNear**——15001402 第六章的原文是 3 回合，
// near 会回落到 L5 的 4，把非单调原文抹成单调，属误修（t194 §5）。

import (
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"server/skilltext"
)

// batch6ProbabilitySkills 概率门名单（灰度）。置空即整批回滚。
var batch6ProbabilitySkills = map[int32]bool{
	15001501: true, // 雀蚀：不可恢复状态概率 40/40/50/50/60/60
}

// batch6DurationSkills 时长门名单（灰度）。置空即整批回滚。
var batch6DurationSkills = map[int32]bool{
	15001402: true, // 精准制导：防护罩 3/3/3/4/4/3/3/3
	15001403: true, // 猫的报恩：免疫 2（三级，L4+ 无配表行）
	15001501: true, // 雀蚀：不可恢复 2
	15001503: true, // 噩梦编织者：攻击力下降 2（原文无概率=必中，门里不设概率前提）
	15001701: true, // 增强现实模式：防御力下降 2（概率阶梯已正确，不动）
}

// batch6DurationKeywords 逐技能独立关键词：只有本技能自己的状态名能命中，
// 防止同一 itemshow 的兄弟技能互相串味（50999201 / 50999503 / 50999606 都是共享 itemshow）。
var batch6DurationKeywords = map[int32]string{
	15001402: "防护罩",
	15001403: "免疫",
	15001501: "不可恢复",
	15001503: "攻击力下降",
	15001701: "防御力下降",
}

// batch6ProbabilityKeyword 概率门关键词（15001501 专属）。
const batch6ProbabilityKeyword = "不可恢复"

// batch6MaxDuration 与 parseActiveDurations 的上限口径一致。
const batch6MaxDuration = 10

var (
	// reBatch6Percent 带小数的百分号（原文存在 12.6% / 111.3% 这类伤害系数，必须不参与概率取值）。
	reBatch6Percent = regexp.MustCompile("([0-9]+(?:\\.[0-9]+)?)\\s*%")
	// reBatch6Duration 只认「持续 N 回合」；N 为整数。
	reBatch6Duration = regexp.MustCompile("持续\\s*([0-9]+)\\s*回合")
)

// batch6ConditionalTerms 条件语：出现即拒（条件概率/分层概率不能被当成无条件单值落地）。
var batch6ConditionalTerms = []string{"若", "当", "如果", "每层", "每点"}

// reBatch6Tag 只在本文件内剥富文本标签（<color=...>…</color>）。
// **不动 skilltext.MaskNumbers、不做全局 StripTags**（t163 冻结令）：这里只是让本门自己的
// 「持续 N 回合」正则能看到数字——原文形如「持续<color=#207cef>3</color>回合」，
// 数字被标签包住，直接匹配会 miss（t169 已为 15000603 记过同一现象）。
var reBatch6Tag = regexp.MustCompile(`(?is)</?(?:color(?:=[^>]*)?|b|i|size(?:=[^>]*)?)>`)

// batch6ActiveSegment 取主动段（首个换行前）并剥掉富文本标签。被动段（换行后）不参与取值。
func batch6ActiveSegment(text string) string {
	active := text
	if i := strings.Index(active, "\n"); i >= 0 {
		active = active[:i]
	}
	active = reBatch6Tag.ReplaceAllString(active, "")
	return strings.ReplaceAll(active, "\u00a0", " ")
}

// Batch6ProbabilityFromText 从主动段原文取「有 N% 的概率造成〈keyword〉状态」里的 N。
//
// 门（t194 §2 S1-S7）：
//  1. 只看主动段；
//  2. 按 t122 子句符切分，含「概率」的子句必须**恰好一个**；
//  3. 该子句必须含本状态关键词；
//  4. 条件词（若/当/如果/每层/每点）在主动段出现即拒；
//  5. 「概率」字**之前**的百分号必须唯一（伤害系数天然在别的子句里）；
//  6. 0 < p <= 100，四舍五入取整。
//
// 任何一条不满足都返回 ok=false（fail-open，调用方保旧值）。
func Batch6ProbabilityFromText(text, keyword string) (int32, bool) {
	active := batch6ActiveSegment(text)
	if strings.TrimSpace(active) == "" || strings.TrimSpace(keyword) == "" {
		return 0, false
	}
	var hit string
	hits := 0
	for _, clause := range t122SplitClauses(active) {
		if strings.Contains(clause, "概率") {
			hit = clause
			hits++
		}
	}
	if hits != 1 || !strings.Contains(hit, keyword) {
		return 0, false
	}
	for _, w := range batch6ConditionalTerms {
		if strings.Contains(active, w) {
			return 0, false
		}
	}
	pivot := strings.Index(hit, "概率")
	if pivot < 0 {
		return 0, false
	}
	var value float64
	before := 0
	for _, span := range reBatch6Percent.FindAllStringSubmatchIndex(hit, -1) {
		if span[0] >= pivot {
			continue // 「概率」之后的百分号不算（原文极少出现，保守跳过）
		}
		f, err := strconv.ParseFloat(hit[span[2]:span[3]], 64)
		if err != nil {
			return 0, false
		}
		value = f
		before++
	}
	if before != 1 || value <= 0 || value > 100 {
		return 0, false
	}
	p := int32(value + 0.5)
	if p <= 0 || p > 100 {
		return 0, false
	}
	return p, true
}

// Batch6DurationFromText 从主动段原文取「持续 N 回合」，且该句必须含本状态关键词。
//
// 门（t194 §3）：
//  1. 只看主动段；
//  2. 按句号/分号切句（t169SplitSentences，不切逗号），含「持续」的句子必须**恰好一句**；
//  3. 该句必须含本技能关键词（逐技能独立，防误伤）；
//  4. 该句内「持续 N 回合」必须唯一，且 0 < N <= 10。
//
// 注意：本门**不要求**存在概率子句——15001503 原文没有概率（必中），要求概率会让它整条 fail-open。
func Batch6DurationFromText(text, keyword string) (int32, bool) {
	active := batch6ActiveSegment(text)
	if strings.TrimSpace(active) == "" || strings.TrimSpace(keyword) == "" {
		return 0, false
	}
	var hit string
	hits := 0
	for _, sentence := range t169SplitSentences(active) {
		if strings.Contains(sentence, "持续") {
			hit = sentence
			hits++
		}
	}
	if hits != 1 || !strings.Contains(hit, keyword) {
		return 0, false
	}
	matches := reBatch6Duration.FindAllStringSubmatch(hit, -1)
	if len(matches) != 1 {
		return 0, false
	}
	n, err := strconv.Atoi(matches[0][1])
	if err != nil || n <= 0 || n > batch6MaxDuration {
		return 0, false
	}
	return int32(n), true
}

// batch6FailOpenSeen 让 fail-open 只报一次，避免每次组 spec 刷屏。
var (
	batch6FailOpenSeen sync.Map // key: "prob:ovID:lv" / "dur:ovID:lv"
)

func batch6NoteFailOpen(kind string, overviewID, level int32, reason string) {
	key := kind + ":" + strconv.Itoa(int(overviewID)) + ":" + strconv.Itoa(int(level))
	if _, loaded := batch6FailOpenSeen.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	log.Printf("[COMBAT] t201 %s 门 fail-open（%s），技能 %d L%d 保留旧值", kind, reason, overviewID, level)
}

// batch6ApplyProbability 只改传入 specs 里**本级反查 state** 命中的条目，且只写 Probability。
// 不写全局表、不按 itemshow 批量改，避免污染共用同一 itemshow 的兄弟技能。
func batch6ApplyProbability(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if len(specs) == 0 || !batch6ProbabilitySkills[overviewID] {
		return specs
	}
	text, ok := skilltext.DescFor(overviewID, level)
	if !ok || strings.TrimSpace(text) == "" {
		batch6NoteFailOpen("prob", overviewID, level, "无精确等级文案")
		return specs
	}
	p, ok := Batch6ProbabilityFromText(text, batch6ProbabilityKeyword)
	if !ok {
		batch6NoteFailOpen("prob", overviewID, level, "概率子句不唯一/缺关键词/多值/条件语")
		return specs
	}
	bound := shobuT122BoundStates(overviewID, level)
	if len(bound) == 0 {
		batch6NoteFailOpen("prob", overviewID, level, "本级 Desc2 无可绑定 state")
		return specs
	}
	for i := range specs {
		if bound[specs[i].StateID] {
			specs[i].Probability = p
		}
	}
	return specs
}

// batch6ApplyDuration 只改传入 specs 里**本级反查 state** 命中的条目，且只写 Duration。
func batch6ApplyDuration(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if len(specs) == 0 || !batch6DurationSkills[overviewID] {
		return specs
	}
	keyword := batch6DurationKeywords[overviewID]
	if keyword == "" {
		batch6NoteFailOpen("dur", overviewID, level, "名单缺关键词映射")
		return specs
	}
	text, ok := skilltext.DescFor(overviewID, level)
	if !ok || strings.TrimSpace(text) == "" {
		batch6NoteFailOpen("dur", overviewID, level, "无精确等级文案")
		return specs
	}
	d, ok := Batch6DurationFromText(text, keyword)
	if !ok {
		batch6NoteFailOpen("dur", overviewID, level, "持续句不唯一/缺关键词/多值/超范围")
		return specs
	}
	bound := shobuT122BoundStates(overviewID, level)
	if len(bound) == 0 {
		batch6NoteFailOpen("dur", overviewID, level, "本级 Desc2 无可绑定 state")
		return specs
	}
	for i := range specs {
		if bound[specs[i].StateID] {
			specs[i].Duration = d
		}
	}
	return specs
}
