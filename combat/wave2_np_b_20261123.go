package combat

import (
	"sync"

	"server/config"
)

func init() {
	RegisterSkillFullModifierPartition("PART04", wave2NpBPart04Rules)
}

type wave2NpBEngineState struct {
	mu               sync.Mutex
	ownTurns15704103 map[SkillFWActorRef]int32
	last15704103Turn map[SkillFWActorRef]uint64
	onceMorph        map[SkillFWActorRef]bool
}

var wave2NpBEngineStates sync.Map // *CombatEngine -> *wave2NpBEngineState

func wave2NpBStateForEngine(e *CombatEngine) *wave2NpBEngineState {
	if v, ok := wave2NpBEngineStates.Load(e); ok {
		return v.(*wave2NpBEngineState)
	}
	st := &wave2NpBEngineState{
		ownTurns15704103: make(map[SkillFWActorRef]int32),
		last15704103Turn: make(map[SkillFWActorRef]uint64),
		onceMorph:        make(map[SkillFWActorRef]bool),
	}
	actual, _ := wave2NpBEngineStates.LoadOrStore(e, st)
	return actual.(*wave2NpBEngineState)
}

var wave2NpBPart04Rules = map[int32]SkillFullModifierRule{
	15704103: {
		PassiveDerived: func(e *CombatEngine, holder *CombatFighter, _ *CombatSkill) []AttrModifier {
			if e == nil || e.passivesDisabled || holder == nil || holder.IsDead {
				return nil
			}
			st := wave2NpBStateForEngine(e)
			ref := t35ActorRefForEngineLocked(e, holder)
			st.mu.Lock()
			turns := st.ownTurns15704103[ref]
			st.mu.Unlock()
			if turns < 15 {
				return nil
			}
			return []AttrModifier{{Enum: config.BuffAttrAtkVary, Value: 10000}}
		},
	},
	15900406: wave2NpBCageMorphRule(),
	15900413: wave2NpBCageMorphRule(),
	15910406: wave2NpB90FCageMorphRule(),
	15901804: {
		OnAttackedHit: func(e *CombatEngine, defender, attacker *CombatFighter, castSk, passiveSk *CombatSkill, _ int32, _ bool, _ bool, _ bool, res *SkillExecutionResult) {
			if e == nil || e.passivesDisabled || defender == nil || defender.IsDead || passiveSk == nil {
				return
			}
			if castSk == nil || castSk.IsPassive {
				return
			}
			maxHP := defender.EffectiveMaxHP()
			if maxHP <= 0 || int64(defender.HP)*2 >= int64(maxHP) {
				return
			}
			st := wave2NpBStateForEngine(e)
			ref := e.SkillFWLiveLocked().ActorLocked(defender)
			st.mu.Lock()
			if st.onceMorph[ref] {
				st.mu.Unlock()
				return
			}
			st.onceMorph[ref] = true
			st.mu.Unlock()

			e.ExecuteDispelLocked(defender, 2, 0)
			rawHeal := maxHP * 30 / 100
			if rawHeal < 1 {
				rawHeal = 1
			}
			skillFullHealFighterLocked(e, defender, defender, rawHeal, res)
			e.morphLocked(defender, passiveSk, nil)
			if len(defender.Buffs) > 0 {
				kept := defender.Buffs[:0]
				for _, b := range defender.Buffs {
					if b != nil && b.StateID == 150901806 {
						continue
					}
					kept = append(kept, b)
				}
				defender.Buffs = kept
			}

			var growSlot int32
			var growSk *CombatSkill
			for _, slot := range skillFullSortedSkillSlots(defender) {
				if s := defender.Skills[slot]; s != nil && s.OverviewID == 15901805 {
					growSlot = slot
					growSk = s
					break
				}
			}
			if growSk != nil {
				var tgt *CombatFighter
				if attacker != nil && !attacker.IsDead && attacker.HP > 0 && attacker.Side != defender.Side {
					tgt = attacker
				} else if foes := e.t47LivingFoesLocked(defender); len(foes) > 0 {
					tgt = foes[0]
				}
				if tgt != nil {
					e.t35RunExtraLocked(t35ExtraReq{
						actor:            defender.ID,
						actorRef:         t35ActorRefForEngineLocked(e, defender),
						actorRefRequired: true,
						slot:             growSlot,
						targetPos:        tgt.Position,
						key:              "wave2npb:15901804:grow|" + itoa32(defender.ID) + "|" + itoa32(tgt.ID) + "|" + itoa32(e.Round),
						stageparam:       4,
						skill:            growSk,
					})
				}
			}
		},
	},
}

