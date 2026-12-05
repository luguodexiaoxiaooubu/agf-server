package combat

// hero_batch04_095：紫晶骑士萝丝梅莉（10000095）本轮补齐的一条条件子句。
//
// 原文（client_dump/configs_lua/I18nData_Xls.lua，Skilloverview_lvNDesc_15009501，L1-L6）：
//   「对单体敌方目标造成 106/111.3/121.9/137.8/153.7/169.6% 攻击力的伤害，"
//   「为自身恢复造成伤害量 25% 的生命值，目标不存在增益状态时，击退目标行动条 15%。"
//   （六级回血恒 25%，击退恒 15%。）
//
// 既有覆盖（本文件不重复实现，只在测试里锁定回归）：
//   · 基础伤害：通用配表倍率通道。
//   · 「为自身恢复造成伤害量 25%」：t31 by_damage 通用文本门
//     （damageHealSelf，见 exweapon_textpct_t97_test.go:387-392）。
//   · 15009502「目标存在增益状态时解除全部增益并用1技能追击」：
//     t114 施放后追击（engine_skill.go:1443 t114OnPostCastLocked + :1222 快照）。
//   · 15009503「自身攻击力上升 2 回合」/ 15009504「攻击力上升+速度上升 2 回合」：
//     通用 Desc2 落子（50999001/50999009，buff→BoxType==1→施法者）。
//
// 本文件新增（需主控接统一入口，hunk 见函数头）：
//   H-095 条件击退：t113 通用门对「目标不存在增益状态时」fail-closed
//   （t113SegCond，skilltext/gauge_cooldown_t113.go:320），生产当前不击退。
//   本函数在 t113ApplyCastGaugeCooldown 紧后执行，只处理 15009501。
//
// 「增益状态」口径：BuffstateData.Type==1 的实例；Type==0 未知不计入（不猜）。
// 互斥：若通用门某天对此技能生效（EnemyKnockFor ok），本函数让位，避免双扣。

import (
	"log"
	"regexp"

	"server/config"
	"server/skilltext"
)

const (
	heroB04RoseS1 int32 = 15009501
	heroB04RoseS2 int32 = 15009502
)

var (
	reB04NoBuffKnock = regexp.MustCompile(`目标不存在增益状态时，击退目标行动条\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
	// 15009502「目标存在增益状态时，解除目标全部〈增益状态〉，并使用1技能进行追击」。
	// 「全部」= 全部解除（Count=0，ExecuteDispelLocked 的 removeAll 语义）。
	reB04DispelAllGain = regexp.MustCompile("解除目标全部〈?增益状态〉?")
	// 同一子句内若写了「N% 的概率解除」则按原文概率掷骰；未写即必定（100）。
	reB04DispelAllGainProb = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*%\s*的?\s*概率[^，,；;。]*解除目标全部`)
)

// heroB04RoseS2DispelSpec 15009502 的条件驱散子句（解除目标全部增益）。
//
// 原文（I18nData_Xls.lua Skilloverview_lvNDesc_15009502，L1/L6 实测 26858/26862）：
//
//	「对单体敌方目标造成 151.1% 攻击力的伤害，目标存在增益状态时，
//	  解除目标全部〈增益状态〉，并使用1技能进行追击。」
//
// 通用驱散解析器（control_dispel.go ParseDispelSpecFromDesc）只认
// 「解除强化 / 所有强化状态 / 全部强化状态」等旧短语，对本句「解除目标全部增益状态」
// 判不出方向 ⇒ 生产中 S2 只做伤害与追击、一条增益都不解除。本函数按原文子句补判定：
// 动词=解除，方向=增益（TargetType=1），数量=全部（Count=0），概率=句内未写 ⇒ 100。
// 找不到该子句/等级原文即 fail-closed（ok=false，保持旧行为，不猜数量与概率）。
func heroB04RoseS2DispelSpec(sk *CombatSkill) (DispelSpec, bool) {
	if sk == nil || sk.OverviewID != heroB04RoseS2 || sk.SkillLevel <= 0 {
		return DispelSpec{}, false
	}
	raw, ok := skilltext.DescFor(sk.OverviewID, sk.SkillLevel)
	if !ok {
		return DispelSpec{}, false
	}
	plain := skilltext.StripMarkup(raw)
	if !reB04DispelAllGain.MatchString(plain) {
		return DispelSpec{}, false
	}
	prob := int32(100)
	if m := reB04DispelAllGainProb.FindStringSubmatch(plain); m != nil {
		if pct := parseT12Float(m[1]); pct > 0 && pct <= 100 {
			prob = int32(pct + 0.5)
		}
	}
	return DispelSpec{IsDispel: true, TargetType: 1, Count: 0, Probability: prob}, true
}

// heroB04HasGainBuff 目标是否带有增益状态（BuffstateData.Type==1 任一实例）。
func heroB04HasGainBuff(f *CombatFighter) bool {
	if f == nil {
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
		if st.Type == 1 {
			return true
		}
	}
	return false
}

// heroB04NoBuffKnockLocked 15009501 条件击退：无增益的目标 -15% 行动条。
//
// H-095（主控接线）：engine_skill.go 施放收尾 !isExtraAction 域内、
// t113ApplyCastGaugeCooldown(e, actor, sk, targets, res, &postActionProceeding) 紧后插入：
//
//	e.heroB04NoBuffKnockLocked(actor, sk, targets, res)
//
// 时点与 t113 同域（常规行动收尾；额外行动不触发）。敌方份额直接注入
// （addProceedingLocked 自带 5109 免疫与 [0,1] 钳制），不走 postActionProceeding
// （那是施法者自身的累加槽，会被 Proceeding 归零吞掉——见 gauge_push_t103.go 头注）。
func (e *CombatEngine) heroB04NoBuffKnockLocked(actor *CombatFighter, sk *CombatSkill, targets []*CombatFighter, res *SkillExecutionResult) {
	if e == nil || actor == nil || actor.IsDead || sk == nil || res == nil {
		return
	}
	if sk.OverviewID != heroB04RoseS1 || sk.SkillLevel <= 0 {
		return
	}
	// 通用门已生效则让位（防双扣；当前对此技能 fail-closed，走下面分支）。
	if _, _, ok := skilltext.EnemyKnockFor(sk.OverviewID, sk.SkillLevel); ok {
		return
	}
	raw, ok := skilltext.DescFor(sk.OverviewID, sk.SkillLevel)
	if !ok {
		log.Printf("[heroB04] 15009501 lv=%d 条件击退原文缺失 ⇒ 不击退", sk.SkillLevel)
		return
	}
	plain := skilltext.StripMarkup(raw)
	m := reB04NoBuffKnock.FindStringSubmatch(plain)
	if m == nil {
		log.Printf("[heroB04] 15009501 lv=%d 条件击退系数未解析 ⇒ 不击退", sk.SkillLevel)
		return
	}
	pct := parseT12Float(m[1])
	if pct <= 0 || pct > 100 {
		return
	}
	k := float32(pct) / 100.0
	for _, t := range targets {
		if t == nil || t.IsDead || t.Side == actor.Side {
			continue
		}
		if heroB04HasGainBuff(t) {
			continue
		}
		e.addProceedingLocked(t, -k)
	}
}
