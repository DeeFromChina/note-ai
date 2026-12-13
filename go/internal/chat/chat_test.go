package chat

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"noteai/internal/config"
	"noteai/internal/deepseek"
	"noteai/internal/llm"
	"noteai/internal/model"
	"noteai/internal/store"
)

type demoAnswerer struct {
	client llm.Client
}

func (d demoAnswerer) Ask(localSessionID, question string, history []model.ChatMessage, recap string, options deepseek.CompletionOptions) (deepseek.DeepSeekReply, error) {
	text, err := d.client.CreateChatCompletion([]llm.Message{{Role: "user", Content: question}}, 0.5)
	if err != nil {
		return deepseek.DeepSeekReply{}, err
	}
	return deepseek.DeepSeekReply{Text: text}, nil
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	return newTestServiceWithDigestClient(t, llm.NewDemoClient())
}

type streamingAnswerer struct {
	client llm.Client
}

func (s streamingAnswerer) Ask(localSessionID, question string, history []model.ChatMessage, recap string, options deepseek.CompletionOptions) (deepseek.DeepSeekReply, error) {
	text, err := s.client.CreateChatCompletion([]llm.Message{{Role: "user", Content: question}}, 0.5)
	if err != nil {
		return deepseek.DeepSeekReply{}, err
	}
	return deepseek.DeepSeekReply{Text: text}, nil
}

func (s streamingAnswerer) AskStream(localSessionID, question string, history []model.ChatMessage, recap string, options deepseek.CompletionOptions, emit func(deepseek.StreamDelta)) (deepseek.DeepSeekReply, error) {
	reply, err := s.Ask(localSessionID, question, history, recap, options)
	if err != nil {
		return deepseek.DeepSeekReply{}, err
	}
	for _, chunk := range splitRunes(reply.Text, 3) {
		emit(deepseek.StreamDelta{Kind: deepseek.KindResponse, Text: chunk})
	}
	emit(deepseek.StreamDelta{Kind: deepseek.KindThinking, Text: "内部推理"})
	return reply, nil
}

func splitRunes(text string, size int) []string {
	runes := []rune(text)
	if size <= 0 {
		return []string{text}
	}
	chunks := make([]string, 0, len(runes)/size+1)
	for start := 0; start < len(runes); start += size {
		end := start + size
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, string(runes[start:end]))
	}
	return chunks
}

func TestAskStreamEmitsDeltasAndAnswer(t *testing.T) {
	service := newTestService(t)
	streamer := streamingAnswerer{client: llm.NewDemoClient()}
	service.manager = func() Answerer { return streamer }

	var deltas []string
	var thinking []string
	var answerDone string
	result, err := service.AskStream("session-stream", "随便聊聊", "local", deepseek.CompletionOptions{}, StreamCallbacks{
		Delta:      func(text string) { deltas = append(deltas, text) },
		Thinking:   func(text string) { thinking = append(thinking, text) },
		AnswerDone: func(answer string) { answerDone = answer },
	})
	if err != nil {
		t.Fatalf("ask stream: %v", err)
	}
	if len(deltas) == 0 {
		t.Fatal("expected streamed deltas")
	}
	if joined := strings.Join(deltas, ""); joined != result.Answer {
		t.Errorf("deltas join: got %q want %q", joined, result.Answer)
	}
	if answerDone != result.Answer {
		t.Errorf("answer done: got %q want %q", answerDone, result.Answer)
	}
	if joined := strings.Join(thinking, ""); joined != "内部推理" {
		t.Errorf("thinking stream: got %q want %q", joined, "内部推理")
	}
	for _, delta := range deltas {
		if strings.Contains(delta, "内部推理") {
			t.Errorf("thinking delta must not be emitted as answer: %q", delta)
		}
	}
}

func TestAskStreamFallsBackToSyncAnswerer(t *testing.T) {
	service := newTestService(t)

	var deltas []string
	result, err := service.AskStream("session-fallback", "随便聊聊", "local", deepseek.CompletionOptions{}, StreamCallbacks{
		Delta: func(text string) { deltas = append(deltas, text) },
	})
	if err != nil {
		t.Fatalf("ask stream: %v", err)
	}
	if len(deltas) != 0 {
		t.Errorf("sync answerer should not emit deltas: %v", deltas)
	}
	if result.Answer == "" {
		t.Fatal("expected answer")
	}
}

