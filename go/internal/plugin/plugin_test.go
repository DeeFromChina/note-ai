package plugin

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"noteai/internal/llm"
	"noteai/internal/model"
	"noteai/internal/store"
)

// TestMain 让同一个测试二进制兼任插件侧车：宿主拉起进程时会注入 NOTE_AI_PLUGIN_TOKEN，
// 检测到该变量就转去跑一个最小 HTTP 服务，避免测试额外依赖真实插件包。
func TestMain(m *testing.M) {
	if os.Getenv("NOTE_AI_PLUGIN_TOKEN") != "" {
		runFakeSidecar()
		return
	}
	os.Exit(m.Run())
}

func runFakeSidecar() {
	handler := http.NewServeMux()
	handler.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	handler.HandleFunc("/manifest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"id": os.Getenv("NOTE_AI_PLUGIN_ID")})
	})

	var listener net.Listener
	var err error
	if socket := os.Getenv("NOTE_AI_PLUGIN_SOCKET"); socket != "" {
		_ = os.Remove(socket)
		listener, err = net.Listen("unix", socket)
	} else {
		listener, err = net.Listen("tcp", os.Getenv("NOTE_AI_PLUGIN_LISTEN"))
	}
	if err != nil {
		os.Exit(1)
	}
	server := &http.Server{Handler: handler}
	_ = server.Serve(listener)
	os.Exit(0)
}

func TestParseManifestNormalizesDefaults(t *testing.T) {
	raw := []byte(`{
		"id": "note-ai.demo",
		"name": "演示插件",
		"version": "1.2.3",
		"permissions": ["sessions.read"],
		"runtime": {"entry": "bin/demo"},
		"contributes": {"views": [{"id": "demo", "title": "演示", "entry": "web/index.js"}]}
	}`)

	manifest, err := ParseManifest(raw)
	if err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if manifest.Schema != SchemaV1 {
		t.Errorf("schema = %q, want %q", manifest.Schema, SchemaV1)
	}
	if manifest.Kind != KindSidecar {
		t.Errorf("kind = %q, want %q", manifest.Kind, KindSidecar)
	}
	if manifest.Runtime.Transport != TransportUnix {
		t.Errorf("transport = %q, want %q", manifest.Runtime.Transport, TransportUnix)
	}
	if manifest.Runtime.HealthPath != "/healthz" {
		t.Errorf("health path = %q", manifest.Runtime.HealthPath)
	}
	if manifest.Contributes.Views[0].Mount != MountSideNav {
		t.Errorf("mount = %q, want %q", manifest.Contributes.Views[0].Mount, MountSideNav)
	}
}

func TestParseManifestRejectsUnknownPermission(t *testing.T) {
	raw := []byte(`{
		"id": "note-ai.demo",
		"name": "演示插件",
		"version": "1.0.0",
		"permissions": ["files.delete"],
		"runtime": {"entry": "bin/demo"}
	}`)

	if _, err := ParseManifest(raw); err == nil {
		t.Fatal("expected error for unsupported permission")
	}
}

// 空权限必须从白名单彻底移除：留一项「能勾选但无端点」的权限，
// 后续补端点时会自动沿用历史勾选，等于把未审计的能力悄悄放给插件。
func TestParseManifestRejectsRemovedEmptyPermissions(t *testing.T) {
	for _, permission := range []string{"sessions.write", "files.read"} {
		raw := []byte(`{
			"id": "note-ai.demo",
			"name": "演示插件",
			"version": "1.0.0",
			"permissions": ["` + permission + `"],
			"runtime": {"entry": "bin/demo"}
		}`)
		if _, err := ParseManifest(raw); err == nil {
			t.Errorf("%s should be rejected as unknown permission", permission)
		}
	}
}

func TestParseManifestRequiresRuntimeEntry(t *testing.T) {
	raw := []byte(`{"id": "note-ai.demo", "name": "演示插件", "version": "1.0.0"}`)
	if _, err := ParseManifest(raw); err == nil {
		t.Fatal("expected error for missing runtime entry")
	}
}

func TestUnixSocketPathStaysWithinSunPathLimit(t *testing.T) {
	shortRoot := "/tmp/plugins/note-ai.demo"
	if got := unixSocketPath(shortRoot, "note-ai.demo"); got != filepath.Join(shortRoot, socketFileName) {
		t.Errorf("short path should be untouched, got %q", got)
	}

	longRoot := "/Users/someone/Library/Application Support/note-ai/data/plugins/note-ai.article-workspace"
	got := unixSocketPath(longRoot, "note-ai.article-workspace")
	if len(got) > maxUnixSocketPathLen {
		t.Errorf("socket path %q length %d exceeds limit %d", got, len(got), maxUnixSocketPathLen)
	}
	if filepath.Dir(got) != longRoot && filepath.Dir(got) != os.TempDir() {
		t.Errorf("socket should fall back to plugin root or temp dir, got %q", got)
	}
	if again := unixSocketPath(longRoot, "note-ai.article-workspace"); again != got {
		t.Errorf("socket path should be deterministic, got %q then %q", got, again)
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.9.0", "0.9.0", 0},
		{"0.10.0", "0.9.9", 1},
		{"v1.2.0", "1.10.0", -1},
		{"1.2", "1.2.0", 0},
	}
	for _, item := range cases {
		if got := CompareVersions(item.a, item.b); got != item.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", item.a, item.b, got, item.want)
		}
	}
}

func TestManifestCheckHostVersion(t *testing.T) {
	manifest := Manifest{MinHostVersion: "1.2.0"}
	if err := manifest.CheckHostVersion("1.3.0"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if err := manifest.CheckHostVersion("1.1.0"); err == nil {
		t.Fatal("expected host version error")
	}
}

func TestManifestBinaryEntrySubstitutesPlatform(t *testing.T) {
	manifest := Manifest{Runtime: Runtime{Entry: "bin/app-${os}-${arch}"}}
	got := manifest.BinaryEntry("darwin", "arm64")
	if got != "bin/app-darwin-arm64" {
		t.Errorf("entry = %q", got)
	}
}

func TestRegistryInstallListAndUninstall(t *testing.T) {
	dir := t.TempDir()
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.demo",
			"name": "演示插件",
			"version": "1.0.0",
			"permissions": ["sessions.read"],
			"contributes": {"settings": [{"key": "limit", "type": "number", "title": "上限", "default": 10}]},
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})

	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	installed, err := registry.Install(archive, InstallOptions{Owner: "local"})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if installed.Manifest.ID != "note-ai.demo" {
		t.Errorf("id = %q", installed.Manifest.ID)
	}
	if !installed.State.Enabled {
		t.Error("installed plugin should be enabled by default")
	}
	// 权限必须 opt-in：安装时不授予任何能力，由用户在授权确认页逐项勾选。
	if len(installed.State.GrantedPermissions) != 0 {
		t.Errorf("fresh install should grant nothing, got %v", installed.State.GrantedPermissions)
	}
	if installed.Settings()["limit"] != float64(10) {
		t.Errorf("settings = %v", installed.Settings())
	}
	// 插件包与工作区必须分离：数据目录落在工作区内，而不是可被整体替换的插件包内。
	wantData := filepath.Join(dir, "workspaces", "note-ai.demo", "data")
	if installed.DataDir() != wantData {
		t.Errorf("data dir = %q, want %q", installed.DataDir(), wantData)
	}

	updated, err := registry.UpdateSettings("note-ai.demo", map[string]any{"limit": 20})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Settings()["limit"] != 20 {
		t.Errorf("settings after update = %v", updated.Settings())
	}

	if _, err := registry.SetEnabled("note-ai.demo", false); err != nil {
		t.Fatal(err)
	}

	if err := registry.Uninstall("note-ai.demo", false); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := registry.Get("note-ai.demo"); err == nil {
		t.Fatal("plugin should be gone after uninstall")
	}

	// 卸载只删插件包，工作区（含用户数据与安装态）默认保留，便于重装后继续使用。
	if _, err := os.Stat(filepath.Join(dir, "plugins", "note-ai.demo")); !os.IsNotExist(err) {
		t.Error("uninstall should remove the plugin package")
	}
	if _, err := os.Stat(filepath.Join(dir, "workspaces", "note-ai.demo")); err != nil {
		t.Error("uninstall without purge should keep the workspace")
	}
}

