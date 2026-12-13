package responses

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"noteai/internal/deepseek"
	"noteai/internal/model"
)

var ErrMissingUserMessage = errors.New("input must contain a user message")

type Request struct {
	SessionID          string
	Messages           []model.ChatMessage
	Question           string
	Instructions       string
	Stream             bool
	Model              string
	PreviousResponseID string
}

type Service struct {
	manager *deepseek.SessionManager
}

func NewService(manager *deepseek.SessionManager) *Service {
	return &Service{manager: manager}
}

func ParseResponseID(responseID string) (string, *int64) {
	raw := strings.TrimSpace(responseID)
	raw = strings.TrimPrefix(raw, "resp_")
	if strings.Contains(raw, "|") {
		parts := strings.SplitN(raw, "|", 2)
		sessionPart := strings.TrimSpace(parts[0])
		messagePart := strings.TrimSpace(parts[1])
		if messagePart != "" {
			trimmed := strings.TrimLeft(messagePart, "-")
			if trimmed != "" && isDigits(trimmed) {
				value, err := strconv.ParseInt(messagePart, 10, 64)
				if err == nil {
					return sessionPart, &value
				}
			}
		}
		return sessionPart, nil
	}
	return raw, nil
}

func BuildResponseID(sessionID string, messageID *int64) string {
	raw := strings.TrimSpace(sessionID)
	raw = strings.TrimPrefix(raw, "resp_")
	if messageID == nil {
		return "resp_" + raw
	}
	return fmt.Sprintf("resp_%s|%d", raw, *messageID)
}

func isDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func ParseRequest(payload map[string]any) Request {
	sessionID := ""
	previousResponseID := strings.TrimSpace(asString(payload["previous_response_id"]))
	if previousResponseID != "" {
		sessionID, _ = ParseResponseID(previousResponseID)
	}

	instructions := flattenText(payload["instructions"])
	messages := make([]model.ChatMessage, 0, 8)
	question := ""

	switch rawInput := payload["input"].(type) {
	case string:
		question = strings.TrimSpace(rawInput)
		messages = append(messages, model.NewChatMessage("user", question))
	case []any:
		for _, item := range rawInput {
			role, content, ok := normalizeInputItem(item)
			if !ok {
				continue
			}
			messages = append(messages, model.NewChatMessage(role, content))
			if role == "user" {
				question = content
			}
		}
	}

	if sessionID == "" {
		sessionID = strings.TrimSpace(asString(payload["conversation"]))
		if sessionID == "" {
			sessionID = randomHex(16)
		}
	}

	return Request{
		SessionID:          sessionID,
		Messages:           messages,
		Question:           question,
		Instructions:       instructions,
		Stream:             asBool(payload["stream"]),
		Model:              defaultString(asString(payload["model"]), "deepseek-chat"),
		PreviousResponseID: previousResponseID,
	}
}

func normalizeInputItem(item any) (string, string, bool) {
	switch value := item.(type) {
	case string:
		text := strings.TrimSpace(value)
		if text == "" {
			return "", "", false
		}
		return "user", text, true
	case map[string]any:
		itemType := defaultString(asString(value["type"]), "message")
		if itemType == "function_call_output" {
			output := flattenText(value["output"])
			if output == "" {
				return "", "", false
			}
			return "tool", output, true
		}
		role := defaultString(asString(value["role"]), "user")
		content := flattenText(value["content"])
		if content == "" {
			return "", "", false
		}
		return role, content, true
	}
	return "", "", false
}

