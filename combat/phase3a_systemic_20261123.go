package combat

import (
	"server/config"
)

func init() {
	RegisterSkillFullModifierPartition("PART02", phase3aPart02ModifierRules)
	RegisterSkillFullModifierPartition("PART03", phase3aPart03ModifierRules)
	RegisterSkillFullModifierPartition("PART04", phase3aPart04ModifierRules)
	SkillAllRegisterPartition("phase3a_enemy_cata_20261128", phase3aEnemyCatASkillAllRules)
}

// phase3EnemyOverviewFallbackIDs lists the 50 verified non-player enemy skills
// whose bulk verified/complex/support-gauge rules were authored only under
// SkillFWSpaceSkillOverview. When an enemy fighter resolves SkillFWSpaceEnemy
// at Level 1 and finds no explicit SkillFWSpaceEnemy entry, the partition
// provider falls back to the exact Level 1 SkillFWSpaceSkillOverview entry.
var phase3EnemyOverviewFallbackIDs = map[int32]bool{
	// Slice 01 (17)
	15008385: true,
	15016672: true, 15016675: true, 15016682: true, 15016685: true,
	15016692: true, 15016695: true, 15016995: true,
	15017673: true, 15017674: true, 15017676: true,
	15017681: true, 15017685: true, 15017691: true, 15017695: true,
	// Slice 02 (14)
	15101504: true, 15101505: true, 15101598: true, 15101799: true,
	15105005: true, 15105098: true, 15105101: true, 15105103: true,
	15105198: true, 15105205: true, 15105799: true, 15105899: true,
	15107404: true, 15107406: true,
	// Slice 03 (6)
	15402193: true, 15402291: true, 15402391: true, 15402392: true,
	15402393: true, 15901801: true,
	// Slice 04 (13)
	15901802: true, 15901803: true, 15901806: true, 15901808: true,
	15981802: true, 15981805: true,
	15981831: true, 15981832: true, 15981833: true, 15981834: true,
	15981835: true, 15981836: true, 15981837: true,
}

// phase3EnemyElementImmunePassives lists the 25 verified non-player passive
// skills whose exact I18n states "不受克制关系影响" / "无视核心相克关系".
var phase3EnemyElementImmunePassives = map[int32]bool{
	15016667: true, 15016668: true, 15016669: true,
	15017684: true, 15017688: true, 15017689: true,
	15017694: true, 15017698: true, 15017699: true,
	15900717: true, 15900718: true,
	15901504: true, 15901507: true, 15901508: true,
	15901509: true, 15901510: true, 15901511: true,
	15903804: true, 15903907: true, 15903908: true,
	15903909: true, 15903910: true, 15904004: true,
	15905004: true, 115000009: true,
}

// enemyPassiveIgnoresElementCounter reports whether fighter f holds an active
// verified enemy passive that ignores elemental advantage/disadvantage.
func enemyPassiveIgnoresElementCounter(f *CombatFighter) bool {
	if f == nil || f.IsDead {
		return false
	}
	for _, sk := range f.Skills {
		if sk != nil && sk.SkillLevel > 0 && phase3EnemyElementImmunePassives[sk.OverviewID] {
			return true
		}
	}
	return false
}

func phase3PickHighestAtk(pool []*CombatFighter) *CombatFighter {
	var best *CombatFighter
	for _, f := range pool {
		if f == nil || f.IsDead {
			continue
		}
		if best == nil || f.EffectiveAtk() > best.EffectiveAtk() ||
			(f.EffectiveAtk() == best.EffectiveAtk() && f.Position < best.Position) {
			best = f
		}
	}
	return best
}

func phase3OtherLivingAllies(e *CombatEngine, actor *CombatFighter) []*CombatFighter {
	return e.livingAlliesOrderedLocked(actor, true)
}

func phase3PickBossAlly(e *CombatEngine, actor *CombatFighter) *CombatFighter {
	others := phase3OtherLivingAllies(e, actor)
	var best *CombatFighter
	for _, f := range others {
		if f.IsBoss {
			if best == nil || !best.IsBoss || f.EffectiveMaxHP() > best.EffectiveMaxHP() {
				best = f
			}
			continue
		}
		if best == nil || (!best.IsBoss && f.EffectiveMaxHP() > best.EffectiveMaxHP()) {
			best = f
		}
	}
	if best != nil {
		return best
	}
	return actor
}