func newTestServiceWithDigestClient(t *testing.T, digestClient llm.Client) *Service {
	t.Helper()
	dataDir := t.TempDir()
	sessions, err := store.NewSessionStore(dataDir)
	if err != nil {
		t.Fatalf("session store: %v", err)
	}
	topics, err := store.NewTopicStore(dataDir)
	if err != nil {
		t.Fatalf("topic store: %v", err)
	}
	settings := config.Settings{DataDir: dataDir, TimeoutSeconds: 5}
	answerer := demoAnswerer{client: llm.NewDemoClient()}
	return NewService(settings, digestClient, func() Answerer { return answerer }, sessions, topics)
}

func TestAskPersistsMessagesAndTopic(t *testing.T) {
	service := newTestService(t)
	result, err := service.Ask("session-1", "小红书的商品供需关系怎么看", "local")
	if err != nil {
		t.Fatalf("ask: %v", err)
	}

	if result.SessionID != "session-1" {
		t.Errorf("session id: got %q want %q", result.SessionID, "session-1")
	}
	if result.Answer == "" {
		t.Error("answer should not be empty")
	}
	if result.TopicDegraded {
		t.Errorf("topic should not be degraded: %s", result.TopicError)
	}
	if result.TopicDocument.Turns != 1 {
		t.Errorf("turns: got %d want 1", result.TopicDocument.Turns)
	}
	if len(result.TopicDocument.Outline) == 0 {
		t.Error("outline should be populated for supply/demand discussion")
	}
	if result.TopicDocument.UpdatedAt == "" {
		t.Error("updated_at should be set")
	}

	messages := service.sessionStore.Load("session-1")
	if len(messages) != 2 {
		t.Fatalf("messages: got %d want 2", len(messages))
	}
	if messages[0].Role != "user" || messages[0].Content != "小红书的商品供需关系怎么看" {
		t.Errorf("unexpected first message: %+v", messages[0])
	}
	if messages[1].Role != "assistant" || messages[1].Content != result.Answer {
		t.Errorf("unexpected second message: %+v", messages[1])
	}
	if messages[0].CreatedAt == "" || messages[1].CreatedAt == "" {
		t.Error("created_at should be set on both messages")
	}

	if service.sessionStore.GetOwner("session-1") != "local" {
		t.Errorf("owner: got %q want %q", service.sessionStore.GetOwner("session-1"), "local")
	}
}

func TestAskRejectsEmptyInputs(t *testing.T) {
	service := newTestService(t)

	if _, err := service.Ask("  ", "question", "local"); err != ErrEmptySessionID {
		t.Errorf("empty session: got %v want %v", err, ErrEmptySessionID)
	}
	if _, err := service.Ask("session-1", "   ", "local"); err != ErrEmptyQuestion {
		t.Errorf("empty question: got %v want %v", err, ErrEmptyQuestion)
	}
}

func TestAskRejectsForeignOwner(t *testing.T) {
	service := newTestService(t)
	if _, err := service.Ask("session-1", "第一个问题", "alice"); err != nil {
		t.Fatalf("first ask: %v", err)
	}
	if _, err := service.Ask("session-1", "第二个问题", "bob"); err != ErrForeignOwner {
		t.Errorf("foreign owner: got %v want %v", err, ErrForeignOwner)
	}
	if _, err := service.Ask("session-1", "第二个问题", "alice"); err != nil {
		t.Errorf("same owner should pass: %v", err)
	}
}

func TestAskAccumulatesTurnsAcrossRounds(t *testing.T) {
	service := newTestService(t)
	if _, err := service.Ask("session-2", "第一轮问题", "local"); err != nil {
		t.Fatalf("round 1: %v", err)
	}
	result, err := service.Ask("session-2", "第二轮问题", "local")
	if err != nil {
		t.Fatalf("round 2: %v", err)
	}
	if result.TopicDocument.Turns != 2 {
		t.Errorf("turns: got %d want 2", result.TopicDocument.Turns)
	}
	messages := service.sessionStore.Load("session-2")
	if len(messages) != 4 {
		t.Errorf("messages: got %d want 4", len(messages))
	}
	if !strings.Contains(messages[2].Content, "第二轮问题") {
		t.Errorf("unexpected third message: %+v", messages[2])
	}
}

