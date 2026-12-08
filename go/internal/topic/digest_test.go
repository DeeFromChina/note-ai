package topic

import (
	"errors"
	"strings"
	"testing"

	"noteai/internal/llm"
	"noteai/internal/model"
)

func TestSplitDigestChunksRespectsBudget(t *testing.T) {
	messages := []DigestMessage{
		{Seq: 1, Role: "user", Content: strings.Repeat("问", 1000)},
		{Seq: 2, Role: "assistant", Content: strings.Repeat("答", 1000)},
		{Seq: 3, Role: "user", Content: strings.Repeat("问", 1000)},
		{Seq: 4, Role: "assistant", Content: strings.Repeat("答", 1000)},
	}
	chunks := splitDigestChunks(messages, 2500)
	if len(chunks) < 2 {
		t.Fatalf("expected messages split across chunks, got %d", len(chunks))
	}
	for index, chunk := range chunks {
		if len(chunk.Messages) == 0 {
			t.Fatalf("chunk %d is empty", index)
		}
	}
	if chunks[0].Messages[0].Seq != 1 {
		t.Fatalf("first chunk should start at seq 1, got %d", chunks[0].Messages[0].Seq)
	}
	if chunks[len(chunks)-1].lastSeq() != 4 {
		t.Fatalf("last chunk should end at seq 4, got %d", chunks[len(chunks)-1].lastSeq())
	}
}

func TestSplitDigestChunksSplitsOversizedMessageWithOverlap(t *testing.T) {
	content := strings.Repeat("长", 3000)
	message := DigestMessage{Seq: 7, Role: "assistant", Content: content}
	chunks := splitDigestChunks([]DigestMessage{message}, 1000)
	if len(chunks) < 2 {
		t.Fatalf("oversized message should be split, got %d chunks", len(chunks))
	}
	for _, chunk := range chunks {
		if chunk.Messages[0].Seq != 7 {
			t.Fatalf("split pieces should keep original seq, got %d", chunk.Messages[0].Seq)
		}
	}
	window := 1000 - digestMessageCost
	step := window - digestChunkOverlap
	if step <= 0 {
		t.Fatalf("unexpected step %d", step)
	}
	first := []rune(chunks[0].Messages[0].Content)
	second := []rune(chunks[1].Messages[0].Content)
	if len(first) != window {
		t.Fatalf("first piece length: got %d want %d", len(first), window)
	}
	tail := first[len(first)-digestChunkOverlap:]
	if string(tail) != string(second[:digestChunkOverlap]) {
		t.Fatal("adjacent pieces should overlap by digestChunkOverlap")
	}
}

func TestSplitDigestChunksCursorAdvancesOnlyAfterFullMessage(t *testing.T) {
	message := DigestMessage{Seq: 5, Role: "assistant", Content: strings.Repeat("长", 2000)}
	chunks := splitDigestChunks([]DigestMessage{message}, 1000)
	if len(chunks) < 2 {
		t.Fatalf("oversized message should be split, got %d chunks", len(chunks))
	}
	for index, chunk := range chunks {
		if index == len(chunks)-1 {
			continue
		}
		if chunk.lastSeq() != 0 {
			t.Fatalf("partial piece %d must not advance the cursor, got %d", index, chunk.lastSeq())
		}
	}
	if chunks[len(chunks)-1].lastSeq() != 5 {
		t.Fatalf("last piece should advance the cursor to 5, got %d", chunks[len(chunks)-1].lastSeq())
	}
}

