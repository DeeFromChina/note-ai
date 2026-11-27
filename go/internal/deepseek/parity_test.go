package deepseek

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"noteai/internal/model"
)

type expectedFile struct {
	History    map[string][]model.ChatMessage `json:"history"`
	Transcript map[string][]expectedTurn      `json:"transcript"`
	Question   map[string]string              `json:"question"`
	Seed       map[string]string              `json:"seed"`
}

type expectedTurn struct {
	Role string `json:"role"`
	Body string `json:"body"`
}

type seedFixture struct {
	Recap    string              `json:"recap"`
	History  []model.ChatMessage `json:"history"`
	Question string              `json:"question"`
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
	var fixtures map[string]seedFixture
	loadJSON(t, filepath.Join("testdata", "seed_fixtures.json"), &fixtures)
	var expected expectedFile
	loadJSON(t, filepath.Join("testdata", "python_expected.json"), &expected)

	for name, fixture := range fixtures {
		got := buildSeedPrompt(fixture.Recap, fixture.History, fixture.Question, DefaultMaxHistoryChars, DefaultMaxRecapChars)
		want := expected.Seed[name]
		if got != want {
			t.Errorf("seed %q mismatch:\n got %q\nwant %q", name, got, want)
		}
	}
}