func wave2NpBCageMorphRule() SkillFullModifierRule {
	return SkillFullModifierRule{
		OnAttackedHit: func(e *CombatEngine, defender, _ *CombatFighter, _ *CombatSkill, passiveSk *CombatSkill, _ int32, _ bool, _ bool, _ bool, res *SkillExecutionResult) {
			if e == nil || e.passivesDisabled || defender == nil || defender.IsDead || passiveSk == nil {
				return
			}
			maxHP := defender.EffectiveMaxHP()
			if maxHP <= 0 || int64(defender.HP)*2 >= int64(maxHP) {
				return
			}
			st := wave2NpBStateForEngine(e)
			ref := e.SkillFWLiveLocked().ActorLocked(defender)
			st.mu.Lock()
			if st.onceMorph[ref] {
				st.mu.Unlock()
				return
			}
			st.onceMorph[ref] = true
			st.mu.Unlock()

			e.ExecuteDispelLocked(defender, 2, 0)
			rawHeal := maxHP * 10 / 100
			if rawHeal < 1 {
				rawHeal = 1
			}
			skillFullHealFighterLocked(e, defender, defender, rawHeal, res)
			defender.Proceeding = 0.0
			for _, foe := range e.t47LivingFoesLocked(defender) {
				dmg, _ := e.singleHitDamageLocked(defender, foe, defender.EffectiveAtk(), 1.0)
				if dmg < 1 {
					dmg = 1
				}
				skillFullDealBonusDamageLocked(e, defender, foe, dmg, res)
			}
			e.morphLocked(defender, passiveSk, nil)
		},
	}
}

// wave2NpB90FCageMorphRule wires 15910406 (Tower 90F Boss Iron Cage 「癫狂」):
// when hit and HP < 50% (once per battle), cleanse all debuffs, remove the
// permanent Immortal passive state 150910404 (bsInfluence=5004), heal 30% EffectiveMaxHP
// (user-authorized calibration 2026-11-28, matching 15901804), and morph to
// Phase 2 skills (15910407 / 15910408 per Skillsum 11910406 stParam / evolSkill).
func wave2NpB90FCageMorphRule() SkillFullModifierRule {
	return SkillFullModifierRule{
		OnAttackedHit: func(e *CombatEngine, defender, _ *CombatFighter, _ *CombatSkill, passiveSk *CombatSkill, _ int32, _ bool, _ bool, _ bool, res *SkillExecutionResult) {
			if e == nil || e.passivesDisabled || defender == nil || defender.IsDead || passiveSk == nil {
				return
			}
			maxHP := defender.EffectiveMaxHP()
			if maxHP <= 0 || int64(defender.HP)*2 >= int64(maxHP) {
				return
			}
			st := wave2NpBStateForEngine(e)
			ref := e.SkillFWLiveLocked().ActorLocked(defender)
			st.mu.Lock()
			if st.onceMorph[ref] {
				st.mu.Unlock()
				return
			}
			st.onceMorph[ref] = true
			st.mu.Unlock()

			e.ExecuteDispelLocked(defender, 2, 0)
			if len(defender.Buffs) > 0 {
				kept := defender.Buffs[:0]
				for _, b := range defender.Buffs {
					if b != nil && b.StateID == 150910404 {
						continue
					}
					kept = append(kept, b)
				}
				defender.Buffs = kept
			}
			if len(passiveSk.Passives) > 0 {
				keptPassives := make([]int32, 0, len(passiveSk.Passives))
				for _, pid := range passiveSk.Passives {
					if pid == 150910404 {
						continue
					}
					keptPassives = append(keptPassives, pid)
				}
				passiveSk.Passives = keptPassives
			}
			// User-authorized calibration (2026-11-28): heal 30% EffectiveMaxHP on morph (matches 15901804).
			rawHeal := maxHP * 30 / 100
			if rawHeal < 1 {
				rawHeal = 1
			}
			skillFullHealFighterLocked(e, defender, defender, rawHeal, res)
			e.morphLocked(defender, passiveSk, nil)
		},
	}
}

// wave2NpBOnTurnEndLocked increments own-turn counter for 15704103 (deduped by roundStartTurnID),
// refreshes PassiveDerived so the +1000% ATK bonus activates at >=15 own turns, and dispatches
// calibrated turn-end hooks (115000007/15900304 dead-holder aura cleanup, 15600203, 15901005).
func (e *CombatEngine) wave2NpBOnTurnEndLocked(actor *CombatFighter) {
	if e == nil || e.passivesDisabled || actor == nil {
		return
	}
	e.calibOnActorTurnEndLocked(actor)
	if actor.IsDead || skillFullFighterHoldsSkillLocked(actor, 15704103) == nil {
		return
	}
	st := wave2NpBStateForEngine(e)
	ref := t35ActorRefForEngineLocked(e, actor)
	turnID := e.roundStartTurnID
	st.mu.Lock()
	if turnID > 0 && st.last15704103Turn[ref] == turnID {
		st.mu.Unlock()
		return
	}
	st.last15704103Turn[ref] = turnID
	st.ownTurns15704103[ref]++
	st.mu.Unlock()
	e.skillFullRefreshAllPassiveDerivedLocked()
}

