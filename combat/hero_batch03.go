package combat

import (
	"regexp"
	"strconv"

	"server/config"
	"server/skilltext"
)

// 当前JSON明确给出的胡桃伤害上限、神乐随机净化/破魔推条，与I18n的版本差异见组03报告。
const (
	b03HutaoS3 int32 = 15007403

	b03MichelleS1 int32 = 15004701
	b03MichelleS2 int32 = 15004702
	b03MichelleS3 int32 = 15004703

	// t40：〈攻击力上升〉的标准载体与持续。载体取原表 ItemshowData 50999001（「攻击力上升50%」）
	// 家族的等价行 50001310（与 t225 既有标准 consumer 同一 carrier）；原版确切 stateID 在配表里
	// 没有指针，取舍依据见 b03MichelleAfterSkillLocked 的注释。
	b03MichelleAtkUp      int32 = 50001310
	b03MichelleAtkUpTurns int32 = 2

	b03KaguraS1 int32 = 15008101
	b03KaguraS2 int32 = 15008102

	b03FeidiS1   int32 = 15000801
	b03FeidiS1Aw int32 = 15000804
	b03FeidiS2   int32 = 15000802
	b03FeidiS3   int32 = 15000803
)

// 15007402（胡桃 S2「豪情」）已重做为〈不屈〉（见 t114），不再有旧 JSON 残留的单次伤害上限。
func (e *CombatEngine) b03HutaoCapLocked(_ *CombatFighter, dmg int32) (int32, bool) {
	return dmg, false
}

// b03HutaoS3PreCastDispelLocked 胡桃 15007403「使用该技能前，解除目标 2 个增益状态」。
//
// 原文把时点写死在**施放前**，所以必须在伤害结算之前解除；放在 t67/t199 的伤害后派发
// 会出两个实测错误：目标被本次伤害打死则状态随死亡清空、驱散永远看不到效果；目标存活
// 时「解除」也变成先挨打再解除，与原文顺序相反。
//
// 数量按 t248 句级解析（该原文只有唯一子句 {TargetType:1, Count:2, Probability:100}），
// 解析不到就什么都不做（不近填、不猜）。
func (e *CombatEngine) b03HutaoS3PreCastDispelLocked(actor *CombatFighter, sk *CombatSkill, targets []*CombatFighter) {
	if e == nil || actor == nil || sk == nil || sk.OverviewID != b03HutaoS3 {
		return
	}
	cs := t248DispelClausesForSkill(sk.OverviewID, sk.SkillLevel)
	if len(cs) != 1 || cs[0].TargetType != 1 || cs[0].Count <= 0 {
		return
	}
	for _, t := range targets {
		if t == nil || t.IsDead {
			continue
		}
		e.ExecuteDispelLocked(t, 1, cs[0].Count)
	}
}

func b03HasBurn(f *CombatFighter) bool {
	if f == nil {
		return false
	}
	for _, b := range f.Buffs {
		if b != nil && b.Duration > 0 {
			if st, ok := config.GetConfigManager().GetBuffState(b.StateID); ok && st.Influence == 10003 {
				return true
			}
		}
	}
	return false
}

func b03IsMichelleS3(ovID int32) bool {
	switch ovID {
	case b03MichelleS3, 15004704, 15004711, 15004712, 15004713, 15004714:
		return true
	}
	return false
}

func b03MichelleUltSkill(actor *CombatFighter) *CombatSkill {
	if actor == nil {
		return nil
	}
	for _, sk := range actor.Skills {
		if sk != nil && b03IsMichelleS3(sk.OverviewID) {
			return sk
		}
	}
	return nil
}

