package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"noteai/internal/config"
	"noteai/internal/deepseek"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	server, err := NewServer(config.Settings{DataDir: t.TempDir(), TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	server.chatAnswerer = newStubAnswerer()
	return server
}

func activateTestAccount(t *testing.T, server *Server, identity string) {
	t.Helper()
	if _, err := server.credentialStore.SaveWithIdentity(deepseek.Credentials{}, identity, identity); err != nil {
		t.Fatalf("activate test account: %v", err)
	}
}

func newAuthedServer(t *testing.T) (*Server, string) {
	t.Helper()
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	return server, ""
}

func doJSONWithCookie(t *testing.T, handler http.Handler, method, path, body, cookie string) (int, map[string]any, []string) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var payload map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &payload)
	}
	return rec.Code, payload, rec.Result().Header.Values("Set-Cookie")
}

func doJSON(t *testing.T, handler http.Handler, method, path, body string) (int, map[string]any) {
	t.Helper()
	status, payload, _ := doJSONWithCookie(t, handler, method, path, body, "")
	return status, payload
}

func doJSONAuthed(t *testing.T, handler http.Handler, cookie, method, path, body string) (int, map[string]any) {
	t.Helper()
	status, payload, _ := doJSONWithCookie(t, handler, method, path, body, cookie)
	return status, payload
}

func TestDeepseekEndpointsRequireAccount(t *testing.T) {
	server := newTestServer(t)
	cases := []struct{ method, path string }{
		{http.MethodPost, "/api/deepseek/sync"},
		{http.MethodGet, "/api/deepseek/sync/job-1"},
	}
	for _, c := range cases {
		status, payload := doJSON(t, server.Handler(), c.method, c.path, "")
		if status != http.StatusUnauthorized {
			t.Fatalf("%s %s: expected 401, got %d", c.method, c.path, status)
		}
		if payload["error"] != "请先绑定 DeepSeek 账号" {
			t.Fatalf("%s %s: unexpected error: %v", c.method, c.path, payload["error"])
		}
	}
}

func TestVerifyWithoutCredentialsMatchesPython(t *testing.T) {
	server := newTestServer(t)
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/deepseek/verify", "")
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", status)
	}
	if payload["error"] != deepseek.ErrNoCredentials.Error() {
		t.Fatalf("unexpected error message: %v", payload["error"])
	}
}

func TestSyncWithoutCredentialsFailsAsJob(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/deepseek/sync", `{}`)
	if status != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", status)
	}
	jobID, _ := payload["job_id"].(string)
	if jobID == "" {
		t.Fatalf("missing job_id: %v", payload)
	}

	var job map[string]any
	for index := 0; index < 100; index++ {
		_, job = doJSON(t, server.Handler(), http.MethodGet, "/api/deepseek/sync/"+jobID, "")
		if job["status"] != "running" {
			break
		}
	}
	if job["status"] != "failed" {
		t.Fatalf("expected failed job, got %v", job)
	}
	if job["error"] != deepseek.ErrNoCredentials.Error() {
		t.Fatalf("unexpected job error: %v", job["error"])
	}
	if _, ok := job["generate_topics"]; ok {
		t.Fatalf("generate_topics must be removed: %v", job)
	}
	if _, ok := job["result"]; !ok {
		t.Fatalf("expected result key to be present: %v", job)
	}
}

func TestSyncStatusPayloadExposesAuthCode(t *testing.T) {
	authFailed := syncStatusPayload(&jobState{
		Status: "failed",
		Error:  "DeepSeek 授权已过期，请重新绑定账号",
		Code:   deepseekAuthRequiredCode,
	})
	if authFailed["code"] != deepseekAuthRequiredCode {
		t.Fatalf("expected auth code, got %v", authFailed["code"])
	}

	plain := syncStatusPayload(&jobState{Status: "failed", Error: "boom"})
	if _, ok := plain["code"]; ok {
		t.Fatalf("plain failure must not expose code: %v", plain)
	}
}

func TestLoginStatusPayloadShapes(t *testing.T) {
	running := loginStatusPayload(&jobState{Status: "running", Port: 9222})
	if running["port"] != 9222 {
		t.Fatalf("running payload must expose port: %v", running)
	}
	if _, ok := running["has_bearer"]; ok {
		t.Fatalf("running payload must not expose has_bearer: %v", running)
	}

	failed := loginStatusPayload(&jobState{Status: "failed", Error: "boom", Port: 9222})
	if _, ok := failed["port"]; ok {
		t.Fatalf("failed payload must not expose port: %v", failed)
	}

	success := loginStatusPayload(&jobState{Status: "success", HasBearer: true, HasCookie: true})
	if _, ok := success["port"]; ok {
		t.Fatalf("success payload must not expose port: %v", success)
	}
	if success["has_bearer"] != true || success["has_cookie"] != true {
		t.Fatalf("unexpected success payload: %v", success)
	}
}

