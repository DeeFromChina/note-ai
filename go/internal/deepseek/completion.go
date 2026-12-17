package deepseek

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"noteai/internal/model"
)

const (
	continuePath        = "/api/v0/chat/continue"
	maxContinueAttempts = 5
	maxRetries          = 3
	completionModelType = ""
)

type CompletionOptions struct {
	ThinkingEnabled bool
	SearchEnabled   bool
	FileIDs         []string
	// Attachments 仅在本地存储用户消息时使用，不参与 DeepSeek 请求体构造。
	Attachments []model.Attachment
}

func refFileIDs(ids []string) []any {
	refs := make([]any, 0, len(ids))
	for _, id := range ids {
		if id != "" {
			refs = append(refs, id)
		}
	}
	return refs
}

type CompletionResult struct {
	Content       string
	Thinking      string
	MessageID     *int64
	ChatSessionID string
	Title         string
}

func (c *Client) powHeader(targetPath string) (string, error) {
	payload, _, err := c.request(http.MethodPost, powChallengePath, map[string]any{"target_path": targetPath}, nil)
	if err != nil {
		return "", err
	}
	decoded, err := decodePayload(payload)
	if err != nil {
		return "", err
	}
	challenge, ok := extractBizData(decoded)["challenge"].(map[string]any)
	if !ok {
		return "", &WebError{Message: fmt.Sprintf("DeepSeek did not return a PoW challenge: %v", decoded)}
	}
	parsed := NewPowChallenge(challenge)
	answer, err := SolvePow(parsed)
	if err != nil {
		return "", err
	}

	envelope := make(map[string]any, len(parsed.Raw)+2)
	for key, value := range parsed.Raw {
		envelope[key] = value
	}
	envelope["answer"] = answer
	envelope["target_path"] = targetPath

	encoded, err := json.Marshal(envelope)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(encoded), nil
}

func generateTraceID() string {
	const alphabet = "0123456789abcdef"
	builder := strings.Builder{}
	builder.Grow(32)
	for index := 0; index < 32; index++ {
		builder.WriteByte(alphabet[rand.Intn(len(alphabet))])
	}
	return builder.String()
}

func (c *Client) streamRequest(path string, body any, extraHeaders map[string]string) (io.ReadCloser, string, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequest(http.MethodPost, DeepSeekOrigin+path, bytes.NewReader(payload))
	if err != nil {
		return nil, "", err
	}
	for key, value := range buildBrowserHeaders(c.credentials) {
		req.Header.Set(key, value)
	}
	for key, value := range extraHeaders {
		req.Header.Set(key, value)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", &WebError{Message: fmt.Sprintf("DeepSeek %s network error: %v", path, err)}
	}
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		detail := string(raw)
		if strings.Contains(detail, "invalid chat session id") {
			return nil, "", &InvalidChatSessionError{
				WebError: WebError{Message: detail, Status: resp.StatusCode},
			}
		}
		return nil, "", &WebError{
			Message: fmt.Sprintf("DeepSeek %s failed with %d: %s", path, resp.StatusCode, detail),
			Status:  resp.StatusCode,
		}
	}
	return resp.Body, resp.Header.Get("Content-Type"), nil
}

func (c *Client) streamCompletion(prompt string, chatSessionID *string, parentMessageID *int64, options CompletionOptions, meta *StreamMetadata, emit func(StreamDelta)) error {
	header, err := c.powHeader(completionPath)
	if err != nil {
		return err
	}
	body := map[string]any{
		"chat_session_id":   chatSessionID,
		"model_type":        completionModelType,
		"parent_message_id": parentMessageID,
		"preempt":           false,
		"prompt":            prompt,
		"ref_file_ids":      refFileIDs(options.FileIDs),
		"search_enabled":    options.SearchEnabled,
		"thinking_enabled":  options.ThinkingEnabled,
		"stream":            true,
		"meta": map[string]any{
			"trace_id":         generateTraceID(),
			"timestamp_offset": rand.Intn(101),
		},
	}
	reader, contentType, err := c.streamRequest(completionPath, body, map[string]string{"x-ds-pow-response": header})
	if err != nil {
		return err
	}
	defer reader.Close()

	if !strings.Contains(contentType, "text/event-stream") {
		raw, _ := io.ReadAll(reader)
		if bizErr := bizErrorFromPayload(raw); bizErr != nil {
			return bizErr
		}
		return &WebError{
			Message: fmt.Sprintf("unexpected DeepSeek response content-type[%s]: %s", contentType, truncateChars(string(raw), 300)),
		}
	}
	return ParseCompletionStream(reader, meta, emit)
}

