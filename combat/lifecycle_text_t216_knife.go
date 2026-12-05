package combat

import (
	"log"
	"regexp"
)

// t216 F-15011212-R2：迷途红刃「反逆横扫」15011212 施放侧消费。
//
// 原文（I18n Skilloverview_lvNDesc_15011212，L1-L6 逐级已核，见
// scratch/complete_skill_repair_v2/lifecycle_text_v1/texts/t216_texts.txt）：
//
//	对敌方全体目标造成 74.2%（77.9/77.9/85.3/85.3/96.5）攻击力的伤害，
//	解除敌方全体目标 1 个增益状态，其后击退全体敌方目标行动条 20%。
//	对全体目标造成〈攻击力下降〉状态，持续 1 回合。
//	每成功击退一个目标行动条，推进自身行动条 20%（20/25/25/30/30）。
//	攻击后，额外推进自身行动条 30%。本次攻击不会被反击。
//
// 逐句用途（数值不混用）：
//   - 「击退全体敌方目标行动条 20%」= 对**每个**敌方目标的行动条击退量，六级恒为 20%；
//   - 「每成功击退一个目标…推进自身 N%」= 自身推条，**按成功击退的目标计数**累加，
//     N 才是逐级变化的那一个数（20/20/25/25/30/30）；
//   - 「攻击后，额外推进自身行动条 30%」= 无条件一次性自身推条，与计数无关。
//
// 既有管线已覆盖（本文件不重复实现）：伤害倍率（numeric）、解除 1 个增益（t52 文本驱散）、
// 〈攻击力下降〉（Desc2 50999201 → 50000017 族 bsInfluence 101，通用 ActiveBuffSpecsForSkill）、
// 「本次攻击不会被反击」（t67SkillNoCounter 文本判定）。本文件只补 t214 §5 指出的三处缺失：
// 击退、逐目标自推、施放后额外自推。
//
// 成功口径（EVIDENCED_GAPS 边界 success==delta>0）：以 addProceedingLocked 前后
// Proceeding 的真实下降量为准；被束缚（5109）免疫、已为 0 被夹取、被 15002702 减弱到 0
// 的目标不计成功，绝不按「命中目标数」冒充击退数。

var t216KnifeIDs = func() map[int32]struct{} {
	ids := map[int32]struct{}{15011212: {}}
	for _, overview := range skillsBulkPart01T216KnifeIDs() {
		ids[overview] = struct{}{}
	}
	return ids
}()

var (
	// 「其后击退全体敌方目标行动条 20%」
	reT216KnifeKnock = regexp.MustCompile("击退全体敌方目标行动条\\s*([\\d.]+)\\s*%")
	// 「每成功击退一个目标行动条，推进自身行动条 20%」
	reT216KnifePerKB = regexp.MustCompile("每成功击退一个目标行动条[，,]\\s*推进自身行动条\\s*([\\d.]+)\\s*%")
	// 「攻击后，额外推进自身行动条 30%」
	reT216KnifeExtra = regexp.MustCompile("攻击后[，,]\\s*额外推进自身行动条\\s*([\\d.]+)\\s*%")
	// t216：判定该技能该等级原文是否写了「概率」。15011212 的〈攻击力下降〉句无概率词
	// （原文只有「对全体目标造成〈攻击力下降〉状态，持续 1 回合」），而通用
	// parseActiveProbabilities 会把同句里的伤害/推条百分比误当概率，故在此显式纠正为必中。
	reT216ProbWord = regexp.MustCompile("概率")
)

// t216KnifeSpecProbOverride 15011212 族 Desc2 状态的概率纠正。
// 仅在原文**没有**任何「概率」措辞时生效（有概率词的技能仍走通用解析，不被本表覆盖）。
func t216KnifeSpecProbOverride(actor *CombatFighter, sk *CombatSkill, sp ActiveBuffSpec) (int32, bool) {
	if actor == nil || sk == nil {
		return 0, false
	}
	if _, ok := t216KnifeIDs[sk.OverviewID]; !ok {
		return 0, false
	}
	if _, hasProb := t12Match(sk.OverviewID, sk.SkillLevel, reT216ProbWord); hasProb {
		return 0, false
	}
	return 100, true
}

