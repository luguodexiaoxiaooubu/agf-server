package combat

import (
	"math"

	"google.golang.org/protobuf/proto"

	"server/config"
)

// 誓约洗练词条（OathripplelevelData_Xls）战斗侧完整实现。
//
// 覆盖全部 36 条誓约词条中的 27 条战斗专用词条（其余 9 条面板属性由
// game/ag_attr.go -> LastAttrs -> SquadUnitInput 直接承载，其中 counter/append
// 在 text_derived_t60.go 统一改用万分比掷骰以消除奇数级 0.5% 截断）：
//   - 6 条元素攻防：e1atk/e2atk/e3atk（湮熔/碎晶/滤波）、e1def/e2def/e3def（固化/结晶/消磁）
//   - 21 族 buff 被动（Num=[240100101..240102110]，数值直接读取配表 configNum[0]）：
//     2401001 格挡（暴击抵抗）、2401002 捍卫（暴击伤害缓和）、2401003 精准（命中率）、
//     2401004 血战（每损失1%生命增伤）、2401005 酣战（每1%当前生命增伤）、
//     2401006 顺势（有增益增伤，回合开始刷新）、2401007 破势（有减益增伤，回合开始刷新）、
//     2401008 据守（有增益减伤，回合开始刷新）、2401009 坚守（有减益减伤，回合开始刷新）、
//     2401010 锐利（单体攻击增伤）、2401011 横扫（群体攻击增伤）、
//     2401012 武装锐化（普攻增伤）、2401013 必杀精通（必杀增伤）、
//     2401014 绝地反击（反击增伤）、2401015 同心戮力（援助攻击增伤）、2401016 势如破竹（追加攻击增伤）、
//     2401017 攻击回旋（攻击后概率减CD1回合，每回合限1次判定）、
//     2401018 受击回旋（受击后概率减CD1回合，每回合限1次判定）、
//     2401019 增益反击（有增益反击率，任意目标使用技能后刷新）、
//     2401020 减益反击（有减益反击率，任意目标使用技能后刷新）、
//     2401021 背水一战（生命<60%反击率，任意目标使用技能后刷新）。

const (
	oathFamCritRes       int32 = 2401001 // 格挡
	oathFamCritMit       int32 = 2401002 // 捍卫
	oathFamHitRate       int32 = 2401003 // 精准
	oathFamLostHPDmg     int32 = 2401004 // 血战
	oathFamCurHPDmg      int32 = 2401005 // 酣战
	oathFamBuffDmgUp     int32 = 2401006 // 顺势
	oathFamDebuffDmgUp   int32 = 2401007 // 破势
	oathFamBuffDmgDown   int32 = 2401008 // 据守
	oathFamDebuffDmgDown int32 = 2401009 // 坚守
	oathFamSingleDmg     int32 = 2401010 // 锐利
	oathFamGroupDmg      int32 = 2401011 // 横扫
	oathFamBasicDmg      int32 = 2401012 // 武装锐化
	oathFamUltDmg        int32 = 2401013 // 必杀精通
	oathFamCounterDmg    int32 = 2401014 // 绝地反击
	oathFamAssistDmg     int32 = 2401015 // 同心戮力
	oathFamFollowupDmg   int32 = 2401016 // 势如破竹
	oathFamAtkCDReduce   int32 = 2401017 // 攻击回旋
	oathFamHitCDReduce   int32 = 2401018 // 受击回旋
	oathFamBuffCounter   int32 = 2401019 // 增益反击
	oathFamDebuffCounter int32 = 2401020 // 减益反击
	oathFamLowHPCounter  int32 = 2401021 // 背水一战
)

type oathAttackKind int32

const (
	oathAttackNormal   oathAttackKind = 0
	oathAttackCounter  oathAttackKind = 1
	oathAttackAssist   oathAttackKind = 2
	oathAttackFollowup oathAttackKind = 3
)

var oathRollPermilleHook func(permille int32) bool

// SetOathRollPermilleForTest 供单测注入誓约概率（千分比 0..1000）的确定性判定。
func SetOathRollPermilleForTest(fn func(int32) bool) func() {
	old := oathRollPermilleHook
	oathRollPermilleHook = fn
	return func() { oathRollPermilleHook = old }
}