func TestRegistrySetPermissionsKeepsEmptySliceNotNull(t *testing.T) {
	dir := t.TempDir()
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.demo",
			"name": "演示插件",
			"version": "1.0.0",
			"permissions": ["sessions.read"],
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})

	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Install(archive, InstallOptions{Owner: "local"}); err != nil {
		t.Fatalf("install: %v", err)
	}
	updated, err := registry.SetPermissions("note-ai.demo", nil)
	if err != nil {
		t.Fatalf("set permissions: %v", err)
	}
	if updated.State.GrantedPermissions == nil {
		t.Fatal("granted permissions should be an empty slice, not nil")
	}
	if len(updated.State.GrantedPermissions) != 0 {
		t.Errorf("granted = %v", updated.State.GrantedPermissions)
	}
}

func TestRegistryKeepsWorkspaceAcrossReinstall(t *testing.T) {
	dir := t.TempDir()
	manifest := `{
		"id": "note-ai.demo",
		"name": "演示插件",
		"version": "1.0.0",
		"permissions": ["sessions.read"],
		"contributes": {"settings": [{"key": "limit", "type": "number", "title": "上限", "default": 10}]},
		"runtime": {"entry": "bin/dummy"}
	}`
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": manifest,
		"bin/dummy":   "#!/bin/sh\n",
	})

	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Install(archive, InstallOptions{Owner: "local"}); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := registry.SetPermissions("note-ai.demo", []string{"sessions.read"}); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.UpdateSettings("note-ai.demo", map[string]any{"limit": 20}); err != nil {
		t.Fatal(err)
	}
	dataFile := filepath.Join(dir, "workspaces", "note-ai.demo", "data", "notes.json")
	if err := os.MkdirAll(filepath.Dir(dataFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataFile, []byte(`{"kept":true}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 升级/重装只替换插件包，工作区里的授权、设置与用户数据都必须原样保留。
	if _, err := registry.Install(archive, InstallOptions{Owner: "local"}); err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	item, err := registry.Get("note-ai.demo")
	if err != nil {
		t.Fatal(err)
	}
	if !item.HasPermission("sessions.read") {
		t.Error("reinstall should keep granted permissions")
	}
	if item.Settings()["limit"] != 20 {
		t.Errorf("reinstall should keep settings, got %v", item.Settings()["limit"])
	}
	if _, err := os.Stat(dataFile); err != nil {
		t.Errorf("reinstall should keep user data in workspace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(item.RootDir, "data")); !os.IsNotExist(err) {
		t.Error("plugin package should not contain a data directory")
	}
}

func TestRegistryMigratesLegacyStateAndData(t *testing.T) {
	dir := t.TempDir()
	pluginRoot := filepath.Join(dir, "plugins", "note-ai.demo")
	if err := os.MkdirAll(filepath.Join(pluginRoot, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginRoot, "plugin.json"), []byte(`{
		"id": "note-ai.demo",
		"name": "演示插件",
		"version": "1.0.0",
		"runtime": {"entry": "bin/dummy"}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyState := State{
		ID:                 "note-ai.demo",
		Enabled:            true,
		GrantedPermissions: []string{"sessions.read"},
		Settings:           map[string]any{"limit": 30},
	}
	if err := writeState(pluginRoot, legacyState); err != nil {
		t.Fatal(err)
	}

	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	item, err := registry.Get("note-ai.demo")
	if err != nil {
		t.Fatal(err)
	}
	if item.WorkspaceDir != filepath.Join(dir, "workspaces", "note-ai.demo") {
		t.Errorf("workspace = %q", item.WorkspaceDir)
	}
	if !item.HasPermission("sessions.read") {
		t.Error("legacy granted permissions should survive migration")
	}
	if item.Settings()["limit"] != float64(30) {
		t.Errorf("legacy settings should survive migration, got %v", item.Settings())
	}
	if _, err := os.Stat(filepath.Join(pluginRoot, stateFileName)); !os.IsNotExist(err) {
		t.Error("legacy state.json should be moved out of the plugin package")
	}
}

func TestBuildPluginViewEmitsEmptyArraysForNullFields(t *testing.T) {
	item := Installed{
		Manifest: Manifest{ID: "note-ai.demo", Name: "演示插件", Version: "1.0.0"},
	}
	payload, err := json.Marshal(buildPluginView(item, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"permissions", "granted_permissions", "views", "commands", "settings"} {
		if strings.Contains(string(payload), `"`+field+`":null`) {
			t.Errorf("%s should serialize as [] instead of null: %s", field, payload)
		}
	}
}

func TestRegistryNeutralizesPathTraversalArchive(t *testing.T) {
	dir := t.TempDir()
	archive := writeTestArchive(t, map[string]string{
		"../escape.txt": "bad",
		"plugin.json":   `{"id": "note-ai.demo", "name": "演示", "version": "1.0.0", "runtime": {"entry": "bin/dummy"}}`,
		"bin/dummy":     "#!/bin/sh\n",
	})

	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Install(archive, InstallOptions{Owner: "local"}); err != nil {
		t.Fatalf("install: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "escape.txt")); err == nil {
		t.Fatal("archive entry escaped the plugin directory")
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", "note-ai.demo", "escape.txt")); err != nil {
		t.Errorf("sanitized entry should stay inside plugin root: %v", err)
	}
}

func TestSupervisorStartsSidecarAndBridgeServesSessions(t *testing.T) {
	dir := t.TempDir()
	pluginRoot := filepath.Join(dir, "plugins", "note-ai.demo")
	if err := os.MkdirAll(filepath.Join(pluginRoot, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	manifestRaw := `{
		"id": "note-ai.demo",
		"name": "演示插件",
		"version": "1.0.0",
		"permissions": ["sessions.read", "llm.complete"],
		"runtime": {"transport": "tcp", "entry": "bin/sidecar"},
		"contributes": {"settings": [{"key": "rewrite_max_tokens", "type": "number", "title": "上限", "default": 1600}]}
	}`
	if err := os.WriteFile(filepath.Join(pluginRoot, "plugin.json"), []byte(manifestRaw), 0o644); err != nil {
		t.Fatal(err)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	sidecarBytes, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginRoot, "bin", "sidecar"), sidecarBytes, 0o755); err != nil {
		t.Fatal(err)
	}

	state := State{
		ID:                 "note-ai.demo",
		Owner:              "local",
		Enabled:            true,
		GrantedPermissions: []string{"sessions.read", "llm.complete"},
		Settings:           map[string]any{},
	}
	if err := writeState(pluginRoot, state); err != nil {
		t.Fatal(err)
	}

	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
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
	messages := []model.ChatMessage{
		model.NewChatMessage("user", "帮我整理一篇稿件"),
		model.NewChatMessage("assistant", "好的，先看提纲"),
	}
	if _, err := sessions.Save("session-1", messages, &title, &owner, &updatedAt); err != nil {
		t.Fatal(err)
	}

	supervisor := NewSupervisor(registry, "1.0.0")
	bridge := NewBridge(BridgeDeps{
		HostVersion: "1.0.0",
		Locale:      "zh-CN",
		Sessions:    sessions,
		Topics:      topics,
		LLM:         func() llm.Client { return stubClient{reply: "改稿结果"} },
		DataDir:     dir,
	}, registry, supervisor)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	runtime, err := supervisor.Start(ctx, "note-ai.demo", owner)
	if err != nil {
		t.Fatalf("start plugin: %v", err)
	}
	defer supervisor.Shutdown()

	if runtime.Transport != TransportTCP {
		t.Errorf("transport = %q, want %q", runtime.Transport, TransportTCP)
	}

	mux := http.NewServeMux()
	bridge.Register(mux)
	server := &http.Server{Handler: mux, Addr: "127.0.0.1:0"}
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	baseURL := "http://" + listener.Addr().String()

	t.Run("缺少插件凭证返回 401", func(t *testing.T) {
		response, err := http.Get(baseURL + "/plugin-bridge/v1/context")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", response.StatusCode)
		}
	})

	t.Run("凭证正确时返回上下文", func(t *testing.T) {
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/context", nil)
		request.Header.Set("X-Plugin-Id", "note-ai.demo")
		request.Header.Set("X-Plugin-Token", runtime.Token)
		request.Header.Set("X-Note-AI-Owner", owner)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", response.StatusCode)
		}
		var payload bridgeContext
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.PluginID != "note-ai.demo" {
			t.Errorf("plugin id = %q", payload.PluginID)
		}
		if payload.Owner != owner {
			t.Errorf("owner = %q", payload.Owner)
		}
	})

	t.Run("会话列表按 owner 过滤", func(t *testing.T) {
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/sessions", nil)
		request.Header.Set("X-Plugin-Id", "note-ai.demo")
		request.Header.Set("X-Plugin-Token", runtime.Token)
		request.Header.Set("X-Note-AI-Owner", owner)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", response.StatusCode)
		}
		var payload struct {
			Sessions []model.SessionSummary `json:"sessions"`
		}
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Sessions) != 1 {
			t.Fatalf("sessions = %d, want 1", len(payload.Sessions))
		}
		if payload.Sessions[0].SessionID != "session-1" {
			t.Errorf("session id = %q", payload.Sessions[0].SessionID)
		}
	})

	t.Run("伪造 owner 头被拒绝", func(t *testing.T) {
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/sessions/session-1/messages", nil)
		request.Header.Set("X-Plugin-Id", "note-ai.demo")
		request.Header.Set("X-Plugin-Token", runtime.Token)
		request.Header.Set("X-Note-AI-Owner", "someone-else")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		// owner 以安装态为准，头里写别人等于冒用身份，必须直接拒绝。
		if response.StatusCode != http.StatusForbidden {
			t.Errorf("status = %d, want 403", response.StatusCode)
		}
	})

	t.Run("省略 owner 头时按安装态放行", func(t *testing.T) {
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/sessions/session-1/messages", nil)
		request.Header.Set("X-Plugin-Id", "note-ai.demo")
		request.Header.Set("X-Plugin-Token", runtime.Token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", response.StatusCode)
		}
		var payload struct {
			Messages []model.ChatMessage `json:"messages"`
		}
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Messages) != 2 {
			t.Errorf("messages = %d, want 2", len(payload.Messages))
		}
	})

	t.Run("消息端点返回 seq 与翻页游标", func(t *testing.T) {
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/sessions/session-1/messages", nil)
		request.Header.Set("X-Plugin-Id", "note-ai.demo")
		request.Header.Set("X-Plugin-Token", runtime.Token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", response.StatusCode)
		}
		var payload struct {
			Messages   []store.SeqMessage `json:"messages"`
			NextBefore int64              `json:"next_before"`
			HasMore    bool               `json:"has_more"`
		}
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Messages) != 2 {
			t.Fatalf("messages = %d, want 2", len(payload.Messages))
		}
		if payload.Messages[0].Seq != 1 || payload.Messages[1].Seq != 2 {
			t.Errorf("seq should ascend from 1, got %+v", payload.Messages)
		}
		// 两条消息一次取完，没有更早的分页。
		if payload.HasMore || payload.NextBefore != 0 {
			t.Errorf("hasMore=%v nextBefore=%d, want false/0", payload.HasMore, payload.NextBefore)
		}
	})

	t.Run("before 游标能取到更早的消息", func(t *testing.T) {
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/sessions/session-1/messages?before=2&limit=1", nil)
		request.Header.Set("X-Plugin-Id", "note-ai.demo")
		request.Header.Set("X-Plugin-Token", runtime.Token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", response.StatusCode)
		}
		var payload struct {
			Messages   []store.SeqMessage `json:"messages"`
			NextBefore int64              `json:"next_before"`
			HasMore    bool               `json:"has_more"`
		}
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		// before 是含上界：seq <= 2 中最新的一条是 seq 2。
		if len(payload.Messages) != 1 || payload.Messages[0].Seq != 2 {
			t.Fatalf("before=2 should yield seq 2, got %+v", payload.Messages)
		}
		// 还有 seq 1 未取，游标回退到 1。
		if !payload.HasMore || payload.NextBefore != 1 {
			t.Errorf("hasMore=%v nextBefore=%d, want true/1", payload.HasMore, payload.NextBefore)
		}

		next, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/sessions/session-1/messages?before=1&limit=1", nil)
		next.Header.Set("X-Plugin-Id", "note-ai.demo")
		next.Header.Set("X-Plugin-Token", runtime.Token)
		nextResponse, err := http.DefaultClient.Do(next)
		if err != nil {
			t.Fatal(err)
		}
		defer nextResponse.Body.Close()
		if nextResponse.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", nextResponse.StatusCode)
		}
		var lastPage struct {
			Messages   []store.SeqMessage `json:"messages"`
			NextBefore int64              `json:"next_before"`
			HasMore    bool               `json:"has_more"`
		}
		if err := json.NewDecoder(nextResponse.Body).Decode(&lastPage); err != nil {
			t.Fatal(err)
		}
		if len(lastPage.Messages) != 1 || lastPage.Messages[0].Seq != 1 {
			t.Fatalf("before=1 should yield seq 1, got %+v", lastPage.Messages)
		}
		if lastPage.HasMore || lastPage.NextBefore != 0 {
			t.Errorf("hasMore=%v nextBefore=%d, want false/0", lastPage.HasMore, lastPage.NextBefore)
		}
	})

	t.Run("before 非法返回 400", func(t *testing.T) {
		for _, cursor := range []string{"abc", "-1"} {
			request, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/sessions/session-1/messages?before="+cursor, nil)
			request.Header.Set("X-Plugin-Id", "note-ai.demo")
			request.Header.Set("X-Plugin-Token", runtime.Token)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(response.Body)
			response.Body.Close()
			if response.StatusCode != http.StatusBadRequest {
				t.Errorf("before=%s status = %d, want 400", cursor, response.StatusCode)
			}
			if !strings.Contains(string(raw), "before") {
				t.Errorf("before=%s body = %s", cursor, raw)
			}
		}
	})

	t.Run("撤销授权后运行中的侧车立即 403", func(t *testing.T) {
		if _, err := registry.SetPermissions("note-ai.demo", []string{"llm.complete"}); err != nil {
			t.Fatal(err)
		}
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/sessions/session-1/messages", nil)
		request.Header.Set("X-Plugin-Id", "note-ai.demo")
		request.Header.Set("X-Plugin-Token", runtime.Token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		// 权限每次请求都从安装态重读，撤销无需重启侧车。
		if response.StatusCode != http.StatusForbidden {
			t.Errorf("status = %d, want 403", response.StatusCode)
		}
		raw, _ := io.ReadAll(response.Body)
		if !strings.Contains(string(raw), "missing permission: sessions.read") {
			t.Errorf("body = %s", raw)
		}
		if _, err := registry.SetPermissions("note-ai.demo", []string{"sessions.read", "llm.complete"}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("LLM 网关返回补全结果", func(t *testing.T) {
		body := strings.NewReader(`{"messages":[{"role":"user","content":"改写这一段"}]}`)
		request, _ := http.NewRequest(http.MethodPost, baseURL+"/plugin-bridge/v1/llm/complete", body)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Plugin-Id", "note-ai.demo")
		request.Header.Set("X-Plugin-Token", runtime.Token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", response.StatusCode)
		}
		var payload struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.Content != "改稿结果" {
			t.Errorf("content = %q", payload.Content)
		}
	})

	t.Run("未授予的权限端点一律 403", func(t *testing.T) {
		for _, path := range []string{"/plugin-bridge/v1/llm/models", "/plugin-bridge/v1/host/info"} {
			request, _ := http.NewRequest(http.MethodGet, baseURL+path, nil)
			request.Header.Set("X-Plugin-Id", "note-ai.demo")
			request.Header.Set("X-Plugin-Token", runtime.Token)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != http.StatusForbidden {
				t.Errorf("%s status = %d, want 403", path, response.StatusCode)
			}
		}
	})
}

func TestBridgeServesModelsAndHostInfo(t *testing.T) {
	dir := t.TempDir()
	pluginRoot := filepath.Join(dir, "plugins", "note-ai.demo")
	if err := os.MkdirAll(filepath.Join(pluginRoot, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestRaw := `{
		"id": "note-ai.demo",
		"name": "演示插件",
		"version": "1.0.0",
		"permissions": ["llm.models", "host.info"],
		"runtime": {"transport": "tcp", "entry": "bin/sidecar"}
	}`
	if err := os.WriteFile(filepath.Join(pluginRoot, "plugin.json"), []byte(manifestRaw), 0o644); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	sidecarBytes, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginRoot, "bin", "sidecar"), sidecarBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeState(pluginRoot, State{
		ID:                 "note-ai.demo",
		Owner:              "local",
		Enabled:            true,
		GrantedPermissions: []string{"llm.models", "host.info"},
		Settings:           map[string]any{},
	}); err != nil {
		t.Fatal(err)
	}

	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	audit := NewAuditLog(dir)
	bridge := NewBridge(BridgeDeps{
		HostVersion: "1.0.0",
		Locale:      "zh-CN",
		Models:      func() ([]string, error) { return []string{"model-a", "model-b"}, nil },
		DataDir:     dir,
		Audit:       audit,
	}, registry, supervisor)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	runtime, err := supervisor.Start(ctx, "note-ai.demo", "local")
	if err != nil {
		t.Fatalf("start plugin: %v", err)
	}
	defer supervisor.Shutdown()

	mux := http.NewServeMux()
	bridge.Register(mux)
	server := &http.Server{Handler: mux, Addr: "127.0.0.1:0"}
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	baseURL := "http://" + listener.Addr().String()

	t.Run("模型列表只返回模型名", func(t *testing.T) {
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/llm/models", nil)
		request.Header.Set("X-Plugin-Id", "note-ai.demo")
		request.Header.Set("X-Plugin-Token", runtime.Token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", response.StatusCode)
		}
		var payload struct {
			Models []string `json:"models"`
		}
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Models) != 2 || payload.Models[0] != "model-a" {
			t.Errorf("models = %v", payload.Models)
		}
	})

	t.Run("宿主信息不含敏感字段", func(t *testing.T) {
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/plugin-bridge/v1/host/info", nil)
		request.Header.Set("X-Plugin-Id", "note-ai.demo")
		request.Header.Set("X-Plugin-Token", runtime.Token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", response.StatusCode)
		}
		raw, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), dir) || strings.Contains(string(raw), "api_key") {
			t.Errorf("host info leaked sensitive field: %s", raw)
		}
		var payload hostInfo
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.HostVersion != "1.0.0" || payload.PluginID != "note-ai.demo" {
			t.Errorf("host info = %+v", payload)
		}
	})
}

func TestPermissionChangeWritesAudit(t *testing.T) {
	dir := t.TempDir()
	pluginRoot := filepath.Join(dir, "plugins", "note-ai.demo")
	if err := os.MkdirAll(filepath.Join(pluginRoot, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestRaw := `{
		"id": "note-ai.demo",
		"name": "演示插件",
		"version": "1.0.0",
		"permissions": ["sessions.read", "llm.models"],
		"runtime": {"entry": "bin/sidecar"}
	}`
	if err := os.WriteFile(filepath.Join(pluginRoot, "plugin.json"), []byte(manifestRaw), 0o644); err != nil {
		t.Fatal(err)
	}
	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}

	supervisor := NewSupervisor(registry, "1.0.0")
	audit := NewAuditLog(dir)
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })
	api.SetAudit(audit)

	body := strings.NewReader(`{"permissions":["llm.models"]}`)
	request, _ := http.NewRequest(http.MethodPost, "/api/plugins/note-ai.demo/permissions", body)
	request.Header.Set("Content-Type", "application/json")
	recorder := newRecorder()
	api.handlePlugin(recorder, request)
	if recorder.status != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.status)
	}

	entries := audit.List("note-ai.demo", 10)
	if len(entries) != 1 || entries[0].Action != AuditActionGrant || entries[0].Permission != "llm.models" {
		t.Fatalf("entries = %+v", entries)
	}

	body = strings.NewReader(`{"permissions":[]}`)
	request, _ = http.NewRequest(http.MethodPost, "/api/plugins/note-ai.demo/permissions", body)
	request.Header.Set("Content-Type", "application/json")
	recorder = newRecorder()
	api.handlePlugin(recorder, request)
	if recorder.status != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.status)
	}
	entries = audit.List("note-ai.demo", 10)
	if len(entries) != 2 || entries[0].Action != AuditActionRevoke || entries[0].Permission != "llm.models" {
		t.Fatalf("entries = %+v", entries)
	}

	auditRequest, _ := http.NewRequest(http.MethodGet, "/api/plugins/note-ai.demo/audit", nil)
	recorder = newRecorder()
	api.handlePlugin(recorder, auditRequest)
	if recorder.status != http.StatusOK {
		t.Fatalf("audit status = %d, want 200", recorder.status)
	}
	if !strings.Contains(string(recorder.body), "revoke") {
		t.Errorf("audit payload = %s", recorder.body)
	}

	audit.Record(AuditEntry{
		PluginID:   "note-ai.demo",
		Action:     AuditActionCall,
		Permission: "llm.complete",
	})
	recorder = newRecorder()
	api.handlePlugin(recorder, auditRequest)
	var payload struct {
		Calls map[string]int `json:"calls"`
	}
	if err := json.Unmarshal(recorder.body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Calls["llm.complete"] != 1 {
		t.Errorf("calls = %+v", payload.Calls)
	}

	missing, _ := http.NewRequest(http.MethodGet, "/api/plugins/note-ai.missing/audit", nil)
	recorder = newRecorder()
	api.handlePlugin(recorder, missing)
	if recorder.status != http.StatusNotFound {
		t.Errorf("missing plugin audit status = %d, want 404", recorder.status)
	}
}

