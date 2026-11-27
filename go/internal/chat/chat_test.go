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
	return NewService(settings, llm.NewDemoClient(), func() *deepseek.SessionManager { return nil }, sessions, topics)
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