func phase3PickRandomN(e *CombatEngine, pool []*CombatFighter, n int, tag string) []*CombatFighter {
	live := make([]*CombatFighter, 0, len(pool))
	for _, f := range pool {
		if f != nil && !f.IsDead {
			live = append(live, f)
		}
	}
	if len(live) == 0 || n <= 0 {
		return nil
	}
	if len(live) <= n {
		return live
	}
	out := make([]*CombatFighter, 0, n)
	rem := append([]*CombatFighter(nil), live...)
	var h uint64 = 14695981039346656037
	if e != nil {
		h ^= uint64(e.BattleID)*1099511628211 ^ uint64(e.Round)*131 ^ uint64(e.buffApplySeq)*17
	}
	for i := 0; i < len(tag); i++ {
		h ^= uint64(tag[i])
		h *= 1099511628211
	}
	for len(out) < n && len(rem) > 0 {
		idx := 0
		if len(rem) > 1 {
			h ^= h >> 13
			h *= 1099511628211
			idx = int(h % uint64(len(rem)))
		}
		out = append(out, rem[idx])
		rem = append(rem[:idx], rem[idx+1:]...)
	}
	return out
}

// phase3EnemyBuffRecipientsLocked overrides active_buffs.go default BoxType=1/2
// routing for verified enemy skills whose I18n specifies a different ally scope.
func phase3EnemyBuffRecipientsLocked(e *CombatEngine, actor *CombatFighter, sk *CombatSkill, sp ActiveBuffSpec, liveTargets []*CombatFighter) ([]*CombatFighter, bool) {
	if e == nil || actor == nil || sk == nil {
		return nil, false
	}
	switch sk.OverviewID {
	// BoxType=2 self-only buffs (avoid broadcasting to all allies).
	case 15000682, 15004782, 15004785,
		15102903, 15102906, 15102910, 15102915, 15102999,
		15108703, 15108706, 15108799, 15108803:
		return []*CombatFighter{actor}, true
	case 15103107:
		if sp.ItemShowID == 50999001 {
			return []*CombatFighter{actor}, true
		}
		return t16AllLivingAllies(e, actor), true

	// BoxType=2 other-allies buffs (exclude self).
	case 15104703, 15901402,
		15901412, 15901415, 15901417, 15901421, 15901424, 15901425:
		return phase3OtherLivingAllies(e, actor), true

	// BoxType=2 highest-ATK ally buffs.
	case 15103208, 15106102:
		if best := phase3PickHighestAtk(t16AllLivingAllies(e, actor)); best != nil {
			return []*CombatFighter{best}, true
		}
		return []*CombatFighter{actor}, true

	// BoxType=1 random living ally buff (Iberis enemy variants).
	case 15008081, 15008084:
		if sp.ItemShowID == 50080110 || sp.StateID == HeroBatch01IberisS1Buff {
			picked := phase3PickRandomN(e, t16AllLivingAllies(e, actor), 1, "p3a:808x")
			if len(picked) > 0 {
				return picked, true
			}
			return []*CombatFighter{actor}, true
		}

	// BoxType=1 boss ally buff (15100805 Harpist, 15101406 Iron Cage).
	case 15100805, 15101406:
		if boss := phase3PickBossAlly(e, actor); boss != nil {
			return []*CombatFighter{boss}, true
		}
		return []*CombatFighter{actor}, true

	// BoxType=1 random living ally buff (15100206 AtkUp 1t, 15107099 DefUp 1t).
	case 15100206, 15107099:
		picked := phase3PickRandomN(e, t16AllLivingAllies(e, actor), 1, "p3a:"+itoa32(sk.OverviewID))
		if len(picked) > 0 {
			return picked, true
		}
		return []*CombatFighter{actor}, true

	// BoxType=1 all living allies buff.
	case 15102505, 15103006, 15904501,
		15980221, 15980222, 15980223,
		15981622, 15981623, 15981624,
		15981831, 15981832, 15981833, 15981834, 15981835, 15981836, 15981837:
		return t16AllLivingAllies(e, actor), true

	// BoxType=1 all living allies AtkUp (50999001) + self-only DefUp (50999002).
	case 15981625, 15981626, 15981627:
		if sp.ItemShowID == 50999001 {
			return t16AllLivingAllies(e, actor), true
		}
		if sp.ItemShowID == 50999002 {
			return []*CombatFighter{actor}, true
		}

	// BoxType=1 electric-gated all living allies buff.
	case 15103205:
		hasElectric := false
		for _, t := range liveTargets {
			if t == nil {
				continue
			}
			for _, b := range t.Buffs {
				if b != nil && b.Duration > 0 && (part04StateHasInfluence(b.StateID, 10002) || part04StateItemShow(b.StateID) == 50999802) {
					hasElectric = true
					break
				}
			}
			if hasElectric {
				break
			}
		}
		if !hasElectric {
			return nil, true
		}
		return t16AllLivingAllies(e, actor), true

	// BoxType=1 other-ally Frenzy (50999902) / highest-ATK other-ally CritUp (50999003).
	case 15107403, 15107503:
		others := phase3OtherLivingAllies(e, actor)
		return phase3PickRandomN(e, others, 1, "p3a:7403"), true
	case 15107405, 15107505:
		others := phase3OtherLivingAllies(e, actor)
		if sp.ItemShowID == 50999003 {
			if best := phase3PickHighestAtk(others); best != nil {
				return []*CombatFighter{best}, true
			}
			return nil, true
		}
		return phase3PickRandomN(e, others, 1, "p3a:7405"), true

	// BoxType=2 random 1 other living ally buff (exclude self).
	case 15109402, 15109502, 15109602:
		others := phase3OtherLivingAllies(e, actor)
		return phase3PickRandomN(e, others, 1, "p3a:"+itoa32(sk.OverviewID)), true

	// 15103411 is a battle-start-only leader buff handled by battle_start_t311.go;
	// suppress active-cast team-wide buff broadcast if ever invoked during combat.
	case 15103411:
		return nil, true
	}
	return nil, false
}

