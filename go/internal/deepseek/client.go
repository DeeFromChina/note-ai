package deepseek

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	DeepSeekOrigin      = "https://chat.deepseek.com"
	sessionPagePath     = "/api/v0/chat_session/fetch_page"
	usersCurrentPath    = "/api/v0/users/current"
	historyMessagesPath = "/api/v0/chat/history_messages"
	sessionCreatePath   = "/api/v0/chat_session/create"
	completionPath      = "/api/v0/chat/completion"
	powChallengePath    = "/api/v0/chat/create_pow_challenge"
	uploadFilePath      = "/api/v0/file/upload_file"
	fetchFilesPath      = "/api/v0/file/fetch_files"
	defaultTimeout      = 60 * time.Second
	pageSize            = 40
	authFailedBizCode   = 40003
)

type WebError struct {
	Message string
	Status  int
}

func (e *WebError) Error() string { return e.Message }

type InvalidChatSessionError struct {
	WebError
}

func (e *InvalidChatSessionError) Error() string { return e.Message }

type Client struct {
	credentials Credentials
	timeout     time.Duration
	httpClient  *http.Client
}

func NewClient(credentials Credentials, timeoutSeconds int) *Client {
	duration := defaultTimeout
	if timeoutSeconds > 0 {
		duration = time.Duration(timeoutSeconds) * time.Second
	}
	return &Client{
		credentials: credentials,
		timeout:     duration,
		httpClient:  &http.Client{Timeout: duration},
	}
}

func (c *Client) Credentials() Credentials {
	return c.credentials
}

func buildBrowserHeaders(credentials Credentials) map[string]string {
	headers := map[string]string{
		"Accept":                     "*/*",
		"Content-Type":               "application/json",
		"Origin":                     DeepSeekOrigin,
		"Referer":                    DeepSeekOrigin + "/",
		"User-Agent":                 credentials.UserAgentOrDefault(),
		"Sec-Fetch-Dest":             "empty",
		"Sec-Fetch-Mode":             "cors",
		"Sec-Fetch-Site":             "same-origin",
		"Sec-Ch-Ua":                  `"Chromium";v="120", "Google Chrome";v="120", "Not-A.Brand";v="99"`,
		"Sec-Ch-Ua-Mobile":           "?0",
		"Sec-Ch-Ua-Platform":         `"macOS"`,
		"Sec-Ch-Ua-Platform-Version": `"14.0.0"`,
		"Sec-Ch-Ua-Arch":             `"arm"`,
		"Sec-Ch-Ua-Bitness":          `"64"`,
		"Sec-Ch-Ua-Full-Version":     `"120.0.0.0"`,
		"Sec-Ch-Ua-Model":            `""`,
		"x-client-platform":          "web",
		"x-client-version":           "2.0.0",
		"x-app-version":              "2.0.0",
		"x-client-locale":            "zh_CN",
		"x-client-timezone-offset":   "28800",
	}
	if trimmed := strings.TrimSpace(credentials.Cookie); trimmed != "" {
		headers["Cookie"] = trimmed
	}
	if trimmed := strings.TrimSpace(credentials.Bearer); trimmed != "" {
		headers["Authorization"] = "Bearer " + trimmed
	}
	return headers
}

func (c *Client) request(method, path string, body any, extraHeaders map[string]string) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, DeepSeekOrigin+path, reader)
	if err != nil {
		return nil, 0, err
	}
	for key, value := range buildBrowserHeaders(c.credentials) {
		req.Header.Set(key, value)
	}
	for key, value := range extraHeaders {
		req.Header.Set(key, value)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, &WebError{Message: fmt.Sprintf("DeepSeek %s network error: %v", path, err)}
	}
	defer resp.Body.Close()

	payload, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, resp.StatusCode, &WebError{Message: fmt.Sprintf("DeepSeek %s read error: %v", path, readErr)}
	}
	if resp.StatusCode >= 400 {
		detail := string(payload)
		if strings.Contains(detail, "invalid chat session id") {
			return nil, resp.StatusCode, &InvalidChatSessionError{
				WebError: WebError{Message: detail, Status: resp.StatusCode},
			}
		}
		return nil, resp.StatusCode, &WebError{
			Message: fmt.Sprintf("DeepSeek %s failed with %d: %s", path, resp.StatusCode, detail),
			Status:  resp.StatusCode,
		}
	}
	if bizErr := bizErrorFromPayload(payload); bizErr != nil {
		return nil, resp.StatusCode, bizErr
	}
	return payload, resp.StatusCode, nil
}