func flattenText(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, part := range typed {
			switch partValue := part.(type) {
			case string:
				parts = append(parts, partValue)
			case map[string]any:
				if text, ok := partValue["text"].(string); ok {
					parts = append(parts, text)
				} else if content, ok := partValue["content"].(string); ok {
					parts = append(parts, content)
				}
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	case map[string]any:
		if text, ok := typed["text"].(string); ok {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func (s *Service) Create(payload map[string]any) (map[string]any, error) {
	request := ParseRequest(payload)
	if request.Question == "" {
		return nil, ErrMissingUserMessage
	}

	history := s.splitContext(request)
	reply, err := s.manager.Ask(request.SessionID, composeQuestion(request), history, deepseek.CompletionOptions{})
	if err != nil {
		return nil, err
	}
	return s.buildResponse(request, reply), nil
}

func composeQuestion(request Request) string {
	question := strings.TrimSpace(request.Question)
	instructions := strings.TrimSpace(request.Instructions)
	if instructions == "" {
		return question
	}
	return instructions + "\n\n" + question
}

func (s *Service) splitContext(request Request) []model.ChatMessage {
	if request.PreviousResponseID != "" {
		return []model.ChatMessage{}
	}
	history := make([]model.ChatMessage, 0, len(request.Messages))
	for _, message := range request.Messages {
		if message.Content == request.Question {
			continue
		}
		history = append(history, message)
	}
	return history
}

type streamEvent struct {
	Name string
	Data map[string]any
}

func (s *Service) Stream(payload map[string]any) ([]streamEvent, error) {
	request := ParseRequest(payload)
	if request.Question == "" {
		return nil, ErrMissingUserMessage
	}

	history := s.splitContext(request)
	reply, err := s.manager.Ask(request.SessionID, composeQuestion(request), history, deepseek.CompletionOptions{})
	if err != nil {
		return nil, err
	}

	response := s.buildResponse(request, reply)
	responseID := asString(response["id"])
	output := response["output"].([]any)
	item := output[0].(map[string]any)
	itemID := asString(item["id"])
	createdAt := response["created_at"]

	sequence := 1
	emit := func(name string, data map[string]any) streamEvent {
		data["sequence_number"] = sequence
		sequence++
		return streamEvent{Name: name, Data: data}
	}

	events := make([]streamEvent, 0, 8)
	events = append(events, emit("response.created", map[string]any{
		"type": "response.created",
		"response": map[string]any{
			"id":         responseID,
			"object":     "response",
			"created_at": createdAt,
			"status":     "in_progress",
			"model":      request.Model,
			"output":     []any{},
			"usage":      nil,
		},
	}))
	events = append(events, emit("response.output_item.added", map[string]any{
		"type":         "response.output_item.added",
		"output_index": 0,
		"item": map[string]any{
			"id":      itemID,
			"type":    "message",
			"status":  "in_progress",
			"role":    "assistant",
			"content": []any{},
		},
	}))
	events = append(events, emit("response.content_part.added", map[string]any{
		"type":          "response.content_part.added",
		"item_id":       itemID,
		"output_index":  0,
		"content_index": 0,
		"part":          map[string]any{"type": "output_text", "text": "", "annotations": []any{}},
	}))
	if reply.Text != "" {
		events = append(events, emit("response.output_text.delta", map[string]any{
			"type":          "response.output_text.delta",
			"item_id":       itemID,
			"output_index":  0,
			"content_index": 0,
			"delta":         reply.Text,
		}))
	}
	events = append(events, emit("response.output_text.done", map[string]any{
		"type":          "response.output_text.done",
		"item_id":       itemID,
		"output_index":  0,
		"content_index": 0,
		"text":          reply.Text,
	}))
	events = append(events, emit("response.content_part.done", map[string]any{
		"type":          "response.content_part.done",
		"item_id":       itemID,
		"output_index":  0,
		"content_index": 0,
		"part":          map[string]any{"type": "output_text", "text": reply.Text, "annotations": []any{}},
	}))
	events = append(events, emit("response.output_item.done", map[string]any{
		"type":         "response.output_item.done",
		"output_index": 0,
		"item":         item,
	}))
	events = append(events, emit("response.completed", map[string]any{
		"type":     "response.completed",
		"response": response,
	}))
	return events, nil
}

func (s *Service) buildResponse(request Request, reply deepseek.DeepSeekReply) map[string]any {
	responseID := BuildResponseID(request.SessionID, reply.MessageID)
	inputTokens := estimateTokens(request.Question)
	outputTokens := estimateTokens(reply.Text)
	return map[string]any{
		"id":         responseID,
		"object":     "response",
		"created_at": time.Now().Unix(),
		"status":     "completed",
		"model":      request.Model,
		"output": []any{
			map[string]any{
				"id":     "msg_" + randomHex(16),
				"type":   "message",
				"status": "completed",
				"role":   "assistant",
				"content": []any{
					map[string]any{"type": "output_text", "text": reply.Text, "annotations": []any{}},
				},
			},
		},
		"usage": map[string]any{
			"input_tokens":  inputTokens,
			"output_tokens": outputTokens,
			"total_tokens":  inputTokens + outputTokens,
		},
	}
}

func estimateTokens(text string) int {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0
	}
	length := utf8.RuneCountInString(trimmed) / 3
	if length < 1 {
		return 1
	}
	return length
}

func RenderSSE(eventName string, data map[string]any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(data); err != nil {
		return nil, err
	}
	return []byte(fmt.Sprintf("event: %s\ndata: %s\n", eventName, strings.TrimRight(buffer.String(), "\n"))), nil
}

func randomHex(length int) string {
	buf := make([]byte, (length+1)/2)
	if _, err := rand.Read(buf); err != nil {
		return strings.Repeat("0", length)
	}
	return hex.EncodeToString(buf)[:length]
}

func asString(value any) string {
	text, _ := value.(string)
	return text
}

func asBool(value any) bool {
	flag, _ := value.(bool)
	return flag
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}