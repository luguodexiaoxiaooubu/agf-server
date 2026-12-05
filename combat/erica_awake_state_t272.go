package combat

import (
	"regexp"
	"strconv"
	"strings"

	"server/skilltext"
)

// t272：艾莉卡觉醒技能 15002704「陨石爆破」两状态语义恢复（t270 裁决 O2-a / O2-b / O2-c）。
//
// 背景：15002704 是 15002703 的 3 阶觉醒替换（AwakeData_Xls 159 mainNum=[15002703,15002704]），
// 生产可达（handler/growth.go 4013 改写 + storage/ag_awake_normalize.go 幂等回放 + game/squad.go 装配）。
//
// 原文（I18nData_Xls.lua:22086-22091，lv1..lv6 全部同构）：
//
//	对全体敌方目标造成 <颜色> N% </颜色> 攻击力的伤害，有 <颜色> M% </颜色> 的概率对目标造成〈技能干扰〉状态，
//	持续 <颜色> 2 </颜色> 回合；为自身赋予〈速度上升〉状态，持续 <颜色> 1 </颜色> 回合。
//
// 与现行实现的差异（均已实测）：
//  1. 技能干扰被挂到**施法者自己**：Desc2 只有 itemshow，没有宿主字段，非 debuff ⇒ 兜底挂施法者。
//     原文是「对目标造成」⇒ 宿主应为**敌方目标**，并接入既有抵抗门（-2 飘字）。
//  2. 技能干扰持续 **1 -> 2**（O2-b）。
//  3. 速度上升概率沿用了干扰句的 M%（60/65/75）⇒ 原文该分句**没有百分比**，应为 **100**（O2-c）。
//
// 边界（t270 §3 硬约束，逐条对应）：
//   - 技能干扰的概率矩阵 **60/60/65/65/75/75 保持不动**（O2-a/b 不改概率），本文件只与原文对账、不写回；
//   - 速度的 100 **不得**写回干扰，两条严格按**各自状态名所在的语义段**绑定，互不借用；
//   - 代表状态 ID 不切换（干扰仍 40901202、速度仍 40102114）；速度宿主仍是自身；速度时长仍 1；
//   - 超等级（DescFor 无精确等级原文）/原文歧义 ⇒ fail-open 保旧值；名单置空 ⇒ 整批回滚，无 env 开关；
//   - 不改 batch8_state_t248.go（排程冻结），不动 15002703 / 15000604 / 15003703 / t265 名单 / 04 变体族。

// ericaAwakeProbMode 概率来源策略。
type ericaAwakeProbMode int

const (
	ericaProbKeepBase ericaAwakeProbMode = iota // 保持基础解析值（只与原文对账，不写回）
	ericaProbFromText                           // 取本状态语义段的概率（段内无 % ⇒ 100）
)

// ericaAwakeDurMode 时长来源策略。
type ericaAwakeDurMode int

const (
	ericaDurKeepBase ericaAwakeDurMode = iota // 保持基础解析值（只与原文对账）
	ericaDurFromText                          // 取本状态语义段的「持续 N 回合」
)

// ericaAwakeStateRule 一个 itemshow 条目的原文绑定策略。
type ericaAwakeStateRule struct {
	RouteEnemy bool // true ⇒ IsDebuff=true（敌方 liveTargets + 抵抗门），仅当原文段不是「自身」宿主
	ProbMode   ericaAwakeProbMode
	DurMode    ericaAwakeDurMode
}

// ericaAwakeStates 名单：技能 → itemshow → 策略。清空即回滚。
var ericaAwakeStates = map[int32]map[int32]ericaAwakeStateRule{
	15002704: {
		// 50999611 → 40901202 技能干扰：翻敌方宿主 + 时长取原文 2；概率保持原文矩阵（不写 100）。
		50999611: {RouteEnemy: true, ProbMode: ericaProbKeepBase, DurMode: ericaDurFromText},
		// 50999009 → 40102114 速度上升：概率取原文语义段（无 % ⇒ 100）；时长/宿主保持现状。
		50999009: {RouteEnemy: false, ProbMode: ericaProbFromText, DurMode: ericaDurKeepBase},
	},
}

var (
	reEricaPct = regexp.MustCompile("([0-9]+(?:\\.[0-9]+)?)\\s*%")
	// 原文把数字包在富文本里（持续<color=#c70016> 2 </color>回合），所以数字两侧都允许夹标签。
	reEricaDur = regexp.MustCompile("持续(?:\\s*<[^>]*>)*\\s*([0-9]+)(?:\\s*<[^>]*>)*\\s*回合")
)

