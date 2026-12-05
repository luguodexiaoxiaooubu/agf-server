package combat

// t67：防卫模式、15000802 条件加速/除罩、15000503/504 后置状态命中下降。
// 证据：TEXT_T65_DISPEL_FOLLOWUPS.md + TEXT_T67_FINAL_PARAMS.md。
// 文本事实直接采用；未定项集中为 text-derived/evidence_missing 参数。

import (
	"regexp"

	"server/config"
)

const (
	T67GuardStateID          int32 = 50016310 // 50016310/11/12 族，bsInfluence=20001（文本事实）
	T67GuardOpenEnergy       int32 = 100      // 开启能量 100
	T67GuardSelfHitCost      int32 = 20       // 自身被击 -20
	T67GuardAllyHitCost      int32 = 10       // 其他己方受单体攻击 -10
	T67GuardDamageMultiplier       = 0.85     // 全体己方受伤 -15%
	T67SpeedBuffStateID      int32 = 50000013 // 速度上升 9 系（文本事实）
	T67StatusHitStateID      int32 = 50000083 // 50999210，bsInfluence=110（文本事实）
	T67StatusHitMultiplier         = 0.50     // 状态命中下降 50%（文本事实）
	// 50999210 持续回合在 Skillsum/Skillbranch/Skillshow 三层均无参数列（t66
	// 结构性确认 evidence_missing）；这里只给可配置默认值，不冒充原文。
	T67StatusHitDuration int32 = 2
	// 5099 系候选行（t66 候选 50016110，行级绑定 evidence_missing）；不用于判定，
	// 仅作为 15001601 的 text-derived 防护罩载体。
	T67GuardShieldStateID  int32 = 50016110
	T67GuardShieldDuration int32 = 2
	T67ShieldImmuneStateID int32 = 50999751 // 免解防护罩（文本事实）
)

func t67BuffInfluence(f *CombatFighter, stateID int32) bool {
	if f == nil {
		return false
	}
	for _, b := range f.Buffs {
		if b != nil && b.StateID == stateID && b.Duration >= 0 {
			return true
		}
	}
	return false
}

func t67HasGuard(f *CombatFighter) bool {
	if f == nil {
		return false
	}
	if f.GuardEnergy > 0 {
		return true
	}
	for _, id := range []int32{50016310, 50016311, 50016312} {
		if t67BuffInfluence(f, id) {
			return true
		}
	}
	return false
}

func (e *CombatEngine) t67GuardCarrierLocked(side UnitSide) *CombatFighter {
	team := e.teamForSideLocked(side)
	// t15：位置空间统一走 combatPositions()（1..9）。旧写法 1..4 会漏掉
	// 5/6 号敌人 —— 它们同样在 teamForSideLocked 返回的 map 里，能被打、能计胜负。
	for _, pos := range combatPositions() {
		if f := team[pos]; f != nil && !f.IsDead && t67HasGuard(f) {
			return f
		}
	}
	return nil
}

func (e *CombatEngine) t67GuardDamageMultiplier(target *CombatFighter) float64 {
	if target == nil {
		return 1.0
	}
	if e.t67GuardCarrierLocked(target.Side) != nil {
		return T67GuardDamageMultiplier
	}
	return 1.0
}

// 仅按原文列出的库努特专武版本合并已乘入的防卫乘数和同次暴击减伤。
func t67CritDamageAdjustment(target *CombatFighter, guardMul, critMul float64) float64 {
	if guardMul <= 0 {
		return critMul
	}
	hasKnut := false
	for _, ov := range []int32{15015511, 15015512, 15015513, 15015514} {
		if t12SkillByOverview(target, ov) != nil {
			hasKnut = true
			break
		}
	}
	if !hasKnut {
		return critMul
	}
	if critMul < guardMul {
		return critMul / guardMul
	}
	return 1.0
}

var b25KnutReadyDR = regexp.MustCompile(`「赤色王者」\s*处于可以使用的状态，自身受到伤害降低量提升至\s*(\d+)\s*%`)

