package combat

import (
	"fmt"
	"log"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"server/config"
	"server/pb"
	"server/skilltext"
)

// rtaBotAIFaultHook 仅供单测注入异常（返回 error 或触发 panic）验证 RTABotActLocked 回落 RTAAutoActLocked。
var (
	rtaBotAIFaultMu   sync.RWMutex
	rtaBotAIFaultHook func(e *CombatEngine, actor *CombatFighter) error
)

// SetRTABotAIFaultHookForTest 注册或清除测试用 AI 故障注入钩子，返回恢复函数。
func SetRTABotAIFaultHookForTest(fn func(e *CombatEngine, actor *CombatFighter) error) func() {
	rtaBotAIFaultMu.Lock()
	prev := rtaBotAIFaultHook
	rtaBotAIFaultHook = fn
	rtaBotAIFaultMu.Unlock()
	return func() {
		rtaBotAIFaultMu.Lock()
		rtaBotAIFaultHook = prev
		rtaBotAIFaultMu.Unlock()
	}
}

const (
	rtaMaxTimelineUnits = 16
	rtaLookaheadHorizon = 4 // 只读推演未来 2-4 步（覆盖 2-3 步前瞻 + 顺位验证）
	rtaMaxTimelineSteps = 64

	rtaSelfExtraNone        uint8 = 0
	rtaSelfExtraAlways      uint8 = 1
	rtaSelfExtraOnKill      uint8 = 2
	rtaSelfExtraOnCrit      uint8 = 3
	rtaSelfExtraOnMultiCrit uint8 = 4
	rtaSelfExtraOnTeamDebuf uint8 = 5
)

var (
	reRTAAllyGaugePushPct  = regexp.MustCompile(`(?:推进|提升|增加)[^，。；;\n]{0,16}行动条\s*(\d+)\s*%`)
	reRTAEnemyGaugePullPct = regexp.MustCompile(`(?:击退|降低|减少)[^，。；;\n]{0,16}行动条\s*(\d+)\s*%`)
	reRTAAllyCDReduce      = regexp.MustCompile(`减少[^，。；;\n]{0,18}冷却时间\s*(\d+)\s*回合`)
	reRTAEnemyCDExtend     = regexp.MustCompile(`(?:延长|增加)[^，。；;\n]{0,20}冷却时间\s*(\d+)\s*回合`)

	// rtaSkillStaticProfileCache 缓存配表驱动的静态技能画像（只读、并发安全、零引擎写入）。
	// 仅在 SkilloverviewData 命中真实配表行时写入，避免单测合成技能（ov==nil）串味。
	rtaSkillStaticProfileCache sync.Map // key: rtaSkillProfileCacheKey -> rtaSkillProfile
)

type rtaSkillProfileCacheKey struct {
	overviewID   int32
	skillLevel   int32
	boxType      int32
	targetAmount int32
	isAOE        bool
	heals        bool
	hasRevive    bool
	skillType    int32
	hasEvol      bool
}

type rtaSkillProfile struct {
	isAOE                bool
	isEnemyPool          bool
	isRevive             bool
	isHeal               bool
	grantsShield         bool
	grantsImmunity       bool
	grantsInvincible     bool
	grantsAtkSpdBuff     bool
	grantsAtkUp          bool
	grantsCritUp         bool
	grantsDefDown        bool
	cleansesAllies       bool
	dispelsEnemy         bool
	pushesAllyGauge      bool
	pullsEnemyGauge      bool
	grantsExtraTurn      bool
	grantsAllyExtraTurn  bool
	selfExtraTurnMode    uint8
	excludesSelfAlly     bool
	reducesAllyCD        int32 // 0=无；1..3=减N回合；>=99=全部归零
	extendsEnemyCD       int32 // 0=无；1..3=延长敌方技能冷却回合数
	extendsAllyBuffs     bool
	allyGaugePushPct     float32
	enemyGaugePullPct    float32
	selfGaugePushPct     float32
	appliesHardCC        bool
	appliesHighDebuff    bool
	appliesDOT           bool
	detonatesBurn        bool
	detonatesShock       bool
	detonatesAllDOT      bool
	detonateFactor       float64
	extendsEnemyDebuffs  bool
	scalesWithCorrosion  bool
	scalesWithBurn       bool
	ignoresDef           bool
	pierceBaseFrac       float64
	isMorph              bool
	staticNoCounter      bool
	killResetsSelfCD     bool
	killTriggerValue     float64
	damageMult           float64
	isPureSupportSkill   bool
	charlotteMissingPush bool // 15007102/04 按损失生命比例推条
	inflictsCoreBroken   bool // 击杀附加核心破坏（禁复活）
	isAttackRevive       bool // 攻击池技能同时具备己方复活能力（如 SP 蕾拉 S3）
	grantsTeamImmortal   bool // 攻击池附带全队不屈（如 SP 蕾拉 S3 R2+）
	grantsSelfInvinc     bool // 攻击池附带自身无敌（如超武装零四 S3）
	alwaysCrit           bool // 命中必暴（如 SP 黑狐北斗全技能）
	cannotCrit           bool // 不可暴击（如杰西 S3、乌娜 S3、SP 米尔维斯）
	forceAdvantageElem   bool // 必以克制属性判定（如苍蓝 S3、尤伊 S3、红天狼 S3）
	breaksShield         bool // 护盾特攻 / 破全盾（如超武装菲蒂、玉藻前 S3）
	triggersAllyAssist   bool // 触发队友援护/追击（敌方超武装希尔维娅 S2 触发面）
	dispelsAllEnemies    bool // 单体攻击附带先驱散全体敌方增益（如至暗维多利亚 S3）
	isSelfOnlyCDCut      bool // 自身专用减自身大招 CD 增益（如超武装希尔维娅 S2）
	isNonAttackBuffSkill bool // 非攻击技能（敌方超武装零四/尤伊被动触发面）
}

type rtaSimSlot struct {
	key            string
	side           UnitSide
	sideRank       int // 0=Players, 1=Enemies（对齐 engine_timeline.go:191-192）
	pos            int32
	spd            int32
	proceeding     float32
	actedThisRound bool
	frozen         bool
	dead           bool
	chainLocked    bool
	forbidsExtra   bool
	fighter        *CombatFighter
}

type rtaTimelineStep struct {
	side    UnitSide
	pos     int32
	isExtra bool
	fighter *CombatFighter
}

type rtaTimelinePlan struct {
	steps [rtaLookaheadHorizon]rtaTimelineStep
	count int
}

type rtaTimelineDelta struct {
	killedEnemyMask uint16
	pushAllySide    UnitSide
	pushAllyPos     int32 // >0 单体；-1 全体友方
	pushAllyDelta   float32
	pullEnemySide   UnitSide
	pullEnemyPos    int32 // >0 单体；-1 全体敌方
	pullEnemyDelta  float32
	extraSide       UnitSide
	extraPos        int32
}

type rtaTimelineSnapshot struct {
	slots  [rtaMaxTimelineUnits]rtaSimSlot
	nSlots int
	extraQ [8]string
	nExtra int
}

type rtaPly2Overlay struct {
	active          bool
	usedSkillPos    int32
	usedSkillReset  bool
	actorAtkMul     float64
	actorCritBonus  int32
	actorCritDmgAdd int32
	dispelledMask   uint16
	defDownMask     uint16
	killedMask      uint16
}

type rtaTargetDOTInfo struct {
	corrCount int32
	elecCount int32
	burnCount int32
	burnDmg   float64
	elecDmg   float64
	corrDmg   float64
	totalDmg  float64
}

func (d rtaTargetDOTInfo) totalCount() int32 {
	return d.corrCount + d.elecCount + d.burnCount
}

type rtaShareInfo struct {
	shareRate    float64
	protector    *CombatFighter
	ignoredShare bool
	empathyCount int
	empathyLowHP *CombatFighter
}

// RTABotAIOptions 控制单人 RTA Bot 战中战术 AI 模式（向后兼容零值默认 Wave 6 标准档）。
type RTABotAIOptions struct {
	ApexMode bool
}

// RTABotActLocked 在 SkillFWLive 写锁下使用最强战术 AI 为当前行动者出招。
//
// 锁序与容错约束（Wave 5B / Wave 6）：
//   - 调用方已持有 e.mu 写锁（沿用 RTAAutoActLocked 的持锁约定，不改变伤害结算公式）；
//   - 若最强战术 AI 返回非法动作、执行报错或发生 panic，一律安全捕获并回落到 RTAAutoActLocked，
//     保证对局永不因 AI 异常而卡死。
func (e *CombatEngine) RTABotActLocked(rt *SkillFWLiveRuntime, key string) (res *SkillExecutionResult) {
	return e.RTABotActWithOptionsLocked(rt, key, RTABotAIOptions{})
}

// RTABotActWithOptionsLocked 在 SkillFWLive 写锁下按 opts（标准宗师档 / Apex 巅峰档）为当前行动者出招。
// 任何 panic、error 或施放失败均安全恢复并回落到 RTAAutoActLocked，保证对局永不卡死。
func (e *CombatEngine) RTABotActWithOptionsLocked(rt *SkillFWLiveRuntime, key string, opts RTABotAIOptions) (res *SkillExecutionResult) {
	if e == nil || rt == nil {
		return nil
	}
	actor := e.CurrentActor
	if actor == nil || actor.IsDead {
		return &SkillExecutionResult{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_SysError)}
	}
	actorRef, ok := rt.LiveActorRefLocked(actor)
	if !ok {
		return &SkillExecutionResult{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_SysError)}
	}
	if key == "" {
		key = fmt.Sprintf("rta-bot:%s:r%d", rt.ActionCastKeyForActorLocked(actorRef), e.Round)
	}

	var skillPos, targetPos int32
	var chosen bool
	var aiErr error

	func() {
		defer func() {
			if r := recover(); r != nil {
				aiErr = fmt.Errorf("rta bot ai panic: %v", r)
				chosen = false
			}
		}()
		rtaBotAIFaultMu.RLock()
		hook := rtaBotAIFaultHook
		rtaBotAIFaultMu.RUnlock()
		if hook != nil {
			if err := hook(e, actor); err != nil {
				aiErr = err
				chosen = false
				return
			}
		}
		if opts.ApexMode {
			skillPos, targetPos, chosen = e.ChooseApexRTAActionLocked(actor)
		} else {
			skillPos, targetPos, chosen = e.ChooseStrongestRTAActionLocked(actor)
		}
	}()

	if aiErr != nil || !chosen || skillPos <= 0 {
		if aiErr != nil {
			log.Printf("[RTA-AI] 战术决策异常，回落 RTAAutoActLocked actor=%s(%d) apex=%v err=%v", actor.Name, actor.ID, opts.ApexMode, aiErr)
		}
		return e.RTAAutoActLocked(rt, key)
	}

	res = e.SkillFWExecuteCastForActorLocked(key, actor.ID, actorRef, skillPos, targetPos, nil, false, false, nil)
	if res == nil || res.ErrorCode != 0 {
		log.Printf("[RTA-AI] 战术动作执行失败(skillPos=%d targetPos=%d apex=%v errCode=%v)，回落 RTAAutoActLocked",
			skillPos, targetPos, opts.ApexMode, func() int32 {
				if res == nil {
					return -1
				}
				return res.ErrorCode
			}())
		return e.RTAAutoActLocked(rt, key+":fallback")
	}
	return res
}