func TestDigestIncrementalSkipsAlreadyDigestedMessages(t *testing.T) {
	client := &captureClient{responses: []string{
		`{"title":"T","overview":"O","outline":[{"title":"新话题","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
	}}
	updater := NewUpdater(client)

	existing := &model.TopicDocument{
		Title:       "T",
		DigestedSeq: 2,
		Outline:     []model.OutlineNode{{Title: "旧话题", Status: statusDiscussed}},
	}

	messages := []DigestMessage{
		{Seq: 1, Role: "user", Content: "旧问题"},
		{Seq: 2, Role: "assistant", Content: "旧回答"},
		{Seq: 3, Role: "user", Content: "新问题"},
		{Seq: 4, Role: "assistant", Content: "新回答"},
	}
	document, err := updater.DigestIncremental(messages, existing, 2, nil)
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if len(client.calls) != 1 {
		t.Fatalf("expected a single chunk call, got %d", len(client.calls))
	}
	prompt := client.calls[0].Messages[len(client.calls[0].Messages)-1].Content
	if strings.Contains(prompt, "旧问题") || strings.Contains(prompt, "旧回答") {
		t.Fatal("already digested messages must not be sent again")
	}
	if !strings.Contains(prompt, "新问题") {
		t.Fatal("incremental messages should be sent")
	}
	if document.DigestedSeq != 4 {
		t.Fatalf("digested_seq: got %d want 4", document.DigestedSeq)
	}
	if len(document.Outline) != 2 {
		t.Fatalf("expected merged outline with both nodes, got %+v", document.Outline)
	}
	if document.Outline[0].Title != "新话题" || document.Outline[1].Title != "旧话题" {
		t.Fatalf("new node should lead and old node should be kept, got %+v", document.Outline)
	}
}

func TestDigestIncrementalKeepsOldOutlineContent(t *testing.T) {
	client := &captureClient{responses: []string{
		`{"title":"T","overview":"新增概览","outline":[{"title":"新话题","summary":"","status":"已讨论","children":[]}],"key_points":["新观点"],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
	}}
	updater := NewUpdater(client)

	existing := &model.TopicDocument{
		Title:       "T",
		Overview:    "旧概览",
		Outline:     []model.OutlineNode{{Title: "旧话题", Status: statusDiscussed}},
		KeyPoints:   []string{"旧观点"},
		DigestedSeq: 1,
	}

	document, err := updater.DigestIncremental([]DigestMessage{
		{Seq: 2, Role: "user", Content: "继续聊新话题"},
		{Seq: 3, Role: "assistant", Content: "好的"},
	}, existing, 2, nil)
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	found := false
	for _, node := range document.Outline {
		if node.Title == "旧话题" {
			found = true
		}
	}
	if !found {
		t.Fatalf("incremental merge must keep untouched old nodes, got %+v", document.Outline)
	}
	if !containsString(document.KeyPoints, "旧观点") || !containsString(document.KeyPoints, "新观点") {
		t.Fatalf("key points should accumulate, got %+v", document.KeyPoints)
	}
	if document.Overview != "新增概览" {
		t.Fatalf("overview should be refreshed by the new chunk, got %q", document.Overview)
	}
}

func TestDigestIncrementalReportsProgressPerChunk(t *testing.T) {
	client := &captureClient{responses: []string{
		`{"title":"T","overview":"O","outline":[{"title":"第一段","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
		`{"title":"T","overview":"O","outline":[{"title":"第二段","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
	}}
	updater := NewUpdater(client)

	var progressed []int64
	document, err := updater.DigestChunks([]DigestMessage{
		{Seq: 1, Role: "user", Content: strings.Repeat("甲", 4000)},
		{Seq: 2, Role: "assistant", Content: strings.Repeat("乙", 4000)},
	}, model.TopicDocument{Outline: []model.OutlineNode{}}, 1, func(updated model.TopicDocument) {
		progressed = append(progressed, updated.DigestedSeq)
	})
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if len(progressed) != 2 {
		t.Fatalf("expected one progress callback per chunk, got %d", len(progressed))
	}
	if progressed[0] != 1 || progressed[1] != 2 {
		t.Fatalf("digested_seq should advance per chunk, got %+v", progressed)
	}
	if document.DigestedSeq != 2 {
		t.Fatalf("final digested_seq: got %d want 2", document.DigestedSeq)
	}
}

func TestDigestChunksReturnsProgressOnFailure(t *testing.T) {
	client := &captureClient{responses: []string{
		`{"title":"T","overview":"O","outline":[{"title":"第一段","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
		`not json`,
	}}
	updater := NewUpdater(client)

	document, err := updater.DigestChunks([]DigestMessage{
		{Seq: 1, Role: "user", Content: strings.Repeat("甲", 4000)},
		{Seq: 2, Role: "assistant", Content: strings.Repeat("乙", 4000)},
	}, model.TopicDocument{Outline: []model.OutlineNode{}}, 1, nil)
	if err == nil {
		t.Fatal("expected failure on malformed JSON chunk")
	}
	if document.DigestedSeq != 1 {
		t.Fatalf("failed chunk must not advance cursor, got %d", document.DigestedSeq)
	}
	if len(document.Outline) != 1 || document.Outline[0].Title != "第一段" {
		t.Fatalf("successful chunk result should be kept, got %+v", document.Outline)
	}
}

func TestDigestIncrementalWithNoNewMessages(t *testing.T) {
	client := &captureClient{}
	updater := NewUpdater(client)

	existing := &model.TopicDocument{Title: "T", DigestedSeq: 9, Outline: []model.OutlineNode{}}
	document, err := updater.DigestIncremental(nil, existing, 4, nil)
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if len(client.calls) != 0 {
		t.Fatalf("no new messages should not call the model, got %d calls", len(client.calls))
	}
	if document.DigestedSeq != 9 {
		t.Fatalf("digested_seq should stay untouched, got %d", document.DigestedSeq)
	}
	if document.Turns != 4 {
		t.Fatalf("turns should follow session meta, got %d", document.Turns)
	}
}

func TestDigestChunksPropagatesClientError(t *testing.T) {
	updater := NewUpdater(errClient{})
	_, err := updater.DigestChunks([]DigestMessage{{Seq: 1, Role: "user", Content: "问题"}}, model.TopicDocument{}, 1, nil)
	if !errors.Is(err, errClientBoom) {
		t.Fatalf("client error should be propagated, got %v", err)
	}
}

var errClientBoom = errors.New("boom")

type errClient struct{}

func (errClient) CreateChatCompletion(messages []llm.Message, temperature float64) (string, error) {
	return "", errClientBoom
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
