package combat

import (
	"math"

	"server/config"
)

// ============================================================================
// Apex（巅峰难度）RTA 战术 AI 引擎
//
// 硬约束（AGENTS.md & check_server_invariants.py 6/6）：
//   - 严格纯只读、零 RNG：绝不修改 CombatEngine 任何字段（包括 actorKeyCache），绝不消费 SkillFWBattleRNG；
//   - 严禁导入 math/rand、严禁包级 make(map...)、严禁函数内 regexp.Compile/MustCompile；
//   - 零堆热点栈上预计算表 rtaTurnCache + 栈上状态叠加层 rtaApexBoardDelta；
//   - Top-K=4 跨单位 2-Ply（队友连携 + 敌方应对 Minimax）+ 选择性 3-Ply 追加回合链；
//   - 4v4 复杂战场决策延迟目标 <= 1.5 ms/op 均值、严格 < 5.0 ms 单次峰值。
// ============================================================================

const (
	rtaApexTopK = 4

	rtaFlagInvincible uint32 = 1 << iota
	rtaFlagLimitedInvinc
	rtaFlagDodge
	rtaFlagImmortal
	rtaFlagImmunity
	rtaFlagBanIncrease
	rtaFlagBanHeal
	rtaFlagHardCC
	rtaFlagStunned
	rtaFlagSkillLocked
	rtaFlagChainLocked
	rtaFlagForbidsExtra
	rtaFlagDefDown
	rtaFlagDefUp
	rtaFlagMark
	rtaFlagReflect
	rtaFlagCounter13
	rtaFlagAtkUp
	rtaFlagFirstAid
	rtaFlagReviveBan
	rtaFlagHidden
	rtaFlagEmpathy
	rtaFlagShield
	rtaFlagHasAnyBuff
	rtaFlagImmuneHardCC
	rtaFlagIgnoresElem
	rtaFlagSuitPenetrate
	rtaFlagSuitVulnerable
	rtaFlagHasOath
)

type rtaUnitCache struct {
	fighter *CombatFighter
	pos     int32
	alive   bool
	dead    bool
	reviv   bool

	hp         int32
	maxHP      int32
	shield     int32
	hpPct      int32
	effHP      float64
	atk        float64
	def        float64
	spd        int32
	proceeding float32
	flags      uint32

	dot           rtaTargetDOTInfo
	debuffCnt     int32
	extendBuffCnt int
	extendBuffVal float64

	reactionCap        int32 // 1216 反应引擎阶梯 (0/1/2/3)
	overchargeDR       float64
	oathCritRes        int32
	oathCritMit        int32
	oathCounterBps     int32
	directCounterBps   int32
	namedCounter       bool
	evasion51300033    int32
	deflectCounterProb float64

	shareRate     float64
	shareProtPos  int32
	empathyCount  int
	empathyLowPos int32

	ally51300015SingleBps int32
	ally51300015GroupBps  int32
	ally51300015DmgEst    float64
	t296ExtraCounterBps   int32 // 护主/护盾/无敌/防升被动反击概率
	t296ExtraCounterDmg   float64
	hasT296PendingShot    bool
	t296ShotAllFoes       bool
	t296ShotPierce        int32
	hasHomuraChase        bool // 10040012 晓美焰受击非反击群追延 CD

	hasReviveSkill       bool
	hasHealSkill         bool
	hasCleanseSkill      bool
	hasHardCCSkill       bool
	hasProtectSkill      bool
	readyBigSkillCnt     int32
	readyHighImpactScore float64
	onCDTotalTurns       int32
	maxOnCDTurns         int32

	carryVal  float64
	threatVal float64
}

// rtaTurnCache 每回合在栈上一次性预计算的全场快照（零堆分配、纯只读）。
// sideIdx 0 = actor 己方，sideIdx 1 = 敌方。
type rtaTurnCache struct {
	actor     *CombatFighter
	actorSide UnitSide
	enemySide UnitSide

	units        [2][16]rtaUnitCache
	alivePos     [2][8]int32
	aliveCnt     [2]int
	deadPos      [2][8]int32
	deadCnt      [2]int
	revivablePos [2][8]int32
	revivableCnt [2]int

	allyRevivableMask     uint16
	allyHasReviverReady   bool
	allyTeamHasDebuff     bool
	allyMinHPPct          int32
	enemyHasReviveBan     bool
	enemyReviveBanMask    uint16
	enemyHasReviver       bool
	enemyTeamHasDebuff    bool
	enemyZeroFourAlive    bool // 10000201 超武装零四存活且未硬控（非攻击技能惩罚）
	enemyZeroFourPos      int32
	enemyYuiAlive         bool // 10000097 尤伊存活且未硬控（非攻击技能充能追回惩罚）
	enemyYuiPos           int32
	enemyYuiCP            int32
	enemySylviaAlive      bool // 10000198 超武装希尔维娅存活
	enemySylviaS2Ready    bool // S2 就绪且未硬控（敌方援护/反击/追击触发刷 S3）
	enemySylviaPos        int32
	enemyJessiePos        int32
	enemyJessieShotArmed  bool // 10000068 杰西 30 专预约下次受击 70% 群穿追伤
	enemyHasShieldProtCnt int  // 10000183 洛蕾尔 S2 就绪等护盾反击者数量

	basicKillMask uint16
	tlSnap        rtaTimelineSnapshot
	basePlan      rtaTimelinePlan
}

// rtaApexBoardDelta 栈上只读棋盘状态叠加层，承载 Ply-1 / Ply-2 动作对未来 1-2 步战局的确定性推演。
type rtaApexBoardDelta struct {
	active         bool
	actorSide      UnitSide
	actorPos       int32
	usedSkillPos   int32
	usedSkillReset bool

	// 敌方(side 1) 掩码（按 pos 0..15 置位）
	killedMask           uint16
	coreBrokenMask       uint16
	stunMask             uint16 // 眩晕/宕机（敌方跳过下一手）
	skillLockMask        uint16 // 封锁/挑衅（敌方仅限普攻）
	cdExtendedMask       uint16 // 敌方 Cooldown>=2 大招被推入冷却
	strippedImmunityMask uint16 // 敌方增益/免疫/无敌/不屈/反伤被驱散
	defBrokenMask        uint16 // 敌方被挂破防

	// 己方(side 0) 掩码（按 pos 0..15 置位）
	cleansedAllyMask uint16
	allyInvincMask   uint16
	allyImmuneMask   uint16
	allyAtkUpMask    uint16
	allyCritUpMask   uint16
	allyCDResetMask  uint16
	allyCDReducePos  int32
	allyCDReduceAmt  int32

	// 剩余生命值估算
	hpRemain      [2][16]int32
	hpTouchedMask [2]uint16

	// 行动条推演扰动
	tlDelta           rtaTimelineDelta
	selfPushPos       int32
	selfPushDelta     float32
	reactionPushMask  uint16
	reactionPushDelta [16]float32
}

type rtaApexCand struct {
	sk          *CombatSkill
	prof        rtaSkillProfile
	anchor      rtaTargetAnchor
	ply1Score   float64
	delta       rtaApexBoardDelta
	grantsExtra bool
	extraSide   UnitSide
	extraPos    int32
}

// ChooseApexRTAActionLocked 巅峰难度（Apex）RTA 战中战术 AI 主入口。
//
// 纯只读评估、零 RNG、零 actorKeyCache 写入：
//  1. 一次构建栈上 rtaTurnCache 消除重复配表/Buff 扫描；
//  2. 修复 6 项高价值战术盲区（5007/CoreBroken、BanIncrease、延 CD、套装/誓约/超载精准伤害、扩展反击与非攻/1216/杰西感知、CD 感知威胁权）；
//  3. Top-K=4 跨单位 2-Ply（队友连携增量 + 敌方下一手 Minimax 反制）+ 选择性 3-Ply 追加回合链。
func (e *CombatEngine) ChooseApexRTAActionLocked(actor *CombatFighter) (skillPos int32, targetPos int32, ok bool) {
	if e == nil || actor == nil || actor.IsDead || IsFighterStunned(actor) {
		return 0, 0, false
	}

	// 挑衅硬门控（taunt.go:8）：强制普攻挑衅源。
	if taunter := e.tauntSourceLocked(actor); taunter != nil && taunter.Side != actor.Side && !taunter.IsDead {
		if basic := chooseBasicAttack(actor); basic != nil {
			return basic.SkillPos, taunter.Position, true
		}
		if fb := ChooseSkillFor(actor); fb != nil {
			return fb.SkillPos, taunter.Position, true
		}
	}

	var legalSkillsBuf [8]*CombatSkill
	nSkills := rtaApexLegalSkills(actor, &legalSkillsBuf)
	if nSkills == 0 {
		return 0, 0, false
	}

	var tc rtaTurnCache
	e.rtaBuildTurnCacheLocked(actor, &tc)
	if tc.aliveCnt[1] == 0 {
		return 0, 0, false
	}

	// Ply 1：评估全部合法 (skill, anchor)，在严格保持技能多样性（每个合法技能保留最优锚点）
	// 的前提下选出 Top-K=4 候选进入跨单位 2-Ply / Minimax。
	var allCands [32]rtaApexCand
	nAll := 0
	var bestPerSkill [8]int // 存 allCands 下标，-1 表示无
	for i := 0; i < nSkills; i++ {
		bestPerSkill[i] = -1
	}

	var anchorsBuf [8]rtaTargetAnchor
	for si := 0; si < nSkills; si++ {
		sk := legalSkillsBuf[si]
		prof := analyzeRTASkillProfile(sk)
		nAnchors := e.rtaApexLegalAnchorsLocked(actor, sk, prof, &tc, &anchorsBuf)
		for ai := 0; ai < nAnchors && nAll < len(allCands); ai++ {
			anc := anchorsBuf[ai]
			sc, delta, grantsEx, exSide, exPos := e.scoreApexActionLocked(
				actor, sk, prof, anc, 0, &tc, rtaApexBoardDelta{}, 1,
			)
			idx := nAll
			allCands[idx] = rtaApexCand{
				sk:          sk,
				prof:        prof,
				anchor:      anc,
				ply1Score:   sc,
				delta:       delta,
				grantsExtra: grantsEx,
				extraSide:   exSide,
				extraPos:    exPos,
			}
			nAll++
			if prev := bestPerSkill[si]; prev < 0 || sc > allCands[prev].ply1Score+1e-6 ||
				(math.Abs(sc-allCands[prev].ply1Score) <= 1e-6 &&
					rtaActionTieBreakBetter(sk, anc.pos, allCands[prev].sk, allCands[prev].anchor.pos)) {
				bestPerSkill[si] = idx
			}
		}
	}
	if nAll == 0 {
		return 0, 0, false
	}
	if nAll == 1 {
		return allCands[0].sk.SkillPos, allCands[0].anchor.pos, true
	}

	// 挑选 Top-K=4（先保送每个合法技能的最优锚点，剩余名额按 ply1Score 降序填满至 4 个）。
	var picked [32]bool
	var topIdx [rtaApexTopK]int
	nTop := 0

	// 将各技能最优候选按 ply1Score 降序加入，最多取 rtaApexTopK 个
	for pass := 0; pass < nSkills && nTop < rtaApexTopK; pass++ {
		bestI := -1
		for si := 0; si < nSkills; si++ {
			idx := bestPerSkill[si]
			if idx < 0 || picked[idx] {
				continue
			}
			if bestI < 0 || allCands[idx].ply1Score > allCands[bestI].ply1Score+1e-6 ||
				(math.Abs(allCands[idx].ply1Score-allCands[bestI].ply1Score) <= 1e-6 &&
					rtaActionTieBreakBetter(allCands[idx].sk, allCands[idx].anchor.pos, allCands[bestI].sk, allCands[bestI].anchor.pos)) {
				bestI = idx
			}
		}
		if bestI < 0 {
			break
		}
		picked[bestI] = true
		topIdx[nTop] = bestI
		nTop++
	}
	// 用全局次优候选填满剩余槽位至 K=4
	for nTop < rtaApexTopK {
		bestI := -1
		for idx := 0; idx < nAll; idx++ {
			if picked[idx] {
				continue
			}
			if bestI < 0 || allCands[idx].ply1Score > allCands[bestI].ply1Score+1e-6 ||
				(math.Abs(allCands[idx].ply1Score-allCands[bestI].ply1Score) <= 1e-6 &&
					rtaActionTieBreakBetter(allCands[idx].sk, allCands[idx].anchor.pos, allCands[bestI].sk, allCands[bestI].anchor.pos)) {
				bestI = idx
			}
		}
		if bestI < 0 {
			break
		}
		picked[bestI] = true
		topIdx[nTop] = bestI
		nTop++
	}

	// 懒缓存自然顺位队友在空 delta 下的基线最优分（避免重复算 4 次）
	var baseAllyCache [16]float64
	var baseAllyValid [16]bool
	getBaselineAllyBest := func(pos int32) float64 {
		if pos <= 0 || pos >= 16 {
			return 0
		}
		if baseAllyValid[pos] {
			return baseAllyCache[pos]
		}
		f := tc.units[0][pos].fighter
		sc := e.bestApexAllyPly2SimpleLocked(f, rtaApexBoardDelta{}, &tc)
		baseAllyCache[pos] = sc
		baseAllyValid[pos] = true
		return sc
	}

	// Ply 2（跨单位队友连携 + 敌方应对 Minimax）+ 选择性 Ply 3（双追加回合链）
	bestTotal := -1e18
	var bestCand *rtaApexCand

	for ti := 0; ti < nTop; ti++ {
		c := &allCands[topIdx[ti]]
		total := c.ply1Score

		afterPlan := rtaApexSimulateTimeline(tc.tlSnap, c.delta, rtaLookaheadHorizon)
		if afterPlan.count > 0 && afterPlan.steps[0].fighter != nil {
			next := afterPlan.steps[0]
			if next.side == actor.Side {
				// 分支 A：我方下一步出手（自身追加回合 / 爱丽丝单点追回 / 自然 2 速连携）
				ply2Score, ply2Delta, ply2GrantsEx, ply2ExPos := e.bestApexAllyPly2Locked(next.fighter, c.delta, &tc)
				if next.isExtra {
					if ply2Score > 0 {
						total += 0.90 * ply2Score
					} else {
						total += 35.0
					}
					merged := mergeApexBoardDelta(c.delta, ply2Delta)

					// 选择性 3-Ply：仅当 Ply-1 与 Ply-2 均触发合法追加回合且未被 5115/5116 封锁
					if c.grantsExtra && ply2GrantsEx && ply2ExPos > 0 && ply2ExPos < 16 {
						u3 := tc.units[0][ply2ExPos]
						if u3.alive && u3.fighter != nil && (u3.flags&rtaFlagForbidsExtra) == 0 {
							ply3Best := e.bestApexAllyPly2SimpleLocked(u3.fighter, merged, &tc)
							if ply3Best > 0 {
								total += 0.75 * ply3Best
							}
						}
					}

					// 减 CD/重置 CD 协同（例：程青烟 S2 重置乌娜 S3 + 自身追回）
					if c.delta.allyCDReducePos > 0 && c.delta.allyCDReducePos < 16 && c.delta.allyCDReducePos != next.pos {
						if uf := tc.units[0][c.delta.allyCDReducePos].fighter; uf != nil && !uf.IsDead {
							uBase := getBaselineAllyBest(c.delta.allyCDReducePos)
							uAfter := e.bestApexAllyPly2SimpleLocked(uf, merged, &tc)
							if uAfter > uBase {
								total += 0.55 * (uAfter - uBase)
							}
						}
					}

					// 公平性：若追回之后紧接着仍是敌方（steps[1]），评估经 Ply-1+Ply-2 削弱后的敌方反制
					if afterPlan.count >= 2 && afterPlan.steps[1].side != actor.Side && afterPlan.steps[1].fighter != nil {
						eReply := e.bestApexEnemyReplyLocked(afterPlan.steps[1].fighter, merged, &tc)
						total -= 0.45 * eReply
					}
				} else {
					// 自然顺位队友：仅奖励相对基线的增量协同（防重复计分）
					baseBest := getBaselineAllyBest(next.pos)
					synergy := ply2Score - baseBest
					total += 0.55 * synergy

					// 若本次重置了非紧随队友的大招 CD（如慢速核乌娜），补算其解锁增益
					if c.delta.allyCDReducePos > 0 && c.delta.allyCDReducePos < 16 && c.delta.allyCDReducePos != next.pos {
						if uf := tc.units[0][c.delta.allyCDReducePos].fighter; uf != nil && !uf.IsDead {
							uBase := getBaselineAllyBest(c.delta.allyCDReducePos)
							uAfter := e.bestApexAllyPly2SimpleLocked(uf, c.delta, &tc)
							if uAfter > uBase {
								total += 0.45 * (uAfter - uBase)
							}
						}
					}
				}
			} else {
				// 分支 B：敌方紧接着出手 -> 2-Ply 威胁感知 Minimax
				enemyReply := e.bestApexEnemyReplyLocked(next.fighter, c.delta, &tc)
				total -= 0.65 * enemyReply
			}
		}

		if bestCand == nil || total > bestTotal+1e-6 ||
			(math.Abs(total-bestTotal) <= 1e-6 &&
				rtaActionTieBreakBetter(c.sk, c.anchor.pos, bestCand.sk, bestCand.anchor.pos)) {
			bestTotal = total
			bestCand = c
		}
	}

	if bestCand == nil || bestCand.sk == nil || bestCand.anchor.pos <= 0 {
		return 0, 0, false
	}
	return bestCand.sk.SkillPos, bestCand.anchor.pos, true
}

// ---- 1. 栈上每回合单次预计算（零堆分配、纯只读、零 RNG） ----