func bizErrorFromPayload(payload []byte) error {
	var probe struct {
		Code any    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(payload, &probe); err != nil {
		return nil
	}
	code, ok := asInt(probe.Code)
	if !ok || code == 0 {
		return nil
	}
	if code == authFailedBizCode {
		return &WebError{Message: "DeepSeek 授权已过期，请重新绑定账号", Status: http.StatusUnauthorized}
	}
	message := strings.TrimSpace(probe.Msg)
	if message == "" {
		message = "Unknown error"
	}
	return &WebError{Message: fmt.Sprintf("DeepSeek error %d: %s", code, message), Status: http.StatusBadRequest}
}

func decodePayload(payload []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var decoded map[string]any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, &WebError{Message: fmt.Sprintf("DeepSeek returned non-JSON payload: %s", truncateChars(string(payload), 200))}
	}
	return decoded, nil
}

func extractBizData(payload map[string]any) map[string]any {
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return map[string]any{}
	}
	if bizData, ok := data["biz_data"].(map[string]any); ok {
		return bizData
	}
	return data
}

func (c *Client) VerifyCredentials() (map[string]any, error) {
	payload, _, err := c.request(http.MethodGet, usersCurrentPath, nil, nil)
	if err != nil {
		return nil, err
	}
	decoded, err := decodePayload(payload)
	if err != nil {
		return nil, err
	}
	bizData := extractBizData(decoded)
	if len(bizData) == 0 {
		return nil, &WebError{Message: "DeepSeek credentials look invalid: no user profile returned"}
	}
	return bizData, nil
}

func (c *Client) CreateSession() (string, error) {
	payload, _, err := c.request(http.MethodPost, sessionCreatePath, map[string]any{}, nil)
	if err != nil {
		return "", err
	}
	decoded, err := decodePayload(payload)
	if err != nil {
		return "", err
	}
	session, _ := extractBizData(decoded)["chat_session"].(map[string]any)
	sessionID := asText(session["id"])
	if sessionID == "" {
		return "", &WebError{Message: fmt.Sprintf("DeepSeek did not return a chat session id: %v", decoded)}
	}
	return sessionID, nil
}

func (c *Client) FetchSessions(count int) ([]map[string]any, error) {
	if count <= 0 {
		count = pageSize
	}
	sessions := make([]map[string]any, 0, count)
	seen := map[string]bool{}
	var cursor *float64

	for {
		query := fmt.Sprintf("?count=%d", count)
		if cursor != nil {
			query += "&lte_updated_at=" + pythonFloatText(*cursor)
		}
		payload, _, err := c.request(http.MethodGet, sessionPagePath+query, nil, nil)
		if err != nil {
			return sessions, err
		}
		decoded, err := decodePayload(payload)
		if err != nil {
			return sessions, err
		}
		batch, _ := extractBizData(decoded)["chat_sessions"].([]any)
		if len(batch) == 0 {
			break
		}

		newItems := make([]map[string]any, 0, len(batch))
		for _, item := range batch {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id := asText(entry["id"])
			if id == "" || seen[id] {
				continue
			}
			newItems = append(newItems, entry)
		}
		if len(newItems) == 0 {
			break
		}
		for _, entry := range newItems {
			seen[asText(entry["id"])] = true
			sessions = append(sessions, entry)
		}

		bizData := extractBizData(decoded)
		if hasMore, _ := bizData["has_more"].(bool); !hasMore {
			break
		}
		last, ok := batch[len(batch)-1].(map[string]any)
		if !ok {
			break
		}
		next, ok := toFloat(last["updated_at"])
		if !ok {
			break
		}
		cursor = &next
	}
	return sessions, nil
}

func (c *Client) FetchHistory(chatSessionID string) ([]any, error) {
	path := historyMessagesPath + "?chat_session_id=" + chatSessionID
	payload, _, err := c.request(http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, err
	}
	decoded, err := decodePayload(payload)
	if err != nil {
		return nil, err
	}
	messages, _ := extractBizData(decoded)["chat_messages"].([]any)
	if messages == nil {
		return []any{}, nil
	}
	return messages, nil
}

func pythonFloatText(value float64) string {
	text := numberText(value)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}