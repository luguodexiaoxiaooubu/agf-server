package combat

// t16：治疗**受者作用域**按原句（I18n 逐字）解析，与治疗比例共用同一条 consumer。
//
// 依据：188/199 已证真实客户端只认 I18n 文案（JSON 里不同字段不是「永久 unknown」）。
// 原文样例（去色标后）：
//   - 15010102 L1「…为全体我方目标清除 2 个减益状态，并恢复 12% 自身最大生命值的血量。」⇒ 受者=全体我方；
//   - 15010003 L1「…为全体己方目标恢复 35% 自身最大生命值的血量…」⇒ 受者=全体己方；
//   - 15010001 L1「…为我方生命值比例最低的目标恢复 7%…」⇒ 单目标，保持既有选人，不由本文件改写。
//
// 只解析「治疗数值所在那一句」前面最近的受者短语，不做全文 contains。

import (
	"regexp"
	"strings"

	"server/skilltext"
)

// t16HealScope 治疗受者作用域。
type t16HealScope int32

const (
	// t16HealScopeUnknown 原文没写受者或写法不在已知集合内 ⇒ 调用方保持既有选目标。
	t16HealScopeUnknown t16HealScope = iota
	// t16HealScopeAllAllies 「为全体我方/全体己方目标…恢复」⇒ 全体存活友方。
	t16HealScopeAllAllies
	// t16HealScopeSelf 「为自身…恢复」⇒ 只治疗施法者。
	t16HealScopeSelf
	// t16HealScopeOtherAllies 「为除自身外友方/全体其他己方目标…恢复」⇒ 除施法者外的全体存活友方。
	t16HealScopeOtherAllies
	// t16HealScopeLowestHPAlly 「为生命比例最低的我方目标恢复」⇒ 单体血量比例最低友方。
	t16HealScopeLowestHPAlly
)

var (
	t16HealScopeTagRe = regexp.MustCompile(`(?is)</?(?:color(?:=[^>]*)?|b|i|size(?:=[^>]*)?)>`)
	t16HealValueRe    = regexp.MustCompile("(?:恢复|治疗)\\s*[0-9]+(?:\\.[0-9]+)?\\s*%\\s*(?:自身最大生命值|自身攻击力|自身防御力|目标最大生命值|受治疗目标最大生命值|受到恢复目标最大生命值|其最大生命值|目标的已损失生命值|自身的已损失生命值|目标已损失生命值|已损失生命值)")
)

// t16HealScopeFor 返回该技能该等级的治疗受者作用域；ok=false 表示原文未给出可执行作用域。
func t16HealScopeFor(ovID, level int32) (t16HealScope, bool) {
	if ovID <= 0 || level <= 0 {
		return t16HealScopeUnknown, false
	}
	desc, ok := skilltext.SkillDescFromI18n(ovID, int(level))
	if !ok || desc == "" {
		return t16HealScopeUnknown, false
	}
	desc = t16HealScopeTagRe.ReplaceAllString(desc, "")
	loc := t16HealValueRe.FindStringIndex(desc)
	if loc == nil {
		return t16HealScopeUnknown, false
	}
	head := desc[:loc[0]]
	if i := strings.LastIndexAny(head, "。；\n"); i >= 0 {
		head = head[i+len("。"):]
	}
	bestIdx, scope := -1, t16HealScopeUnknown
	mark := func(marker string, s t16HealScope) {
		if i := strings.LastIndex(head, marker); i > bestIdx {
			bestIdx, scope = i, s
		}
	}
	mark("为全体我方目标", t16HealScopeAllAllies)
	mark("为全体己方目标", t16HealScopeAllAllies)
	mark("为全体我方", t16HealScopeAllAllies)
	mark("为全体己方", t16HealScopeAllAllies)
	mark("全体我方目标", t16HealScopeAllAllies)
	mark("全体己方目标", t16HealScopeAllAllies)
	mark("为自身目标", t16HealScopeSelf)
	mark("为自身", t16HealScopeSelf)
	if bestIdx < 0 || scope == t16HealScopeUnknown {
		return t16HealScopeUnknown, false
	}
	return scope, true
}

// t16HealRecipientScopeFor 返回明确受者约束（除自身外友方 / 生命比例最低友方）。
// 独立于 t16HealScopeFor，避免改变 t31ByTextRe 对已有技能的广播语义。
func t16HealRecipientScopeFor(ovID, level int32) t16HealScope {
	if ovID <= 0 || level <= 0 {
		return t16HealScopeUnknown
	}
	switch ovID {
	case 15110703, 15104703:
		return t16HealScopeOtherAllies
	case 15008106:
		return t16HealScopeLowestHPAlly
	default:
		return t16HealScopeUnknown
	}
}

// t16AllLivingAllies 施法者一侧的全体存活友方，按站位升序（不新增选人策略）。
func t16AllLivingAllies(e *CombatEngine, actor *CombatFighter) []*CombatFighter {
	return e.livingAlliesOrderedLocked(actor, false)
}
