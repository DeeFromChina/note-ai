package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"noteai/internal/deepseek"
	"noteai/internal/model"
)

type stubAnswerer struct {
	reply string
}

func newStubAnswerer() stubAnswerer {
	return stubAnswerer{reply: "可以，我们可以继续从场景、风险和下一步建议这几个方向深入。"}
}

func (s stubAnswerer) Ask(localSessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions) (deepseek.DeepSeekReply, error) {
	return deepseek.DeepSeekReply{Text: s.reply}, nil
}

type stubStreamingAnswerer struct {
	reply    string
	chunks   []string
	thinking []string
}

func (s stubStreamingAnswerer) Ask(localSessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions) (deepseek.DeepSeekReply, error) {
	return deepseek.DeepSeekReply{Text: s.reply}, nil
}

func (s stubStreamingAnswerer) AskStream(localSessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions, emit func(deepseek.StreamDelta)) (deepseek.DeepSeekReply, error) {
	for _, chunk := range s.thinking {
		emit(deepseek.StreamDelta{Kind: deepseek.KindThinking, Text: chunk})
	}
	for _, chunk := range s.chunks {
		emit(deepseek.StreamDelta{Kind: deepseek.KindResponse, Text: chunk})
	}
	return deepseek.DeepSeekReply{Text: s.reply}, nil
}

