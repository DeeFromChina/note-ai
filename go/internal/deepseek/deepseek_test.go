package deepseek

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"noteai/internal/model"
)

func TestCredentialStoreLegacyMigration(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "deepseek")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := `{"cookie":"a=b","bearer":"tok","user_agent":"UA","updated_at":"2025-01-01T00:00:00+00:00"}`
	if err := os.WriteFile(filepath.Join(base, "credentials.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	store := NewCredentialStore(dir)
	credentials, ok := store.Load()
	if !ok {
		t.Fatal("expected legacy credentials to load")
	}
	if credentials.Cookie != "a=b" || credentials.Bearer != "tok" || credentials.UserAgent != "UA" {
		t.Fatalf("unexpected credentials: %+v", credentials)
	}

	accounts := store.ListAccounts()
	if len(accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(accounts))
	}
	if !accounts[0].Active || accounts[0].UpdatedAt != "2025-01-01T00:00:00+00:00" {
		t.Fatalf("unexpected account summary: %+v", accounts[0])
	}
}

func TestCredentialStoreMultiAccount(t *testing.T) {
	dir := t.TempDir()
	store := NewCredentialStore(dir)

	first, err := store.Save(Credentials{Cookie: "c1", Bearer: "b1"}, "账号一")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Save(Credentials{Cookie: "c2", Bearer: "b2"}, "账号二")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("expected distinct fingerprints, both %q", first)
	}
	if store.ActiveKey() != second {
		t.Fatalf("expected active %q, got %q", second, store.ActiveKey())
	}

	if !store.Activate(first) {
		t.Fatal("expected activate to succeed")
	}
	if store.ActiveKey() != first {
		t.Fatalf("expected active %q, got %q", first, store.ActiveKey())
	}
	if store.ActiveLabel() != "账号一" {
		t.Fatalf("expected label 账号一, got %q", store.ActiveLabel())
	}

	accounts := store.ListAccounts()
	if len(accounts) != 2 {
		t.Fatalf("expected 2 accounts, got %d", len(accounts))
	}

	if !store.Remove(first) {
		t.Fatal("expected remove to succeed")
	}
	if store.ActiveKey() != second {
		t.Fatalf("expected active to fall back to %q, got %q", second, store.ActiveKey())
	}
}

func TestCredentialStoreLoadByKey(t *testing.T) {
	dir := t.TempDir()
	store := NewCredentialStore(dir)

	first, err := store.Save(Credentials{Cookie: "c1", Bearer: "b1"}, "账号一")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Save(Credentials{Cookie: "c2", Bearer: "b2"}, "账号二")
	if err != nil {
		t.Fatal(err)
	}

	credentials, ok := store.LoadByKey(first)
	if !ok {
		t.Fatalf("expected credentials for first key %q", first)
	}
	if credentials.Cookie != "c1" || credentials.Bearer != "b1" {
		t.Fatalf("unexpected first credentials: %+v", credentials)
	}
	credentials, ok = store.LoadByKey(second)
	if !ok || credentials.Cookie != "c2" {
		t.Fatalf("unexpected second credentials: %+v (ok=%v)", credentials, ok)
	}

	if _, ok := store.LoadByKey("nonexistent"); ok {
		t.Fatal("expected false for nonexistent key")
	}

	// 凭据未配置的账号按 key 取回应返回 false，避免补测对空凭据发起探测。
	empty, err := store.SaveWithIdentity(Credentials{}, "空凭据", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.LoadByKey(empty); ok {
		t.Fatal("expected false for unconfigured credentials")
	}
}

func TestCredentialStoreRebindSameIdentityUpdatesInPlace(t *testing.T) {
	dir := t.TempDir()
	store := NewCredentialStore(dir)

	first, err := store.SaveWithIdentity(Credentials{Cookie: "c1", Bearer: "b1"}, "账号一", "uid-1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.SaveWithIdentity(Credentials{Cookie: "c2", Bearer: "b2"}, "账号一", "uid-1")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("expected same key for same identity, got %q and %q", first, second)
	}
	if accounts := store.ListAccounts(); len(accounts) != 1 {
		t.Fatalf("expected 1 account after re-bind, got %d", len(accounts))
	}
	credentials, ok := store.Load()
	if !ok {
		t.Fatal("expected credentials to load")
	}
	if credentials.Cookie != "c2" || credentials.Bearer != "b2" {
		t.Fatalf("expected refreshed credentials, got %+v", credentials)
	}
}

func TestBizErrorFromPayloadMarksAuthorizationFailure(t *testing.T) {
	err := bizErrorFromPayload([]byte(`{"code":40003,"data":null,"msg":"Authorization Failed"}`))
	if err == nil {
		t.Fatal("expected authorization failure to surface as an error")
	}
	webErr, ok := err.(*WebError)
	if !ok {
		t.Fatalf("expected *WebError, got %T", err)
	}
	if webErr.Status != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", webErr.Status)
	}
	if !strings.Contains(webErr.Message, "重新绑定") {
		t.Fatalf("expected rebind hint, got %q", webErr.Message)
	}
}

