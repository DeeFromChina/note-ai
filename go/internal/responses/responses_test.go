package responses

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type parseIDFixture struct {
	Input string `json:"input"`
	Out   []any  `json:"out"`
}

type buildIDFixture struct {
	Session string `json:"session"`
	Mid     *int64 `json:"mid"`
	Out     string `json:"out"`
}

type textFixture struct {
	Input any    `json:"input"`
	Out   string `json:"out"`
}

type normalizeFixture struct {
	Input any      `json:"input"`
	Out   []string `json:"out"`
}

type tokenFixture struct {
	Input string `json:"input"`
	Out   int    `json:"out"`
}

type requestFixture struct {
	Input map[string]any `json:"input"`
	Out   struct {
		SessionID string `json:"session_id"`
		Messages  []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		Question           string `json:"question"`
		Instructions       string `json:"instructions"`
		Stream             bool   `json:"stream"`
		Model              string `json:"model"`
		PreviousResponseID string `json:"previous_response_id"`
	} `json:"out"`
}

type sseFixture struct {
	Event string         `json:"event"`
	Data  map[string]any `json:"data"`
	Out   string         `json:"out"`
}

type responsesFixtures struct {
	ParseResponseID []parseIDFixture   `json:"parse_response_id"`
	BuildResponseID []buildIDFixture   `json:"build_response_id"`
	FlattenText     []textFixture      `json:"flatten_text"`
	NormalizeInput  []normalizeFixture `json:"normalize_input_item"`
	EstimateTokens  []tokenFixture     `json:"estimate_tokens"`
	ParseRequest    []requestFixture   `json:"parse_request"`
	RenderSSE       []sseFixture       `json:"render_sse"`
}

func loadResponsesFixtures(t *testing.T) responsesFixtures {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "responses_fixtures.json"))
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}
	var fixtures responsesFixtures
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatalf("decode fixtures: %v", err)
	}
	return fixtures
}

func TestParseResponseIDMatchesPython(t *testing.T) {
	fixtures := loadResponsesFixtures(t)
	for _, fixture := range fixtures.ParseResponseID {
		sessionID, messageID := ParseResponseID(fixture.Input)
		wantSession, _ := fixture.Out[0].(string)
		if sessionID != wantSession {
			t.Errorf("parse %q session: got %q want %q", fixture.Input, sessionID, wantSession)
		}
		wantMessage := fixture.Out[1]
		if wantMessage == nil {
			if messageID != nil {
				t.Errorf("parse %q message: got %d want nil", fixture.Input, *messageID)
			}
			continue
		}
		value, ok := wantMessage.(float64)
		if !ok {
			t.Errorf("parse %q: unexpected fixture message type %T", fixture.Input, wantMessage)
			continue
		}
		if messageID == nil {
			t.Errorf("parse %q message: got nil want %v", fixture.Input, value)
			continue
		}
		if *messageID != int64(value) {
			t.Errorf("parse %q message: got %d want %v", fixture.Input, *messageID, value)
		}
	}
}

func TestBuildResponseIDMatchesPython(t *testing.T) {
	fixtures := loadResponsesFixtures(t)
	for _, fixture := range fixtures.BuildResponseID {
		got := BuildResponseID(fixture.Session, fixture.Mid)
		if got != fixture.Out {
			t.Errorf("build %q/%v: got %q want %q", fixture.Session, fixture.Mid, got, fixture.Out)
		}
	}
}

func TestFlattenTextMatchesPython(t *testing.T) {
	fixtures := loadResponsesFixtures(t)
	for index, fixture := range fixtures.FlattenText {
		got := flattenText(fixture.Input)
		if got != fixture.Out {
			t.Errorf("flatten %d: got %q want %q", index, got, fixture.Out)
		}
	}
}

func TestNormalizeInputItemMatchesPython(t *testing.T) {
	fixtures := loadResponsesFixtures(t)
	for index, fixture := range fixtures.NormalizeInput {
		role, content, ok := normalizeInputItem(fixture.Input)
		if fixture.Out == nil {
			if ok {
				t.Errorf("normalize %d: got (%q,%q) want nil", index, role, content)
			}
			continue
		}
		if !ok {
			t.Errorf("normalize %d: got nil want %v", index, fixture.Out)
			continue
		}
		if role != fixture.Out[0] || content != fixture.Out[1] {
			t.Errorf("normalize %d: got (%q,%q) want %v", index, role, content, fixture.Out)
		}
	}
}

