package web

import (
	"net/http"
	"testing"

	"noteai/internal/plugin"
)

func TestComposerPendingRequiresLogin(t *testing.T) {
	server := newTestServer(t)
	status, _, _ := doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/composer/pending", "", "")
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", status)
	}
}

func TestComposerPendingDrainsOwnerQueue(t *testing.T) {
	server, cookie := newAuthedServer(t)
	if server.composerHub == nil {
		t.Fatal("composer hub should be initialised")
	}

	server.composerHub.Enqueue("tester", plugin.ComposerInsert{
		PluginID: "note-ai.topic-summary",
		Text:     "请基于上次讨论继续",
		Mode:     plugin.ComposerAppend,
	})
	server.composerHub.MarkSessionsDirty("tester")

	status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/composer/pending", "", cookie)
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	inserts, _ := payload["inserts"].([]any)
	if len(inserts) != 1 {
		t.Fatalf("inserts = %v", payload["inserts"])
	}
	first, _ := inserts[0].(map[string]any)
	if first["text"] != "请基于上次讨论继续" {
		t.Fatalf("text = %v", first["text"])
	}
	if payload["sessions_dirty"] != true {
		t.Fatalf("sessions_dirty = %v, want true", payload["sessions_dirty"])
	}

	// 队列一次取空：第二次轮询不应再拿到同一条，避免前端重复写入。
	_, again, _ := doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/composer/pending", "", cookie)
	if drained, _ := again["inserts"].([]any); len(drained) != 0 {
		t.Fatalf("queue should be drained, got %v", drained)
	}
}

func TestComposerPendingIsolatedByOwner(t *testing.T) {
	server, cookie := newAuthedServer(t)
	// 另一个用户的投递不能被当前用户取走，队列必须按 owner 隔离。
	server.composerHub.Enqueue("someone-else", plugin.ComposerInsert{
		PluginID: "note-ai.topic-summary",
		Text:     "别人的提示词",
	})

	status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/composer/pending", "", cookie)
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	if inserts, _ := payload["inserts"].([]any); len(inserts) != 0 {
		t.Fatalf("other owner inserts must not leak, got %v", inserts)
	}
}