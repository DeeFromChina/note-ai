package chat

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"noteai/internal/config"
	"noteai/internal/deepseek"
	"noteai/internal/llm"
	"noteai/internal/model"
	"noteai/internal/store"
	"noteai/internal/topic"
)

var (
	ErrEmptySessionID        = errors.New("session_id cannot be empty")
	ErrEmptyQuestion         = errors.New("question cannot be empty")
	ErrForeignOwner          = errors.New("session belongs to another user")
	ErrNoDeepSeekCredentials = errors.New("尚未绑定 DeepSeek 账号，请先登录网页端并保存凭证后再提问")
)

type Result struct {
	SessionID         string
	Answer            string
	TopicDocument     model.TopicDocument
	SessionPath       string
	TopicJSONPath     string
	TopicMarkdownPath string
	TopicDegraded     bool
	TopicError        string
}

type Answerer interface {
	Ask(localSessionID, question string, history []model.ChatMessage, recap string, options deepseek.CompletionOptions) (deepseek.DeepSeekReply, error)
}

type StreamingAnswerer interface {
	AskStream(localSessionID, question string, history []model.ChatMessage, recap string, options deepseek.CompletionOptions, emit func(deepseek.StreamDelta)) (deepseek.DeepSeekReply, error)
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
	topicUpdater *topic.Updater
}