// wave2NpBNarrowSpecsLocked gates 15901007 and 15901013 AtkUp vs AtkUpL specs by whether
// any living foe currently holds a gain buff.
func (e *CombatEngine) wave2NpBNarrowSpecsLocked(actor *CombatFighter, sk *CombatSkill, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if e == nil || actor == nil || sk == nil || len(specs) == 0 {
		return specs
	}
	if sk.OverviewID != 15901007 && sk.OverviewID != 15901013 {
		return specs
	}
	anyFoeHasBuff := false
	for _, foe := range e.t47LivingFoesLocked(actor) {
		if part01CountGainBuffs(foe) > 0 {
			anyFoeHasBuff = true
			break
		}
	}
	out := make([]ActiveBuffSpec, 0, len(specs))
	switch sk.OverviewID {
	case 15901007:
		for _, sp := range specs {
			if sp.ItemShowID == 50999001 {
				if !anyFoeHasBuff {
					sp.ItemShowID = 50999101
					sp.StateID = 40402106
				} else {
					sp.StateID = 40102124
				}
				sp.Duration = 2
				sp.Probability = 100
				sp.IsDebuff = false
				sp.HasMods = true
			}
			out = append(out, sp)
		}
	case 15901013:
		wantItem := int32(50999001)
		wantState := int32(40102124)
		if !anyFoeHasBuff {
			wantItem = 50999101
			wantState = 40402106
		}
		kept := false
		for _, sp := range specs {
			if sp.ItemShowID == 50999001 || sp.ItemShowID == 50999101 {
				if sp.ItemShowID == wantItem && !kept {
					sp.StateID = wantState
					sp.Duration = 2
					sp.Probability = 100
					sp.IsDebuff = false
					sp.HasMods = true
					out = append(out, sp)
					kept = true
				}
				continue
			}
			out = append(out, sp)
		}
	}
	return out
}

// wave2NpBIsAttackSummonSkill reports whether a skillType=6 summon skill must also run
// its normal attack damage, debuffs, and cooldown/gauge effects.
// #25（Batch 6A / B6-T1 A-2）：
//   - 15910405（塔 90 层铁笼 phase1 S2「嗜虐」）：「对全体敌方目标造成伤害，并击退行动条
//     25%。重新召唤自己的部下。」——此前被 specialDone 短路成纯召唤（0 伤害 0 击退）。
//   - 15902004（裙下笼舍-蔷薇姬 28860920 morph 后 S2「嗜虐」）：「清除自身全部减益状态，
//     对全体敌方目标造成伤害，并重新召唤自己的部下…为除自身外全部己方目标赋予防护罩，
//     持续 3 回合。」——此前同样短路成纯召唤（0 伤害）。
//     两者的召唤本体由各自 SkillAll after-state 规则补（skillall_batch_a_wave2_p2_20261125.go），
//     纯召唤技能（15901403/15901404、双子黑 11901810 等）不受本白名单影响，仍走
//     runSpecialSkillLocked 的既有短路。
func wave2NpBIsAttackSummonSkill(overviewID int32) bool {
	if overviewID == 15901807 || overviewID == 15910408 {
		return true
	}
	if overviewID == 15910405 || overviewID == 15902004 {
		return true
	}
	return (overviewID >= 15981631 && overviewID <= 15981642) ||
		(overviewID >= 15980231 && overviewID <= 15980235)
}

// wave2NpBPostAttackSummonLocked executes stParam summoning for 15980231..15980235 after
// their attack+dispel cast, using summonLocked so missing EnemyData rows are safely skipped.
func (e *CombatEngine) wave2NpBPostAttackSummonLocked(actor *CombatFighter, sk *CombatSkill) {
	if e == nil || actor == nil || actor.IsDead || sk == nil || sk.IsPassive || len(sk.SummonSpecs) == 0 {
		return
	}
	if sk.OverviewID < 15980231 || sk.OverviewID > 15980235 {
		return
	}
	e.summonLocked(actor, sk, nil)
}

// wave2NpBHasFrozenGauge reports whether f holds 115000006 (action gauge never moves).
func (e *CombatEngine) wave2NpBHasFrozenGauge(f *CombatFighter) bool {
	return e != nil && !e.passivesDisabled && f != nil && skillFullFighterHoldsSkillLocked(f, 115000006) != nil
}

// wave2NpBLethalMorphProtectLocked prevents lethal kill for unmorphed 15900406/15900413/15910406 holders
// so post-hit OnAttackedHit can execute their morph, cleanse, and Phase 2 transition.
func (e *CombatEngine) wave2NpBLethalMorphProtectLocked(f *CombatFighter) bool {
	if e == nil || e.passivesDisabled || f == nil || !f.IsDead || f.HP > 0 {
		return false
	}
	if skillFullFighterHoldsSkillLocked(f, 15900406, 15900413, 15910406) == nil {
		return false
	}
	st := wave2NpBStateForEngine(e)
	ref := e.SkillFWLiveLocked().ActorLocked(f)
	st.mu.Lock()
	morphed := st.onceMorph[ref]
	st.mu.Unlock()
	if morphed {
		return false
	}
	f.HP = 1
	f.IsDead = false
	return true
}
