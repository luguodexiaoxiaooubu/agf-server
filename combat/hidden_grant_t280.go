package combat

// t280（repair round 2，修 t274 F-274-1/3/4 与 15901106 工程缺口）：
//
//  1. 15017904「友军使用非攻击技能后」的**两条互斥分支**按原句完整落地：
//     - 「唤醒」不处于冷却中 ⇒ 推进自身行动条 10/11/13/15/17/20（L1..L6，逐级原文）
//       + 赋予自身「20% 攻击力的〈防护罩状态〉」与「〈隐匿状态〉」，持续 1 回合（六级一致）；
//     - 「唤醒」处于冷却中 ⇒ 减少**自身全部技能** 1 回合冷却时间，**每回合可触发 1 次**；
//     两条分支互斥，且都只在「友军（同侧、不含自身）非攻击技能结算后」触发。
//  2. 非攻击判据用**原伤害意图**（DamageIntent，t168/t192 唯一实现）而不是 BoxType：
//     box=1 的纯状态技能（15101604/15900702，intent=no-damage）不得被漏掉（t274 F-274-3）。
//     判据编码在调用方 engine_skill.go 的 t280AfterCastLocked（NoDamage ⇒ BoxType=2，其余 ⇒ 1）。
//  3. 15901106「在自身回合开始时，若自身处于隐匿状态，恢复自身 10% 的生命值」补 consumer；
//     原句只写「10% 的生命值」不写基数（t244/t97 两个既有通道实测都解析不到基数）⇒
//     本 hunk 按同族口径暂定**自身最大生命值**，并把「基数判定」单列为 numeric-basis partial
//     （日志只打一次，报告 §R 记录），不声称原文明示。
//
// 复用（不新造通道）：t273PassiveOf / t311LegalLevel / f8sSpecByItem / BuffSpecFromConfig /
// ShieldBuffSpec / ShieldAmountForSkill 之外的攻击力基准由原文百分比自算 / applyBuffLocked /
// t249ApplyHealLocked（禁疗+削减+上限钳制+telemetry）/ addProceedingLocked / t47PushCDUpdateLocked /
// t261IsHidden（influence==5005 的唯一判定）/ skilltext.SkillNameByOverview（I18n 技能名）。

import (
	"strings"

	"server/skilltext"
)

const (
	t280HealPctDefault int32 = 0 // 0 = 未解析到，fail-closed 不施加
)

// t280Texts 该级原始文案。
// 优先 I18n 的 Skilloverview_lv<N>Desc_<id>（保留完整原文与换行；server 侧 JSON 的等级描述列会被
// 导出器截断，例如 15901106 只剩第一句，会漏掉「回合开始隐匿回血」整句 ⇒ 不能只靠它）；
// I18n 取不到才回落到 t144ExactTexts（同为原文通道，非法级为空 ⇒ 调用方 fail-closed）。
func t280Texts(sk *CombatSkill) []string {
	if sk == nil {
		return nil
	}
	if clauses := skilltext.SkillDescClauses(sk.OverviewID, sk.SkillLevel); len(clauses) > 0 {
		return clauses
	}
	return t144ExactTexts(sk.OverviewID, sk.SkillLevel)
}

// t280NamedSkillName 原文里第一个「…」括起来的技能名（15017904 的「唤醒」）。
func t280NamedSkillName(sk *CombatSkill) (string, bool) {
	for _, text := range t280Texts(sk) {
		l := strings.Index(text, "「")
		if l < 0 {
			continue
		}
		r := strings.Index(text[l+len("「"):], "」")
		if r <= 0 {
			continue
		}
		name := strings.TrimSpace(text[l+len("「") : l+len("「")+r])
		if name != "" {
			return name, true
		}
	}
	return "", false
}

// t280WakeSkillOf 把原文「唤醒」解析成**持有者自己技能表**里的那个技能。
// 名称真源 = I18n Skilloverview_skillName_<id>（server 侧 SkillName 列为空，实测 t125 解析器取不到）；
// 解析不到 / 持有者没有该技能 ⇒ nil（fail-closed，调用方按「不在可用状态」处理并记日志）。
func t280WakeSkillOf(holder *CombatFighter, passive *CombatSkill) *CombatSkill {
	if holder == nil || passive == nil {
		return nil
	}
	name, ok := t280NamedSkillName(passive)
	if !ok {
		return nil
	}
	ids := skilltext.SkillOverviewsByExactName(name)
	if len(ids) == 0 {
		return nil
	}
	set := make(map[int32]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	for _, slot := range sortedSkillSlots(holder) {
		s := holder.Skills[slot]
		if s == nil || !set[s.OverviewID] {
			continue
		}
		if !t311LegalLevel(s.OverviewID, s.SkillLevel) {
			continue
		}
		return s
	}
	return nil
}

// t280WakeReadyLocked 「唤醒」不处于冷却中。
//
// 口径（U-1 判定，已披露，见 REPORT_T280 §U-1）：原文只排除「处于冷却中」这一种情形；
// 持有者**没有**该技能并不等于它在冷却，因此按 ready 处理（授予分支）。
// 已核事实：15017903「唤醒」确实被真实角色持有（server/data/config/ArmorgirlData_Xls.json:12796 的 skillInfo）；
// 15017904 在该表**没有**任何行引用（其载体/来源需另证），所以“未持有具名技能”只可能出现在合成夹具或
// 载体装配不完整的情形——把它当冷却会凭空吞掉原文的授予分支。
// 反过来，持有且 CurrentCD>0 才是原文排除的「处于冷却中」⇒ 走 CD 分支。
func t280WakeReadyLocked(holder *CombatFighter, passive *CombatSkill) (*CombatSkill, bool) {
	wake := t280WakeSkillOf(holder, passive)
	if wake == nil {
		t311LogOnce("t280:named:"+itoa32(passive.OverviewID),
			"[Combat] t280 15017904 原文具名技能未持有（ov=%d lv=%d）⇒ 按原文「只排除处于冷却中」处理为 ready（U-1 判定，见 REPORT_T280 §U-1）",
			passive.OverviewID, passive.SkillLevel)
		return nil, true
	}
	return wake, wake.CurrentCD <= 0
}

var _ = t280HealPctDefault
