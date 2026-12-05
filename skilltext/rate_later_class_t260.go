package skilltext

import (
	"strconv"
	"strings"
)

// t260ClauseVeto 锚点分句禁用词（条件门 + 额外域 + 觉醒门）。
var t260ClauseVeto = []string{
	"若", "如果", "当", "每", "随机", "概率", "需要", "处于", "只有", "除非",
	"首次", "第二次", "第三次",
	"额外", "反击", "援助", "追击", "追加", "连击", "被动",
	"觉醒", "RANK", "Rank",
}

// t260SentenceVeto 锚点整句禁用词（主目标分流/强化形态）。
var t260SentenceVeto = []string{"主目标外", "强化"}

// LaterClassNamePctFor 按语法类返回某 (id, level) 的唯一伤害锚点百分数。
// ok=false = 不接管。调用方必须只在 Lookup 的 whyNoPrimaryClause 门内使用。
func LaterClassNamePctFor(id, level int32) (float64, bool) {
	raw, ok := DescFor(id, level)
	if !ok || strings.TrimSpace(raw) == "" {
		return 0, false
	}
	stripped := strings.TrimSpace(StripMarkup(raw))
	if stripped == "" {
		return 0, false
	}
	matches := primaryPctRe.FindAllStringSubmatch(stripped, -1)
	if len(matches) != 1 {
		return 0, false
	}
	anchor := matches[0][0]
	sent := sentenceOfAnchorT188(stripped, anchor)
	if strings.TrimSpace(sent) == "" {
		return 0, false
	}
	// LATE_BASE_ANCHOR 类判据（t259 §2）：锚点句**不是首句**，且首句是「可用性/冷却」句。
	// 首句就得锚的 markup-split 类归 t188 的审计域，本类规则不接管 ⇒ 不影响既有 ledger 分母。
	sents := splitSentT188(stripped)
	idx := -1
	for i, s := range sents {
		if s == sent {
			idx = i
			break
		}
	}
	if idx < 1 {
		return 0, false
	}
	head := stripStateSpansT188(sents[0])
	if !strings.Contains(head, "才能使用") && !strings.Contains(head, "冷却") {
		return 0, false
	}
	prose := stripStateSpansT188(sent)
	for _, veto := range t260SentenceVeto {
		if strings.Contains(prose, veto) {
			return 0, false
		}
	}
	clause := clauseOfAnchorT188(sent, anchor)
	clauseProse := stripStateSpansT188(clause)
	for _, veto := range t260ClauseVeto {
		if strings.Contains(clauseProse, veto) {
			return 0, false
		}
	}
	v, err := strconv.ParseFloat(matches[0][1], 64)
	if err != nil || v <= 0 || v > 1000 {
		return 0, false
	}
	return v, true
}
