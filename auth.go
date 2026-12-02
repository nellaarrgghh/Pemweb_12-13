package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"os"
	"sync"
	"time"
)

type Session struct {
	UserID   int
	Username string
	Role     string
	CSRF     string
	Expires  time.Time
}

func (s Session) IsAdmin() bool {
	return s.Role == "admin"
}

const cookieName = "session_id"

var (
	sessions     = map[string]Session{}
	sessionsMu   sync.RWMutex
	sessionTTL   = 30 * time.Minute
	secureCookie = os.Getenv("SECURE_COOKIES") == "1"
)

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func startSession(w http.ResponseWriter, s Session) (Session, error) {
	token, err := newToken()
	if err != nil {
		return Session{}, err
	}
	s.CSRF, err = newToken()
	if err != nil {
		return Session{}, err
	}
	s.Expires = time.Now().Add(sessionTTL)

	sessionsMu.Lock()
	sessions[token] = s
	sessionsMu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
	return s, nil
}

func currentSession(r *http.Request) (Session, bool) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return Session{}, false
	}

	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	session, ok := sessions[cookie.Value]
	if !ok {
		return Session{}, false
	}
	if time.Now().After(session.Expires) {
		delete(sessions, cookie.Value)
		return Session{}, false
	}
	session.Expires = time.Now().Add(sessionTTL)
	sessions[cookie.Value] = session
	return session, true
}

func endSession(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(cookieName); err == nil {
		sessionsMu.Lock()
		delete(sessions, cookie.Value)
		sessionsMu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secureCookie,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func cleanupSessions() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		sessionsMu.Lock()
		for token, session := range sessions {
			if now.After(session.Expires) {
				delete(sessions, token)
			}
		}
		sessionsMu.Unlock()
	}
}

type protectedHandler func(w http.ResponseWriter, r *http.Request, s Session)

func csrfOK(r *http.Request, s Session) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	token := r.Header.Get("X-CSRF-Token")
	if token == "" {
		token = r.PostFormValue("csrf")
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.CSRF)) == 1
}

func requireLogin(next protectedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := currentSession(r)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if !csrfOK(r, session) {
			http.Error(w, "403 - Invalid or missing CSRF token.", http.StatusForbidden)
			return
		}
		next(w, r, session)
	}
}

func requireAdmin(next protectedHandler) http.HandlerFunc {
	return requireLogin(func(w http.ResponseWriter, r *http.Request, s Session) {
		if !s.IsAdmin() {
			http.Error(w, "403 - Access denied. This page is for admins only.", http.StatusForbidden)
			return
		}
		next(w, r, s)
	})
}
