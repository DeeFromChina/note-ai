package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"noteai/internal/auth"
)

func doJSONWithCookie(t *testing.T, handler http.Handler, method, path, body, cookie string) (int, map[string]any, []string) {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		request.Header.Set("Cookie", cookie)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	payload := map[string]any{}
	if recorder.Body.Len() > 0 {
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode response %q: %v", recorder.Body.String(), err)
		}
	}
	return recorder.Code, payload, recorder.Header().Values("Set-Cookie")
}

func TestRegisterCreatesUserAndSetsCookie(t *testing.T) {
	server := newTestServer(t)
	status, payload, cookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"alice","password":"secret123"}`, "")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", status, payload["error"])
	}
	if payload["user"] != "alice" {
		t.Fatalf("user: got %v", payload["user"])
	}
	if len(cookies) == 0 {
		t.Fatal("expected Set-Cookie header")
	}
	if !strings.Contains(cookies[0], auth.TokenCookieName+"=") {
		t.Fatalf("cookie should carry session token: %q", cookies[0])
	}
	if !strings.Contains(cookies[0], "HttpOnly") || !strings.Contains(cookies[0], "SameSite=Lax") {
		t.Fatalf("cookie flags mismatch: %q", cookies[0])
	}
}

func TestRegisterRejectsDuplicateUser(t *testing.T) {
	server := newTestServer(t)
	doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"alice","password":"secret123"}`, "")

	status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"alice","password":"secret123"}`, "")
	if status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", status)
	}
	if payload["error"] != "该用户名已被注册" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestRegisterValidatesUsernameAndPassword(t *testing.T) {
	server := newTestServer(t)

	status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"ab","password":"secret123"}`, "")
	if status != http.StatusBadRequest {
		t.Fatalf("short username: expected 400, got %d", status)
	}
	if payload["error"] != "用户名需为 3-24 位中文、字母、数字、下划线或短横线" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}

	status, payload, _ = doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"alice","password":"12345"}`, "")
	if status != http.StatusBadRequest {
		t.Fatalf("short password: expected 400, got %d", status)
	}
	if payload["error"] != "密码至少需要 6 位" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	server := newTestServer(t)
	doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"alice","password":"secret123"}`, "")

	status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/login",
		`{"username":"alice","password":"wrongpass"}`, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", status)
	}
	if payload["error"] != "用户名或密码不正确" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestLoginThenAccessProtectedRoute(t *testing.T) {
	server := newTestServer(t)
	_, _, registerCookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"alice","password":"secret123"}`, "")
	if len(registerCookies) == 0 {
		t.Fatal("expected cookie from register")
	}

	status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/login",
		`{"username":"alice","password":"secret123"}`, "")
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if payload["user"] != "alice" {
		t.Fatalf("user: got %v", payload["user"])
	}

	tokenCookie := strings.SplitN(registerCookies[0], ";", 2)[0]
	status, payload, _ = doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/auth/me", "", tokenCookie)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if payload["user"] != "alice" {
		t.Fatalf("me user: got %v", payload["user"])
	}
	if payload["single_user"] != false {
		t.Fatalf("single_user: got %v", payload["single_user"])
	}

	status, payload, _ = doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/sessions", "", tokenCookie)
	if status != http.StatusOK {
		t.Fatalf("sessions: expected 200, got %d (%v)", status, payload["error"])
	}
}

func TestSessionsRequireLoginWhenNotSingleUser(t *testing.T) {
	server := newTestServer(t)
	status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/sessions", "", "")
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", status)
	}
	if payload["error"] != "请先登录" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestLogoutClearsCookieAndRevokesToken(t *testing.T) {
	server := newTestServer(t)
	_, _, registerCookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"alice","password":"secret123"}`, "")
	if len(registerCookies) == 0 {
		t.Fatal("expected cookie from register")
	}
	tokenCookie := strings.SplitN(registerCookies[0], ";", 2)[0]

	status, payload, clearCookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/logout", "", tokenCookie)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if payload["ok"] != true {
		t.Fatalf("ok: got %v", payload["ok"])
	}
	if len(clearCookies) == 0 {
		t.Fatal("expected clear Set-Cookie header")
	}
	if !strings.Contains(clearCookies[0], "Max-Age=0") {
		t.Fatalf("clear cookie should expire: %q", clearCookies[0])
	}

	status, payload, _ = doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/auth/me", "", tokenCookie)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	if payload["user"] != "" {
		t.Fatalf("revoked token should not resolve a user, got %v", payload["user"])
	}
}

func TestAuthenticatedUserSeesOwnSessionOnly(t *testing.T) {
	server := newTestServer(t)
	server.settings.SingleUser = false

	_, _, aliceCookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"alice","password":"secret-password"}`, "")
	_, _, bobCookies := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/auth/register",
		`{"username":"bob","password":"secret-password"}`, "")
	if len(aliceCookies) == 0 || len(bobCookies) == 0 {
		t.Fatal("expected cookies for both users")
	}
	aliceCookie := strings.SplitN(aliceCookies[0], ";", 2)[0]
	bobCookie := strings.SplitN(bobCookies[0], ";", 2)[0]

	status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodPost, "/api/chat",
		`{"session_id":"alice-topic","message":"聊一下方案设计"}`, aliceCookie)
	if status != http.StatusOK {
		t.Fatalf("chat: expected 200, got %d (%v)", status, payload["error"])
	}

	status, payload, _ = doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/sessions", "", aliceCookie)
	if status != http.StatusOK {
		t.Fatalf("alice sessions: expected 200, got %d", status)
	}
	sessions, _ := payload["sessions"].([]any)
	if len(sessions) != 1 {
		t.Fatalf("alice should see 1 session, got %d", len(sessions))
	}
	if item, _ := sessions[0].(map[string]any); item["session_id"] != "alice-topic" {
		t.Fatalf("alice session id: got %v", item["session_id"])
	}

	status, payload, _ = doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/sessions", "", bobCookie)
	if status != http.StatusOK {
		t.Fatalf("bob sessions: expected 200, got %d", status)
	}
	if bobSessions, _ := payload["sessions"].([]any); len(bobSessions) != 0 {
		t.Fatalf("bob should see 0 sessions, got %d", len(bobSessions))
	}

	status, payload, _ = doJSONWithCookie(t, server.Handler(), http.MethodGet, "/api/session/alice-topic", "", bobCookie)
	if status != http.StatusNotFound {
		t.Fatalf("bob reading alice session: expected 404, got %d", status)
	}
	if payload["error"] != "Session 'alice-topic' not found" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestAuthEndpointsRejectGet(t *testing.T) {
	server := newTestServer(t)
	for _, path := range []string{"/api/auth/register", "/api/auth/login", "/api/auth/logout"} {
		status, payload, _ := doJSONWithCookie(t, server.Handler(), http.MethodGet, path, "", "")
		if status != http.StatusMethodNotAllowed {
			t.Errorf("%s: expected 405, got %d", path, status)
		}
		if payload["error"] != "method not allowed" {
			t.Errorf("%s: unexpected error: %v", path, payload["error"])
		}
	}
}
