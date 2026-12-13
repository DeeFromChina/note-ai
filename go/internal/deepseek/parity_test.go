package deepseek

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"noteai/internal/model"
)

type expectedFile struct {
	History    map[string][]model.ChatMessage `json:"history"`
	Transcript map[string][]expectedTurn      `json:"transcript"`
	Question   map[string]string              `json:"question"`
}

type expectedTurn struct {
	Role string `json:"role"`
	Body string `json:"body"`
}

func loadJSON(t *testing.T, path string, target any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
}

func TestParityTranscript(t *testing.T) {
	var fixtures map[string]string
	loadJSON(t, filepath.Join("testdata", "transcript_fixtures.json"), &fixtures)
	var expected expectedFile
	loadJSON(t, filepath.Join("testdata", "python_expected.json"), &expected)

	for name, content := range fixtures {
		turns := parseTranscript(content)
		got := make([]expectedTurn, 0, len(turns))
		for _, turn := range turns {
			got = append(got, expectedTurn{Role: turn.Role, Body: turn.Body})
		}
		want := expected.Transcript[name]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("transcript %q mismatch:\n got %+v\nwant %+v", name, got, want)
		}
	}
}

func TestParityQuestion(t *testing.T) {
	var fixtures map[string]string
	loadJSON(t, filepath.Join("testdata", "question_fixtures.json"), &fixtures)
	var expected expectedFile
	loadJSON(t, filepath.Join("testdata", "python_expected.json"), &expected)

	for name, content := range fixtures {
		got := extractUserQuestion(content)
		want := expected.Question[name]
		if got != want {
			t.Errorf("question %q mismatch:\n got %q\nwant %q", name, got, want)
		}
	}
}

func TestParityHistory(t *testing.T) {
	var fixtures map[string][]any
	loadJSON(t, filepath.Join("testdata", "history_fixtures.json"), &fixtures)
	var expected expectedFile
	loadJSON(t, filepath.Join("testdata", "python_expected.json"), &expected)

	for name, raw := range fixtures {
		got := ConvertHistoryMessages(raw)
		want := expected.History[name]
		normalizeNowMarkers(got)
		if len(got) == 0 && len(want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("history %q mismatch:\n got %+v\nwant %+v", name, got, want)
		}
	}
}

func normalizeNowMarkers(messages []model.ChatMessage) {
	now := time.Now().UTC()
	for index := range messages {
		created := messages[index].CreatedAt
		if created == "" {
			continue
		}
		parsed, err := time.Parse("2006-01-02T15:04:05.000000-07:00", created)
		if err != nil {
			if fallback, err := time.Parse("2006-01-02T15:04:05-07:00", created); err == nil {
				parsed = fallback
			} else {
				continue
			}
		}
		if delta := parsed.Sub(now); delta < 2*time.Minute && delta > -2*time.Minute {
			messages[index].CreatedAt = "__NOW__"
		}
	}
}

func TestParitySeed(t *testing.T) {
	history := []model.ChatMessage{
		{Role: "user", Content: "用户提问一"},
		{Role: "assistant", Content: "助手回答一"},
	}
	got := buildSeedPrompt(history, "当前问题", DefaultMaxHistoryChars)
	if !strings.Contains(got, "【最近对话】") {
		t.Errorf("seed prompt should contain recent dialogue section: %q", got)
	}
	if !strings.Contains(got, "用户：用户提问一") || !strings.Contains(got, "助手：助手回答一") {
		t.Errorf("seed prompt should contain both turns: %q", got)
	}
	if strings.Contains(got, "【主题文档摘要】") {
		t.Errorf("seed prompt must not contain a topic summary section: %q", got)
	}
	if !strings.HasSuffix(got, "【当前问题】\n当前问题") {
		t.Errorf("seed prompt should end with the current question: %q", got)
	}

	if got := buildSeedPrompt(nil, "问题", DefaultMaxHistoryChars); got != "问题" {
		t.Errorf("empty history should return the bare question, got %q", got)
	}
}

func TestTrimHistoryKeepsWholeRounds(t *testing.T) {
	history := make([]model.ChatMessage, 0, 24)
	for index := 0; index < 12; index++ {
		history = append(history, model.ChatMessage{Role: "user", Content: "问"})
		history = append(history, model.ChatMessage{Role: "assistant", Content: "答"})
	}

	kept := trimHistory(history, DefaultSeedRounds, DefaultMaxHistoryChars)
	if len(kept) != DefaultSeedRounds*2 {
		t.Fatalf("rounds kept: got %d messages want %d", len(kept), DefaultSeedRounds*2)
	}
	if kept[0].Role != "user" || kept[len(kept)-1].Role != "assistant" {
		t.Errorf("history must be cut on round boundaries, got first=%q last=%q", kept[0].Role, kept[len(kept)-1].Role)
	}
	if kept[len(kept)-2].Content != "问" || kept[len(kept)-1].Content != "答" {
		t.Error("history should keep the most recent rounds")
	}

	kept = trimHistory(history, DefaultSeedRounds, 4)
	if len(kept) != 4 {
		t.Fatalf("degraded rounds: got %d messages want 4", len(kept))
	}

	kept = trimHistory(history, DefaultSeedRounds, 1)
	if len(kept) != 2 {
		t.Fatalf("single round must survive even when over budget: got %d messages", len(kept))
	}
}