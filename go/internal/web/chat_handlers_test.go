package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChatEndpointRejectsEmptyMessage(t *testing.T) {
	server := newTestServer(t)
	server.settings.SingleUser = true
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/chat", `{"session_id":"session-1"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", status)
	}
	if payload["error"] != "message is required" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestChatEndpointRequiresLogin(t *testing.T) {
	server := newTestServer(t)
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/chat", `{"message":"hi"}`)
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", status)
	}
	if payload["error"] != "请先登录" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestChatEndpointRejectsGet(t *testing.T) {
	server, cookie := newAuthedServer(t)
	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodGet, "/api/chat", "")
	if status != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", status)
	}
	if payload["error"] != "method not allowed" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestChatEndpointReturnsContract(t *testing.T) {
	server := newTestServer(t)
	server.settings.SingleUser = true
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/chat",
		`{"session_id":"session-http","message":"商品的供需关系怎么看"}`)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", status, payload["error"])
	}

	for _, key := range []string{
		"session_id", "session_title", "answer", "topic_degraded",
		"topic_error", "messages", "topic_document", "topic_markdown",
	} {
		if _, ok := payload[key]; !ok {
			t.Errorf("response missing key %q", key)
		}
	}

	if payload["session_id"] != "session-http" {
		t.Errorf("session_id: got %v", payload["session_id"])
	}
	if payload["topic_degraded"] != false {
		t.Errorf("topic_degraded: got %v", payload["topic_degraded"])
	}
	if payload["topic_error"] != "" {
		t.Errorf("topic_error: got %v", payload["topic_error"])
	}
	if answer, _ := payload["answer"].(string); answer == "" {
		t.Error("answer should not be empty")
	}

	messages, _ := payload["messages"].([]any)
	if len(messages) != 2 {
		t.Errorf("messages: got %d want 2", len(messages))
	}
	for index, item := range messages {
		record, _ := item.(map[string]any)
		if _, ok := record["created_at"]; !ok {
			t.Errorf("message %d missing created_at", index)
		}
	}

	markdown, _ := payload["topic_markdown"].(string)
	if !strings.Contains(markdown, "# ") {
		t.Error("topic_markdown should contain a markdown heading")
	}
}

func TestChatEndpointGeneratesSessionIDWhenMissing(t *testing.T) {
	server := newTestServer(t)
	server.settings.SingleUser = true
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/chat", `{"message":"随便聊聊"}`)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", status, payload["error"])
	}
	sessionID, _ := payload["session_id"].(string)
	if !strings.HasPrefix(sessionID, "session-") {
		t.Errorf("generated session id should start with 'session-', got %q", sessionID)
	}
}

func TestResponsesEndpointChecksCredentialsBeforeInput(t *testing.T) {
	server := newTestServer(t)
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/v1/responses", `{"input":[]}`)
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", status)
	}
	if payload["error"] != "DeepSeek credentials are not configured" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestResponsesEndpointWithoutCredentialsFails(t *testing.T) {
	server := newTestServer(t)
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/v1/responses", `{"input":"hello"}`)
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", status)
	}
	if payload["error"] != "DeepSeek credentials are not configured" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestResponsesEndpointHonorsAPIKeyEnv(t *testing.T) {
	server := newTestServer(t)
	t.Setenv("NOTE_AI_API_KEY", "secret")

	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/v1/responses", `{"input":"hello"}`)
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", status)
	}
	if payload["error"] != "invalid_api_key" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}

	request := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"input":"hello"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer secret")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 after auth pass, got %d", recorder.Code)
	}
}
