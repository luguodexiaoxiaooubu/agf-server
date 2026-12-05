package combat

// t139：15004302（风魔_atk2 / 忍术「万天」）首句被动
// 「除自身外的己方角色攻击后，若敌方存在生命值比例小于 50% 的角色，则推进自身 30% 的行动条，
//   该效果 3 回合只能触发一次。」（I18n Skilloverview_lv1..lv6Desc_15004302 逐级同句）
//
// t125 只做了同一段文本的第二句（使用「胧月」后追加「万天」/ 推进行动条 20%），首句这条
// 「己方角色攻击后 + 敌方存在低血比例 + 自身推条 + 3 回合窗口」一直没有消费者（t125 REMAINING R1）。
// 本文件按原文实现：宿主是该被动的持有者，触发源是**除自身外**的己方角色的一次攻击，
// 判定是敌方**任意**存活单位生命值比例 < 50%，效果是推进持有者自身 30% 行动条，
// 且同一持有者 3 回合只能触发一次（窗口口径与 t125Pending 一致：首次可触发，之后按回合差）。
//
// 证据边界：原文只写「己方角色攻击后」，没有区分普攻/技能；额外行动（反击/援助/追击）
// 属「额外行动」域，原文另有「追加攻击只能在自身行动阶段触发」一句只约束追加施放，
// 故本实现只在常规行动结算后触发（isExtraAction=false），额外行动不触发（用例覆盖）。

import (
	"log"
	"regexp"
	"strconv"
	"sync"

	"server/skilltext"
)

// t139Spec 是一条「己方角色攻击后推条」原文规则。
type t139Spec struct {
	OwnerOv      int32   // 规则所属技能（passive overview id）
	Level        int32   // 等级
	BelowPct     float64 // 敌方生命值比例阈值（严格小于）
	GaugePct     float64 // 推进自身行动条百分比
	WindowRounds int32   // 该效果 N 回合只能触发一次
}

var (
	reT139Trigger = regexp.MustCompile("除自身外的己方角色攻击后")
	reT139Below   = regexp.MustCompile("若敌方存在生命值比例小于\\s*(\\d+(?:\\.\\d+)?)\\s*%")
	reT139Gauge   = regexp.MustCompile("推进自身\\s*(\\d+(?:\\.\\d+)?)\\s*%的行动条")
	reT139Window  = regexp.MustCompile("该效果\\s*(\\d+)\\s*回合只能触发一次")
)

// t139ParseSpec 从原文解析规则；三要素缺一即 fail-closed（不猜默认值）。
func t139ParseSpec(ovID, level int32, desc string) (t139Spec, bool) {
	if ovID == 0 || desc == "" {
		return t139Spec{}, false
	}
	// 原文带展示色标（<color=#e49c00>50%</color>），先按 t125 同口径去标签再匹配，
	// 否则「小于<color=…>50%」会切断数值与量词。
	desc = t125Strip(desc)
	if !reT139Trigger.MatchString(desc) {
		return t139Spec{}, false
	}
	bm := reT139Below.FindStringSubmatch(desc)
	gm := reT139Gauge.FindStringSubmatch(desc)
	wm := reT139Window.FindStringSubmatch(desc)
	if bm == nil || gm == nil || wm == nil {
		return t139Spec{}, false
	}
	below, ok1 := strconv.ParseFloat(bm[1], 64)
	gauge, ok2 := strconv.ParseFloat(gm[1], 64)
	win, ok3 := strconv.ParseFloat(wm[1], 64)
	if ok1 != nil || ok2 != nil || ok3 != nil || below <= 0 || gauge <= 0 || win <= 0 {
		return t139Spec{}, false
	}
	return t139Spec{
		OwnerOv:      ovID,
		Level:        level,
		BelowPct:     below,
		GaugePct:     gauge,
		WindowRounds: int32(win),
	}, true
}

var t139Cache sync.Map

