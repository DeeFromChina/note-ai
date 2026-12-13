package chat

import (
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

func (d demoAnswerer) Ask(localSessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions) (deepseek.DeepSeekReply, error) {
	text, err := d.client.CreateChatCompletion([]llm.Message{{Role: "user", Content: question}}, 0.5)
	if err != nil {
		return deepseek.DeepSeekReply{}, err
	}
	return deepseek.DeepSeekReply{Text: text}, nil
}

func newTestService(t *testing.T) *Service {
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
	return NewService(settings, llm.NewDemoClient(), func() Answerer { return answerer }, sessions, topics)
}

type streamingAnswerer struct {
	client llm.Client
}

func (s streamingAnswerer) Ask(localSessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions) (deepseek.DeepSeekReply, error) {
	text, err := s.client.CreateChatCompletion([]llm.Message{{Role: "user", Content: question}}, 0.5)
	if err != nil {
		return deepseek.DeepSeekReply{}, err
	}
	return deepseek.DeepSeekReply{Text: text}, nil
}

func (s streamingAnswerer) AskStream(localSessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions, emit func(deepseek.StreamDelta)) (deepseek.DeepSeekReply, error) {
	reply, err := s.Ask(localSessionID, question, history, options)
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

func TestAskPersistsMessages(t *testing.T) {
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

func TestAskAccumulatesMessagesAcrossRounds(t *testing.T) {
	service := newTestService(t)
	if _, err := service.Ask("session-2", "第一轮问题", "local"); err != nil {
		t.Fatalf("round 1: %v", err)
	}
	if _, err := service.Ask("session-2", "第二轮问题", "local"); err != nil {
		t.Fatalf("round 2: %v", err)
	}
	messages := service.sessionStore.Load("session-2")
	if len(messages) != 4 {
		t.Errorf("messages: got %d want 4", len(messages))
	}
	if !strings.Contains(messages[2].Content, "第二轮问题") {
		t.Errorf("unexpected third message: %+v", messages[2])
	}
}