func (c *Client) streamContinue(chatSessionID string, messageID int64, meta *StreamMetadata, emit func(StreamDelta)) error {
	header, err := c.powHeader(continuePath)
	if err != nil {
		return err
	}
	body := map[string]any{
		"chat_session_id": chatSessionID,
		"message_id":      messageID,
		"stream":          true,
	}
	reader, contentType, err := c.streamRequest(continuePath, body, map[string]string{"x-ds-pow-response": header})
	if err != nil {
		return err
	}
	defer reader.Close()

	if !strings.Contains(contentType, "text/event-stream") {
		raw, _ := io.ReadAll(reader)
		if bizErr := bizErrorFromPayload(raw); bizErr != nil {
			return bizErr
		}
		return &WebError{
			Message: fmt.Sprintf("unexpected DeepSeek response content-type[%s]: %s", contentType, truncateChars(string(raw), 300)),
		}
	}
	return ParseCompletionStream(reader, meta, emit)
}

func (c *Client) CompleteStream(prompt string, chatSessionID *string, parentMessageID *int64, options CompletionOptions, emit func(StreamDelta)) (CompletionResult, error) {
	var lastErr error
	emitted := false
	guarded := func(delta StreamDelta) {
		emitted = true
		if emit != nil {
			emit(delta)
		}
	}
	for attempt := 0; attempt < maxRetries; attempt++ {
		result, err := c.completeOnceWith(prompt, chatSessionID, parentMessageID, options, guarded)
		if err == nil {
			return result, nil
		}
		var invalid *InvalidChatSessionError
		if asInvalidChatSession(err, &invalid) {
			return CompletionResult{}, err
		}
		var webErr *WebError
		if emitted || !asWebError(err, &webErr) || !isRetryable(webErr.Status) || attempt >= maxRetries-1 {
			return CompletionResult{}, err
		}
		lastErr = err
		time.Sleep(backoffDuration(attempt))
	}
	if lastErr != nil {
		return CompletionResult{}, lastErr
	}
	return CompletionResult{}, &WebError{Message: "DeepSeek completion failed"}
}

func (c *Client) Complete(prompt string, chatSessionID *string, parentMessageID *int64, options CompletionOptions) (CompletionResult, error) {
	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		result, err := c.completeOnce(prompt, chatSessionID, parentMessageID, options)
		if err == nil {
			return result, nil
		}
		var invalid *InvalidChatSessionError
		if asInvalidChatSession(err, &invalid) {
			return CompletionResult{}, err
		}
		var webErr *WebError
		if !asWebError(err, &webErr) || !isRetryable(webErr.Status) || attempt >= maxRetries-1 {
			return CompletionResult{}, err
		}
		lastErr = err
		time.Sleep(backoffDuration(attempt))
	}
	if lastErr != nil {
		return CompletionResult{}, lastErr
	}
	return CompletionResult{}, &WebError{Message: "DeepSeek completion failed"}
}

func (c *Client) completeOnce(prompt string, chatSessionID *string, parentMessageID *int64, options CompletionOptions) (CompletionResult, error) {
	return c.completeOnceWith(prompt, chatSessionID, parentMessageID, options, nil)
}