// 返回常规行动归零后才应结算的推进量。S1只检查本次真正命中的目标。
func (e *CombatEngine) b03MichelleAfterSkillLocked(actor *CombatFighter, sk *CombatSkill, targets []*CombatFighter, res *SkillExecutionResult) float32 {
	if sk.OverviewID == b03MichelleS1 {
		burned := false
		for _, target := range targets {
			burned = burned || b03HasBurn(target)
		}
		if burned {
			if ult := b03MichelleUltSkill(actor); ult != nil {
				ult.CurrentCD -= 2
				if ult.CurrentCD < 0 {
					ult.CurrentCD = 0
				}
				e.appendCastCooldownLocked(res, actor, ult)
			}
		}
	}
	if !b03IsMichelleS3(sk.OverviewID) || e.passivesDisabled {
		return 0
	}
	passive := t12SkillByOverview(actor, b03MichelleS2)
	if passive == nil {
		return 0
	}
	burned := false
	for _, target := range TargetPoolForBoxType(1, actor.Side, e.Players, e.Enemies) {
		burned = burned || b03HasBurn(target)
	}
	if !burned {
		return 0
	}
	// 〈攻击力上升〉的落子（t40）。原句只写效果、配表没有指针，故按原表标准语义落地：
	//   · 15004702 全等级 lv*Desc2=null ⇒ ActiveItems 为空 ⇒ ActiveBuffSpecsForSkill 恒返回
	//     nil（config/skill.go:73/917、combat/active_buffs.go:566-578）。这说明「配表无载体」，
	//     不是「原文没有这个效果」；此前的 spec 循环因此恒空转，效果从未发生。
	//   · 标准语义：ItemshowData 50999001 描述为「攻击力上升50%」，数值由
	//     config.BuffModifiersForState（buff_modifier.go:331-346）从 buffItemShow→itemshow 文案
	//     解析（名词「攻击力」PerMille=10 ⇒ +500‰），**只依赖 buffItemShow，与 stateID 无关**；
	//     因此取该家族（buffItemShow=50999001）的等价行 50001310，与 t225 既有标准 consumer
	//     （event_round_t225.go:114「攻击力上升…量级走 Itemshow 50% 口径」）同 carrier。
	//   · 收件人=全体己方（原文「全体己方目标」；t16AllLivingAllies 含施法者自身）；持续 2 回合
	//     为 L1/L5 原文直给；本句**无概率**（升级文案只加行动条）⇒ 不做任何 roll。
	// 未证保留：原版确切 stateID 与「与同名其它来源合并/刷新」的身份（配表无指针、无叠加列），
	// 50001310 只是内部已证等价载体，不代表原版指针。
	for _, ally := range t16AllLivingAllies(e, actor) {
		spec := BuffSpecFromConfig(b03MichelleAtkUp, b03MichelleAtkUpTurns)
		spec.SourceSide, spec.SourcePos = actor.Side, actor.Position
		spec.Label = "b03:michelle:follow"
		e.applyBuffLocked(ally.Side, ally.Position, spec)
	}
	// 行动条份额由 t125（named_active_t125.go）按同一句原文的 GaugePct 统一结算（L1-L5 =
	// 20/22/25/30/35），本处**不得**再返回一次：旧实现在此返回同值，实测一次「全弹发射」
	// 推进两次（0.1→0.4，多算 20 个百分点）。
	return 0
}

func b03HasHamag(f *CombatFighter) bool {
	for _, b := range f.Buffs {
		if b != nil && b.Duration > 0 && b.StateID == 50081310 {
			return true
		}
	}
	return false
}

var reB03KaguraS1BaseHeal = regexp.MustCompile(`恢复\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*受治疗目标最大生命值的血量`)

// b03KaguraS1CleanseLocked 15008101（神乐 S1「刀舞」）现行 I18n 无旧 JSON 随机净化，
// 为「对单体敌方目标造成伤害，为生命比例最低的我方目标恢复 7%..9.1% 受治疗目标最大生命值的血量」
// （破魔额外恢复由 skills_bulk_part02_complex.go:7830 在 after-action 独立再次判断最低血友方执行）。
func (e *CombatEngine) b03KaguraS1CleanseLocked(actor *CombatFighter) {
	if e == nil || actor == nil || actor.IsDead {
		return
	}
	sk := t12SkillByOverview(actor, b03KaguraS1)
	if sk == nil || sk.SkillLevel <= 0 {
		return
	}
	raw, ok := skilltext.DescFor(b03KaguraS1, sk.SkillLevel)
	if !ok || raw == "" {
		return
	}
	m := reB03KaguraS1BaseHeal.FindStringSubmatch(skilltext.StripMarkup(raw))
	if len(m) < 2 {
		return
	}
	pct, err := strconv.ParseFloat(m[1], 64)
	if err != nil || pct <= 0 || pct > 100 {
		return
	}
	var lowest *CombatFighter
	bestRatio := 2.0
	for _, ally := range t16AllLivingAllies(e, actor) {
		if ally == nil || ally.IsDead {
			continue
		}
		maxHP := ally.EffectiveMaxHP()
		if maxHP <= 0 {
			continue
		}
		ratio := float64(ally.HP) / float64(maxHP)
		if lowest == nil || ratio < bestRatio {
			lowest = ally
			bestRatio = ratio
		}
	}
	if lowest == nil {
		return
	}
	rawHeal := int32(float64(lowest.EffectiveMaxHP()) * pct / 100.0)
	if rawHeal <= 0 {
		return
	}
	skillFullHealFighterLocked(e, actor, lowest, rawHeal, nil)
}