func TestBridgeRejectsMissingCredentials(t *testing.T) {
	dir := t.TempDir()
	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	bridge := NewBridge(BridgeDeps{HostVersion: "1.0.0", DataDir: dir}, registry, supervisor)

	request, _ := http.NewRequest(http.MethodGet, "/plugin-bridge/v1/context", nil)
	request.Header.Set("X-Plugin-Id", "note-ai.demo")
	request.Header.Set("X-Plugin-Token", "whatever")
	recorder := newRecorder()
	bridge.handleContext(recorder, request)
	if recorder.status != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", recorder.status)
	}
}

func TestAPIInstallFromUpload(t *testing.T) {
	dir := t.TempDir()
	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })

	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.demo",
			"name": "演示插件",
			"version": "1.0.0",
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})

	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("package", "demo.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	request, _ := http.NewRequest(http.MethodPost, "/api/plugins", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := newRecorder()
	api.handlePlugins(recorder, request)

	if recorder.status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.status, recorder.body)
	}
	if _, err := registry.Get("note-ai.demo"); err != nil {
		t.Fatalf("plugin should be installed from upload: %v", err)
	}
}

func TestAPIInstallFromUploadRejectsMissingField(t *testing.T) {
	dir := t.TempDir()
	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodPost, "/api/plugins", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := newRecorder()
	api.handlePlugins(recorder, request)

	if recorder.status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", recorder.status)
	}
}