// t139SpecOf 按技能解析（带缓存），失败返回 false。
func t139SpecOf(sk *CombatSkill) (t139Spec, bool) {
	if sk == nil || sk.OverviewID == 0 {
		return t139Spec{}, false
	}
	key := int64(sk.OverviewID)<<32 | int64(uint32(sk.SkillLevel))
	if v, hit := t139Cache.Load(key); hit {
		sp, _ := v.(t139Spec)
		return sp, sp.OwnerOv != 0
	}
	sp := t139Spec{}
	if desc, ok := skilltext.DescFor(sk.OverviewID, sk.SkillLevel); ok {
		if parsed, ok2 := t139ParseSpec(sk.OverviewID, sk.SkillLevel, desc); ok2 {
			sp = parsed
		}
	}
	t139Cache.Store(key, sp)
	return sp, sp.OwnerOv != 0
}

// t139Holders 列出某单位身上所有该类规则。
func t139Holders(f *CombatFighter) []t139Spec {
	if f == nil || len(f.Skills) == 0 {
		return nil
	}
	out := make([]t139Spec, 0, 1)
	for _, sk := range f.Skills {
		if sp, ok := t139SpecOf(sk); ok {
			out = append(out, sp)
		}
	}
	return out
}

// t139Ready 3 回合窗口：从未触发过即就绪；否则要求回合差 ≥ N。
func t139Ready(f *CombatFighter, sp t139Spec, round int32) bool {
	if f == nil || sp.WindowRounds <= 0 {
		return false
	}
	if f.T139LastTriggerRound == 0 {
		return true
	}
	return round-f.T139LastTriggerRound >= sp.WindowRounds
}

// t139AnyEnemyBelowLocked 敌方是否存在**存活**且生命值比例严格小于阈值的单位。
func (e *CombatEngine) t139AnyEnemyBelowLocked(side UnitSide, pct float64) bool {
	if e == nil || pct <= 0 {
		return false
	}
	foes := e.Enemies
	if side == SideEnemy {
		foes = e.Players
	}
	for _, f := range foes {
		if f == nil || f.IsDead || f.MaxHP <= 0 {
			continue
		}
		if float64(f.HP)*100.0/float64(f.MaxHP) < pct {
			return true
		}
	}
	return false
}

// t139AllyAttackAfterLocked 在一次**常规**行动结算完成后调用：
// 对攻击者同阵营、除攻击者自身外的所有持有者，若敌方存在低血单位且窗口就绪，
// 推进持有者自身 GaugePct% 行动条并记账本次触发回合。
func (e *CombatEngine) t139AllyAttackAfterLocked(actor *CombatFighter, isExtraAction bool) {
	if e == nil || actor == nil || actor.IsDead || isExtraAction {
		return
	}
	team := e.teamForSideLocked(actor.Side)
	if len(team) == 0 {
		return
	}
	cycleRound := e.currentCycleRoundLocked()
	for _, pos := range SortedAlivePositions(team) {
		holder := team[pos]
		if holder == nil || holder.IsDead || holder == actor {
			// 「除自身外」：持有者自己的攻击不触发本规则。
			continue
		}
		for _, sp := range t139Holders(holder) {
			if !t139Ready(holder, sp, cycleRound) {
				continue
			}
			if !e.t139AnyEnemyBelowLocked(actor.Side, sp.BelowPct) {
				continue
			}
			e.addProceedingLocked(holder, float32(sp.GaugePct/100.0))
			holder.T139LastTriggerRound = cycleRound
			log.Printf("[T139] 己方攻击后推进自身行动条 battleId=%d side=%s holder=%d by=%d ov=%d lv=%d gauge=%.1f below=%.1f window=%d cycleRound=%d round=%d",
				e.BattleID, holder.Side, holder.Position, actor.Position, sp.OwnerOv, sp.Level,
				sp.GaugePct, sp.BelowPct, sp.WindowRounds, cycleRound, e.Round)
		}
	}
}

// T139SpecForTest 只供测试：解析结果（BelowPct, GaugePct, WindowRounds, ok）。
func T139SpecForTest(ovID, level int32, desc string) (float64, float64, int32, bool) {
	sp, ok := t139ParseSpec(ovID, level, desc)
	return sp.BelowPct, sp.GaugePct, sp.WindowRounds, ok
}
