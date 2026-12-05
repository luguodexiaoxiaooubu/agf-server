package combat

import "server/config"

// The Itemshow tooltip (I18nData_Xls.lua:11911) names the status holder as
// the enemy's attack target. This is distinct from 50999607 source-based taunt.
const attractFireItemShow int32 = 50999510

func fighterAttractsFire(f *CombatFighter) bool {
	if f == nil || f.IsDead || f.HP <= 0 {
		return false
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return false
	}
	for _, b := range f.Buffs {
		if b == nil {
			continue
		}
		// Duration<=0 is permanent in CombatBuff, not an expired record.
		if state, ok := mgr.GetBuffState(b.StateID); ok && state != nil && state.ItemShow == attractFireItemShow {
			return true
		}
	}
	return false
}

// attractFireTargetPoolLocked keeps real opposing holders, independent of the
// buff caster or source coordinates. It never edits the supplied pool or buffs.
func (e *CombatEngine) attractFireTargetPoolLocked(actor *CombatFighter, pool map[int32]*CombatFighter) (map[int32]*CombatFighter, bool) {
	if e == nil || actor == nil {
		return pool, false
	}
	eligible := make(map[int32]*CombatFighter)
	for pos, f := range pool {
		if f != nil && f.Side != actor.Side && fighterAttractsFire(f) {
			eligible[pos] = f
		}
	}
	if len(eligible) == 0 {
		return pool, false
	}
	return eligible, true
}