func TestCredentialsClearRemovesActiveAccountOnly(t *testing.T) {
	server := newTestServer(t)

	doJSON(t, server.Handler(), http.MethodPost, "/api/deepseek/credentials", `{"cookie":"a=1","label":"账号A"}`)
	doJSON(t, server.Handler(), http.MethodPost, "/api/deepseek/credentials", `{"bearer":"tok","label":"账号B"}`)

	_, before := doJSON(t, server.Handler(), http.MethodGet, "/api/deepseek/credentials", "")
	accounts, _ := before["accounts"].([]any)
	if len(accounts) != 2 {
		t.Fatalf("expected 2 accounts, got %v", before["accounts"])
	}

	status, payload := doJSON(t, server.Handler(), http.MethodDelete, "/api/deepseek/credentials", "")
	if status != http.StatusOK || payload["ok"] != true {
		t.Fatalf("unexpected clear response: %d %v", status, payload)
	}

	_, after := doJSON(t, server.Handler(), http.MethodGet, "/api/deepseek/credentials", "")
	remaining, _ := after["accounts"].([]any)
	if len(remaining) != 1 {
		t.Fatalf("clear must only drop the active account, got %v", after["accounts"])
	}
	if after["configured"] != true {
		t.Fatalf("expected remaining account to stay configured: %v", after)
	}
}

func TestProbeIdentityWithRetries(t *testing.T) {
	t.Run("succeeds after retries", func(t *testing.T) {
		calls := 0
		profile, ok := probeIdentityWithRetries(func() (map[string]any, error) {
			calls++
			if calls < identityProbeAttempts {
				return nil, errors.New("flaky")
			}
			return map[string]any{"user": map[string]any{"id": "uid-1"}}, nil
		})
		if !ok {
			t.Fatal("expected success after retries")
		}
		if calls != identityProbeAttempts {
			t.Fatalf("expected %d attempts, got %d", identityProbeAttempts, calls)
		}
		if profile == nil {
			t.Fatal("expected profile on success")
		}
	})

	t.Run("fails after all attempts", func(t *testing.T) {
		calls := 0
		profile, ok := probeIdentityWithRetries(func() (map[string]any, error) {
			calls++
			return nil, errors.New("down")
		})
		if ok {
			t.Fatal("expected failure after all attempts")
		}
		if profile != nil {
			t.Fatalf("expected nil profile on failure, got %v", profile)
		}
		if calls != identityProbeAttempts {
			t.Fatalf("expected %d attempts, got %d", identityProbeAttempts, calls)
		}
	})
}

func TestBackfillIdentities(t *testing.T) {
	t.Run("backfills empty identity and skips non-empty", func(t *testing.T) {
		server := newTestServer(t)
		keyA, err := server.credentialStore.SaveWithIdentity(deepseek.Credentials{Cookie: "ca", Bearer: "ba"}, "账号A", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := server.credentialStore.SaveWithIdentity(deepseek.Credentials{Cookie: "cb", Bearer: "bb"}, "账号B", "uid-b"); err != nil {
			t.Fatal(err)
		}

		calls := 0
		server.backfillIdentities(func(deepseek.Credentials) (string, string, bool) {
			calls++
			return "uid-a", "账号A", true
		})

		if got := server.credentialStore.AccountIdentities()[keyA]; got != "uid-a" {
			t.Fatalf("expected backfilled identity uid-a, got %q", got)
		}
		if calls != 1 {
			t.Fatalf("expected probe once for the empty-identity account, got %d", calls)
		}
	})

	t.Run("leaves identity empty on probe failure", func(t *testing.T) {
		server := newTestServer(t)
		keyA, err := server.credentialStore.SaveWithIdentity(deepseek.Credentials{Cookie: "ca", Bearer: "ba"}, "账号A", "")
		if err != nil {
			t.Fatal(err)
		}

		server.backfillIdentities(func(deepseek.Credentials) (string, string, bool) {
			return "", "", false
		})

		if got := server.credentialStore.AccountIdentities()[keyA]; got != "" {
			t.Fatalf("expected identity to remain empty on failure, got %q", got)
		}
	})
}