// b25KnutCritDRMul 只读持有者的精确等级原文；未取到原文时保留已有候选。
func b25KnutCritDRMul(victim *CombatFighter, base float64) float64 {
	for _, ov := range []int32{15015512, 15015513, 15015514} {
		sk := t12SkillByOverview(victim, ov)
		if sk == nil {
			continue
		}
		pct, ok := t114MatchInt(ov, sk.SkillLevel, reT114CritDR)
		if !ok || pct <= 0 || pct > 100 {
			continue
		}
		// 只认实际持有的同名 S3，不推断觉醒变体是否授予；按普通施放门判就绪。
		s3 := victim.Skills[3]
		if s3 != nil && (s3.OverviewID == 15015503 || s3.OverviewID == 15015504) &&
			s3.SkillPos == 3 && !s3.IsPassive && s3.CurrentCD <= 0 &&
			!fighterHasSkillLock(victim) && (s3.Cost <= 0 || victim.CP >= s3.Cost) {
			if readyPct, found := t114MatchInt(ov, sk.SkillLevel, b25KnutReadyDR); found && readyPct > pct && readyPct <= 100 {
				pct = readyPct
			}
		}
		if candidate := 1.0 - float64(pct)/100.0; candidate < base {
			base = candidate
		}
	}
	return base
}

// T67GuardDamageMultiplierForTest 供跨包测试只读验证防卫模式 15% 减伤生效与移除。
func (e *CombatEngine) T67GuardDamageMultiplierForTest(target *CombatFighter) float64 {
	if e == nil {
		return 1.0
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.t67GuardDamageMultiplier(target)
}

// T67OnHitForTest 供跨包测试模拟受击能量衰减。
func (e *CombatEngine) T67OnHitForTest(target *CombatFighter, sk *CombatSkill) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.t67OnHitLocked(target, sk)
}

// t67OnHitLocked：文本事实的防卫能量扣减。只对主伤害命中调用；辅助段不重复扣。
func (e *CombatEngine) t67OnHitLocked(target *CombatFighter, sk *CombatSkill) {
	if e == nil || target == nil || target.IsDead {
		return
	}
	carrier := e.t67GuardCarrierLocked(target.Side)
	if carrier == nil {
		return
	}
	cost := T67GuardAllyHitCost
	if carrier == target {
		cost = T67GuardSelfHitCost
	} else if sk != nil && sk.TargetAmount != 1 {
		return // 其他己方只有“单体攻击”扣 10
	}
	carrier.GuardEnergy -= cost
	if carrier.GuardEnergy <= 0 {
		carrier.GuardEnergy = 0
		kept := carrier.Buffs[:0]
		for _, b := range carrier.Buffs {
			if b == nil {
				continue
			}
			if b.StateID == 50016310 || b.StateID == 50016311 || b.StateID == 50016312 {
				continue
			}
			kept = append(kept, b)
		}
		carrier.Buffs = kept
	}
}

func (e *CombatEngine) t67OpenDefenseLocked(actor *CombatFighter) {
	if e == nil || actor == nil || actor.IsDead {
		return
	}
	team := e.teamForSideLocked(actor.Side)
	// t15：位置空间统一走 combatPositions()（1..9）。旧写法 1..4 会漏掉
	// 5/6 号敌人 —— 它们同样在 teamForSideLocked 返回的 map 里，能被打、能计胜负。
	for _, pos := range combatPositions() {
		if f := team[pos]; f != nil && !f.IsDead {
			e.ExecuteDispelLocked(f, 2, 0) // 清除己方全体减益
		}
	}
	e.applyBuffLocked(actor.Side, actor.Position, &BuffSpec{
		StateID: T67GuardStateID, Duration: 0, Label: "text:t67:defense",
		SourceSide: actor.Side, SourcePos: actor.Position,
	})
	actor.GuardEnergy = T67GuardOpenEnergy
}

func t67ProbabilityFor(sk *CombatSkill) int32 {
	lv := int32(1)
	if sk != nil && sk.SkillLevel > 0 {
		lv = sk.SkillLevel
	}
	table := []int32{80, 80, 85, 85, 90, 90, 100, 100}
	if lv > int32(len(table)) {
		lv = int32(len(table))
	}
	return table[lv-1]
}

