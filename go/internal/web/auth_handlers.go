package web

import (
	"errors"
	"net/http"
	"strings"

	"noteai/internal/auth"
)

const tokenTTLSeconds = auth.TokenTTLHours * 60 * 60

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}

	var payload map[string]any
	if err := decodeJSONBody(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}

	username := asText(payload["username"])
	password := asText(payload["password"])

	created, err := s.authStore.Register(username, password)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	s.issueToken(w, created)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}

	var payload map[string]any
	if err := decodeJSONBody(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}

	authenticated, err := s.authStore.Authenticate(asText(payload["username"]), asText(payload["password"]))
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	s.issueToken(w, authenticated)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	token := auth.ParseCookieHeader(r.Header.Get("Cookie"))[auth.TokenCookieName]
	_ = s.authStore.RevokeToken(token)
	w.Header().Set("Set-Cookie", auth.BuildClearCookie())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) issueToken(w http.ResponseWriter, username string) {
	token, _, err := s.authStore.CreateToken(username)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Set-Cookie", auth.BuildSetCookie(token, tokenTTLSeconds))
	writeJSON(w, http.StatusOK, map[string]any{"user": username})
}

func (s *Server) writeAuthError(w http.ResponseWriter, err error) {
	var authErr *auth.AuthError
	if errors.As(err, &authErr) {
		status := http.StatusBadRequest
		if strings.Contains(authErr.Status, "401") {
			status = http.StatusUnauthorized
		}
		writeJSON(w, status, map[string]any{"error": authErr.Error()})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
}
