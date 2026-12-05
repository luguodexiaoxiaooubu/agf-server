package network

import "server/combat"

// GMOnlineCount counts distinct players with a current-token HTTP request or
// authenticated socket observed inside the client heartbeat timeout window.
func (s *TCPServer) GMOnlineCount() int {
	if s == nil || s.store == nil {
		return 0
	}
	return gmPresenceForStore(s.store).count()
}

// GMActiveBattleCount samples engines after releasing the registry lock.
func (s *TCPServer) GMActiveBattleCount() int {
	if s == nil {
		return 0
	}
	s.combatEngineMu.RLock()
	engines := make([]*combat.CombatEngine, 0, len(s.combatEngines))
	for _, engine := range s.combatEngines {
		engines = append(engines, engine)
	}
	s.combatEngineMu.RUnlock()

	var count int
	for _, engine := range engines {
		if engine.GMIsActive() {
			count++
		}
	}
	return count
}
