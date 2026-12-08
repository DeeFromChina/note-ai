package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"noteai/internal/config"
	"noteai/internal/store"
)

func TestLLMConfigRequiresLogin(t *testing.T) {
	server := newTestServer(t)
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		status, _ := doJSON(t, server.Handler(), method, "/api/llm/config", "")
		if status != http.StatusUnauthorized {
			t.Fatalf("%s /api/llm/config: expected 401, got %d", method, status)
		}
	}
}

func TestLLMConfigDefaultsWhenUnset(t *testing.T) {
	server, cookie := newAuthedServer(t)
	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodGet, "/api/llm/config", "")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if payload["configured"] != false {
		t.Fatalf("expected configured=false, got %v", payload["configured"])
	}
	if payload["api_key"] != "" {
		t.Fatalf("expected empty api_key, got %v", payload["api_key"])
	}
	if payload["base_url"] != "https://api.openai.com/v1" {
		t.Fatalf("unexpected default base_url: %v", payload["base_url"])
	}
	if payload["model"] != "gpt-4o-mini" {
		t.Fatalf("unexpected default model: %v", payload["model"])
	}
}

func TestLLMConfigSaveAndApply(t *testing.T) {
	dataDir := t.TempDir()
	server, err := NewServer(config.Settings{DataDir: dataDir, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	_, _, cookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"tester","password":"secret123"}`, "")
	if len(cookies) == 0 {
		t.Fatal("expected session cookie after register")
	}
	cookie := cookies[0]

	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/llm/config",
		`{"api_key":"sk-test","base_url":"https://example.test/v1","model":"test-model"}`)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", status, payload)
	}
	if payload["configured"] != true {
		t.Fatalf("expected configured=true, got %v", payload["configured"])
	}

	status, payload = doJSONAuthed(t, server.Handler(), cookie, http.MethodGet, "/api/llm/config", "")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if payload["api_key"] != "sk-test" || payload["model"] != "test-model" {
		t.Fatalf("config not applied in memory: %v", payload)
	}

	stored, ok := store.NewLLMConfigStore(dataDir).Load()
	if !ok {
		t.Fatal("expected config file on disk")
	}
	if stored.APIKey != "sk-test" || stored.Model != "test-model" || stored.BaseURL != "https://example.test/v1" {
		t.Fatalf("unexpected persisted config: %+v", stored)
	}

	restarted, err := NewServer(config.Settings{DataDir: dataDir, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("restart server: %v", err)
	}
	if settings := restarted.currentLLMSettings(); settings.APIKey != "sk-test" || settings.Model != "test-model" {
		t.Fatalf("config not applied after restart: %+v", settings)
	}
}

func TestLLMModelsRequiresLogin(t *testing.T) {
	server := newTestServer(t)
	status, _ := doJSON(t, server.Handler(), http.MethodPost, "/api/llm/models", `{"base_url":"https://example.test/v1"}`)
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", status)
	}
}

func TestLLMModelsParsesOpenAIList(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"deepseek-flash"},{"id":"deepseek-v4-pro"},{"id":"deepseek-flash"}]}`))
	}))
	defer upstream.Close()

	server, cookie := newAuthedServer(t)
	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/llm/models",
		`{"api_key":"sk-test","base_url":"`+upstream.URL+`/v1"}`)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", status, payload)
	}
	models, _ := payload["models"].([]any)
	if len(models) != 2 {
		t.Fatalf("expected 2 deduped models, got %v", models)
	}
	if models[0] != "deepseek-flash" || models[1] != "deepseek-v4-pro" {
		t.Fatalf("unexpected models: %v", models)
	}
}

func TestLLMModelsSurfacesUpstreamError(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer upstream.Close()

	server, cookie := newAuthedServer(t)
	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/llm/models",
		`{"api_key":"bad","base_url":"`+upstream.URL+`/v1"}`)
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", status)
	}
	message, _ := payload["error"].(string)
	if !strings.Contains(message, "invalid api key") {
		t.Fatalf("expected upstream error surfaced, got %q", message)
	}
}

func TestLLMConfigPersistsTuning(t *testing.T) {
	dataDir := t.TempDir()
	server, err := NewServer(config.Settings{DataDir: dataDir, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	_, _, cookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"tester","password":"secret123"}`, "")
	if len(cookies) == 0 {
		t.Fatal("expected session cookie after register")
	}
	cookie := cookies[0]

	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/llm/config",
		`{"api_key":"sk-test","base_url":"https://example.test/v1","model":"test-model","timeout_seconds":20,"max_tokens":900}`)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", status, payload)
	}
	if payload["timeout_seconds"] != float64(20) || payload["max_tokens"] != float64(900) {
		t.Fatalf("tuning not echoed back: %v", payload)
	}

	settings := server.currentLLMSettings()
	if settings.TimeoutSeconds != 20 || settings.MaxTokens != 900 {
		t.Fatalf("tuning not applied in memory: %+v", settings)
	}

	restarted, err := NewServer(config.Settings{DataDir: dataDir, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("restart server: %v", err)
	}
	if reloaded := restarted.currentLLMSettings(); reloaded.TimeoutSeconds != 20 || reloaded.MaxTokens != 900 {
		t.Fatalf("tuning not restored after restart: %+v", reloaded)
	}
}

func TestLLMConfigFallsBackWhenTuningOmitted(t *testing.T) {
	server, cookie := newAuthedServer(t)
	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/llm/config",
		`{"api_key":"sk-test","base_url":"https://example.test/v1","model":"test-model"}`)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", status, payload)
	}
	settings := server.currentLLMSettings()
	if settings.TimeoutSeconds <= 0 {
		t.Fatalf("expected timeout fallback, got %+v", settings)
	}
	if settings.MaxTokens != 0 {
		t.Fatalf("expected max_tokens to stay unset, got %+v", settings)
	}
}

func TestLLMConfigRejectsEmptyKey(t *testing.T) {
	server, cookie := newAuthedServer(t)
	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/llm/config",
		`{"api_key":"   ","base_url":"https://example.test/v1"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", status)
	}
	if payload["error"] != "API Key 不能为空" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestLLMConfigClear(t *testing.T) {
	server, cookie := newAuthedServer(t)
	if status, _ := doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/llm/config",
		`{"api_key":"sk-test","max_tokens":900}`); status != http.StatusOK {
		t.Fatalf("save: expected 200, got %d", status)
	}
	if status, _ := doJSONAuthed(t, server.Handler(), cookie, http.MethodDelete, "/api/llm/config", ""); status != http.StatusOK {
		t.Fatalf("delete: expected 200, got %d", status)
	}
	if settings := server.currentLLMSettings(); settings.APIKey != "" {
		t.Fatalf("expected api key cleared, got %q", settings.APIKey)
	}
	if settings := server.currentLLMSettings(); settings.MaxTokens != 0 {
		t.Fatalf("expected max_tokens reset, got %d", settings.MaxTokens)
	}
	if _, ok := server.llmConfigStore.Load(); ok {
		t.Fatal("expected config file removed")
	}
}
