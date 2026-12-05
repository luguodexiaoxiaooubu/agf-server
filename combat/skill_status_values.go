package combat

// status-numerics lane：多状态 / 多子句的状态概率与持续回合数值恢复。
//
// 根因：通用解析按「百分号个数 == Desc2 条数」或「单值广播」取值，一旦主动段里
// 混入伤害百分比（15005311 L1 的 95.4%、15008303 L1 的 133.6%）或同一技能多个
// 状态各有各的子句（15005311 三状态、15003403 眩晕+电击共用一句），位置摊派即错：
// 无条件状态被读成 100（对）但有条件状态也被读成 100（错，烧伤应为 70/80），
// 单状态技能则因伤害百分号污染整体回落 100（15008303 L1-L4 应为 75/75/85/85）。
//
// 修复：仅对下表登记技能，按「状态显示名（ItemshowData.name）所在子句」绑定：
// 概率只认子句内「N% 的概率/几率/机率」，持续只认向前就近子句的「持续N回合」。
// 子句有名无概率 ⇒ 100（沿用无概率句口径）；状态名不在原文任何子句 ⇒ 保持既有值。
// 非登记技能逐字走既有通道，本文件不碰（t338 的 43 格单 spec 白名单也不在此登记）。
//
// 取数通道：SkillOverviewConfig.ActiveDescForExactParse（合法级精确原文）唯一入口；
// 取不到精确原文即 fail-closed，保持既有 spec（不做 near 借用，不跨技能绑定）。
import (
	"regexp"
	"strconv"
	"strings"

	"server/config"
	"server/skilltext"
)

// statusNumericsClauseOwned 允许改概率/持续口径的技能（其余逐字走既有通道）。
var statusNumericsClauseOwned = map[int32]bool{
	// 主动全体攻击上升与复归后另掷骰的被动状态分别取原文。
	15000408: true,
	15000409: true,
	15000410: true,
	// 15005311 华光开屏（帕芙妮丝）：不可恢复 d2 + 眩晕 d1 无条件，烧伤×2 d2 概率 70/70/70/80/80/80。
	// EW10/20/30（15005312..14）同构，一并走子句绑定，防止烧伤概率串染到无条件〈不可恢复〉。
	15005303: true,
	15005304: true,
	15005311: true,
	15005312: true,
	15005313: true,
	15005314: true,
	// 猎犬蕾拉 S1：自身〈速度上升〉1t 无条件 100%，不被追击 35..50% 概率串染。
	15000201: true,
	// 玛奇 S1：〈不可恢复〉2t 基础概率 35..50%，不被「概率提升 25%」串染。
	15011301: true,
	// 薇拉 S3：全队〈防御力上升〉1t 无条件 100%，不被挑衅 40..50% 概率串染。
	15015703: true,
	// 娜娜因 S2/觉醒：主动段全部减益与防护罩持续 2 回合。
	15017802: true,
	15017804: true,
	// SP 蕾拉 S3：〈不屈〉1 回合 + 全队〈速度上升〉2 回合。
	15021506: true,
	15021507: true,
	15021509: true,
	// 绀紫之心 S3/觉醒：自身〈速度上升〉持续 2 回合（100%）。
	15405103: true,
	15405104: true,
	// 15003403 赤罂连刺（红骑士）：眩晕+电击共用一句，概率 75/75/75/85/85/100/100，持续 1。
	15003403: true,
	// 15008303 终结快攻（锋拳莉迪亚）：不可恢复单状态，概率 75/75/85/85/100/100，持续 1。
	15008303: true,
	// 敌方抗性下降有概率，自身抗性上升恒定授予。
	15010802: true,
	// 黑狐的不可恢复按原文持续 2 回合。
	15019106: true,
	15019110: true,
	// 矫若游龙可用时的净化概率属于回合开始被动。主动状态按各自原句取值。
	15021811: true,
	15021812: true,
	15021813: true,
	15021814: true,
	// 击杀回能的概率不适用于不可强化和不可恢复。
	15400111: true,
	15400112: true,
	15400113: true,
	15400114: true,
	// 手雷的速度下降和束缚使用各自明示的概率与时长。
	15401302: true,
	15401311: true,
	15401312: true,
	15401313: true,
	15401314: true,
}

var (
	statusNumericsProbRe  = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*%\s*的?\s*(?:概率|几率|机率)`)
	statusNumericsRaiseRe = regexp.MustCompile(`(?:概率|几率|机率)\s*(?:提升|提高|增加|\+|＋)\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
	statusNumericsDurRe   = regexp.MustCompile(`持续\s*([0-9]+)\s*个?回合`)
)

