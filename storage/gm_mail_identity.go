package storage

// GMHasCurrentPlayerToken binds a mail notification to the player's current
// login token rather than the compatibility account lookup or an old token.
func (s *Store) GMHasCurrentPlayerToken(uid int32, token string) bool {
	if s == nil || uid <= 0 || token == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	player := s.players[uid]
	return player != nil && s.tokenToUID[token] == uid && s.accountTokens[player.AccountID] == token
}