func (e *CombatEngine) oathRollPermilleLocked(f *CombatFighter, permille int32, label string) bool {
	if permille <= 0 {
		return false
	}
	if permille >= 1000 {
		return true
	}
	if oathRollPermilleHook != nil {
		return oathRollPermilleHook(permille)
	}
	if e == nil {
		return false
	}
	return e.rollChanceLocked(f, float64(permille)/1000.0, label)
}

func oathFighterHasBuff(f *CombatFighter) bool {
	if f == nil || len(f.Buffs) == 0 {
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
		if meta, ok := cachedBuffStateMeta(mgr, b.StateID); ok && meta.typ == 1 {
			return true
		}
	}
	return false
}

func oathFighterHasDebuff(f *CombatFighter) bool {
	return superCatHasDebuff(f)
}

func oathFighterIsLowHP60(f *CombatFighter) bool {
	if f == nil || f.IsDead {
		return false
	}
	maxHP := f.EffectiveMaxHP()
	if maxHP <= 0 {
		return false
	}
	return int64(f.HP)*100 < int64(maxHP)*60
}

func oathTurnHasBuff(f *CombatFighter) bool {
	if f == nil {
		return false
	}
	if f.OathTurnStateInitialized {
		return f.OathTurnHasBuff
	}
	return oathFighterHasBuff(f)
}

func oathTurnHasDebuff(f *CombatFighter) bool {
	if f == nil {
		return false
	}
	if f.OathTurnStateInitialized {
		return f.OathTurnHasDebuff
	}
	return oathFighterHasDebuff(f)
}

func oathSkillHasBuff(f *CombatFighter) bool {
	if f == nil {
		return false
	}
	if f.OathSkillStateInitialized {
		return f.OathSkillHasBuff
	}
	return oathFighterHasBuff(f)
}

func oathSkillHasDebuff(f *CombatFighter) bool {
	if f == nil {
		return false
	}
	if f.OathSkillStateInitialized {
		return f.OathSkillHasDebuff
	}
	return oathFighterHasDebuff(f)
}

func oathSkillLowHP(f *CombatFighter) bool {
	if f == nil {
		return false
	}
	if f.OathSkillStateInitialized {
		return f.OathSkillLowHP
	}
	return oathFighterIsLowHP60(f)
}

// oathRefreshTurnStartStatesLocked 刷新全场「任意目标回合开始时刷新判定」的誓约条件态（顺势/破势/据守/坚守）。
func (e *CombatEngine) oathRefreshTurnStartStatesLocked() {
	if e == nil {
		return
	}
	for _, team := range []map[int32]*CombatFighter{e.Players, e.Enemies} {
		for _, pos := range combatPositions() {
			f := team[pos]
			if f == nil || f.IsDead || len(f.OathRippleIDs) == 0 {
				continue
			}
			f.OathTurnHasBuff = oathFighterHasBuff(f)
			f.OathTurnHasDebuff = oathFighterHasDebuff(f)
			f.OathTurnStateInitialized = true
		}
	}
}

// oathRefreshPostSkillStatesLocked 刷新全场「任意目标使用技能后刷新判定」的誓约条件态（增益反击/减益反击/背水一战）。
func (e *CombatEngine) oathRefreshPostSkillStatesLocked() {
	if e == nil {
		return
	}
	for _, team := range []map[int32]*CombatFighter{e.Players, e.Enemies} {
		for _, pos := range combatPositions() {
			f := team[pos]
			if f == nil || f.IsDead || len(f.OathRippleIDs) == 0 {
				continue
			}
			f.OathSkillHasBuff = oathFighterHasBuff(f)
			f.OathSkillHasDebuff = oathFighterHasDebuff(f)
			f.OathSkillLowHP = oathFighterIsLowHP60(f)
			f.OathSkillStateInitialized = true
		}
	}
}

// oathOnBattleStartLocked 战斗开始（套装免疫/超猫护盾/开局被动落地后）初始化两类誓约条件态。
func (e *CombatEngine) oathOnBattleStartLocked() {
	e.oathRefreshTurnStartStatesLocked()
	e.oathRefreshPostSkillStatesLocked()
}

func oathIsBasicSkill(actor *CombatFighter, sk *CombatSkill) bool {
	if sk == nil || sk.IsPassive {
		return false
	}
	if sk.SkillPos == 1 {
		return true
	}
	return actor != nil && actor.Skills != nil && sk == actor.Skills[1]
}

