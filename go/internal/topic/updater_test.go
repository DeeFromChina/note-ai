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
	MaxTokens   int           `json:"max_tokens"`
}

type promptFixture struct {
	Calls []promptCallFixture `json:"calls"`
}

type captureClient struct {
	responses []string
	calls     []promptCallFixture
}

func (c *captureClient) CreateChatCompletion(messages []llm.Message, temperature float64) (string, error) {
	return c.CreateChatCompletionWithOptions(messages, llm.Options{Temperature: temperature})
}

func (c *captureClient) CreateChatCompletionWithOptions(messages []llm.Message, options llm.Options) (string, error) {
	c.calls = append(c.calls, promptCallFixture{Messages: messages, Temperature: options.Temperature, MaxTokens: options.MaxTokens})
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
	if len(fixture.Calls) != 1 {
		t.Fatalf("expected 1 prompt call, got %d", len(fixture.Calls))
	}

	client := &captureClient{responses: []string{
		`{"title":"T","overview":"O","outline":[],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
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
		if got.MaxTokens != want.MaxTokens {
			t.Errorf("call %d max_tokens: got %d want %d", index, got.MaxTokens, want.MaxTokens)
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

func TestUpdaterPrunesStaleNodes(t *testing.T) {
	client := &captureClient{responses: []string{
		`{"title":"T","overview":"O","outline":[
			{"title":"商品概况","summary":"","status":"已讨论","children":[]},
			{"title":"渠道与竞争","summary":"","status":"建议补充","children":[]}
		],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
	}}
	updater := NewUpdater(client)

	existing := &model.TopicDocument{
		Title: "T",
		Outline: []model.OutlineNode{
			{Title: "商品概况", Status: "已讨论", Hits: 3},
			{Title: "渠道与竞争", Status: "建议补充", Source: sourceSeed, Misses: dropThreshold(sourceSeed) - 1},
		},
		Turns: 2,
	}

	document, err := updater.Update([]model.ChatMessage{
		{Role: "user", Content: "继续聊商品概况"},
		{Role: "assistant", Content: "好的"},
	}, "继续聊商品概况", "好的", existing)
	if err != nil {
		t.Fatalf("update: %v", err)
	}

	for _, node := range document.Outline {
		if node.Title == "渠道与竞争" {
			t.Fatalf("stale seed node should be pruned once misses accumulate, got %+v", node)
		}
	}
	if len(document.Outline) != 1 || document.Outline[0].Title != "商品概况" {
		t.Fatalf("expected only the discussed node kept, got %+v", document.Outline)
	}
}

func TestUpdaterDemotesDiscussedNodeAfterLongAbsence(t *testing.T) {
	client := &captureClient{responses: []string{
		`{"title":"T","overview":"O","outline":[
			{"title":"旧话题","summary":"","status":"已讨论","children":[]}
		],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
	}}
	updater := NewUpdater(client)

	existing := &model.TopicDocument{
		Title:   "T",
		Outline: []model.OutlineNode{{Title: "旧话题", Status: "已讨论", Hits: 2, Misses: demoteDiscussedMisses - 1}},
		Turns:   4,
	}

	document, err := updater.Update([]model.ChatMessage{
		{Role: "user", Content: "聊点别的"},
		{Role: "assistant", Content: "好"},
	}, "聊点别的", "好", existing)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(document.Outline) != 1 {
		t.Fatalf("expected node kept, got %+v", document.Outline)
	}
	if document.Outline[0].Status != statusPending {
		t.Fatalf("expected discussed node demoted to pending, got %q", document.Outline[0].Status)
	}
}

func TestUpdaterDemotesPendingNodeAfterAbsence(t *testing.T) {
	client := &captureClient{responses: []string{
		`{"title":"T","overview":"O","outline":[
			{"title":"待办话题","summary":"","status":"待展开","children":[]}
		],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
	}}
	updater := NewUpdater(client)

	existing := &model.TopicDocument{
		Title:   "T",
		Outline: []model.OutlineNode{{Title: "待办话题", Status: statusPending, Hits: 1, Misses: demotePendingMisses - 1}},
		Turns:   3,
	}

	document, err := updater.Update([]model.ChatMessage{
		{Role: "user", Content: "换个方向"},
		{Role: "assistant", Content: "好"},
	}, "换个方向", "好", existing)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(document.Outline) != 1 {
		t.Fatalf("expected node kept, got %+v", document.Outline)
	}
	if document.Outline[0].Status != statusSuggested {
		t.Fatalf("expected pending node demoted to suggested, got %q", document.Outline[0].Status)
	}
}

func TestUpdaterKeepsTurnCountGrowing(t *testing.T) {
	client := &captureClient{responses: []string{
		`{"title":"T","overview":"O","outline":[],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
	}}
	updater := NewUpdater(client)

	existing := &model.TopicDocument{Title: "T", Turns: 25}
	document, err := updater.Update([]model.ChatMessage{
		{Role: "user", Content: "继续"},
		{Role: "assistant", Content: "好"},
	}, "继续", "好", existing)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if document.Turns != 26 {
		t.Fatalf("expected turns to keep growing past window, got %d", document.Turns)
	}
}