func rtaApexLegalSkills(actor *CombatFighter, out *[8]*CombatSkill) int {
	if actor == nil || len(actor.Skills) == 0 {
		return 0
	}
	n := 0
	if fighterHasSkillLock(actor) {
		for slot := int32(1); slot <= 4; slot++ {
			s := actor.Skills[slot]
			if s != nil && !s.IsPassive && s.SkillPos == 1 && n < len(out) {
				out[n] = s
				n++
			}
		}
		if n == 0 {
			for _, s := range actor.Skills {
				if s != nil && !s.IsPassive && s.SkillPos == 1 && n < len(out) {
					out[n] = s
					n++
				}
			}
		}
		return n
	}
	for slot := int32(1); slot <= 6; slot++ {
		s := actor.Skills[slot]
		if s == nil || s.IsPassive || isBattleStartOnlyPseudoActive(s) {
			continue
		}
		if s.CurrentCD <= 0 && skillAffordableForNormalCast(actor, s) && n < len(out) {
			out[n] = s
			n++
		}
	}
	if n > 0 {
		return n
	}
	if fb := ChooseSkillFor(actor); fb != nil {
		out[0] = fb
		return 1
	}
	return 0
}

func (e *CombatEngine) rtaApexLegalAnchorsLocked(
	actor *CombatFighter,
	sk *CombatSkill,
	prof rtaSkillProfile,
	tc *rtaTurnCache,
	out *[8]rtaTargetAnchor,
) int {
	if sk == nil || actor == nil {
		return 0
	}
	sideIdx := 0
	enemyIdx := 1
	if actor.Side != tc.actorSide {
		sideIdx = 1
		enemyIdx = 0
	}

	// 1. 敌方池
	if sk.BoxType == 1 {
		if taunter := e.tauntSourceLocked(actor); taunter != nil && taunter.Side != actor.Side && !taunter.IsDead {
			out[0] = rtaTargetAnchor{pos: taunter.Position, fighter: taunter, forced: true}
			return 1
		}
		// 吸火与隐匿过滤（严格零堆栈扫描）
		var afPos [8]int32
		afCnt := 0
		for i := 0; i < tc.aliveCnt[enemyIdx]; i++ {
			p := tc.alivePos[enemyIdx][i]
			u := &tc.units[enemyIdx][p]
			if u.fighter == nil || u.fighter.IsDead {
				continue
			}
			// 检查吸火（与 attractFireTargetPoolLocked 同口径）
			if fighterAttractsFire(u.fighter) {
				afPos[afCnt] = p
				afCnt++
			}
		}
		forced := afCnt > 0
		n := 0
		if afCnt > 0 {
			// 先过滤非隐匿吸火目标
			for i := 0; i < afCnt && n < len(out); i++ {
				u := &tc.units[enemyIdx][afPos[i]]
				if (u.flags & rtaFlagHidden) == 0 {
					out[n] = rtaTargetAnchor{pos: u.pos, fighter: u.fighter, forced: true}
					n++
				}
			}
			if n == 0 {
				for i := 0; i < afCnt && n < len(out); i++ {
					u := &tc.units[enemyIdx][afPos[i]]
					out[n] = rtaTargetAnchor{pos: u.pos, fighter: u.fighter, forced: true}
					n++
				}
			}
			return n
		}
		// 常规非隐匿目标
		for i := 0; i < tc.aliveCnt[enemyIdx] && n < len(out); i++ {
			p := tc.alivePos[enemyIdx][i]
			u := &tc.units[enemyIdx][p]
			if (u.flags & rtaFlagHidden) == 0 {
				out[n] = rtaTargetAnchor{pos: u.pos, fighter: u.fighter, forced: false}
				n++
			}
		}
		if n == 0 {
			for i := 0; i < tc.aliveCnt[enemyIdx] && n < len(out); i++ {
				p := tc.alivePos[enemyIdx][i]
				u := &tc.units[enemyIdx][p]
				out[n] = rtaTargetAnchor{pos: u.pos, fighter: u.fighter, forced: false}
				n++
			}
		}
		if n == 1 {
			out[0].forced = true
		}
		// AOE 敌方池：若所有目标同吃 AOE 且锚点不影响结果，仍仅保留第 1 个合法可见锚点以省去 4× 重复评估！
		// 注：AOE 攻击没有主副目标差异时（全部目标同伤害），所有锚点分值完全等价，仅当单/多目标区分主目标时遍历。
		if prof.isAOE && sk.TargetAmount == -1 && n > 1 && !forced {
			return 1
		}
		return n
	}

	// 2. 己方/自身池
	if IsSelfOnlySkill(sk) {
		out[0] = rtaTargetAnchor{pos: actor.Position, fighter: actor, forced: true}
		return 1
	}
	if prof.isRevive && tc.revivableCnt[sideIdx] > 0 {
		n := 0
		for i := 0; i < tc.revivableCnt[sideIdx] && n < len(out); i++ {
			p := tc.revivablePos[sideIdx][i]
			u := &tc.units[sideIdx][p]
			out[n] = rtaTargetAnchor{pos: u.pos, fighter: u.fighter}
			n++
		}
		if prof.isAOE && n > 1 {
			return 1
		}
		return n
	}

	n := 0
	for i := 0; i < tc.aliveCnt[sideIdx] && n < len(out); i++ {
		p := tc.alivePos[sideIdx][i]
		u := &tc.units[sideIdx][p]
		if prof.excludesSelfAlly && u.fighter == actor && tc.aliveCnt[sideIdx] > 1 {
			continue
		}
		out[n] = rtaTargetAnchor{pos: u.pos, fighter: u.fighter}
		n++
	}
	if n == 0 {
		out[0] = rtaTargetAnchor{pos: actor.Position, fighter: actor, forced: true}
		return 1
	}
	if prof.isAOE && sk.TargetAmount == -1 && n > 1 {
		return 1
	}
	return n
}