func TestBizErrorFromPayloadKeepsOtherBizCodes(t *testing.T) {
	err := bizErrorFromPayload([]byte(`{"code":40001,"msg":"Bad Request"}`))
	webErr, ok := err.(*WebError)
	if !ok {
		t.Fatalf("expected *WebError, got %T", err)
	}
	if webErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", webErr.Status)
	}
	if !strings.Contains(webErr.Message, "Bad Request") {
		t.Fatalf("expected upstream message, got %q", webErr.Message)
	}
}

func TestBizErrorFromPayloadIgnoresSuccessfulPayloads(t *testing.T) {
	for _, raw := range []string{
		`{"code":0,"data":{"biz_data":{"challenge":{}},"biz_code":0,"biz_msg":""}}`,
		`{"data":{"biz_data":{"challenge":{}}}}`,
		`not json at all`,
	} {
		if err := bizErrorFromPayload([]byte(raw)); err != nil {
			t.Fatalf("payload %q should not be an error: %v", raw, err)
		}
	}
}

func TestCredentialStoreFileShape(t *testing.T) {
	dir := t.TempDir()
	store := NewCredentialStore(dir)
	key, err := store.Save(Credentials{Cookie: "c", Bearer: "b", UserAgent: "UA"}, "标签")
	if err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "deepseek", "credentials.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["active"] != key {
		t.Fatalf("expected active %q, got %v", key, payload["active"])
	}
	accounts, ok := payload["accounts"].(map[string]any)
	if !ok {
		t.Fatalf("expected accounts object, got %T", payload["accounts"])
	}
	entry, ok := accounts[key].(map[string]any)
	if !ok {
		t.Fatalf("expected entry object, got %T", accounts[key])
	}
	for _, field := range []string{"cookie", "bearer", "user_agent", "label", "updated_at"} {
		if _, exists := entry[field]; !exists {
			t.Fatalf("expected field %q in entry", field)
		}
	}
	if entry["label"] != "标签" {
		t.Fatalf("expected label 标签, got %v", entry["label"])
	}

	info, err := os.Stat(filepath.Join(dir, "deepseek", "credentials.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", info.Mode().Perm())
	}
}

func TestLinkStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := NewLinkStore(dir)

	parent := int64(42)
	if err := store.Save(SessionLink{
		LocalSessionID:  "ds-abc",
		ChatSessionID:   "abc",
		ParentMessageID: &parent,
		CreatedAt:       "2025-01-01T00:00:00+00:00",
	}); err != nil {
		t.Fatal(err)
	}

	link, ok := store.Get("ds-abc")
	if !ok {
		t.Fatal("expected link to exist")
	}
	if link.ChatSessionID != "abc" || link.Generation != 1 {
		t.Fatalf("unexpected link: %+v", link)
	}
	if link.ParentMessageID == nil || *link.ParentMessageID != 42 {
		t.Fatalf("unexpected parent message id: %v", link.ParentMessageID)
	}
	if link.UpdatedAt != "2025-01-01T00:00:00+00:00" {
		t.Fatalf("expected updated_at to mirror created_at, got %q", link.UpdatedAt)
	}

	links := store.LinksForChat("abc")
	if len(links) != 1 {
		t.Fatalf("expected 1 link, got %d", len(links))
	}

	if err := store.Delete("ds-abc"); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Get("ds-abc"); ok {
		t.Fatal("expected link to be deleted")
	}
}

func TestParseTranscriptAgentReplay(t *testing.T) {
	content := "[user]: 帮我看看这个 Go 项目\n[assistant]: 好的，我先看目录结构。\n" +
		"[user]: 继续\n[assistant]: 结构已经看完了。"

	turns := parseTranscript(content)
	if len(turns) != 4 {
		t.Fatalf("expected 4 turns, got %d: %+v", len(turns), turns)
	}
	if turns[0].Role != "user" || turns[0].Body != "帮我看看这个 Go 项目" {
		t.Fatalf("unexpected first turn: %+v", turns[0])
	}
	if turns[3].Role != "assistant" || turns[3].Body != "结构已经看完了。" {
		t.Fatalf("unexpected last turn: %+v", turns[3])
	}
}