// ChooseStrongestRTAActionLocked 在持有 e.mu 时，对当前行动者做 (skillPos, targetPos) 联合战术效用评估。
//
// 纯只读评估（Wave 6 宗师级战术 AI）：
//   - 严禁修改 CombatEngine 任何字段（包括 actorKeyCache）或消耗任何 RNG；
//   - 栈上拷贝只读推演行动条 2-3+ 步（严格对齐 engine_timeline.go，extraTurnQueue 优先）；
//   - 精准友方单点辅助（追加回合/减CD/拉条/加攻/无敌/护盾）、反击规避与禁反击、DoT 引爆与延长、
//     伤害分摊/共感/不屈/无敌、以及受 5115/5116 门控的追加回合 2-ply 连招评估。
func (e *CombatEngine) ChooseStrongestRTAActionLocked(actor *CombatFighter) (skillPos int32, targetPos int32, ok bool) {
	if e == nil || actor == nil || actor.IsDead || IsFighterStunned(actor) {
		return 0, 0, false
	}

	// 挑衅硬门控（taunt.go:8）：强制使用基本技能攻击挑衅添加者。
	if taunter := e.tauntSourceLocked(actor); taunter != nil && taunter.Side != actor.Side && !taunter.IsDead {
		if basic := chooseBasicAttack(actor); basic != nil {
			return basic.SkillPos, taunter.Position, true
		}
		if fb := ChooseSkillFor(actor); fb != nil {
			return fb.SkillPos, taunter.Position, true
		}
	}

	cands := rtaLegalActiveSkills(actor)
	if len(cands) == 0 {
		return 0, 0, false
	}

	alliesMap, enemiesMap := e.rtaSideMapsLocked(actor.Side)
	alliesAlive := aliveSortedByPosition(alliesMap)
	enemiesAlive := aliveSortedByPosition(enemiesMap)
	if len(enemiesAlive) == 0 {
		return 0, 0, false
	}
	deadAllies := rtaDeadAlliesSorted(alliesMap)

	// 栈上构建纯只读行动条快照并预推演未来 2-4 步（零引擎写、零 RNG）。
	tlSnap := e.rtaCaptureTimelineSnapshotLocked(actor)
	basePlan := rtaSimulateTimelinePlan(tlSnap, rtaTimelineDelta{}, rtaLookaheadHorizon)

	// 预先判断普攻是否已经能稳杀某目标（计入真实分摊与 DoT 引爆），防止对残血白交高 CD 单体大招。
	var basicKillMask uint16
	if basic := chooseBasicAttack(actor); basic != nil && basic.BoxType == 1 && !basic.IsPassive {
		bProf := analyzeRTASkillProfile(basic)
		for _, foe := range enemiesAlive {
			if foe == nil || foe.IsDead || rtaTargetBlocksDamage(foe) || rtaTargetHasImmortal(foe) {
				continue
			}
			estDmg := e.estimateRTASkillDamageWithOverlayLocked(actor, foe, basic, bProf, rtaPly2Overlay{})
			estDmg += rtaEstimateDetonateDamage(actor, foe, basic, bProf)
			share := e.rtaTargetShareInfoLocked(actor, foe, basic, bProf)
			netDmg := estDmg * (1.0 - share.shareRate)
			if netDmg >= float64(foe.HP+foe.Shield) && foe.Position >= 0 && foe.Position < 16 {
				basicKillMask |= 1 << uint(foe.Position)
			}
		}
	}

	actorForbidsExtra := FighterForbidsExtraTurn(actor)
	teamHasDebuff := rtaTeamHasDebuff(alliesAlive)

	var bestScore float64 = -1e18
	var bestSkill *CombatSkill
	var bestTargetPos int32

	for _, sk := range cands {
		prof := analyzeRTASkillProfile(sk)
		anchors := e.rtaLegalTargetAnchorsLocked(actor, sk, prof, alliesMap, deadAllies)
		if len(anchors) == 0 {
			continue
		}
		for _, anchor := range anchors {
			score, estKills, killedMask := e.scoreRTAActionDetailedLocked(
				actor, sk, prof, anchor,
				alliesMap, alliesAlive, enemiesAlive, deadAllies,
				tlSnap, basePlan, basicKillMask, rtaPly2Overlay{}, 1,
			)
			// 自身追加回合 2-ply 联合评估（严格受 5115/5116 FighterForbidsExtraTurn 门控）。
			if !actorForbidsExtra && rtaActionGrantsSelfExtraTurn(actor, sk, prof, enemiesAlive, estKills, teamHasDebuff) {
				overlay := buildRTAPly2Overlay(actor, sk, prof, anchor, enemiesAlive, killedMask, estKills)
				ply2Best := e.bestSelfPly2ScoreLocked(
					actor, sk, overlay,
					alliesMap, alliesAlive, enemiesAlive, deadAllies,
					tlSnap, basePlan,
				)
				if ply2Best > 0 {
					score += 0.90 * ply2Best
				} else {
					// 即使第 2 手无更高分爆发，额外回合自身仍有基础节奏价值。
					score += 35.0
				}
			}

			if bestSkill == nil || score > bestScore+1e-6 ||
				(math.Abs(score-bestScore) <= 1e-6 && rtaActionTieBreakBetter(sk, anchor.pos, bestSkill, bestTargetPos)) {
				bestScore = score
				bestSkill = sk
				bestTargetPos = anchor.pos
			}
		}
	}

	if bestSkill == nil || bestTargetPos <= 0 {
		return 0, 0, false
	}
	return bestSkill.SkillPos, bestTargetPos, true
}

// ---- 1. 栈上纯只读行动条 2-3+ 步推演（严禁写引擎、严禁消耗 RNG） ----

// rtaCaptureTimelineSnapshotLocked 纯只读拷贝战场所有存活单位行动条与 extraTurnQueue 到栈上结构体。
func (e *CombatEngine) rtaCaptureTimelineSnapshotLocked(currentActor *CombatFighter) rtaTimelineSnapshot {
	var snap rtaTimelineSnapshot
	if e == nil {
		return snap
	}
	hasActed := len(e.actedThisRound) > 0

	appendSide := func(team map[int32]*CombatFighter, sideRank int) {
		var tmp [rtaMaxTimelineUnits]*CombatFighter
		n := 0
		for _, u := range team {
			if u == nil || u.IsDead || n >= rtaMaxTimelineUnits {
				continue
			}
			tmp[n] = u
			n++
		}
		// 确定性按 Position 升序插入排序（栈上无堆分配）
		for i := 1; i < n; i++ {
			cur := tmp[i]
			j := i
			for j > 0 && tmp[j-1].Position > cur.Position {
				tmp[j] = tmp[j-1]
				j--
			}
			tmp[j] = cur
		}
		for i := 0; i < n && snap.nSlots < rtaMaxTimelineUnits; i++ {
			u := tmp[i]
			k := actorKey(u) // 纯函数，绝对不写 e.actorKeyCache！
			acted := hasActed && e.actedThisRound[k]
			proc := u.Proceeding
			// 推演的是 currentActor 本次出手完成后的后续顺位，按 engine_timeline.go:63-74 归零其已行动饱和条。
			if currentActor != nil && u == currentActor {
				acted = true
				proc = 0
			}
			snap.slots[snap.nSlots] = rtaSimSlot{
				key:            k,
				side:           u.Side,
				sideRank:       sideRank,
				pos:            u.Position,
				spd:            u.EffectiveSpd(),
				proceeding:     proc,
				actedThisRound: acted,
				frozen:         fighterHasActionBarFreeze(u) || e.wave2NpBHasFrozenGauge(u),
				chainLocked:    fighterHasChainLock(u),
				forbidsExtra:   FighterForbidsExtraTurn(u),
				fighter:        u,
			}
			snap.nSlots++
		}
	}

	appendSide(e.Players, 0)
	appendSide(e.Enemies, 1)

	for i := 0; i < len(e.extraTurnQueue) && snap.nExtra < len(snap.extraQ); i++ {
		snap.extraQ[snap.nExtra] = e.extraTurnQueue[i]
		snap.nExtra++
	}
	return snap
}

// rtaPredictTimelineLocked 纯只读预测从 currentActor 行动后的接下来 maxSteps 个出手顺位（栈拷贝，零副作用）。
func (e *CombatEngine) rtaPredictTimelineLocked(currentActor *CombatFighter, maxSteps int) rtaTimelinePlan {
	snap := e.rtaCaptureTimelineSnapshotLocked(currentActor)
	return rtaSimulateTimelinePlan(snap, rtaTimelineDelta{}, maxSteps)
}

// rtaSimulateTimelinePlan 在栈拷贝上按 engine_timeline.go 口径（extraTurnQueue 优先 + 0.10 步进 + 同分裁决）推演未来行动顺序。
func rtaSimulateTimelinePlan(snap rtaTimelineSnapshot, delta rtaTimelineDelta, maxSteps int) rtaTimelinePlan {
	var plan rtaTimelinePlan
	if snap.nSlots == 0 || maxSteps <= 0 {
		return plan
	}
	if maxSteps > rtaLookaheadHorizon {
		maxSteps = rtaLookaheadHorizon
	}

	slots := snap.slots
	nSlots := snap.nSlots
	extraQ := snap.extraQ
	nExtra := snap.nExtra
	extraHead := 0

	// 施加假设性的本步动作扰动（仅作用在栈上副本）
	for i := 0; i < nSlots; i++ {
		s := &slots[i]
		if delta.killedEnemyMask != 0 && s.side == delta.pullEnemySide && s.pos >= 0 && s.pos < 16 && (delta.killedEnemyMask&(1<<uint(s.pos))) != 0 {
			s.dead = true
			continue
		}
		if delta.pushAllyDelta > 0 && s.side == delta.pushAllySide && !s.dead && !s.frozen && !s.chainLocked {
			if delta.pushAllyPos == -1 || s.pos == delta.pushAllyPos {
				s.proceeding += delta.pushAllyDelta
				if s.proceeding > 1.0 {
					s.proceeding = 1.0
				}
			}
		}
		if delta.pullEnemyDelta > 0 && s.side == delta.pullEnemySide && !s.dead && !s.frozen && !s.chainLocked {
			if delta.pullEnemyPos == -1 || s.pos == delta.pullEnemyPos {
				s.proceeding -= delta.pullEnemyDelta
				if s.proceeding < 0 {
					s.proceeding = 0
				}
			}
		}
	}
	if delta.extraPos > 0 && nExtra < len(extraQ) {
		for i := 0; i < nSlots; i++ {
			s := &slots[i]
			if !s.dead && s.side == delta.extraSide && s.pos == delta.extraPos && !s.forbidsExtra {
				extraQ[nExtra] = s.key
				nExtra++
				break
			}
		}
	}

	for step := 0; step < maxSteps; step++ {
		// 1. extraTurnQueue 绝对优先（engine_timeline.go:57）
		poppedExtra := -1
		for extraHead < nExtra {
			wantKey := extraQ[extraHead]
			extraHead++
			for i := 0; i < nSlots; i++ {
				if !slots[i].dead && slots[i].key == wantKey {
					poppedExtra = i
					break
				}
			}
			if poppedExtra >= 0 {
				break
			}
		}
		if poppedExtra >= 0 {
			s := &slots[poppedExtra]
			plan.steps[plan.count] = rtaTimelineStep{
				side: s.side, pos: s.pos, isExtra: true, fighter: s.fighter,
			}
			plan.count++
			continue
		}

		// 2. 清理本轮已行动单位的饱和行动条（engine_timeline.go:63-74）
		for i := 0; i < nSlots; i++ {
			if !slots[i].dead && slots[i].actedThisRound && slots[i].proceeding >= 1.0 {
				slots[i].proceeding = 0
			}
		}

		// 3. 若本巡全部存活非冻结单位均已行动，则开启新巡（engine_timeline.go:84-86）
		hasPending := false
		for i := 0; i < nSlots; i++ {
			if !slots[i].dead && !slots[i].frozen && !slots[i].actedThisRound {
				hasPending = true
				break
			}
		}
		if !hasPending {
			for i := 0; i < nSlots; i++ {
				slots[i].actedThisRound = false
			}
		}

		// 4. 检查是否已有单位达到 >= 1.0（highestCharged 同分裁决：Proceeding > sideRank > pos）
		pickHighest := func() int {
			bestIdx := -1
			var bestProc float32 = 1.0
			for i := 0; i < nSlots; i++ {
				s := &slots[i]
				if s.dead || s.frozen || s.actedThisRound || s.proceeding < 1.0 {
					continue
				}
				if bestIdx < 0 || s.proceeding > bestProc ||
					(s.proceeding == bestProc && (s.sideRank < slots[bestIdx].sideRank ||
						(s.sideRank == slots[bestIdx].sideRank && s.pos < slots[bestIdx].pos))) {
					bestIdx = i
					bestProc = s.proceeding
				}
			}
			return bestIdx
		}

		chosen := pickHighest()
		if chosen < 0 {
			// 5. 同步按 proceedingPerStep(0.10) 步进直至至少 1 名待行动单位 >= 1.0（反映真实速度超车）
			for tick := 0; tick < rtaMaxTimelineSteps; tick++ {
				reached := false
				for i := 0; i < nSlots; i++ {
					s := &slots[i]
					if s.dead || s.frozen || s.actedThisRound || s.spd <= 0 {
						continue
					}
					s.proceeding += float32(s.spd) / 100000.0 * proceedingPerStep
					if s.proceeding >= 1.0 {
						reached = true
					}
				}
				if reached {
					chosen = pickHighest()
					break
				}
			}
		}
		if chosen < 0 {
			// 6. fastestPending 兜底（engine_timeline.go:148）
			bestSpd := int32(-1)
			for i := 0; i < nSlots; i++ {
				s := &slots[i]
				if s.dead || s.frozen || s.actedThisRound {
					continue
				}
				if chosen < 0 || s.spd > bestSpd {
					chosen = i
					bestSpd = s.spd
				}
			}
		}
		if chosen < 0 {
			break
		}

		s := &slots[chosen]
		s.actedThisRound = true
		s.proceeding = 0
		plan.steps[plan.count] = rtaTimelineStep{
			side: s.side, pos: s.pos, isExtra: false, fighter: s.fighter,
		}
		plan.count++
	}
	return plan
}

// rankInPlan 返回某单位在预测顺位中的 1-based 排名（0 表示未进入视野）。
func (p rtaTimelinePlan) rankOf(side UnitSide, pos int32) int {
	for i := 0; i < p.count; i++ {
		if p.steps[i].side == side && p.steps[i].pos == pos {
			return i + 1
		}
	}
	return 0
}

// enemiesBefore 返回在预测视野中排在指定单位之前的敌方人数。
func (p rtaTimelinePlan) enemiesBefore(allySide UnitSide, allyPos int32) int {
	count := 0
	for i := 0; i < p.count; i++ {
		if p.steps[i].side == allySide && p.steps[i].pos == allyPos {
			return count
		}
		if p.steps[i].side != allySide {
			count++
		}
	}
	return count
}

// ---- 2. 技能合法性与静态画像（含缓存） ----

func rtaActionTieBreakBetter(sk *CombatSkill, pos int32, bestSk *CombatSkill, bestPos int32) bool {
	if bestSk == nil {
		return true
	}
	if sk.AutoOrder != bestSk.AutoOrder {
		return sk.AutoOrder < bestSk.AutoOrder
	}
	if sk.SkillPos != bestSk.SkillPos {
		return sk.SkillPos > bestSk.SkillPos
	}
	return pos < bestPos
}

type rtaTargetAnchor struct {
	pos     int32
	fighter *CombatFighter
	forced  bool // 被挑衅或仅剩唯一合法目标
}

// rtaLegalActiveSkills 返回当前行动者合法可施放的主动技能集（绝对遵守 5103 封锁与 CD/CP）。
func rtaLegalActiveSkills(actor *CombatFighter) []*CombatSkill {
	if actor == nil || len(actor.Skills) == 0 {
		return nil
	}
	if fighterHasSkillLock(actor) {
		var basics []*CombatSkill
		for _, s := range actor.Skills {
			if s != nil && !s.IsPassive && s.SkillPos == 1 {
				basics = append(basics, s)
			}
		}
		return basics
	}
	ready := make([]*CombatSkill, 0, len(actor.Skills))
	for _, s := range actor.Skills {
		if s == nil || s.IsPassive || isBattleStartOnlyPseudoActive(s) {
			continue
		}
		if s.CurrentCD <= 0 && skillAffordableForNormalCast(actor, s) {
			ready = append(ready, s)
		}
	}
	if len(ready) > 0 {
		return ready
	}
	if fb := ChooseSkillFor(actor); fb != nil {
		return []*CombatSkill{fb}
	}
	return nil
}