// StatusNumericsClauseProbability 返回「含该状态名的子句」里的状态概率。
// plain 须是已去富文本标签的精确原文。ok=false 表示状态名不在原文任何子句里
// （调用方保持既有值，不猜）；子句有名无概率句 ⇒ 100（原文无条件）。
func StatusNumericsClauseProbability(plain, stateName string) (int32, bool) {
	name := strings.TrimSpace(stateName)
	if name == "" || plain == "" {
		return 0, false
	}
	raises := map[string]bool{}
	for _, m := range statusNumericsRaiseRe.FindAllStringSubmatch(plain, -1) {
		raises[m[1]] = true
	}
	found := false
	for _, clause := range strings.FieldsFunc(plain, statusNumericsIsClauseSep) {
		if !strings.Contains(clause, name) {
			continue
		}
		found = true
		for _, m := range statusNumericsProbRe.FindAllStringSubmatch(clause, -1) {
			if raises[m[1]] {
				// 「概率提升 N%」是条件追加门，不是基础概率。
				continue
			}
			v, err := strconv.ParseFloat(m[1], 64)
			if err != nil {
				continue
			}
			return statusNumericsClampProb(v), true
		}
	}
	if found {
		return 100, true
	}
	return 0, false
}

func statusNumericsIsClauseSep(r rune) bool {
	switch r {
	case '，', ',', '；', ';', '。', '\n':
		return true
	}
	return false
}

func statusNumericsClampProb(v float64) int32 {
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return int32(v + 0.5)
}

// StatusNumericsDurationMap 按「持续子句向前就近绑定同句最近状态名」抽持续回合。
// 只看主动段（首个换行之前）；句内按逗号切分，含「持续N回合」且无状态名的分段
// 写给它之前最近出现的状态名（单名 1:1，多名共用一句如 15003403 则广播）。
// 抽不到的状态名不在 map 里（调用方保持既有持续，不发明）。
func StatusNumericsDurationMap(desc string, stateNames []string) map[string]int32 {
	out := map[string]int32{}
	if desc == "" || len(stateNames) == 0 {
		return out
	}
	clean := skilltext.StripMarkup(desc)
	active := clean
	if i := strings.Index(active, "\n"); i >= 0 {
		active = active[:i]
	}
	var names []string
	for _, n := range stateNames {
		if t := strings.TrimSpace(n); t != "" {
			names = append(names, t)
		}
	}
	if len(names) == 0 {
		return out
	}
	for _, sent := range strings.FieldsFunc(active, func(r rune) bool {
		return r == '。' || r == '；' || r == '\n'
	}) {
		var pending []string
		flush := func(seg string) {
			var hit []string
			for _, n := range names {
				if strings.Contains(seg, n) {
					hit = append(hit, n)
				}
			}
			if len(hit) > 0 {
				pending = hit
			}
			ms := statusNumericsDurRe.FindAllStringSubmatch(seg, -1)
			if len(ms) == 0 || len(pending) == 0 {
				return
			}
			if len(ms) == 1 {
				if v, err := strconv.ParseInt(ms[0][1], 10, 32); err == nil && v > 0 {
					if v > 10 {
						v = 10
					}
					for _, n := range pending {
						out[n] = int32(v)
					}
				}
				pending = nil
				return
			}
			for i := 0; i < len(ms) && i < len(pending); i++ {
				if v, err := strconv.ParseInt(ms[i][1], 10, 32); err == nil && v > 0 {
					if v > 10 {
						v = 10
					}
					out[pending[i]] = int32(v)
				}
			}
			pending = nil
		}
		for _, seg := range strings.FieldsFunc(sent, func(r rune) bool {
			return r == '，' || r == ',' || r == '、'
		}) {
			flush(seg)
		}
	}
	return out
}

// StatusNumericsApplyBindings 把子句绑定的概率与持续写回 spec（主控接线用）。
// 非登记技能、无精确原文、名字查不到的条目一律保持原值。
func StatusNumericsApplyBindings(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if !statusNumericsClauseOwned[overviewID] || len(specs) == 0 {
		return specs
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return specs
	}
	ov, ok := mgr.GetSkillOverview(overviewID)
	if !ok || ov == nil {
		return specs
	}
	desc := ov.ActiveDescForExactParse(level)
	if desc == "" {
		return specs
	}
	// Itemshow 使用“状态抗性”，技能描述也使用“状态抵抗”。
	desc = strings.ReplaceAll(desc, "状态抗性", "状态抵抗")
	active, _, _ := strings.Cut(strings.ReplaceAll(desc, "\\n", "\n"), "\n")
	plain := skilltext.StripMarkup(active)
	names := make([]string, len(specs))
	for i, sp := range specs {
		if show, ok := mgr.GetItemShow(sp.ItemShowID); ok && show != nil {
			names[i] = strings.ReplaceAll(strings.TrimSpace(show.Name), "状态抗性", "状态抵抗")
		}
	}
	var uniq []string
	seen := map[string]bool{}
	for _, n := range names {
		if n != "" && !seen[n] {
			seen[n] = true
			uniq = append(uniq, n)
		}
	}
	durMap := StatusNumericsDurationMap(active, uniq)
	for i := range specs {
		t := names[i]
		if t == "" {
			continue
		}
		if p, okp := StatusNumericsClauseProbability(plain, t); okp {
			specs[i].Probability = p
		}
		if d, okd := durMap[t]; okd {
			specs[i].Duration = d
		}
	}
	return specs
}
