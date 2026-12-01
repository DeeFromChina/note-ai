package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"noteai/internal/store"
)

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	user := s.currentUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
		return
	}
	sessionID, err := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/api/session/"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid session id"})
		return
	}
	sessionID = strings.Trim(sessionID, "/")
	if sessionID == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found: " + r.URL.Path})
		return
	}

	switch {
	case r.Method == http.MethodGet:
		s.writeSessionPayload(w, r, sessionID, user)
	case r.Method == http.MethodPost && strings.HasSuffix(sessionID, "/title"):
		s.handleSessionTitle(w, r, strings.Trim(strings.TrimSuffix(sessionID, "/title"), "/"), user)
	case r.Method == http.MethodPost && strings.HasSuffix(sessionID, "/pin"):
		s.handleSessionPin(w, r, strings.Trim(strings.TrimSuffix(sessionID, "/pin"), "/"), user)
	case r.Method == http.MethodDelete:
		s.handleSessionDelete(w, sessionID, user)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func (s *Server) assertSessionVisible(w http.ResponseWriter, sessionID, owner string) bool {
	if s.sessionStore.GetOwner(sessionID) != "" && s.sessionStore.GetOwner(sessionID) != owner {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session '" + sessionID + "' not found"})
		return false
	}
	return true
}

func (s *Server) writeSessionPayload(w http.ResponseWriter, r *http.Request, sessionID, owner string) {
	if !s.assertSessionVisible(w, sessionID, owner) {
		return
	}

	limit := pageLimit(r.URL.Query().Get("limit"))
	beforeSeq := pageBeforeSeq(r.URL.Query().Get("before"))

	messages, nextBefore, hasMore, err := s.sessionStore.LoadPage(sessionID, beforeSeq, limit)
	if err != nil && !errors.Is(err, store.ErrSessionNotFound) {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	meta, hasMeta := s.sessionStore.Meta(sessionID)
	topicDoc, _ := s.topicStore.Load(owner, sessionID)
	if !hasMeta && len(messages) == 0 && topicDoc == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session '" + sessionID + "' not found"})
		return
	}

	topicMarkdown := ""
	var topicJSON any
	if topicDoc != nil {
		topicMarkdown = readMarkdown(s.topicStore, owner, sessionID)
		topicJSON = topicDoc
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"session_id":     sessionID,
		"session_title":  s.sessionStore.GetTitle(sessionID),
		"messages":       messages,
		"has_more":       hasMore,
		"next_before":    nextBefore,
		"total_messages": meta.MessageCount,
		"topic_document": topicJSON,
		"topic_markdown": topicMarkdown,
	})
}

func pageLimit(raw string) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value <= 0 {
		return store.DefaultPageSize
	}
	if value > 500 {
		return 500
	}
	return value
}

func pageBeforeSeq(raw string) int64 {
	value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || value < 0 {
		return 0
	}
	return value
}

func readMarkdown(topicStore interface {
	MarkdownPath(string, string) (string, error)
}, owner, sessionID string) string {
	path, err := topicStore.MarkdownPath(owner, sessionID)
	if err != nil {
		return ""
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(content)
}

func (s *Server) handleSessionTitle(w http.ResponseWriter, r *http.Request, sessionID, owner string) {
	if !s.assertSessionVisible(w, sessionID, owner) {
		return
	}
	var payload map[string]any
	if err := decodeJSONBody(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	title := strings.TrimSpace(asText(payload["title"]))
	if title == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "title is required"})
		return
	}
	if _, err := s.sessionStore.SetTitle(sessionID, title); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": sessionID, "title": title})
}

func (s *Server) handleSessionPin(w http.ResponseWriter, r *http.Request, sessionID, owner string) {
	if !s.assertSessionVisible(w, sessionID, owner) {
		return
	}
	var payload map[string]any
	if err := decodeJSONBody(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	pinned := true
	if value, ok := payload["pinned"]; ok {
		pinned = asBool(value)
	}
	if _, err := s.sessionStore.SetPinned(sessionID, pinned); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": sessionID, "pinned": pinned})
}

func (s *Server) handleSessionDelete(w http.ResponseWriter, sessionID, owner string) {
	if !s.assertSessionVisible(w, sessionID, owner) {
		return
	}
	if err := s.sessionStore.Delete(sessionID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if err := s.topicStore.Delete(owner, sessionID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": sessionID, "deleted": true})
}

func decodeJSONBody(r *http.Request, target any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func asText(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func asBool(value any) bool {
	switch item := value.(type) {
	case bool:
		return item
	case string:
		return item == "true" || item == "1"
	case json.Number:
		number, err := item.Float64()
		return err == nil && number != 0
	case float64:
		return item != 0
	case nil:
		return false
	default:
		return true
	}
}
