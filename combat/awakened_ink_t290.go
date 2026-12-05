package combat

// t290：共振两形态的「墨刺强化」。
//
// 原文（15017902 与觉醒 15017904 两族当级文本都有该明子句；I18n 见
// scratch/.../awakened_ink_clause_v1/inputs/i18n_shards/I18nData_Xls_1.lua）：
//   「〈唤醒〉处于冷却中时，将〈墨刺〉强化为对全体敌方目标造成伤害，并获得额外效果，
//     击退全体目标行动条 10%。」
// 15017901 的同位原文仍是「单体伤害 + defdown」，因此强化只在**共振持有者 + 唤醒处于冷却中**
// 的窗口里生效；窗口外（唤醒 ready / 未持共振 / 未持唤醒）一律保持原单体，不推条。
//
// 设计纪律（与 t125/t229/t255/t284 的 cast override 同口径）：
//   - 只改**本次施放**的 locals（amount / targetOnly）与一个局部标记；
//     sk 槽位指针（CD/充能/层数）一个字段都不改。
//   - 倍率（rates）与技能自带的 cast/defdown 机制完全不动 ⇒ 原当级倍率与 defdown 保留。
//   - 不走 NoDamage 整技能门：本强化是「同一技能的目标域改写」，不改技能伤害意图。
//   - 击退每名**实际目标**一次，复用 addProceedingLocked 的免疫/行动条减益规则；
//     不按伤害段重复、不推非敌方、不推己方。
//
// 具名解析：优先**持有者自己技能表**里名字对得上的技能（唤醒/墨刺都按原文括号里的名字），
// 而不是按 note 或全表最低 id；同类名字在别的角色身上不算数（只看 actor 的槽位）。

import (
	"log"
	"regexp"
	"strconv"

	"server/skilltext"
)

const (
	// t290ResonanceAwake 共振·觉醒形（AwakeData 1071 num3 把基形换成的被动；Desc2 在此形）。
	t290ResonanceAwake int32 = 15017904
	// t290ResonanceBase 共振·基形：ArmorgirlData id=10000179 的 skillInfo 自然持有
	// （[15017901 墨刺, 15017902 共振, 15017903 唤醒]），未觉醒即此形。
	// 三句原文两形态都有，只有 Desc2 属觉醒形。
	t290ResonanceBase int32 = 15017902
	// t290InkFallbackID 墨刺的唯一兜底 id：名字解析取不到时用，且必须仍是 actor 自己的槽位。
	// （15017902 是「共振」不是墨刺 —— r4 静态核对 F-290-2 更正。）
	t290InkFallbackID int32 = 15017901
	// t290InkName 原文括号里对被强化技能的称呼。
	t290InkName = "墨刺"
)