func (e *CombatEngine) rtaBuildTurnCacheLocked(actor *CombatFighter, tc *rtaTurnCache) {
	tc.actor = actor
	tc.actorSide = actor.Side
	tc.allyMinHPPct = 100

	alliesMap, enemiesMap := e.rtaSideMapsLocked(actor.Side)
	if actor.Side == SideEnemy {
		tc.enemySide = e.playerSide
	} else {
		tc.enemySide = SideEnemy
	}

	tc.tlSnap = e.rtaCaptureTimelineSnapshotLocked(actor)
	tc.basePlan = rtaSimulateTimelinePlan(tc.tlSnap, rtaTimelineDelta{}, rtaLookaheadHorizon)

	mgr := config.GetConfigManager()

	populateSide := func(team map[int32]*CombatFighter, sideIdx int) {
		for pos := int32(1); pos <= 12; pos++ {
			f := team[pos]
			if f == nil || pos >= 16 {
				continue
			}
			u := &tc.units[sideIdx][pos]
			u.fighter = f
			u.pos = pos
			u.maxHP = f.EffectiveMaxHP()
			if u.maxHP <= 0 {
				u.maxHP = f.MaxHP
			}
			if f.IsDead {
				u.dead = true
				u.atk = float64(f.Atk)
				u.hasReviveSkill, u.hasHealSkill = rtaFighterHasReviveOrHealSkill(f)
				if tc.deadCnt[sideIdx] < len(tc.deadPos[sideIdx]) {
					tc.deadPos[sideIdx][tc.deadCnt[sideIdx]] = pos
					tc.deadCnt[sideIdx]++
				}
				continue
			}

			u.alive = true
			u.hp = f.HP
			u.shield = f.Shield
			u.hpPct = hpPercentOf(f)
			u.effHP = float64(f.HP + f.Shield)
			if u.effHP < 1 {
				u.effHP = 1
			}
			u.atk = float64(f.EffectiveAtk())
			u.def = float64(f.EffectiveDef())
			u.spd = f.EffectiveSpd()
			u.proceeding = f.Proceeding

			if tc.aliveCnt[sideIdx] < len(tc.alivePos[sideIdx]) {
				tc.alivePos[sideIdx][tc.aliveCnt[sideIdx]] = pos
				tc.aliveCnt[sideIdx]++
			}
			if sideIdx == 0 && u.hpPct < tc.allyMinHPPct {
				tc.allyMinHPPct = u.hpPct
			}

			// 单次扫描 f.Buffs 聚合全部状态位、DoT、减益数与可延长增益
			var flags uint32
			if f.Shield > 0 {
				flags |= rtaFlagShield
			}
			for _, b := range f.Buffs {
				if b == nil {
					continue
				}
				// 5007 复归禁止对 Duration==0 的永久/不可解除态也生效（revive_patch_t42.go:193）
				var meta buffStateMeta
				var hasMeta bool
				if mgr != nil {
					meta, hasMeta = cachedBuffStateMeta(mgr, b.StateID)
				}
				if hasMeta && meta.influence == 5007 {
					flags |= rtaFlagReviveBan
				}
				if b.Duration <= 0 {
					continue
				}
				for _, m := range b.Mods {
					if (m.Enum == config.BuffAttrAtk || m.Enum == config.BuffAttrAtkVary) && m.Value > 0 {
						flags |= rtaFlagAtkUp
						break
					}
				}
				if isDOTBuffState(b.StateID) {
					perTick, ok := automaticStatusDOTDamage(f, b)
					var rem float64
					if ok && perTick > 0 {
						rem = float64(perTick) * float64(b.Duration)
					}
					switch {
					case isCorrosionBuffState(b.StateID):
						u.dot.corrCount++
						u.dot.corrDmg += rem
					case isElectricBuffState(b.StateID):
						u.dot.elecCount++
						u.dot.elecDmg += rem
					case isBurnBuffState(b.StateID):
						u.dot.burnCount++
						u.dot.burnDmg += rem
					}
					u.dot.totalDmg += rem
				}
				if !hasMeta {
					continue
				}
				if meta.itemShow == 50999001 {
					flags |= rtaFlagAtkUp
				}
				if meta.itemShow == 50999613 || meta.influence == BuffInfluenceEmpathy {
					flags |= rtaFlagEmpathy
				}
				if meta.typ == 1 {
					flags |= rtaFlagHasAnyBuff
					u.extendBuffCnt++
					switch meta.influence {
					case BuffInfluenceInvincible:
						u.extendBuffVal += 95.0
					case BuffInfluenceImmunity, BuffInfluenceImmortal:
						u.extendBuffVal += 65.0
					case BuffInfluenceShield:
						u.extendBuffVal += 45.0
					default:
						u.extendBuffVal += 35.0
					}
				} else if meta.typ == 2 {
					u.debuffCnt++
				}
				switch meta.influence {
				case BuffInfluenceInvincible:
					flags |= rtaFlagInvincible
				case 5051:
					flags |= rtaFlagLimitedInvinc
				case BuffInfluenceGuaranteedDodge52, BuffInfluenceGuaranteedDodge54:
					flags |= rtaFlagDodge
				case BuffInfluenceImmortal:
					flags |= rtaFlagImmortal
				case BuffInfluenceImmunity:
					flags |= rtaFlagImmunity
				case BuffInfluenceBanIncrease, BuffInfluenceBanNewBuff:
					flags |= rtaFlagBanIncrease
				case BuffInfluenceBanHeal:
					flags |= rtaFlagBanHeal
				case BuffInfluenceDowntime, BuffInfluenceStun:
					flags |= rtaFlagHardCC | rtaFlagStunned
				case BuffInfluenceSkillLock:
					flags |= rtaFlagHardCC | rtaFlagSkillLocked
				case BuffInfluenceTaunt:
					flags |= rtaFlagHardCC
				case BuffInfluenceChain:
					flags |= rtaFlagChainLocked
				case BuffInfluenceForbidExtraTurn, BuffInfluenceVoidExtraTurn:
					flags |= rtaFlagForbidsExtra
				case autoPrioInfluenceDefDown:
					flags |= rtaFlagDefDown
				case t296InfluenceDefUp:
					flags |= rtaFlagDefUp
				case BuffInfluenceMark:
					flags |= rtaFlagMark
				case 28, 1028:
					flags |= rtaFlagReflect
				case 13:
					flags |= rtaFlagCounter13
				case BuffInfluenceFirstAid:
					flags |= rtaFlagFirstAid
				case BuffInfluenceStealth:
					flags |= rtaFlagHidden
				case BuffInfluenceShield:
					flags |= rtaFlagShield
				}
			}
			// 兜底核验复杂隐匿/反伤/禁拉条/免控/无视克制/套装/誓约位
			if (flags&rtaFlagHidden) == 0 && t261IsHidden(f) {
				flags |= rtaFlagHidden
			}
			if (flags&rtaFlagReflect) == 0 && e.targetHasReflectionBuff(f) {
				flags |= rtaFlagReflect
			}
			if (flags&rtaFlagStunned) == 0 && IsFighterStunned(f) {
				flags |= rtaFlagStunned | rtaFlagHardCC
			}
			if (flags&rtaFlagChainLocked) == 0 && fighterHasChainLock(f) {
				flags |= rtaFlagChainLocked
			}
			if (flags&rtaFlagForbidsExtra) == 0 && FighterForbidsExtraTurn(f) {
				flags |= rtaFlagForbidsExtra
			}
			if namedSkillImmunityBlocksForState(f, BuffInfluenceStun, 0) &&
				namedSkillImmunityBlocksForState(f, BuffInfluenceDowntime, 0) {
				flags |= rtaFlagImmuneHardCC
			}
			if t320IgnoresElementCounter(f) || fighterIgnoresElementBeats(f) {
				flags |= rtaFlagIgnoresElem
			}
			if hasT52SuitBuff(f, SuitBuffPenetrate) {
				flags |= rtaFlagSuitPenetrate
			}
			if hasT52SuitBuff(f, SuitBuffVulnerable) {
				flags |= rtaFlagSuitVulnerable
			}
			if len(f.OathRippleIDs) > 0 {
				flags |= rtaFlagHasOath
				u.oathCritRes = oathCritResPermyriad(f)
				u.oathCritMit = oathCritMitPermille(f)
				u.oathCounterBps = oathCounterPermyriad(f)
			}
			u.flags = flags

			u.reactionCap = t61ReactionCapFor(f)
			u.overchargeDR = t114OverchargeDRMul(f)
			if u.overchargeDR <= 0 {
				u.overchargeDR = 1.0
			}

			// 反击基础参数
			directBps := f.Counter + f.T114CounterBonus + superCatCounterPermyriad(f) + fighterCounterRateBuffPermyriad(f) + u.oathCounterBps
			if f.T35ForceCounterOnce && directBps < 10000 {
				directBps = 10000
			}
			if (flags&rtaFlagCounter13) != 0 && directBps < 10000 {
				directBps = 10000
			}
			if directBps > 10000 {
				directBps = 10000
			}
			u.directCounterBps = directBps
			u.namedCounter = b26NamedCounterSkill(f) != nil
			if superCatCanonicalID(f.SuperCatBallID) == 51300033 {
				idx := superCatLvIdx(f.SuperCatSkillLv)
				u.evasion51300033 = sc51300033Evasion[idx]
				u.deflectCounterProb = (float64(sc51300033Evasion[idx]) / 1000.0) * (float64(sc51300033CounterProb[idx]) / 1000.0)
			}

			// 检查 10000068 杰西 30 专预约的下次受击追加群穿伤害（纯 actorKey，严禁写 actorKeyCache！）
			if len(e.t296Shots) > 0 {
				if shot, ok := e.t296Shots[actorKey(f)]; ok {
					u.hasT296PendingShot = true
					u.t296ShotAllFoes = shot.allFoes
					u.t296ShotPierce = shot.pierce
					if sideIdx == 1 {
						tc.enemyJessieShotArmed = true
						tc.enemyJessiePos = pos
					}
				}
			}

			if sideIdx == 0 && u.debuffCnt > 0 {
				tc.allyTeamHasDebuff = true
			}
			if sideIdx == 1 && u.debuffCnt > 0 {
				tc.enemyTeamHasDebuff = true
			}

			// 单次扫描 f.Skills：统计就绪大招/威胁/复活/净化/硬控/反应型被动
			bestScale := u.atk
			bestReadyMult := 0.85
			hasReadyBigAttack := false
			for _, s := range f.Skills {
				if s == nil {
					continue
				}
				// 检测反应型被动（10000201 零四、10000097 尤伊、10000198 希尔维娅、10040012 晓美焰、10000183 洛蕾尔、10000068 杰西）
				if sideIdx == 1 {
					switch s.OverviewID {
					case 15020102, 15020105, 15020106:
						if (flags & rtaFlagHardCC) == 0 {
							tc.enemyZeroFourAlive = true
							tc.enemyZeroFourPos = pos
						}
					case 15009702, 15009711, 15009712, 15009713, 15009714:
						if (flags & rtaFlagHardCC) == 0 {
							tc.enemyYuiAlive = true
							tc.enemyYuiPos = pos
							tc.enemyYuiCP = f.CP
						}
					case 15019802:
						tc.enemySylviaAlive = true
						tc.enemySylviaPos = pos
						if s.CurrentCD == 0 && (flags&rtaFlagHardCC) == 0 {
							tc.enemySylviaS2Ready = true
						}
					case 15401202, 15401211, 15401212, 15401213, 15401214:
						if (flags & rtaFlagHardCC) == 0 {
							u.hasHomuraChase = true
						}
					case 15006802, 15006811, 15006812, 15006813, 15006814:
						tc.enemyJessiePos = pos
						u.hasProtectSkill = true
					case 15018302, 15018304:
						if s.CurrentCD == 0 && (flags&rtaFlagHardCC) == 0 {
							tc.enemyHasShieldProtCnt++
						}
					}
				}
				if s.IsPassive || isBattleStartOnlyPseudoActive(s) {
					continue
				}
				sp := analyzeRTASkillProfile(s)
				if sp.isRevive || sp.isAttackRevive {
					u.hasReviveSkill = true
				}
				if sp.isHeal {
					u.hasHealSkill = true
				}
				if sp.cleansesAllies {
					u.hasCleanseSkill = true
				}
				if sp.appliesHardCC {
					u.hasHardCCSkill = true
				}
				if s.CurrentCD > 0 {
					u.onCDTotalTurns += s.CurrentCD
					if s.CurrentCD > u.maxOnCDTurns {
						u.maxOnCDTurns = s.CurrentCD
					}
				} else if skillAffordableForNormalCast(f, s) {
					if sideIdx == 0 && (sp.isRevive || sp.isAttackRevive) {
						tc.allyHasReviverReady = true
					}
					if s.Cooldown >= 2 || s.SkillPos >= 2 {
						if s.Cooldown >= 2 {
							u.readyBigSkillCnt++
						}
						impact := 25.0
						if sp.isRevive || sp.isAttackRevive {
							impact = 85.0
						} else if sp.grantsInvincible || sp.cleansesAllies || (sp.isHeal && sp.isAOE) {
							impact = 55.0
						} else if sp.appliesHardCC || sp.extendsEnemyCD > 0 || (sp.dispelsEnemy && sp.isAOE) {
							impact = 60.0
						} else if sp.isEnemyPool && ((sp.isAOE && sp.damageMult >= 1.2) || sp.pierceBaseFrac >= 0.50 || sp.damageMult >= 2.0) {
							impact = 65.0
						}
						u.readyHighImpactScore += impact
					}
				}
				if s.BoxType == 1 {
					sc := u.atk
					if s.ScaleByMaxHP {
						if hpS := u.atk*0.5 + float64(u.maxHP)*0.12; hpS > sc {
							sc = hpS
						}
					}
					if s.ScaleByDef {
						if defS := u.atk*0.5 + u.def*0.85; defS > sc {
							sc = defS
						}
					}
					if sc > bestScale {
						bestScale = sc
					}
					if s.CurrentCD <= 0 && skillAffordableForNormalCast(f, s) {
						m := sp.damageMult
						if sp.isAOE {
							m *= 1.35
						}
						if m > bestReadyMult {
							bestReadyMult = m
						}
						if s.Cooldown >= 2 || s.SkillPos >= 3 {
							hasReadyBigAttack = true
						}
					}
				}
			}

			// 兼容测试构造（仅设 Fighter.ID 而未填满被动技能行时仍精准感知 10000201/10000097/10000198/10000068/10000215/10000004）
			if sideIdx == 1 {
				switch f.ID {
				case 10000201:
					if (flags & rtaFlagHardCC) == 0 {
						tc.enemyZeroFourAlive = true
						tc.enemyZeroFourPos = pos
					}
				case 10000097:
					if (flags & rtaFlagHardCC) == 0 {
						tc.enemyYuiAlive = true
						tc.enemyYuiPos = pos
						tc.enemyYuiCP = f.CP
					}
				case 10000198:
					tc.enemySylviaAlive = true
					tc.enemySylviaPos = pos
				case 10000068:
					tc.enemyJessiePos = pos
				case 10000215, 10000004, 10000220, 10000101, 10000108:
					tc.enemyHasReviver = true
				}
				if u.hasReviveSkill {
					tc.enemyHasReviver = true
				}
				if (flags & rtaFlagReviveBan) != 0 {
					tc.enemyHasReviveBan = true
					tc.enemyReviveBanMask |= 1 << uint(pos)
				}
			}

			// 预计算己方核心输出权值 carryVal
			critProb := float64(f.Crit) / 10000.0
			if critProb < 0 || f.CritForbidden {
				critProb = 0
			} else if critProb > 1 {
				critProb = 1
			}
			critMul := float64(f.CritMul) / 1000.0
			if critMul < 1.5 {
				critMul = 1.5
			}
			power := bestScale * bestReadyMult * (1.0 + critProb*(critMul-1.0))
			cv := math.Min(power/75.0, 220.0)
			if hasReadyBigAttack {
				cv += 55.0
			}
			if u.hasReviveSkill && tc.deadCnt[sideIdx] > 0 {
				cv += 50.0
			}
			u.carryVal = cv
		}
	}

	populateSide(alliesMap, 0)
	populateSide(enemiesMap, 1)

	// 预计算双方真实可复活阵亡目标（严格对齐 e.t42RevivableDeadAlliesLocked：检查 5007 复归禁止 + T114CoreBroken）
	allySideReviveBan := tc.enemyHasReviveBan
	if !allySideReviveBan {
		for i := 0; i < tc.deadCnt[0]; i++ {
			p := tc.deadPos[0][i]
			df := tc.units[0][p].fighter
			if df != nil && df != actor && !df.T114CoreBroken {
				tc.units[0][p].reviv = true
				tc.revivablePos[0][tc.revivableCnt[0]] = p
				tc.revivableCnt[0]++
				tc.allyRevivableMask |= 1 << uint(p)
			}
		}
	}
	enemySideReviveBan := false
	for i := 0; i < tc.aliveCnt[0]; i++ {
		if (tc.units[0][tc.alivePos[0][i]].flags & rtaFlagReviveBan) != 0 {
			enemySideReviveBan = true
			break
		}
	}
	if !enemySideReviveBan {
		for i := 0; i < tc.deadCnt[1]; i++ {
			p := tc.deadPos[1][i]
			df := tc.units[1][p].fighter
			if df != nil && !df.T114CoreBroken {
				tc.units[1][p].reviv = true
				tc.revivablePos[1][tc.revivableCnt[1]] = p
				tc.revivableCnt[1]++
			}
		}
	}

	// 二次轻量遍历：预计算敌我双方的分摊、共感、51300015 & t296 护主反击，以及 CD 感知威胁权重 threatVal
	for sideIdx := 0; sideIdx < 2; sideIdx++ {
		for i := 0; i < tc.aliveCnt[sideIdx]; i++ {
			pos := tc.alivePos[sideIdx][i]
			u := &tc.units[sideIdx][pos]
			f := u.fighter

			// 分摊率与承担者
			bestRate := e.guardShareCandidateRateLocked(f)
			var bestProtPos int32
			if bestRate > 0 {
				for _, b := range f.Buffs {
					if b == nil {
						continue
					}
					if p := e.fighterLocked(b.SourceSide, b.SourcePos); p != nil && p != f && !p.IsDead {
						bestProtPos = p.Position
						break
					}
				}
			}
			var empCnt int
			var empLowPos int32
			var empLowHP int32 = math.MaxInt32
			var max15Single, max15Group int32
			var ally15Dmg float64
			var t296Bps int32
			var t296Dmg float64

			for j := 0; j < tc.aliveCnt[sideIdx]; j++ {
				hPos := tc.alivePos[sideIdx][j]
				if hPos == pos {
					continue
				}
				hu := &tc.units[sideIdx][hPos]
				hf := hu.fighter
				if hf == nil || hf.IsDead {
					continue
				}
				if pct, ok := e.t182SharePctWithEngineLocked(hf, f); ok && pct/100.0 > bestRate {
					bestRate = pct / 100.0
					bestProtPos = hPos
				}
				switch superCatCanonicalID(hf.SuperCatBallID) {
				case 51300025:
					if r := sc51300025Share[superCatLvIdx(hf.SuperCatSkillLv)]; r > bestRate {
						bestRate = r
						bestProtPos = hPos
					}
				case 51300036:
					if r := sc51300036Share[superCatLvIdx(hf.SuperCatSkillLv)]; r > bestRate {
						bestRate = r
						bestProtPos = hPos
					}
				case 51300050:
					if r := sc51300050Share[superCatLvIdx(hf.SuperCatSkillLv)]; r > bestRate {
						bestRate = r
						bestProtPos = hPos
					}
				}
				// 5108 共感
				if (u.flags&rtaFlagEmpathy) == 0 && (hu.flags&rtaFlagEmpathy) != 0 && (hu.flags&(rtaFlagInvincible|rtaFlagDodge)) == 0 {
					empCnt++
					eh := hf.HP + hf.Shield
					if eh < empLowHP {
						empLowHP = eh
						empLowPos = hPos
					}
				}
				// 51300015 护主反击 & t296 护盾/无敌/站位护主反击
				if (hu.flags & rtaFlagHardCC) == 0 {
					if superCatCanonicalID(hf.SuperCatBallID) == 51300015 {
						idx := superCatLvIdx(hf.SuperCatSkillLv)
						if sc51300015SingleBps[idx] > max15Single {
							max15Single = sc51300015SingleBps[idx]
						}
						if sc51300015GroupBps[idx] > max15Group {
							max15Group = sc51300015GroupBps[idx]
						}
						if sideIdx == 1 {
							ally15Dmg += rtaQuickCounterHitEstimate(hf, actor, false)
						}
					}
					for _, hsk := range hf.Skills {
						if hsk == nil {
							continue
						}
						switch hsk.OverviewID {
						case 15018302, 15018304: // 洛蕾尔：处于防护罩状态的友军受击反击
							if hsk.CurrentCD <= 0 && (u.flags&rtaFlagShield) != 0 {
								if t296Bps < 10000 {
									t296Bps = 10000
								}
								if sideIdx == 1 {
									t296Dmg += rtaQuickCounterHitEstimate(hf, actor, true)
								}
							}
						case 15009382: // 自身无敌时友军受击反击
							if (hu.flags & rtaFlagInvincible) != 0 {
								if t296Bps < 10000 {
									t296Bps = 10000
								}
								if sideIdx == 1 {
									t296Dmg += rtaQuickCounterHitEstimate(hf, actor, false)
								}
							}
						case 15014402: // 乌苏拉 1 号位护主反击
							if pos == 1 {
								bps := int32(5000)
								if u.hpPct < 50 {
									bps = 10000
								}
								if bps > t296Bps {
									t296Bps = bps
								}
								if sideIdx == 1 {
									t296Dmg += (float64(bps) / 10000.0) * rtaQuickCounterHitEstimate(hf, actor, true)
								}
							}
						case 15016004: // 觉醒护主反击
							if t296Awake16004Ready(hf, hsk) {
								if t296Bps < 10000 {
									t296Bps = 10000
								}
								if sideIdx == 1 {
									t296Dmg += rtaQuickCounterHitEstimate(hf, actor, true)
								}
							}
						}
					}
				}
			}

			if bestRate > 0.80 {
				bestRate = 0.80
			}
			u.shareRate = bestRate
			u.shareProtPos = bestProtPos
			u.empathyCount = empCnt
			u.empathyLowPos = empLowPos
			u.ally51300015SingleBps = max15Single
			u.ally51300015GroupBps = max15Group
			u.ally51300015DmgEst = ally15Dmg
			u.t296ExtraCounterBps = t296Bps
			u.t296ExtraCounterDmg = t296Dmg

			// CD 感知威胁权（Apex 升级版 rtaEnemyThreatWeight）
			w := 0.0
			maxHP := float64(u.maxHP)
			if maxHP < 1 {
				maxHP = 1
			}
			w += math.Min(u.atk/90.0, 55.0)
			if u.atk/maxHP >= 0.22 {
				w += 35.0
			}
			// 复活/治疗/净化/控场核心
			if u.hasReviveSkill {
				w += 95.0
				if tc.deadCnt[sideIdx] > 0 {
					w += 55.0
				}
			} else if u.hasHealSkill {
				w += 55.0
			}
			// CD 感知：就绪 S2/S3 显著抬高威胁，全进 CD 降低威胁
			w += math.Min(u.readyHighImpactScore*0.65, 110.0)
			if u.readyBigSkillCnt == 0 && u.onCDTotalTurns >= 2 {
				w -= math.Min(float64(u.onCDTotalTurns)*12.0, 48.0)
			}
			// 5007 复归禁止持有者：当我方有阵亡队友且复活奶就绪时，极高优先级集火清除！
			if sideIdx == 1 && (u.flags&rtaFlagReviveBan) != 0 {
				if tc.deadCnt[0] > 0 && tc.allyHasReviverReady {
					w += 220.0
				} else if tc.allyHasReviverReady {
					w += 75.0
				}
			}
			// 反应型核心（超武装零四 / 尤伊 / 超武装希尔维娅）高优先级处理
			if sideIdx == 1 {
				switch f.ID {
				case 10000201, 10000097:
					w += 50.0
				case 10000198:
					w += 65.0
				case 10000191, 10040011, 10000217:
					w += 45.0
				}
			}
			// 进度条/破防/标靶/残血
			if u.proceeding >= 0.70 {
				w += 50.0
			}
			if (u.flags & rtaFlagDefDown) != 0 {
				w += 55.0
			}
			if (u.flags & rtaFlagMark) != 0 {
				w += 45.0
			}
			w += float64(100-u.hpPct) * 0.75
			if w < 10.0 {
				w = 10.0
			}
			u.threatVal = w
		}
	}

	// 预计算普攻稳杀掩码（计入精确套装/誓约/超载伤害与分摊/引爆）
	if basic := chooseBasicAttack(actor); basic != nil && basic.BoxType == 1 && !basic.IsPassive {
		bProf := analyzeRTASkillProfile(basic)
		for i := 0; i < tc.aliveCnt[1]; i++ {
			pos := tc.alivePos[1][i]
			fu := &tc.units[1][pos]
			if (fu.flags & (rtaFlagInvincible | rtaFlagLimitedInvinc | rtaFlagDodge | rtaFlagImmortal)) != 0 {
				continue
			}
			estDmg := e.estimateApexSkillDamageLocked(actor, &tc.units[0][actor.Position], fu, basic, bProf, rtaApexBoardDelta{}, 0)
			estDmg += rtaApexDetonateDamage(actor, fu, bProf)
			netDmg := estDmg * (1.0 - fu.shareRate)
			if netDmg >= fu.effHP && pos >= 0 && pos < 16 {
				tc.basicKillMask |= 1 << uint(pos)
			}
		}
	}
}

// ---- 2. Apex 精准伤害估算（含 1218/1213/t114Overcharge/Oath/t320/特殊倍率） ----