func TestChatEndpointRejectsEmptyMessage(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/chat", `{"session_id":"session-1"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", status)
	}
	if payload["error"] != "message is required" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestChatEndpointAllowsAttachmentsOnly(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	server.chatAnswerer = stubStreamingAnswerer{
		reply:  "已收到附件",
		chunks: []string{"已收到附件"},
	}

	request := httptest.NewRequest(http.MethodPost, "/api/chat",
		strings.NewReader(`{"session_id":"session-att","message":"","stream":true,"attachments":[{"id":"file-1","name":"a.png","size":10}]}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200 for attachments-only message, got %d (%s)", recorder.Code, recorder.Body.String())
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("unexpected content type: %q", contentType)
	}
}

func TestChatEndpointRequiresLogin(t *testing.T) {
	server := newTestServer(t)
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/chat", `{"message":"hi"}`)
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", status)
	}
	if payload["error"] != "请先绑定 DeepSeek 账号" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestChatEndpointRejectsGet(t *testing.T) {
	server, cookie := newAuthedServer(t)
	status, payload := doJSONAuthed(t, server.Handler(), cookie, http.MethodGet, "/api/chat", "")
	if status != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", status)
	}
	if payload["error"] != "method not allowed" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestChatEndpointReturnsContract(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/chat",
		`{"session_id":"session-http","message":"商品的供需关系怎么看"}`)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", status, payload["error"])
	}

	for _, key := range []string{"session_id", "session_title", "answer", "messages"} {
		if _, ok := payload[key]; !ok {
			t.Errorf("response missing key %q", key)
		}
	}
	for _, key := range []string{"topic_degraded", "topic_error", "topic_document", "topic_markdown"} {
		if _, ok := payload[key]; ok {
			t.Errorf("response must not contain topic key %q", key)
		}
	}

	if payload["session_id"] != "session-http" {
		t.Errorf("session_id: got %v", payload["session_id"])
	}
	if answer, _ := payload["answer"].(string); answer == "" {
		t.Error("answer should not be empty")
	}

	messages, _ := payload["messages"].([]any)
	if len(messages) != 2 {
		t.Errorf("messages: got %d want 2", len(messages))
	}
	for index, item := range messages {
		record, _ := item.(map[string]any)
		if _, ok := record["created_at"]; !ok {
			t.Errorf("message %d missing created_at", index)
		}
	}
}

func TestChatEndpointStreamsSSE(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	server.chatAnswerer = stubStreamingAnswerer{
		reply:  "第一段第二段",
		chunks: []string{"第一段", "第二段"},
	}

	request := httptest.NewRequest(http.MethodPost, "/api/chat",
		strings.NewReader(`{"session_id":"session-sse","message":"聊聊","stream":true}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", recorder.Code, recorder.Body.String())
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("unexpected content type: %q", contentType)
	}
	if !recorder.Flushed {
		t.Error("streaming response should flush")
	}

	events := parseSSEEvents(t, recorder.Body.String())
	if len(events) == 0 {
		t.Fatal("expected sse events")
	}
	if events[0].name != "session" || events[0].data["session_id"] != "session-sse" {
		t.Fatalf("unexpected first event: %+v", events[0])
	}

	var deltas []string
	var answerEvent map[string]any
	var done map[string]any
	for _, event := range events {
		switch event.name {
		case "delta":
			text, _ := event.data["text"].(string)
			deltas = append(deltas, text)
		case "answer":
			answerEvent = event.data
		case "done":
			done = event.data
		}
	}
	if strings.Join(deltas, "") != "第一段第二段" {
		t.Errorf("deltas: got %q", strings.Join(deltas, ""))
	}
	if answerEvent == nil {
		t.Fatal("missing answer event")
	}
	if answerEvent["answer"] != "第一段第二段" || answerEvent["session_id"] != "session-sse" {
		t.Errorf("unexpected answer event: %v", answerEvent)
	}
	if done == nil {
		t.Fatal("missing done event")
	}
	for _, key := range []string{"session_id", "session_title", "answer", "messages"} {
		if _, ok := done[key]; !ok {
			t.Errorf("done payload missing key %q", key)
		}
	}
	for _, key := range []string{"topic_degraded", "topic_error", "topic_document", "topic_markdown"} {
		if _, ok := done[key]; ok {
			t.Errorf("done payload must not contain topic key %q", key)
		}
	}
	if done["answer"] != "第一段第二段" {
		t.Errorf("done answer: got %v", done["answer"])
	}
}

func TestChatEndpointStreamsThinkingEvents(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	server.chatAnswerer = stubStreamingAnswerer{
		reply:    "第一段第二段",
		chunks:   []string{"第一段", "第二段"},
		thinking: []string{"先分析", "再推理"},
	}

	request := httptest.NewRequest(http.MethodPost, "/api/chat",
		strings.NewReader(`{"session_id":"session-thinking","message":"聊聊","stream":true,"thinking":true}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", recorder.Code, recorder.Body.String())
	}

	events := parseSSEEvents(t, recorder.Body.String())
	var thinking []string
	var deltas []string
	for _, event := range events {
		switch event.name {
		case "thinking":
			text, _ := event.data["text"].(string)
			thinking = append(thinking, text)
		case "delta":
			text, _ := event.data["text"].(string)
			deltas = append(deltas, text)
		}
	}
	if strings.Join(thinking, "") != "先分析再推理" {
		t.Errorf("thinking events: got %q", strings.Join(thinking, ""))
	}
	if strings.Join(deltas, "") != "第一段第二段" {
		t.Errorf("deltas: got %q", strings.Join(deltas, ""))
	}
}

type stubAuthErrorAnswerer struct {
	err error
}

func (s stubAuthErrorAnswerer) Ask(localSessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions) (deepseek.DeepSeekReply, error) {
	return deepseek.DeepSeekReply{}, s.err
}

func (s stubAuthErrorAnswerer) AskStream(localSessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions, emit func(deepseek.StreamDelta)) (deepseek.DeepSeekReply, error) {
	return deepseek.DeepSeekReply{}, s.err
}

func TestChatEndpointStreamsAuthErrorWithRebindCode(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	server.chatAnswerer = stubAuthErrorAnswerer{
		err: &deepseek.WebError{Message: "DeepSeek 授权已过期，请重新绑定账号", Status: http.StatusUnauthorized},
	}

	request := httptest.NewRequest(http.MethodPost, "/api/chat",
		strings.NewReader(`{"session_id":"session-auth","message":"聊聊","stream":true}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)

	var errorEvent map[string]any
	for _, event := range parseSSEEvents(t, recorder.Body.String()) {
		if event.name == "error" {
			errorEvent = event.data
		}
	}
	if errorEvent == nil {
		t.Fatalf("missing error event: %s", recorder.Body.String())
	}
	if errorEvent["code"] != "deepseek_auth_required" {
		t.Fatalf("expected rebind code, got %v", errorEvent["code"])
	}
	if errorEvent["status"] != float64(http.StatusForbidden) {
		t.Fatalf("expected 403, got %v", errorEvent["status"])
	}
	if message, _ := errorEvent["error"].(string); !strings.Contains(message, "重新绑定") {
		t.Fatalf("expected rebind hint, got %q", message)
	}
}

func TestChatEndpointReturnsAuthErrorWithRebindCode(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	server.chatAnswerer = stubAuthErrorAnswerer{
		err: &deepseek.WebError{Message: "DeepSeek 授权已过期，请重新绑定账号", Status: http.StatusUnauthorized},
	}

	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/chat",
		`{"session_id":"session-auth-json","message":"聊聊"}`)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", status)
	}
	if payload["code"] != "deepseek_auth_required" {
		t.Fatalf("expected rebind code, got %v", payload["code"])
	}
	if message, _ := payload["error"].(string); !strings.Contains(message, "重新绑定") {
		t.Fatalf("expected rebind hint, got %q", message)
	}
}

