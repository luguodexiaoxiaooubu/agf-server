package combat

import (
	"log"
	"regexp"
	"strconv"
	"strings"

	"server/skilltext"
)

// t280（修 t276 F1）：15904704〈仿傀儡生命体〉被动第二句在真实受击入口的消费者。
//
// 原文 lv1（i18n_all_shards.lua:58039，配表 maxLevel=1、isPassive=1、skillPos=4，
// 第十三章主线 boss 20969001 的 admissionSkill[3]）逐字：
//
//	「敌方每 4 次回合结束时，赋予自身〈状态命中上升〉…状态中的 2 个，持续 1 回合。
//	  敌方回合结束时，推进自身行动条 10%。
//	  受到单体贯穿攻击后，解除自身 2 个增益状态；受到群体攻击的伤害提高 15%。
//	  不受克制关系影响。」
//
// 本文件只做**第二句的解除子句**（t276 F1 指出的「有证未实现」），逐项对应原文：
//   - 时点：受到攻击并**真实命中之后**（landedDamage），与 t12/t50/t239 同阶段；
//     该技能是被动（isPassive=1），从不主动施放，因此**不得**复用主动施放门。
//   - 条件①：单体（该次施放的命中目标数 == 1）。
//   - 条件②：贯穿攻击——本次攻击的防御项被穿透（eDef 被任一贯穿源缩小）。
//   - 目标：**自身**（原文「解除自身」），不解己方他人、不解敌方。
//   - 数量：原文 2；方向：解除**增益**状态。
//   - 概率：原文无概率句 ⇒ 恒生效；解除不是施加，不吃状态抵抗（t276 F2 要求显式证）。
const t280SkillID int32 = 15904704

var reT280SelfBuffDispel = regexp.MustCompile(`受到单体贯穿攻击后，?\s*解除自身\s*([0-9]+)\s*个增益状态`)

// t280Spec 15904704 解除子句的参数化规格（数量逐级读原文，缺一 fail-open）。
type t280Spec struct {
	Count int
}

// t280SpecFor 精确等级读原文解析；非法级/缺原文/无该子句一律 ok=false（不近填）。
func t280SpecFor(ovID, level int32) (t280Spec, bool) {
	var out t280Spec
	if level <= 0 {
		return out, false
	}
	raw, ok := skilltext.DescFor(ovID, level)
	if !ok || strings.TrimSpace(raw) == "" {
		return out, false
	}
	m := reT280SelfBuffDispel.FindStringSubmatch(skilltext.StripMarkup(raw))
	if len(m) < 2 {
		return out, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return out, false
	}
	out.Count = n
	return out, true
}

// t280SpecOf 持有判定：技能条里存在 15904704 且该级原文可解析。
func t280SpecOf(f *CombatFighter) (t280Spec, bool) {
	if f == nil {
		return t280Spec{}, false
	}
	for _, sk := range f.Skills {
		if sk == nil || sk.OverviewID != t280SkillID {
			continue
		}
		if spec, ok := t280SpecFor(sk.OverviewID, sk.SkillLevel); ok {
			return spec, true
		}
	}
	return t280Spec{}, false
}

// t280OnHitLocked 受击后入口（真实命中之后调用）：单体 + 贯穿 ⇒ 解除自身 2 个增益状态。
// designTargets 取**配表设计目标数**（sk.TargetAmount），不用 len(targets)：群体技能在引擎里
// 逐目标分别结算，len(targets) 恒为 1，会把「单体」误判成真（同 t35 guardfix 口径）。
func (e *CombatEngine) t280OnHitLocked(victim, attacker *CombatFighter, designTargets int32, pierced bool) {
	if e == nil || victim == nil || victim.IsDead || attacker == nil || victim.Side == attacker.Side {
		return
	}
	spec, ok := t280SpecOf(victim)
	if !ok {
		return
	}
	if designTargets != 1 || !pierced {
		return
	}
	removed := e.ExecuteDispelLocked(victim, 1, spec.Count) // 1 = 解除增益
	if len(removed) == 0 {
		return
	}
	log.Printf("[Combat] t280 15904704 单体贯穿受击解除 holder=%s pos=%d count=%d removed=%d",
		victim.Name, victim.Position, spec.Count, len(removed))
}