func (e *CombatEngine) estimateApexSkillDamageLocked(
	actor *CombatFighter,
	au, tu *rtaUnitCache,
	sk *CombatSkill,
	prof rtaSkillProfile,
	delta rtaApexBoardDelta,
	actorSideIdx int,
) float64 {
	if actor == nil || au == nil || tu == nil || tu.fighter == nil || sk == nil || sk.BoxType != 1 {
		return 0
	}
	target := tu.fighter
	atk := au.atk
	if delta.active && actorSideIdx == 0 && au.pos >= 0 && au.pos < 16 {
		if (delta.allyAtkUpMask&(1<<uint(au.pos))) != 0 && (au.flags&rtaFlagAtkUp) == 0 {
			atk *= 1.50
		}
	}

	// 精确处理核心 Apex 战姬特殊生命/防御缩放
	basePower := atk * prof.damageMult
	switch sk.OverviewID {
	case 15013003, 15013004: // 乌娜 S3: 44.5% ATK + 48.2% self MaxHP
		basePower = atk*0.445 + float64(au.maxHP)*0.482
	case 15013001: // 乌娜 S1: 41.3% ATK + 16.5% self MaxHP
		basePower = atk*0.413 + float64(au.maxHP)*0.165
	case 15006803, 15006804: // 杰西 S3: 半血以下 50.9% 已损生命，否则 15.9% 最大生命
		if au.hpPct < 50 && au.maxHP > au.hp {
			basePower = atk*0.53 + float64(au.maxHP-au.hp)*0.509
		} else {
			basePower = atk*0.53 + float64(au.maxHP)*0.159
		}
	case 15019103, 15019106, 15019110: // 因子北斗 S3: 15.9% ATK + 15.9% 目标最大生命
		basePower = atk*0.159 + float64(tu.maxHP)*0.159
	case 15019801, 15019804: // 超武装希尔维娅 S1: 178.1% DEF
		basePower = au.def * 1.781
	case 15019803, 15019805, 15019806: // 超武装希尔维娅 S3: 137.8% DEF
		basePower = au.def * 1.378
	default:
		if sk.ScaleByMaxHP {
			basePower = (atk*0.5 + float64(au.maxHP)*0.12) * prof.damageMult
		}
		if sk.ScaleByDef {
			basePower = (atk*0.5 + au.def*0.85) * prof.damageMult
		}
		if sk.ScaleBySpeed {
			basePower *= 1.0 + float64(au.spd)/1000000.0
		}
	}

	def := tu.def
	targetPosBit := uint16(0)
	if tu.pos >= 0 && tu.pos < 16 {
		targetPosBit = 1 << uint(tu.pos)
	}
	if delta.active && actorSideIdx == 0 && (delta.defBrokenMask&targetPosBit) != 0 && (tu.flags&rtaFlagDefDown) == 0 {
		def *= 0.30
	}

	pierceFrac := prof.pierceBaseFrac
	if sk.OverviewID == 15020103 || sk.OverviewID == 15020104 { // 超武装零四 S3 按攻差最高 50%/100% 贯穿
		if diff := atk - tu.atk; diff > 0 {
			p := diff * 0.0005
			if p > 0.50 {
				p = 0.50
			}
			if p > pierceFrac {
				pierceFrac = p
			}
		}
	}
	if !prof.isAOE && superCatCanonicalID(actor.SuperCatBallID) == 51300027 && tu.shield > 0 {
		pierceFrac += 0.30
	}
	if prof.breaksShield && tu.shield > 0 && sk.OverviewID == 15000803 {
		pierceFrac = 1.0
	}
	if pierceFrac > 1.0 {
		pierceFrac = 1.0
	}
	// 1218 装甲穿透（单体额外 18% 贯穿）
	if !prof.isAOE && (au.flags&rtaFlagSuitPenetrate) != 0 && def > 0 {
		def *= (1.0 - T61ExtraPierce)
	}
	def *= (1.0 - pierceFrac)
	defFactor := 1.0 - def/(def+500.0)
	if defFactor < 0.15 {
		defFactor = 0.15
	}

	// 属性克制（严格尊重 t320IgnoresElementCounter 与 10000216/10000097/10000090 必克属性）
	elemRel := 0
	if (tu.flags & rtaFlagIgnoresElem) == 0 {
		if prof.forceAdvantageElem || (e != nil && e.skillFullForceAdvantageElementLocked(actor, target, sk)) {
			elemRel = 1
		} else {
			elemRel = ElementBeats(actor.Element, target.Element)
		}
	}
	elemFactor := 1.0
	switch elemRel {
	case 1:
		elemFactor = 1.25
	case -1:
		elemFactor = 0.80
	}

	// 双暴（含誓约「格挡」暴抗与「捍卫」爆伤缓和）
	critBps := actor.Crit
	if delta.active && actorSideIdx == 0 && au.pos >= 0 && au.pos < 16 && (delta.allyCritUpMask&(1<<uint(au.pos))) != 0 {
		critBps += 3000
	}
	if !prof.alwaysCrit && tu.oathCritRes > 0 {
		critBps -= tu.oathCritRes
	}
	critProb := float64(critBps) / 10000.0
	if critProb < 0 {
		critProb = 0
	} else if critProb > 1 {
		critProb = 1
	}
	critMulRaw := actor.CritMul
	if delta.active && actorSideIdx == 0 && au.pos >= 0 && au.pos < 16 && (delta.allyCritUpMask&(1<<uint(au.pos))) != 0 {
		critMulRaw += 300
	}
	if tu.oathCritMit > 0 {
		critMulRaw -= tu.oathCritMit
		if critMulRaw < 1100 {
			critMulRaw = 1100
		}
	}
	critMul := float64(critMulRaw) / 1000.0
	if critMul < 1.5 && tu.oathCritMit == 0 {
		critMul = 1.5
	} else if critMul < 1.1 {
		critMul = 1.1
	}
	if actor.CritForbidden || prof.cannotCrit {
		critProb = 0
	} else if prof.alwaysCrit {
		critProb = 1.0
	}
	critFactor := 1.0 + critProb*(critMul-1.0)

	// 套装 1213 / 超载减伤 / 誓约增减伤 / 标靶 / DoT 增伤 / 猫球
	extraMul := 1.0
	if (au.flags & rtaFlagSuitVulnerable) != 0 {
		if tu.debuffCnt > 0 || (delta.active && actorSideIdx == 0 && (delta.defBrokenMask&targetPosBit) != 0) {
			extraMul *= T61PeelDamageMultiplier
		}
	}
	if (tu.flags & rtaFlagMark) != 0 {
		extraMul *= 1.15
	}
	if tu.overchargeDR > 0 && tu.overchargeDR < 1.0 {
		extraMul *= tu.overchargeDR
	}
	if (au.flags & rtaFlagHasOath) != 0 {
		extraMul *= oathOffenseDamageMultiplier(actor, target, sk, !prof.isAOE, prof.isAOE, oathAttackNormal)
	}
	if (tu.flags & rtaFlagHasOath) != 0 {
		extraMul *= oathDefenseDamageMultiplier(actor, target, false)
	}
	if prof.scalesWithCorrosion && tu.dot.corrCount > 0 {
		extraMul *= 1.0 + 0.15*float64(tu.dot.corrCount)
	}
	if prof.scalesWithBurn && tu.dot.burnCount > 0 {
		extraMul *= 1.0 + 0.20*float64(tu.dot.burnCount)
	}
	if superCatCanonicalID(actor.SuperCatBallID) == 51300011 && tu.debuffCnt > 0 {
		extraMul *= 1.36
	}
	if sk.OverviewID == 15013903 && tu.shield > 0 { // 玉藻前 S3: 护盾值 300% 真伤贯穿
		return basePower*defFactor*elemFactor*critFactor*extraMul + float64(tu.shield)*3.0
	}
	return basePower * defFactor * elemFactor * critFactor * extraMul
}

func rtaApexDetonateDamage(actor *CombatFighter, fu *rtaUnitCache, prof rtaSkillProfile) float64 {
	if fu == nil || !fu.alive || (fu.flags&(rtaFlagInvincible|rtaFlagLimitedInvinc|rtaFlagDodge)) != 0 {
		return 0
	}
	if fu.dot.totalCount() == 0 {
		return 0
	}
	fac := prof.detonateFactor
	if fac <= 0 {
		fac = 1.0
	}
	switch {
	case prof.detonatesAllDOT:
		return fu.dot.totalDmg * fac
	case prof.detonatesBurn:
		return fu.dot.burnDmg * fac
	case prof.detonatesShock:
		return fu.dot.elecDmg * fac
	case !prof.isAOE && actor != nil && superCatCanonicalID(actor.SuperCatBallID) == 51300042 && fu.dot.burnCount > 0:
		return fu.dot.burnDmg * 0.90
	default:
		return 0
	}
}

// ---- 3. 栈上行动条推演（含自身推条与 1216 反应引擎受击拉条） ----

func rtaApexSimulateTimeline(snap rtaTimelineSnapshot, delta rtaApexBoardDelta, maxSteps int) rtaTimelinePlan {
	// 施加自推条与 1216 受击拉条扰动后直接复用栈上 rtaSimulateTimelinePlan
	if delta.selfPushDelta > 0 && delta.selfPushPos > 0 {
		for i := 0; i < snap.nSlots; i++ {
			s := &snap.slots[i]
			if s.side == delta.actorSide && s.pos == delta.selfPushPos && !s.dead && !s.frozen && !s.chainLocked {
				s.proceeding += delta.selfPushDelta
				if s.proceeding > 1.0 {
					s.proceeding = 1.0
				}
				break
			}
		}
	}
	if delta.reactionPushMask != 0 {
		for i := 0; i < snap.nSlots; i++ {
			s := &snap.slots[i]
			if s.side != delta.actorSide && s.pos >= 0 && s.pos < 16 && (delta.reactionPushMask&(1<<uint(s.pos))) != 0 {
				if !s.dead && !s.frozen && !s.chainLocked {
					s.proceeding += delta.reactionPushDelta[s.pos]
					if s.proceeding > 1.0 {
						s.proceeding = 1.0
					}
				}
			}
		}
	}
	return rtaSimulateTimelinePlan(snap, delta.tlDelta, maxSteps)
}

func mergeApexBoardDelta(a, b rtaApexBoardDelta) rtaApexBoardDelta {
	out := a
	out.active = a.active || b.active
	out.killedMask |= b.killedMask
	out.coreBrokenMask |= b.coreBrokenMask
	out.stunMask |= b.stunMask
	out.skillLockMask |= b.skillLockMask
	out.cdExtendedMask |= b.cdExtendedMask
	out.strippedImmunityMask |= b.strippedImmunityMask
	out.defBrokenMask |= b.defBrokenMask
	out.cleansedAllyMask |= b.cleansedAllyMask
	out.allyInvincMask |= b.allyInvincMask
	out.allyImmuneMask |= b.allyImmuneMask
	out.allyAtkUpMask |= b.allyAtkUpMask
	out.allyCritUpMask |= b.allyCritUpMask
	out.allyCDResetMask |= b.allyCDResetMask
	for s := 0; s < 2; s++ {
		if b.hpTouchedMask[s] != 0 {
			for p := int32(1); p < 16; p++ {
				bit := uint16(1 << uint(p))
				if (b.hpTouchedMask[s] & bit) != 0 {
					out.hpRemain[s][p] = b.hpRemain[s][p]
					out.hpTouchedMask[s] |= bit
				}
			}
		}
	}
	if b.active && b.actorPos == a.actorPos {
		out.usedSkillPos = b.usedSkillPos
		out.usedSkillReset = b.usedSkillReset
	}
	return out
}

// ---- 4. Apex Ply-1 / Ply-2 动作评分与棋盘增量生成 ----

