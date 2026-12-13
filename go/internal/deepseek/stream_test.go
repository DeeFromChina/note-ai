package deepseek

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type sseDeltaFixture struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type sseMetaFixture struct {
	MessageID             *int64         `json:"message_id"`
	ChatSessionID         string         `json:"chat_session_id"`
	Title                 string         `json:"title"`
	AutoContinue          bool           `json:"auto_continue"`
	HasPendingFragment    bool           `json:"has_pending_fragment"`
	IncompleteMessage     bool           `json:"incomplete_message"`
	Close                 map[string]any `json:"close"`
	Hint                  map[string]any `json:"hint"`
	AccumulatedTokenUsage int64          `json:"accumulated_token_usage"`
}

type sseCaseFixture struct {
	SSE    string            `json:"sse"`
	Deltas []sseDeltaFixture `json:"deltas"`
	Meta   sseMetaFixture    `json:"meta"`
}

func TestParseCompletionStreamMatchesPython(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "sse_fixtures.json"))
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}
	var cases []sseCaseFixture
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("decode fixtures: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("empty fixtures")
	}

	for index, testCase := range cases {
		meta := &StreamMetadata{}
		deltas := make([]StreamDelta, 0, len(testCase.Deltas))
		err := ParseCompletionStream(strings.NewReader(testCase.SSE), meta, func(delta StreamDelta) {
			deltas = append(deltas, delta)
		})
		if err != nil {
			t.Fatalf("case %d: parse stream: %v", index, err)
		}

		if len(deltas) != len(testCase.Deltas) {
			t.Errorf("case %d: got %d deltas, want %d (%v)", index, len(deltas), len(testCase.Deltas), deltas)
			continue
		}
		for offset, want := range testCase.Deltas {
			if deltas[offset].Kind != want.Kind || deltas[offset].Text != want.Text {
				t.Errorf("case %d delta %d: got %+v want %+v", index, offset, deltas[offset], want)
			}
		}

		assertMeta(t, index, meta, testCase.Meta)
	}
}

func assertMeta(t *testing.T, index int, meta *StreamMetadata, want sseMetaFixture) {
	t.Helper()

	switch {
	case want.MessageID == nil && meta.MessageID != nil:
		t.Errorf("case %d: message_id got %d, want nil", index, *meta.MessageID)
	case want.MessageID != nil && meta.MessageID == nil:
		t.Errorf("case %d: message_id got nil, want %d", index, *want.MessageID)
	case want.MessageID != nil && meta.MessageID != nil && *meta.MessageID != *want.MessageID:
		t.Errorf("case %d: message_id got %d, want %d", index, *meta.MessageID, *want.MessageID)
	}

	if meta.ChatSessionID != want.ChatSessionID {
		t.Errorf("case %d: chat_session_id got %q want %q", index, meta.ChatSessionID, want.ChatSessionID)
	}
	if meta.Title != want.Title {
		t.Errorf("case %d: title got %q want %q", index, meta.Title, want.Title)
	}
	if meta.AutoContinue != want.AutoContinue {
		t.Errorf("case %d: auto_continue got %v want %v", index, meta.AutoContinue, want.AutoContinue)
	}
	if meta.HasPendingFragment != want.HasPendingFragment {
		t.Errorf("case %d: has_pending_fragment got %v want %v", index, meta.HasPendingFragment, want.HasPendingFragment)
	}
	if meta.IncompleteMessage != want.IncompleteMessage {
		t.Errorf("case %d: incomplete_message got %v want %v", index, meta.IncompleteMessage, want.IncompleteMessage)
	}
	if meta.AccumulatedTokenUsage != want.AccumulatedTokenUsage {
		t.Errorf("case %d: accumulated_token_usage got %d want %d", index, meta.AccumulatedTokenUsage, want.AccumulatedTokenUsage)
	}
	if !equalAnyMap(meta.Close, want.Close) {
		t.Errorf("case %d: close got %v want %v", index, meta.Close, want.Close)
	}
	if !equalAnyMap(meta.Hint, want.Hint) {
		t.Errorf("case %d: hint got %v want %v", index, meta.Hint, want.Hint)
	}
}

func equalAnyMap(left, right map[string]any) bool {
	if len(left) != len(right) {
		return false
	}
	for key, leftValue := range left {
		rightValue, ok := right[key]
		if !ok {
			return false
		}
		if asText(leftValue) != asText(rightValue) {
			return false
		}
	}
	return true
}

func TestNormalizeKind(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"THINK", KindThinking},
		{"thinking", KindThinking},
		{" Reasoning ", KindThinking},
		{"SEARCH", KindSearch},
		{"search_result", KindSearch},
		{"WEB_SEARCH", KindSearch},
		{"RESPONSE", KindResponse},
		{"", KindResponse},
		{"TIP", KindAuxiliary},
		{"unknown_fragment", KindAuxiliary},
	}
	for _, testCase := range cases {
		if got := normalizeKind(testCase.input); got != testCase.want {
			t.Errorf("normalizeKind(%q): got %q want %q", testCase.input, got, testCase.want)
		}
	}
}
