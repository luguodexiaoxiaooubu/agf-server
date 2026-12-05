package combat

// hero_batch04_059：二天刃千岁（10000059）本轮补齐的两条原文子句。
//
// 原文（client_dump/configs_lua/I18nData_Xls.lua，Skilloverview_lvNDesc_15005901）：
//   L1「向敌人发起猛烈的突袭，对单体敌方目标造成 95.4% 攻击力的伤害，"
//     「若自身处于〈隐匿〉状态则增加 33% 伤害；若触发暴击，则推进自身 30% 行动条。」
//   L2-L5：攻击力 100.2/104.9/114.5/124%，隐匿增伤恒 33%，暴击推条恒 30%。
//   （Skilloverview_lv2..5Desc_15005901 逐级核对：增伤皆 33%，推条皆 30%。）
//
// 既有覆盖（本文件不重复实现，只在测试里锁定回归）：
//   · 基础伤害 95.4-124%：通用配表倍率通道（TotalRate）。
//   · 15005902 被动（回合开始暴击率上升 / 回合结束速度上升，无减益门 80-100%）：
//     boundary_f7f8_t35.go + turn_start_f8_impl.go（f8sStart/f8sEnd 驱动）。
//   · 15005903/15005905「本次攻击不会被反击」：t216 通用原文门（t67SkillNoCounter）。
//   · 15005903/15005905「若目标被击杀则对全体敌方造成〈技能干扰〉1 回合」：
//     t47 G8（kill_family_t47.go:100-103）+ 通用 Desc2 落子。
//   · 15005905「为自身赋予〈隐匿〉2 回合」：通用 Desc2 落子（buff→BoxType==1→施法者）。
//
// 本文件新增（需主控接统一入口，hunk 见各函数头）：
//   H-059A 隐匿增伤：伤害链 basePower 乘区（engine_skill.go t184 块之后）。
//   H-059B 暴击推条：施放收尾 postActionProceeding 累加（t12OnCritTriggerLocked 之后）。
//
// 纪律：系数只从 I18n 原文正则解析；解析失败 fail-closed（按无此子句处理，不猜值）。

import (
	"log"
	"regexp"

	"server/config"
	"server/skilltext"
)

const (
	// heroB04ChitoseS1 二天刃 S1（隐匿增伤 + 暴击推条的持有技能）。
	heroB04ChitoseS1 int32 = 15005901
	// heroB04HideItemShow 〈隐匿〉规范显示（t278 已用 50999505 指隐匿，见 batch8_awake_state_t278_test.go:30）。
	heroB04HideItemShow int32 = 50999505
)

var (
	reB04StealthAmp = regexp.MustCompile(`若自身处于〈隐匿〉状态则增加\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*伤害`)
	reB04CritPush   = regexp.MustCompile(`若触发暴击，则推进自身\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*行动条`)
)

// heroB04HasItemShow 单位是否持有指定规范显示的状态（任意剩余回合，含永久）。
func heroB04HasItemShow(f *CombatFighter, itemShow int32) bool {
	if f == nil || itemShow <= 0 {
		return false
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return false
	}
	for _, b := range f.Buffs {
		if b == nil {
			continue
		}
		st, ok := mgr.GetBuffState(b.StateID)
		if !ok || st == nil {
			continue
		}
		if st.ItemShow == itemShow {
			return true
		}
	}
	return false
}

// heroB04StealthAmpMult 15005901 隐匿增伤乘区。
//
// H-059A（主控接线）：engine_skill.go 伤害基量段 t184 速度乘子块之后插入：
//
//	if mult, ok := heroB04StealthAmpMult(actor, sk); ok {
//		basePower *= mult
//	}
//
// 前提：actor 持有〈隐匿〉（50999505）且原文增伤系数可解析；否则 ok=false，伤害链零改动。
func heroB04StealthAmpMult(actor *CombatFighter, sk *CombatSkill) (float64, bool) {
	if actor == nil || sk == nil || sk.OverviewID != heroB04ChitoseS1 {
		return 1.0, false
	}
	if sk.SkillLevel <= 0 {
		return 1.0, false
	}
	if !heroB04HasItemShow(actor, heroB04HideItemShow) {
		return 1.0, false
	}
	raw, ok := skilltext.DescFor(sk.OverviewID, sk.SkillLevel)
	if !ok {
		log.Printf("[heroB04] 15005901 lv=%d 隐匿增伤原文缺失 ⇒ 不增伤", sk.SkillLevel)
		return 1.0, false
	}
	plain := skilltext.StripMarkup(raw)
	m := reB04StealthAmp.FindStringSubmatch(plain)
	if m == nil {
		log.Printf("[heroB04] 15005901 lv=%d 隐匿增伤系数未解析 ⇒ 不增伤", sk.SkillLevel)
		return 1.0, false
	}
	pct := parseT12Float(m[1])
	if pct <= 0 || pct >= 1000 {
		return 1.0, false
	}
	return 1.0 + pct/100.0, true
}

// heroB04CritSelfPush 15005901 暴击推条份额（量纲 0..1）。
//
// H-059B（主控接线）：engine_skill.go 施放收尾 !isExtraAction 域内、
// t12OnCritTriggerLocked(actor, castCritOccurred) 紧后插入：
//
//	if push, ok := heroB04CritSelfPush(actor, sk, castCritOccurred); ok {
//		postActionProceeding += push
//	}
//
// 前提：本次施放真实暴击（castCritOccurred）且原文推条系数可解析；
// 自身份额走 postActionProceeding（引擎先归零再注入，直接 add 会被吞，见 gauge_push_t103.go 头注）。
func heroB04CritSelfPush(actor *CombatFighter, sk *CombatSkill, critOccurred bool) (float32, bool) {
	if actor == nil || actor.IsDead || sk == nil || !critOccurred {
		return 0, false
	}
	if sk.OverviewID != heroB04ChitoseS1 || sk.SkillLevel <= 0 {
		return 0, false
	}
	raw, ok := skilltext.DescFor(sk.OverviewID, sk.SkillLevel)
	if !ok {
		log.Printf("[heroB04] 15005901 lv=%d 暴击推条原文缺失 ⇒ 不推条", sk.SkillLevel)
		return 0, false
	}
	plain := skilltext.StripMarkup(raw)
	m := reB04CritPush.FindStringSubmatch(plain)
	if m == nil {
		log.Printf("[heroB04] 15005901 lv=%d 暴击推条系数未解析 ⇒ 不推条", sk.SkillLevel)
		return 0, false
	}
	pct := parseT12Float(m[1])
	if pct <= 0 || pct > 100 {
		return 0, false
	}
	return float32(pct) / 100.0, true
}