type sseEvent struct {
	name string
	data map[string]any
}

func parseSSEEvents(t *testing.T, raw string) []sseEvent {
	t.Helper()
	events := make([]sseEvent, 0, 4)
	current := sseEvent{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "event:"):
			current.name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if payload == "" {
				continue
			}
			decoded := map[string]any{}
			if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
				t.Fatalf("decode sse data %q: %v", payload, err)
			}
			current.data = decoded
		case line == "":
			if current.name != "" && current.data != nil {
				events = append(events, current)
			}
			current = sseEvent{}
		}
	}
	if current.name != "" && current.data != nil {
		events = append(events, current)
	}
	return events
}

func TestChatEndpointGeneratesSessionIDWhenMissing(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/chat", `{"message":"随便聊聊"}`)
	if status != http.StatusOK {
		t.Fatalf("expected 200, got %d (%v)", status, payload["error"])
	}
	sessionID, _ := payload["session_id"].(string)
	if !strings.HasPrefix(sessionID, "session-") {
		t.Errorf("generated session id should start with 'session-', got %q", sessionID)
	}
}

func TestChatEndpointWithoutDeepSeekCredentialsFails(t *testing.T) {
	server := newTestServer(t)
	activateTestAccount(t, server, "tester")
	server.chatAnswerer = nil

	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/api/chat",
		`{"session_id":"session-no-cred","message":"随便聊聊"}`)
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", status)
	}
	if payload["error"] != "尚未绑定 DeepSeek 账号，请先登录网页端并保存凭证后再提问" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
	if len(server.sessionStore.Load("session-no-cred")) != 0 {
		t.Fatal("failed ask should not persist messages")
	}
}

func TestResponsesEndpointChecksCredentialsBeforeInput(t *testing.T) {
	server := newTestServer(t)
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/v1/responses", `{"input":[]}`)
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", status)
	}
	if payload["error"] != "DeepSeek credentials are not configured" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestResponsesEndpointWithoutCredentialsFails(t *testing.T) {
	server := newTestServer(t)
	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/v1/responses", `{"input":"hello"}`)
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", status)
	}
	if payload["error"] != "DeepSeek credentials are not configured" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}
}

func TestResponsesEndpointHonorsAPIKeyEnv(t *testing.T) {
	server := newTestServer(t)
	t.Setenv("NOTE_AI_API_KEY", "secret")

	status, payload := doJSON(t, server.Handler(), http.MethodPost, "/v1/responses", `{"input":"hello"}`)
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", status)
	}
	if payload["error"] != "invalid_api_key" {
		t.Fatalf("unexpected error: %v", payload["error"])
	}

	request := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"input":"hello"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer secret")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 after auth pass, got %d", recorder.Code)
	}
}