func (e *CombatEngine) rtaSideMapsLocked(side UnitSide) (allies, enemies map[int32]*CombatFighter) {
	if side == SideEnemy {
		return e.Enemies, e.Players
	}
	return e.Players, e.Enemies
}

func rtaDeadAlliesSorted(allies map[int32]*CombatFighter) []*CombatFighter {
	var dead []*CombatFighter
	for _, u := range allies {
		if u != nil && u.IsDead {
			dead = append(dead, u)
		}
	}
	for i := 1; i < len(dead); i++ {
		cur := dead[i]
		j := i
		for j > 0 && dead[j-1].Position > cur.Position {
			dead[j] = dead[j-1]
			j--
		}
		dead[j] = cur
	}
	return dead
}

// rtaLegalTargetAnchorsLocked 产出该技能的全部合法目标锚点，严格遵守挑衅、吸火与隐匿规则。
func (e *CombatEngine) rtaLegalTargetAnchorsLocked(
	actor *CombatFighter,
	sk *CombatSkill,
	prof rtaSkillProfile,
	alliesMap map[int32]*CombatFighter,
	deadAllies []*CombatFighter,
) []rtaTargetAnchor {
	// 1. 挑衅硬门控（敌方池强制锁定挑衅来源）
	if sk.BoxType == 1 {
		if taunter := e.tauntSourceLocked(actor); taunter != nil && taunter.Side != actor.Side && !taunter.IsDead {
			return []rtaTargetAnchor{{pos: taunter.Position, fighter: taunter, forced: true}}
		}
	}

	pool := TargetPoolForSkill(sk, actor.Side, actor.Position, e.Players, e.Enemies)

	// 2. 敌方池：吸火与隐匿过滤
	if sk.BoxType == 1 {
		forced := false
		if afPool, hasAF := e.attractFireTargetPoolLocked(actor, pool); hasAF {
			pool = afPool
			forced = true
		}
		visiblePool := t261MaskHiddenPositions(pool)
		alive := aliveSortedByPosition(visiblePool)
		if len(alive) == 0 {
			alive = aliveSortedByPosition(pool)
		}
		if len(alive) == 0 {
			return nil
		}
		if len(alive) == 1 {
			forced = true
		}
		out := make([]rtaTargetAnchor, 0, len(alive))
		for _, u := range alive {
			out = append(out, rtaTargetAnchor{pos: u.Position, fighter: u, forced: forced})
		}
		return out
	}

	// 3. 己方/自身池
	if IsSelfOnlySkill(sk) {
		return []rtaTargetAnchor{{pos: actor.Position, fighter: actor, forced: true}}
	}
	if prof.isRevive && len(deadAllies) > 0 {
		revivable := e.t42RevivableDeadAlliesLocked(actor)
		if len(revivable) > 0 {
			out := make([]rtaTargetAnchor, 0, len(revivable))
			for _, d := range revivable {
				out = append(out, rtaTargetAnchor{pos: d.Position, fighter: d})
			}
			return out
		}
	}
	alive := aliveSortedByPosition(pool)
	if prof.excludesSelfAlly && len(alive) > 1 {
		filtered := make([]*CombatFighter, 0, len(alive))
		for _, u := range alive {
			if u != actor {
				filtered = append(filtered, u)
			}
		}
		if len(filtered) > 0 {
			alive = filtered
		}
	}
	if len(alive) == 0 {
		// ExcludesSelfAllySkill 在只剩自己时回落自身占位
		return []rtaTargetAnchor{{pos: actor.Position, fighter: actor, forced: true}}
	}
	out := make([]rtaTargetAnchor, 0, len(alive))
	for _, u := range alive {
		out = append(out, rtaTargetAnchor{pos: u.Position, fighter: u})
	}
	return out
}

func analyzeRTASkillProfile(sk *CombatSkill) rtaSkillProfile {
	if sk == nil {
		return rtaSkillProfile{damageMult: 1.0}
	}
	lv := sk.SkillLevel
	if lv <= 0 {
		lv = 1
	}
	mgr := config.GetConfigManager()
	var ov *config.SkillOverviewConfig
	if mgr != nil && sk.OverviewID > 0 {
		if cfgOv, ok := mgr.GetSkillOverview(sk.OverviewID); ok && cfgOv != nil {
			ov = cfgOv
		}
	}

	var cacheKey rtaSkillProfileCacheKey
	canCache := ov != nil
	if canCache {
		cacheKey = rtaSkillProfileCacheKey{
			overviewID:   sk.OverviewID,
			skillLevel:   lv,
			boxType:      sk.BoxType,
			targetAmount: sk.TargetAmount,
			isAOE:        sk.IsAOE,
			heals:        sk.Heals || sk.HasHealRatio || sk.HealRatio > 0,
			hasRevive:    sk.ReviveHP > 0,
			skillType:    sk.SkillType,
			hasEvol:      len(sk.EvolSkillIDs) > 0,
		}
		if cached, ok := rtaSkillStaticProfileCache.Load(cacheKey); ok {
			p := cached.(rtaSkillProfile)
			// 伤害倍率仍按实例动态回填，兼容单测覆盖 RateMain/TotalRate。
			p.damageMult = rtaSkillDamageMult(sk)
			return p
		}
	}

	p := rtaSkillProfile{
		isAOE:                sk.TargetAmount == -1 || sk.TargetAmount > 1 || sk.IsAOE,
		isEnemyPool:          sk.BoxType == 1,
		isRevive:             sk.ReviveHP > 0 || t42PureSupportReviveIDs[sk.OverviewID],
		isAttackRevive:       isT42AttackReviveSkill(sk.OverviewID),
		isHeal:               sk.Heals || sk.HasHealRatio || sk.HealRatio > 0,
		isMorph:              sk.SkillType == 2 || sk.SkillType == 3 || len(sk.EvolSkillIDs) > 0,
		excludesSelfAlly:     ExcludesSelfAllySkill(sk),
		detonateFactor:       1.0,
		staticNoCounter:      t67SkillNoCounter(sk),
		damageMult:           rtaSkillDamageMult(sk),
		inflictsCoreBroken:   t114KingSwordKillers[sk.OverviewID],
		isNonAttackBuffSkill: sk.BoxType != 1,
	}

	// 已知实装 Apex 英雄精确技能画像（配表核验，零正则误伤）。
	exactRegistered := applyApexHeroSkillProfile(sk, lv, &p)

	// 已知实装英雄核心机制精确识别（兼顾合成/真实技能）
	switch sk.OverviewID {
	case 15006302, 15006304: // 爱丽丝 S2：非自身单体友方追加回合 + 自身推条
		p.grantsExtraTurn = true
		p.grantsAllyExtraTurn = true
		p.excludesSelfAlly = true
		p.pushesAllyGauge = true
	case 15002303: // 卡罗琳 S3：非自身单体友方全技能减 2 CD + 自身追加回合
		p.reducesAllyCD = 2
		p.excludesSelfAlly = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraAlways
	case 15002304: // 卡罗琳觉醒 S3：非自身单体友方全技能减 3 CD + 自身追加回合
		p.reducesAllyCD = 3
		p.excludesSelfAlly = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraAlways
	case 15021802, 15021811, 15021812, 15021813, 15021814: // 程青烟 S2：友方全部冷却归零 + 自身追加回合
		p.reducesAllyCD = 99
		p.excludesSelfAlly = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraAlways
	case 15009802, 15009804: // 纯白之心莫丽丝 S2（#115 裁定已实装）：单奶 + 单体推条 30%..50% + 全技能减 1 CD
		p.isHeal = true
		p.pushesAllyGauge = true
		p.reducesAllyCD = 1
		pushTable := [6]float32{0.30, 0.32, 0.35, 0.40, 0.45, 0.50}
		idx := int(lv) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(pushTable) {
			idx = len(pushTable) - 1
		}
		p.allyGaugePushPct = pushTable[idx]
	case 15007102: // 夏洛特 S2：损失生命推条 + 驱散 2 减益 + 护盾
		p.pushesAllyGauge = true
		p.charlotteMissingPush = true
		p.cleansesAllies = true
		p.grantsShield = true
	case 15007104: // 夏洛特觉醒 S2：同上 + 延长全部增益 1 回合
		p.pushesAllyGauge = true
		p.charlotteMissingPush = true
		p.cleansesAllies = true
		p.grantsShield = true
		p.extendsAllyBuffs = true
	case 15001903: // 奈莎 S3：单体无敌 1 回合 + 自身追加回合
		p.grantsInvincible = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraAlways
	case 15001904: // 奈莎觉醒 S3：单体无敌 1 回合 + 攻击力上升 2 回合 + 自身追加回合
		p.grantsInvincible = true
		p.grantsAtkUp = true
		p.grantsAtkSpdBuff = true
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraAlways
	case 15014301, 15014311, 15014312, 15014313, 15014314, 15002682: // 烧伤引爆族
		p.detonatesBurn = true
	case 15708203, 15708206: // 电击引爆族
		p.detonatesShock = true
	case 15009601: // 蛇怪洛可 S1：每层腐蚀增伤
		p.scalesWithCorrosion = true
	case 15009602, 15009604: // 蛇怪洛可 S2：延长敌方弱化
		p.extendsEnemyDebuffs = true
	case 15010203, 15010211, 15010212, 15010213, 15010214: // 每层烧伤增伤
		p.scalesWithBurn = true
	case 15006603, 15006606: // 击杀追加回合
		p.grantsExtraTurn = true
		p.selfExtraTurnMode = rtaSelfExtraOnKill
		p.killTriggerValue = 240.0
	}

	// 击杀联动族（kill_family_t47.go）
	if t47ResetSelfCDSkills[sk.OverviewID] {
		p.killResetsSelfCD = true
		if p.killTriggerValue < 220.0 {
			p.killTriggerValue = 220.0
		}
	}
	if t47FollowUpSkills[sk.OverviewID] && p.killTriggerValue < 190.0 {
		p.killTriggerValue = 190.0
	}
	if (t47ExtendGainSkills[sk.OverviewID] || t47EnergyKillSkills[sk.OverviewID] || t47ReduceNamedCDSkills[sk.OverviewID] ||
		sk.OverviewID == 15007003 || sk.OverviewID == 15007004 || sk.OverviewID == 15005903 || sk.OverviewID == 15005905 ||
		sk.OverviewID == 15005202 || sk.OverviewID == 15000702 || sk.OverviewID == 15005703 || sk.OverviewID == 15005704) &&
		p.killTriggerValue < 130.0 {
		p.killTriggerValue = 130.0
	}

	// 真实敌方延 CD 解析（t113 / b03 专武）
	if p.isEnemyPool && p.extendsEnemyCD == 0 && sk.OverviewID > 0 {
		if n, _, ok := skilltext.EnemyCDExtendFor(sk.OverviewID, lv); ok && n > 0 {
			p.extendsEnemyCD = n
		} else if n, ok := b03W05CDExtendTurns(sk.OverviewID, lv); ok && n > 0 {
			p.extendsEnemyCD = n
		}
	}

	var desc string
	var items []int32
	if ov != nil && !exactRegistered {
		desc = strings.TrimSpace(ov.ActiveDescForExactParse(lv))
		if desc == "" {
			desc = strings.TrimSpace(ov.ActiveDescForExactParse(1))
		}
		if desc == "" {
			desc = ov.ActiveDescs[lv]
		}
		if desc == "" {
			desc = ov.ActiveDescs[1]
		}
		items = ov.ActiveItemsFor(lv)
		if len(items) == 0 {
			items = ov.ActiveItemsFor(1)
		}
		for _, itemID := range items {
			if itemID == 50999701 {
				p.grantsShield = true
			}
			if itemID == 50999001 {
				p.grantsAtkUp = true
				p.grantsAtkSpdBuff = true
			}
			stateIDs := mgr.BuffStateIDsForItemShow(itemID)
			if len(stateIDs) == 0 {
				continue
			}
			if st, ok := mgr.GetBuffState(stateIDs[0]); ok && st != nil {
				switch st.Influence {
				case BuffInfluenceShield:
					p.grantsShield = true
				case BuffInfluenceImmunity:
					p.grantsImmunity = true
				case BuffInfluenceInvincible:
					p.grantsInvincible = true
				case BuffInfluenceDowntime, BuffInfluenceStun, BuffInfluenceSkillLock, BuffInfluenceTaunt:
					p.appliesHardCC = true
				case autoPrioInfluenceDefDown:
					p.appliesHighDebuff = true
					p.grantsDefDown = true
				case BuffInfluenceBanHeal, BuffInfluenceBanIncrease, BuffInfluenceMark, autoPrioInfluenceSpdDown:
					p.appliesHighDebuff = true
				case BuffStateInfluenceCorrosion, BuffStateInfluenceElectric, BuffStateInfluenceBurn:
					p.appliesDOT = true
				default:
					// 注：BuffInfluencePreceed(1) 属于 BuffeffectData.beInfluence 空间，而非 BuffstateData.bsInfluence
					// （bsInfluence==1 是攻击力上升等增益状态），因此行动条推拉仅由文案/英雄精确解析，避免误判。
					if !p.isEnemyPool && st.Type == 1 {
						p.grantsAtkSpdBuff = true
					}
				}
			}
		}

		// 解析真实 extraTurnGrant 规则（严格对齐 engine_skill.go:290）
		if g := extraTurnGrantForSkill(sk); g.Target != extraTurnNone {
			p.grantsExtraTurn = true
			switch g.Target {
			case extraTurnSingleOtherAlly:
				p.grantsAllyExtraTurn = true
				p.excludesSelfAlly = true
			case extraTurnSelectedTarget:
				if !p.isEnemyPool {
					p.grantsAllyExtraTurn = true
				}
			case extraTurnSelf:
				if p.selfExtraTurnMode == rtaSelfExtraNone {
					switch {
					case g.RequireKill:
						p.selfExtraTurnMode = rtaSelfExtraOnKill
						if p.killTriggerValue < 230.0 {
							p.killTriggerValue = 230.0
						}
					case g.RequireMultiCrit:
						p.selfExtraTurnMode = rtaSelfExtraOnMultiCrit
					case g.RequireCrit:
						p.selfExtraTurnMode = rtaSelfExtraOnCrit
					case g.RequireTeamDebuff:
						p.selfExtraTurnMode = rtaSelfExtraOnTeamDebuf
					default:
						p.selfExtraTurnMode = rtaSelfExtraAlways
					}
				}
			}
		}
	}

	if desc != "" {
		clean := stripSkillTextTags(desc)
		dsp := ParseDispelSpecFromDesc(desc)
		if dsp.IsDispel {
			if dsp.TargetType == 1 || dsp.Shorten > 0 {
				p.dispelsEnemy = true
			}
			if dsp.TargetType == 2 {
				p.cleansesAllies = true
			}
		}
		if strings.Contains(clean, "解除") || strings.Contains(clean, "驱散") || strings.Contains(clean, "清除") || strings.Contains(clean, "净化") {
			if strings.Contains(clean, "增益") || strings.Contains(clean, "强化") {
				p.dispelsEnemy = true
			}
			if strings.Contains(clean, "减益") || strings.Contains(clean, "弱化") {
				p.cleansesAllies = true
			}
		}
		if strings.Contains(clean, "复活") || strings.Contains(clean, "重新站起") {
			p.isRevive = true
		}
		if strings.Contains(clean, "恢复") && strings.Contains(clean, "生命") {
			p.isHeal = true
		}
		if strings.Contains(clean, "防护罩") || strings.Contains(clean, "护盾") {
			p.grantsShield = true
		}
		if strings.Contains(clean, "免疫") {
			p.grantsImmunity = true
		}
		if strings.Contains(clean, "无敌") && !p.isEnemyPool {
			p.grantsInvincible = true
		}
		if strings.Contains(clean, "攻击力上升") {
			p.grantsAtkUp = true
			p.grantsAtkSpdBuff = true
		}
		if strings.Contains(clean, "暴击率上升") || strings.Contains(clean, "暴击伤害上升") {
			p.grantsCritUp = true
			p.grantsAtkSpdBuff = true
		}
		if strings.Contains(clean, "速度上升") {
			p.grantsAtkSpdBuff = true
		}
		if strings.Contains(clean, "额外回合") || strings.Contains(clean, "追加回合") || strings.Contains(clean, "再次行动") {
			p.grantsExtraTurn = true
		}
		if strings.Contains(clean, "行动条") {
			if strings.Contains(clean, "推进") || strings.Contains(clean, "提升") || strings.Contains(clean, "增加") {
				p.pushesAllyGauge = true
				if p.allyGaugePushPct <= 0 {
					if m := reRTAAllyGaugePushPct.FindStringSubmatch(clean); len(m) == 2 {
						if pct, err := strconv.Atoi(m[1]); err == nil && pct > 0 && pct <= 100 {
							p.allyGaugePushPct = float32(pct) / 100.0
						}
					}
				}
			}
			if strings.Contains(clean, "击退") || strings.Contains(clean, "降低") || strings.Contains(clean, "减少") {
				p.pullsEnemyGauge = true
				if p.enemyGaugePullPct <= 0 {
					if m := reRTAEnemyGaugePullPct.FindStringSubmatch(clean); len(m) == 2 {
						if pct, err := strconv.Atoi(m[1]); err == nil && pct > 0 && pct <= 100 {
							p.enemyGaugePullPct = float32(pct) / 100.0
						}
					}
				}
			}
		}
		if !p.isEnemyPool && p.reducesAllyCD == 0 && strings.Contains(clean, "冷却时间") {
			if strings.Contains(clean, "重置") || strings.Contains(clean, "清零") {
				p.reducesAllyCD = 99
			} else if m := reRTAAllyCDReduce.FindStringSubmatch(clean); len(m) == 2 {
				if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
					p.reducesAllyCD = int32(n)
				}
			}
		}
		if p.isEnemyPool && p.extendsEnemyCD == 0 && strings.Contains(clean, "冷却时间") {
			if m := reRTAEnemyCDExtend.FindStringSubmatch(clean); len(m) == 2 {
				if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 10 {
					p.extendsEnemyCD = int32(n)
				}
			}
		}
		if p.isEnemyPool && strings.Contains(clean, "核心破坏") {
			p.inflictsCoreBroken = true
		}
		if !p.isEnemyPool && strings.Contains(clean, "延长") && (strings.Contains(clean, "增益") || strings.Contains(clean, "强化")) {
			p.extendsAllyBuffs = true
		}
		if p.isEnemyPool && strings.Contains(clean, "延长") && (strings.Contains(clean, "减益") || strings.Contains(clean, "弱化") || strings.Contains(clean, "持续伤害")) {
			p.extendsEnemyDebuffs = true
		}
		if strings.Contains(clean, "引爆") {
			switch {
			case strings.Contains(clean, "烧伤") || strings.Contains(clean, "灼烧"):
				p.detonatesBurn = true
			case strings.Contains(clean, "电击") || strings.Contains(clean, "感电"):
				p.detonatesShock = true
			default:
				p.detonatesAllDOT = true
			}
		}
		if p.isEnemyPool && (strings.Contains(clean, "烧伤") || strings.Contains(clean, "灼烧") ||
			strings.Contains(clean, "腐蚀") || strings.Contains(clean, "电击") || strings.Contains(clean, "感电")) {
			p.appliesDOT = true
		}
		if strings.Contains(clean, "每层腐蚀") || strings.Contains(clean, "每个腐蚀") {
			p.scalesWithCorrosion = true
		}
		if strings.Contains(clean, "每层烧伤") || strings.Contains(clean, "每个烧伤") {
			p.scalesWithBurn = true
		}
		if strings.Contains(clean, "眩晕") || strings.Contains(clean, "宕机") ||
			strings.Contains(clean, "封锁") || strings.Contains(clean, "挑衅") || strings.Contains(clean, "电磁") {
			p.appliesHardCC = true
		}
		if strings.Contains(clean, "防御力下降") {
			p.appliesHighDebuff = true
			p.grantsDefDown = true
		}
		if strings.Contains(clean, "无法恢复") || strings.Contains(clean, "不可强化") ||
			strings.Contains(clean, "标靶") || strings.Contains(clean, "速度下降") {
			p.appliesHighDebuff = true
		}
		if (strings.Contains(clean, "无视") && strings.Contains(clean, "防御")) || strings.Contains(clean, "贯穿") {
			p.ignoresDef = true
		}
	}

	if p.pushesAllyGauge && p.allyGaugePushPct <= 0 && !p.charlotteMissingPush {
		p.allyGaugePushPct = 0.25
	}
	if p.pullsEnemyGauge && p.enemyGaugePullPct <= 0 {
		p.enemyGaugePullPct = 0.25
	}
	if p.isMorph && p.selfExtraTurnMode == rtaSelfExtraNone && p.grantsExtraTurn {
		p.selfExtraTurnMode = rtaSelfExtraAlways
	}
	if p.ignoresDef && p.pierceBaseFrac <= 0 {
		p.pierceBaseFrac = 0.55
	}
	if sp := t115SkillPierceSpec(sk); sp.BasePct > 0 {
		if f := float64(sp.BasePct) / 100.0; f > p.pierceBaseFrac {
			p.pierceBaseFrac = f
		}
	}
	if p.pierceBaseFrac > 1.0 {
		p.pierceBaseFrac = 1.0
	}

	p.isPureSupportSkill = !p.isEnemyPool && (p.isHeal || p.grantsShield) &&
		!p.pushesAllyGauge && !p.grantsAtkSpdBuff && !p.grantsImmunity && !p.grantsInvincible &&
		!p.grantsExtraTurn && !p.isMorph && !p.cleansesAllies && !p.isRevive && p.reducesAllyCD == 0 && !p.extendsAllyBuffs

	if canCache {
		rtaSkillStaticProfileCache.Store(cacheKey, p)
	}
	return p
}

