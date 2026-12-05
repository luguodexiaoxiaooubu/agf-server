package combat

import (
	"regexp"
)

// t114 受击批：逐句核销确认的被攻击/暴击触发缺口。
// 挂载点（共享文件窄钩）：
//   - t12OnHitTriggersLocked 尾部 += e.t114OnAttackedLocked(victim, attacker)
//   - t50HitCritLocked 尾部 += e.t114OnCrittedLocked(victim, attacker)
//   - t50OnCastCritLocked 尾部 += e.t114OnCastCritLocked(sum)
//   - addProceedingLocked 内击退分支入口 += e.t114WeakenKnockbackLocked(dst, &amount)
//   - resolveFatalOutcomeLocked 内 t114LethalReturnLocked 之后 += G7 不屈兜底（见本文件）
//   - t50CritReceivedDamageMultiplierLocked 内 += G6a/G6b 自身减伤（取最大）
//   - initCritPassivesLocked 内 += G5 15014302 不会暴击

var (
	reT114WeakenKB   = regexp.MustCompile("\u53d7\u5230\u7684\u884c\u52a8\u6761\u51fb\u9000\u6548\u679c\u51cf\u5f31\\s*(\\d+)\\s*%?")
	reT114PushRandom = regexp.MustCompile("\u4e3a\u968f\u673a\\s*(\\d+)\\s*\u540d\u53cb\u65b9\u76ee\u6807\u63a8\u8fdb\u884c\u52a8\u6761\\s*(\\d+)\\s*%?")
)

var t114WeakenKBID int32 = 15002702

var t114HitNCDIDs = []int32{15013002}

var t114PierceNCDIDs = []int32{15015612, 15015613, 15015614}

var t114OverchargeIDs = []int32{15007711, 15007712, 15007713, 15007714}

func (e *CombatEngine) t114OnAttackedLocked(victim, attacker *CombatFighter) {
	if e == nil || victim == nil || attacker == nil || victim.IsDead {
		return
	}
	if victim.Side == attacker.Side {
		return
	}
	e.t114ErikaRedirectLocked(victim)
	e.t114HitNamedCDLocked(victim)
	e.t114PierceNamedCDLocked(victim, attacker)
	e.t114OverchargeLocked(victim)
	// t114 15015612「若目标受到过穿刺攻击」：本段已贯穿（engine_skill 贯穿点置位）
	// 且本次命中落地（本函数唯一调用方已门禁）→ 记轮次。未贯穿本段则 pending 为 false，不覆盖旧值。
	if victim.T114PiercedPending {
		victim.T114PiercedRound = e.Round
		victim.T114PiercedPending = false
	}
}

func (e *CombatEngine) t114ErikaRedirectLocked(victim *CombatFighter) {
	sk := t12SkillByOverview(victim, t114WeakenKBID)
	if sk == nil {
		return
	}
	m, ok := t12Match(t114WeakenKBID, sk.SkillLevel, reT114PushRandom)
	if !ok {
		return
	}
	pct, _ := t114GroupInt(m, 2)
	if pct <= 0 || pct > 100 {
		return
	}
	// B02-G04 修正：原文是「为随机 1 名**友方目标**推进行动条」，受击者自己不是「友方目标」。
	// 旧实现把 victim 也放进池（teamForSideLocked 含自身，randomTargetsLocked 的 actorPos 只是 RNG 种子），
	// 实测单人存活时被打者给自己 +10%，与同措辞族（t296AliveAllies(victim, true) 排除自身）矛盾。
	// 这里与族口径对齐：池内排除自身；除自身外无存活友军 ⇒ 本次不推进（不猜自身）。
	team := e.teamForSideLocked(victim.Side)
	pool := map[int32]*CombatFighter{}
	for _, pos := range combatPositions() {
		if ally := team[pos]; ally != nil && !ally.IsDead && ally != victim {
			pool[pos] = ally
		}
	}
	if len(pool) == 0 {
		return
	}
	picked := e.randomTargetsLocked(pool, 1, victim.Position)
	if len(picked) == 0 {
		return
	}
	e.addProceedingLocked(picked[0], float32(pct)/100.0)
}
