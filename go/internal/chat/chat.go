package chat

import (
	"errors"
	"fmt"
	"strings"

	"noteai/internal/config"
	"noteai/internal/deepseek"
	"noteai/internal/llm"
	"noteai/internal/model"
	"noteai/internal/store"
)

var (
	ErrEmptySessionID        = errors.New("session_id cannot be empty")
	ErrEmptyQuestion         = errors.New("question cannot be empty")
	ErrForeignOwner          = errors.New("session belongs to another user")
	ErrNoDeepSeekCredentials = errors.New("尚未绑定 DeepSeek 账号，请先登录网页端并保存凭证后再提问")
)

type Result struct {
	SessionID   string
	Answer      string
	SessionPath string
}

type Answerer interface {
	Ask(localSessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions) (deepseek.DeepSeekReply, error)
}

type StreamingAnswerer interface {
	AskStream(localSessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions, emit func(deepseek.StreamDelta)) (deepseek.DeepSeekReply, error)
}

type StreamCallbacks struct {
	Delta      func(text string)
	Thinking   func(text string)
	AnswerDone func(answer string)
}

func (c StreamCallbacks) emitDelta(text string) {
	if c.Delta != nil && text != "" {
		c.Delta(text)
	}
}

func (c StreamCallbacks) emitThinking(text string) {
	if c.Thinking != nil && text != "" {
		c.Thinking(text)
	}
}

func (c StreamCallbacks) emitAnswerDone(answer string) {
	if c.AnswerDone != nil {
		c.AnswerDone(answer)
	}
}

type ManagerProvider func() Answerer

type Service struct {
	manager      ManagerProvider
	sessionStore *store.SessionStore
	topicStore   *store.TopicStore
}

func NewService(settings config.Settings, llmClient llm.Client, manager ManagerProvider, sessionStore *store.SessionStore, topicStore *store.TopicStore) *Service {
	if llmClient == nil {
		llmClient = DefaultClient(settings)
	}
	return &Service{
		manager:      manager,
		sessionStore: sessionStore,
		topicStore:   topicStore,
	}
}

func DefaultClient(settings config.Settings) llm.Client {
	if strings.TrimSpace(settings.APIKey) != "" {
		return llm.NewOpenAICompatibleClient(llm.OpenAIConfig{
			APIKey:         settings.APIKey,
			BaseURL:        settings.BaseURL,
			Model:          settings.Model,
			TimeoutSeconds: settings.TimeoutSeconds,
			MaxTokens:      settings.MaxTokens,
		})
	}
	return llm.NewDemoClient()
}

const contextMessageWindow = 40

func (s *Service) Ask(sessionID, question, owner string) (Result, error) {
	return s.AskStream(sessionID, question, owner, deepseek.CompletionOptions{}, StreamCallbacks{})
}

func (s *Service) AskStream(sessionID, question, owner string, options deepseek.CompletionOptions, callbacks StreamCallbacks) (Result, error) {
	sessionID = strings.TrimSpace(sessionID)
	question = strings.TrimSpace(question)
	if sessionID == "" {
		return Result{}, ErrEmptySessionID
	}
	if question == "" {
		return Result{}, ErrEmptyQuestion
	}

	existingOwner := s.sessionStore.GetOwner(sessionID)
	if existingOwner != "" && owner != "" && existingOwner != owner {
		return Result{}, ErrForeignOwner
	}

	history := s.sessionStore.LoadTail(sessionID, contextMessageWindow)

	manager := s.manager()
	if manager == nil {
		return Result{}, ErrNoDeepSeekCredentials
	}

	reply, err := s.askManager(manager, sessionID, question, history, options, callbacks)
	if err != nil {
		return Result{}, err
	}
	answer := reply.Text
	callbacks.emitAnswerDone(answer)

	userMessage := model.NewChatMessage("user", question)
	userMessage.Attachments = options.Attachments
	appended := []model.ChatMessage{userMessage, model.NewChatMessage("assistant", answer)}

	var ownerPatch *string
	if owner != "" {
		ownerValue := owner
		ownerPatch = &ownerValue
	}
	var titlePatch *string
	if title := strings.TrimSpace(reply.Title); title != "" {
		titlePatch = &title
	} else if len(history) == 0 {
		if title := deriveTitle(question); title != "" {
			titlePatch = &title
		}
	}
	updatedAt := model.UTCNowISO()
	sessionPath, err := s.sessionStore.Append(sessionID, appended, store.MetaPatch{Title: titlePatch, Owner: ownerPatch, UpdatedAt: &updatedAt})
	if err != nil {
		return Result{}, err
	}

	return Result{
		SessionID:   sessionID,
		Answer:      answer,
		SessionPath: sessionPath,
	}, nil
}

func (s *Service) askManager(manager Answerer, sessionID, question string, history []model.ChatMessage, options deepseek.CompletionOptions, callbacks StreamCallbacks) (deepseek.DeepSeekReply, error) {
	if callbacks.Delta == nil && callbacks.Thinking == nil {
		return manager.Ask(sessionID, question, history, options)
	}
	streamer, ok := manager.(StreamingAnswerer)
	if !ok {
		return manager.Ask(sessionID, question, history, options)
	}
	return streamer.AskStream(sessionID, question, history, options, func(delta deepseek.StreamDelta) {
		switch delta.Kind {
		case deepseek.KindThinking:
			callbacks.emitThinking(delta.Text)
		case deepseek.KindResponse:
			callbacks.emitDelta(delta.Text)
		}
	})
}

const maxTitleRunes = 30

// deriveTitle 用首条提问生成会话标题，作为 DeepSeek 未返回 title 事件时的兜底。
func deriveTitle(question string) string {
	runes := []rune(strings.TrimSpace(question))
	if len(runes) == 0 {
		return ""
	}
	if len(runes) > maxTitleRunes {
		runes = runes[:maxTitleRunes]
	}
	return string(runes)
}

func (s *Service) TopicMarkdown(owner, sessionID string) (string, error) {
	document, err := s.topicStore.Load(owner, sessionID)
	if err != nil {
		return "", err
	}
	if document == nil {
		return "", fmt.Errorf("No topic document found for session '%s'", sessionID)
	}
	return store.RenderTopicMarkdown(*document), nil
}