// ericaAwakeSegments 把原文切成**最小语义段**：句号/分号切句，逗号切分句，换行也算边界。
//
// 15002704 的干扰句是一整句：「…对全体敌方目标造成 104.9% 攻击力的伤害，有 60% 的概率对目标造成
// 〈技能干扰〉状态，持续 2 回合」——同一句里同时有**伤害 %** 与**状态 %**。所以绑定不能停在句级：
// 先定位「含状态名的那一小段」，再向后并到第一个含「持续」的小段，得到的窗口才是该状态自己的字段范围
// （伤害段被排除在外，天然杜绝「拿伤害 % 当状态概率」）。
func ericaAwakeSegments(text string) []string {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == '。' || r == '；' || r == ';' || r == '，' || r == '\n'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if s := strings.TrimSpace(f); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// EricaAwakeBinding 一个状态在**自己语义段窗口**内的原文绑定结果。
type EricaAwakeBinding struct {
	Clause   string // 命中的语义段窗口（调试/告警用）
	Prob     int32  // 窗口内唯一百分比；无百分比 ⇒ 100
	ProbOK   bool   // 状态名唯一且窗口内百分比数量 ∈ {0,1}
	Dur      int32  // 窗口内唯一「持续 N 回合」
	DurOK    bool
	SelfHost bool // 窗口是「为自身/自身获得」形式；否则视为敌方目标
}

// EricaAwakeBindingFromText 从主动段原文按状态名取该状态自己语义段的概率与时长。
//
// 规则：
//  1. 含状态名且不含「提高至」的语义段必须**恰好一个**（0 个或 ≥2 个 ⇒ 判歧义，整条 fail-open）；
//  2. 从该段向后并到第一个含「持续」的段（最多再看 2 段，防止跨到下一个状态那句）；
//  3. 窗口内百分比数量：0 个 ⇒ 100；1 个 ⇒ 该值；≥2 个 ⇒ 判歧义；
//  4. 窗口内「持续 N 回合」必须**恰好一个**且 1 ≤ N ≤ 20，否则判歧义；
//  5. 宿主：窗口含「自身」⇒ 自身宿主；否则视为敌方目标（本任务只用于「不许把自身状态翻成敌方」这一防御判断）。
func EricaAwakeBindingFromText(text, stateName string) EricaAwakeBinding {
	var out EricaAwakeBinding
	name := strings.TrimSpace(stateName)
	if name == "" {
		return out
	}
	segs := ericaAwakeSegments(text)
	idx, hits := -1, 0
	for i, s := range segs {
		if !strings.Contains(s, name) || strings.Contains(s, "提高至") {
			continue
		}
		idx, hits = i, hits+1
	}
	if hits != 1 || idx < 0 {
		return out
	}
	end := idx
	for end < len(segs) && !strings.Contains(segs[end], "持续") && end-idx < 2 {
		end++
	}
	if end >= len(segs) {
		end = len(segs) - 1
	}
	out.Clause = strings.Join(segs[idx:end+1], "，")
	out.SelfHost = strings.Contains(out.Clause, "自身")
	switch pcts := reEricaPct.FindAllStringSubmatch(out.Clause, -1); len(pcts) {
	case 0:
		out.Prob = 100
		out.ProbOK = true
	case 1:
		if v, err := strconv.ParseFloat(pcts[0][1], 64); err == nil && v > 0 && v <= 100 {
			out.Prob = int32(v + 0.5)
			out.ProbOK = true
		}
	}
	durs := reEricaDur.FindAllStringSubmatch(out.Clause, -1)
	if len(durs) == 1 {
		if n, err := strconv.Atoi(durs[0][1]); err == nil && n >= 1 && n <= 20 {
			out.Dur = int32(n)
			out.DurOK = true
		}
	}
	return out
}

// ericaAwakeApplyStateGates 静态门：按原文语义段写 IsDebuff / Probability / Duration。
//
// 只写这三个字段；StateID / HasMods / 目标池 / 段表一概不碰。名单为空或无精确等级原文即原样返回。
func ericaAwakeApplyStateGates(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	rules := ericaAwakeStates[overviewID]
	if len(rules) == 0 || len(specs) == 0 {
		return specs
	}
	text, ok := skilltext.DescFor(overviewID, level)
	if !ok || strings.TrimSpace(text) == "" {
		batch8ProbWarnOnce("t272-text-failopen", overviewID, level, "无精确等级原文，保旧值")
		return specs
	}
	for i := range specs {
		rule, listed := rules[specs[i].ItemShowID]
		if !listed {
			continue
		}
		name := batch8StateNameForItemshow(specs[i].ItemShowID)
		if name == "" {
			batch8ProbWarnOnce("t272-name-failopen", overviewID, level, "itemshow 名称缺失，保旧值")
			continue
		}
		got := EricaAwakeBindingFromText(text, name)
		if !got.ProbOK || !got.DurOK {
			// 告警 key 带状态名：同一 level 两个状态各自可告警一次，不被去重吞掉。
			batch8ProbWarnOnce("t272-clause-"+name, overviewID, level, "状态="+name+" 语义段绑定不唯一，保旧值")
			continue
		}
		if rule.RouteEnemy {
			if got.SelfHost {
				// 防御性：原文若是「自身」宿主，绝不翻成敌方（本技能不是，但防止名单误扩）。
				batch8ProbWarnOnce("t272-host-guard", overviewID, level, "状态="+name+" 原文为自身宿主，保持旧宿主")
			} else {
				specs[i].IsDebuff = true
			}
		}
		switch rule.ProbMode {
		case ericaProbFromText:
			specs[i].Probability = got.Prob
		case ericaProbKeepBase:
			if got.Prob != specs[i].Probability {
				batch8ProbWarnOnce("t272-prob-divergence", overviewID, level,
					"状态="+name+" 原文概率与基础解析不一致，保持基础值")
			}
		}
		if rule.DurMode == ericaDurFromText {
			specs[i].Duration = got.Dur
		} else if got.Dur != specs[i].Duration {
			batch8ProbWarnOnce("t272-dur-divergence", overviewID, level,
				"状态="+name+" 原文时长与基础解析不一致，保持基础值")
		}
	}
	return specs
}
