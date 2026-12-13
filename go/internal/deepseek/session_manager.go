package deepseek

import (
	"errors"
	"strings"
	"sync"

	"noteai/internal/model"
)

const (
	defaultMaxHistoryChars = 6000
	defaultMaxRecapChars   = 4000
)

type DeepSeekReply struct {
	Text          string
	Thinking      string
	ChatSessionID string
	MessageID     *int64
	Generation    int
	Reseeded      bool
}

type SessionManager struct {
	client          *Client
	linkStore       *LinkStore
	mu              sync.Mutex
	maxHistoryChars int
	maxRecapChars   int
}

func NewSessionManager(client *Client, linkStore *LinkStore) *SessionManager {
	return &SessionManager{
		client:          client,
		linkStore:       linkStore,
		maxHistoryChars: defaultMaxHistoryChars,
		maxRecapChars:   defaultMaxRecapChars,
	}
}

func (m *SessionManager) Ask(localSessionID, question string, history []model.ChatMessage, recap string, options CompletionOptions) (DeepSeekReply, error) {
	return m.ask(localSessionID, question, history, recap, options, nil)
}

func (m *SessionManager) AskStream(localSessionID, question string, history []model.ChatMessage, recap string, options CompletionOptions, emit func(StreamDelta)) (DeepSeekReply, error) {
	return m.ask(localSessionID, question, history, recap, options, emit)
}

func (m *SessionManager) ask(localSessionID, question string, history []model.ChatMessage, recap string, options CompletionOptions, emit func(StreamDelta)) (DeepSeekReply, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return DeepSeekReply{}, errors.New("question cannot be empty")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	link, ok := m.linkStore.Get(localSessionID)
	if !ok {
		return m.startGeneration(localSessionID, question, history, recap, 1, options, emit)
	}

	var chatSessionID *string
	if link.ChatSessionID != "" {
		value := link.ChatSessionID
		chatSessionID = &value
	}

	result, err := m.client.CompleteStream(question, chatSessionID, link.ParentMessageID, options, emit)
	if err != nil {
		var invalid *InvalidChatSessionError
		if asInvalidChatSession(err, &invalid) {
			return m.startGeneration(localSessionID, question, history, recap, link.Generation+1, options, emit)
		}
		return DeepSeekReply{}, err
	}

	updated := link
	if result.ChatSessionID != "" {
		updated.ChatSessionID = result.ChatSessionID
	}
	if result.MessageID != nil {
		updated.ParentMessageID = result.MessageID
	}
	updated.UpdatedAt = nowISO()
	if err := m.linkStore.Save(updated); err != nil {
		return DeepSeekReply{}, err
	}

	return DeepSeekReply{
		Text:          result.Content,
		Thinking:      result.Thinking,
		ChatSessionID: updated.ChatSessionID,
		MessageID:     updated.ParentMessageID,
		Generation:    updated.Generation,
		Reseeded:      false,
	}, nil
}

func (m *SessionManager) startGeneration(localSessionID, question string, history []model.ChatMessage, recap string, generation int, options CompletionOptions, emit func(StreamDelta)) (DeepSeekReply, error) {
	prompt := buildSeedPrompt(recap, history, question, m.maxHistoryChars, m.maxRecapChars)

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		chatSessionID, err := m.client.CreateSession()
		if err != nil {
			return DeepSeekReply{}, err
		}
		value := chatSessionID
		result, err := m.client.CompleteStream(prompt, &value, nil, options, emit)
		if err != nil {
			var invalid *InvalidChatSessionError
			if asInvalidChatSession(err, &invalid) {
				lastErr = err
				continue
			}
			return DeepSeekReply{}, err
		}

		now := nowISO()
		resolvedChatSessionID := chatSessionID
		if result.ChatSessionID != "" {
			resolvedChatSessionID = result.ChatSessionID
		}
		link := SessionLink{
			LocalSessionID:  localSessionID,
			ChatSessionID:   resolvedChatSessionID,
			ParentMessageID: result.MessageID,
			Generation:      generation,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := m.linkStore.Save(link); err != nil {
			return DeepSeekReply{}, err
		}
		return DeepSeekReply{
			Text:          result.Content,
			Thinking:      result.Thinking,
			ChatSessionID: link.ChatSessionID,
			MessageID:     link.ParentMessageID,
			Generation:    generation,
			Reseeded:      true,
		}, nil
	}
	if lastErr != nil {
		return DeepSeekReply{}, lastErr
	}
	return DeepSeekReply{}, errors.New("DeepSeek rejected the new session twice")
}

func (m *SessionManager) Reset(localSessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.linkStore.Delete(localSessionID)
}