func oathIsUltimateSkill(actor *CombatFighter, sk *CombatSkill) bool {
	if sk == nil || sk.IsPassive {
		return false
	}
	if sk.SkillPos == 3 {
		return true
	}
	return actor != nil && actor.Skills != nil && sk == actor.Skills[3]
}

func (e *CombatEngine) oathAttackKindLocked(isExtraAction bool) oathAttackKind {
	if e != nil && e.executingCounter {
		return oathAttackCounter
	}
	if e != nil && e.executingAssist {
		return oathAttackAssist
	}
	if isExtraAction {
		return oathAttackFollowup
	}
	return oathAttackNormal
}

// oathCritResPermyriad 返回誓约词条「格挡」(2401001xx) 提供的暴击抗性（万分比，10000 = 100%）。
func oathCritResPermyriad(f *CombatFighter) int32 {
	if f == nil || len(f.OathRippleIDs) == 0 {
		return 0
	}
	fm := config.GetFavorManager()
	if fm == nil {
		return 0
	}
	var total float64
	for _, tid := range f.OathRippleIDs {
		spec, ok := fm.ResolveOathRippleCombatSpec(tid)
		if !ok || spec.OathAdvance != "buff" || spec.BuffFamily != oathFamCritRes {
			continue
		}
		total += spec.Rate
	}
	return int32(math.Round(total * 10000.0))
}

// oathCritMitPermille 返回誓约词条「捍卫」(2401002xx) 提供的暴击伤害缓和（千分比，300 = -30% 暴伤）。
func oathCritMitPermille(f *CombatFighter) int32 {
	if f == nil || len(f.OathRippleIDs) == 0 {
		return 0
	}
	fm := config.GetFavorManager()
	if fm == nil {
		return 0
	}
	var total float64
	for _, tid := range f.OathRippleIDs {
		spec, ok := fm.ResolveOathRippleCombatSpec(tid)
		if !ok || spec.OathAdvance != "buff" || spec.BuffFamily != oathFamCritMit {
			continue
		}
		total += spec.Rate
	}
	return int32(math.Round(total * 1000.0))
}

// oathHitRatePermille 返回誓约词条「精准」(2401003xx) 提供的攻击命中率提升（千分比，200 = +20%）。
func oathHitRatePermille(f *CombatFighter) int32 {
	if f == nil || len(f.OathRippleIDs) == 0 {
		return 0
	}
	fm := config.GetFavorManager()
	if fm == nil {
		return 0
	}
	var total float64
	for _, tid := range f.OathRippleIDs {
		spec, ok := fm.ResolveOathRippleCombatSpec(tid)
		if !ok || spec.OathAdvance != "buff" || spec.BuffFamily != oathFamHitRate {
			continue
		}
		total += spec.Rate
	}
	return int32(math.Round(total * 1000.0))
}

// oathCounterPermyriad 返回誓约词条「增益反击/减益反击/背水一战」(2401019..21xx) 提供的反击率（万分比）。
func oathCounterPermyriad(f *CombatFighter) int32 {
	if f == nil || len(f.OathRippleIDs) == 0 {
		return 0
	}
	fm := config.GetFavorManager()
	if fm == nil {
		return 0
	}
	var total float64
	for _, tid := range f.OathRippleIDs {
		spec, ok := fm.ResolveOathRippleCombatSpec(tid)
		if !ok || spec.OathAdvance != "buff" {
			continue
		}
		switch spec.BuffFamily {
		case oathFamBuffCounter:
			if oathSkillHasBuff(f) {
				total += spec.Rate
			}
		case oathFamDebuffCounter:
			if oathSkillHasDebuff(f) {
				total += spec.Rate
			}
		case oathFamLowHPCounter:
			if oathSkillLowHP(f) {
				total += spec.Rate
			}
		}
	}
	return int32(math.Round(total * 10000.0))
}

