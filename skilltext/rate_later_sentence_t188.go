package skilltext

import (
	"log"
	"strconv"
	"strings"
	"sync"
)

// t188：后句/ markup-split 伤害锚点接管（G1：F1+F2，109 行 → 97 个 (id,level) 对）。
//
// 背景（已证实，见 docs/analysis/complete_skill_repair_v2/later_sentence_formula/REPORT_T188.md）：
//   - 97 个 (id,level) 的 Lookup 原因清一色 no_primary_clause（诊断 TestDiagT188LookupReasons 全量打印）；
//   - 主因是原文 color markup 把「造成」与数字切开（造成<color> N% </color>攻击力），
//     严格锚点 primaryPctRe 要求造成后只隔空白/白名单连词 ⇒ 0 命中 ⇒ fail-open 到槽位默认；
//   - 去 markup 后的 stripped 文本里，这 97 对各自恰好只有一个「造成 N%（自身）攻击力」锚点。
//
// 纪律（与 t261 白名单同构，但本规则是 16-ID 审计域内的真规则，不是 97 个硬编码值）：
//   1. 只读 DescFor 精确等级原文，不猜、不近填、不跨级回落；
//   2. 只在 Lookup 的 reason == whyNoPrimaryClause 门内被调用，其它拒用原因
//      （条件句/多值歧义/主目标分流/生命值混合/强化形态/越界）一律不碰；
//   3. rates/why 两张映射保持严格解析原样（建表不变），运行期删名单即回滚；
//   4. 被动红线（config applyTextDamageRate 的 IsPassive 闸）由下游守，本层只给解析值；
//      被动 42 对在生产不生效，见 REMAINING_T188.csv（owner：被动/生命周期轴）。
//
// 混合与条件余项（不吞、不放宽，原样留痕）：
//   - 15017803 攻击力+自身最大生命值混合：只取攻击力分量，maxHP 分量无字段 → REMAINING；
//   - 15007403 受损增幅（每损失1%生命+0.5%）、15014304 条件增幅（按最大生命比最高+150%）：
//     只取无条件基值，增幅部分无消费者 → REMAINING；
//   - 15020102/105/106、15000302 的伤害句位于被事件触发的子攻击块内（「延时爆弹」/「爆裂赋能炮」）：
//     触发门归生命周期轴，本层只给触发后那次伤害的数值；事件门本身不接管。

// laterSentenceScopeT188 是审计域：A_self_later_damage + A_self_named_later_damage 的 16 个技能。
// 域外 ID 一律返回 false（B 组跨技能具名/D/E 组不在本任务）。
var laterSentenceScopeT188 = map[int32]bool{
	15000302: true, 15002104: true, 15005302: true, 15007302: true,
	15007304: true, 15007403: true, 15014304: true, 15016203: true,
	// B03-G04 续接：15007311（专武+1 赋性）与 15007304 逐字同构，只有数值不同；
	// 具名追加的伤害倍率必须与 7304 走同一「后句唯一锚」解析，不另建数值表。
	15007311: true,
	// B03-G04（t23）：菖蒲专武 10/20/30 级同构，逐档数值仍由同一「后句唯一锚」解析。
	15007312: true, 15007313: true, 15007314: true,
	15016204: true, 15017803: true, 15020102: true, 15020105: true,
	15020106: true, 15021703: true, 15021705: true, 15021706: true,
}

// laterClauseVetoT188：锚点所在分句（按 ，/、切）含任一词 ⇒ 该次伤害本身有条件/概率门，不接管。
var laterClauseVetoT188 = []string{
	"若", "如果", "当", "每", "随机", "概率", "需要", "处于", "只有", "除非",
}

// laterSentenceVetoT188：锚点所在整句（去状态括号后）含任一词 ⇒ 主目标分流/强化形态 territory。
// 状态名不算：〈不可强化〉是 state token（15020102 系），而「强化为…」才是伤害形态变化。
// 实现上先剥掉全部〈…〉再判（stripStateSpansT188），注与 t261「markup 不是内容」同理。
var laterSentenceVetoT188 = []string{
	"主目标外", "强化",
}

// laterHybridMarkerT188：锚分句含自身最大生命值 ⇒ 攻击力+生命混合伤害，只取攻击力分量。
const laterHybridMarkerT188 = "自身最大生命值"

