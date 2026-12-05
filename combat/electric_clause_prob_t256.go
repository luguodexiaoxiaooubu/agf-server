package combat

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// t256：按**原文子句**给具名状态（电击/眩晕）定概率。
//
// 根因：ActiveBuffSpecsForSkill → parseActiveProbabilities 只解析「主动段」（第一个换行之前），
// 被动技能没有主动段 ⇒ 概率数组恒为 100，于是
//   15007682「有 75% 的概率造成〈电击〉」变成无条件必挂（实测：概率门恒 false 仍挂 50000331）；
//   15003403「有 75/85/100% 的概率对目标造成〈眩晕〉和〈电击〉状态」的概率也来自主动段，
//   与眩晕/电击两条状态没有逐状态绑定。
//
// 修复：以合法级精确原文为基础，找出**含该状态名**的子句，只取该子句内「N% 的概率」，
// 写回 spec.Probability。子句内没有概率就当 100（原文确实无概率句）。不跨子句借概率。

// 只覆盖本批原文里被点名在两个状态上的技能；其余状态沿用既有口径（不扩大适用范围）。
var t256StateNames = map[int32]string{
	50000331: "电击",
	50000201: "眩晕",
}

var (
	reT256Split = regexp.MustCompile("[，,；;。\\n]")
	reT256Prob  = regexp.MustCompile("([0-9]+(?:\\.[0-9]+)?)\\s*%\\s*的?\\s*(?:概率|几率|机率)")
	t256Cache   sync.Map
)

// t256ClauseProbability 返回「含该状态名的子句」里的概率；ok=false 表示原文没有把这个状态
// 写进任何子句（此时调用方保持既有概率，不猜）。
func t256ClauseProbability(overviewID, level int32, stateName string) (int32, bool) {
	if stateName == "" {
		return 0, false
	}
	text := t256ExactText(overviewID, level)
	if text == "" {
		return 0, false
	}
	key := overviewID*100 + level
	cacheKey := strconv.Itoa(int(key)) + "/" + stateName
	if v, ok := t256Cache.Load(cacheKey); ok {
		p, _ := v.(int32)
		return p, p > 0
	}
	for _, clause := range reT256Split.Split(text, -1) {
		if !strings.Contains(clause, stateName) {
			continue
		}
		if m := reT256Prob.FindStringSubmatch(clause); m != nil {
			if f, err := strconv.ParseFloat(m[1], 64); err == nil {
				if f < 0 {
					f = 0
				}
				if f > 100 {
					f = 100
				}
				p := int32(f + 0.5)
				t256Cache.Store(cacheKey, p)
				return p, true
			}
		}
		// 子句里有该状态名但没有概率句 ⇒ 原文就是必定施加
		t256Cache.Store(cacheKey, int32(100))
		return 100, true
	}
	return 0, false
}

// t256ApplyStateClauseProbability 把句级概率写到对应 spec 上（只动 Probability）。
func t256ApplyStateClauseProbability(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	for i := range specs {
		name, ok := t256StateNames[specs[i].StateID]
		if !ok {
			continue
		}
		if p, found := t256ClauseProbability(overviewID, level, name); found {
			specs[i].Probability = p
		}
	}
	return specs
}

// t256ExactText 取合法级精确原文（t144 唯一取源口；无原文返回空，不做 near 回落）。
func t256ExactText(overviewID, level int32) string {
	out := ""
	for _, s := range t12SkillTexts(overviewID, level) {
		if strings.TrimSpace(s) != "" {
			out = s
			break
		}
	}
	return out
}