// oathOffenseDamageMultiplier 计算攻击方所有生效的誓约增伤词条总倍率（>= 1.0）。
// 覆盖：e1atk/e2atk/e3atk、血战、酣战、顺势、破势、锐利、横扫、武装锐化、必杀精通、绝地反击、同心戮力、势如破竹。
func oathOffenseDamageMultiplier(actor, target *CombatFighter, sk *CombatSkill, isSingle, isGroup bool, kind oathAttackKind) float64 {
	if actor == nil || len(actor.OathRippleIDs) == 0 {
		return 1.0
	}
	fm := config.GetFavorManager()
	if fm == nil {
		return 1.0
	}
	var bonus float64
	for _, tid := range actor.OathRippleIDs {
		spec, ok := fm.ResolveOathRippleCombatSpec(tid)
		if !ok || spec.Rate <= 0 {
			continue
		}
		switch spec.OathAdvance {
		case "e1atk":
			if target != nil && target.Element == 1 {
				bonus += spec.Rate
			}
		case "e2atk":
			if target != nil && target.Element == 2 {
				bonus += spec.Rate
			}
		case "e3atk":
			if target != nil && target.Element == 3 {
				bonus += spec.Rate
			}
		case "buff":
			switch spec.BuffFamily {
			case oathFamLostHPDmg: // 血战：每损失 1% 生命值，伤害提高 X%
				if maxHP := actor.EffectiveMaxHP(); maxHP > 0 && actor.HP < maxHP {
					lostPct := float64(maxHP-actor.HP) / float64(maxHP) * 100.0
					if lostPct < 0 {
						lostPct = 0
					} else if lostPct > 100 {
						lostPct = 100
					}
					bonus += lostPct * spec.Rate
				}
			case oathFamCurHPDmg: // 酣战：每 1% 当前生命值，伤害提高 X%
				if maxHP := actor.EffectiveMaxHP(); maxHP > 0 && actor.HP > 0 {
					hpPct := float64(actor.HP) / float64(maxHP) * 100.0
					if hpPct < 0 {
						hpPct = 0
					} else if hpPct > 100 {
						hpPct = 100
					}
					bonus += hpPct * spec.Rate
				}
			case oathFamBuffDmgUp: // 顺势
				if oathTurnHasBuff(actor) {
					bonus += spec.Rate
				}
			case oathFamDebuffDmgUp: // 破势
				if oathTurnHasDebuff(actor) {
					bonus += spec.Rate
				}
			case oathFamSingleDmg: // 锐利
				if isSingle {
					bonus += spec.Rate
				}
			case oathFamGroupDmg: // 横扫
				if isGroup {
					bonus += spec.Rate
				}
			case oathFamBasicDmg: // 武装锐化
				if oathIsBasicSkill(actor, sk) {
					bonus += spec.Rate
				}
			case oathFamUltDmg: // 必杀精通
				if oathIsUltimateSkill(actor, sk) {
					bonus += spec.Rate
				}
			case oathFamCounterDmg: // 绝地反击
				if kind == oathAttackCounter {
					bonus += spec.Rate
				}
			case oathFamAssistDmg: // 同心戮力
				if kind == oathAttackAssist {
					bonus += spec.Rate
				}
			case oathFamFollowupDmg: // 势如破竹
				if kind == oathAttackFollowup {
					bonus += spec.Rate
				}
			}
		}
	}
	if bonus <= 0 {
		return 1.0
	}
	return 1.0 + bonus
}

// oathDefenseDamageMultiplier 计算受击方所有生效的誓约减伤词条总倍率（<= 1.0）。
// 覆盖：e1def/e2def/e3def、据守、坚守。
func oathDefenseDamageMultiplier(actor, target *CombatFighter, ignoreDR bool) float64 {
	if ignoreDR || target == nil || len(target.OathRippleIDs) == 0 {
		return 1.0
	}
	fm := config.GetFavorManager()
	if fm == nil {
		return 1.0
	}
	var reduce float64
	for _, tid := range target.OathRippleIDs {
		spec, ok := fm.ResolveOathRippleCombatSpec(tid)
		if !ok || spec.Rate <= 0 {
			continue
		}
		switch spec.OathAdvance {
		case "e1def":
			if actor != nil && actor.Element == 1 {
				reduce += spec.Rate
			}
		case "e2def":
			if actor != nil && actor.Element == 2 {
				reduce += spec.Rate
			}
		case "e3def":
			if actor != nil && actor.Element == 3 {
				reduce += spec.Rate
			}
		case "buff":
			switch spec.BuffFamily {
			case oathFamBuffDmgDown: // 据守
				if oathTurnHasBuff(target) {
					reduce += spec.Rate
				}
			case oathFamDebuffDmgDown: // 坚守
				if oathTurnHasDebuff(target) {
					reduce += spec.Rate
				}
			}
		}
	}
	if reduce <= 0 {
		return 1.0
	}
	if reduce >= 0.99 {
		return 0.01
	}
	return 1.0 - reduce
}