func t67DispelSpecForActor(actor *CombatFighter, sk *CombatSkill) DispelSpec {
	if sk == nil {
		return t52DispelSpecForSkill(sk)
	}
	// t146：玛格特 601/602/603 的白名单净化（概率/数量逐级取自原文常量表）。
	// 放在最前面，避免落到 t52 的 ParseDispelSpecFromDesc（它吃掩码展示串且不认「清除/减益」）。
	if spec, _, ok := margotCleanseT146SpecFor(sk); ok {
		return spec
	}
	switch sk.OverviewID {
	// 组03 胡桃 15007403（I18n 逐级同文）：「使用该技能前，解除目标 2 个增益状态。」
	// 时点是**伤害之前**，由 combat/hero_batch03.go 的 b03HutaoS3PreCastDispelLocked 独占
	// （t67/t199 的派发都在伤害段之后，目标被打死就再也观察不到「解除」，实测落到了
	// 另一名存活的敌人身上）。这里显式不接管，避免二次执行。
	case b03HutaoS3:
		return DispelSpec{}
	// 组03 神乐 15008101 的净化由 combat/hero_batch03.go 的 b03KaguraS1CleanseLocked 独占：
	// 原文是「N% 概率清除我方随机目标 1 个减益状态；自身存在破魔时变为清除 2 个**不同目标**」，
	// 需要按等级取概率并挑不同目标。t52 走 ActiveDescFor 掩码串只会给出「Count=2、概率100」，
	// 且不看破魔条件（实测多净化 1 名己方）。因此本处显式交出该技能的净化，避免双执行。
	case b03KaguraS1:
		return DispelSpec{}
	case 15022201:
		// 世隙观者狸鞠 S1「不处于免疫清 1 增益 / 处于免疫清免疫」由 skills_full_mod_part04 独占。
		return DispelSpec{}
	case 15001602, 15001605, 15001607, 15001608:
		spec := DispelSpec{IsDispel: true, TargetType: 1, Count: 0, Shorten: 2, Probability: t67ProbabilityFor(sk)}
		if t67HasGuard(actor) {
			spec.Shorten = 0 // 防卫分支：解除所有，不缩短
		}
		return spec
	case 15000802:
		lv := sk.SkillLevel
		if lv <= 0 {
			lv = 1
		}
		prob := []int32{70, 70, 80, 80, 100, 100}
		if lv > int32(len(prob)) {
			lv = int32(len(prob))
		}
		// 5099 条件在 active_buffs 时点未结算，S2 的“无视抵抗”由后置 t67 处理；
		// 这里保留主驱散 2 增益/概率。
		return DispelSpec{IsDispel: true, TargetType: 1, Count: 2, Probability: prob[lv-1]}
	case 15005303, 15005304, 15005311:
		// b01：S3 六级原文皆为无条件「解除目标 1 个增益状态」（I18n lv1-lv6；40%/50%
		// 系烧伤子句，见 t199 注释同类句式）。通用 ParseDispelSpecFromDesc 只认 强化/弱化
		// 短语（t199 的增益写法仅敌方通道），玩家侧无条件驱散被静默跳过；此处沿 15000802
		// 先例按原文常量落子（Count=1/Probability=100），不碰通用解析器。
		// t33：觉醒 15005304（科技3经 AwakeData 315 行可达，maxLevel=6）六级驱散句与
		// 基座逐字同构（仅 95.4%↔99.0% 等伤害数字不同），同口径复用。
		return DispelSpec{IsDispel: true, TargetType: 1, Count: 1, Probability: 100}
	// B33：杏子（10040016）专武 EW 同族 S3（15401612/15401613/15401614，EW 10/20/30 级起逐级替换）
	// 六级原文末句逐字为「为自身解除 1 个减益状态。」（I18n Skilloverview_lv{1..6}Desc_1540161{2,3,4}，
	// 六级同文、无概率句 ⇒ 必定）。旧解析器 ParseDispelSpecFromDesc 只认「个弱化状态」等短语，
	// 不认「个减益状态」⇒ 此前无人消费。此处按原文落 typed self 减益 Count=1；
	// 受众由 active_buffs.go 的 BoxType==1 兜底（=actor），移除走既有 ExecuteDispelLocked/原语，
	// 不改全局词表、不改 single 策略、不新造移除排序。
	case 15401612, 15401613, 15401614:
		// B33（182 规范）：不直接返常量，必须消费 t248 的**合法本级 clause**——
		// 只有精确原文里真有一条「自身 + 减益(type2) + 1 个 + 必定 + 非缩短」子句才落子；
		// 非法等级（0/7 等无精确原文）、本级无该句、方向不符一律 fail-closed 回旧通道，
		// 不广放、不改全局词表、不新 carrier。
		for _, c := range t248DispelClausesForSkill(sk.OverviewID, sk.SkillLevel) {
			if c.Self && c.TargetType == 2 && c.Count == 1 && c.Probability == 100 && c.Shorten == 0 {
				return DispelSpec{IsDispel: true, TargetType: 2, Count: 1, Probability: 100}
			}
		}
		return t52DispelSpecForSkill(sk)
	}
	return t52DispelSpecForSkill(sk)
}