func rtaSkillDamageMult(sk *CombatSkill) float64 {
	if sk == nil {
		return 1.0
	}
	m := SkillDamageMultiplier(sk)
	if sk.RateSplit && sk.RateMain > 0 {
		m = sk.RateMain / 100.0
	}
	if m <= 0 {
		m = 1.0
	}
	return m
}

// ---- 3. 战场机制读取纯辅助（DoT / 反击 / 分摊 / 共感 / 免疫 / 不屈） ----

func rtaTargetBlocksDamage(target *CombatFighter) bool {
	if target == nil || target.IsDead {
		return true
	}
	return fighterHasStateInfluence(target, BuffInfluenceInvincible) ||
		fighterHasStateInfluence(target, BuffInfluenceGuaranteedDodge52) ||
		fighterHasStateInfluence(target, BuffInfluenceGuaranteedDodge54)
}

func rtaTargetHasImmortal(target *CombatFighter) bool {
	return target != nil && !target.IsDead && fighterHasStateInfluence(target, BuffInfluenceImmortal)
}

func rtaFighterHasBanIncrease(f *CombatFighter) bool {
	if f == nil || f.IsDead || len(f.Buffs) == 0 {
		return false
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return false
	}
	for _, b := range f.Buffs {
		if b == nil || b.Duration <= 0 {
			continue
		}
		if meta, ok := cachedBuffStateMeta(mgr, b.StateID); ok && IsBanIncreaseInfluence(meta.influence) {
			return true
		}
	}
	return false
}

func rtaFighterIsHardCCd(f *CombatFighter) bool {
	if f == nil || f.IsDead {
		return false
	}
	return fighterHasStateInfluence(f, BuffInfluenceDowntime) ||
		fighterHasStateInfluence(f, BuffInfluenceStun) ||
		fighterHasSkillLock(f) ||
		fighterHasStateInfluence(f, BuffInfluenceTaunt)
}

func rtaFighterHasReviveOrHealSkill(f *CombatFighter) (hasRevive, hasHeal bool) {
	if f == nil {
		return false, false
	}
	for _, s := range f.Skills {
		if s == nil || s.IsPassive {
			continue
		}
		if s.ReviveHP > 0 {
			hasRevive = true
		}
		if s.Heals || s.HasHealRatio || s.HealRatio > 0 {
			hasHeal = true
		}
	}
	return hasRevive, hasHeal
}

func rtaTeamHasDebuff(allies []*CombatFighter) bool {
	for _, a := range allies {
		if a != nil && !a.IsDead && t239DebuffCount(a) > 0 {
			return true
		}
	}
	return false
}

func rtaFighterHasAtkUp(f *CombatFighter) bool {
	if f == nil || len(f.Buffs) == 0 {
		return false
	}
	mgr := config.GetConfigManager()
	for _, b := range f.Buffs {
		if b == nil || b.Duration <= 0 {
			continue
		}
		for _, m := range b.Mods {
			if (m.Enum == config.BuffAttrAtk || m.Enum == config.BuffAttrAtkVary) && m.Value > 0 {
				return true
			}
		}
		if mgr != nil {
			if meta, ok := cachedBuffStateMeta(mgr, b.StateID); ok && meta.itemShow == 50999001 {
				return true
			}
		}
	}
	return false
}

func rtaCountExtendableBuffs(f *CombatFighter) (count int, valueScore float64) {
	if f == nil || len(f.Buffs) == 0 {
		return 0, 0
	}
	mgr := config.GetConfigManager()
	for _, b := range f.Buffs {
		if b == nil || b.Duration <= 0 {
			continue
		}
		if mgr != nil {
			if st, ok := mgr.GetBuffState(b.StateID); ok && st != nil && st.Type == 1 {
				count++
				switch st.Influence {
				case BuffInfluenceInvincible:
					valueScore += 95.0
				case BuffInfluenceImmunity, BuffInfluenceImmortal:
					valueScore += 65.0
				case BuffInfluenceShield:
					valueScore += 45.0
				default:
					valueScore += 35.0
				}
			}
		}
	}
	return count, valueScore
}

// rtaTargetDOTSnapshot 统计目标身上 10001(腐蚀)/10002(电击)/10003(烧伤) 层数与可引爆剩余总伤害。
func rtaTargetDOTSnapshot(foe *CombatFighter) rtaTargetDOTInfo {
	var info rtaTargetDOTInfo
	if foe == nil || foe.IsDead || len(foe.Buffs) == 0 {
		return info
	}
	for _, b := range foe.Buffs {
		if b == nil || b.Duration <= 0 || !isDOTBuffState(b.StateID) {
			continue
		}
		perTick, ok := automaticStatusDOTDamage(foe, b)
		var rem float64
		if ok && perTick > 0 {
			rem = float64(perTick) * float64(b.Duration)
		}
		switch {
		case isCorrosionBuffState(b.StateID):
			info.corrCount++
			info.corrDmg += rem
		case isElectricBuffState(b.StateID):
			info.elecCount++
			info.elecDmg += rem
		case isBurnBuffState(b.StateID):
			info.burnCount++
			info.burnDmg += rem
		}
		info.totalDmg += rem
	}
	return info
}

