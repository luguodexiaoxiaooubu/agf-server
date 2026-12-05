package combat

// All writes require the engine lock. Retained ledger slices are copied rather
// than filtered in place, so saved views and other fighters cannot be shuffled.
func supportRogueVariantSetLocked(f *CombatFighter, key SkillAllDerivedKey, mods []AttrModifier) int {
	if f == nil || key.Tag == "" || len(mods) == 0 {
		return 0
	}
	kept := make([]SkillAllDerivedAttr, 0, len(f.SkillAllDerived)+1)
	for _, d := range f.SkillAllDerived {
		if d.Key != key {
			kept = append(kept, d)
		}
	}
	owned := append([]AttrModifier(nil), mods...)
	f.SkillAllDerived = append(kept, SkillAllDerivedAttr{Key: key, Mods: owned})
	return 1
}

func supportRogueVariantDropLocked(f *CombatFighter, key SkillAllDerivedKey) int {
	if f == nil || key.Tag == "" || len(f.SkillAllDerived) == 0 {
		return 0
	}
	kept := make([]SkillAllDerivedAttr, 0, len(f.SkillAllDerived))
	removed := 0
	for _, d := range f.SkillAllDerived {
		if d.Key == key {
			removed++
		} else {
			kept = append(kept, d)
		}
	}
	if removed > 0 {
		f.SkillAllDerived = kept
	}
	return removed
}

func supportRogueVariantDropAllLocked(f *CombatFighter) int {
	if f == nil || len(f.SkillAllDerived) == 0 {
		return 0
	}
	kept := make([]SkillAllDerivedAttr, 0, len(f.SkillAllDerived))
	removed := 0
	for _, d := range f.SkillAllDerived {
		if supportRogueVariantIsRegisteredKey(d.Key) {
			removed++
		} else {
			kept = append(kept, d)
		}
	}
	if removed > 0 {
		f.SkillAllDerived = kept
	}
	return removed
}

func (e *CombatEngine) supportRogueVariantRecipientsLocked() []*CombatFighter {
	if e == nil {
		return nil
	}
	return sortedFighters(e.teamForSideLocked(e.playerSide))
}

func (e *CombatEngine) applySupportRogueVariantLocked(u *SupportUnit) int {
	if e == nil || u == nil || !u.Active {
		return 0
	}
	spec, ok := supportRogueSpecForOverview(u.OverviewID)
	if !ok {
		return 0
	}
	// One floating source: remove its old variant even from dead/former recipients
	// before applying the current variant to living members of the beneficiary side.
	e.clearAllSupportRogueVariantsLocked()
	key := supportRogueVariantKey(spec.OverviewID)
	applied := 0
	for _, p := range e.supportRogueVariantRecipientsLocked() {
		if p == nil || p.IsDead || p.Side != e.playerSide {
			continue
		}
		applied += supportRogueVariantSetLocked(p, key, spec.Mods)
	}
	return applied
}

func (e *CombatEngine) clearSupportRogueVariantLocked(u *SupportUnit) int {
	// Callers may mark the support inactive before clearing its contribution.
	if e == nil || u == nil {
		return 0
	}
	if _, ok := supportRogueSpecForOverview(u.OverviewID); !ok {
		return 0
	}
	key := supportRogueVariantKey(u.OverviewID)
	cleared := 0
	for _, team := range []map[int32]*CombatFighter{e.Players, e.Enemies} {
		for _, p := range sortedFighters(team) {
			cleared += supportRogueVariantDropLocked(p, key)
		}
	}
	return cleared
}

func (e *CombatEngine) clearAllSupportRogueVariantsLocked() int {
	if e == nil {
		return 0
	}
	cleared := 0
	for _, team := range []map[int32]*CombatFighter{e.Players, e.Enemies} {
		for _, p := range sortedFighters(team) {
			cleared += supportRogueVariantDropAllLocked(p)
		}
	}
	return cleared
}

// Restore this always-on aura to a newly living recipient. This is deliberately
// separate from ReapplySupportAura: a revive must not move the strike clock.
func (e *CombatEngine) refreshSupportRogueAuraForReviveLocked(f *CombatFighter) {
	if e == nil || f == nil || f.IsDead || f.HP <= 0 || f.Side != e.playerSide {
		return
	}
	for _, u := range e.supportUnits {
		if u == nil || !u.Active || u.SupportType != 2 {
			continue
		}
		if spec, ok := supportRogueSpecForOverview(u.OverviewID); ok {
			supportRogueVariantDropAllLocked(f)
			supportRogueVariantSetLocked(f, supportRogueVariantKey(u.OverviewID), spec.Mods)
			return
		}
		if states := supportAuraStates[u.OverviewID]; len(states) > 0 {
			for _, id := range states {
				spec := BuffSpecFromConfig(id, 0)
				if spec == nil {
					continue
				}
				spec.SourceSide = e.playerSide
				spec.SourcePos = u.Pos
				spec.Label = "support-aura"
				e.applyBuffLocked(f.Side, f.Position, spec)
			}
			return
		}
	}
}