type fakeDigestClient struct {
	responses []string
	calls     int
}

func (f *fakeDigestClient) CreateChatCompletion(messages []llm.Message, temperature float64) (string, error) {
	return f.CreateChatCompletionWithOptions(messages, llm.Options{Temperature: temperature})
}

func (f *fakeDigestClient) CreateChatCompletionWithOptions(messages []llm.Message, options llm.Options) (string, error) {
	index := f.calls
	f.calls++
	if index < len(f.responses) {
		return f.responses[index], nil
	}
	return "", errFakeDigestExhausted
}

var errFakeDigestExhausted = errors.New("fake digest client exhausted")

func TestAskFallsBackWhenFirstChunkFails(t *testing.T) {
	service := newTestServiceWithDigestClient(t, &fakeDigestClient{responses: []string{"not json"}})

	result, err := service.Ask("session-fail", "小红书的商品供需关系怎么看", "local")
	if err != nil {
		t.Fatalf("ask should not fail the whole round: %v", err)
	}
	if !result.TopicDegraded {
		t.Error("topic should be marked degraded")
	}
	if result.TopicError == "" {
		t.Error("topic_error should carry the digest failure")
	}
	if result.TopicDocument.DigestedSeq != 0 {
		t.Errorf("digested_seq should stay 0 when nothing succeeded, got %d", result.TopicDocument.DigestedSeq)
	}
	if result.TopicDocument.Title == "" || result.TopicDocument.Overview == "" {
		t.Error("fallback document should still be usable")
	}
}