func (e *CombatEngine) scoreApexActionLocked(
	actor *CombatFighter,
	sk *CombatSkill,
	prof rtaSkillProfile,
	anchor rtaTargetAnchor,
	actorSideIdx int,
	tc *rtaTurnCache,
	inDelta rtaApexBoardDelta,
	ply int,
) (score float64, outDelta rtaApexBoardDelta, grantsExtra bool, extraSide UnitSide, extraPos int32) {
	outDelta = inDelta
	outDelta.active = true
	outDelta.actorSide = actor.Side
	outDelta.actorPos = actor.Position
	outDelta.usedSkillPos = sk.SkillPos

	au := &tc.units[actorSideIdx][actor.Position]

	// 1. 己方池技能（复活/单点追回/减CD/净化/无敌/护盾治疗/拉条/强化/变身）
	if !prof.isEnemyPool {
		score, outDelta, grantsExtra, extraSide, extraPos = e.scoreApexAllyActionLocked(
			actor, au, sk, prof, anchor, tc, inDelta, ply,
		)
		return score, outDelta, grantsExtra, extraSide, extraPos
	}

	// 2. 敌方池技能
	enemyIdx := 1 - actorSideIdx
	var targets [8]int32
	nTargets := 0
	if prof.isAOE {
		for i := 0; i < tc.aliveCnt[enemyIdx]; i++ {
			p := tc.alivePos[enemyIdx][i]
			if inDelta.active && actorSideIdx == 0 && (inDelta.killedMask&(1<<uint(p))) != 0 {
				continue
			}
			targets[nTargets] = p
			nTargets++
		}
	} else if anchor.fighter != nil && anchor.pos > 0 && anchor.pos < 16 {
		if !inDelta.active || actorSideIdx != 0 || (inDelta.killedMask&(1<<uint(anchor.pos))) == 0 {
			targets[0] = anchor.pos
			nTargets = 1
		}
	}
	if nTargets == 0 {
		return -200.0, outDelta, false, "", 0
	}

	// 检查敌方是否存在匹配 DoT（用于防空交单点引爆大招）
	enemyHasMatchingDOT := false
	if prof.detonatesBurn || prof.detonatesShock || prof.detonatesAllDOT {
		for i := 0; i < tc.aliveCnt[enemyIdx]; i++ {
			fu := &tc.units[enemyIdx][tc.alivePos[enemyIdx][i]]
			if rtaApexDetonateDamage(actor, fu, prof) > 0 {
				enemyHasMatchingDOT = true
				break
			}
		}
	}

	allyCarryNext := tc.basePlan.count > 0 && tc.basePlan.steps[0].side == actor.Side &&
		tc.basePlan.steps[0].fighter != nil && tc.basePlan.steps[0].fighter != actor &&
		tc.units[0][tc.basePlan.steps[0].pos].carryVal >= 95.0

	var killCount int
	var killedMask uint16
	var totalCounterPenalty float64
	var anyNoCounterBonus float64
	var sylviaNeutralized bool

	// 若单体技能附带先驱散全体敌方（如至暗骑士维多利亚 S3）
	if prof.dispelsAllEnemies {
		for i := 0; i < tc.aliveCnt[enemyIdx]; i++ {
			p := tc.alivePos[enemyIdx][i]
			fu := &tc.units[enemyIdx][p]
			bit := uint16(1 << uint(p))
			outDelta.strippedImmunityMask |= bit
			if (fu.flags & (rtaFlagInvincible | rtaFlagLimitedInvinc | rtaFlagDodge | rtaFlagImmortal | rtaFlagImmunity)) != 0 {
				score += 70.0
			}
		}
	}

	for ti := 0; ti < nTargets; ti++ {
		fPos := targets[ti]
		fu := &tc.units[enemyIdx][fPos]
		foe := fu.fighter
		if foe == nil || !fu.alive {
			continue
		}
		isMain := anchor.fighter != nil && fPos == anchor.pos
		foeBit := uint16(1 << uint(fPos))
		preDispelled := inDelta.active && (inDelta.strippedImmunityMask&foeBit) != 0

		baseEstDmg := e.estimateApexSkillDamageLocked(actor, au, fu, sk, prof, inDelta, actorSideIdx)
		detDmg := rtaApexDetonateDamage(actor, fu, prof)
		estTotalDmg := baseEstDmg + detDmg

		// 分摊与无视分摊
		keepShare := t227KeepShare(sk) && !h2YuiS1IgnoreShare(e, sk, actor)
		shareRate := 0.0
		if keepShare {
			shareRate = fu.shareRate
		}
		netDmg := estTotalDmg * (1.0 - shareRate)

		effHP := fu.effHP
		if inDelta.active && (inDelta.hpTouchedMask[enemyIdx]&foeBit) != 0 {
			effHP = float64(inDelta.hpRemain[enemyIdx][fPos])
			if effHP < 1 {
				effHP = 1
			}
		}
		dmgRatio := netDmg / effHP
		if dmgRatio > 1.35 {
			dmgRatio = 1.35
		}

		blocked := !preDispelled && (fu.flags&(rtaFlagInvincible|rtaFlagLimitedInvinc|rtaFlagDodge)) != 0
		immortal := !preDispelled && (fu.flags&rtaFlagImmortal) != 0
		hasReflect := !preDispelled && (fu.flags&rtaFlagReflect) != 0
		hasCounter13 := !preDispelled && (fu.flags&rtaFlagCounter13) != 0
		hasImmunity := !preDispelled && (fu.flags&rtaFlagImmunity) != 0

		// 2a. 无敌 / 必闪 / 不屈 / 强力强化 vs 驱散
		dmgWeight := 1.0
		if blocked {
			if prof.dispelsEnemy {
				score += 265.0
				if allyCarryNext {
					score += 55.0
				}
				dmgWeight = 0.65
				outDelta.strippedImmunityMask |= foeBit
			} else {
				dmgWeight = 0.05
				if !prof.isAOE && !anchor.forced {
					score -= 225.0
					if sk.Cooldown > 0 {
						score -= 125.0
					}
				}
			}
		} else if immortal {
			if prof.dispelsEnemy {
				score += 215.0
				if fu.hpPct <= 20 {
					score += 85.0
				}
				dmgWeight = 0.70
				outDelta.strippedImmunityMask |= foeBit
			} else {
				dmgWeight = 0.10
				if !prof.isAOE && !anchor.forced {
					if fu.hpPct <= 20 {
						score -= 155.0
					}
					if sk.Cooldown > 0 {
						score -= 130.0
					}
				}
			}
		} else if prof.dispelsEnemy {
			if fu.shield > 0 || hasImmunity || hasReflect || hasCounter13 {
				score += 140.0
				if hasCounter13 {
					score += 45.0
				}
				if hasImmunity {
					outDelta.strippedImmunityMask |= foeBit
					if allyCarryNext {
						score += 50.0
					}
				}
			}
		}

		// 护盾特攻（超武装菲蒂 S2/S3、玉藻前 S3）
		if prof.breaksShield && fu.shield > 0 {
			score += 135.0
		}

		// 2b. 反伤规避
		if hasReflect && !prof.dispelsEnemy && (au.flags&(rtaFlagInvincible|rtaFlagLimitedInvinc|rtaFlagDodge)) == 0 {
			if au.hpPct < 60 || au.maxHP < fu.maxHP {
				if !prof.isAOE && !anchor.forced {
					if sk.Cooldown > 0 {
						score -= 125.0
					} else {
						score -= 65.0
					}
				} else {
					score -= 35.0
				}
			}
		}

		// 2c. 真实净伤、斩杀、核心破坏防复活与残血保存大招
		willKill := !blocked && !immortal && netDmg >= effHP
		dmgScore := dmgRatio * 150.0 * dmgWeight
		if willKill {
			killCount++
			killedMask |= foeBit
			outDelta.killedMask |= foeBit
			outDelta.hpRemain[enemyIdx][fPos] = 0
			outDelta.hpTouchedMask[enemyIdx] |= foeBit
			dmgScore += 325.0
			if tc.aliveCnt[enemyIdx] <= 2 || e.Round >= 6 {
				dmgScore += 45.0 // 残局强化斩杀
			}
			foeRank := tc.basePlan.rankOf(foe.Side, fPos)
			if foeRank == 1 {
				dmgScore += 90.0
			} else if foeRank == 2 {
				dmgScore += 45.0
			}
			// 击杀 5007 复归禁止持有者解放我方复活！
			if tc.deadCnt[0] > 0 && tc.allyHasReviverReady && (fu.flags&rtaFlagReviveBan) != 0 {
				dmgScore += 145.0
			}
			// 核心破坏（禁复活）斩杀：针对敌方有复活奶或急救(5002)或自带复活核心（妮欧/苏利尔）
			if prof.inflictsCoreBroken {
				outDelta.coreBrokenMask |= foeBit
				if (fu.flags&rtaFlagFirstAid) != 0 || tc.enemyHasReviver || foe.ID == 10000004 || foe.ID == 10000215 {
					dmgScore += 165.0
					if (fu.flags&rtaFlagFirstAid) != 0 || fu.hasReviveSkill || fu.carryVal >= 120.0 {
						dmgScore += 95.0
					}
				}
			}
			if prof.killTriggerValue > 0 {
				dmgScore += prof.killTriggerValue
			}
			switch superCatCanonicalID(actor.SuperCatBallID) {
			case 51300031, 51300032:
				dmgScore += 75.0
			case 51300052:
				dmgScore += 45.0
			}
			basicCanKill := (tc.basicKillMask & foeBit) != 0
			if !prof.isAOE && sk.Cooldown >= 2 && basicCanKill && tc.aliveCnt[enemyIdx] > 1 &&
				!prof.killResetsSelfCD && prof.selfExtraTurnMode == rtaSelfExtraNone && !prof.inflictsCoreBroken {
				score -= 115.0
			}
			if tc.enemySylviaAlive && fPos == tc.enemySylviaPos {
				sylviaNeutralized = true
			}
		} else if !blocked {
			rem := int32(effHP - netDmg)
			if rem < 1 {
				rem = 1
			}
			outDelta.hpRemain[enemyIdx][fPos] = rem
			outDelta.hpTouchedMask[enemyIdx] |= foeBit
			if prof.inflictsCoreBroken && dmgRatio >= 0.55 && ((fu.flags&rtaFlagFirstAid) != 0 || tc.enemyHasReviver) {
				score += 45.0
			}
		}

		// 2c-2. DoT 引爆 / 延长
		if detDmg > 0 && !blocked {
			detRatio := detDmg / effHP
			if detRatio > 1.5 {
				detRatio = 1.5
			}
			score += detRatio*150.0 + 45.0
		} else if !prof.isAOE && (prof.detonatesBurn || prof.detonatesShock || prof.detonatesAllDOT) && enemyHasMatchingDOT && sk.Cooldown > 0 {
			score -= 85.0
		}
		if prof.extendsEnemyDebuffs && (!hasImmunity || prof.dispelsEnemy) {
			if fu.dot.totalCount() > 0 {
				score += float64(fu.dot.totalCount()) * 65.0
			} else if fu.debuffCnt > 0 {
				score += float64(fu.debuffCnt) * 30.0
			} else if !prof.isAOE && sk.Cooldown > 0 {
				score -= 60.0
			}
		}

		// 2c-3. 分摊 / 共感
		if !keepShare && fu.shareRate > 0 {
			score += 65.0
		}
		if shareRate > 0 && fu.shareProtPos > 0 && fu.shareProtPos < 16 && !blocked {
			prot := &tc.units[enemyIdx][fu.shareProtPos]
			if prot.alive && (prot.flags&(rtaFlagInvincible|rtaFlagLimitedInvinc|rtaFlagDodge|rtaFlagImmortal)) == 0 {
				if estTotalDmg*shareRate >= prot.effHP {
					score += 180.0
				}
			}
		}
		if fu.empathyCount > 0 && !blocked && fu.empathyLowPos > 0 && fu.empathyLowPos < 16 {
			empU := &tc.units[enemyIdx][fu.empathyLowPos]
			hpLoss := netDmg - float64(fu.shield)
			if hpLoss > 0 && empU.alive {
				empDmg := hpLoss * 0.40
				score += math.Min(empDmg/empU.effHP, 1.0) * 105.0
				if empDmg >= empU.effHP && (empU.flags&rtaFlagImmortal) == 0 {
					score += 210.0
				}
			}
		}

		// 2c-4. 扩展反击风险（含 t60 / 51300015/33/58 / bsInfluence=13 / t296 护主护盾无敌反击 / 晓美焰非反击追击 / 杰西 30 专反击群穿）
		noCounter := prof.staticNoCounter && (!t67GainConditionalNoCounter(sk) || (au.flags&rtaFlagHasAnyBuff) != 0)
		directBps := fu.directCounterBps
		if prof.dispelsEnemy && hasCounter13 {
			directBps -= 10000
			if directBps < 0 {
				directBps = 0
			}
		}
		ally15Bps := fu.ally51300015SingleBps
		if prof.isAOE {
			ally15Bps = fu.ally51300015GroupBps
		}
		if noCounter {
			if directBps >= 2000 || fu.evasion51300033 > 0 || ally15Bps >= 1200 || fu.t296ExtraCounterBps >= 2500 {
				bonus := 65.0 + float64(directBps)/10000.0*95.0
				if ally15Bps >= 1200 {
					bonus += 35.0
				}
				if fu.t296ExtraCounterBps >= 2500 {
					bonus += 55.0
				}
				if bonus > anyNoCounterBonus {
					anyNoCounterBonus = bonus
				}
			}
		} else if (au.flags & (rtaFlagInvincible | rtaFlagLimitedInvinc | rtaFlagDodge)) == 0 {
			var totalCDmg float64
			if !willKill && (fu.flags&rtaFlagHardCC) == 0 {
				prob := float64(directBps) / 10000.0
				if fu.deflectCounterProb > 0 {
					prob = 1.0 - (1.0-prob)*(1.0-fu.deflectCounterProb)
				}
				if prob > 0 {
					totalCDmg += prob * rtaQuickCounterHitEstimate(foe, actor, fu.namedCounter)
				}
			}
			if ally15Bps > 0 {
				totalCDmg += (float64(ally15Bps) / 10000.0) * fu.ally51300015DmgEst
			}
			if fu.t296ExtraCounterDmg > 0 {
				totalCDmg += fu.t296ExtraCounterDmg
			}
			ratio := totalCDmg / au.effHP
			if ratio > 0.04 {
				pen := ratio * 240.0
				if au.hpPct < 55 {
					pen *= 1.35
				}
				if ratio >= 0.60 {
					pen += 95.0
				}
				if pen > 260.0 {
					pen = 260.0
				}
				if prof.isAOE {
					totalCounterPenalty += pen * 0.65
				} else if !anchor.forced {
					totalCounterPenalty += pen
				}
			}
		}
		// 晓美焰受击非反击群追延 CD（不吃禁反击，非致命且未硬控时轻度惩罚）
		if fu.hasHomuraChase && !willKill && !prof.appliesHardCC && !anchor.forced {
			totalCounterPenalty += 55.0
		}
		// 10000068 杰西 30 专预约下次受击 70% 贯穿群追伤：严防非致命大伤触发反杀全队！
		if fu.hasT296PendingShot && !willKill && !blocked && netDmg > 0 {
			shotPen := 145.0
			if fu.t296ShotAllFoes {
				shotPen += 65.0
			}
			if tc.allyMinHPPct < 55 {
				shotPen += 55.0
			}
			if !anchor.forced {
				totalCounterPenalty += shotPen
			}
		}

		// 2d. 目标威胁度（含 CD 感知 / 5007 / 反应核 / 前瞻顺位 / 属性克制）
		threat := fu.threatVal
		if r := tc.basePlan.rankOf(foe.Side, fPos); r == 1 {
			threat += 48.0
		} else if r == 2 {
			threat += 22.0
		}
		if (fu.flags & rtaFlagIgnoresElem) == 0 {
			rel := ElementBeats(actor.Element, foe.Element)
			if prof.forceAdvantageElem {
				rel = 1
			}
			switch rel {
			case 1:
				threat += 30.0
			case -1:
				threat -= 25.0
			}
		}
		if !blocked && !immortal {
			dmgScore += threat * dmgWeight
		} else if prof.dispelsEnemy {
			dmgScore += threat * 0.60
		}
		if isMain {
			score += dmgScore
		} else {
			score += dmgScore * 0.85
		}

		// 2e. 隐匿单位反制
		if prof.isAOE && (fu.flags&rtaFlagHidden) != 0 {
			score += 110.0
			if fu.hpPct < 55 {
				score += 85.0
			}
		}

		// 2f. 有效控制 / 高价值减益 / 敌方延 CD / DoT / 击退窗口
		foeImmune := hasImmunity && !prof.dispelsEnemy && !prof.dispelsAllEnemies
		willHardCC := false
		if !foeImmune {
			if prof.appliesHardCC && (fu.flags&rtaFlagHardCC) == 0 && !willKill && (fu.flags&rtaFlagImmuneHardCC) == 0 {
				willHardCC = true
				if sk.OverviewID == 15018503 || sk.OverviewID == 15018505 || sk.OverviewID == 15018507 || sk.OverviewID == 15018508 ||
					sk.OverviewID == 15003301 || sk.OverviewID == 15006801 || sk.OverviewID == 15013001 ||
					sk.OverviewID == 15018303 || sk.OverviewID == 15018311 || sk.OverviewID == 15018312 || sk.OverviewID == 15018313 || sk.OverviewID == 15018314 {
					outDelta.skillLockMask |= foeBit
				} else {
					outDelta.stunMask |= foeBit
				}
				if tc.enemySylviaAlive && fPos == tc.enemySylviaPos {
					sylviaNeutralized = true
				}
				ccVal := 90.0
				foeRank := tc.basePlan.rankOf(foe.Side, fPos)
				if foeRank == 1 {
					ccVal += 90.0
				} else if foeRank == 2 || fu.proceeding >= 0.65 {
					ccVal += 55.0
				}
				if fu.hasReviveSkill || fu.hasHealSkill || fu.readyBigSkillCnt > 0 {
					ccVal += 45.0
				}
				score += ccVal
			}
			// 敌方延 CD（阿黛拉 S2 / SP北斗 S3 / 缘 S3 / 普通北斗 30专 / 梅瑞狄斯 S3）
			if prof.extendsEnemyCD > 0 && !willKill {
				outDelta.cdExtendedMask |= foeBit
				if fu.readyBigSkillCnt > 0 {
					ext := prof.extendsEnemyCD
					if ext > 3 {
						ext = 3
					}
					cdVal := (75.0 + float64(fu.readyBigSkillCnt-1)*45.0 + fu.readyHighImpactScore*0.45) * (0.75 + 0.25*float64(ext))
					foeRank := tc.basePlan.rankOf(foe.Side, fPos)
					if foeRank == 1 {
						cdVal *= 1.45
					} else if foeRank == 2 || fu.proceeding >= 0.65 {
						cdVal *= 1.20
					}
					score += cdVal
				}
			}
			if prof.appliesHighDebuff && !willKill {
				debBonus := 55.0 + threat*0.25
				if prof.grantsDefDown {
					outDelta.defBrokenMask |= foeBit
					if allyCarryNext && (fu.flags&rtaFlagDefDown) == 0 {
						debBonus += 65.0
					}
				}
				score += debBonus
			}
			if prof.appliesDOT && !willKill {
				score += 45.0
			}
			if prof.pullsEnemyGauge && !willKill && (fu.flags&rtaFlagChainLocked) == 0 && fu.proceeding >= 0.35 {
				pullBonus := 40.0 + float64(fu.proceeding)*75.0
				if tc.basePlan.rankOf(foe.Side, fPos) == 1 {
					pullBonus += 45.0
				}
				score += pullBonus
			}
		}

		// 2f-1. 1216 反应引擎非致命刮痧推条插队惩罚（如 6 反鹿目圆：除非稳杀/硬控/延CD/击退，否则严禁轻蹭送她超车清屏！）
		if fu.reactionCap > 0 && !willKill && !willHardCC && !blocked &&
			(fu.flags&rtaFlagChainLocked) == 0 && (fu.flags&rtaFlagHardCC) == 0 &&
			(prof.extendsEnemyCD == 0 || foeImmune) && netDmg > 0 {
			hpLostPct := netDmg / float64(max(fu.maxHP, 1)) * 100.0
			if hpLostPct >= 10.0 {
				hops := int32(hpLostPct / 10.0)
				if hops > fu.reactionCap {
					hops = fu.reactionCap
				}
				estPush := float32(hops) * 0.05 * float32(fu.reactionCap)
				if estPush > 0.45 {
					estPush = 0.45
				}
				// 若我方同时击退了她且击退量覆盖了反应引擎推条，则不罚
				netReactionPush := estPush
				if prof.pullsEnemyGauge && !foeImmune {
					netReactionPush -= prof.enemyGaugePullPct
				}
				if netReactionPush > 0.05 {
					outDelta.reactionPushMask |= foeBit
					outDelta.reactionPushDelta[fPos] = netReactionPush
					// 估算触发超车惩罚：对方有就绪大招或为高威胁核且会推进到 >= 0.85
					pen := float64(fu.reactionCap) * 55.0
					if fu.proceeding+netReactionPush >= 0.85 {
						pen += float64(fu.reactionCap) * 35.0
					}
					if fu.readyBigSkillCnt > 0 {
						pen += 55.0
					}
					if !anchor.forced {
						score -= pen
					}
				}
			}
		}
	}

	// 敌方 10000198 超武装希尔维娅 S2 就绪时，触发援护/追击且未击杀/硬控她时施加惩罚
	if tc.enemySylviaS2Ready && prof.triggersAllyAssist && !sylviaNeutralized {
		if killCount == 0 {
			score -= 115.0
		} else {
			score -= 35.0
		}
	}

	if totalCounterPenalty > 340.0 {
		totalCounterPenalty = 340.0
	}
	score -= totalCounterPenalty
	score += anyNoCounterBonus

	// 更新行动条推演扰动
	outDelta.tlDelta.killedEnemyMask = killedMask
	outDelta.tlDelta.pullEnemySide = tc.enemySide
	if prof.pullsEnemyGauge {
		if prof.isAOE {
			outDelta.tlDelta.pullEnemyPos = -1
		} else {
			outDelta.tlDelta.pullEnemyPos = anchor.pos
		}
		outDelta.tlDelta.pullEnemyDelta = prof.enemyGaugePullPct
		if ply == 1 {
			afterPull := rtaSimulateTimelinePlan(tc.tlSnap, outDelta.tlDelta, rtaLookaheadHorizon)
			if tc.basePlan.count > 0 && afterPull.count > 0 &&
				tc.basePlan.steps[0].side != actor.Side && afterPull.steps[0].side == actor.Side {
				score += 95.0
			}
		}
	}
	if prof.selfGaugePushPct > 0 {
		outDelta.selfPushPos = actor.Position
		outDelta.selfPushDelta = prof.selfGaugePushPct
		if e.Round <= 2 && prof.selfGaugePushPct >= 0.45 {
			score += 45.0 // 首轮高自推连动（阿黛拉 S3 / 篝 S2 / 狸鞠 S3 / 伊莎贝尔 S3）
		}
	}

	// 多杀 / 攻击池附带复活（SP 蕾拉 S3）/ 附带全队不屈 / 自身无敌 / 附带全队拉条净化治疗
	if killCount >= 2 {
		score += float64(killCount-1) * 145.0
	}
	if prof.isAttackRevive {
		if tc.revivableCnt[0] > 0 {
			score += 340.0
		} else if tc.deadCnt[0] > 0 && tc.enemyHasReviveBan && (killedMask&tc.enemyReviveBanMask) == 0 {
			// 阵亡队友被 5007 封锁且本击未能击杀 5007 持有者 -> 轻度扣分保留 S3 复活
			score -= 80.0
		}
	}
	if prof.grantsTeamImmortal {
		if tc.allyMinHPPct < 50 {
			score += 130.0
		} else {
			score += 45.0
		}
	}
	if prof.grantsSelfInvinc {
		outDelta.allyInvincMask |= 1 << uint(actor.Position)
		score += 45.0
	}
	if prof.grantsInvincible && prof.isEnemyPool { // 缘 S3 附带全队限次无敌
		for i := 0; i < tc.aliveCnt[0]; i++ {
			p := tc.alivePos[0][i]
			if (tc.units[0][p].flags & rtaFlagBanIncrease) == 0 {
				outDelta.allyInvincMask |= 1 << uint(p)
			}
		}
		score += 85.0
	}
	if prof.pushesAllyGauge {
		pushAmt := prof.allyGaugePushPct
		if pushAmt <= 0 {
			pushAmt = 0.15
		}
		// 敌方超武装零四压制我方拉条（单体 -85%，群体 -35%）
		if tc.enemyZeroFourAlive {
			pushAmt *= 0.65
		}
		outDelta.tlDelta.pushAllySide = actor.Side
		outDelta.tlDelta.pushAllyPos = -1
		outDelta.tlDelta.pushAllyDelta = pushAmt
		if ply == 1 {
			score += e.rtaApexGaugePushScoreLocked(actor, -1, true, pushAmt, tc)
		} else {
			score += 90.0
		}
	}
	if prof.cleansesAllies {
		for i := 0; i < tc.aliveCnt[0]; i++ {
			p := tc.alivePos[0][i]
			u := &tc.units[0][p]
			outDelta.cleansedAllyMask |= 1 << uint(p)
			if (u.flags & rtaFlagHardCC) != 0 {
				score += 140.0
			}
		}
	}
	if prof.grantsAtkUp && prof.isEnemyPool { // 如 SP 妮欧 S2 全队加攻
		for i := 0; i < tc.aliveCnt[0]; i++ {
			p := tc.alivePos[0][i]
			if (tc.units[0][p].flags & rtaFlagBanIncrease) == 0 {
				outDelta.allyAtkUpMask |= 1 << uint(p)
			}
		}
	}
	if prof.grantsShield || prof.isHeal {
		if tc.allyMinHPPct < 50 {
			score += 75.0
		}
	}

	// 开局前两回合节奏加权：群驱/群控/延 CD 优先于盲目普攻
	if e.Round <= 2 && prof.isAOE && (prof.dispelsEnemy || prof.appliesHardCC || prof.extendsEnemyCD > 0) {
		score += 40.0
	}

	// 检查自身追加回合（受 5115/5116 门控）
	if (au.flags&rtaFlagForbidsExtra) == 0 && rtaApexGrantsSelfExtraTurn(actor, au, sk, prof, tc.aliveCnt[enemyIdx], killCount, tc.allyTeamHasDebuff) {
		grantsExtra = true
		extraSide = actor.Side
		extraPos = actor.Position
		outDelta.tlDelta.extraSide = actor.Side
		outDelta.tlDelta.extraPos = actor.Position
		outDelta.usedSkillReset = prof.killResetsSelfCD && killCount > 0
	}

	return score, outDelta, grantsExtra, extraSide, extraPos
}

