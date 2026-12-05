package combat

type enemyCatball15107109Spec struct {
	GroupDamageReductionPct  int32
	CleanseThreshold         int
	CleanseCount             int
	EnemyGaugeGainMultiplier float32
	SelfGaugeLossMultiplier  float32
}

var enemyCatball15107109Specs = map[int32]enemyCatball15107109Spec{
	15107009: {
		GroupDamageReductionPct:  20,
		CleanseThreshold:         6,
		CleanseCount:             2,
		EnemyGaugeGainMultiplier: 0.50,
		SelfGaugeLossMultiplier:  0.50,
	},
	15107010: {
		GroupDamageReductionPct:  20,
		CleanseThreshold:         4,
		CleanseCount:             2,
		EnemyGaugeGainMultiplier: 0.50,
		SelfGaugeLossMultiplier:  0.50,
	},
	15107011: {
		GroupDamageReductionPct:  40,
		CleanseThreshold:         4,
		CleanseCount:             2,
		EnemyGaugeGainMultiplier: 0,
		SelfGaugeLossMultiplier:  0.50,
	},
	15107109: {
		GroupDamageReductionPct:  20,
		CleanseThreshold:         6,
		CleanseCount:             2,
		EnemyGaugeGainMultiplier: 0.50,
		SelfGaugeLossMultiplier:  0.50,
	},
	15107110: {
		GroupDamageReductionPct:  20,
		CleanseThreshold:         4,
		CleanseCount:             2,
		EnemyGaugeGainMultiplier: 0.50,
		SelfGaugeLossMultiplier:  0.50,
	},
	15107111: {
		GroupDamageReductionPct:  40,
		CleanseThreshold:         4,
		CleanseCount:             2,
		EnemyGaugeGainMultiplier: 0,
		SelfGaugeLossMultiplier:  0.50,
	},
}

func enemyCatball15107109GaugeMultipliers(holder *CombatFighter) (enemyGain, selfLoss float32) {
	enemyGain, selfLoss = 1, 1
	if holder == nil {
		return enemyGain, selfLoss
	}
	for _, skill := range holder.Skills {
		if skill == nil || skill.SkillLevel <= 0 {
			continue
		}
		spec, ok := enemyCatball15107109Specs[skill.OverviewID]
		if !ok {
			continue
		}
		if spec.EnemyGaugeGainMultiplier < enemyGain {
			enemyGain = spec.EnemyGaugeGainMultiplier
		}
		if spec.SelfGaugeLossMultiplier < selfLoss {
			selfLoss = spec.SelfGaugeLossMultiplier
		}
	}
	return enemyGain, selfLoss
}

func (e *CombatEngine) enemyCatball15107109AdjustActionBarLocked(actor *CombatFighter, amount float32) float32 {
	if e == nil || actor == nil || amount == 0 || e.passivesDisabled {
		return amount
	}
	if amount < 0 {
		_, selfLoss := enemyCatball15107109GaugeMultipliers(actor)
		return amount * selfLoss
	}
	current := e.CurrentActor
	if current == nil || current.IsDead || current == actor || current.Side == actor.Side {
		return amount
	}
	enemyGain, _ := enemyCatball15107109GaugeMultipliers(current)
	return amount * enemyGain
}

func enemyCatball15107109IncomingDRRule(groupDamageReductionPct int32) SkillFullModifierRule {
	return SkillFullModifierRule{
		IncomingDR: func(_ *CombatEngine, _, _ *CombatFighter, _ *CombatSkill, _ *CombatSkill, dmg int32, isGroup bool, ignoreDR bool) int32 {
			if ignoreDR || !isGroup || dmg <= 0 {
				return dmg
			}
			return part04ScaleDR(dmg, groupDamageReductionPct)
		},
	}
}