func (c *Client) completeOnceWith(prompt string, chatSessionID *string, parentMessageID *int64, options CompletionOptions, emit func(StreamDelta)) (CompletionResult, error) {
	meta := &StreamMetadata{}
	content := strings.Builder{}
	thinking := strings.Builder{}

	err := c.streamCompletion(prompt, chatSessionID, parentMessageID, options, meta, func(delta StreamDelta) {
		switch delta.Kind {
		case KindThinking:
			thinking.WriteString(delta.Text)
		case KindResponse:
			content.WriteString(delta.Text)
		default:
			return
		}
		if emit != nil {
			emit(delta)
		}
	})
	if err != nil {
		return CompletionResult{}, err
	}

	if hint := meta.Hint; hint != nil {
		if asText(hint["type"]) == "error" {
			detail := asText(hint["content"])
			if detail == "" {
				detail = "Unknown error"
			}
			finishReason := asText(hint["finish_reason"])
			message := "DeepSeek error: " + detail
			if finishReason != "" {
				message += " (finish_reason: " + finishReason + ")"
			}
			return CompletionResult{}, &WebError{Message: message, Status: 400}
		}
	}

	sessionID := meta.ChatSessionID
	if sessionID == "" && chatSessionID != nil {
		sessionID = *chatSessionID
	}
	sessionID = c.resumeTruncatedAnswerWith(sessionID, meta, &content, &thinking, emit)

	result := CompletionResult{
		Content:       cleanDSMLTags(content.String()),
		Thinking:      cleanDSMLTags(thinking.String()),
		MessageID:     meta.MessageID,
		ChatSessionID: sessionID,
		Title:         meta.Title,
	}
	return result, nil
}

func (c *Client) resumeTruncatedAnswer(chatSessionID string, meta *StreamMetadata, content, thinking *strings.Builder) string {
	return c.resumeTruncatedAnswerWith(chatSessionID, meta, content, thinking, nil)
}

func (c *Client) resumeTruncatedAnswerWith(chatSessionID string, meta *StreamMetadata, content, thinking *strings.Builder, emit func(StreamDelta)) string {
	attempts := 0
	for needsContinue(meta) && attempts < maxContinueAttempts {
		if chatSessionID == "" || meta.MessageID == nil {
			break
		}
		attempts++
		resumeMeta := &StreamMetadata{}
		err := c.streamContinue(chatSessionID, *meta.MessageID, resumeMeta, func(delta StreamDelta) {
			switch delta.Kind {
			case KindThinking:
				thinking.WriteString(delta.Text)
			case KindResponse:
				content.WriteString(delta.Text)
			default:
				return
			}
			if emit != nil {
				emit(delta)
			}
		})
		if err != nil {
			var invalid *InvalidChatSessionError
			if asInvalidChatSession(err, &invalid) {
				return chatSessionID
			}
			break
		}
		if resumeMeta.ChatSessionID != "" {
			chatSessionID = resumeMeta.ChatSessionID
			meta.ChatSessionID = chatSessionID
		}
		if resumeMeta.MessageID != nil {
			meta.MessageID = resumeMeta.MessageID
		}
		meta.AutoContinue = resumeMeta.AutoContinue
		meta.HasPendingFragment = resumeMeta.HasPendingFragment
		meta.IncompleteMessage = resumeMeta.IncompleteMessage
		if hint := resumeMeta.Hint; hint != nil && asText(hint["type"]) == "error" {
			break
		}
		meta.Close = resumeMeta.Close
	}
	return chatSessionID
}

func asInvalidChatSession(err error, target **InvalidChatSessionError) bool {
	converted, ok := err.(*InvalidChatSessionError)
	if !ok {
		return false
	}
	*target = converted
	return true
}

func asWebError(err error, target **WebError) bool {
	if converted, ok := err.(*WebError); ok {
		*target = converted
		return true
	}
	if invalid, ok := err.(*InvalidChatSessionError); ok {
		*target = &invalid.WebError
		return true
	}
	return false
}

func needsContinue(meta *StreamMetadata) bool {
	if meta.AutoContinue || meta.HasPendingFragment {
		return true
	}
	if meta.Close == nil {
		return false
	}
	return asText(meta.Close["click_behavior"]) == "continue"
}

func isRetryable(status int) bool {
	return status == 0 || status == 429 || status == 502 || status == 503
}

func backoffDuration(attempt int) time.Duration {
	base := 5.0 * float64(int(1)<<uint(attempt))
	jitter := base * rand.Float64()
	return time.Duration((base + jitter) * float64(time.Second))
}