// phase3EnemyDebuffRecipientsLocked narrows active_buffs.go debuff targets for
// verified enemy skills whose I18n specifies random N or highest-ATK 1 target.
func phase3EnemyDebuffRecipientsLocked(e *CombatEngine, actor *CombatFighter, sk *CombatSkill, sp ActiveBuffSpec, liveTargets []*CombatFighter) ([]*CombatFighter, bool) {
	if e == nil || actor == nil || sk == nil {
		return nil, false
	}
	switch sk.OverviewID {
	// Random 1 target from hit targets.
	case 15200292, 15600101, 15901411, 15901420:
		return phase3PickRandomN(e, liveTargets, 1, "p3a:debuff1:"+itoa32(sk.OverviewID)), true
	case 15900202:
		if sp.ItemShowID == 50999604 {
			return phase3PickRandomN(e, liveTargets, 1, "p3a:debuff1:15900202"), true
		}

	// Random 2 living enemies (15900197 single-target attack + random 2 foes Downtime).
	case 15900197:
		return phase3PickRandomN(e, e.t47LivingFoesLocked(actor), 2, "p3a:debuff2:15900197"), true
	case 15111002, 15901414, 15901423:
		return phase3PickRandomN(e, liveTargets, 2, "p3a:debuff2:"+itoa32(sk.OverviewID)), true

	// Separate random 1 living target each for AtkDown (50999201) and HitRateDown (50999214).
	case 15910206:
		if sp.ItemShowID == 50999201 || sp.ItemShowID == 50999214 {
			return phase3PickRandomN(e, liveTargets, 1, "p3a:debuff1:15910206:"+itoa32(sp.ItemShowID)), true
		}

	// Highest-ATK 1 target (specific debuff only).
	case 15900303, 15900324:
		if sp.ItemShowID == 50999607 {
			if best := phase3PickHighestAtk(liveTargets); best != nil {
				return []*CombatFighter{best}, true
			}
			return nil, true
		}
	case 15900914, 15900918, 15900922:
		if sp.ItemShowID == 50999602 {
			if best := phase3PickHighestAtk(liveTargets); best != nil {
				return []*CombatFighter{best}, true
			}
			return nil, true
		}
	}
	return nil, false
}

func part04StateHasInfluence(stateID, want int32) bool {
	mgr := config.GetConfigManager()
	if mgr == nil || stateID <= 0 {
		return false
	}
	st, ok := mgr.GetBuffState(stateID)
	return ok && st != nil && st.Influence == want
}

func part04StateItemShow(stateID int32) int32 {
	mgr := config.GetConfigManager()
	if mgr == nil || stateID <= 0 {
		return 0
	}
	st, ok := mgr.GetBuffState(stateID)
	if !ok || st == nil {
		return 0
	}
	return st.ItemShow
}

func phase3FighterHasHitRateDown(f *CombatFighter) bool {
	if f == nil || f.IsDead {
		return false
	}
	for _, b := range f.Buffs {
		if b != nil && b.Duration > 0 && (part04StateHasInfluence(b.StateID, 114) || part04StateItemShow(b.StateID) == 50999214) {
			return true
		}
	}
	return false
}

