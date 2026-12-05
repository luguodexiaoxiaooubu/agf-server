package combat

import (
	"regexp"
	"strings"
	"sync"
)

// t238：敌人技能原文里「N% 自身最大生命值 / N% 攻击力」的**明确比例护盾**取值。
//
// 背景：配表没有护盾系数列，ShieldAmountForSkill 原先一律 0（日志「配表无系数列；状态照挂，盾量 0」）。
// 但不少 cell 的原文本身写清了基准与比值（例：
//   15006812/15006813「为除自身外的己方目标赋予 8% 自身最大生命值的〈防护罩〉状态」；
//   15001506「赋予自身 60% 攻击力的〈防护罩〉状态」），
// 这类必须按原文公式落地，不能继续记 unknown。
//
// 只认「比例 + 明确基准 + 紧邻护盾名」的完整锚点；只有基准没有比值（如「根据自身攻击力决定防护罩效果量」）的
// 仍然返回 ok=false，由调用方保持 0 并记 unknown（不造值）。

// t238MaxShieldPct 只接受 ≤100% 的比例：>100% 的样本（15012911 800%、15015704 600% 等）
// 在原文里属未证语义（可能是另一个数值语义），按 unknown 保持 0，不并入本通道。
const t238MaxShieldPct = 100.0

var (
	reT238ShieldMaxHP = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*%\s*自身(?:最大)?生命值的〈?防护罩(?:状态)?〉?`)
	reT238ShieldAtk   = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*%\s*攻击力的?〈?防护罩(?:状态)?〉?`)
	reT238ShieldWord  = regexp.MustCompile(`护盾|防护罩`)
)

// t238CondMarkers 表示「该护盾由条件/事件/目标选择规则决定」，其数值不能由本通道直接当无条件系数使用。
//
// t244 根因：t238 初版把整段原文拼接后匹配，既忽略条件子句（15001601「受到攻击时…生命比例最低友方获得
// 15% 自身最大生命值的〈防护罩〉」本由 t67 文本通道按 0.15×MaxHP 单独生产），又把百分比当分数直接相乘
// （15 × 200000 = 3,000,000，而正确是 0.15 × 200000 = 30,000），造成 T289 出现大量未预期非零样本。
var t238CondMarkers = []string{"若", "如果", "当", "时", "低于", "高于", "概率", "触发", "每回合", "受到", "被",
	"行动后", "攻击后", "使用后", "释放后", "之后", "生命比例", "生命值小于", "生命值大于", "仅", "随机", "存在", "己方", "友方", "我方", "全体", "除自身"}

type t238ShieldRatioCached struct {
	ratio float64
	basis shieldBasis
	ok    bool
}

var t238ShieldRatioCache sync.Map // combatSkillTextParseKey -> t238ShieldRatioCached

// t238ShieldTextRatio 从合法级原文取护盾比例与基准；level 必须是合法级（调用方传 sk.SkillLevel）。
// 返回的 ratio 是**分数**（8% ⇒ 0.08），与 ShieldAmountForSkill 的 base×ratio 口径一致。
// 只有「无条件 + 明确比例 + 明确基准 + 紧邻护盾名」才返回 ok；条件子句/目标选择措辞一律 fail-closed。
func t238ShieldTextRatio(overviewID, level int32) (ratio float64, basis shieldBasis, ok bool) {
	key, valid := combatSkillTextKey(overviewID, level)
	if !valid {
		return 0, shieldBasisAtk, false
	}
	if v, hit := t238ShieldRatioCache.Load(key); hit {
		c := v.(t238ShieldRatioCached)
		return c.ratio, c.basis, c.ok
	}
	res := t238ShieldTextRatioUncached(overviewID, level)
	t238ShieldRatioCache.Store(key, res)
	return res.ratio, res.basis, res.ok
}

func t238ShieldTextRatioUncached(overviewID, level int32) t238ShieldRatioCached {
	joined := t238Joined(overviewID, level)
	if joined == "" {
		return t238ShieldRatioCached{0, shieldBasisAtk, false}
	}
	for _, sent := range splitT238Sentences(joined) {
		if !reT238ShieldWord.MatchString(sent) {
			continue
		}
		if t238HasCondMarker(sent) {
			continue
		}
		if m := reT238ShieldAtk.FindStringSubmatch(sent); m != nil {
			if r := parseT12Float(m[1]); r > 0 && r <= t238MaxShieldPct {
				return t238ShieldRatioCached{r / 100.0, shieldBasisAtk, true}
			}
		}
		if m := reT238ShieldMaxHP.FindStringSubmatch(sent); m != nil {
			if r := parseT12Float(m[1]); r > 0 && r <= t238MaxShieldPct {
				return t238ShieldRatioCached{r / 100.0, shieldBasisMaxHP, true}
			}
		}
	}
	return t238ShieldRatioCached{0, shieldBasisAtk, false}
}

// splitT238Sentences 按中文句读切句（保留分隔符所在句），用于把「条件子句」与「给盾子句」分开判定。
func splitT238Sentences(s string) []string {
	out := make([]string, 0, 4)
	cur := make([]rune, 0, len(s))
	for _, r := range s {
		cur = append(cur, r)
		if r == '。' || r == '；' || r == ';' || r == 10 {
			out = append(out, string(cur))
			cur = cur[:0]
		}
	}
	if len(cur) > 0 {
		out = append(out, string(cur))
	}
	return out
}

func t238HasCondMarker(s string) bool {
	for _, m := range t238CondMarkers {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

func parseT12Float(s string) float64 {
	v := 0.0
	seen := false
	scale := 1.0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			if !seen {
				v = v*10 + float64(c-'0')
			} else {
				scale *= 0.1
				v += float64(c-'0') * scale
			}
			continue
		}
		if c == '.' && !seen {
			seen = true
			continue
		}
	}
	return v
}

// t238Joined 拼接该 (id, level) 的 exact-level 原文；非法级或无原文时返回空（调用方 fail-closed）。
func t238Joined(overviewID, level int32) string {
	out := ""
	for _, s := range t12SkillTexts(overviewID, level) {
		out += s
	}
	return out
}