func rtaEstimateDetonateDamage(actor, foe *CombatFighter, sk *CombatSkill, prof rtaSkillProfile) float64 {
	if foe == nil || foe.IsDead || rtaTargetBlocksDamage(foe) {
		return 0
	}
	dot := rtaTargetDOTSnapshot(foe)
	if dot.totalCount() == 0 {
		return 0
	}
	fac := prof.detonateFactor
	if fac <= 0 {
		fac = 1.0
	}
	switch {
	case prof.detonatesAllDOT:
		return dot.totalDmg * fac
	case prof.detonatesBurn:
		return dot.burnDmg * fac
	case prof.detonatesShock:
		return dot.elecDmg * fac
	case !prof.isAOE && actor != nil && superCatCanonicalID(actor.SuperCatBallID) == 51300042 && dot.burnCount > 0:
		// 猫球·帕芙妮丝 51300042：单体攻击已有烧伤目标时回合末引爆并扩散
		return dot.burnDmg * 0.90
	default:
		return 0
	}
}

// rtaTargetShareInfoLocked 按 skillfw_live_effects.go:1185-1219 精确口径计算伤害分摊与共感(5108)。
func (e *CombatEngine) rtaTargetShareInfoLocked(actor, foe *CombatFighter, sk *CombatSkill, prof rtaSkillProfile) rtaShareInfo {
	var info rtaShareInfo
	if e == nil || foe == nil || foe.IsDead {
		return info
	}
	keepShare := t227KeepShare(sk) && !h2YuiS1IgnoreShare(e, sk, actor)
	if !keepShare {
		info.ignoredShare = true
	} else {
		bestRate := e.guardShareCandidateRateLocked(foe)
		var bestProt *CombatFighter
		if bestRate > 0 {
			// 找到对应的 5053/5060 承担者供借刀评估
			for _, b := range foe.Buffs {
				if b == nil {
					continue
				}
				if p := e.fighterLocked(b.SourceSide, b.SourcePos); p != nil && p != foe && !p.IsDead {
					bestProt = p
					break
				}
			}
		}
		for _, holder := range e.t103AlliesLocked(foe) {
			if holder == nil || holder == foe || holder.IsDead {
				continue
			}
			if pct, ok := e.t182SharePctWithEngineLocked(holder, foe); ok && pct/100.0 > bestRate {
				bestRate = pct / 100.0
				bestProt = holder
			}
		}
		if scHolder, scRate := e.superCatMaxShareCandidateLocked(foe); scRate > bestRate {
			bestRate = scRate
			bestProt = scHolder
		}
		if bestRate > 0.80 {
			bestRate = 0.80
		}
		info.shareRate = bestRate
		info.protector = bestProt
	}

	// 5108 / 50999613 共感领域：同侧其他存活持有者额外承受实际 HP 损失的 40%（无视防御）
	if !fighterHasEmpathyBuff(foe) {
		for _, ally := range e.t103AlliesLocked(foe) {
			if ally == nil || ally == foe || ally.IsDead || rtaTargetBlocksDamage(ally) {
				continue
			}
			if fighterHasEmpathyBuff(ally) {
				info.empathyCount++
				if info.empathyLowHP == nil || (ally.HP+ally.Shield) < (info.empathyLowHP.HP+info.empathyLowHP.Shield) {
					info.empathyLowHP = ally
				}
			}
		}
	}
	return info
}

// rtaCounterRiskInfo 纯只读汇总敌方反击威胁（t60 / 51300015 / 51300033 / 51300058 / bsInfluence=13 / t67 禁反击）。
type rtaCounterRiskInfo struct {
	noCounterSkill   bool
	directCounterBps int32
	hasCounterBuff13 bool
	namedCounter     bool
	evasion51300033  int32
	ally51300015Bps  int32
	expectedDmgRatio float64 // 反击期望伤害占 actor 当前 (HP+Shield) 比例
}

func (e *CombatEngine) rtaAssessCounterRiskLocked(
	actor, foe *CombatFighter,
	sk *CombatSkill,
	prof rtaSkillProfile,
	foeWillDie bool,
	foeDispelled bool,
) rtaCounterRiskInfo {
	var risk rtaCounterRiskInfo
	if e == nil || actor == nil || foe == nil || foe.IsDead {
		return risk
	}
	noCounter := prof.staticNoCounter && (!t67GainConditionalNoCounter(sk) || selfHasGainBuff(actor))
	risk.noCounterSkill = noCounter

	directBps := foe.Counter + foe.T114CounterBonus + superCatCounterPermyriad(foe) + fighterCounterRateBuffPermyriad(foe) + oathCounterPermyriad(foe)
	if foe.T35ForceCounterOnce && directBps < 10000 {
		directBps = 10000
	}
	if !foeDispelled && fighterHasStateInfluence(foe, 13) {
		risk.hasCounterBuff13 = true
		if directBps < 10000 {
			directBps = 10000
		}
	}
	if foeDispelled && fighterHasStateInfluence(foe, 13) {
		// 驱散了反击态 13，扣除其 +10000 贡献
		directBps -= 10000
		if directBps < 0 {
			directBps = 0
		}
	}
	if directBps > 10000 {
		directBps = 10000
	}
	risk.directCounterBps = directBps

	if b26NamedCounterSkill(foe) != nil {
		risk.namedCounter = true
	}

	// 51300033 猫球·凯蒂：闪避(14%~20%) + 偏斜后 20%~32% 反击
	var deflectCounterProb float64
	if superCatCanonicalID(foe.SuperCatBallID) == 51300033 {
		idx := superCatLvIdx(foe.SuperCatSkillLv)
		risk.evasion51300033 = sc51300033Evasion[idx]
		deflectCounterProb = (float64(sc51300033Evasion[idx]) / 1000.0) * (float64(sc51300033CounterProb[idx]) / 1000.0)
	}

	// 51300015 猫球·普莉希亚：敌方存活队友护主反击（单体 12%~24%，群体 22.5%~45%）
	var allyCounterDmg float64
	for _, holder := range e.t103AlliesLocked(foe) {
		if holder == nil || holder == foe || holder.IsDead || rtaFighterIsHardCCd(holder) {
			continue
		}
		if superCatCanonicalID(holder.SuperCatBallID) != 51300015 {
			continue
		}
		idx := superCatLvIdx(holder.SuperCatSkillLv)
		bps := sc51300015SingleBps[idx]
		if prof.isAOE {
			bps = sc51300015GroupBps[idx]
		}
		if bps > risk.ally51300015Bps {
			risk.ally51300015Bps = bps
		}
		if !noCounter {
			allyCounterDmg += (float64(bps) / 10000.0) * rtaQuickCounterHitEstimate(holder, actor, false)
		}
	}

	if noCounter || rtaTargetBlocksDamage(actor) {
		return risk
	}

	var totalCounterDmg float64
	if !foeWillDie && !rtaFighterIsHardCCd(foe) {
		prob := float64(directBps) / 10000.0
		if deflectCounterProb > 0 {
			prob = 1.0 - (1.0-prob)*(1.0-deflectCounterProb)
		}
		if prob > 0 {
			totalCounterDmg += prob * rtaQuickCounterHitEstimate(foe, actor, risk.namedCounter)
		}
	}
	totalCounterDmg += allyCounterDmg

	actorEffHP := float64(actor.HP + actor.Shield)
	if actorEffHP < 1 {
		actorEffHP = 1
	}
	risk.expectedDmgRatio = totalCounterDmg / actorEffHP
	return risk
}

func rtaQuickCounterHitEstimate(counterer, victim *CombatFighter, named bool) float64 {
	if counterer == nil || victim == nil {
		return 0
	}
	atk := float64(counterer.EffectiveAtk())
	mult := 1.05
	if named {
		mult = 1.35
	}
	def := float64(victim.EffectiveDef())
	defFactor := 1.0 - def/(def+500.0)
	if defFactor < 0.15 {
		defFactor = 0.15
	}
	critProb := float64(counterer.Crit) / 10000.0
	if critProb < 0 || counterer.CritForbidden {
		critProb = 0
	} else if critProb > 1 {
		critProb = 1
	}
	critMul := float64(counterer.CritMul) / 1000.0
	if critMul < 1.5 {
		critMul = 1.5
	}
	return atk * mult * defFactor * (1.0 + critProb*(critMul-1.0))
}

func estimateRTASkillDamage(actor, target *CombatFighter, sk *CombatSkill, prof rtaSkillProfile) float64 {
	return estimateRTASkillDamageCore(nil, actor, target, sk, prof, rtaPly2Overlay{})
}

func (e *CombatEngine) estimateRTASkillDamageWithOverlayLocked(
	actor, target *CombatFighter,
	sk *CombatSkill,
	prof rtaSkillProfile,
	overlay rtaPly2Overlay,
) float64 {
	return estimateRTASkillDamageCore(e, actor, target, sk, prof, overlay)
}