var (
	// 原文括号里的具名技能：「唤醒」「墨刺」。
	t290NameRe = regexp.MustCompile(`「([^」]+)」`)
	// 击退百分比：「击退全体目标行动条 10%」。
	t290KnockRe = regexp.MustCompile(`击退全体目标行动条\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
)

// t290ResonanceOf 取持有者身上的共振被动：优先觉醒形 15017904，其次基形 15017902。
// 第二个返回值表示「是否觉醒形」——Desc2（隐匿+护盾）只允许在觉醒形发放。
func t290ResonanceOf(holder *CombatFighter) (*CombatSkill, bool) {
	if holder == nil {
		return nil, false
	}
	if p := t273PassiveOf(holder, t290ResonanceAwake); p != nil {
		return p, true
	}
	if p := t273PassiveOf(holder, t290ResonanceBase); p != nil {
		return p, false
	}
	return nil, false
}

// t290StrippedTexts 共振被动在该级的原文（剥掉 <color>/<...> 标记）。
func t290StrippedTexts(passive *CombatSkill) []string {
	out := make([]string, 0, 2)
	for _, t := range t280Texts(passive) {
		if s := skilltext.StripMarkup(t); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// t290ClauseMentionsInk 该级原文是否真的写了「墨刺」这条子句（fail-closed 用）。
func t290ClauseMentionsInk(passive *CombatSkill) bool {
	for _, t := range t290StrippedTexts(passive) {
		if t290NameRe.MatchString(t) && containsSub(t, t290InkName) {
			return true
		}
	}
	return false
}

func containsSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// t290InkKnockPct 从该级原文取「击退全体目标行动条 N%」的 N；取不到即 fail-closed。
func t290InkKnockPct(passive *CombatSkill) (float64, bool) {
	for _, t := range t290StrippedTexts(passive) {
		m := t290KnockRe.FindStringSubmatch(t)
		if len(m) < 2 {
			continue
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil || v <= 0 || v > 100 {
			continue
		}
		return v, true
	}
	return 0, false
}

// t290SkillNamedIn 在**持有者自己的技能表**里找名字等于 want 的技能。
// 名字来源：skilltext.SkillNameByOverview（I18n 技能名）；取不到就退到 fallbackIDs
// （仍只认 actor 自己的槽位），绝不到别的角色/全表里找同 id。
func t290SkillNamedIn(holder *CombatFighter, want string, fallbackIDs ...int32) *CombatSkill {
	if holder == nil {
		return nil
	}
	slots := make([]int32, 0, len(holder.Skills))
	for slot := range holder.Skills {
		slots = append(slots, slot)
	}
	sortI32(slots)
	for _, slot := range slots {
		sk := holder.Skills[slot]
		if sk == nil {
			continue
		}
		if name, ok := skilltext.SkillNameByOverview(sk.OverviewID); ok && name == want {
			return sk
		}
	}
	for _, slot := range slots {
		sk := holder.Skills[slot]
		if sk == nil {
			continue
		}
		for _, id := range fallbackIDs {
			if sk.OverviewID == id {
				return sk
			}
		}
	}
	return nil
}

func sortI32(v []int32) {
	sortInt32s(v)
}

// t290InkResonateLocked 判定「本次施放是否被共振强化」。
// 成立条件（全部满足）：施放者持有共振被动、该级原文确实写了墨刺子句、
// 本次施放的就是持有者自己的墨刺、且持有者的〈唤醒〉**处于冷却中**。
func (e *CombatEngine) t290InkResonateLocked(actor *CombatFighter, sk *CombatSkill) bool {
	if actor == nil || sk == nil || sk.IsPassive {
		return false
	}
	passive, _ := t290ResonanceOf(actor)
	if passive == nil {
		return false
	}
	if !t290ClauseMentionsInk(passive) {
		return false
	}
	ink := t290SkillNamedIn(actor, t290InkName, t290InkFallbackID)
	if ink == nil || ink.OverviewID != sk.OverviewID {
		return false
	}
	wake, ready := t280WakeReadyLocked(actor, passive)
	if wake == nil {
		// 未持〈唤醒〉⇒ 共振的两个分支都不成立（不是「ready」，也不是冷却窗口）。
		return false
	}
	if ready {
		return false
	}
	if _, ok := t290InkKnockPct(passive); !ok {
		// 原文取不到百分比就不做强化（fail-closed），避免用默认值冒充原证。
		log.Printf("[T290] 墨刺强化跳过：原文未取到击退百分比（ag=%s ov=%d lv=%d）",
			actor.Side, passive.OverviewID, passive.SkillLevel)
		return false
	}
	log.Printf("[T290] 墨刺强化生效：side=%s pos=%d cast=%d lv=%d wake=%d cd=%d",
		actor.Side, actor.Position, sk.OverviewID, sk.SkillLevel, wake.OverviewID, wake.CurrentCD)
	return true
}

// --- Consolidated from hidden_grant_t273.go ---

// t273PassiveOf 在持有者身上按 overview id 找该被动技能；非法级一律 nil（fail-closed）。
func t273PassiveOf(f *CombatFighter, ov int32) *CombatSkill {
	if f == nil {
		return nil
	}
	for _, slot := range sortedSkillSlots(f) {
		sk := f.Skills[slot]
		if sk == nil || sk.OverviewID != ov {
			continue
		}
		if !t311LegalLevel(ov, sk.SkillLevel) {
			return nil
		}
		return sk
	}
	return nil
}