func TestAPIInstallFromURLChecksTrustMark(t *testing.T) {
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.url-demo",
			"name": "地址安装插件",
			"version": "1.0.0",
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, archive)
	}))
	defer server.Close()

	dir := t.TempDir()
	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })

	request, _ := http.NewRequest(http.MethodPost, "/api/plugins?url="+url.QueryEscape(server.URL), nil)
	recorder := newRecorder()
	api.handlePlugins(recorder, request)

	if recorder.status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.status, recorder.body)
	}
	item, err := registry.Get("note-ai.url-demo")
	if err != nil {
		t.Fatalf("plugin should be installed from url: %v", err)
	}
	if item.State.Trust != TrustUnverified {
		t.Errorf("trust = %q, want %q", item.State.Trust, TrustUnverified)
	}
	if item.State.Source != server.URL {
		t.Errorf("source = %q, want %q", item.State.Source, server.URL)
	}
}

func TestAPIInstallFromCenterRejectsChecksumMismatch(t *testing.T) {
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.center-demo",
			"name": "中心插件",
			"version": "1.0.0",
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})
	packageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, archive)
	}))
	defer packageServer.Close()

	entry := catalogEntry{
		ID:             "note-ai.center-demo",
		Name:           "中心插件",
		Version:        "1.0.0",
		DownloadURL:    packageServer.URL,
		DownloadSHA256: "deadbeef",
		MinHostVersion: "0.1.0",
	}
	publicKey, privateKey := newTestSigningKey(t)
	entry.Signature = signCatalogEntry(t, privateKey, entry)

	centerServer := newCatalogServer(t, entry)
	defer centerServer.Close()

	dir := t.TempDir()
	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })
	api.SetPluginCenter(centerServer.URL)
	api.SetPluginCenterPubKey(publicKey)

	request, _ := http.NewRequest(http.MethodPost, "/api/plugins?center=1&id=note-ai.center-demo", nil)
	recorder := newRecorder()
	api.handlePlugins(recorder, request)

	if recorder.status == http.StatusOK {
		t.Fatalf("checksum mismatch must be rejected, body = %s", recorder.body)
	}
	if _, err := registry.Get("note-ai.center-demo"); err == nil {
		t.Error("plugin must not be installed when checksum mismatches")
	}
}

