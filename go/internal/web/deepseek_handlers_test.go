package web

import (
	"net/http"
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

func newAuthedServer(t *testing.T) (*Server, string) {
	t.Helper()
	server := newTestServer(t)
	_, _, cookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"tester","password":"secret123"}`, "")
	if len(cookies) == 0 {
		t.Fatal("expected session cookie after register")
	}
	return server, cookies[0]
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

func TestDeepseekEndpointsRequireLogin(t *testing.T) {
	server := newTestServer(t)
	cases := []struct{ method, path string }{
		{http.MethodGet, "/api/deepseek/credentials"},
		{http.MethodPost, "/api/deepseek/verify"},
		{http.MethodPost, "/api/deepseek/sync"},
		{http.MethodGet, "/api/deepseek/accounts"},
		{http.MethodPost, "/api/deepseek/login"},
	}
	for _, c := range cases {
		status, payload := doJSON(t, server.Handler(), c.method, c.path, "")
		if status != http.StatusUnauthorized {
			t.Fatalf("%s %s: expected 401, got %d", c.method, c.path, status)
		}
		if payload["error"] != "请先登录" {
			t.Fatalf("%s %s: unexpected error: %v", c.method, c.path, payload["error"])
		}
	}
}

func TestVerifyWithoutCredentialsMatchesPython(t *testing.T) {
	server, cookie := newAuthedServer(t)
	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/deepseek/verify", "")
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", status)
	}
	if payload["error"] != deepseek.ErrNoCredentials.Error() {
		t.Fatalf("unexpected error message: %v", payload["error"])
	}
}

func TestSyncWithoutCredentialsFailsAsJob(t *testing.T) {
	server, cookie := newAuthedServer(t)
	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/deepseek/sync", `{"generate_topics":false}`)
	if status != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", status)
	}
	jobID, _ := payload["job_id"].(string)
	if jobID == "" {
		t.Fatalf("missing job_id: %v", payload)
	}

	var job map[string]any
	for index := 0; index < 100; index++ {
		_, job = doJSONAuthed(t, server.Handler(), cookie, http.MethodGet, "/api/deepseek/sync/"+jobID, "")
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
	if job["generate_topics"] != false {
		t.Fatalf("unexpected generate_topics: %v", job["generate_topics"])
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
	server, cookie := newAuthedServer(t)

	doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/deepseek/credentials", `{"cookie":"a=1","label":"账号A"}`)
	doJSONAuthed(t, server.Handler(), cookie, http.MethodPost, "/api/deepseek/credentials", `{"bearer":"tok","label":"账号B"}`)

	_, before := doJSONAuthed(t, server.Handler(), cookie, http.MethodGet, "/api/deepseek/credentials", "")
	accounts, _ := before["accounts"].([]any)
	if len(accounts) != 2 {
		t.Fatalf("expected 2 accounts, got %v", before["accounts"])
	}

	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodDelete, "/api/deepseek/credentials", "")
	if status != http.StatusOK || payload["ok"] != true {
		t.Fatalf("unexpected clear response: %d %v", status, payload)
	}

	_, after := doJSONAuthed(t, server.Handler(), cookie, http.MethodGet, "/api/deepseek/credentials", "")
	remaining, _ := after["accounts"].([]any)
	if len(remaining) != 1 {
		t.Fatalf("clear must only drop the active account, got %v", after["accounts"])
	}
	if after["configured"] != true {
		t.Fatalf("expected remaining account to stay configured: %v", after)
	}
}
