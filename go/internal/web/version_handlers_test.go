package web

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"noteai/internal/config"
	"noteai/internal/update"
	"noteai/internal/version"
)

func useVersion(t *testing.T, value string) {
	t.Helper()
	previous := version.Version
	version.Version = value
	t.Cleanup(func() { version.Version = previous })
}

func useStubChecker(t *testing.T, server *Server, hits *int32, tag string) {
	t.Helper()
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		_, _ = w.Write([]byte(`{"tag_name":"` + tag + `","html_url":"https://github.com/DeeFromChina/note-ai/releases/latest"}`))
	}))
	t.Cleanup(stub.Close)
	server.updateChecker = &update.Checker{
		BaseURL: stub.URL,
		Client:  &http.Client{Timeout: time.Second},
	}
}

func TestVersionEndpointIsPublic(t *testing.T) {
	server := newTestServer(t)
	useVersion(t, "0.1.0")
	var hits int32
	useStubChecker(t, server, &hits, "v0.2.0")
	status, payload := doJSON(t, server.Handler(), http.MethodGet, "/api/version", "")
	if status != http.StatusOK {
		t.Fatalf("expected 200 without login, got %d (%v)", status, payload["error"])
	}
	if _, ok := payload["has_update"]; !ok {
		t.Fatalf("expected has_update field, got %v", payload)
	}
	if payload["boot_id"] == "" || payload["boot_id"] == nil {
		t.Fatalf("expected boot_id, got %v", payload)
	}
}

func TestVersionEndpointRejectsNonGet(t *testing.T) {
	server := newTestServer(t)
	status, _ := doJSON(t, server.Handler(), http.MethodPost, "/api/version", "")
	if status != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", status)
	}
}

func TestVersionEndpointChecksGithubOnlyOnce(t *testing.T) {
	server := newTestServer(t)
	useVersion(t, "0.1.0")
	var hits int32
	useStubChecker(t, server, &hits, "v0.2.0")

	for attempt := 0; attempt < 3; attempt++ {
		status, payload := doJSON(t, server.Handler(), http.MethodGet, "/api/version", "")
		if status != http.StatusOK {
			t.Fatalf("attempt %d: expected 200, got %d", attempt, status)
		}
		if payload["latest"] != "0.2.0" {
			t.Fatalf("attempt %d: expected latest 0.2.0, got %v", attempt, payload["latest"])
		}
	}
	if hits != 1 {
		t.Fatalf("expected github to be queried once per process, got %d", hits)
	}
}

func TestVersionEndpointNotifiesOncePerBoot(t *testing.T) {
	server := newTestServer(t)
	useVersion(t, "0.1.0")
	var hits int32
	useStubChecker(t, server, &hits, "v0.2.0")

	_, first := doJSON(t, server.Handler(), http.MethodGet, "/api/version", "")
	if first["should_notify"] != true {
		t.Fatalf("first call should notify, got %v", first["should_notify"])
	}

	for attempt := 0; attempt < 2; attempt++ {
		_, again := doJSON(t, server.Handler(), http.MethodGet, "/api/version", "")
		if again["should_notify"] != false {
			t.Fatalf("repeat call should not notify, got %v", again["should_notify"])
		}
	}
}

func TestVersionEndpointDoesNotNotifyWithoutUpdate(t *testing.T) {
	server := newTestServer(t)
	useVersion(t, "0.1.0")
	var hits int32
	useStubChecker(t, server, &hits, "v0.1.0")

	_, payload := doJSON(t, server.Handler(), http.MethodGet, "/api/version", "")
	if payload["should_notify"] != false {
		t.Fatalf("same version must not notify, got %v", payload["should_notify"])
	}
}

func TestVersionEndpointNotifiesAgainAfterRestart(t *testing.T) {
	dataDir := t.TempDir()
	useVersion(t, "0.1.0")

	var hits int32
	first, err := NewServer(config.Settings{DataDir: dataDir, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	useStubChecker(t, first, &hits, "v0.2.0")
	_, payload := doJSON(t, first.Handler(), http.MethodGet, "/api/version", "")
	if payload["should_notify"] != true {
		t.Fatalf("first boot should notify, got %v", payload["should_notify"])
	}

	second, err := NewServer(config.Settings{DataDir: dataDir, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	useStubChecker(t, second, &hits, "v0.2.0")
	_, payload = doJSON(t, second.Handler(), http.MethodGet, "/api/version", "")
	if payload["should_notify"] != true {
		t.Fatalf("restart should notify again, got %v", payload["should_notify"])
	}
}