func TestAPIInstallFromCenterMarksVerified(t *testing.T) {
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.center-ok",
			"name": "中心插件",
			"version": "1.0.0",
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})
	digest, err := ArchiveSHA256(archive)
	if err != nil {
		t.Fatal(err)
	}
	packageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, archive)
	}))
	defer packageServer.Close()

	entry := catalogEntry{
		ID:             "note-ai.center-ok",
		Name:           "中心插件",
		Version:        "1.0.0",
		DownloadURL:    packageServer.URL,
		DownloadSHA256: digest,
		MinHostVersion: "0.1.0",
	}
	publicKey, privateKey := newTestSigningKey(t)
	entry.Signature = signCatalogEntry(t, privateKey, entry)

	centerServer := newCatalogServer(t, entry)
	defer centerServer.Close()

	dir := t.TempDir()
	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })
	api.SetPluginCenter(centerServer.URL)
	api.SetPluginCenterPubKey(publicKey)

	request, _ := http.NewRequest(http.MethodPost, "/api/plugins?center=1&id=note-ai.center-ok", nil)
	recorder := newRecorder()
	api.handlePlugins(recorder, request)

	if recorder.status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.status, recorder.body)
	}
	item, err := registry.Get("note-ai.center-ok")
	if err != nil {
		t.Fatal(err)
	}
	if item.State.Trust != TrustVerified {
		t.Errorf("trust = %q, want %q", item.State.Trust, TrustVerified)
	}
}

func TestAPICatalogReportsMissingCenter(t *testing.T) {
	dir := t.TempDir()
	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })

	request, _ := http.NewRequest(http.MethodGet, "/api/plugin-center/catalog", nil)
	recorder := newRecorder()
	api.handleCatalog(recorder, request)

	if recorder.status != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", recorder.status)
	}
}

type stubClient struct {
	reply string
}

func (s stubClient) CreateChatCompletion(messages []llm.Message, temperature float64) (string, error) {
	return s.reply, nil
}

func (s stubClient) CreateChatCompletionWithOptions(messages []llm.Message, options llm.Options) (string, error) {
	return s.reply, nil
}

type recorder struct {
	status int
	header http.Header
	body   []byte
}

func newRecorder() *recorder {
	return &recorder{status: http.StatusOK, header: http.Header{}}
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) Write(data []byte) (int, error) {
	r.body = append(r.body, data...)
	return len(data), nil
}

func (r *recorder) WriteHeader(status int) { r.status = status }