func rtaApexGrantsSelfExtraTurn(
	actor *CombatFighter,
	au *rtaUnitCache,
	sk *CombatSkill,
	prof rtaSkillProfile,
	enemyAliveCnt int,
	estKills int,
	teamHasDebuff bool,
) bool {
	if actor == nil || au == nil || sk == nil || (au.flags&rtaFlagForbidsExtra) != 0 {
		return false
	}
	switch prof.selfExtraTurnMode {
	case rtaSelfExtraAlways:
		return true
	case rtaSelfExtraOnKill:
		return estKills > 0
	case rtaSelfExtraOnCrit:
		return prof.alwaysCrit || (!actor.CritForbidden && !prof.cannotCrit && actor.Crit >= 8000)
	case rtaSelfExtraOnMultiCrit:
		return (prof.alwaysCrit || (!actor.CritForbidden && !prof.cannotCrit && actor.Crit >= 8000)) && prof.isAOE && enemyAliveCnt >= 2
	case rtaSelfExtraOnTeamDebuf:
		return teamHasDebuff
	default:
		return false
	}
}

// scoreApexAllyActionLocked Apex 己方池评分（覆盖 5007/CoreBroken、BanIncrease、非攻触发零四/尤伊惩罚、精准 CD/推条/追加回合）。
func (e *CombatEngine) scoreApexAllyActionLocked(
	actor *CombatFighter,
	au *rtaUnitCache,
	sk *CombatSkill,
	prof rtaSkillProfile,
	anchor rtaTargetAnchor,
	tc *rtaTurnCache,
	inDelta rtaApexBoardDelta,
	ply int,
) (score float64, outDelta rtaApexBoardDelta, grantsExtra bool, extraSide UnitSide, extraPos int32) {
	outDelta = inDelta
	outDelta.active = true
	outDelta.actorSide = actor.Side
	outDelta.actorPos = actor.Position
	outDelta.usedSkillPos = sk.SkillPos

	if prof.excludesSelfAlly && anchor.fighter == actor {
		return -420.0, outDelta, false, "", 0
	}

	var teamSaving bool

	// 1a. 复活：严格只认可复活阵亡目标（e.t42RevivableDeadAlliesLocked 口径）
	if prof.isRevive {
		if tc.revivableCnt[0] > 0 {
			teamSaving = true
			score += 530.0
			if anchor.pos > 0 && anchor.pos < 16 {
				du := &tc.units[0][anchor.pos]
				if du.dead && du.reviv {
					score += du.atk / 80.0
					if du.hasReviveSkill || du.hasHealSkill {
						score += 65.0
					}
				}
			}
		} else {
			// 0 人可复活（无阵亡、全被核心破坏、或敌方 5007 复归禁止封锁）
			if !prof.isHeal && !prof.cleansesAllies && !prof.grantsInvincible {
				// 纯复活技绝不空放！
				score -= 360.0
			} else if tc.deadCnt[0] > 0 && tc.enemyHasReviveBan {
				// 有阵亡队友被 5007 封锁时，保留复活大招待击杀 5007 后再用（除非存活队友濒危/硬控）
				if tc.allyMinHPPct >= 45 {
					score -= 260.0
				} else {
					score -= 80.0
				}
			} else if tc.allyMinHPPct >= 60 {
				score -= 240.0
			}
		}
	}

	// 1a-2. 自身专用减大招 CD 增益（超武装希尔维娅 S2 15019802）
	if prof.isSelfOnlyCDCut {
		s3 := actor.Skills[3]
		if s3 != nil && s3.CurrentCD > 0 {
			score += 210.0 + float64(s3.CurrentCD)*55.0
			outDelta.allyCDResetMask |= 1 << uint(actor.Position)
			outDelta.allyCDReducePos = actor.Position
			outDelta.allyCDReduceAmt = 3
		} else if au.debuffCnt == 0 && (au.flags&rtaFlagDefUp) != 0 {
			score -= 180.0
		} else if au.debuffCnt == 0 {
			score -= 85.0 // S3 已就绪且无减益时直接开 S3，不浪费回合空放 S2
		}
		if au.debuffCnt > 0 {
			score += float64(au.debuffCnt) * 55.0
			outDelta.cleansedAllyMask |= 1 << uint(actor.Position)
		}
		if au.maxHP < 25000 && (au.flags&rtaFlagChainLocked) == 0 {
			steps := (25000 - au.maxHP + 999) / 1000
			pct := float32(steps) * 0.08
			if pct > 0.48 {
				pct = 0.48
			}
			outDelta.selfPushPos = actor.Position
			outDelta.selfPushDelta = pct
		}
	}

	// 1b. 友方单点追加回合（爱丽丝 15006302/04 等，Ply-2 会精确推演目标行动，Ply-1 仅做基础评估防重复计分）
	if prof.grantsAllyExtraTurn && anchor.pos > 0 && anchor.pos < 16 {
		tu := &tc.units[0][anchor.pos]
		if (tu.flags & rtaFlagForbidsExtra) != 0 {
			score -= 340.0
		} else if (tu.flags&rtaFlagHardCC) != 0 && !prof.cleansesAllies {
			score -= 240.0
		} else {
			score += 130.0 + tu.carryVal*0.75
			if tc.basePlan.rankOf(actor.Side, anchor.pos) == 1 || tu.proceeding >= 0.92 {
				score -= 95.0
			} else {
				score += float64(1.0-tu.proceeding) * 70.0
			}
			if sk.OverviewID == 15006302 || sk.OverviewID == 15006304 {
				score += 40.0
				outDelta.selfPushPos = actor.Position
				outDelta.selfPushDelta = 0.40
			}
			grantsExtra = true
			extraSide = actor.Side
			extraPos = anchor.pos
			outDelta.tlDelta.extraSide = actor.Side
			outDelta.tlDelta.extraPos = anchor.pos
		}
	}

	// 1c. 友方减 CD / 全技能重置（卡罗琳 S3 / 程青烟 S2 / 莫丽丝 S2 / SP 小孔雀 S2）
	if prof.reducesAllyCD > 0 && !prof.isSelfOnlyCDCut {
		var tPosList [8]int32
		nt := 0
		if prof.isAOE {
			for i := 0; i < tc.aliveCnt[0]; i++ {
				tPosList[nt] = tc.alivePos[0][i]
				nt++
			}
		} else if anchor.pos > 0 && anchor.pos < 16 {
			tPosList[0] = anchor.pos
			nt = 1
		}
		var totalShaved, totalUnlocked int32
		var bestCDTargetPos int32
		var bestCDTargetVal float64
		for i := 0; i < nt; i++ {
			tp := tPosList[i]
			tu := &tc.units[0][tp]
			if !tu.alive || tu.fighter == nil {
				continue
			}
			var shaved, unlocked int32
			for _, s := range tu.fighter.Skills {
				if s == nil || s.IsPassive || s.CurrentCD <= 0 {
					continue
				}
				red := s.CurrentCD
				if red > prof.reducesAllyCD {
					red = prof.reducesAllyCD
				}
				shaved += red
				if s.CurrentCD-red == 0 && s.Cooldown >= 2 {
					unlocked++
				}
			}
			totalShaved += shaved
			totalUnlocked += unlocked
			if shaved > 0 {
				outDelta.allyCDResetMask |= 1 << uint(tp)
				cdBonus := float64(shaved)*75.0 + float64(unlocked)*150.0 + tu.carryVal*0.65
				if tc.revivableCnt[0] > 0 && tu.hasReviveSkill {
					cdBonus += 185.0
				} else if tu.hasHealSkill && tc.allyMinHPPct < 55 {
					cdBonus += 80.0
				}
				if r := tc.basePlan.rankOf(actor.Side, tp); r == 1 || r == 2 {
					cdBonus += 45.0
				}
				score += cdBonus
				if cdBonus > bestCDTargetVal {
					bestCDTargetVal = cdBonus
					bestCDTargetPos = tp
				}
			}
		}
		if bestCDTargetPos > 0 {
			outDelta.allyCDReducePos = bestCDTargetPos
			outDelta.allyCDReduceAmt = prof.reducesAllyCD
		}
		if totalShaved == 0 {
			if !prof.isHeal && !prof.pushesAllyGauge && !prof.cleansesAllies && !prof.grantsInvincible {
				score -= 260.0
			}
		}
	}

	// 1d. 净化弱化/解控
	if prof.cleansesAllies {
		var tPosList [8]int32
		nt := 0
		if prof.isAOE {
			for i := 0; i < tc.aliveCnt[0]; i++ {
				tPosList[nt] = tc.alivePos[0][i]
				nt++
			}
		} else if anchor.pos > 0 && anchor.pos < 16 {
			tPosList[0] = anchor.pos
			nt = 1
		}
		for i := 0; i < nt; i++ {
			tp := tPosList[i]
			tu := &tc.units[0][tp]
			if !tu.alive {
				continue
			}
			outDelta.cleansedAllyMask |= 1 << uint(tp)
			if (tu.flags & rtaFlagHardCC) != 0 {
				teamSaving = true
				score += 245.0
				if !prof.isAOE {
					score += tu.carryVal * 0.35
				}
			}
			if (tu.flags & rtaFlagBanIncrease) != 0 {
				score += 55.0 // 先净化解除不可强化
			}
			if tu.debuffCnt >= 2 {
				score += 95.0 + float64(tu.debuffCnt)*25.0
			} else if tu.debuffCnt == 1 {
				score += 35.0
			}
		}
	}

	// 1e. 友方无敌（避开 BanIncrease 不可强化！）
	if prof.grantsInvincible {
		var tPosList [8]int32
		nt := 0
		if prof.isAOE {
			for i := 0; i < tc.aliveCnt[0]; i++ {
				tPosList[nt] = tc.alivePos[0][i]
				nt++
			}
		} else if anchor.pos > 0 && anchor.pos < 16 {
			tPosList[0] = anchor.pos
			nt = 1
		}
		enemyNext := tc.basePlan.count > 0 && tc.basePlan.steps[0].side != actor.Side
		appliedCnt := 0
		blockedBanInc := 0
		for i := 0; i < nt; i++ {
			tp := tPosList[i]
			tu := &tc.units[0][tp]
			if !tu.alive {
				continue
			}
			if !prof.cleansesAllies && (tu.flags&rtaFlagBanIncrease) != 0 {
				blockedBanInc++
				if !prof.isAOE {
					score -= 175.0
				}
				continue
			}
			if (tu.flags & rtaFlagInvincible) != 0 {
				if !prof.isAOE {
					score -= 90.0
				}
				continue
			}
			appliedCnt++
			outDelta.allyInvincMask |= 1 << uint(tp)
			var invVal float64
			switch {
			case tu.hpPct < 45:
				teamSaving = true
				invVal = 220.0 + float64(45-tu.hpPct)*3.5 + tu.carryVal*0.45
				if enemyNext {
					invVal += 60.0
				}
			case tu.hpPct < 75:
				invVal = 90.0 + tu.carryVal*0.30
				if enemyNext {
					invVal += 40.0
				}
			default:
				invVal = 40.0 + tu.carryVal*0.18
				if enemyNext && tu.fighter != actor {
					invVal += 30.0
				}
			}
			score += invVal
		}
		if prof.isAOE && appliedCnt == 0 && blockedBanInc > 0 && !prof.isHeal && !prof.cleansesAllies {
			score -= 180.0
		}
	}

	// 1f. 延长友方增益
	if prof.extendsAllyBuffs {
		if prof.isAOE {
			for i := 0; i < tc.aliveCnt[0]; i++ {
				score += tc.units[0][tc.alivePos[0][i]].extendBuffVal * 0.55
			}
		} else if anchor.pos > 0 && anchor.pos < 16 {
			score += tc.units[0][anchor.pos].extendBuffVal
		}
	}

	// 1g. 治疗与护盾（避开 BanHeal 与非治疗护盾下的 BanIncrease）
	if prof.isHeal || prof.grantsShield {
		var tPosList [8]int32
		nt := 0
		if prof.isAOE {
			for i := 0; i < tc.aliveCnt[0]; i++ {
				tPosList[nt] = tc.alivePos[0][i]
				nt++
			}
		} else if anchor.pos > 0 && anchor.pos < 16 {
			tPosList[0] = anchor.pos
			nt = 1
		}
		var sumPct int32
		minPct := int32(100)
		validCnt := 0
		for i := 0; i < nt; i++ {
			tp := tPosList[i]
			tu := &tc.units[0][tp]
			if !tu.alive {
				continue
			}
			if prof.isHeal && !prof.grantsShield && !prof.cleansesAllies && (tu.flags&rtaFlagBanHeal) != 0 {
				continue
			}
			if !prof.isHeal && prof.grantsShield && !prof.cleansesAllies && (tu.flags&rtaFlagBanIncrease) != 0 {
				continue
			}
			validCnt++
			sumPct += tu.hpPct
			if tu.hpPct < minPct {
				minPct = tu.hpPct
			}
			if prof.isHeal && (prof.cleansesAllies || (tu.flags&rtaFlagBanHeal) == 0) {
				healedHP := tu.hp + int32(float64(tu.maxHP)*0.30)
				if healedHP > tu.maxHP {
					healedHP = tu.maxHP
				}
				outDelta.hpRemain[0][tp] = healedHP + tu.shield
				outDelta.hpTouchedMask[0] |= 1 << uint(tp)
			}
		}
		if validCnt > 0 {
			avgPct := sumPct / int32(validCnt)
			switch {
			case minPct < 40:
				teamSaving = true
				score += 325.0 + float64(40-minPct)*3.5
			case avgPct < 55:
				teamSaving = true
				score += 245.0 + float64(55-avgPct)*2.5
			case minPct < 70:
				score += 110.0 + float64(70-minPct)*1.5
			case minPct > 85:
				if prof.isPureSupportSkill && sk.Cooldown > 0 {
					score -= 185.0
				} else if prof.isHeal && !prof.pushesAllyGauge && !prof.grantsAtkSpdBuff && !prof.grantsImmunity &&
					!prof.grantsInvincible && prof.reducesAllyCD == 0 && !prof.isRevive {
					score -= 125.0
				}
			}
			if prof.grantsShield && !prof.isAOE && anchor.pos > 0 && anchor.pos < 16 {
				tu := &tc.units[0][anchor.pos]
				if (prof.cleansesAllies || (tu.flags&rtaFlagBanIncrease) == 0) && tu.hpPct < 65 {
					score += tu.carryVal * 0.35
				}
			}
		} else if (prof.isHeal || prof.grantsShield) && !prof.pushesAllyGauge && prof.reducesAllyCD == 0 && !prof.cleansesAllies && !prof.isRevive {
			score -= 210.0
		}
	}

	// 1h. 团队/单体拉条（计入敌方超武装零四 10000201 的拉条压制倍率！）
	if prof.pushesAllyGauge && !prof.grantsAllyExtraTurn {
		pushPct := prof.allyGaugePushPct
		if prof.charlotteMissingPush && anchor.pos > 0 && anchor.pos < 16 {
			missing := float32(100 - tc.units[0][anchor.pos].hpPct)
			pushPct = missing * 0.005
			if pushPct > 0.75 {
				pushPct = 0.75
			}
		}
		if pushPct <= 0 {
			pushPct = 0.25
		}
		if tc.enemyZeroFourAlive {
			if prof.isAOE {
				pushPct *= 0.65
			} else {
				pushPct *= 0.15 // 零四单体拉条压制 -85%！
			}
		}
		targetPos := anchor.pos
		if prof.isAOE {
			targetPos = -1
		}
		outDelta.tlDelta.pushAllySide = actor.Side
		outDelta.tlDelta.pushAllyPos = targetPos
		outDelta.tlDelta.pushAllyDelta = pushPct
		score += e.rtaApexGaugePushScoreLocked(actor, targetPos, prof.isAOE, pushPct, tc)
	}

	// 1i. 免疫与攻/速/暴强化（严格检查 BanIncrease 不可强化！）
	if prof.grantsImmunity {
		var tPosList [8]int32
		nt := 0
		if prof.isAOE {
			for i := 0; i < tc.aliveCnt[0]; i++ {
				tPosList[nt] = tc.alivePos[0][i]
				nt++
			}
		} else if anchor.pos > 0 && anchor.pos < 16 {
			tPosList[0] = anchor.pos
			nt = 1
		}
		missing := 0
		blockedBanInc := 0
		for i := 0; i < nt; i++ {
			tp := tPosList[i]
			tu := &tc.units[0][tp]
			if !tu.alive {
				continue
			}
			if !prof.cleansesAllies && (tu.flags&rtaFlagBanIncrease) != 0 {
				blockedBanInc++
				continue
			}
			outDelta.allyImmuneMask |= 1 << uint(tp)
			if (tu.flags & rtaFlagImmunity) == 0 {
				missing++
			}
		}
		score += float64(missing) * 58.0
		if !prof.isAOE && blockedBanInc > 0 && missing == 0 {
			score -= 150.0
		} else if prof.isAOE && missing == 0 && blockedBanInc > 0 && !prof.isHeal && !prof.cleansesAllies && !prof.isRevive {
			score -= 160.0
		}
	}
	if prof.grantsAtkSpdBuff || prof.grantsAtkUp || prof.grantsCritUp {
		if prof.isAOE {
			validCnt := 0
			for i := 0; i < tc.aliveCnt[0]; i++ {
				tp := tc.alivePos[0][i]
				tu := &tc.units[0][tp]
				if !prof.cleansesAllies && (tu.flags&rtaFlagBanIncrease) != 0 {
					continue
				}
				validCnt++
				if prof.grantsAtkUp || prof.grantsAtkSpdBuff {
					outDelta.allyAtkUpMask |= 1 << uint(tp)
				}
				if prof.grantsCritUp {
					outDelta.allyCritUpMask |= 1 << uint(tp)
				}
			}
			if validCnt > 0 {
				score += 125.0 + float64(validCnt)*25.0
			} else if !prof.isHeal && !prof.cleansesAllies && !prof.pushesAllyGauge {
				score -= 180.0
			}
		} else if anchor.pos > 0 && anchor.pos < 16 {
			tu := &tc.units[0][anchor.pos]
			if !prof.cleansesAllies && (tu.flags&rtaFlagBanIncrease) != 0 {
				score -= 150.0
			} else {
				buffVal := 45.0 + tu.carryVal*0.32
				if prof.grantsAtkUp && (tu.flags&rtaFlagAtkUp) != 0 {
					buffVal *= 0.25
				}
				if tu.fighter != actor {
					if r := tc.basePlan.rankOf(actor.Side, anchor.pos); r == 1 || r == 2 {
						buffVal += 55.0
					}
				}
				score += buffVal
				if prof.grantsAtkUp || prof.grantsAtkSpdBuff {
					outDelta.allyAtkUpMask |= 1 << uint(anchor.pos)
				}
				if prof.grantsCritUp {
					outDelta.allyCritUpMask |= 1 << uint(anchor.pos)
				}
			}
		}
	}
	if prof.isMorph {
		score += 180.0
	}

	// 1j. 敌方 10000201 超武装零四 / 10000097 尤伊非攻击技能反制惩罚与真实反制推演！
	// 除非本手是救命技（复活/危血急救/解核硬控），否则避免白送零四群驱退条禁强或尤伊 100 能追回！
	// 若本手配合追加回合能直接秒杀敌方（Ply-2 斩杀），Ply-2 的高额斩杀分自然会覆盖此惩罚。
	if prof.isNonAttackBuffSkill {
		var reactPen float64
		if tc.enemyZeroFourAlive {
			// 零四 S2 触发：自推 20% + 群驱 1 增益 + 群禁强 + 群退 12%
			p04 := 210.0
			if prof.pushesAllyGauge {
				p04 += 75.0
			}
			reactPen += p04
			if tc.enemyZeroFourPos > 0 && tc.enemyZeroFourPos < 16 {
				outDelta.reactionPushMask |= 1 << uint(tc.enemyZeroFourPos)
				outDelta.reactionPushDelta[tc.enemyZeroFourPos] = 0.20
			}
		}
		if tc.enemyYuiAlive {
			// 尤伊 S2 触发：+40 能量，达 100 即追加回合+全清+加攻！
			pYui := 190.0
			if tc.enemyYuiCP >= 60 && tc.enemyYuiPos > 0 && tc.enemyYuiPos < 16 {
				yu := &tc.units[1][tc.enemyYuiPos]
				if (yu.flags & rtaFlagForbidsExtra) == 0 {
					// 白送敌方主 C 一次免费追加回合 + 全清减益 + 加攻（重大行动经济亏损）
					pYui = 360.0
					if !grantsExtra && outDelta.tlDelta.extraPos == 0 {
						outDelta.tlDelta.extraSide = tc.enemySide
						outDelta.tlDelta.extraPos = tc.enemyYuiPos
					}
				}
			}
			reactPen += pYui
		}
		if reactPen > 0 {
			if teamSaving {
				reactPen *= 0.30
			}
			score -= reactPen
		}
	}

	// 自身追加回合检测（如卡罗琳 S3 / 程青烟 S2 / 奈莎 S3 / SP 米尔维斯 S3 / 玉藻前 S2）
	if !grantsExtra && (au.flags&rtaFlagForbidsExtra) == 0 &&
		rtaApexGrantsSelfExtraTurn(actor, au, sk, prof, tc.aliveCnt[1], 0, tc.allyTeamHasDebuff) {
		grantsExtra = true
		extraSide = actor.Side
		extraPos = actor.Position
		outDelta.tlDelta.extraSide = actor.Side
		outDelta.tlDelta.extraPos = actor.Position
	}

	return score, outDelta, grantsExtra, extraSide, extraPos
}