func NewService(settings config.Settings, llmClient llm.Client, manager ManagerProvider, sessionStore *store.SessionStore, topicStore *store.TopicStore) *Service {
	if llmClient == nil {
		llmClient = DefaultClient(settings)
	}
	updater := topic.NewUpdater(llmClient)
	updater.SetMaxTokens(settings.MaxTokens)
	return &Service{
		manager:      manager,
		sessionStore: sessionStore,
		topicStore:   topicStore,
		topicUpdater: updater,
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

const (
	recapMaxChars       = 2500
	systemPromptMaxRune = 3000
)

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
	existingDocument, _ := s.topicStore.Load(owner, sessionID)

	manager := s.manager()
	if manager == nil {
		return Result{}, ErrNoDeepSeekCredentials
	}

	recap := ""
	if existingDocument != nil {
		recap = truncateRunes(store.RenderTopicMarkdown(*existingDocument), recapMaxChars)
	}
	reply, err := s.askManager(manager, sessionID, question, history, recap, options, callbacks)
	if err != nil {
		return Result{}, err
	}
	answer := reply.Text
	callbacks.emitAnswerDone(answer)

	appended := []model.ChatMessage{model.NewChatMessage("user", question), model.NewChatMessage("assistant", answer)}

	var ownerPatch *string
	if owner != "" {
		ownerValue := owner
		ownerPatch = &ownerValue
	}
	updatedAt := model.UTCNowISO()
	sessionPath, err := s.sessionStore.Append(sessionID, appended, store.MetaPatch{Owner: ownerPatch, UpdatedAt: &updatedAt})
	if err != nil {
		return Result{}, err
	}

	windowMessages := append(append(make([]model.ChatMessage, 0, len(history)+len(appended)), history...), appended...)

	topicDegraded := false
	topicError := ""
	turns := 0
	if meta, ok := s.sessionStore.Meta(sessionID); ok {
		turns = meta.AssistantTurns
	}
	topicDocument, persisted, updateErr := s.digestSession(owner, sessionID, existingDocument, turns)
	if updateErr != nil {
		topicDegraded = true
		topicError = updateErr.Error()
		if !persisted {
			topicDocument = s.buildFallbackDocument(sessionID, existingDocument, windowMessages, question)
		}
	}

	topicJSONPath, topicMarkdownPath, err := s.topicStore.Save(owner, sessionID, topicDocument)
	if err != nil {
		return Result{}, err
	}

	return Result{
		SessionID:         sessionID,
		Answer:            answer,
		TopicDocument:     topicDocument,
		SessionPath:       sessionPath,
		TopicJSONPath:     topicJSONPath,
		TopicMarkdownPath: topicMarkdownPath,
		TopicDegraded:     topicDegraded,
		TopicError:        topicError,
	}, nil
}

func (s *Service) askManager(manager Answerer, sessionID, question string, history []model.ChatMessage, recap string, options deepseek.CompletionOptions, callbacks StreamCallbacks) (deepseek.DeepSeekReply, error) {
	if callbacks.Delta == nil && callbacks.Thinking == nil {
		return manager.Ask(sessionID, question, history, recap, options)
	}
	streamer, ok := manager.(StreamingAnswerer)
	if !ok {
		return manager.Ask(sessionID, question, history, recap, options)
	}
	return streamer.AskStream(sessionID, question, history, recap, options, func(delta deepseek.StreamDelta) {
		switch delta.Kind {
		case deepseek.KindThinking:
			callbacks.emitThinking(delta.Text)
		case deepseek.KindResponse:
			callbacks.emitDelta(delta.Text)
		}
	})
}

func (s *Service) digestSession(owner, sessionID string, existing *model.TopicDocument, turns int) (model.TopicDocument, bool, error) {
	document := model.TopicDocument{
		Outline:         []model.OutlineNode{},
		KeyPoints:       []string{},
		DiscussedPoints: []string{},
		OpenQuestions:   []string{},
		NextSteps:       []string{},
	}
	afterSeq := int64(0)
	if existing != nil {
		document = *existing
		if document.Outline == nil {
			document.Outline = []model.OutlineNode{}
		}
		afterSeq = document.DigestedSeq
	}
	persisted := false
	for {
		records, err := s.sessionStore.LoadRange(sessionID, afterSeq, topic.DigestReadBatch)
		if err != nil {
			return document, persisted, err
		}
		if len(records) == 0 {
			return document, persisted, nil
		}
		messages := make([]topic.DigestMessage, 0, len(records))
		for _, record := range records {
			messages = append(messages, topic.DigestMessage{Seq: record.Seq, Role: record.Role, Content: record.Content})
		}
		document, err = s.topicUpdater.DigestIncremental(messages, &document, turns, func(updated model.TopicDocument) {
			if _, _, saveErr := s.topicStore.Save(owner, sessionID, updated); saveErr == nil {
				persisted = true
			}
		})
		if err != nil {
			return document, persisted, err
		}
		if document.DigestedSeq <= afterSeq {
			return document, persisted, nil
		}
		afterSeq = document.DigestedSeq
		if len(records) < topic.DigestReadBatch {
			return document, persisted, nil
		}
	}
}

func (s *Service) buildFallbackDocument(sessionID string, existing *model.TopicDocument, messages []model.ChatMessage, question string) model.TopicDocument {
	turns := 0
	if meta, ok := s.sessionStore.Meta(sessionID); ok {
		turns = meta.AssistantTurns
	} else {
		for _, message := range messages {
			if message.Role == "assistant" {
				turns++
			}
		}
	}
	if existing != nil {
		document := *existing
		document.Turns = turns
		document.UpdatedAt = model.UTCNowISO()
		return document
	}

	title := strings.TrimSpace(truncateRunes(question, 40))
	if title == "" {
		title = "未命名主题"
	}
	return model.TopicDocument{
		Title:           title,
		Overview:        "本轮主题归纳失败，文档暂时只保留会话记录，后续轮次会自动补齐。",
		Outline:         []model.OutlineNode{},
		KeyPoints:       []string{},
		DiscussedPoints: []string{question},
		OpenQuestions:   []string{},
		NextSteps:       []string{},
		Turns:           turns,
		UpdatedAt:       model.UTCNowISO(),
	}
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

func (s *Service) ReadTopicMarkdown(owner, sessionID string) (string, error) {
	path, err := s.topicStore.MarkdownPath(owner, sessionID)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func buildSystemPrompt(existing *model.TopicDocument) string {
	summary := "暂无主题文档。"
	if existing != nil {
		summary = truncateRunes(store.RenderTopicMarkdown(*existing), systemPromptMaxRune)
	}
	return strings.TrimSpace(fmt.Sprintf(`
你是一个持续讨论型助手。

目标：
1. 回答用户当前问题。
2. 保持和整个主题的连贯性，不要把每一轮都当成孤立问题。
3. 当用户继续追问时，要在前面讨论的基础上深入，而不是重复铺垫。
4. 如果当前问题与已有主题文档有关，优先沿着该主题展开。

当前主题文档：
%s
`, summary))
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	count := 0
	for index := range value {
		if count == limit {
			return value[:index]
		}
		count++
	}
	return value
}
