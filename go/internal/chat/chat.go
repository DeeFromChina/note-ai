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
	ErrEmptySessionID = errors.New("session_id cannot be empty")
	ErrEmptyQuestion  = errors.New("question cannot be empty")
	ErrForeignOwner   = errors.New("session belongs to another user")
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

type ManagerProvider func() *deepseek.SessionManager

type Service struct {
	settings     config.Settings
	llmClient    llm.Client
	manager      ManagerProvider
	sessionStore *store.SessionStore
	topicStore   *store.TopicStore
	topicUpdater *topic.Updater
}

func NewService(settings config.Settings, llmClient llm.Client, manager ManagerProvider, sessionStore *store.SessionStore, topicStore *store.TopicStore) *Service {
	if llmClient == nil {
		if strings.TrimSpace(settings.APIKey) != "" {
			llmClient = llm.NewOpenAICompatibleClient(llm.OpenAIConfig{
				APIKey:         settings.APIKey,
				BaseURL:        settings.BaseURL,
				Model:          settings.Model,
				TimeoutSeconds: settings.TimeoutSeconds,
			})
		} else {
			llmClient = llm.NewDemoClient()
		}
	}
	return &Service{
		settings:     settings,
		llmClient:    llmClient,
		manager:      manager,
		sessionStore: sessionStore,
		topicStore:   topicStore,
		topicUpdater: topic.NewUpdater(llmClient),
	}
}

const contextMessageWindow = 40

func (s *Service) Ask(sessionID, question, owner string) (Result, error) {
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

	var answer string
	manager := s.manager()
	if manager != nil {
		recap := ""
		if existingDocument != nil {
			recap = store.RenderTopicMarkdown(*existingDocument)
		}
		reply, err := manager.Ask(sessionID, question, history, recap)
		if err != nil {
			return Result{}, err
		}
		answer = reply.Text
	} else {
		response, err := s.llmClient.CreateChatCompletion(s.buildChatMessages(history, question, existingDocument), 0.5)
		if err != nil {
			return Result{}, err
		}
		answer = response
	}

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
	topicDocument, updateErr := s.topicUpdater.Update(windowMessages, question, answer, existingDocument)
	if updateErr != nil {
		topicDocument = s.buildFallbackDocument(sessionID, existingDocument, windowMessages, question)
		topicDegraded = true
		topicError = updateErr.Error()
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

func (s *Service) buildChatMessages(history []model.ChatMessage, question string, existing *model.TopicDocument) []llm.Message {
	messages := make([]llm.Message, 0, len(history)+2)
	messages = append(messages, llm.Message{Role: "system", Content: buildSystemPrompt(existing)})
	for _, item := range history {
		messages = append(messages, llm.Message{Role: item.Role, Content: item.Content})
	}
	messages = append(messages, llm.Message{Role: "user", Content: question})
	return messages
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
		summary = store.RenderTopicMarkdown(*existing)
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
