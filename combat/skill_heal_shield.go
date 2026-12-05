package combat

// hero_batch06（组06）杰西 S3 窄护盾模板。
//
// 原文（I18nData_Xls.lua:25160-25162，15006803 lv1-3；15006804 lv1-3 同构）：
//
//	…；赋予全体己方目标〈防护罩〉状态，效果量相当于自身最大生命值的 10% 。
//	自身生命值低于一半时，伤害加成值由 15.9% 自身最大生命值变为 50.9% 自身已损失生命值，
//	效果变为赋予自身〈防护罩〉状态，效果量相当于自身最大生命值的 16% 。防护罩持续 2 回合。
//
// L3 两处分别为 12% / 20%（当级文本已含成长）。
//
// 为什么通用通道恒 0：t97ShieldPctRe 只认「N% 基准 的 〈防护罩〉」紧贴形态；
// 「效果量相当于…的 N%」是倒装，无一匹配 ⇒ ShieldAmountForSkill 走 unknown 分支返回 0
// （ShieldBasisForSkill 本身能判 maxHP，但系数缺失）。t238 同样只认紧贴形态。
//
// 纪律：
//   - 只解析**本次执行句**：常态（HP>=50%）取全体句，低血（HP<50%）取自身句，两句绝不混取；
//   - 当级文本已含成长（L1/L2 10%、L3 12%），返回最终比值，调用方**不得再乘 ShieldBonus**
//     （配表 skillUpgradeDescription「防护罩效果量增加2%/4%」是另一套成长描述，与当级文本
//     并存时以当级文本为准，再乘即双算）；
//   - 非 15006803/15006804 一律 (0,false)，不碰其他技能。

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	reB06ShieldGroup = regexp.MustCompile(`赋予全体己方目标〈防护罩〉状态，效果量相当于自身最大生命值的\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
	reB06ShieldSelf  = regexp.MustCompile(`效果变为赋予自身〈防护罩〉状态，效果量相当于自身最大生命值的\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
)

// heroBatch06JessieShieldPct 取杰西 S3 本次执行分支的护盾比值（分数，10% ⇒ 0.10）。
// lowHP=true 取低血自身句，否则取常态全体句；任一句缺失/越界即 fail-closed。
func heroBatch06JessieShieldPct(ovID, level int32, lowHP bool) (float64, bool) {
	if ovID != 15006803 && ovID != 15006804 {
		return 0, false
	}
	if level <= 0 {
		level = 1
	}
	re := reB06ShieldGroup
	if lowHP {
		re = reB06ShieldSelf
	}
	for _, text := range t12SkillTexts(ovID, level) {
		m := re.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(m[1]), 64)
		if err != nil || v <= 0 || v > 100 {
			return 0, false
		}
		return v / 100.0, true
	}
	return 0, false
}

// heroBatch06JessieLowHP 施放时自身生命是否低于一半（与文案「自身生命值低于一半时」同口径）。
func heroBatch06JessieLowHP(actor *CombatFighter) bool {
	if actor == nil || actor.MaxHP <= 0 {
		return false
	}
	return actor.HP*2 < actor.MaxHP
}

// heroBatch06ShieldAmountForSkill 杰西 S3 的盾量窄通道（供主控接 buff.go ShieldAmountForSkill）。
//
// 金额 = 施法者 EffectiveMaxHP × 当级文本比值，**不再乘 ShieldBonus**（当级文本已含成长）。
// 非 15006803/15006804 返回 (0,false)，调用方继续走既有 t97/t238/unknown 链。
func heroBatch06ShieldAmountForSkill(actor *CombatFighter, sk *CombatSkill) (int32, bool) {
	if actor == nil || sk == nil {
		return 0, false
	}
	if sk.OverviewID != 15006803 && sk.OverviewID != 15006804 {
		return 0, false
	}
	ratio, ok := heroBatch06JessieShieldPct(sk.OverviewID, sk.SkillLevel, heroBatch06JessieLowHP(actor))
	if !ok || ratio <= 0 {
		return 0, false
	}
	base := actor.EffectiveMaxHP()
	if base <= 0 {
		return 0, false
	}
	amount := int32(float64(base) * ratio)
	if amount < 0 {
		amount = 0
	}
	return amount, true
}
