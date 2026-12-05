package combat

// GMIsActive reports whether the registered battle still needs combat actions.
// Clearing a non-final wave leaves the battle active.
func (e *CombatEngine) GMIsActive() bool {
	if e == nil {
		return false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.State != StateBattleEnd && !e.allPlayersDeadLocked() &&
		(e.Wave < e.TotalWave || !e.checkVictoryLocked())
}
