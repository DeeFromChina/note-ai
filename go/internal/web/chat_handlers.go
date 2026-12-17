package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"noteai/internal/chat"
	"noteai/internal/deepseek"
	"noteai/internal/model"
	"noteai/internal/responses"
)

const deepseekAuthRequiredCode = "deepseek_auth_required"

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	user := s.currentUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
		return
	}

	var payload map[string]any
	if err := decodeJSONBody(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}

	sessionID := strings.TrimSpace(asText(payload["session_id"]))
	if sessionID == "" {
		sessionID = time.Now().Format("session-20060102-150405")
	}
	message := strings.TrimSpace(asText(payload["message"]))
	if message == "" && len(attachmentsFromPayload(payload["attachments"])) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "message is required"})
		return
	}

	if asBool(payload["stream"]) {
		s.streamChat(w, r, sessionID, message, user, chatOptionsFromPayload(payload))
		return
	}

	result, err := s.llmChat().AskStream(sessionID, message, user, chatOptionsFromPayload(payload), chat.StreamCallbacks{})
	if err != nil {
		s.writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.chatPayload(result))
}

func chatOptionsFromPayload(payload map[string]any) deepseek.CompletionOptions {
	attachments := attachmentsFromPayload(payload["attachments"])
	return deepseek.CompletionOptions{
		ThinkingEnabled: asBool(payload["thinking"]),
		SearchEnabled:   asBool(payload["search"]),
		FileIDs:         attachmentIDs(attachments),
		Attachments:     attachments,
	}
}

func attachmentsFromPayload(value any) []model.Attachment {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]model.Attachment, 0, len(items))
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id := strings.TrimSpace(asText(obj["id"]))
		if id == "" {
			continue
		}
		result = append(result, model.Attachment{
			ID:      id,
			Name:    strings.TrimSpace(asText(obj["name"])),
			Size:    asInt64(obj["size"]),
			IsImage: asBool(obj["is_image"]),
			Width:   int(asInt64(obj["width"])),
			Height:  int(asInt64(obj["height"])),
		})
	}
	return result
}

func attachmentIDs(attachments []model.Attachment) []string {
	ids := make([]string, 0, len(attachments))
	for _, a := range attachments {
		if a.ID != "" {
			ids = append(ids, a.ID)
		}
	}
	return ids
}

func asInt64(value any) int64 {
	switch item := value.(type) {
	case json.Number:
		number, err := item.Int64()
		if err == nil {
			return number
		}
	case float64:
		return int64(item)
	case int64:
		return item
	case int:
		return int64(item)
	}
	return 0
}

