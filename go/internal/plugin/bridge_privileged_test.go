package plugin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"noteai/internal/model"
	"noteai/internal/store"
)

// newPrivilegedBridge 构造一个「已安装插件 + 已注册运行时」的网关，
// 直接把 Sidecar 塞进 supervisor 的运行时表，避免为鉴权测试真的拉起子进程。
func newPrivilegedBridge(t *testing.T, pluginID, trust string, permissions []string) (*Bridge, *Supervisor, *store.SessionStore, *store.TopicStore, string) {
	t.Helper()
	dir := t.TempDir()
	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	// 清单声明的权限必须与插件身份一致：特权能力只允许白名单插件声明，
	// 否则安装阶段就会被拒，无法构造「非官方插件被授予特权」的网关用例。
	declared := `["sessions.read", "chat.composer"]`
	if _, whitelisted := officialPlugins[pluginID]; whitelisted {
		declared = `["sessions.read", "topics.write", "chat.composer"]`
	}
	manifest := `{
		"id": "` + pluginID + `",
		"name": "测试插件",
		"version": "1.0.0",
		"permissions": ` + declared + `,
		"runtime": {"entry": "bin/dummy"}
	}`
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": manifest,
		"bin/dummy":   "#!/bin/sh\n",
	})
	installed, err := registry.Install(archive, InstallOptions{Owner: "local", Trust: trust})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := registry.SetPermissions(pluginID, permissions); err != nil {
		t.Fatalf("grant: %v", err)
	}

	sessions, err := store.NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	topics, err := store.NewTopicStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	owner := "local"
	title := "测试会话"
	updatedAt := model.UTCNowISO()
	if _, err := sessions.Save("session-1", []model.ChatMessage{
		model.NewChatMessage("user", "帮我归纳一下"),
		model.NewChatMessage("assistant", "好的"),
	}, &title, &owner, &updatedAt); err != nil {
		t.Fatal(err)
	}

	supervisor := NewSupervisor(registry, "1.0.0")
	token := "test-token"
	supervisor.runtimes[pluginID] = &Sidecar{ID: pluginID, Token: token}

	hub := NewComposerHub()
	bridge := NewBridge(BridgeDeps{
		HostVersion: "1.0.0",
		Locale:      "zh-CN",
		Sessions:    sessions,
		Topics:      topics,
		DataDir:     dir,
		Composer:    hub,
	}, registry, supervisor)

	_ = installed
	return bridge, supervisor, sessions, topics, token
}

func bridgeRequest(t *testing.T, bridge *Bridge, method, path, pluginID, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	request := httptest.NewRequest(method, path, reader)
	request.Header.Set("X-Plugin-Id", pluginID)
	request.Header.Set("X-Plugin-Token", token)
	mux := http.NewServeMux()
	bridge.Register(mux)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	return recorder
}

func TestBridgeTopicWriteRequiresOfficialIdentity(t *testing.T) {
	doc := model.TopicDocument{Title: "归纳结果", Overview: "一句话概括"}

	// 非白名单插件，即使被授予 topics.write，写回也必须被拒。
	bridge, _, _, _, token := newPrivilegedBridge(t, "note-ai.other", TrustVerified, []string{"sessions.read", "topics.write"})
	recorder := bridgeRequest(t, bridge, http.MethodPut, "/plugin-bridge/v1/sessions/session-1/topic", "note-ai.other", token, doc)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403, body = %s", recorder.Code, recorder.Body.String())
	}

	// 白名单插件但来源未验证：仍不是官方身份，必须被拒。
	bridge, _, _, _, token = newPrivilegedBridge(t, "note-ai.topic-summary", TrustUnverified, []string{"sessions.read", "topics.write"})
	recorder = bridgeRequest(t, bridge, http.MethodPut, "/plugin-bridge/v1/sessions/session-1/topic", "note-ai.topic-summary", token, doc)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403, body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestBridgeTopicWriteSucceedsForOfficial(t *testing.T) {
	bridge, _, _, topics, token := newPrivilegedBridge(t, "note-ai.topic-summary", TrustVerified, []string{"sessions.read", "topics.write"})
	recorder := bridgeRequest(t, bridge, http.MethodPut, "/plugin-bridge/v1/sessions/session-1/topic", "note-ai.topic-summary", token, model.TopicDocument{
		Title:     "归纳结果",
		Overview:  "一句话概括",
		KeyPoints: []string{"要点一"},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", recorder.Code, recorder.Body.String())
	}

	saved, err := topics.Load("local", "session-1")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if saved == nil || saved.Title != "归纳结果" {
		t.Fatalf("topic document not persisted, got %+v", saved)
	}
	// UpdatedAt 由宿主盖章，不接受插件传入的空值。
	if saved.UpdatedAt == "" {
		t.Fatal("host should stamp updated_at")
	}

	// 写回后会话列表被标记为待刷新。
	_, sessionsDirty := bridgeComposerDrain(bridge)
	if !sessionsDirty {
		t.Fatal("topic write should mark sessions dirty")
	}
}

func bridgeComposerDrain(bridge *Bridge) ([]ComposerInsert, bool) {
	return bridge.deps.Composer.Drain("local")
}

func TestBridgeComposerInsertQueuesText(t *testing.T) {
	bridge, _, _, _, token := newPrivilegedBridge(t, "note-ai.topic-summary", TrustVerified, []string{"chat.composer"})
	recorder := bridgeRequest(t, bridge, http.MethodPost, "/plugin-bridge/v1/composer/insert", "note-ai.topic-summary", token, map[string]any{
		"text":   "请基于上次讨论继续",
		"mode":   ComposerAppend,
		"marker": "<!--plugin:note-ai.topic-summary-->",
	})
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202, body = %s", recorder.Code, recorder.Body.String())
	}

	inserts, _ := bridgeComposerDrain(bridge)
	if len(inserts) != 1 {
		t.Fatalf("inserts = %v", inserts)
	}
	if inserts[0].PluginID != "note-ai.topic-summary" || inserts[0].Text != "请基于上次讨论继续" {
		t.Fatalf("insert = %+v", inserts[0])
	}
	if inserts[0].Mode != ComposerAppend {
		t.Fatalf("mode = %q", inserts[0].Mode)
	}
}

func TestBridgeComposerInsertRejectsMissingPermission(t *testing.T) {
	bridge, _, _, _, token := newPrivilegedBridge(t, "note-ai.topic-summary", TrustVerified, []string{"sessions.read"})
	recorder := bridgeRequest(t, bridge, http.MethodPost, "/plugin-bridge/v1/composer/insert", "note-ai.topic-summary", token, map[string]any{
		"text": "未授权文本",
	})
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403, body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestBridgeComposerInsertRejectsEmptyText(t *testing.T) {
	bridge, _, _, _, token := newPrivilegedBridge(t, "note-ai.topic-summary", TrustVerified, []string{"chat.composer"})
	recorder := bridgeRequest(t, bridge, http.MethodPost, "/plugin-bridge/v1/composer/insert", "note-ai.topic-summary", token, map[string]any{
		"text": "   ",
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body = %s", recorder.Code, recorder.Body.String())
	}
}