func estimateRTASkillDamageCore(
	e *CombatEngine,
	actor, target *CombatFighter,
	sk *CombatSkill,
	prof rtaSkillProfile,
	overlay rtaPly2Overlay,
) float64 {
	if actor == nil || target == nil || sk == nil || sk.BoxType != 1 {
		return 0
	}
	atk := float64(actor.EffectiveAtk())
	if overlay.active && overlay.actorAtkMul > 0 {
		atk *= overlay.actorAtkMul
	}
	if sk.ScaleByMaxHP {
		atk = atk*0.5 + float64(actor.MaxHP)*0.12
	}
	if sk.ScaleByDef {
		atk = atk*0.5 + float64(actor.EffectiveDef())*0.85
	}
	if sk.ScaleBySpeed {
		atk *= 1.0 + float64(actor.EffectiveSpd())/1000000.0
	}
	def := float64(target.EffectiveDef())
	if overlay.active && target.Position >= 0 && target.Position < 16 && (overlay.defDownMask&(1<<uint(target.Position))) != 0 {
		if !fighterHasStateInfluence(target, autoPrioInfluenceDefDown) {
			def *= 0.30
		}
	}
	pierceFrac := prof.pierceBaseFrac
	if !prof.isAOE && superCatCanonicalID(actor.SuperCatBallID) == 51300027 && target.Shield > 0 {
		pierceFrac += 0.30
	}
	if prof.breaksShield && target.Shield > 0 && sk.OverviewID == 15000803 {
		pierceFrac = 1.0
	}
	if pierceFrac > 1.0 {
		pierceFrac = 1.0
	}
	// 1218 装甲穿透（单体额外 18% 穿甲，t61PiercedDef 精确口径）
	if !prof.isAOE && hasT52SuitBuff(actor, SuitBuffPenetrate) && def > 0 {
		def = float64(t61PiercedDef(actor, sk, int32(def)))
	}
	def *= (1.0 - pierceFrac)
	defFactor := 1.0 - def/(def+500.0)
	if defFactor < 0.15 {
		defFactor = 0.15
	}
	elemRel := 0
	if !t320IgnoresElementCounter(target) && !fighterIgnoresElementBeats(target) {
		if prof.forceAdvantageElem || (e != nil && e.skillFullForceAdvantageElementLocked(actor, target, sk)) {
			elemRel = 1
		} else {
			elemRel = ElementBeatsFor(actor, target, actor.Element, target.Element)
		}
	}
	elemFactor := 1.0
	switch elemRel {
	case 1:
		elemFactor = 1.25
	case -1:
		elemFactor = 0.80
	}
	critBps := actor.Crit
	if overlay.active && overlay.actorCritBonus > 0 {
		critBps += overlay.actorCritBonus
	}
	// 誓约「格挡」暴击抵抗（纯只读）
	if len(target.OathRippleIDs) > 0 && !prof.alwaysCrit {
		critBps -= oathCritResPermyriad(target)
	}
	critProb := float64(critBps) / 10000.0
	if critProb < 0 {
		critProb = 0
	}
	if critProb > 1 {
		critProb = 1
	}
	critMulRaw := actor.CritMul
	if overlay.active && overlay.actorCritDmgAdd > 0 {
		critMulRaw += overlay.actorCritDmgAdd
	}
	// 誓约「捍卫」暴击伤害缓和（纯只读）
	if len(target.OathRippleIDs) > 0 {
		critMulRaw -= oathCritMitPermille(target)
		if critMulRaw < 1100 {
			critMulRaw = 1100
		}
	}
	critMul := float64(critMulRaw) / 1000.0
	if critMul < 1.5 && len(target.OathRippleIDs) == 0 {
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

	// 机制/套装/誓约/猫球增减伤修正
	extraMul := 1.0
	if hasT52SuitBuff(actor, SuitBuffVulnerable) {
		if overlay.active && target.Position >= 0 && target.Position < 16 && (overlay.defDownMask&(1<<uint(target.Position))) != 0 {
			extraMul *= T61PeelDamageMultiplier
		} else {
			extraMul *= t61PeelMultiplier(actor, target)
		}
	}
	if drMul := t114OverchargeDRMul(target); drMul > 0 && drMul < 1.0 {
		extraMul *= drMul
	}
	if len(actor.OathRippleIDs) > 0 {
		extraMul *= oathOffenseDamageMultiplier(actor, target, sk, !prof.isAOE, prof.isAOE, oathAttackNormal)
	}
	if len(target.OathRippleIDs) > 0 {
		extraMul *= oathDefenseDamageMultiplier(actor, target, false)
	}
	if prof.scalesWithCorrosion {
		if c := corrosionStackCount(target); c > 0 {
			extraMul *= 1.0 + 0.15*float64(c)
		}
	}
	if prof.scalesWithBurn {
		if dot := rtaTargetDOTSnapshot(target); dot.burnCount > 0 {
			extraMul *= 1.0 + 0.20*float64(dot.burnCount)
		}
	}
	if superCatCanonicalID(actor.SuperCatBallID) == 51300011 && t239DebuffCount(target) > 0 {
		extraMul *= 1.36
	}
	if !prof.isAOE && pierceFrac > 0 && e != nil {
		for _, holder := range e.t103AlliesLocked(target) {
			if holder != nil && !holder.IsDead && superCatCanonicalID(holder.SuperCatBallID) == 51300036 {
				extraMul *= 1.0 - sc51300036PierceDR[superCatLvIdx(holder.SuperCatSkillLv)]
				break
			}
		}
	}
	return atk * prof.damageMult * defFactor * elemFactor * critFactor * extraMul
}

// ---- 4. 友方单点辅助与主 C 价值评估 ----

// rtaAllyCarryValue 评估友方单位作为主 C / 核心输出（或关键救援位）的战术权重。
func rtaAllyCarryValue(ally *CombatFighter, enemiesAlive []*CombatFighter) float64 {
	if ally == nil || ally.IsDead {
		return 0
	}
	atk := float64(ally.EffectiveAtk())
	bestScale := atk
	bestReadyMult := 0.85
	hasReadyBig := false
	for _, s := range ally.Skills {
		if s == nil || s.IsPassive || s.BoxType != 1 {
			continue
		}
		sc := atk
		if s.ScaleByMaxHP {
			if hpS := atk*0.5 + float64(ally.MaxHP)*0.12; hpS > sc {
				sc = hpS
			}
		}
		if s.ScaleByDef {
			if defS := atk*0.5 + float64(ally.EffectiveDef())*0.85; defS > sc {
				sc = defS
			}
		}
		if sc > bestScale {
			bestScale = sc
		}
		if s.CurrentCD <= 0 && skillAffordableForNormalCast(ally, s) {
			m := rtaSkillDamageMult(s)
			if (s.TargetAmount == -1 || s.TargetAmount > 1 || s.IsAOE) && len(enemiesAlive) >= 2 {
				m *= 1.35
			}
			if m > bestReadyMult {
				bestReadyMult = m
			}
			if s.Cooldown >= 2 || s.SkillPos >= 3 {
				hasReadyBig = true
			}
		}
	}
	critProb := float64(ally.Crit) / 10000.0
	if critProb < 0 || ally.CritForbidden {
		critProb = 0
	} else if critProb > 1 {
		critProb = 1
	}
	critMul := float64(ally.CritMul) / 1000.0
	if critMul < 1.5 {
		critMul = 1.5
	}
	power := bestScale * bestReadyMult * (1.0 + critProb*(critMul-1.0))
	val := math.Min(power/75.0, 220.0)
	if hasReadyBig {
		val += 55.0
	}
	return val
}

// bestAllyImmediateActionScoreLocked 只读预览若此刻赋予 ally 一个追加回合，其下一手的最优战场收益（仅 1-ply，零修改）。
func (e *CombatEngine) bestAllyImmediateActionScoreLocked(
	ally *CombatFighter,
	alliesMap map[int32]*CombatFighter,
	alliesAlive []*CombatFighter,
	enemiesAlive []*CombatFighter,
	deadAllies []*CombatFighter,
	tlSnap rtaTimelineSnapshot,
	basePlan rtaTimelinePlan,
) float64 {
	if ally == nil || ally.IsDead || IsFighterStunned(ally) {
		return 0
	}
	cands := rtaLegalActiveSkills(ally)
	if len(cands) == 0 {
		return 0
	}
	best := 0.0
	for _, sk := range cands {
		prof := analyzeRTASkillProfile(sk)
		anchors := e.rtaLegalTargetAnchorsLocked(ally, sk, prof, alliesMap, deadAllies)
		for _, anc := range anchors {
			sc, _, _ := e.scoreRTAActionDetailedLocked(
				ally, sk, prof, anc,
				alliesMap, alliesAlive, enemiesAlive, deadAllies,
				tlSnap, basePlan, 0, rtaPly2Overlay{}, 2,
			)
			if sc > best {
				best = sc
			}
		}
	}
	return best
}

// ---- 5. 2-ply 自身追加回合连招评估（严格 5115/5116 门控） ----

func rtaActionGrantsSelfExtraTurn(
	actor *CombatFighter,
	sk *CombatSkill,
	prof rtaSkillProfile,
	enemiesAlive []*CombatFighter,
	estKills int,
	teamHasDebuff bool,
) bool {
	if actor == nil || sk == nil || FighterForbidsExtraTurn(actor) {
		return false
	}
	switch prof.selfExtraTurnMode {
	case rtaSelfExtraAlways:
		return true
	case rtaSelfExtraOnKill:
		return estKills > 0
	case rtaSelfExtraOnCrit:
		return !actor.CritForbidden && actor.Crit >= 8000
	case rtaSelfExtraOnMultiCrit:
		return !actor.CritForbidden && actor.Crit >= 8000 && prof.isAOE && len(enemiesAlive) >= 2
	case rtaSelfExtraOnTeamDebuf:
		return teamHasDebuff
	default:
		return false
	}
}

func buildRTAPly2Overlay(
	actor *CombatFighter,
	sk *CombatSkill,
	prof rtaSkillProfile,
	anchor rtaTargetAnchor,
	enemiesAlive []*CombatFighter,
	killedMask uint16,
	estKills int,
) rtaPly2Overlay {
	ov := rtaPly2Overlay{
		active:         true,
		usedSkillPos:   sk.SkillPos,
		usedSkillReset: prof.killResetsSelfCD && estKills > 0,
		actorAtkMul:    1.0,
		killedMask:     killedMask,
	}
	if !prof.isEnemyPool {
		if (prof.grantsAtkUp || (prof.grantsAtkSpdBuff && (prof.isAOE || anchor.fighter == actor))) && !rtaFighterHasAtkUp(actor) {
			ov.actorAtkMul = 1.50
		}
		if prof.grantsCritUp {
			ov.actorCritBonus = 3000
			ov.actorCritDmgAdd = 300
		}
	} else {
		affected := []*CombatFighter{anchor.fighter}
		if prof.isAOE {
			affected = enemiesAlive
		}
		for _, foe := range affected {
			if foe == nil || foe.IsDead || foe.Position < 0 || foe.Position >= 16 {
				continue
			}
			bit := uint16(1 << uint(foe.Position))
			if prof.dispelsEnemy {
				ov.dispelledMask |= bit
			}
			if prof.grantsDefDown {
				if !fighterHasStateInfluence(foe, BuffInfluenceImmunity) || prof.dispelsEnemy {
					ov.defDownMask |= bit
				}
			}
		}
	}
	return ov
}

// bestSelfPly2ScoreLocked 只读评估 actor 在自身追加回合内的最优第 2 手出招（仅 2-ply，零引擎修改）。
func (e *CombatEngine) bestSelfPly2ScoreLocked(
	actor *CombatFighter,
	firstSk *CombatSkill,
	overlay rtaPly2Overlay,
	alliesMap map[int32]*CombatFighter,
	alliesAlive []*CombatFighter,
	enemiesAlive []*CombatFighter,
	deadAllies []*CombatFighter,
	tlSnap rtaTimelineSnapshot,
	basePlan rtaTimelinePlan,
) float64 {
	if actor == nil || actor.IsDead || len(actor.Skills) == 0 {
		return 0
	}
	skillLocked := fighterHasSkillLock(actor)
	best := -1e18
	found := false

	for _, sk2 := range actor.Skills {
		if sk2 == nil || sk2.IsPassive || isBattleStartOnlyPseudoActive(sk2) {
			continue
		}
		if skillLocked && sk2.SkillPos != 1 {
			continue
		}
		// 第 1 手刚放完的技能进入冷却（除非无 CD 或击杀重置）
		if sk2.SkillPos == overlay.usedSkillPos && firstSk.Cooldown > 0 && !overlay.usedSkillReset {
			continue
		}
		// 追加回合开始会执行 TickActorCooldownsLocked（engine_timeline.go:262），因此 CurrentCD<=1 的技能在第 2 手可就绪。
		if sk2.SkillPos != overlay.usedSkillPos && sk2.CurrentCD > 1 {
			continue
		}
		if !skillAffordableForNormalCast(actor, sk2) {
			continue
		}
		prof2 := analyzeRTASkillProfile(sk2)
		anchors2 := e.rtaLegalTargetAnchorsLocked(actor, sk2, prof2, alliesMap, deadAllies)
		for _, anc2 := range anchors2 {
			// 跳过在第 1 手已被预计击杀的敌方目标
			if prof2.isEnemyPool && !prof2.isAOE && anc2.fighter != nil &&
				anc2.pos >= 0 && anc2.pos < 16 && (overlay.killedMask&(1<<uint(anc2.pos))) != 0 {
				continue
			}
			sc2, _, _ := e.scoreRTAActionDetailedLocked(
				actor, sk2, prof2, anc2,
				alliesMap, alliesAlive, enemiesAlive, deadAllies,
				tlSnap, basePlan, 0, overlay, 2,
			)
			if !found || sc2 > best {
				best = sc2
				found = true
			}
		}
	}
	if !found {
		return 0
	}
	return best
}

// ---- 6. 联合效用主评分函数 ----

func (e *CombatEngine) scoreRTAActionDetailedLocked(
	actor *CombatFighter,
	sk *CombatSkill,
	prof rtaSkillProfile,
	anchor rtaTargetAnchor,
	alliesMap map[int32]*CombatFighter,
	alliesAlive []*CombatFighter,
	enemiesAlive []*CombatFighter,
	deadAllies []*CombatFighter,
	tlSnap rtaTimelineSnapshot,
	basePlan rtaTimelinePlan,
	basicKillMask uint16,
	overlay rtaPly2Overlay,
	ply int,
) (score float64, killCount int, killedMask uint16) {
	// 1. 己方池（复活 / 净化 / 友方单点辅助 / 治疗 / 护盾 / 拉条 / 强化 / 变身）
	if !prof.isEnemyPool {
		score = e.scoreRTAAllyActionLocked(
			actor, sk, prof, anchor,
			alliesMap, alliesAlive, enemiesAlive, deadAllies,
			tlSnap, basePlan, ply,
		)
		return score, 0, 0
	}

	// 2. 敌方池攻击 / 驱散 / 控场 / DoT 引爆 / 反击规避 / 分摊评估
	affected := []*CombatFighter{anchor.fighter}
	if prof.isAOE {
		affected = enemiesAlive
	}

	// 判断我方核心是否紧随本回合之后（slot 1）抢在敌方之前出手，若是则破防/驱散/标靶具备极高连招铺垫收益。
	allyCarryNext := basePlan.count > 0 && basePlan.steps[0].side == actor.Side &&
		basePlan.steps[0].fighter != nil && basePlan.steps[0].fighter != actor &&
		rtaAllyCarryValue(basePlan.steps[0].fighter, enemiesAlive) >= 95.0

	var enemyHasAnyMatchingDOT bool
	if prof.detonatesBurn || prof.detonatesShock || prof.detonatesAllDOT {
		for _, foe := range enemiesAlive {
			if rtaEstimateDetonateDamage(actor, foe, sk, prof) > 0 {
				enemyHasAnyMatchingDOT = true
				break
			}
		}
	}

	var totalCounterPenalty float64
	var anyNoCounterBonus float64
	var enemySide UnitSide
	if len(enemiesAlive) > 0 && enemiesAlive[0] != nil {
		enemySide = enemiesAlive[0].Side
	}

	for _, foe := range affected {
		if foe == nil || foe.IsDead {
			continue
		}
		if overlay.active && foe.Position >= 0 && foe.Position < 16 && (overlay.killedMask&(1<<uint(foe.Position))) != 0 {
			continue
		}
		isMain := anchor.fighter != nil && foe.Position == anchor.fighter.Position
		foePosBit := uint16(0)
		if foe.Position >= 0 && foe.Position < 16 {
			foePosBit = 1 << uint(foe.Position)
		}
		preDispelled := overlay.active && (overlay.dispelledMask&foePosBit) != 0

		baseEstDmg := e.estimateRTASkillDamageWithOverlayLocked(actor, foe, sk, prof, overlay)
		detDmg := rtaEstimateDetonateDamage(actor, foe, sk, prof)
		estTotalDmg := baseEstDmg + detDmg

		share := e.rtaTargetShareInfoLocked(actor, foe, sk, prof)
		netDmg := estTotalDmg * (1.0 - share.shareRate)

		effHP := float64(foe.HP + foe.Shield)
		if effHP < 1 {
			effHP = 1
		}
		dmgRatio := netDmg / effHP
		if dmgRatio > 1.35 {
			dmgRatio = 1.35
		}

		blocked := !preDispelled && rtaTargetBlocksDamage(foe)
		immortal := !preDispelled && rtaTargetHasImmortal(foe)
		hasReflect := !preDispelled && e.targetHasReflectionBuff(foe)
		hasCounter13 := !preDispelled && fighterHasStateInfluence(foe, 13)

		// 2a. 无敌 / 必闪 / 不屈 / 强力强化 vs 驱散处理
		dmgWeight := 1.0
		if blocked {
			if prof.dispelsEnemy {
				score += 260.0 // 驱散拆无敌/必闪，极高战术价值
				if allyCarryNext {
					score += 55.0
				}
				dmgWeight = 0.65
			} else {
				dmgWeight = 0.05
				if !prof.isAOE && !anchor.forced {
					score -= 220.0
					if sk.Cooldown > 0 {
						score -= 120.0 // 严防对无敌单位白交大招
					}
				}
			}
		} else if immortal {
			if prof.dispelsEnemy {
				score += 210.0
				if hpPercentOf(foe) <= 20 {
					score += 80.0 // 残血不屈目标被驱散即可立刻收割
				}
				dmgWeight = 0.70
			} else {
				dmgWeight = 0.10
				if !prof.isAOE && !anchor.forced {
					if hpPercentOf(foe) <= 20 {
						score -= 150.0 // 1血不屈无法被非驱散技能击杀，严禁空耗输出
					}
					if sk.Cooldown > 0 {
						score -= 130.0
					}
				}
			}
		} else if prof.dispelsEnemy {
			// 驱散护盾 / 免疫 / 反伤 / 反击态(13) 等高价值强化
			if foe.Shield > 0 || fighterHasStateInfluence(foe, BuffInfluenceImmunity) || hasReflect || hasCounter13 {
				score += 135.0
				if hasCounter13 {
					score += 45.0
				}
				if allyCarryNext && fighterHasStateInfluence(foe, BuffInfluenceImmunity) {
					score += 45.0
				}
			}
		}

		// 2b. 反伤规避（未驱散反伤且自身偏脆/大招高伤）
		if hasReflect && !prof.dispelsEnemy && !rtaTargetBlocksDamage(actor) {
			if hpPercentOf(actor) < 60 || actor.MaxHP < foe.MaxHP {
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

		// 2c. 真实净伤害与斩杀判定（已扣除分摊，已计入 DoT 引爆）
		willKill := !blocked && !immortal && netDmg >= effHP
		dmgScore := dmgRatio * 150.0 * dmgWeight
		if willKill {
			killCount++
			killedMask |= foePosBit
			dmgScore += 320.0
			// 击杀行动条紧迫目标（将在下 1-2 步出手的敌人）额外高加权
			foeRank := basePlan.rankOf(foe.Side, foe.Position)
			if foeRank == 1 {
				dmgScore += 85.0
			} else if foeRank == 2 {
				dmgScore += 45.0
			}
			// 击杀联动（重置 CD / 击杀追击 / 击杀追加回合 / 猫球 51300031/32/52）
			if prof.killTriggerValue > 0 {
				dmgScore += prof.killTriggerValue
			}
			switch superCatCanonicalID(actor.SuperCatBallID) {
			case 51300031, 51300032:
				dmgScore += 75.0
			case 51300052:
				dmgScore += 45.0
			}
			// 若普攻就能稳杀该目标，避免浪费高 CD 无击杀刷新/无追加回合的单体大招
			basicCanKill := (basicKillMask & foePosBit) != 0
			if !prof.isAOE && sk.Cooldown >= 2 && basicCanKill && len(enemiesAlive) > 1 &&
				!prof.killResetsSelfCD && prof.selfExtraTurnMode == rtaSelfExtraNone {
				score -= 115.0
			}
		}

		// 2c-2. DoT 引爆 / 延长 / 叠层专项加权
		if detDmg > 0 && !blocked {
			detRatio := detDmg / effHP
			if detRatio > 1.5 {
				detRatio = 1.5
			}
			score += detRatio*150.0 + 45.0
		} else if !prof.isAOE && (prof.detonatesBurn || prof.detonatesShock || prof.detonatesAllDOT) && enemyHasAnyMatchingDOT && sk.Cooldown > 0 {
			// 有其他挂满 DoT 的目标时，不要把引爆大招浪费在 0 DoT 目标上
			score -= 85.0
		}
		if prof.extendsEnemyDebuffs && (!fighterHasStateInfluence(foe, BuffInfluenceImmunity) || prof.dispelsEnemy) {
			dot := rtaTargetDOTSnapshot(foe)
			debuffs := t239DebuffCount(foe)
			if dot.totalCount() > 0 {
				score += float64(dot.totalCount()) * 65.0
			} else if debuffs > 0 {
				score += float64(debuffs) * 30.0
			} else if !prof.isAOE && sk.Cooldown > 0 {
				score -= 60.0
			}
		}

		// 2c-3. 分摊与共感(5108)战术修正
		if share.ignoredShare && (e.guardShareCandidateRateLocked(foe) > 0 || func() bool { _, r := e.superCatMaxShareCandidateLocked(foe); return r > 0 }()) {
			score += 65.0 // 无视分摊直穿核心
		}
		if share.shareRate > 0 && share.protector != nil && !share.protector.IsDead && !blocked {
			sharedDmg := estTotalDmg * share.shareRate
			protEffHP := float64(share.protector.HP + share.protector.Shield)
			if protEffHP < 1 {
				protEffHP = 1
			}
			if sharedDmg >= protEffHP && !rtaTargetBlocksDamage(share.protector) && !rtaTargetHasImmortal(share.protector) {
				score += 180.0 // 借分摊顺带击杀残血分摊坦
			}
		}
		if share.empathyCount > 0 && !blocked && share.empathyLowHP != nil {
			hpLoss := netDmg - float64(foe.Shield)
			if hpLoss > 0 {
				empDmg := hpLoss * 0.40
				empEffHP := float64(share.empathyLowHP.HP + share.empathyLowHP.Shield)
				if empEffHP < 1 {
					empEffHP = 1
				}
				score += math.Min(empDmg/empEffHP, 1.0) * 105.0
				if empDmg >= empEffHP && !rtaTargetHasImmortal(share.empathyLowHP) {
					score += 210.0 // 共感 40% 反噬直接收掉敌方共感坦
				}
			}
		}

		// 2c-4. 反击风险规避 & 禁反击技能优先（t60 / 51300015 / 51300033 / 51300058 / t67）
		cRisk := e.rtaAssessCounterRiskLocked(actor, foe, sk, prof, willKill, prof.dispelsEnemy)
		if cRisk.noCounterSkill {
			if cRisk.directCounterBps >= 2000 || cRisk.evasion51300033 > 0 || cRisk.ally51300015Bps >= 1200 {
				bonus := 65.0 + float64(cRisk.directCounterBps)/10000.0*95.0
				if cRisk.ally51300015Bps >= 1200 {
					bonus += 35.0
				}
				if bonus > anyNoCounterBonus {
					anyNoCounterBonus = bonus
				}
			}
		} else if cRisk.expectedDmgRatio > 0.04 {
			pen := cRisk.expectedDmgRatio * 240.0
			if hpPercentOf(actor) < 55 {
				pen *= 1.35
			}
			if cRisk.expectedDmgRatio >= 0.70 {
				pen += 90.0 // 反击可能导致己方当场暴毙
			}
			if pen > 240.0 {
				pen = 240.0
			}
			if prof.isAOE {
				totalCounterPenalty += pen * 0.65
			} else if !anchor.forced {
				totalCounterPenalty += pen
			}
		}

		// 2d. 目标威胁度（主C/复活奶/破防标靶/高进度条/前瞻将动/残血/属性克制）
		threat := rtaEnemyThreatWeight(foe)
		if r := basePlan.rankOf(foe.Side, foe.Position); r == 1 {
			threat += 45.0
		} else if r == 2 {
			threat += 20.0
		}
		switch ElementBeatsFor(actor, foe, actor.Element, foe.Element) {
		case 1:
			threat += 30.0
		case -1:
			threat -= 25.0
		}
		if !blocked && !immortal {
			dmgScore += threat * dmgWeight
		} else if prof.dispelsEnemy {
			dmgScore += threat * 0.6
		}
		if isMain {
			score += dmgScore
		} else {
			score += dmgScore * 0.85
		}

		// 2e. 隐匿单位反制（AOE 无视隐匿不可选中）
		if prof.isAOE && t261IsHidden(foe) {
			score += 110.0
			if hpPercentOf(foe) < 55 {
				score += 85.0
			}
		}

		// 2f. 有效控制 / 高价值减益 / DoT 施加 / 击退窗口（避开免疫与先天免控）
		foeImmune := !preDispelled && fighterHasStateInfluence(foe, BuffInfluenceImmunity) && !prof.dispelsEnemy
		if !foeImmune {
			if prof.appliesHardCC && !rtaFighterIsHardCCd(foe) && !willKill &&
				!namedSkillImmunityBlocksForState(foe, BuffInfluenceStun, 0) &&
				!namedSkillImmunityBlocksForState(foe, BuffInfluenceDowntime, 0) {
				ccVal := 85.0
				foeRank := basePlan.rankOf(foe.Side, foe.Position)
				if foeRank == 1 {
					ccVal += 85.0 // 立刻阻止下一位出手的敌人
				} else if foeRank == 2 || foe.Proceeding >= 0.65 {
					ccVal += 55.0
				}
				if hasRev, hasHeal := rtaFighterHasReviveOrHealSkill(foe); hasRev || hasHeal {
					ccVal += 40.0
				}
				score += ccVal
			}
			if prof.appliesHighDebuff && !willKill {
				debBonus := 55.0 + threat*0.25
				if prof.grantsDefDown && allyCarryNext && !fighterHasStateInfluence(foe, autoPrioInfluenceDefDown) {
					debBonus += 65.0 // 破防后紧接我方主 C 出手，形成完美连携
				}
				score += debBonus
			}
			if prof.appliesDOT && !willKill {
				score += 45.0
			}
			if prof.pullsEnemyGauge && !willKill && !fighterHasChainLock(foe) && foe.Proceeding >= 0.35 {
				pullBonus := 40.0 + float64(foe.Proceeding)*75.0
				if basePlan.rankOf(foe.Side, foe.Position) == 1 {
					pullBonus += 45.0
				}
				score += pullBonus
			}
			if prof.extendsEnemyCD > 0 && !willKill {
				readyBig := 0
				for _, fs := range foe.Skills {
					if fs != nil && !fs.IsPassive && fs.CurrentCD == 0 && fs.Cooldown >= 2 && skillAffordableForNormalCast(foe, fs) {
						readyBig++
					}
				}
				if readyBig > 0 {
					ext := prof.extendsEnemyCD
					if ext > 3 {
						ext = 3
					}
					cdVal := float64(readyBig) * (65.0 + float64(ext)*22.0)
					if r := basePlan.rankOf(foe.Side, foe.Position); r == 1 {
						cdVal *= 1.40
					} else if r == 2 || foe.Proceeding >= 0.65 {
						cdVal *= 1.15
					}
					score += cdVal
				}
			}
		}
	}

	if totalCounterPenalty > 320.0 {
		totalCounterPenalty = 320.0
	}
	score -= totalCounterPenalty
	score += anyNoCounterBonus

	// 2f-2. 击退行动条真实推演超车奖励（仅在推条技能且 ply==1 时运行一次轻量栈推演）
	if ply == 1 && prof.pullsEnemyGauge && enemySide != "" {
		pullPos := anchor.pos
		if prof.isAOE {
			pullPos = -1
		}
		afterPull := rtaSimulateTimelinePlan(tlSnap, rtaTimelineDelta{
			killedEnemyMask: killedMask,
			pullEnemySide:   enemySide,
			pullEnemyPos:    pullPos,
			pullEnemyDelta:  prof.enemyGaugePullPct,
		}, rtaLookaheadHorizon)
		if basePlan.count > 0 && afterPull.count > 0 &&
			basePlan.steps[0].side != actor.Side && afterPull.steps[0].side == actor.Side {
			score += 95.0 // 击退成功把下一顺位从敌方抢回给我方！
		}
	}

	// 2g. 多目标斩杀 / 附带友方增益奖励（注意：自身追加回合已由 2-ply 精确评估，不再盲目叠加固定分）
	if killCount >= 2 {
		score += float64(killCount-1) * 140.0
	}
	if prof.pushesAllyGauge {
		if ply == 1 {
			score += e.rtaEvaluateGaugePushScoreLocked(actor, nil, true, prof.allyGaugePushPct, alliesAlive, enemiesAlive, tlSnap, basePlan)
		} else {
			score += 100.0
		}
	}
	if prof.cleansesAllies {
		for _, a := range alliesAlive {
			if rtaFighterIsHardCCd(a) {
				score += 140.0
			}
		}
	}
	if prof.grantsShield || prof.isHeal {
		for _, a := range alliesAlive {
			if hpPercentOf(a) < 50 {
				score += 75.0
				break
			}
		}
	}

	return score, killCount, killedMask
}

// scoreRTAAllyActionLocked 精确评估己方池技能（涵盖单点追加回合、减 CD、精准推条、无敌/加攻/护盾、复活与治疗）。
func (e *CombatEngine) scoreRTAAllyActionLocked(
	actor *CombatFighter,
	sk *CombatSkill,
	prof rtaSkillProfile,
	anchor rtaTargetAnchor,
	alliesMap map[int32]*CombatFighter,
	alliesAlive []*CombatFighter,
	enemiesAlive []*CombatFighter,
	deadAllies []*CombatFighter,
	tlSnap rtaTimelineSnapshot,
	basePlan rtaTimelinePlan,
	ply int,
) float64 {
	score := 0.0

	// 排除自身的单点友方技能若被迫点到自己（仅剩自己存活），严防空放
	if prof.excludesSelfAlly && anchor.fighter == actor {
		return -420.0
	}

	// 1a. 复活最高优先（严格检查 5007 复归禁止与 T114CoreBroken 核心破坏，0 可复活目标时严禁白交）
	if prof.isRevive {
		revivable := e.t42RevivableDeadAlliesLocked(actor)
		if len(revivable) > 0 {
			score += 520.0
			if anchor.fighter != nil && anchor.fighter.IsDead && !anchor.fighter.T114CoreBroken {
				score += float64(anchor.fighter.Atk) / 80.0
				hasRev, hasHeal := rtaFighterHasReviveOrHealSkill(anchor.fighter)
				if hasRev || hasHeal {
					score += 60.0
				}
			}
		} else {
			score -= 260.0
		}
	}

	// 1b. 友方单点追加回合（爱丽丝 15006302/04 等，精准选收益最大主 C，严禁浪费给 5115/5116 封锁目标）
	if prof.grantsAllyExtraTurn && anchor.fighter != nil {
		ally := anchor.fighter
		if FighterForbidsExtraTurn(ally) {
			// 5115 / 5116 封锁下追加回合完全作废
			score -= 320.0
		} else if rtaFighterIsHardCCd(ally) && !prof.cleansesAllies {
			score -= 220.0
		} else {
			carryVal := rtaAllyCarryValue(ally, enemiesAlive)
			score += 150.0 + carryVal*0.85
			// 在 ply==1 时做 1 步预览：直接看该队友立刻行动能打出的真实最高战场分！
			if ply == 1 {
				allyImmediate := e.bestAllyImmediateActionScoreLocked(
					ally, alliesMap, alliesAlive, enemiesAlive, deadAllies, tlSnap, basePlan,
				)
				score += 0.55 * allyImmediate
			}
			// 若目标本身已经稳居下一顺位（或行动条 >= 0.92），让渡给低条主 C 更赚
			if basePlan.rankOf(ally.Side, ally.Position) == 1 || ally.Proceeding >= 0.92 {
				score -= 95.0
			} else {
				// 行动条越低，白赚的行动条差值越大
				score += float64(1.0-ally.Proceeding) * 70.0
			}
			// 爱丽丝 S2 还会推自己条
			if sk.OverviewID == 15006302 || sk.OverviewID == 15006304 {
				score += 40.0
			}
		}
	}

	// 1c. 友方单点减 CD（卡罗琳 15002303/04、程青烟 15021802/11..14、莫丽丝 15009802/04 等）
	if prof.reducesAllyCD > 0 && anchor.fighter != nil {
		ally := anchor.fighter
		var shavedTurns, unlockedBig int32
		for _, s := range ally.Skills {
			if s == nil || s.IsPassive || s.CurrentCD <= 0 {
				continue
			}
			red := s.CurrentCD
			if red > prof.reducesAllyCD {
				red = prof.reducesAllyCD
			}
			shavedTurns += red
			if s.CurrentCD-red == 0 && s.Cooldown >= 2 {
				unlockedBig++
			}
		}
		if shavedTurns == 0 {
			// 目标全部技能均未在冷却：对纯减 CD 技能大幅扣分，严防白交！
			if !prof.isHeal && !prof.pushesAllyGauge && !prof.cleansesAllies && !prof.grantsInvincible {
				score -= 240.0
			}
		} else {
			carryVal := rtaAllyCarryValue(ally, enemiesAlive)
			cdBonus := float64(shavedTurns)*75.0 + float64(unlockedBig)*145.0 + carryVal*0.65
			hasRev, hasHeal := rtaFighterHasReviveOrHealSkill(ally)
			if len(deadAllies) > 0 && hasRev {
				cdBonus += 180.0 // 刷好复活大招救场
			} else if hasHeal && rtaTeamMinHPPct(alliesAlive) < 55 {
				cdBonus += 80.0
			}
			if r := basePlan.rankOf(ally.Side, ally.Position); r == 1 || r == 2 {
				cdBonus += 45.0 // 即将行动，刚解封的大招立刻就能放出
			}
			score += cdBonus
		}
	}

	// 1d. 净化弱化/解控
	if prof.cleansesAllies {
		targets := alliesAlive
		if !prof.isAOE && anchor.fighter != nil {
			targets = []*CombatFighter{anchor.fighter}
		}
		for _, a := range targets {
			if rtaFighterIsHardCCd(a) {
				score += 240.0
				if !prof.isAOE {
					score += rtaAllyCarryValue(a, enemiesAlive) * 0.35
				}
			}
			if d := t239DebuffCount(a); d >= 2 {
				score += 95.0 + float64(d)*25.0
			} else if d == 1 {
				score += 35.0
			}
		}
	}

	// 1e. 友方无敌（奈莎 15001903/04 等）
	if prof.grantsInvincible {
		targets := alliesAlive
		if !prof.isAOE && anchor.fighter != nil {
			targets = []*CombatFighter{anchor.fighter}
		}
		enemyNext := basePlan.count > 0 && basePlan.steps[0].side != actor.Side
		for _, a := range targets {
			if a == nil || a.IsDead {
				continue
			}
			if !prof.cleansesAllies && rtaFighterHasBanIncrease(a) {
				if !prof.isAOE {
					score -= 160.0
				}
				continue
			}
			if fighterHasStateInfluence(a, BuffInfluenceInvincible) {
				if !prof.isAOE {
					score -= 90.0
				}
				continue
			}
			hpPct := hpPercentOf(a)
			carryVal := rtaAllyCarryValue(a, enemiesAlive)
			var invVal float64
			switch {
			case hpPct < 45:
				invVal = 215.0 + float64(45-hpPct)*3.5 + carryVal*0.45
				if enemyNext {
					invVal += 55.0
				}
			case hpPct < 75:
				invVal = 85.0 + carryVal*0.30
				if enemyNext {
					invVal += 35.0
				}
			default:
				// 满血单位无敌仅作锦上添花，防止无追加回合时浪费整回合替代直接爆发
				invVal = 35.0 + carryVal*0.18
				if enemyNext && a != actor {
					invVal += 25.0
				}
			}
			score += invVal
		}
	}

	// 1f. 延长友方增益（夏洛特觉醒 15007104 等）
	if prof.extendsAllyBuffs && anchor.fighter != nil {
		_, extScore := rtaCountExtendableBuffs(anchor.fighter)
		score += extScore
	}

	// 1g. 治疗与护盾（严防满血浪费高 CD 纯奶大招）
	if prof.isHeal || prof.grantsShield {
		targets := alliesAlive
		if !prof.isAOE && anchor.fighter != nil {
			targets = []*CombatFighter{anchor.fighter}
		}
		var sumPct int32
		minPct := int32(100)
		healableCount := 0
		for _, a := range targets {
			if a == nil || a.IsDead {
				continue
			}
			pct := hpPercentOf(a)
			if prof.isHeal && !prof.grantsShield && fighterHasStateInfluence(a, BuffInfluenceBanHeal) {
				continue
			}
			if !prof.isHeal && prof.grantsShield && !prof.cleansesAllies && rtaFighterHasBanIncrease(a) {
				continue
			}
			healableCount++
			sumPct += pct
			if pct < minPct {
				minPct = pct
			}
		}
		if healableCount > 0 {
			avgPct := sumPct / int32(healableCount)
			switch {
			case minPct < 40:
				score += 320.0 + float64(40-minPct)*3.5
			case avgPct < 55:
				score += 240.0 + float64(55-avgPct)*2.5
			case minPct < 70:
				score += 110.0 + float64(70-minPct)*1.5
			case minPct > 85:
				if prof.isPureSupportSkill && sk.Cooldown > 0 {
					score -= 180.0
				} else if prof.isHeal && !prof.pushesAllyGauge && !prof.grantsAtkSpdBuff && !prof.grantsImmunity && !prof.grantsInvincible && prof.reducesAllyCD == 0 {
					score -= 120.0
				}
			}
			// 单体护盾给残血或脆皮高威胁主 C 加分
			if prof.grantsShield && !prof.isAOE && anchor.fighter != nil {
				if hpPercentOf(anchor.fighter) < 65 {
					score += rtaAllyCarryValue(anchor.fighter, enemiesAlive) * 0.35
				}
			}
		} else if (prof.isHeal || prof.grantsShield) && !prof.pushesAllyGauge && prof.reducesAllyCD == 0 && !prof.cleansesAllies {
			score -= 200.0
		}
	}

	// 1h. 团队/单体拉条（通过栈上行动条只读推演验证真实超车收益！）
	if prof.pushesAllyGauge && !prof.grantsAllyExtraTurn {
		pushPct := prof.allyGaugePushPct
		if prof.charlotteMissingPush && anchor.fighter != nil {
			missing := float32(100 - hpPercentOf(anchor.fighter))
			pushPct = missing * 0.005
			if pushPct > 0.75 {
				pushPct = 0.75
			}
		}
		if pushPct <= 0 {
			pushPct = 0.25
		}
		score += e.rtaEvaluateGaugePushScoreLocked(actor, anchor.fighter, prof.isAOE, pushPct, alliesAlive, enemiesAlive, tlSnap, basePlan)
	}

	// 1i. 免疫与攻速/暴击强化（单点优先给未带加攻且即将出手的最高输出主 C；避开不可强化 BanIncrease）
	if prof.grantsImmunity {
		targets := alliesAlive
		if !prof.isAOE && anchor.fighter != nil {
			targets = []*CombatFighter{anchor.fighter}
		}
		missing := 0
		blockedBanInc := 0
		for _, a := range targets {
			if a == nil || a.IsDead {
				continue
			}
			if !prof.cleansesAllies && rtaFighterHasBanIncrease(a) {
				blockedBanInc++
				continue
			}
			if !fighterHasStateInfluence(a, BuffInfluenceImmunity) {
				missing++
			}
		}
		score += float64(missing) * 55.0
		if !prof.isAOE && blockedBanInc > 0 && missing == 0 {
			score -= 140.0
		}
	}
	if prof.grantsAtkSpdBuff || prof.grantsAtkUp {
		if prof.isAOE {
			validCnt := 0
			for _, a := range alliesAlive {
				if a != nil && !a.IsDead && (prof.cleansesAllies || !rtaFighterHasBanIncrease(a)) {
					validCnt++
				}
			}
			if validCnt > 0 {
				score += 125.0 + float64(validCnt)*25.0
			} else {
				score -= 160.0
			}
		} else if anchor.fighter != nil {
			ally := anchor.fighter
			if !prof.cleansesAllies && rtaFighterHasBanIncrease(ally) {
				score -= 140.0
			} else {
				carryVal := rtaAllyCarryValue(ally, enemiesAlive)
				buffVal := 45.0 + carryVal*0.32
				if prof.grantsAtkUp && rtaFighterHasAtkUp(ally) {
					buffVal *= 0.25 // 已有加攻，避免重复浪费
				}
				if ally != actor {
					if r := basePlan.rankOf(ally.Side, ally.Position); r == 1 || r == 2 {
						buffVal += 50.0 // 队友马上出手立刻吃满加攻爆发
					}
				}
				score += buffVal
			}
		}
	}
	if prof.isMorph {
		score += 180.0
	}
	return score
}

// rtaEvaluateGaugePushScoreLocked 在栈上行动条快照里模拟推条，按真实“超车敌人数 × 主 C 价值”计分。
func (e *CombatEngine) rtaEvaluateGaugePushScoreLocked(
	actor *CombatFighter,
	target *CombatFighter,
	isAOE bool,
	pushPct float32,
	alliesAlive []*CombatFighter,
	enemiesAlive []*CombatFighter,
	tlSnap rtaTimelineSnapshot,
	basePlan rtaTimelinePlan,
) float64 {
	if !isAOE {
		if target == nil || target.IsDead || fighterHasChainLock(target) {
			return -40.0
		}
		carryVal := rtaAllyCarryValue(target, enemiesAlive)
		if basePlan.rankOf(target.Side, target.Position) == 1 || target.Proceeding >= 0.94 {
			// 目标本就即将出手，单体拉条收益极低
			return 15.0 + carryVal*0.10
		}
		afterPlan := rtaSimulateTimelinePlan(tlSnap, rtaTimelineDelta{
			pushAllySide:  target.Side,
			pushAllyPos:   target.Position,
			pushAllyDelta: pushPct,
		}, rtaLookaheadHorizon)
		beforeEnemies := basePlan.enemiesBefore(target.Side, target.Position)
		afterEnemies := afterPlan.enemiesBefore(target.Side, target.Position)
		overtaken := beforeEnemies - afterEnemies
		val := 75.0 + carryVal*0.55 + float64(pushPct)*90.0
		if overtaken > 0 {
			val += 110.0 + float64(overtaken)*55.0 + carryVal*0.35
		}
		return val
	}

	// 全体拉条：统计全体队友总共超车敌方多少人次
	afterPlan := rtaSimulateTimelinePlan(tlSnap, rtaTimelineDelta{
		pushAllySide:  actor.Side,
		pushAllyPos:   -1,
		pushAllyDelta: pushPct,
	}, rtaLookaheadHorizon)
	totalOvertaken := 0
	for _, a := range alliesAlive {
		if a == nil || a.IsDead || a == actor || fighterHasChainLock(a) {
			continue
		}
		diff := basePlan.enemiesBefore(a.Side, a.Position) - afterPlan.enemiesBefore(a.Side, a.Position)
		if diff > 0 {
			totalOvertaken += diff
		}
	}
	urgent := e.Round <= 2 || (basePlan.count > 0 && basePlan.steps[0].side != actor.Side)
	base := 150.0
	if urgent {
		base = 235.0
	}
	return base + float64(totalOvertaken)*55.0
}

func rtaTeamMinHPPct(allies []*CombatFighter) int32 {
	minPct := int32(100)
	for _, a := range allies {
		if a == nil || a.IsDead {
			continue
		}
		if p := hpPercentOf(a); p < minPct {
			minPct = p
		}
	}
	return minPct
}

func rtaEnemyThreatWeight(foe *CombatFighter) float64 {
	if foe == nil || foe.IsDead {
		return 0
	}
	w := 0.0
	// 高攻低血脆皮主 C 优先点杀
	atk := float64(foe.EffectiveAtk())
	maxHP := float64(foe.MaxHP)
	if maxHP < 1 {
		maxHP = 1
	}
	w += math.Min(atk/90.0, 55.0)
	if atk/maxHP >= 0.22 {
		w += 35.0
	}
	// 复活/治疗核心优先集火
	hasRev, hasHeal := rtaFighterHasReviveOrHealSkill(foe)
	if hasRev {
		w += 95.0
	} else if hasHeal {
		w += 55.0
	}
	// 即将行动的高条威胁
	if foe.Proceeding >= 0.70 {
		w += 50.0
	}
	// 破防 / 标靶增伤窗口
	if fighterHasStateInfluence(foe, autoPrioInfluenceDefDown) {
		w += 55.0
	}
	if fighterHasStateInfluence(foe, BuffInfluenceMark) {
		w += 45.0
	}
	// 残血集火加成
	hpPct := hpPercentOf(foe)
	w += float64(100-hpPct) * 0.75
	return w
}