func TestEstimateTokensMatchesPython(t *testing.T) {
	fixtures := loadResponsesFixtures(t)
	for _, fixture := range fixtures.EstimateTokens {
		got := estimateTokens(fixture.Input)
		if got != fixture.Out {
			t.Errorf("estimate %q: got %d want %d", fixture.Input, got, fixture.Out)
		}
	}
}

func TestParseRequestMatchesPython(t *testing.T) {
	fixtures := loadResponsesFixtures(t)
	for index, fixture := range fixtures.ParseRequest {
		request := ParseRequest(fixture.Input)

		if fixture.Out.PreviousResponseID != "" || fixture.Input["conversation"] != nil {
			if request.SessionID != fixture.Out.SessionID {
				t.Errorf("request %d session_id: got %q want %q", index, request.SessionID, fixture.Out.SessionID)
			}
		} else if request.SessionID == "" {
			t.Errorf("request %d session_id should be generated", index)
		}

		if request.Question != fixture.Out.Question {
			t.Errorf("request %d question: got %q want %q", index, request.Question, fixture.Out.Question)
		}
		if request.Instructions != fixture.Out.Instructions {
			t.Errorf("request %d instructions: got %q want %q", index, request.Instructions, fixture.Out.Instructions)
		}
		if request.Stream != fixture.Out.Stream {
			t.Errorf("request %d stream: got %v want %v", index, request.Stream, fixture.Out.Stream)
		}
		if request.Model != fixture.Out.Model {
			t.Errorf("request %d model: got %q want %q", index, request.Model, fixture.Out.Model)
		}
		if request.PreviousResponseID != fixture.Out.PreviousResponseID {
			t.Errorf("request %d previous_response_id: got %q want %q", index, request.PreviousResponseID, fixture.Out.PreviousResponseID)
		}
		if len(request.Messages) != len(fixture.Out.Messages) {
			t.Errorf("request %d message count: got %d want %d", index, len(request.Messages), len(fixture.Out.Messages))
			continue
		}
		for offset, want := range fixture.Out.Messages {
			if request.Messages[offset].Role != want.Role || request.Messages[offset].Content != want.Content {
				t.Errorf("request %d message %d: got (%q,%q) want (%q,%q)", index, offset,
					request.Messages[offset].Role, request.Messages[offset].Content, want.Role, want.Content)
			}
		}
	}
}

func TestRenderSSEMatchesPython(t *testing.T) {
	fixtures := loadResponsesFixtures(t)
	for _, fixture := range fixtures.RenderSSE {
		got, err := RenderSSE(fixture.Event, fixture.Data)
		if err != nil {
			t.Fatalf("render sse: %v", err)
		}

		gotEvent, gotData, ok := splitSSE(string(got))
		if !ok {
			t.Fatalf("render sse: malformed output %q", string(got))
		}
		wantEvent, wantData, ok := splitSSE(fixture.Out)
		if !ok {
			t.Fatalf("render sse: malformed fixture %q", fixture.Out)
		}
		if gotEvent != wantEvent {
			t.Errorf("render sse event: got %q want %q", gotEvent, wantEvent)
		}

		var gotPayload, wantPayload map[string]any
		if err := json.Unmarshal([]byte(gotData), &gotPayload); err != nil {
			t.Fatalf("render sse: decode output: %v", err)
		}
		if err := json.Unmarshal([]byte(wantData), &wantPayload); err != nil {
			t.Fatalf("render sse: decode fixture: %v", err)
		}
		if !reflect.DeepEqual(gotPayload, wantPayload) {
			t.Errorf("render sse data: got %v want %v", gotPayload, wantPayload)
		}
	}
}

func splitSSE(raw string) (string, string, bool) {
	lines := strings.Split(raw, "\n")
	var eventName, data string
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "event: "):
			eventName = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		}
	}
	return eventName, data, eventName != "" && data != ""
}