func (s *Server) streamChat(w http.ResponseWriter, r *http.Request, sessionID, message, user string, options deepseek.CompletionOptions) {
	service := s.llmChat()
	if service == nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": chat.ErrNoDeepSeekCredentials.Error()})
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		result, err := service.AskStream(sessionID, message, user, options, chat.StreamCallbacks{})
		if err != nil {
			s.writeChatError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, s.chatPayload(result))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeEvent := func(name string, data map[string]any) bool {
		encoded, err := responses.RenderSSE(name, data)
		if err != nil {
			return true
		}
		encoded = append(encoded, '\n')
		if _, writeErr := w.Write(encoded); writeErr != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !writeEvent("session", map[string]any{"session_id": sessionID}) {
		return
	}

	closed := false
	result, err := service.AskStream(sessionID, message, user, options, chat.StreamCallbacks{
		Thinking: func(text string) {
			if closed {
				return
			}
			if !writeEvent("thinking", map[string]any{"text": text}) {
				closed = true
			}
		},
		Delta: func(text string) {
			if closed {
				return
			}
			if !writeEvent("delta", map[string]any{"text": text}) {
				closed = true
			}
		},
		AnswerDone: func(answer string) {
			if closed {
				return
			}
			if !writeEvent("answer", map[string]any{
				"session_id": sessionID,
				"answer":     answer,
			}) {
				closed = true
			}
		},
	})
	if err != nil {
		if !closed {
			status, code, message := classifyError(err)
			payload := errorPayload(code, message)
			payload["status"] = status
			writeEvent("error", payload)
		}
		return
	}
	if closed {
		return
	}

	writeEvent("done", s.chatPayload(result))
}

func (s *Server) writeChatError(w http.ResponseWriter, err error) {
	status, code, message := classifyError(err)
	writeJSON(w, status, errorPayload(code, message))
}

func errorPayload(code, message string) map[string]any {
	payload := map[string]any{"error": message}
	if code != "" {
		payload["code"] = code
	}
	return payload
}

func classifyError(err error) (int, string, string) {
	var webErr *deepseek.WebError
	switch {
	case errors.As(err, &webErr):
		if webErr.Status == http.StatusUnauthorized || webErr.Status == http.StatusForbidden {
			return http.StatusForbidden, deepseekAuthRequiredCode, webErr.Error()
		}
		return http.StatusBadGateway, "", webErr.Error()
	case errors.Is(err, chat.ErrNoDeepSeekCredentials):
		return http.StatusBadGateway, "", err.Error()
	case errors.Is(err, chat.ErrForeignOwner):
		return http.StatusForbidden, "", err.Error()
	case errors.Is(err, chat.ErrEmptySessionID), errors.Is(err, chat.ErrEmptyQuestion):
		return http.StatusBadRequest, "", err.Error()
	default:
		return http.StatusInternalServerError, "", err.Error()
	}
}

func (s *Server) chatPayload(result chat.Result) map[string]any {
	meta, _ := s.sessionStore.Meta(result.SessionID)
	return map[string]any{
		"session_id":     result.SessionID,
		"session_title":  s.sessionStore.GetTitle(result.SessionID),
		"answer":         result.Answer,
		"messages":       s.sessionStore.LoadTail(result.SessionID, 2),
		"total_messages": meta.MessageCount,
	}
}

func (s *Server) handleResponses(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if !s.responsesAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_api_key", "message": "缺少或错误的 API key"})
		return
	}

	var payload map[string]any
	if err := decodeJSONBody(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}

	manager := s.sessionManager()
	if manager == nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "DeepSeek credentials are not configured"})
		return
	}
	service := responses.NewService(manager)

	if asBool(payload["stream"]) {
		s.streamResponses(w, service, payload)
		return
	}

	response, err := service.Create(payload)
	if err != nil {
		s.writeResponsesError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) streamResponses(w http.ResponseWriter, service *responses.Service, payload map[string]any) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	if _, err := w.Write([]byte(": keep-alive\n\n")); err == nil && flusher != nil {
		flusher.Flush()
	}

	events, err := service.Stream(payload)
	if err != nil {
		failure := map[string]any{
			"type": "response.failed",
			"response": map[string]any{
				"status": "failed",
				"error":  map[string]any{"code": "server_error", "message": err.Error()},
			},
		}
		if encoded, renderErr := responses.RenderSSE("response.failed", failure); renderErr == nil {
			_, _ = w.Write(encoded)
			if flusher != nil {
				flusher.Flush()
			}
		}
		return
	}

	for _, event := range events {
		encoded, renderErr := responses.RenderSSE(event.Name, event.Data)
		if renderErr != nil {
			continue
		}
		if _, writeErr := w.Write(encoded); writeErr != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
}

func (s *Server) writeResponsesError(w http.ResponseWriter, err error) {
	var webErr *deepseek.WebError
	switch {
	case errors.As(err, &webErr):
		status := http.StatusBadGateway
		if webErr.Status == 401 || webErr.Status == 403 {
			status = http.StatusUnauthorized
		}
		writeJSON(w, status, map[string]any{"error": webErr.Error()})
	case errors.Is(err, responses.ErrMissingUserMessage):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
}

func (s *Server) responsesAuthorized(r *http.Request) bool {
	expected := strings.TrimSpace(os.Getenv("NOTE_AI_API_KEY"))
	if expected == "" {
		return true
	}
	return extractBearer(r.Header.Get("Authorization")) == expected
}

func extractBearer(headerValue string) string {
	raw := strings.TrimSpace(headerValue)
	if strings.HasPrefix(strings.ToLower(raw), "bearer ") {
		return strings.TrimSpace(raw[len("bearer "):])
	}
	return raw
}