package combat

// t189（t178 裁定）：修罗「攻击力下降」状态的**逐级原文概率**接入。
//
// 【为什么需要 sibling 门，而不是复用 t122】
//   - t122 的 ShobuStateProbabilityFromText 有两个静默失败点：①它按「的概率」切子句，而 901
//     原文是「有25%概率造成」（**没有「的」**）⇒ hits=0 ⇒ 悄悄 fail-open 回 100；
//     ②它要求「不可强化」+「不可恢复」双关键词同句，而 901 只有「攻击力下降」单关键词。
//     直接复用 = 保持 100 且测试全绿的假象（t178 §1）。
//   - 当前 prob=100 也不是原版：901/904 无 lvNDesc，ActiveDescFor 回落的 I18n 文案被
//     MaskNumbers 抹掉数字，parseActiveProbabilities 一个百分号都抓不到 → 默认 100。
//
// 【原文（work/device_lua_all/I18nData_Xls.lua，Skilloverview_lv1Desc_15000901 起 6 级）】
//
//	L1/L2 25% / L3/L4 35% / L5/L6 50%，均为「有 N% 概率造成〈攻击力下降〉状态，持续 1 回合」
//	——伤害百分比（106% / 42.4% 等）在**另一个子句**里，天然隔离。
//
// 【本文件只做两件事】
//  1. 从未屏蔽原文（skilltext.DescFor，精确等级）解析概率，抽不出或有歧义就 fail-open；
//  2. 按名单把概率绑到**本技能本级 Desc2 反查出的代表状态**上（901 单 itemshow → 单 state）。
//
// 数值永远来自原文解析，本文件不写任何技能系数；名单只是灰度开关（与 t122/t115 同构）。
// 效果抵抗（t119 的 debuffResisted / 87% 上限）是**另一阶段**，这里不触碰；时长仍是 1。

import (
	"regexp"
	"strconv"
	"strings"

	"server/skilltext"
)

// shobuProbabilityT178Skills 灰度名单：按原文接入「攻击力下降」概率的技能。
//
// 15000904（修罗 S1 科技 3）为什么可以在生产启用：t183 已证真实使用链——
// AwakeData[51]（agId=10000009, num=3, main="skill", mainNum=[15000901,15000904]）
// → 4013 觉醒把存档 Skills 原子替换 901→904 → 启动幂等补做（storage/ag_awake_normalize.go）
// → game/squad.go 战斗按存档技能 id 走 BuildAGSkillsFromIDs。即 TableID=10000009 且
// AwakeLevel>=3 的账号在生产上用的是 904，不是 inert 占位；AwakeLevel<3 仍是 901。
var shobuProbabilityT178Skills = map[int32]bool{
	15000901: true, // 六道之刃修罗 S1（未觉醒）
	15000904: true, // 六道之刃修罗 S1 科技 3（觉醒 3 级起替换 901，t183 证据）
}

// t178StateKeyword 是本门唯一的状态关键词（**单关键词**，不得复用 t122 的双关键词）。
const t178StateKeyword = "攻击力下降"

var (
	// reT178Percent 匹配「N% / N.N%」数字本体（允许小数：同句伤害可能是 74.2% 之类）。
	reT178Percent = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*%`)
	// t178ConditionalTerms 条件词：出现即说明概率是有条件的（按层/按状态/按点数），不能按单值落地。
	t178ConditionalTerms = []string{"若", "当", "如果", "每层", "每点"}
)

// ShuraAttackDownProbabilityFromText 从未屏蔽原文抽取「造成〈攻击力下降〉状态」的发动概率。
//
// 判定口径（全部满足才返回 ok=true，任一不满足 fail-open）：
//  1. 只取主动段（第一个换行之前）；
//  2. 按 t122 的子句符切分后，**恰好一个**子句含「概率」（901 原文没有「的」，所以不能按
//     「的概率」切，否则会静默 hits=0）；
//  3. 该子句必须含唯一状态关键词「攻击力下降」；
//  4. 该子句内不得出现条件词（若/当/如果/每层/每点）；
//  5. 「概率」**之前**的百分号必须唯一（伤害百分比在别的子句里，本子句只有一个），
//     取值 (0,100]，四舍五入取整（与 t122 同口径）。
func ShuraAttackDownProbabilityFromText(text string) (int32, bool) {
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
		if strings.Contains(c, "概率") {
			hits++
			hit = c
		}
	}
	if hits != 1 {
		return 0, false
	}
	if !strings.Contains(hit, t178StateKeyword) {
		return 0, false
	}
	// 条件词检查扫**整个主动段**而不是只看概率子句：条件语通常写在概率子句之前、
	// 被逗号分成另一个子句（「若目标生命低于 50%，有 25% 概率造成…」）。只看子句会漏掉它，
	// 把有条件的概率当成无条件单值落地 —— 那是伪造。宁可 fail-open 回 100。
	for _, w := range t178ConditionalTerms {
		if strings.Contains(s, w) {
			return 0, false
		}
	}
	pivot := strings.Index(hit, "概率")
	if pivot <= 0 {
		return 0, false
	}
	head := hit[:pivot]
	chosen := ""
	distinct := map[string]bool{}
	for _, m := range reT178Percent.FindAllStringSubmatch(head, -1) {
		distinct[m[1]] = true
		chosen = m[1]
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

// shobuApplyT178Probability 把原文概率绑到名单技能**本级反查出的代表状态**上（原地修改并返回）。
//
// 绑定纪律（t178 §2 末条）：
//   - **动态反查**：本技能本级 Desc2 itemshow → representativeStateForItemShowWithHint，
//     与 ActiveBuffSpecsForSkill 同一套反查（带 nil 提示），因此绑定目标恒等于该技能自己
//     生成 spec 时用的 state（901 反查结果由测试断言，若漂移测试失败而不是静默绑错）；
//   - **禁止按 itemshow 全局绑定**：50999201 被数十个技能共用（同一 itemshow 下有 137 行
//     state，各有各的量级），按 itemshow 绑定会污染全仓；本函数只改传入的 specs 切片，
//     从不写任何全局表，也不按 itemshow 反查后批量改别的技能。
func shobuApplyT178Probability(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if len(specs) == 0 || !shobuProbabilityT178Skills[overviewID] {
		return specs
	}
	text, ok := skilltext.DescFor(overviewID, level)
	if !ok || strings.TrimSpace(text) == "" {
		return specs
	}
	p, okp := ShuraAttackDownProbabilityFromText(text)
	if !okp {
		return specs
	}
	bound := shobuT122BoundStates(overviewID, level) // 同构的「本级 Desc2 → 代表 state」反查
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