func oathCDReducePermille(f *CombatFighter, family int32) int32 {
	if f == nil || len(f.OathRippleIDs) == 0 {
		return 0
	}
	fm := config.GetFavorManager()
	if fm == nil {
		return 0
	}
	var total float64
	for _, tid := range f.OathRippleIDs {
		spec, ok := fm.ResolveOathRippleCombatSpec(tid)
		if !ok || spec.OathAdvance != "buff" || spec.BuffFamily != family {
			continue
		}
		total += spec.Rate
	}
	permille := int32(math.Round(total * 1000.0))
	if permille > 1000 {
		permille = 1000
	}
	return permille
}

func (e *CombatEngine) oathReduceAllSkillCDsLocked(f *CombatFighter, delta int32, res *SkillExecutionResult) bool {
	if e == nil || f == nil || f.IsDead || delta <= 0 {
		return false
	}
	var reducedSkills []*CombatSkill
	for _, slot := range sortedSkillSlots(f) {
		sk := f.Skills[slot]
		if sk == nil || sk.IsPassive || sk.CurrentCD <= 0 {
			continue
		}
		sk.CurrentCD -= delta
		if sk.CurrentCD < 0 {
			sk.CurrentCD = 0
		}
		reducedSkills = append(reducedSkills, sk)
	}
	if len(reducedSkills) == 0 {
		return false
	}
	f.SkillListPb = BuildSkillListPb(f, e.Players, e.Enemies)
	if res == nil {
		return true
	}
	for _, sk := range reducedSkills {
		entry := buildCdlistEntry(f, sk, e.Players, e.Enemies)
		if entry == nil {
			continue
		}
		updated := false
		for _, existing := range res.CooldownUpdates {
			if existing != nil && existing.GetSide() == entry.GetSide() &&
				existing.GetPos() == entry.GetPos() && existing.GetSkillovid() == entry.GetSkillovid() {
				existing.Cd = proto.Int32(entry.GetCd())
				updated = true
				break
			}
		}
		if !updated {
			res.CooldownUpdates = append(res.CooldownUpdates, entry)
		}
	}
	return true
}

// oathAfterCastLocked 施放后结算：
//  1. 攻击回旋（2401017xx）：进行攻击后每回合限 1 次判定，命中则自身所有冷却中技能 CD-1；
//  2. 任意目标使用技能后刷新全场「增益反击/减益反击/背水一战」条件态。
func (e *CombatEngine) oathAfterCastLocked(actor *CombatFighter, sk *CombatSkill, targets []*CombatFighter, healSkill, supportSkill bool, res *SkillExecutionResult) {
	if e == nil {
		return
	}
	isAttack := !healSkill && !supportSkill && sk != nil && !sk.IsPassive && len(targets) > 0
	if isAttack && actor != nil && !actor.IsDead {
		if permille := oathCDReducePermille(actor, oathFamAtkCDReduce); permille > 0 {
			rk := superCatRoundKey(e)
			if actor.OathAtkCDLastRound != rk {
				actor.OathAtkCDLastRound = rk
				if e.oathRollPermilleLocked(actor, permille, "oath:2401017:atk_cd") {
					e.oathReduceAllSkillCDsLocked(actor, 1, res)
				}
			}
		}
	}
	e.oathRefreshPostSkillStatesLocked()
}

// oathOnAttackedHitLocked 受击后结算：
// 受击回旋（2401018xx）：受到攻击后每回合限 1 次判定，命中则自身所有冷却中技能 CD-1。
func (e *CombatEngine) oathOnAttackedHitLocked(target, actor *CombatFighter, isAttack, dodged bool, res *SkillExecutionResult) {
	if e == nil || !isAttack || dodged || target == nil || target.IsDead || actor == nil || actor.Side == target.Side {
		return
	}
	if permille := oathCDReducePermille(target, oathFamHitCDReduce); permille > 0 {
		rk := superCatRoundKey(e)
		if target.OathHitCDLastRound != rk {
			target.OathHitCDLastRound = rk
			if e.oathRollPermilleLocked(target, permille, "oath:2401018:hit_cd") {
				e.oathReduceAllSkillCDsLocked(target, 1, res)
			}
		}
	}
}
