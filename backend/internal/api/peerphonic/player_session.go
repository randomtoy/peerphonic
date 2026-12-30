package peerphonic

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

const playerCookie = "__Host-peerphonic-player"
const playerLifetime = 12 * time.Hour

type playerAccounts interface {
	UserCredential(context.Context, string) (ports.UserCredential, error)
}

type playerSession struct {
	username         string
	updated, expires time.Time
}

// PlayerSessions stores opaque browser sessions for the lifetime of this server.
type PlayerSessions struct {
	auth     ports.Authenticator
	accounts playerAccounts
	mu       sync.Mutex
	sessions map[string]playerSession
}

func NewPlayerSessions(auth ports.Authenticator, accounts playerAccounts) *PlayerSessions {
	return &PlayerSessions{auth: auth, accounts: accounts, sessions: make(map[string]playerSession)}
}

func sessionID(r *http.Request) string {
	if c, err := r.Cookie(playerCookie); err == nil {
		return c.Value
	}
	return ""
}

// User checks the account on every request so a password reset, permission
// change or account deletion takes effect before the next media request.
func (p *PlayerSessions) User(r *http.Request) (domain.User, bool) {
	id := sessionID(r)
	p.mu.Lock()
	s, ok := p.sessions[id]
	p.mu.Unlock()
	if !ok || !time.Now().Before(s.expires) {
		return domain.User{}, false
	}
	current, err := p.accounts.UserCredential(r.Context(), s.username)
	if err != nil || !current.User.UpdatedAt.Equal(s.updated) {
		return domain.User{}, false
	}
	return current.User, true
}

func (p *PlayerSessions) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" || r.Header.Get("X-Peerphonic-Player") != "1" {
		http.Error(w, "same-origin player request required", http.StatusForbidden)
		return
	}
	cookie := &http.Cookie{Name: playerCookie, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}
	var user domain.User
	switch r.Method {
	case http.MethodGet:
		var ok bool
		user, ok = p.User(r)
		if !ok {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	case http.MethodPost:
		var input struct{ Username, Password string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
			http.Error(w, "invalid credentials payload", http.StatusBadRequest)
			return
		}
		var err error
		user, err = p.auth.AuthenticatePassword(r.Context(), input.Username, input.Password)
		if err != nil {
			http.Error(w, "authentication failed", http.StatusUnauthorized)
			return
		}
		cookie.Value = rand.Text()
		cookie.MaxAge = int(playerLifetime.Seconds())
		now := time.Now()
		p.mu.Lock()
		maps.DeleteFunc(p.sessions, func(_ string, s playerSession) bool { return !now.Before(s.expires) })
		delete(p.sessions, sessionID(r))
		if len(p.sessions) >= 4096 {
			p.mu.Unlock()
			http.Error(w, "session limit reached", http.StatusServiceUnavailable)
			return
		}
		p.sessions[cookie.Value] = playerSession{username: user.Username, updated: user.UpdatedAt, expires: now.Add(playerLifetime)}
		p.mu.Unlock()
		http.SetCookie(w, cookie)
	case http.MethodDelete:
		p.mu.Lock()
		delete(p.sessions, sessionID(r))
		p.mu.Unlock()
		cookie.MaxAge = -1
		http.SetCookie(w, cookie)
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"username": user.Username})
}