func (e *CombatEngine) rtaApexGaugePushScoreLocked(
	actor *CombatFighter,
	targetPos int32,
	isAOE bool,
	pushPct float32,
	tc *rtaTurnCache,
) float64 {
	if !isAOE {
		if targetPos <= 0 || targetPos >= 16 {
			return -40.0
		}
		tu := &tc.units[0][targetPos]
		if !tu.alive || (tu.flags&rtaFlagChainLocked) != 0 {
			return -40.0
		}
		if tc.basePlan.rankOf(actor.Side, targetPos) == 1 || tu.proceeding >= 0.94 {
			return 15.0 + tu.carryVal*0.10
		}
		afterPlan := rtaSimulateTimelinePlan(tc.tlSnap, rtaTimelineDelta{
			pushAllySide:  actor.Side,
			pushAllyPos:   targetPos,
			pushAllyDelta: pushPct,
		}, rtaLookaheadHorizon)
		overtaken := tc.basePlan.enemiesBefore(actor.Side, targetPos) - afterPlan.enemiesBefore(actor.Side, targetPos)
		val := 75.0 + tu.carryVal*0.55 + float64(pushPct)*90.0
		if overtaken > 0 {
			val += 115.0 + float64(overtaken)*55.0 + tu.carryVal*0.35
		}
		return val
	}

	afterPlan := rtaSimulateTimelinePlan(tc.tlSnap, rtaTimelineDelta{
		pushAllySide:  actor.Side,
		pushAllyPos:   -1,
		pushAllyDelta: pushPct,
	}, rtaLookaheadHorizon)
	totalOvertaken := 0
	for i := 0; i < tc.aliveCnt[0]; i++ {
		p := tc.alivePos[0][i]
		u := &tc.units[0][p]
		if u.fighter == actor || (u.flags&rtaFlagChainLocked) != 0 {
			continue
		}
		if diff := tc.basePlan.enemiesBefore(actor.Side, p) - afterPlan.enemiesBefore(actor.Side, p); diff > 0 {
			totalOvertaken += diff
		}
	}
	urgent := e.Round <= 2 || (tc.basePlan.count > 0 && tc.basePlan.steps[0].side != actor.Side)
	base := 150.0
	if urgent {
		base = 235.0
	}
	return base + float64(totalOvertaken)*55.0
}

// ---- 5. Ply-2 / Ply-3 跨单位队友连携与敌方应对 Minimax ----

func (e *CombatEngine) bestApexAllyPly2Locked(
	ally *CombatFighter,
	delta rtaApexBoardDelta,
	tc *rtaTurnCache,
) (best float64, bestDelta rtaApexBoardDelta, grantsExtra bool, extraPos int32) {
	if ally == nil || ally.IsDead || ally.Position <= 0 || ally.Position >= 16 {
		return 0, delta, false, 0
	}
	au := &tc.units[0][ally.Position]
	bit := uint16(1 << uint(ally.Position))
	cleansed := delta.active && (delta.cleansedAllyMask&bit) != 0
	if (au.flags&rtaFlagStunned) != 0 && !cleansed {
		return 0, delta, false, 0
	}
	skillLocked := (au.flags&rtaFlagSkillLocked) != 0 && !cleansed
	isSelfExtra := delta.active && delta.actorPos == ally.Position

	var anchorsBuf [8]rtaTargetAnchor
	found := false
	best = -1e18

	for slot := int32(1); slot <= 6; slot++ {
		sk := ally.Skills[slot]
		if sk == nil || sk.IsPassive || isBattleStartOnlyPseudoActive(sk) {
			continue
		}
		if skillLocked && sk.SkillPos != 1 {
			continue
		}
		// 判定该技能在 delta 叠加态下是否就绪
		effCD := sk.CurrentCD
		if isSelfExtra {
			if sk.SkillPos == delta.usedSkillPos && sk.Cooldown > 0 && !delta.usedSkillReset {
				continue
			}
			if sk.SkillPos != delta.usedSkillPos && effCD > 0 {
				effCD-- // 追加回合开始执行 TickActorCooldownsLocked
			}
		}
		if delta.active && (delta.allyCDResetMask&bit) != 0 && delta.allyCDReduceAmt > 0 && effCD > 0 {
			effCD -= delta.allyCDReduceAmt
			if effCD < 0 {
				effCD = 0
			}
		}
		if effCD > 0 || !skillAffordableForNormalCast(ally, sk) {
			continue
		}

		prof := analyzeRTASkillProfile(sk)
		nAnc := e.rtaApexLegalAnchorsLocked(ally, sk, prof, tc, &anchorsBuf)
		for ai := 0; ai < nAnc; ai++ {
			anc := anchorsBuf[ai]
			if prof.isEnemyPool && !prof.isAOE && delta.active && anc.pos > 0 && anc.pos < 16 && (delta.killedMask&(1<<uint(anc.pos))) != 0 {
				continue
			}
			sc, d2, gEx, _, exP := e.scoreApexActionLocked(ally, sk, prof, anc, 0, tc, delta, 2)
			if !found || sc > best {
				best = sc
				bestDelta = d2
				grantsExtra = gEx
				extraPos = exP
				found = true
			}
		}
	}
	if !found {
		return 0, delta, false, 0
	}
	return best, bestDelta, grantsExtra, extraPos
}

func (e *CombatEngine) bestApexAllyPly2SimpleLocked(
	ally *CombatFighter,
	delta rtaApexBoardDelta,
	tc *rtaTurnCache,
) float64 {
	sc, _, _, _ := e.bestApexAllyPly2Locked(ally, delta, tc)
	return sc
}

// bestApexEnemyReplyLocked 在栈上 delta 叠加态下评估紧随其后的敌方单位对我方的最优威胁反制（2-Ply Minimax 叶子）。
func (e *CombatEngine) bestApexEnemyReplyLocked(
	enemy *CombatFighter,
	delta rtaApexBoardDelta,
	tc *rtaTurnCache,
) float64 {
	if enemy == nil || enemy.IsDead || enemy.Position <= 0 || enemy.Position >= 16 {
		return 0
	}
	eu := &tc.units[1][enemy.Position]
	if !eu.alive {
		return 0
	}
	eBit := uint16(1 << uint(enemy.Position))
	if delta.active {
		if (delta.killedMask&eBit) != 0 || (delta.stunMask&eBit) != 0 {
			return 0 // 已被击杀或眩晕/宕机，敌方本手无反击能力！
		}
	}
	if (eu.flags & rtaFlagStunned) != 0 {
		return 0
	}

	skillLocked := (eu.flags&rtaFlagSkillLocked) != 0 || (delta.active && (delta.skillLockMask&eBit) != 0)
	cdExtended := delta.active && (delta.cdExtendedMask&eBit) != 0

	// 检查敌方当前是否还有可复活阵亡单位（扣除被我方 CoreBroken 击杀者以及我方 5007 复归禁止）
	enemyRevivableCnt := tc.revivableCnt[1]
	if delta.active && delta.killedMask != 0 {
		allyHas5007 := false
		for i := 0; i < tc.aliveCnt[0]; i++ {
			if (tc.units[0][tc.alivePos[0][i]].flags & rtaFlagReviveBan) != 0 {
				allyHas5007 = true
				break
			}
		}
		if !allyHas5007 {
			for i := 0; i < tc.aliveCnt[1]; i++ {
				p := tc.alivePos[1][i]
				bit := uint16(1 << uint(p))
				if (delta.killedMask&bit) != 0 && (delta.coreBrokenMask&bit) == 0 {
					enemyRevivableCnt++
				}
			}
		}
	}

	bestReply := 0.0
	for slot := int32(1); slot <= 6; slot++ {
		sk := enemy.Skills[slot]
		if sk == nil || sk.IsPassive || isBattleStartOnlyPseudoActive(sk) {
			continue
		}
		if skillLocked && sk.SkillPos != 1 {
			continue
		}
		if cdExtended && sk.Cooldown >= 2 {
			continue // 敌方高 CD 技能已被延 CD 封锁！
		}
		if sk.CurrentCD > 0 || !skillAffordableForNormalCast(enemy, sk) {
			continue
		}

		prof := analyzeRTASkillProfile(sk)

		// 敌方己方池技能（复活/群无敌/群净化大奶/拉条加攻）
		if !prof.isEnemyPool {
			val := 0.0
			if prof.isRevive && enemyRevivableCnt > 0 {
				val += 540.0
			}
			if prof.cleansesAllies && (tc.enemyTeamHasDebuff || (delta.active && (delta.stunMask|delta.defBrokenMask) != 0)) {
				val += 240.0
			}
			if prof.grantsInvincible {
				val += 210.0
			}
			if prof.isHeal {
				for i := 0; i < tc.aliveCnt[1]; i++ {
					p := tc.alivePos[1][i]
					bit := uint16(1 << uint(p))
					if delta.active && (delta.killedMask&bit) != 0 {
						continue
					}
					u := &tc.units[1][p]
					hpPct := u.hpPct
					if delta.active && (delta.hpTouchedMask[1]&bit) != 0 && u.maxHP > 0 {
						hpPct = delta.hpRemain[1][p] * 100 / u.maxHP
					}
					if hpPct < 45 {
						val += 220.0
						break
					} else if hpPct < 70 {
						val += 95.0
						break
					}
				}
			}
			if prof.grantsAllyExtraTurn || prof.pushesAllyGauge {
				val += 180.0
			}
			if prof.grantsAtkUp || prof.grantsAtkSpdBuff {
				val += 110.0
			}
			if val > bestReply {
				bestReply = val
			}
			continue
		}

		// 敌方攻击我方（side 0）：评估对我方的最大伤害/击杀/控场/延CD 威胁
		if prof.isAOE {
			var aoeVal float64
			for i := 0; i < tc.aliveCnt[0]; i++ {
				ap := tc.alivePos[0][i]
				aoeVal += e.scoreApexEnemyHitOnAllyLocked(enemy, eu, &tc.units[0][ap], sk, prof, delta)
			}
			if prof.isAttackRevive && enemyRevivableCnt > 0 {
				aoeVal += 320.0
			}
			if aoeVal > bestReply {
				bestReply = aoeVal
			}
		} else {
			for i := 0; i < tc.aliveCnt[0]; i++ {
				ap := tc.alivePos[0][i]
				au := &tc.units[0][ap]
				if (au.flags & rtaFlagHidden) != 0 {
					continue
				}
				v := e.scoreApexEnemyHitOnAllyLocked(enemy, eu, au, sk, prof, delta)
				if prof.isAttackRevive && enemyRevivableCnt > 0 {
					v += 320.0
				}
				if v > bestReply {
					bestReply = v
				}
			}
		}
	}

	if bestReply > 1200.0 {
		bestReply = 1200.0
	}
	return bestReply
}

func (e *CombatEngine) scoreApexEnemyHitOnAllyLocked(
	enemy *CombatFighter,
	eu, au *rtaUnitCache,
	sk *CombatSkill,
	prof rtaSkillProfile,
	delta rtaApexBoardDelta,
) float64 {
	if au == nil || !au.alive {
		return 0
	}
	aBit := uint16(1 << uint(au.pos))
	allyInvinc := (au.flags&(rtaFlagInvincible|rtaFlagLimitedInvinc|rtaFlagDodge)) != 0 ||
		(delta.active && (delta.allyInvincMask&aBit) != 0)
	allyImmune := (au.flags&rtaFlagImmunity) != 0 ||
		(delta.active && (delta.allyImmuneMask&aBit) != 0)
	allyImmortal := (au.flags & rtaFlagImmortal) != 0

	val := 0.0
	dmgWeight := 1.0
	if allyInvinc && !prof.dispelsEnemy {
		dmgWeight = 0.05
	} else if allyImmortal && !prof.dispelsEnemy {
		dmgWeight = 0.10
	}

	estDmg := e.estimateApexSkillDamageLocked(enemy, eu, au, sk, prof, delta, 1)
	netDmg := estDmg * (1.0 - au.shareRate)
	effHP := au.effHP
	if delta.active && (delta.hpTouchedMask[0]&aBit) != 0 {
		effHP = float64(delta.hpRemain[0][au.pos])
		if effHP < 1 {
			effHP = 1
		}
	}
	ratio := netDmg / effHP
	if ratio > 1.35 {
		ratio = 1.35
	}
	val += ratio * 150.0 * dmgWeight
	if !allyInvinc && !allyImmortal && netDmg >= effHP {
		val += 310.0 + au.carryVal*0.45
	}
	if !allyImmune || prof.dispelsEnemy {
		if prof.appliesHardCC && (au.flags&rtaFlagHardCC) == 0 && (au.flags&rtaFlagImmuneHardCC) == 0 {
			val += 125.0 + au.carryVal*0.25
		}
		if prof.extendsEnemyCD > 0 && au.readyBigSkillCnt > 0 {
			val += 105.0 * float64(au.readyBigSkillCnt)
		}
		if prof.grantsDefDown {
			val += 45.0
		}
		if prof.pullsEnemyGauge && (au.flags&rtaFlagChainLocked) == 0 && au.proceeding >= 0.45 {
			val += 65.0
		}
	}
	return val
}

// ---- 6. Top PDF Apex 战姬精确主动技能画像表（配表/I18n 逐行核验，零正则误伤） ----

