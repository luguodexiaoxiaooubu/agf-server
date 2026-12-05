package combat

import (
	"regexp"
	"strconv"
	"strings"

	"server/config"
	"server/skilltext"
)

// t327：Desc2 的 itemshow 必须先按 BuffstateData.buffItemShow 反查到**真实 state**，
// 展示 id 不得被当作状态 id 建 spec；概率按「状态显示名所在子句」绑定，不得按位置摊派。
//
// 证据（本轮取证）：15005311 L1 原文「…造成〈不可恢复〉，持续 2 回合，造成〈眩晕〉，持续 1 回合，
// 并分别有 70% 的概率对目标造成 2 个〈烧伤〉」——〈不可恢复〉〈眩晕〉无条件，只有〈烧伤〉是 70%；
// BuffstateData 侧 50999602 是 50000201(眩晕) 的 buffItemShow、50999606 是 50000291(不可恢复) 的
// buffItemShow，两者都**不是** BuffstateData 的行 id。

// t327ClauseProbOwned 显式登记本轮允许改概率口径的技能（其余技能位置解析逐字不变）。
var t327ClauseProbOwned = map[int32]bool{
	15005311: true,
	15005312: true,
	15005313: true,
	15005314: true,
	// t216 美（15015611/612/613/614）：同族缺陷——「为自身赋予〈状态命中上升〉状态」子句原文**无**概率词，
	// 位置摊派会把同句「有 N% 的概率忽视偏斜」的 N 贴到它头上（lv5 实测 60）；按状态名所在子句
	// 绑定后该条为 100（无条件）。眩晕概率仍由 t216MeiStunProbOverride 决定（基础 N% + 闩 +40%）。
	15015611: true,
	15015612: true,
	15015613: true,
	15015614: true,
}

var (
	reT327Split = regexp.MustCompile("[，,；;。\\n]")
	reT327Prob  = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*%\s*的?\s*(?:概率|几率|机率)`)
)

// t327ItemshowStateOf 把 Desc2 的 itemshow 反查成真实代表 state。
// 第四个返回值 ok=false 表示 BuffstateData 里**没有任何行**以该 itemshow 为 buffItemShow：
// 这是显式 unknown —— 调用方不得用展示 id 充当状态 id，也不得凭空给概率。
func t327ItemshowStateOf(itemShow int32, want *bool) (int32, bool, bool, bool) {
	mgr := config.GetConfigManager()
	if mgr == nil || itemShow == 0 {
		return 0, false, false, false
	}
	if ids := mgr.BuffStateIDsForItemShow(itemShow); len(ids) == 0 {
		return 0, false, false, false // unknown：无映射
	}
	stateID, isDebuff, hasMods := representativeStateForItemShowWithHint(itemShow, want)
	if stateID == 0 || stateID == itemShow {
		// 代表 id 若等于展示 id，说明反查失败（不得把展示 id 当状态）。
		return 0, false, false, false
	}
	return stateID, isDebuff, hasMods, true
}

// t327ClauseProbability 按「状态显示名所在子句」取概率：
//   - 子句含该名且含「N% 的概率」 ⇒ N；
//   - 子句含该名但**没有**概率句 ⇒ 100（原文无条件，沿用「无概率句即 100」既有口径）；
//   - 名字不在原文任何子句里 ⇒ ok=false（unknown，不改概率、不猜）。
func t327ClauseProbability(plain string, itemShow int32) (int32, bool) {
	name, ok := skilltext.ItemShowName(itemShow)
	if !ok || strings.TrimSpace(name) == "" {
		return 0, false
	}
	name = strings.TrimSpace(name)
	found := false
	for _, clause := range reT327Split.Split(plain, -1) {
		if !strings.Contains(clause, name) {
			continue
		}
		found = true
		if m := reT327Prob.FindStringSubmatch(clause); m != nil {
			v, err := strconv.ParseFloat(m[1], 64)
			if err != nil {
				continue
			}
			if v < 0 {
				v = 0
			}
			if v > 100 {
				v = 100
			}
			return int32(v + 0.5), true
		}
	}
	if found {
		return 100, true
	}
	return 0, false
}
