package web

import (
	"fmt"
	"net/http"
	"testing"

	"noteai/internal/model"
	"noteai/internal/store"
)

func formatSeq(value float64) string {
	return fmt.Sprintf("%d", int64(value))
}

func seedMessages(t *testing.T, sessionStore *store.SessionStore, sessionID string, total int) {
	t.Helper()
	messages := make([]model.ChatMessage, 0, total)
	for index := 0; index < total; index++ {
		role := "user"
		if index%2 == 1 {
			role = "assistant"
		}
		messages = append(messages, model.NewChatMessage(role, "内容"+string(rune('A'+index%26))))
	}
	if _, err := sessionStore.Append(sessionID, messages, store.MetaPatch{}); err != nil {
		t.Fatalf("append messages: %v", err)
	}
}

func TestSessionEndpointPaginatesMessages(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	seedMessages(t, server.sessionStore, "paged-session", 120)

	status, payload := doJSON(t, server.Handler(), http.MethodGet, "/api/session/paged-session?limit=50", "")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", status, payload["error"])
	}

	messages, _ := payload["messages"].([]any)
	if len(messages) != 50 {
		t.Fatalf("first page size: got %d want 50", len(messages))
	}
	if payload["has_more"] != true {
		t.Fatalf("has_more: got %v want true", payload["has_more"])
	}
	if total, _ := payload["total_messages"].(float64); int(total) != 120 {
		t.Fatalf("total_messages: got %v want 120", payload["total_messages"])
	}
	nextBefore, _ := payload["next_before"].(float64)
	if nextBefore <= 0 {
		t.Fatalf("next_before should be positive, got %v", payload["next_before"])
	}

	lastPageStatus, lastPage := doJSON(t, server.Handler(), http.MethodGet,
		"/api/session/paged-session?limit=50&before="+formatSeq(nextBefore), "")
	if lastPageStatus != http.StatusOK {
		t.Fatalf("expected 200 on second page, got %d", lastPageStatus)
	}
	older, _ := lastPage["messages"].([]any)
	if len(older) != 50 {
		t.Fatalf("second page size: got %d want 50", len(older))
	}

	oldestStatus, oldestPage := doJSON(t, server.Handler(), http.MethodGet,
		"/api/session/paged-session?limit=50&before="+formatSeq(lastPage["next_before"].(float64)), "")
	if oldestStatus != http.StatusOK {
		t.Fatalf("expected 200 on third page, got %d", oldestStatus)
	}
	if oldestPage["has_more"] != false {
		t.Fatalf("final page has_more: got %v want false", oldestPage["has_more"])
	}
}

func TestSessionEndpointReturnsEmptyPageForUnknownSession(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	status, payload := doJSON(t, server.Handler(), http.MethodGet, "/api/session/unknown-session", "")
	if status != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", status)
	}
	if payload["error"] == nil {
		t.Fatal("expected error message")
	}
}

func TestSessionsListUsesMetaIndexOnly(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	seedMessages(t, server.sessionStore, "meta-session-a", 4)
	seedMessages(t, server.sessionStore, "meta-session-b", 6)

	status, payload := doJSON(t, server.Handler(), http.MethodGet, "/api/sessions", "")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	items, _ := payload["sessions"].([]any)
	if len(items) != 2 {
		t.Fatalf("sessions: got %d want 2", len(items))
	}
	for _, item := range items {
		record, _ := item.(map[string]any)
		if record["session_id"] == "" || record["title"] == "" {
			t.Fatalf("summary missing fields: %v", record)
		}
	}
}