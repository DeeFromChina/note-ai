package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
)

type chatPayloadFixture struct {
	SessionID     string         `json:"session_id"`
	SessionTitle  string         `json:"session_title"`
	Answer        string         `json:"answer"`
	TopicDegraded bool           `json:"topic_degraded"`
	TopicError    string         `json:"topic_error"`
	Messages      []messageShape `json:"messages"`
	TopicDocument map[string]any `json:"topic_document"`
	TopicMarkdown string         `json:"topic_markdown"`
}

type messageShape struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func TestAskPayloadMatchesPython(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "chat_payload_fixture.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var want chatPayloadFixture
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}

	service := newTestService(t)
	result, err := service.Ask("session-1", "小红书的商品供需关系怎么看", "local")
	if err != nil {
		t.Fatalf("ask: %v", err)
	}

	if result.SessionID != want.SessionID {
		t.Errorf("session_id: got %q want %q", result.SessionID, want.SessionID)
	}
	if result.Answer != want.Answer {
		t.Errorf("answer mismatch:\n got: %q\nwant: %q", result.Answer, want.Answer)
	}
	if result.TopicDegraded != want.TopicDegraded {
		t.Errorf("topic_degraded: got %v want %v", result.TopicDegraded, want.TopicDegraded)
	}
	if result.TopicError != want.TopicError {
		t.Errorf("topic_error: got %q want %q", result.TopicError, want.TopicError)
	}
	if service.sessionStore.GetTitle(result.SessionID) != want.SessionTitle {
		t.Errorf("session_title: got %q want %q", service.sessionStore.GetTitle(result.SessionID), want.SessionTitle)
	}

	messages := service.sessionStore.Load(result.SessionID)
	if len(messages) != len(want.Messages) {
		t.Fatalf("message count: got %d want %d", len(messages), len(want.Messages))
	}
	for index, wantMessage := range want.Messages {
		if messages[index].Role != wantMessage.Role || messages[index].Content != wantMessage.Content {
			t.Errorf("message %d: got (%q,%q) want (%q,%q)", index,
				messages[index].Role, messages[index].Content, wantMessage.Role, wantMessage.Content)
		}
		if messages[index].CreatedAt == "" {
			t.Errorf("message %d missing created_at", index)
		}
	}

	gotDocument := topicDocumentMap(result.TopicDocument)
	assertMapParity(t, "topic_document", gotDocument, want.TopicDocument, "")

	if !reflect.DeepEqual(normalizeList(result.TopicDocument.KeyPoints), normalizeList(stringSliceFrom(want.TopicDocument["key_points"]))) {
		t.Errorf("key_points mismatch: got %v want %v", result.TopicDocument.KeyPoints, want.TopicDocument["key_points"])
	}

	gotMarkdown, err := os.ReadFile(result.TopicMarkdownPath)
	if err != nil {
		t.Fatalf("read markdown: %v", err)
	}
	if normalizeMarkdown(string(gotMarkdown)) != normalizeMarkdown(want.TopicMarkdown) {
		t.Errorf("topic_markdown mismatch:\n--- got ---\n%s\n--- want ---\n%s", string(gotMarkdown), want.TopicMarkdown)
	}
}

var markdownTimestampPattern = regexp.MustCompile(`> 最后更新: .*`)

func normalizeMarkdown(markdown string) string {
	return markdownTimestampPattern.ReplaceAllString(markdown, "> 最后更新: <timestamp>")
}

func topicDocumentMap(document any) map[string]any {
	encoded, err := json.Marshal(document)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil
	}
	delete(out, "updated_at")
	return out
}

func assertMapParity(t *testing.T, path string, got, want map[string]any, prefix string) {
	t.Helper()
	for key, wantValue := range want {
		if key == "updated_at" {
			continue
		}
		gotValue, ok := got[key]
		if !ok {
			t.Errorf("%s%s.%s missing", prefix, path, key)
			continue
		}
		switch wantTyped := wantValue.(type) {
		case []any:
			gotList, ok := gotValue.([]any)
			if !ok {
				t.Errorf("%s%s.%s type: got %T want []any", prefix, path, key, gotValue)
				continue
			}
			if len(gotList) != len(wantTyped) {
				t.Errorf("%s%s.%s length: got %d want %d", prefix, path, key, len(gotList), len(wantTyped))
				continue
			}
			for index := range wantTyped {
				gotMap, gotIsMap := gotList[index].(map[string]any)
				wantMap, wantIsMap := wantTyped[index].(map[string]any)
				if gotIsMap && wantIsMap {
					assertMapParity(t, path+"."+key+"[]", gotMap, wantMap, prefix)
					continue
				}
				if !reflect.DeepEqual(gotList[index], wantTyped[index]) {
					t.Errorf("%s%s.%s[%d]: got %v want %v", prefix, path, key, index, gotList[index], wantTyped[index])
				}
			}
		default:
			if !reflect.DeepEqual(gotValue, wantValue) {
				t.Errorf("%s%s.%s: got %v want %v", prefix, path, key, gotValue, wantValue)
			}
		}
	}
}

func stringSliceFrom(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func normalizeList(value []string) []string {
	if value == nil {
		return []string{}
	}
	return value
}