func TestAskKeepsDigestProgressWhenLaterChunkFails(t *testing.T) {
	service := newTestServiceWithDigestClient(t, &fakeDigestClient{responses: []string{
		`{"title":"商品供需","overview":"第一段已归纳","outline":[{"title":"供需关系","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
		"not json",
	}})

	first, err := service.Ask("session-partial", "小红书的商品供需关系怎么看", "local")
	if err != nil {
		t.Fatalf("round 1: %v", err)
	}
	if first.TopicDegraded {
		t.Errorf("round 1 should digest successfully: %s", first.TopicError)
	}
	if first.TopicDocument.DigestedSeq != 2 {
		t.Fatalf("round 1 digested_seq: got %d want 2", first.TopicDocument.DigestedSeq)
	}

	second, err := service.Ask("session-partial", "那需求端怎么拆", "local")
	if err != nil {
		t.Fatalf("round 2: %v", err)
	}
	if !second.TopicDegraded {
		t.Error("round 2 digest failure should be reported as degraded")
	}
	if second.TopicDocument.Overview != "第一段已归纳" {
		t.Errorf("previously digested content must survive, got %q", second.TopicDocument.Overview)
	}
	if second.TopicDocument.DigestedSeq != 2 {
		t.Errorf("failed chunk must not advance cursor, got %d", second.TopicDocument.DigestedSeq)
	}
}

func TestAskDigestsAcrossMultipleBatches(t *testing.T) {
	client := &fakeDigestClient{responses: []string{
		`{"title":"T1","overview":"O1","outline":[{"title":"A","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
		`{"title":"T1","overview":"O2","outline":[{"title":"B","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
	}}
	service := newTestServiceWithDigestClient(t, client)

	result, err := service.Ask("session-batches", "第一轮", "local")
	if err != nil {
		t.Fatalf("round 1: %v", err)
	}
	if result.TopicDocument.DigestedSeq != 2 {
		t.Fatalf("round 1 digested_seq: got %d want 2", result.TopicDocument.DigestedSeq)
	}

	result, err = service.Ask("session-batches", "第二轮", "local")
	if err != nil {
		t.Fatalf("round 2: %v", err)
	}
	if result.TopicDegraded {
		t.Fatalf("round 2 should digest successfully: %s", result.TopicError)
	}
	if result.TopicDocument.DigestedSeq != 4 {
		t.Fatalf("round 2 digested_seq: got %d want 4", result.TopicDocument.DigestedSeq)
	}
	if len(result.TopicDocument.Outline) != 2 {
		t.Fatalf("outline should accumulate across rounds, got %+v", result.TopicDocument.Outline)
	}
}

func TestAskDigestsLongConversationInMultipleChunks(t *testing.T) {
	responses := make([]string, 0, 12)
	for index := 0; index < 12; index++ {
		responses = append(responses, `{"title":"长会话","overview":"第`+strconv.Itoa(index+1)+`段","outline":[{"title":"话题`+strconv.Itoa(index+1)+`","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`)
	}
	client := &fakeDigestClient{responses: responses}
	service := newTestServiceWithDigestClient(t, client)

	seeded := make([]model.ChatMessage, 0, 40)
	for index := 0; index < 20; index++ {
		seeded = append(seeded, model.NewChatMessage("user", strings.Repeat("问", 900)))
		seeded = append(seeded, model.NewChatMessage("assistant", strings.Repeat("答", 900)))
	}
	owner := "local"
	title := "长会话"
	updatedAt := model.UTCNowISO()
	if _, err := service.sessionStore.Save("session-long", seeded, &title, &owner, &updatedAt); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	result, err := service.Ask("session-long", "继续讨论", "local")
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if result.TopicDegraded {
		t.Fatalf("long conversation should digest without degrading: %s", result.TopicError)
	}

	lastSeq := service.sessionStore.LastSeq("session-long")
	if result.TopicDocument.DigestedSeq != lastSeq {
		t.Fatalf("digested_seq should reach the last message, got %d want %d", result.TopicDocument.DigestedSeq, lastSeq)
	}
	if client.calls < 2 {
		t.Fatalf("long conversation should span multiple chunks, got %d calls", client.calls)
	}
	if len(result.TopicDocument.Outline) < 2 {
		t.Fatalf("outline should accumulate across chunks, got %+v", result.TopicDocument.Outline)
	}
}

func TestAskDigestsOversizedMessageWithoutLosingIt(t *testing.T) {
	client := &fakeDigestClient{responses: []string{
		`{"title":"超长回答","overview":"开头","outline":[{"title":"开场","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
		`{"title":"超长回答","overview":"前半段","outline":[{"title":"前半","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
		`{"title":"超长回答","overview":"后半段","outline":[{"title":"后半","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
		`{"title":"超长回答","overview":"补充","outline":[{"title":"补充","summary":"","status":"已讨论","children":[]}],"key_points":[],"discussed_points":[],"open_questions":[],"next_steps":[]}`,
	}}
	service := newTestServiceWithDigestClient(t, client)

	owner := "local"
	title := "超长回答"
	updatedAt := model.UTCNowISO()
	seeded := []model.ChatMessage{
		model.NewChatMessage("user", "请详细展开"),
		model.NewChatMessage("assistant", strings.Repeat("详", 9000)),
	}
	if _, err := service.sessionStore.Save("session-oversized", seeded, &title, &owner, &updatedAt); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	result, err := service.Ask("session-oversized", "再补充一点", "local")
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if result.TopicDegraded {
		t.Fatalf("oversized message should still digest: %s", result.TopicError)
	}
	if result.TopicDocument.DigestedSeq != service.sessionStore.LastSeq("session-oversized") {
		t.Fatalf("cursor should advance past the oversized message, got %d", result.TopicDocument.DigestedSeq)
	}
	if len(result.TopicDocument.Outline) < 2 {
		t.Fatalf("pieces of the oversized message should be merged into the outline, got %+v", result.TopicDocument.Outline)
	}
	if strings.TrimSpace(result.TopicDocument.Overview) == "" {
		t.Fatalf("overview should be produced from the oversized message")
	}
}

func TestBuildSystemPromptMatchesPythonShape(t *testing.T) {
	document := model.TopicDocument{
		Title:    "商品供需",
		Overview: "围绕商品的供需关系展开。",
		Outline: []model.OutlineNode{
			{Title: "供需关系分析", Summary: "拆解供应与需求。", Status: "已讨论"},
		},
	}
	prompt := buildSystemPrompt(&document)

	if !strings.HasPrefix(prompt, "你是一个持续讨论型助手。") {
		t.Errorf("prompt should start with role definition, got %q", prompt)
	}
	if !strings.Contains(prompt, "当前主题文档：") {
		t.Error("prompt should include topic section header")
	}
	if !strings.Contains(prompt, "商品供需") {
		t.Error("prompt should embed rendered markdown")
	}
	if strings.HasPrefix(prompt, "\n") || strings.HasSuffix(prompt, "\n") {
		t.Error("prompt should be trimmed")
	}
}