func applyApexHeroSkillProfile(sk *CombatSkill, lv int32, p *rtaSkillProfile) bool {
	if sk == nil || p == nil || sk.OverviewID <= 0 {
		return false
	}
	switch sk.OverviewID {
	// 10000191 因子北斗（SP 黑狐北斗）
	case 15019101, 15019104:
		p.alwaysCrit = true
		p.appliesHighDebuff = true
		return true
	case 15019102, 15019105, 15019107, 15019108, 15019109:
		p.alwaysCrit = true
		p.ignoresDef = true
		p.pierceBaseFrac = 0.50
		return true
	case 15019103, 15019106, 15019110:
		p.alwaysCrit = true
		p.ignoresDef = true
		p.pierceBaseFrac = 1.0
		p.dispelsEnemy = true
		p.pullsEnemyGauge = true
		p.enemyGaugePullPct = 0.40
		p.extendsEnemyCD = 1
		p.appliesHighDebuff = true
		return true

	// 10000198 超武装希尔维娅（荣耀骑士）
	case 15019801, 15019804:
		return true
	case 15019802:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.cleansesAllies = true
		p.isSelfOnlyCDCut = true
		p.reducesAllyCD = 3
		p.grantsAtkSpdBuff = true
		return true
	case 15019803, 15019805, 15019806:
		p.isAOE = true
		p.ignoresDef = true
		p.pierceBaseFrac = 0.50
		return true

	// 10000201 超武装零四（淬火明心）
	case 15020101:
		return true
	case 15020103, 15020104:
		p.isAOE = true
		p.ignoresDef = true
		p.pierceBaseFrac = 0.45
		p.grantsSelfInvinc = true
		return true

	// 10040011 鹿目圆
	case 15401101:
		p.selfGaugePushPct = 0.12
		return true
	case 15401102:
		p.isAOE = true
		return true
	case 15401103, 15401104, 15401111, 15401112, 15401113, 15401114:
		p.isAOE = true
		p.ignoresDef = true
		p.pierceBaseFrac = 0.85
		return true

	// 10000217 至暗骑士维多利亚（水骑）
	case 15021701, 15021704:
		p.triggersAllyAssist = true
		return true
	case 15021703, 15021705, 15021706:
		p.dispelsEnemy = true
		p.dispelsAllEnemies = true
		p.appliesHardCC = true
		p.appliesHighDebuff = true
		p.grantsDefDown = sk.OverviewID == 15021705 || sk.OverviewID == 15021706
		p.triggersAllyAssist = true
		return true

	// 10000090 苍蓝明星希里乌斯（绿天狼）
	case 15009001:
		p.grantsDefDown = true
		p.appliesHighDebuff = true
		return true
	case 15009002:
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraOnCrit
		return true
	case 15009003:
		p.killTriggerValue = 140.0
		return true
	case 15009004, 15009011, 15009012, 15009013, 15009014:
		p.forceAdvantageElem = true
		p.killTriggerValue = 165.0
		return true

	// 10000068 王牌骑士杰西
	case 15006801:
		p.appliesHardCC = true
		return true
	case 15006802, 15006811, 15006812, 15006813, 15006814:
		p.grantsShield = sk.OverviewID >= 15006812
		return true
	case 15006803, 15006804:
		p.ignoresDef = true
		p.pierceBaseFrac = 1.0
		p.cannotCrit = true
		p.grantsShield = true
		return true

	// 10000215 因子蕾拉（SP 蕾拉）
	case 15021501, 15021504:
		p.appliesHighDebuff = true
		return true
	case 15021503:
		p.isAttackRevive = true
		return true
	case 15021506, 15021507, 15021509:
		p.isAttackRevive = true
		p.grantsTeamImmortal = true
		return true

	// 10000220 僧娑洛苏利尔
	case 15022001:
		p.dispelsEnemy = true
		return true
	case 15022002, 15022004, 15022011, 15022012, 15022013, 15022014:
		p.isAOE = true
		p.dispelsEnemy = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraAlways
		return true
	case 15022003, 15022005, 15022006:
		p.pushesAllyGauge = true
		p.allyGaugePushPct = 0.15
		p.cleansesAllies = true
		return true

	// 10000004 傀儡之王妮欧（因子妮欧）
	case 15000401:
		p.selfGaugePushPct = 0.15
		return true
	case 15000402, 15000405, 15000406, 15000407, 15000408, 15000409, 15000410:
		p.ignoresDef = true
		p.pierceBaseFrac = 0.70
		p.grantsAtkUp = true
		return true
	case 15000403, 15000404:
		p.isAOE = true
		p.killResetsSelfCD = true
		p.killTriggerValue = 230.0
		return true

	// 10000197 因子米尔维斯
	case 15019701, 15019704:
		p.cannotCrit = true
		p.triggersAllyAssist = true
		p.isHeal = true
		return true
	case 15019702, 15019705, 15019708, 15019710:
		p.isAOE = true
		p.cannotCrit = true
		p.ignoresDef = true
		p.pierceBaseFrac = 0.35
		p.isHeal = true
		p.grantsShield = true
		p.dispelsEnemy = true
		return true
	case 15019703, 15019706, 15019707, 15019709:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.cleansesAllies = true
		p.grantsAtkUp = true
		p.grantsAtkSpdBuff = true
		p.isHeal = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraAlways
		return true

	// 10040022 短剑
	case 15402201:
		return true
	case 15402202:
		return true
	case 15402203, 15402204, 15402211, 15402212:
		p.killTriggerValue = 130.0
		return true
	case 15402213, 15402214: // 20/30 专核心破坏
		p.inflictsCoreBroken = true
		p.killTriggerValue = 160.0
		return true

	// 10000216 灼灼明星希里乌斯（红天狼）
	case 15021601, 15021604:
		return true
	case 15021602, 15021615, 15021616:
		p.grantsDefDown = true
		p.appliesHighDebuff = true
		return true
	case 15021603, 15021611, 15021612, 15021613, 15021614:
		p.ignoresDef = true
		p.pierceBaseFrac = 0.20
		p.forceAdvantageElem = true
		return true

	// 10000062 白薇骑士伊莎贝尔
	case 15006201:
		p.appliesHighDebuff = true
		return true
	case 15006202:
		p.isAOE = true
		p.appliesHighDebuff = true
		return true
	case 15006203, 15006204, 15006211, 15006212, 15006213, 15006214:
		p.isAOE = true
		p.dispelsEnemy = true
		p.grantsDefDown = true
		p.appliesHighDebuff = true
		p.selfGaugePushPct = 0.50
		if sk.OverviewID >= 15006212 {
			p.staticNoCounter = true
		}
		return true

	// 10000120 克拉丽斯
	case 15012001:
		p.pushesAllyGauge = true
		p.allyGaugePushPct = 0.15
		return true
	case 15012002, 15012004:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.excludesSelfAlly = true
		p.grantsAtkUp = true
		p.grantsAtkSpdBuff = true
		p.grantsCritUp = true
		p.grantsImmunity = true
		p.pushesAllyGauge = true
		p.allyGaugePushPct = 0.80
		return true
	case 15012003:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.cleansesAllies = true
		p.grantsInvincible = true
		return true

	// 10000190 超武装凯蒂
	case 15019001:
		return true
	case 15019003, 15019004, 15019011, 15019012, 15019013, 15019014:
		p.ignoresDef = true
		p.pierceBaseFrac = 0.50
		return true

	// 10000002 超武装蕾拉（猎犬）
	case 15000201:
		p.triggersAllyAssist = true
		return true
	case 15000202:
		p.triggersAllyAssist = true
		return true
	case 15000203, 15000204, 15000211, 15000212, 15000213, 15000214:
		p.ignoresDef = true
		p.pierceBaseFrac = 0.70
		p.inflictsCoreBroken = true
		p.killTriggerValue = 200.0
		return true

	// 10000081 四天刃神乐
	case 15008101:
		p.isHeal = true
		return true
	case 15008102:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.cleansesAllies = true
		p.isHeal = true
		p.extendsAllyBuffs = true
		p.grantsShield = true
		return true
	case 15008103, 15008104, 15008111, 15008112, 15008113, 15008114:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.grantsAtkUp = true
		p.grantsAtkSpdBuff = true
		p.pushesAllyGauge = true
		p.allyGaugePushPct = 0.15
		p.isHeal = true
		return true

	// 10000130 镰之魔法少女乌娜
	case 15013001:
		p.appliesHardCC = true
		return true
	case 15013003, 15013004:
		p.ignoresDef = true
		p.pierceBaseFrac = 1.0
		p.cannotCrit = true
		p.inflictsCoreBroken = true
		return true

	// 10000042 天青之翼洛贝莉亚
	case 15004201:
		p.selfGaugePushPct = 0.15
		return true
	case 15004202, 15004204:
		p.isAOE = true
		p.extendsEnemyDebuffs = true
		p.pullsEnemyGauge = true
		p.enemyGaugePullPct = 0.35
		return true
	case 15004203, 15004211, 15004212, 15004213, 15004214:
		p.isAOE = true
		p.dispelsEnemy = true
		p.appliesHighDebuff = true
		if sk.OverviewID >= 15004212 {
			p.staticNoCounter = true
		}
		return true

	// 10000112 迷途红刃篝
	case 15011201:
		p.pullsEnemyGauge = true
		p.enemyGaugePullPct = 0.15
		return true
	case 15011202, 15011204, 15011211, 15011212, 15011213, 15011214:
		p.isAOE = true
		p.dispelsEnemy = true
		p.pullsEnemyGauge = true
		p.enemyGaugePullPct = 0.25
		p.appliesHighDebuff = true
		p.selfGaugePushPct = 0.60
		p.staticNoCounter = true
		return true
	case 15011203:
		p.dispelsEnemy = true
		p.appliesHighDebuff = true
		return true

	// 10000070 黑月骑士维多利亚
	case 15007001:
		p.isAOE = true
		p.appliesDOT = true
		return true
	case 15007003, 15007004:
		p.appliesHardCC = true
		p.killTriggerValue = 210.0
		return true

	// 10000097 猎影追锋尤伊
	case 15009701:
		p.ignoresDef = true
		p.pierceBaseFrac = 0.30
		p.selfGaugePushPct = 0.15
		return true
	case 15009703, 15009704:
		p.forceAdvantageElem = true
		p.killTriggerValue = 130.0
		return true

	// 10000138 异旅苍响缘
	case 15013801:
		p.dispelsEnemy = true
		p.dispelsAllEnemies = true
		return true
	case 15013802, 15013804:
		p.isAOE = true
		p.dispelsEnemy = true
		p.appliesHighDebuff = true
		p.staticNoCounter = true
		return true
	case 15013803:
		p.isAOE = true
		p.extendsEnemyCD = 1
		p.grantsInvincible = true
		p.staticNoCounter = true
		return true

	// 10000222 世隙观者狸鞠
	case 15022201:
		p.dispelsEnemy = true
		p.appliesHighDebuff = true
		return true
	case 15022202, 15022205, 15022206:
		p.dispelsEnemy = true
		p.triggersAllyAssist = true
		return true
	case 15022203:
		p.isAOE = true
		p.dispelsEnemy = true
		p.appliesHighDebuff = true
		p.selfGaugePushPct = 0.65
		return true

	// 10040012 影之烈焰晓美焰
	case 15401201:
		p.pullsEnemyGauge = true
		p.enemyGaugePullPct = 0.12
		return true
	case 15401203, 15401204:
		p.isAOE = true
		p.dispelsEnemy = true
		p.appliesHighDebuff = true
		return true

	// 10000170 葛里欣
	case 15017001:
		p.cleansesAllies = true
		return true
	case 15017003:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.isHeal = true
		p.grantsInvincible = true
		p.grantsAtkSpdBuff = true
		return true

	// 10000101 光之魔法少女蕾薇希雅
	case 15010101:
		p.isHeal = true
		return true
	case 15010102, 15010104:
		p.isAOE = true
		p.cleansesAllies = true
		p.isHeal = true
		return true
	case 15010103:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isRevive = true
		p.cleansesAllies = true
		p.isHeal = true
		p.grantsInvincible = true
		return true

	// 10000218 白玉青兰程青烟
	case 15021801:
		p.pushesAllyGauge = true
		p.allyGaugePushPct = 0.15
		return true
	case 15021802, 15021811, 15021812, 15021813, 15021814:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.reducesAllyCD = 99
		p.excludesSelfAlly = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraAlways
		return true
	case 15021803, 15021804:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.cleansesAllies = true
		p.isHeal = true
		p.grantsAtkUp = true
		p.grantsAtkSpdBuff = true
		p.selfGaugePushPct = 0.50
		return true

	// 10000008 超武装菲蒂
	case 15000801, 15000804:
		p.breaksShield = true
		return true
	case 15000802:
		p.isAOE = true
		p.staticNoCounter = true
		p.dispelsEnemy = true
		p.breaksShield = true
		return true
	case 15000803:
		p.ignoresDef = true
		p.pierceBaseFrac = 0.50
		p.breaksShield = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraOnKill
		p.killTriggerValue = 240.0
		return true

	// 10000139 玉藻前
	case 15013901:
		p.grantsDefDown = true
		p.appliesHighDebuff = true
		return true
	case 15013902, 15013904, 15013911, 15013912, 15013913, 15013914:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.excludesSelfAlly = true
		p.cleansesAllies = true
		p.grantsImmunity = true
		p.grantsAtkUp = true
		p.grantsAtkSpdBuff = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraAlways
		return true
	case 15013903:
		p.dispelsEnemy = true
		p.grantsDefDown = true
		p.appliesHighDebuff = true
		p.breaksShield = true
		return true

	// 10000185 因子孔雀（SP 小孔雀）
	case 15018501, 15018504:
		p.pullsEnemyGauge = true
		p.enemyGaugePullPct = 0.08
		p.isHeal = true
		return true
	case 15018502, 15018506, 15018509, 15018510:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.cleansesAllies = true
		p.isHeal = true
		p.reducesAllyCD = 1
		return true
	case 15018503, 15018505, 15018507, 15018508:
		p.isAOE = true
		p.dispelsEnemy = true
		p.appliesHardCC = true
		p.pushesAllyGauge = true
		p.allyGaugePushPct = 0.20
		p.isHeal = true
		if sk.OverviewID == 15018508 {
			p.staticNoCounter = true
		}
		return true

	// ---- 高价值补充 RTA 延 CD / 控场 / 复活 / 反击核心 ----
	// 10000115 阿黛拉
	case 15011501:
		return true
	case 15011502:
		p.extendsEnemyCD = 3
		p.appliesHighDebuff = true
		return true
	case 15011503, 15011504:
		p.isAOE = true
		p.dispelsEnemy = true
		p.appliesHighDebuff = true
		p.selfGaugePushPct = 0.80
		p.staticNoCounter = true
		return true

	// 10000075 普通北斗（黑狐北斗）
	case 15007501:
		return true
	case 15007503, 15007504, 15007511:
		p.appliesHardCC = true
		p.appliesHighDebuff = true
		return true
	case 15007512, 15007513:
		p.dispelsEnemy = true
		p.appliesHardCC = true
		p.appliesHighDebuff = true
		return true
	case 15007514: // 30 专延 CD 1 回合
		p.dispelsEnemy = true
		p.appliesHardCC = true
		p.appliesHighDebuff = true
		p.extendsEnemyCD = 1
		return true

	// 10000033 梅瑞狄斯
	case 15003301:
		p.appliesHardCC = true
		return true
	case 15003303, 15003304:
		p.isAOE = true
		p.extendsEnemyCD = 1
		p.appliesHighDebuff = true
		return true

	// 10000162 拉莉斯（复归禁止对策卡）
	case 15016201:
		p.pullsEnemyGauge = true
		p.enemyGaugePullPct = 0.10
		return true
	case 15016202, 15016211, 15016212, 15016213, 15016214:
		return true
	case 15016203, 15016204:
		p.dispelsEnemy = true
		p.grantsDefDown = true
		p.appliesHighDebuff = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraAlways
		return true

	// 10000060 出云
	case 15006001:
		return true
	case 15006003, 15006004, 15006011, 15006012, 15006013:
		p.staticNoCounter = true
		return true
	case 15006014:
		p.staticNoCounter = true
		p.killResetsSelfCD = true
		p.killTriggerValue = 225.0
		return true

	// 10000108 阿尔玛
	case 15010801:
		p.isHeal = true
		p.triggersAllyAssist = true
		return true
	case 15010802:
		p.isAOE = true
		p.appliesHighDebuff = true
		return true
	case 15010803, 15010804, 15010811, 15010812, 15010813, 15010814:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.isRevive = true
		p.cleansesAllies = true
		p.grantsImmunity = sk.OverviewID >= 15010811
		return true

	// 10000100 希琳
	case 15010001:
		p.isHeal = true
		return true
	case 15010002, 15010004, 15010011, 15010012, 15010013, 15010014:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.isHeal = true
		p.cleansesAllies = true
		p.pushesAllyGauge = true
		p.allyGaugePushPct = 0.25
		return true
	case 15010003:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.cleansesAllies = true
		p.isHeal = true
		p.pushesAllyGauge = true
		p.allyGaugePushPct = 0.15
		p.selfGaugePushPct = 0.50
		return true

	// 10000129 可琳姆
	case 15012901:
		return true
	case 15012902:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isHeal = true
		return true
	case 15012903, 15012904, 15012911, 15012912, 15012913, 15012914:
		p.isEnemyPool = false
		p.isNonAttackBuffSkill = true
		p.isAOE = true
		p.isHeal = true
		p.grantsShield = true
		p.grantsImmunity = sk.OverviewID >= 15012904
		p.cleansesAllies = sk.OverviewID == 15012914
		return true

	// 10000156 辉锑骑士普莉希亚
	case 15015601, 15015604:
		p.pullsEnemyGauge = true
		p.enemyGaugePullPct = 0.10
		return true
	case 15015603, 15015611, 15015612, 15015613, 15015614:
		p.isAOE = true
		p.appliesHardCC = true
		return true

	// 10000183 中庭巨蟒洛蕾尔
	case 15018301:
		return true
	case 15018302, 15018304:
		p.selfGaugePushPct = 0.10
		return true
	case 15018303, 15018311, 15018312, 15018313, 15018314:
		p.isAOE = true
		p.dispelsEnemy = true
		p.appliesHardCC = true
		return true
	}
	_ = lv
	return false
}