func (e *CombatEngine) t67OpponentSide(side UnitSide) UnitSide {
	if side == e.playerSide {
		return SideEnemy
	}
	return e.playerSide
}

// t216：「本次攻击不会被反击」改为按该技能该等级原文判定，通用覆盖同规则多 ID
// （15011212 L1-L6 及同族），不再逐个 ID 硬编码；15000802 走原文同样命中，故保留其常量分支。
//
// t12（B02-G06）扩写：15004212/213/214（洛贝莉亚专武 S3）原文逐字为「本次攻击不能被反击」
// （client_dump/configs_lua/I18nData_Xls.lua:22996-23001 等），旧正则只认「不会」⇒ 三条被误判为
// 「无消费者」。语义与「不会/无法被反击」等价，故正则改为 不会|不能|无法 三写法同门，不新增 by-id 表。
var reT216NoCounter = regexp.MustCompile("本次攻击(?:不会|不能|无法)被反击")

// 15013803 L1..L6: I18nData_Xls.lua:28880-28885 makes this
// attack uncounterable only while the actor has a gain state.
func t67GainConditionalNoCounter(sk *CombatSkill) bool {
	if sk == nil {
		return false
	}
	switch sk.OverviewID {
	case 15013802, 15013803, 15013804:
		return sk.SkillLevel >= 1 && sk.SkillLevel <= 6
	}
	return false
}

func t67SkillNoCounterForActor(actor *CombatFighter, sk *CombatSkill) bool {
	return t67SkillNoCounter(sk) && (!t67GainConditionalNoCounter(sk) || selfHasGainBuff(actor))
}

func t67SkillNoCounter(sk *CombatSkill) bool {
	if sk == nil {
		return false
	}
	if sk.OverviewID == 15000802 {
		return true
	}
	_, ok := t12Match(sk.OverviewID, sk.SkillLevel, reT216NoCounter)
	return ok
}

func t67TeamHasShieldLocked(team map[int32]*CombatFighter) bool {
	mgr := config.GetConfigManager()
	// t15：位置空间统一走 combatPositions()（1..9）。旧写法 1..4 会漏掉
	// 5/6 号敌人 —— 它们同样在 teamForSideLocked 返回的 map 里，能被打、能计胜负。
	for _, pos := range combatPositions() {
		f := team[pos]
		if f == nil || f.IsDead {
			continue
		}
		for _, b := range f.Buffs {
			if b == nil {
				continue
			}
			cfg, ok := mgr.GetBuffState(b.StateID)
			if ok && cfg != nil && cfg.Influence == 5099 {
				return true
			}
		}
	}
	return false
}

func (e *CombatEngine) t67RemoveShieldsLocked(team map[int32]*CombatFighter) {
	mgr := config.GetConfigManager()
	// t15：位置空间统一走 combatPositions()（1..9）。旧写法 1..4 会漏掉
	// 5/6 号敌人 —— 它们同样在 teamForSideLocked 返回的 map 里，能被打、能计胜负。
	for _, pos := range combatPositions() {
		f := team[pos]
		if f == nil || f.IsDead {
			continue
		}
		kept := f.Buffs[:0]
		removed := false
		for _, b := range f.Buffs {
			if b == nil {
				continue
			}
			cfg, ok := mgr.GetBuffState(b.StateID)
			if ok && cfg != nil && cfg.Influence == 5099 && b.StateID != T67ShieldImmuneStateID {
				removed = true
				continue
			}
			kept = append(kept, b)
		}
		f.Buffs = kept
		if removed {
			e.syncShieldAfterBuffLossLocked(f)
		}
	}
}

