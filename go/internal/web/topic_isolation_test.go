package web

import (
	"net/http"
	"strings"
	"testing"

	"noteai/internal/model"
)

func TestTopicDocumentIsolatedPerOwner(t *testing.T) {
	server := newTestServer(t)
	server.settings.SingleUser = false

	_, _, aliceCookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"alice","password":"secret-password"}`, "")
	_, _, bobCookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"bob","password":"secret-password"}`, "")
	aliceCookie := strings.SplitN(aliceCookies[0], ";", 2)[0]
	bobCookie := strings.SplitN(bobCookies[0], ";", 2)[0]

	const sharedID = "shared-topic"
	if _, _, err := server.topicStore.Save("alice", sharedID, model.TopicDocument{Title: "alice 的主题", Turns: 1}); err != nil {
		t.Fatalf("save alice topic: %v", err)
	}
	if _, _, err := server.topicStore.Save("bob", sharedID, model.TopicDocument{Title: "bob 的主题", Turns: 2}); err != nil {
		t.Fatalf("save bob topic: %v", err)
	}

	status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/session/"+sharedID, "", aliceCookie)
	if status != http.StatusOK {
		t.Fatalf("alice read: expected 200, got %d (%v)", status, payload["error"])
	}
	topicDoc, _ := payload["topic_document"].(map[string]any)
	if topicDoc["title"] != "alice 的主题" {
		t.Fatalf("alice should see own topic, got %v", topicDoc["title"])
	}

	status, payload, _ = doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/session/"+sharedID, "", bobCookie)
	if status != http.StatusOK {
		t.Fatalf("bob read: expected 200, got %d (%v)", status, payload["error"])
	}
	topicDoc, _ = payload["topic_document"].(map[string]any)
	if topicDoc["title"] != "bob 的主题" {
		t.Fatalf("bob should see own topic, got %v", topicDoc["title"])
	}
}

func TestSessionDeleteRemovesTopic(t *testing.T) {
	server := newTestServer(t)
	server.settings.SingleUser = false

	_, _, cookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"carol","password":"secret-password"}`, "")
	cookie := strings.SplitN(cookies[0], ";", 2)[0]

	const sessionID = "delete-me"
	status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/chat",
		`{"session_id":"`+sessionID+`","message":"聊聊"}`, cookie)
	if status != http.StatusOK {
		t.Fatalf("chat: expected 200, got %d (%v)", status, payload["error"])
	}
	if _, _, err := server.topicStore.Save("carol", sessionID, model.TopicDocument{Title: "待删除主题", Turns: 1}); err != nil {
		t.Fatalf("seed topic: %v", err)
	}
	if doc, err := server.topicStore.Load("carol", sessionID); err != nil || doc == nil {
		t.Fatalf("topic should exist before delete: %v", err)
	}

	status, payload, _ = doJSONWithCookie(t, server.Handler(), http.MethodDelete, "/api/session/"+sessionID, "", cookie)
	if status != http.StatusOK {
		t.Fatalf("delete: expected 200, got %d (%v)", status, payload["error"])
	}
	if doc, _ := server.topicStore.Load("carol", sessionID); doc != nil {
		t.Fatal("topic should be removed together with session")
	}
	if _, ok := server.sessionStore.Meta(sessionID); ok {
		t.Fatal("session meta should be removed")
	}
}