// rateLaterT188Logged 让每个 (id, level) 的接管只落一条日志。
var rateLaterT188Logged sync.Map

func logRateLaterT188(id, level int32, pct float64, hybrid bool) {
	key := int64(id)*1000 + int64(level)
	if _, loaded := rateLaterT188Logged.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	extra := ""
	if hybrid {
		extra = "（混合伤害：只取攻击力分量，maxHP 分量无字段，见 REMAINING_T188）"
	}
	log.Printf("[SkillText] t188 后句锚点接管 id=%d lv=%d pct=%.1f%%（stripped 唯一锚，no_primary_clause 门）%s",
		id, level, pct, extra)
}

// LaterSentencePctFor 返回某 (id, level) 后句/ markup-split 唯一伤害锚点的百分数。
// ok=false = 不接管（域外/无锚/多锚/锚句有条件/越界）。调用方必须只在
// Lookup 的 whyNoPrimaryClause 门内使用（见 rates.go）。
func LaterSentencePctFor(id, level int32) (float64, bool) {
	if !laterSentenceScopeT188[id] {
		return 0, false
	}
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
		// 0 = 后句也无锚（F8 类）；>1 = 多值歧义，一律不猜。
		return 0, false
	}
	anchor := matches[0][0]
	sent := sentenceOfAnchorT188(stripped, anchor)
	prose := stripStateSpansT188(sent)
	for _, veto := range laterSentenceVetoT188 {
		if strings.Contains(prose, veto) {
			return 0, false
		}
	}
	clause := clauseOfAnchorT188(sent, anchor)
	clauseProse := stripStateSpansT188(clause)
	for _, veto := range laterClauseVetoT188 {
		if strings.Contains(clauseProse, veto) {
			return 0, false
		}
	}
	v, err := strconv.ParseFloat(matches[0][1], 64)
	if err != nil {
		return 0, false
	}
	if v <= 0 || v > 1000 {
		return 0, false
	}
	return v, true
}

// LaterSentenceHybridFor 报告该 (id, level) 的锚分句是否为攻击力+生命混合。
// 混合时 LaterSentencePctFor 仍返回攻击力分量；本函数供台账/测试断言余项。
func LaterSentenceHybridFor(id, level int32) bool {
	if !laterSentenceScopeT188[id] {
		return false
	}
	raw, ok := DescFor(id, level)
	if !ok {
		return false
	}
	stripped := strings.TrimSpace(StripMarkup(raw))
	matches := primaryPctRe.FindAllStringSubmatch(stripped, -1)
	if len(matches) != 1 {
		return false
	}
	sent := sentenceOfAnchorT188(stripped, matches[0][0])
	return strings.Contains(clauseOfAnchorT188(sent, matches[0][0]), laterHybridMarkerT188)
}

// sentenceOfAnchorT188 取 stripped 文本中包含锚点的整句（按 。/；/换行切）。
func sentenceOfAnchorT188(stripped, anchor string) string {
	for _, s := range splitSentT188(stripped) {
		if strings.Contains(s, anchor) {
			return s
		}
	}
	return ""
}

// clauseOfAnchorT188 取锚句中包含锚点的分句（按 ，/、/；切；逗号不跨条件）。
func clauseOfAnchorT188(sent, anchor string) string {
	fields := strings.FieldsFunc(sent, func(r rune) bool {
		return r == '，' || r == '、' || r == '；'
	})
	for _, f := range fields {
		if strings.Contains(f, anchor) {
			return f
		}
	}
	return sent
}

// stripStateSpansT188 删掉全部〈…〉状态括号（状态名不是散文条件/形态词）。
// 无右括号时不删（宁可误拦，不可误放）。
func stripStateSpansT188(s string) string {
	var b strings.Builder
	rest := s
	for {
		i := strings.Index(rest, "〈")
		if i < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		rest = rest[i+len("〈"):]
		if j := strings.Index(rest, "〉"); j >= 0 {
			rest = rest[j+len("〉"):]
		} else {
			b.WriteString("〈")
			b.WriteString(rest)
			break
		}
	}
	return b.String()
}

func splitSentT188(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == '。' || r == '；' || r == '\n'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if strings.TrimSpace(f) != "" {
			out = append(out, f)
		}
	}
	return out
}
