package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type chatRequest struct {
	MaxTokens int `json:"max_tokens"`
}

func newFakeServer(t *testing.T, replies []map[string]any) (*httptest.Server, func() []int) {
	t.Helper()
	var mu sync.Mutex
	seen := make([]int, 0, len(replies))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload chatRequest
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		index := len(seen)
		seen = append(seen, payload.MaxTokens)
		mu.Unlock()
		if index >= len(replies) {
			index = len(replies) - 1
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(replies[index])
	}))
	return server, func() []int {
		mu.Lock()
		defer mu.Unlock()
		copied := make([]int, len(seen))
		copy(copied, seen)
		return copied
	}
}

func truncatedReply(reasoning string) map[string]any {
	return map[string]any{
		"choices": []any{
			map[string]any{
				"finish_reason": "length",
				"message": map[string]any{
					"role":              "assistant",
					"content":           "",
					"reasoning_content": reasoning,
				},
			},
		},
	}
}

func contentReply(content string) map[string]any {
	return map[string]any{
		"choices": []any{
			map[string]any{
				"finish_reason": "stop",
				"message": map[string]any{
					"role":    "assistant",
					"content": content,
				},
			},
		},
	}
}

func TestCreateChatCompletionRetriesAfterTruncation(t *testing.T) {
	server, maxTokensSeen := newFakeServer(t, []map[string]any{
		truncatedReply("思考过程太长被截断"),
		truncatedReply("第二次仍然被截断"),
		contentReply(`{"title":"T"}`),
	})
	defer server.Close()

	client := NewOpenAICompatibleClient(OpenAIConfig{BaseURL: server.URL, Model: "test", TimeoutSeconds: 5})
	content, err := client.CreateChatCompletionWithOptions([]Message{{Role: "user", Content: "hi"}}, Options{Temperature: 0.2, MaxTokens: 2048})
	if err != nil {
		t.Fatalf("completion: %v", err)
	}
	if content != `{"title":"T"}` {
		t.Fatalf("content: got %q", content)
	}

	seen := maxTokensSeen()
	if len(seen) != 3 {
		t.Fatalf("expected 3 attempts, got %d (%v)", len(seen), seen)
	}
	if seen[0] != 2048 || seen[1] != 4096 || seen[2] != 8192 {
		t.Fatalf("max_tokens should double each retry, got %v", seen)
	}
}

func TestCreateChatCompletionStopsAtCeiling(t *testing.T) {
	server, maxTokensSeen := newFakeServer(t, []map[string]any{
		truncatedReply("截断一"),
		truncatedReply("截断二"),
		truncatedReply("截断三"),
	})
	defer server.Close()

	client := NewOpenAICompatibleClient(OpenAIConfig{BaseURL: server.URL, Model: "test", TimeoutSeconds: 5})
	_, err := client.CreateChatCompletionWithOptions([]Message{{Role: "user", Content: "hi"}}, Options{Temperature: 0.2, MaxTokens: 12000})
	if err == nil {
		t.Fatal("expected truncation error after exhausting attempts")
	}

	seen := maxTokensSeen()
	if len(seen) > maxTokensAttempts {
		t.Fatalf("attempts must not exceed %d, got %d (%v)", maxTokensAttempts, len(seen), seen)
	}
	if seen[len(seen)-1] != maxTokensCeiling {
		t.Fatalf("last attempt should hit the ceiling, got %v", seen)
	}
}

func TestCreateChatCompletionUsesDefaultMaxTokens(t *testing.T) {
	server, maxTokensSeen := newFakeServer(t, []map[string]any{contentReply("ok")})
	defer server.Close()

	client := NewOpenAICompatibleClient(OpenAIConfig{BaseURL: server.URL, Model: "test", TimeoutSeconds: 5})
	if _, err := client.CreateChatCompletion([]Message{{Role: "user", Content: "hi"}}, 0.2); err != nil {
		t.Fatalf("completion: %v", err)
	}
	seen := maxTokensSeen()
	if len(seen) != 1 || seen[0] != defaultMaxTokens {
		t.Fatalf("default max_tokens should be %d, got %v", defaultMaxTokens, seen)
	}
}
