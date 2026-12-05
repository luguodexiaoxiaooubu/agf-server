package gm

import (
	"net/http"
	"strconv"
	"strings"

	"server/storage"
)

func (s *Server) handlePlayersSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	if s == nil || s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "玩家存储不可用")
		return
	}
	values := r.URL.Query()
	offset, ok := parseGMPlayersPageParam(values["offset"], 0)
	if !ok || offset < 0 {
		writeError(w, http.StatusBadRequest, "offset 必须是非负整数")
		return
	}
	limit, ok := parseGMPlayersPageParam(values["limit"], storage.GMPlayerSearchLimit)
	if !ok || limit <= 0 || limit > storage.GMPlayerPageMaxLimit {
		writeError(w, http.StatusBadRequest, "limit 必须是 1 到 100 的整数")
		return
	}

	query := strings.TrimSpace(values.Get("q"))
	if len(query) > gmSearchQueryLimit {
		writeError(w, http.StatusBadRequest, "搜索词过长")
		return
	}
	players, total := s.store.ListGMPlayers(query, offset, limit)
	if players == nil {
		players = make([]storage.GMPlayerSummary, 0)
	}
	writeJSON(w, http.StatusOK, struct {
		Players []storage.GMPlayerSummary `json:"players"`
		Total   int                       `json:"total"`
		Offset  int                       `json:"offset"`
		Limit   int                       `json:"limit"`
	}{
		Players: players,
		Total:   total,
		Offset:  offset,
		Limit:   limit,
	})
}

func parseGMPlayersPageParam(raw []string, defaultValue int) (int, bool) {
	if len(raw) == 0 {
		return defaultValue, true
	}
	if len(raw) != 1 {
		return 0, false
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw[0]))
	if err != nil {
		return 0, false
	}
	return value, true
}