// t216KnifeConsumeLocked 施放后消费：全体击退 → 按成功数自推 → 额外自推。
func (e *CombatEngine) t216KnifeConsumeLocked(actor *CombatFighter, sk *CombatSkill) {
	if e == nil || actor == nil || actor.IsDead || sk == nil || e.passivesDisabled {
		return
	}
	if _, ok := t216KnifeIDs[sk.OverviewID]; !ok {
		return
	}
	extended, hasExtended := skillsBulkPart01T216KnifeDataFor(sk.OverviewID, sk.SkillLevel)
	knockPct := extended.KnockPercent
	if !hasExtended {
		var ok bool
		knockPct, ok = t216ParsePct(sk.OverviewID, sk.SkillLevel, reT216KnifeKnock)
		if !ok {
			log.Printf("[Combat] t216 刀反族击退原文未解析 skill=%d lv=%d", sk.OverviewID, sk.SkillLevel)
			return
		}
	}
	foes := e.Enemies
	if actor.Side == SideEnemy {
		foes = e.Players
	}
	knocked := int32(0)
	for _, pos := range combatPositions() {
		foe := foes[pos]
		if foe == nil || foe.IsDead {
			continue
		}
		before := foe.Proceeding
		e.addProceedingLocked(foe, -float32(knockPct)/100.0)
		if foe.Proceeding < before {
			knocked++
		}
	}
	if knocked == 0 {
		// 一个都没被击退 ⇒「每成功击退一个目标」的自身推进为 0；但「攻击后额外推进」照给。
		extra := extended.ExtraAfterPushPercent
		if !hasExtended {
			extra, _ = t216ParsePct(sk.OverviewID, sk.SkillLevel, reT216KnifeExtra)
		}
		if extra > 0 {
			e.t216QueuePostPush(actor, float32(extra)/100.0)
		}
		return
	}
	selfPush := float32(0)
	if hasExtended {
		perKnock := extended.PerKnockPushPercent
		if e.t216HasPlannedKnifeGaugeLocked(actor, sk, int64(perKnock*10)) {
			perKnock = 0
		}
		selfPush = float32(extended.ExtraAfterPushPercent+float64(knocked)*perKnock) / 100.0
	} else {
		if perKB, ok := t216ParsePct(sk.OverviewID, sk.SkillLevel, reT216KnifePerKB); ok {
			selfPush += float32(knocked) * float32(perKB) / 100.0
		} else {
			log.Printf("[Combat] t216 刀反族逐目标自推原文未解析 skill=%d lv=%d", sk.OverviewID, sk.SkillLevel)
		}
		if extra, ok := t216ParsePct(sk.OverviewID, sk.SkillLevel, reT216KnifeExtra); ok {
			selfPush += float32(extra) / 100.0
		} else {
			log.Printf("[Combat] t216 刀反族额外自推原文未解析 skill=%d lv=%d", sk.OverviewID, sk.SkillLevel)
		}
	}
	// 自身推进属「攻击后」效果：排在本回合行动条清零之后，见 t216PostPushAmount 注释。
	e.t216QueuePostPush(actor, selfPush)
}

func (e *CombatEngine) t216HasPlannedKnifeGaugeLocked(actor *CombatFighter, sk *CombatSkill, perKnock int64) bool {
	rt := e.skillFWLive
	if rt == nil || rt.currentResult == nil || rt.currentResult.Request.Actor != actor.skillFWActor {
		return false
	}
	key := SkillFWLiveSkillKey(actor.usesEnemySkillDefinitions(), sk.OverviewID, sk.SkillLevel)
	for _, op := range rt.currentResult.Plan.Operations {
		step, ok := op.Data.(SkillAllStep)
		if !ok || step.Owner != actor.skillFWActor || step.Spec.Key.Skill != key || step.Event.Extra {
			continue
		}
		effect := step.Spec.Payload.All
		if effect != nil && effect.Source.State == SkillFWEvVerified && effect.Action == SkillFWOpGauge &&
			effect.Phase == "after-action" && effect.Audience == "self" && effect.Chance == 1000 &&
			effect.Condition.Kind == "normal-action" && effect.Value.Basis == "knockback-landed-count" &&
			effect.Value.Numerator == perKnock && effect.Value.Denominator == 1 && effect.Value.Offset == 0 {
			return true
		}
	}
	return false
}

// t216QueuePostPush 暂存一次「行动结束后」的自身行动条推进。
func (e *CombatEngine) t216QueuePostPush(actor *CombatFighter, amount float32) {
	if e == nil || actor == nil || amount <= 0 {
		return
	}
	if e.t216PostPushActor != actor {
		e.t216PostPushActor = actor
		e.t216PostPushAmount = 0
	}
	e.t216PostPushAmount += amount
}

// t216TakePostPush 取走暂存值（幂等：取一次即清零，绝不跨施放泄漏）。
func (e *CombatEngine) t216TakePostPush(actor *CombatFighter) float32 {
	if e == nil || actor == nil || e.t216PostPushActor != actor {
		return 0
	}
	amount := e.t216PostPushAmount
	e.t216PostPushActor = nil
	e.t216PostPushAmount = 0
	return amount
}