func phase3a1699xRule(atkVary int32, pushOnHit bool) SkillFullModifierRule {
	r := SkillFullModifierRule{
		PassiveDerived: func(_ *CombatEngine, holder *CombatFighter, _ *CombatSkill) []AttrModifier {
			if holder == nil || holder.IsDead || !phase3FighterHasHitRateDown(holder) {
				return nil
			}
			return []AttrModifier{
				{Enum: config.BuffAttrAtkVary, Value: atkVary},
				{Enum: config.BuffAttrHitRate, Value: -500},
			}
		},
	}
	if pushOnHit {
		r.OnAttackedHit = func(e *CombatEngine, defender, _ *CombatFighter, _, _ *CombatSkill, _ int32, _, _, _ bool, _ *SkillExecutionResult) {
			if e == nil || e.passivesDisabled || defender == nil || defender.IsDead {
				return
			}
			e.addProceedingLocked(defender, 0.05)
		}
	}
	return r
}

var phase3aPart02ModifierRules = map[int32]SkillFullModifierRule{
	// 15009383（阿卡西亚敌方 S3）：有 75% 概率对全体受击敌方目标造成〈命中率下降〉状态，持续 2 回合（可抵抗）。
	// Desc2 仅挂有〈防御力上升〉与〈无敌〉，缺少 7000308 HitDown；补在 PART02 PostHit 通道避免与 part04 冲突。
	15009383: {
		PostHit: func(e *CombatEngine, actor, target *CombatFighter, _ *CombatSkill, _ int32, _ bool, res *SkillExecutionResult) {
			if e == nil || actor == nil || target == nil || target.IsDead || target.Side == actor.Side {
				return
			}
			if part01TargetDeflectedInRes(res, target) {
				return
			}
			if res != nil {
				for _, hit := range res.TargetHits {
					if hit.Side == target.Side && hit.PosIndex == target.Position && hit.IsDodged() {
						return
					}
				}
			}
			part04ApplyDebuffWithResist(e, actor, target, 50000065, 2, 75, false, "phase3a:15009383:hitdown")
		},
	},
}

var phase3aPart03ModifierRules = map[int32]SkillFullModifierRule{
	// A8: 15016997..15016999 AccDown (+30/30/50% ATK, -50% HitRate) + 15016998/99 +5% on-hit push.
	15016997: phase3a1699xRule(300, false),
	15016998: phase3a1699xRule(300, true),
	15016999: phase3a1699xRule(500, true),
}

var phase3aPart04ModifierRules = map[int32]SkillFullModifierRule{
	// A8: 15107009..11 catball boss AOE DR (mirrors 15107109..11).
	15107009: enemyCatball15107109IncomingDRRule(20),
	15107010: enemyCatball15107109IncomingDRRule(20),
	15107011: enemyCatball15107109IncomingDRRule(40),

	// P0: 15901602 (无人生还) AoE Unbuffable 2t + -15% AoE enemy gauge knockback.
	15901602: {
		PostCastPreSnapshot: func(e *CombatEngine, actor *CombatFighter, _ *CombatSkill, targets []*CombatFighter, _ int, _ bool, _ *SkillExecutionResult) {
			if e == nil || actor == nil || actor.IsDead {
				return
			}
			for _, t := range targets {
				if t == nil || t.IsDead || t.Side == actor.Side {
					continue
				}
				part04ApplyDebuffWithResist(e, actor, t, 50000271, 2, 100, false, "p3a:15901602:unbuff")
				e.addProceedingLocked(t, -0.15)
			}
		},
	},
}

func phase3aEnemyCatASkillAllRules(key SkillFWSkillKey, _ CombatSkill) (SkillAllRule, bool) {
	if key.Space != SkillFWSpaceEnemy || key.Level != 1 {
		return SkillAllRule{}, false
	}
	switch key.ID {
	case 15003281:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:     skillsFullExactSource(15003281, 1, "有 50% 的概率使己方单位进行援护攻击"),
			Phase:      "after-action",
			Audience:   "primary",
			Condition:  SkillAllCondition{Subject: "self", Kind: "normal-action"},
			Chance:     500,
			Action:     SkillFWOpAllyAssist,
			AssistMode: "random",
		}}}, true
	case 15980203:
		return SkillAllRule{Effects: []SkillAllEffect{{
			Source:    skillsFullExactSource(15980203, 1, "解除目标存在的全部增益状态"),
			Phase:     "after-hit",
			Audience:  "enemies",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000,
			Action:    SkillFWOpDispel,
			Count:     -1,
		}}}, true
	}
	return SkillAllRule{}, false
}