func TestParseTranscriptStripsHarness(t *testing.T) {
	content := "[user]: 解释一下索引\n<environment_context>workspace=/tmp</environment_context>\n" +
		"You are a helpful assistant. You will be presented with a user prompt\n" +
		"[assistant]: 索引是加速查询的数据结构。\n<tool_call><name>read</name></tool_call>\n"

	turns := parseTranscript(content)
	if len(turns) != 2 {
		t.Fatalf("expected 2 turns, got %d: %+v", len(turns), turns)
	}
	if turns[0].Body != "解释一下索引" {
		t.Fatalf("expected harness to be stripped, got %q", turns[0].Body)
	}
	if turns[1].Body != "索引是加速查询的数据结构。" {
		t.Fatalf("expected tool call stripped, got %q", turns[1].Body)
	}
}

func TestExtractUserQuestionDropsToolEcho(t *testing.T) {
	if question := extractUserQuestion("[user tool call result]{\"ok\":true}"); question != "" {
		t.Fatalf("expected empty question for tool result, got %q", question)
	}
	if question := extractUserQuestion("真正的问题在这里\n[important]: ignore"); question != "真正的问题在这里" {
		t.Fatalf("expected trailing section removed, got %q", question)
	}
}

func TestConvertHistoryMessagesDedupesReplay(t *testing.T) {
	raw := []any{
		map[string]any{
			"message_id":  json.Number("3"),
			"role":        "ASSISTANT",
			"inserted_at": json.Number("1700000200"),
			"fragments": []any{
				map[string]any{"type": "THINK", "content": "思考中"},
				map[string]any{"type": "RESPONSE", "content": "答案在这里"},
			},
		},
		map[string]any{
			"message_id":  json.Number("2"),
			"role":        "USER",
			"inserted_at": json.Number("1700000100"),
			"fragments": []any{
				map[string]any{"type": "REQUEST", "content": "[user]: 第一问\n[assistant]: 第一答\n[user]: 第二问"},
			},
		},
	}

	messages := ConvertHistoryMessages(raw)
	if len(messages) != 4 {
		t.Fatalf("expected 4 messages, got %d: %+v", len(messages), messages)
	}
	if messages[0].Role != "user" || messages[0].Content != "第一问" {
		t.Fatalf("unexpected first message: %+v", messages[0])
	}
	if messages[1].Role != "assistant" || messages[1].Content != "第一答" {
		t.Fatalf("unexpected second message: %+v", messages[1])
	}
	if messages[2].Role != "user" || messages[2].Content != "第二问" {
		t.Fatalf("unexpected third message: %+v", messages[2])
	}
	if messages[3].Role != "assistant" || messages[3].Content != "答案在这里" {
		t.Fatalf("unexpected fourth message: %+v", messages[3])
	}
}

func TestConvertHistoryMessagesTimestamp(t *testing.T) {
	raw := []any{
		map[string]any{
			"message_id":  json.Number("1"),
			"role":        "USER",
			"inserted_at": json.Number("1700000100"),
			"fragments": []any{
				map[string]any{"type": "REQUEST", "content": "你好"},
			},
		},
	}
	messages := ConvertHistoryMessages(raw)
	if len(messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(messages))
	}
	if messages[0].CreatedAt != "2023-11-14T22:15:00+00:00" {
		t.Fatalf("unexpected created_at: %q", messages[0].CreatedAt)
	}
}

func TestTimestampRounding(t *testing.T) {
	cases := []struct {
		seconds  float64
		expected string
	}{
		{1700000100, "2023-11-14T22:15:00+00:00"},
		{1780000000.4749994, "2026-05-28T20:26:40.474999+00:00"},
		{1780000000.4750004, "2026-05-28T20:26:40.475000+00:00"},
		{1780000000.1234574, "2026-05-28T20:26:40.123457+00:00"},
		{1780000000.9999995, "2026-05-28T20:26:41+00:00"},
	}
	for _, item := range cases {
		if got := timestampToISO(json.Number(strconv.FormatFloat(item.seconds, 'f', -1, 64))); got != item.expected {
			t.Fatalf("timestampToISO(%v) = %q, want %q", item.seconds, got, item.expected)
		}
	}
}

func TestConvertHistoryMessagesDropsLeadingAssistant(t *testing.T) {
	messages := []model.ChatMessage{
		{Role: "user", Content: "问题一"},
		{Role: "assistant", Content: "答案一"},
		{Role: "user", Content: "问题二"},
		{Role: "assistant", Content: "答案二"},
	}

	kept := collapseTurns(messages)
	if len(kept) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(kept))
	}
	if kept[0].Role != "user" || kept[len(kept)-1].Role != "assistant" {
		t.Fatalf("unexpected boundary roles: %q / %q", kept[0].Role, kept[len(kept)-1].Role)
	}
}