// t67PostSkillEffectsLocked 在伤害段结束后执行（S2 罩快照早于 S4 除罩）。
func (e *CombatEngine) t67PostSkillEffectsLocked(actor *CombatFighter, sk *CombatSkill, targets []*CombatFighter) {
	if e == nil || actor == nil || sk == nil {
		return
	}
	switch sk.OverviewID {
	case 15001603, 15001606:
		e.t67OpenDefenseLocked(actor)
	case 15001601, 15001604:
		if !t67HasGuard(actor) {
			return
		}
		team := e.teamForSideLocked(actor.Side)
		var lowest *CombatFighter
		// t15：位置空间统一走 combatPositions()（1..9）。旧写法 1..4 会漏掉
		// 5/6 号敌人 —— 它们同样在 teamForSideLocked 返回的 map 里，能被打、能计胜负。
		for _, pos := range combatPositions() {
			f := team[pos]
			if f == nil || f.IsDead {
				continue
			}
			if lowest == nil || int64(f.HP)*int64(lowest.EffectiveMaxHP()) < int64(lowest.HP)*int64(f.EffectiveMaxHP()) {
				lowest = f
			}
		}
		if lowest != nil {
			shield := int32(float64(actor.EffectiveMaxHP()) * 0.15)
			if shield > 0 {
				e.applyBuffLocked(lowest.Side, lowest.Position, ShieldBuffSpec(T67GuardShieldStateID, T67GuardShieldDuration, shield, "text:t67:defense_shield"))
			}
		}
	case 15000503, 15000504:
		// t40：typed 冻结定义已在同一 actor/namespace/key/level 上持有该 exact 后置状态
		// （active-state:50000083、verified 原句来源、after-state ApplyStatus）时，旧 t67
		// 无条件分支让位，避免与 typed 概率判定形成双生产；无接管/其它分支保持原行为。
		if rt := e.skillFWLive; rt != nil && rt.SkillAllOwnsT67StatusHitLocked(actor, sk) {
			return
		}
		for _, t := range targets {
			if t != nil && !t.IsDead {
				e.applyBuffLocked(t.Side, t.Position, &BuffSpec{
					StateID: T67StatusHitStateID, Duration: T67StatusHitDuration,
					Label: "text:t67:status_hit_down", SourceSide: actor.Side, SourcePos: actor.Position,
				})
			}
		}
	case 15000802:
		// 自身加速必有；有罩则全体加速，随后除罩（S2 快照在 S4 之前）。
		e.applyBuffLocked(actor.Side, actor.Position, &BuffSpec{StateID: T67SpeedBuffStateID, Duration: 2, Label: "text:t67:self_speed"})
		enemyTeam := e.teamForSideLocked(e.t67OpponentSide(actor.Side))
		hasShield := t67TeamHasShieldLocked(enemyTeam)
		if hasShield {
			team := e.teamForSideLocked(actor.Side)
			// t15：位置空间统一走 combatPositions()（1..9）。旧写法 1..4 会漏掉
			// 5/6 号敌人 —— 它们同样在 teamForSideLocked 返回的 map 里，能被打、能计胜负。
			for _, pos := range combatPositions() {
				if f := team[pos]; f != nil && !f.IsDead {
					e.applyBuffLocked(f.Side, f.Position, &BuffSpec{StateID: T67SpeedBuffStateID, Duration: 2, Label: "text:t67:team_speed"})
				}
			}
		}
		e.t67RemoveShieldsLocked(enemyTeam)
	}
}

func t67StatusHitMultiplier(target *CombatFighter) float64 {
	if t67BuffInfluence(target, T67StatusHitStateID) {
		return T67StatusHitMultiplier
	}
	return 1.0
}