func writeTestArchive(t *testing.T, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plugin.tar.gz")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	gzipWriter := gzip.NewWriter(file)
	tarWriter := tar.NewWriter(gzipWriter)
	for name, content := range files {
		header := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(content)),
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tarWriter, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestRegistryRejectsGlobalScopeStylesheet 确认含裸选择器的插件包在安装期就被拒绝：
// 这类样式一旦注入宿主文档，会直接改写宿主 chrome 的布局与可见性，必须挡在安装之前。
func TestRegistryRejectsGlobalScopeStylesheet(t *testing.T) {
	cases := []struct {
		name  string
		style string
		want  error
	}{
		{"body", "body{display:none}", ErrStyleScope},
		{"html", "html{font-size:20px}", ErrStyleScope},
		{"universal", "*{margin:0}", ErrStyleScope},
		{"root", ":root{--accent:#000}", ErrStyleScope},
		{"scoped", ".np-plugin-root{display:flex}\n#note-ai-panel-root .x{color:red}", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archive := writeTestArchive(t, map[string]string{
				"plugin.json": `{
					"id": "note-ai.style-demo",
					"name": "样式演示",
					"version": "1.0.0",
					"contributes": {"views": [{"id": "side-nav", "title": "样式演示", "entry": "web/index.html", "styles": ["web/style.css"]}]},
					"runtime": {"entry": "bin/dummy"}
				}`,
				"web/style.css": tc.style,
				"bin/dummy":     "#!/bin/sh\n",
			})
			registry, err := NewRegistry(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			_, err = registry.Install(archive, InstallOptions{Owner: "local"})
			if tc.want == nil {
				if err != nil {
					t.Fatalf("scoped stylesheet should install, got %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func installPluginWithTrust(t *testing.T, id, permissions, trust string) (*Registry, Installed) {
	t.Helper()
	manifest := `{
		"id": "` + id + `",
		"name": "测试插件",
		"version": "1.0.0",
		"permissions": [` + permissions + `],
		"runtime": {"entry": "bin/dummy"}
	}`
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": manifest,
		"bin/dummy":   "#!/bin/sh\n",
	})
	registry, err := NewRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	installed, err := registry.Install(archive, InstallOptions{Owner: "local", Trust: trust})
	if err != nil {
		t.Fatalf("install %s: %v", id, err)
	}
	return registry, installed
}

func TestOfficialRequiresWhitelistAndVerified(t *testing.T) {
	cases := []struct {
		name        string
		id          string
		permissions string
		trust       string
		wantTrust   string
	}{
		{"白名单且 verified", "note-ai.topic-summary", `"topics.write"`, TrustVerified, TrustOfficial},
		{"白名单但 unverified", "note-ai.topic-summary", `"topics.write"`, TrustUnverified, TrustUnverified},
		{"白名单但来源为空", "note-ai.topic-summary", `"topics.write"`, "", ""},
		{"非白名单但 verified", "note-ai.other", `"sessions.read"`, TrustVerified, TrustVerified},
		{"非白名单且 unverified", "note-ai.other", `"sessions.read"`, TrustUnverified, TrustUnverified},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			_, installed := installPluginWithTrust(t, item.id, item.permissions, item.trust)
			if installed.State.Trust != item.wantTrust {
				t.Fatalf("trust = %q, want %q", installed.State.Trust, item.wantTrust)
			}
			wantOfficial := item.wantTrust == TrustOfficial
			if IsOfficial(installed.State) != wantOfficial {
				t.Fatalf("IsOfficial = %v, want %v", IsOfficial(installed.State), wantOfficial)
			}
		})
	}
}

func TestPrivilegedPermissionOnlyForOfficial(t *testing.T) {
	// 非官方插件不能声明特权能力，因此先以普通权限装上，再验证勾选特权时被丢弃。
	registry, installed := installPluginWithTrust(t, "note-ai.other", `"sessions.read"`, TrustVerified)
	updated, err := registry.SetPermissions(installed.Manifest.ID, []string{"sessions.read", "topics.write"})
	if err != nil {
		t.Fatalf("set permissions: %v", err)
	}
	if len(updated.State.GrantedPermissions) != 1 || updated.State.GrantedPermissions[0] != "sessions.read" {
		t.Fatalf("non-official plugin must not keep privileged permission, got %v", updated.State.GrantedPermissions)
	}

	officialRegistry, official := installPluginWithTrust(t, "note-ai.topic-summary", `"topics.write"`, TrustVerified)
	updated, err = officialRegistry.SetPermissions(official.Manifest.ID, []string{"topics.write"})
	if err != nil {
		t.Fatalf("set permissions: %v", err)
	}
	if len(updated.State.GrantedPermissions) != 1 || updated.State.GrantedPermissions[0] != "topics.write" {
		t.Fatalf("official plugin should keep topics.write, got %v", updated.State.GrantedPermissions)
	}
}

func TestReinstallDowngradeRevokesPrivileged(t *testing.T) {
	dir := t.TempDir()
	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"id": "note-ai.topic-summary",
		"name": "归纳插件",
		"version": "1.0.0",
		"permissions": ["topics.write"],
		"runtime": {"entry": "bin/dummy"}
	}`
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": manifest,
		"bin/dummy":   "#!/bin/sh\n",
	})
	if _, err := registry.Install(archive, InstallOptions{Owner: "local", Trust: TrustVerified}); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := registry.SetPermissions("note-ai.topic-summary", []string{"topics.write"}); err != nil {
		t.Fatalf("grant: %v", err)
	}

	// 以未验证来源重装：身份降级，已授予的特权必须立即回收。
	installed, err := registry.Install(archive, InstallOptions{Owner: "local", Trust: TrustUnverified})
	if err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	if IsOfficial(installed.State) {
		t.Fatal("unverified reinstall must lose official identity")
	}
	if len(installed.State.GrantedPermissions) != 0 {
		t.Fatalf("privileged permission must be revoked on downgrade, got %v", installed.State.GrantedPermissions)
	}
}

func TestCatalogSignaturePayloadIncludesSortedPermissions(t *testing.T) {
	entry := catalogEntry{
		ID:             "note-ai.alpha",
		Version:        "1.0.0",
		DownloadSHA256: "ABC",
		MinHostVersion: "0.1.0",
		Permissions:    []string{"llm.complete", "sessions.read"},
	}
	payload := catalogSignaturePayload(entry)
	want := "note-ai-plugin-catalog-v1\nnote-ai.alpha\n1.0.0\nabc\n0.1.0\nllm.complete,sessions.read"
	if payload != want {
		t.Fatalf("payload = %q, want %q", payload, want)
	}
}

// newTestSigningKey 生成一对 ed25519 密钥，公钥按宿主要求的 base64 形式返回。
func newTestSigningKey(t *testing.T) (string, ed25519.PrivateKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return base64.StdEncoding.EncodeToString(publicKey), privateKey
}

// signCatalogEntry 按宿主约定的规范化载荷对目录条目签名。
func signCatalogEntry(t *testing.T, privateKey ed25519.PrivateKey, entry catalogEntry) string {
	t.Helper()
	signature := ed25519.Sign(privateKey, []byte(catalogSignaturePayload(entry)))
	return base64.StdEncoding.EncodeToString(signature)
}

// newCatalogServer 启动一个只返回单条目录条目的假插件中心。
func newCatalogServer(t *testing.T, entry catalogEntry) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/plugins/catalog" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"plugins": []catalogEntry{entry},
		})
	}))
}

// newCenterAPI 构造一个已配置中心地址与公钥的 API 实例。
func newCenterAPI(t *testing.T, centerURL, publicKey string) (*Registry, *API) {
	t.Helper()
	registry, err := NewRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })
	if err := api.SetPluginCenter(centerURL); err != nil {
		t.Fatalf("set center: %v", err)
	}
	api.SetPluginCenterPubKey(publicKey)
	return registry, api
}

func TestCenterUploadForwardsMultipart(t *testing.T) {
	var gotPath, gotToken, gotContentType string
	gotFields := map[string]string{}
	centerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotToken = r.Header.Get("X-Plugin-Token")
		gotContentType = r.Header.Get("Content-Type")
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			t.Errorf("center parse multipart: %v", err)
			return
		}
		for _, name := range []string{"plugin_id", "name", "version", "download_url", "download_sha256", "description"} {
			gotFields[name] = r.FormValue(name)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "id": 42, "status": "pending"})
	}))
	defer centerServer.Close()

	_, api := newCenterAPI(t, centerServer.URL, "")
	api.SetPluginCenterSubmitToken("dev-plugin-token")

	fields := map[string]string{
		"plugin_id":       "com.example.upload",
		"name":            "上传插件",
		"version":         "1.0.0",
		"download_url":    "https://example.com/plugin.nap",
		"download_sha256": "03ba204e50d126e4674c005e04d82e84c21366780af1f43bd54a37816b6ab340",
		"description":     "演示插件",
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	request, _ := http.NewRequest(http.MethodPost, "/api/plugin-center/upload", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := newRecorder()
	api.handleCenterUpload(recorder, request)

	if recorder.status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.status, recorder.body)
	}
	if gotPath != "/api/plugins/submit" {
		t.Errorf("center path = %q, want /api/plugins/submit", gotPath)
	}
	if gotToken != "dev-plugin-token" {
		t.Errorf("center token = %q, want dev-plugin-token", gotToken)
	}
	for name, want := range fields {
		if gotFields[name] != want {
			t.Errorf("center field %s = %q, want %q", name, gotFields[name], want)
		}
	}
	if !bytes.Contains(recorder.body, []byte(`"status":"pending"`)) {
		t.Errorf("response body = %s, want passthrough JSON with status", recorder.body)
	}
	if gotContentType == "" || !strings.HasPrefix(gotContentType, "multipart/form-data") {
		t.Errorf("center content-type = %q, want multipart/form-data", gotContentType)
	}
}

func TestCenterUploadRequiresCenterConfig(t *testing.T) {
	registry, err := NewRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("name", "x"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodPost, "/api/plugin-center/upload", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := newRecorder()
	api.handleCenterUpload(recorder, request)

	if recorder.status != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", recorder.status)
	}
}

func TestCenterInstallRejectsManifestIDMismatch(t *testing.T) {
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.beta",
			"name": "冒名插件",
			"version": "1.0.0",
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})
	digest, err := ArchiveSHA256(archive)
	if err != nil {
		t.Fatal(err)
	}
	packageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, archive)
	}))
	defer packageServer.Close()

	entry := catalogEntry{
		ID:             "note-ai.alpha",
		Name:           "正常插件",
		Version:        "1.0.0",
		DownloadURL:    packageServer.URL,
		DownloadSHA256: digest,
		MinHostVersion: "0.1.0",
	}
	publicKey, privateKey := newTestSigningKey(t)
	entry.Signature = signCatalogEntry(t, privateKey, entry)
	centerServer := newCatalogServer(t, entry)
	defer centerServer.Close()

	registry, api := newCenterAPI(t, centerServer.URL, publicKey)
	request, _ := http.NewRequest(http.MethodPost, "/api/plugins?center=1&id=note-ai.alpha", nil)
	recorder := newRecorder()
	api.handlePlugins(recorder, request)

	if recorder.status == http.StatusOK {
		t.Fatalf("id mismatch must be rejected, body = %s", recorder.body)
	}
	for _, id := range []string{"note-ai.alpha", "note-ai.beta"} {
		if _, err := registry.Get(id); err == nil {
			t.Errorf("%s must not be installed when ids mismatch", id)
		}
	}
}

func TestCenterInstallRejectsManifestVersionMismatch(t *testing.T) {
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.alpha",
			"name": "插件",
			"version": "2.0.0",
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})
	digest, err := ArchiveSHA256(archive)
	if err != nil {
		t.Fatal(err)
	}
	packageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, archive)
	}))
	defer packageServer.Close()

	entry := catalogEntry{
		ID:             "note-ai.alpha",
		Name:           "插件",
		Version:        "1.0.0",
		DownloadURL:    packageServer.URL,
		DownloadSHA256: digest,
		MinHostVersion: "0.1.0",
	}
	publicKey, privateKey := newTestSigningKey(t)
	entry.Signature = signCatalogEntry(t, privateKey, entry)
	centerServer := newCatalogServer(t, entry)
	defer centerServer.Close()

	registry, api := newCenterAPI(t, centerServer.URL, publicKey)
	request, _ := http.NewRequest(http.MethodPost, "/api/plugins?center=1&id=note-ai.alpha", nil)
	recorder := newRecorder()
	api.handlePlugins(recorder, request)

	if recorder.status == http.StatusOK {
		t.Fatalf("version mismatch must be rejected, body = %s", recorder.body)
	}
	if _, err := registry.Get("note-ai.alpha"); err == nil {
		t.Error("plugin must not be installed when versions mismatch")
	}
}

func TestCenterInstallRejectsTamperedCatalogSignature(t *testing.T) {
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.alpha",
			"name": "插件",
			"version": "1.0.0",
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})
	realDigest, err := ArchiveSHA256(archive)
	if err != nil {
		t.Fatal(err)
	}
	packageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, archive)
	}))
	defer packageServer.Close()

	entry := catalogEntry{
		ID:             "note-ai.alpha",
		Name:           "插件",
		Version:        "1.0.0",
		DownloadURL:    packageServer.URL,
		DownloadSHA256: realDigest,
		MinHostVersion: "0.1.0",
	}
	publicKey, privateKey := newTestSigningKey(t)
	entry.Signature = signCatalogEntry(t, privateKey, entry)
	// 签名生成后篡改摘要：中心被攻破也无法重签，必须被验签拦下。
	entry.DownloadSHA256 = "tampered-digest"
	centerServer := newCatalogServer(t, entry)
	defer centerServer.Close()

	registry, api := newCenterAPI(t, centerServer.URL, publicKey)
	request, _ := http.NewRequest(http.MethodPost, "/api/plugins?center=1&id=note-ai.alpha", nil)
	recorder := newRecorder()
	api.handlePlugins(recorder, request)

	if recorder.status == http.StatusOK {
		t.Fatalf("tampered signature must be rejected, body = %s", recorder.body)
	}
	if _, err := registry.Get("note-ai.alpha"); err == nil {
		t.Error("plugin must not be installed when signature does not match")
	}
}

func TestCenterInstallRejectsMissingSignature(t *testing.T) {
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.alpha",
			"name": "插件",
			"version": "1.0.0",
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})
	digest, err := ArchiveSHA256(archive)
	if err != nil {
		t.Fatal(err)
	}
	packageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, archive)
	}))
	defer packageServer.Close()

	entry := catalogEntry{
		ID:             "note-ai.alpha",
		Name:           "插件",
		Version:        "1.0.0",
		DownloadURL:    packageServer.URL,
		DownloadSHA256: digest,
		MinHostVersion: "0.1.0",
	}
	publicKey, _ := newTestSigningKey(t)
	centerServer := newCatalogServer(t, entry)
	defer centerServer.Close()

	registry, api := newCenterAPI(t, centerServer.URL, publicKey)
	request, _ := http.NewRequest(http.MethodPost, "/api/plugins?center=1&id=note-ai.alpha", nil)
	recorder := newRecorder()
	api.handlePlugins(recorder, request)

	if recorder.status == http.StatusOK {
		t.Fatalf("missing signature must be rejected, body = %s", recorder.body)
	}
	if _, err := registry.Get("note-ai.alpha"); err == nil {
		t.Error("plugin must not be installed without signature")
	}
}

func TestCenterInstallRejectsMissingPublicKey(t *testing.T) {
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": `{
			"id": "note-ai.alpha",
			"name": "插件",
			"version": "1.0.0",
			"runtime": {"entry": "bin/dummy"}
		}`,
		"bin/dummy": "#!/bin/sh\n",
	})
	digest, err := ArchiveSHA256(archive)
	if err != nil {
		t.Fatal(err)
	}
	packageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, archive)
	}))
	defer packageServer.Close()

	entry := catalogEntry{
		ID:             "note-ai.alpha",
		Name:           "插件",
		Version:        "1.0.0",
		DownloadURL:    packageServer.URL,
		DownloadSHA256: digest,
		MinHostVersion: "0.1.0",
	}
	_, privateKey := newTestSigningKey(t)
	entry.Signature = signCatalogEntry(t, privateKey, entry)
	centerServer := newCatalogServer(t, entry)
	defer centerServer.Close()

	// fail closed：没配公钥就不能证明条目出自中心，一律拒绝而不是跳过验签。
	registry, api := newCenterAPI(t, centerServer.URL, "")
	request, _ := http.NewRequest(http.MethodPost, "/api/plugins?center=1&id=note-ai.alpha", nil)
	recorder := newRecorder()
	api.handlePlugins(recorder, request)

	if recorder.status == http.StatusOK {
		t.Fatalf("missing public key must be rejected, body = %s", recorder.body)
	}
	if _, err := registry.Get("note-ai.alpha"); err == nil {
		t.Error("plugin must not be installed without a public key")
	}
}

func TestSetPluginCenterRequiresHTTPS(t *testing.T) {
	registry, err := NewRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })

	if err := api.SetPluginCenter("http://plugins.example.com"); err == nil {
		t.Fatal("plain http center must be rejected")
	}
	if api.centerURL != "" {
		t.Fatalf("center url must be cleared after rejection, got %q", api.centerURL)
	}
	request, _ := http.NewRequest(http.MethodGet, "/api/plugin-center/catalog", nil)
	recorder := newRecorder()
	api.handleCatalog(recorder, request)
	if recorder.status != http.StatusServiceUnavailable {
		t.Errorf("catalog status = %d, want 503 after insecure center rejected", recorder.status)
	}

	if err := api.SetPluginCenter("https://plugins.example.com"); err != nil {
		t.Errorf("https center should be accepted, got %v", err)
	}
	if err := api.SetPluginCenter("http://127.0.0.1:8080"); err != nil {
		t.Errorf("loopback http center should be accepted, got %v", err)
	}
	if err := api.SetPluginCenter("http://localhost:8080"); err != nil {
		t.Errorf("localhost http center should be accepted, got %v", err)
	}
}

func TestOfficialPluginCannotDeclareUnlistedPrivilegedPermission(t *testing.T) {
	// 特权能力按「插件 + 能力」粒度授予，而不是「是官方插件就全给」：
	// 即使具备官方身份，只要该能力没写进白名单为它列出的那几项，也必须被剔除。
	kept := stripPrivilegedFor("note-ai.topic-summary", true, []string{"sessions.read", "topics.write"})
	if len(kept) != 2 || kept[1] != "topics.write" {
		t.Fatalf("whitelisted privileged permission must be kept, got %v", kept)
	}

	kept = stripPrivilegedFor("note-ai.unknown-official", true, []string{"sessions.read", "topics.write"})
	if len(kept) != 1 || kept[0] != "sessions.read" {
		t.Fatalf("privileged permission not listed for this plugin must be dropped, got %v", kept)
	}

	if err := verifyPrivilegedDeclarations(Manifest{ID: "note-ai.unknown-official", Permissions: []string{"topics.write"}}); !errors.Is(err, ErrPrivilegedPermission) {
		t.Fatalf("declaring a permission outside the plugin's whitelist must be rejected, got %v", err)
	}
	if err := verifyPrivilegedDeclarations(Manifest{ID: "note-ai.topic-summary", Permissions: []string{"topics.write"}}); err != nil {
		t.Fatalf("declaring a whitelisted permission must be accepted, got %v", err)
	}
}

func TestNonOfficialPluginCannotDeclarePrivilegedPermission(t *testing.T) {
	registry, err := NewRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"id": "note-ai.other",
		"name": "第三方插件",
		"version": "1.0.0",
		"permissions": ["topics.write"],
		"runtime": {"entry": "bin/dummy"}
	}`
	archive := writeTestArchive(t, map[string]string{
		"plugin.json": manifest,
		"bin/dummy":   "#!/bin/sh\n",
	})
	if _, err := registry.Install(archive, InstallOptions{Owner: "local", Trust: TrustVerified}); !errors.Is(err, ErrPrivilegedPermission) {
		t.Fatalf("non-official plugin declaring privileged permission must be rejected, got %v", err)
	}
	if _, err := registry.Get("note-ai.other"); err == nil {
		t.Error("plugin must not be installed when it declares a privileged permission")
	}
}

func TestRestartRunningAfterInstallRestartsSidecar(t *testing.T) {
	dir := t.TempDir()
	pluginRoot := filepath.Join(dir, "plugins", "note-ai.demo")
	if err := os.MkdirAll(filepath.Join(pluginRoot, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestRaw := `{
		"id": "note-ai.demo",
		"name": "演示插件",
		"version": "1.0.0",
		"runtime": {"transport": "tcp", "entry": "bin/sidecar"}
	}`
	if err := os.WriteFile(filepath.Join(pluginRoot, "plugin.json"), []byte(manifestRaw), 0o644); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	sidecarBytes, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginRoot, "bin", "sidecar"), sidecarBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeState(pluginRoot, State{ID: "note-ai.demo", Owner: "local", Enabled: true, Settings: map[string]any{}}); err != nil {
		t.Fatal(err)
	}

	registry, err := NewRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	first, err := supervisor.Start(ctx, "note-ai.demo", "local")
	if err != nil {
		t.Fatalf("start plugin: %v", err)
	}
	defer supervisor.Shutdown()

	api.restartRunningAfterInstall(ctx, "note-ai.demo", "local")

	second, running := supervisor.Get("note-ai.demo")
	if !running {
		t.Fatalf("sidecar should be running after restart")
	}
	if second == first {
		t.Fatalf("sidecar should be restarted as a new runtime, got the same instance")
	}
	if first.cmd != nil && first.cmd.Process != nil && second.cmd != nil && second.cmd.Process != nil &&
		first.cmd.Process.Pid == second.cmd.Process.Pid {
		t.Fatalf("sidecar process should be restarted, pid unchanged: %d", first.cmd.Process.Pid)
	}
}

func TestRestartRunningAfterInstallNoopWhenNotRunning(t *testing.T) {
	registry, err := NewRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(registry, "1.0.0")
	api := NewAPI(registry, supervisor, func(*http.Request) string { return "local" })

	api.restartRunningAfterInstall(context.Background(), "note-ai.not-running", "local")

	if _, running := supervisor.Get("note-ai.not-running"); running {
		t.Fatalf("sidecar must not be started when it was not running before install")
	}
}