func b03FeidiS1Base(level int32) float64 {
	switch level {
	case 1:
		return 1.007
	case 2:
		return 1.057
	case 3:
		return 1.108
	case 4:
		return 1.158
	case 5:
		return 1.259
	case 6:
		return 1.410
	default:
		return 0
	}
}

func b03FeidiS2Base(level int32) float64 {
	switch level {
	case 1:
		return 0.689
	case 2, 3, 4, 5:
		return 0.758
	case 6:
		return 0.896
	default:
		return 0
	}
}

func b03FeidiS3Base(level int32) float64 {
	switch level {
	case 1:
		return 1.166
	case 2:
		return 1.224
	case 3, 4:
		return 1.283
	case 5:
		return 1.399
	case 6:
		return 1.574
	default:
		return 0
	}
}

func b03FeidiS1Mult(level, rawSpeed int32, shield bool) float64 {
	mul := b03FeidiS1Base(level) * (1 + float64(rawSpeed)/t61SpdUnit*0.00075)
	if shield {
		mul *= 1.35
	}
	return mul
}
func b03FeidiS2Mult(level, rawSpeed int32) float64 {
	return b03FeidiS2Base(level) * (1 + float64(rawSpeed)/t61SpdUnit*0.0005)
}
func b03FeidiS3Mult(level, rawSpeed int32) float64 {
	return b03FeidiS3Base(level) * (1 + float64(rawSpeed)/t61SpdUnit*0.001)
}

func b03FeidiTargetPower(actor, target *CombatFighter, sk *CombatSkill) (float64, float64, bool) {
	if actor == nil || sk == nil {
		return 0, 0, false
	}
	var mul float64
	switch sk.OverviewID {
	case b03FeidiS1:
		mul = b03FeidiS1Mult(sk.SkillLevel, actor.EffectiveSpd(), b03FeidiHasShield(target))
	case b03FeidiS1Aw:
		// 15000804 的 1.35x 护盾增伤已由 skills_full_mod_part01.go CastDamageAmp 结算，
		// 此处仅算自身基础倍率与速度缩放（每点速度 +0.075%），避免护盾增伤双乘；
		// 本返回直接替换 tBasePower/tTargetMul，也不与 stat_scale.go 双算。
		mul = b03FeidiS1Mult(sk.SkillLevel, actor.EffectiveSpd(), false)
	case b03FeidiS2:
		mul = b03FeidiS2Mult(sk.SkillLevel, actor.EffectiveSpd())
	case b03FeidiS3:
		mul = b03FeidiS3Mult(sk.SkillLevel, actor.EffectiveSpd())
	default:
		return 0, 0, false
	}
	return float64(actor.EffectiveAtk()), mul, true
}

func b03FeidiHasShield(f *CombatFighter) bool {
	if f == nil {
		return false
	}
	if f.Shield > 0 {
		return true
	}
	for _, b := range f.Buffs {
		if b != nil && b.Duration > 0 && isShieldBuffState(b.StateID) {
			return true
		}
	}
	return false
}

func b03FeidiS3PiercePct(shielded bool) float64 {
	if shielded {
		return 1
	}
	return 0.5
}
func (e *CombatEngine) b03FeidiS3StripLocked(target *CombatFighter) {
	e.t67RemoveShieldsLocked(map[int32]*CombatFighter{target.Position: target})
}
