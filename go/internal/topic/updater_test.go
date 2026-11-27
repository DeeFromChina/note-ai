package topic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"noteai/internal/llm"
	"noteai/internal/model"
)

type promptCallFixture struct {
	Messages    []llm.Message `json:"messages"`
	Temperature float64       `json:"temperature"`
}

type promptFixture struct {
	Calls []promptCallFixture `json:"calls"`
}

type captureClient struct {
	responses []string
	calls     []promptCallFixture
}

func (c *captureClient) CreateChatCompletion(messages []llm.Message, temperature float64) (string, error) {
	c.calls = append(c.calls, promptCallFixture{Messages: messages, Temperature: temperature})
	index := len(c.calls) - 1
	if index < len(c.responses) {
		return c.responses[index], nil
	}
	return "[]", nil
}

func TestUpdaterPromptsMatchPython(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "prompt_fixtures.json"))
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}
	var fixture promptFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("decode fixtures: %v", err)
	}
	if len(fixture.Calls) != 2 {
		t.Fatalf("expected 2 prompt calls, got %d", len(fixture.Calls))
	}

	client := &captureClient{responses: []string{
		`{"title":"T","overview":"O","outline":[],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
		"[]",
	}}
	updater := NewUpdater(client)

	messages := []model.ChatMessage{
		{Role: "user", Content: "商品的供需关系怎么看"},
		{Role: "assistant", Content: "可以从供应端和需求端看"},
	}
	if _, err := updater.Update(messages, "商品的供需关系怎么看", "可以从供应端和需求端看", nil); err != nil {
		t.Fatalf("update: %v", err)
	}

	if len(client.calls) != len(fixture.Calls) {
		t.Fatalf("got %d calls, want %d", len(client.calls), len(fixture.Calls))
	}
	for index, want := range fixture.Calls {
		got := client.calls[index]
		if got.Temperature != want.Temperature {
			t.Errorf("call %d temperature: got %v want %v", index, got.Temperature, want.Temperature)
		}
		if len(got.Messages) != len(want.Messages) {
			t.Errorf("call %d message count: got %d want %d", index, len(got.Messages), len(want.Messages))
			continue
		}
		for offset, wantMessage := range want.Messages {
			if got.Messages[offset] != wantMessage {
				t.Errorf("call %d message %d mismatch:\n got: %q\nwant: %q", index, offset, got.Messages[offset].Content, wantMessage.Content)
			}
		}
	}
}
