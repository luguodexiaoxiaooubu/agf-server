package gm

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"server/logging"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookieName = "agf_gm_session"
	maxJSONBodyBytes  = 4 << 10
	sessionTTL        = 30 * time.Minute
)

var (
	errJSONBodyTooLarge = errors.New("request body too large")
	errInvalidJSON      = errors.New("invalid JSON")
)

type sessionStore struct {
	mu          sync.Mutex
	ttl         time.Duration
	now         func() time.Time
	tokenDigest [sha256.Size]byte
	sessions    map[[sha256.Size]byte]time.Time
}

func newSessionStore() *sessionStore {
	return &sessionStore{
		ttl:      sessionTTL,
		now:      time.Now,
		sessions: make(map[[sha256.Size]byte]time.Time),
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n'))
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return errJSONBodyTooLarge
		}
		return fmt.Errorf("%w: %v", errInvalidJSON, err)
	}

	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return errJSONBodyTooLarge
		}
		return errInvalidJSON
	}
	return nil
}

func tokenDigest(token string) [sha256.Size]byte {
	return sha256.Sum256([]byte(token))
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		authenticated := s.hasSession(r)
		w.Header().Set("X-AGF-Version", logging.VersionSummary())
		if s.passwords == nil {
			writeJSON(w, http.StatusOK, map[string]bool{"authenticated": authenticated})
			return
		}
		writeJSON(w, http.StatusOK, struct {
			Authenticated  bool   `json:"authenticated"`
			SetupRequired  bool   `json:"setupRequired"`
			BuildVersion   string `json:"buildVersion"`
			BuildCommit    string `json:"buildCommit"`
			VersionSummary string `json:"versionSummary"`
		}{
			Authenticated:  authenticated,
			SetupRequired:  s.passwords.needsSetup(),
			BuildVersion:   logging.BuildVersion,
			BuildCommit:    logging.BuildCommit,
			VersionSummary: logging.VersionSummary(),
		})
	case http.MethodPost:
		s.login(w, r)
	case http.MethodDelete:
		s.logout(w, r)
	default:
		methodNotAllowed(w, "GET, POST, DELETE")
	}
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if s.passwords == nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if !s.passwords.needsSetup() {
		writeError(w, http.StatusConflict, "password already set")
		return
	}

	var request struct {
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirmPassword"`
	}
	if err := readJSON(w, r, &request); err != nil {
		writeReadJSONError(w, err)
		return
	}
	if request.Password != request.ConfirmPassword {
		writeError(w, http.StatusBadRequest, "password confirmation does not match")
		return
	}
	if err := s.passwords.setup(request.Password); err != nil {
		switch {
		case errors.Is(err, errInvalidPassword):
			writeError(w, http.StatusBadRequest, "invalid password")
		case errors.Is(err, errPasswordAlreadySet):
			writeError(w, http.StatusConflict, "password already set")
		default:
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}
	if !s.createSessionCookie(w) {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Authenticated bool `json:"authenticated"`
		SetupRequired bool `json:"setupRequired"`
	}{
		Authenticated: true,
		SetupRequired: false,
	})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Token string `json:"token"`
	}
	if err := readJSON(w, r, &request); err != nil {
		writeReadJSONError(w, err)
		return
	}

	authenticated := false
	if s.passwords != nil {
		if s.passwords.needsSetup() {
			writeError(w, http.StatusConflict, "password setup required")
			return
		}
		authenticated = s.passwords.matches(request.Token)
	} else {
		candidate := tokenDigest(request.Token)
		authenticated = subtle.ConstantTimeCompare(candidate[:], s.auth.tokenDigest[:]) == 1
	}
	if !authenticated {
		writeError(w, http.StatusUnauthorized, "authentication failed")
		return
	}

	if !s.createSessionCookie(w) {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
}

func (s *Server) createSessionCookie(w http.ResponseWriter) bool {
	sessionID, expiresAt, err := s.auth.createSession()
	if err != nil {
		return false
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(s.auth.ttl / time.Second),
		Expires:  expiresAt,
	})
	return true
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		s.auth.deleteSession(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
	})
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": false})
}

func (s *Server) hasSession(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return false
	}
	return s.auth.validateSession(cookie.Value)
}

func (s *sessionStore) createSession() (string, time.Time, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	sessionID := base64.RawURLEncoding.EncodeToString(raw[:])
	expiresAt := s.now().Add(s.ttl)

	s.mu.Lock()
	s.sessions[tokenDigest(sessionID)] = expiresAt
	s.mu.Unlock()
	return sessionID, expiresAt, nil
}

func (s *sessionStore) validateSession(sessionID string) bool {
	digest := tokenDigest(sessionID)
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()
	expiresAt, ok := s.sessions[digest]
	if !ok {
		return false
	}
	if !now.Before(expiresAt) {
		delete(s.sessions, digest)
		return false
	}
	return true
}

func (s *sessionStore) deleteSession(sessionID string) {
	s.mu.Lock()
	delete(s.sessions, tokenDigest(sessionID))
	s.mu.Unlock()
}

func (s *sessionStore) deleteAll() {
	s.mu.Lock()
	clear(s.sessions)
	s.mu.Unlock()
}

func isAPIRequest(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}
