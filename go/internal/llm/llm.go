package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"noteai/internal/model"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Client interface {
	CreateChatCompletion(messages []Message, temperature float64) (string, error)
}

type Options struct {
	Temperature float64
	MaxTokens   int
}

type OptionedClient interface {
	CreateChatCompletionWithOptions(messages []Message, options Options) (string, error)
}

type OpenAIConfig struct {
	APIKey         string
	BaseURL        string
	Model          string
	TimeoutSeconds int
	MaxTokens      int
}

type OpenAICompatibleClient struct {
	config     OpenAIConfig
	httpClient *http.Client
}

const defaultTimeout = 120 * time.Second

const (
	defaultMaxTokens  = 4096
	maxTokensCeiling  = 16384
	maxTokensAttempts = 3
)

func NewOpenAICompatibleClient(config OpenAIConfig) *OpenAICompatibleClient {
	timeout := defaultTimeout
	if config.TimeoutSeconds > 0 {
		timeout = time.Duration(config.TimeoutSeconds) * time.Second
	}
	return &OpenAICompatibleClient{
		config:     config,
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (c *OpenAICompatibleClient) CreateChatCompletion(messages []Message, temperature float64) (string, error) {
	return c.CreateChatCompletionWithOptions(messages, Options{Temperature: temperature})
}

func (c *OpenAICompatibleClient) CreateChatCompletionWithOptions(messages []Message, options Options) (string, error) {
	maxTokens := options.MaxTokens
	if maxTokens <= 0 {
		maxTokens = c.config.MaxTokens
	}
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}

	var lastErr error
	for attempt := 0; attempt < maxTokensAttempts; attempt++ {
		content, truncated, err := c.requestCompletion(messages, options.Temperature, maxTokens)
		if err != nil {
			return "", err
		}
		if !truncated {
			return content, nil
		}
		lastErr = fmt.Errorf("LLM response truncated at max_tokens=%d", maxTokens)
		if maxTokens >= maxTokensCeiling {
			break
		}
		maxTokens = nextMaxTokens(maxTokens)
	}
	return "", lastErr
}

func nextMaxTokens(current int) int {
	if current <= 0 {
		return defaultMaxTokens
	}
	doubled := current * 2
	if doubled > maxTokensCeiling {
		return maxTokensCeiling
	}
	return doubled
}

func (c *OpenAICompatibleClient) requestCompletion(messages []Message, temperature float64, maxTokens int) (string, bool, error) {
	endpoint := c.resolveEndpoint()
	payload := map[string]any{
		"model":       c.config.Model,
		"messages":    messages,
		"temperature": temperature,
	}
	if maxTokens > 0 {
		payload["max_tokens"] = maxTokens
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", false, err
	}

	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(c.config.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.config.APIKey))
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("LLM request failed: %v", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", false, fmt.Errorf("LLM request failed: %v", err)
	}
	if resp.StatusCode >= 400 {
		return "", false, fmt.Errorf("LLM request failed with status %d: %s", resp.StatusCode, string(raw))
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return "", false, fmt.Errorf("LLM request failed: %v", err)
	}
	truncated := finishReasonTruncated(decoded)
	content, err := extractMessageContent(decoded)
	if err != nil {
		if truncated {
			return "", true, nil
		}
		return "", false, err
	}
	return content, truncated, nil
}

func (c *OpenAICompatibleClient) resolveEndpoint() string {
	baseURL := strings.TrimRight(c.config.BaseURL, "/")
	if strings.HasSuffix(baseURL, "/chat/completions") {
		return baseURL
	}
	return baseURL + "/chat/completions"
}

func resolveModelsEndpoint(baseURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(trimmed, "/chat/completions") {
		trimmed = strings.TrimSuffix(trimmed, "/chat/completions")
	}
	if strings.HasSuffix(trimmed, "/models") {
		return trimmed
	}
	return trimmed + "/models"
}

func ListModels(baseURL, apiKey string, timeoutSeconds int) ([]string, error) {
	if strings.TrimSpace(baseURL) == "" {
		return nil, fmt.Errorf("base url 不能为空")
	}
	client := &http.Client{Timeout: defaultTimeout}
	if timeoutSeconds > 0 {
		client.Timeout = time.Duration(timeoutSeconds) * time.Second
	}
	req, err := http.NewRequest(http.MethodGet, resolveModelsEndpoint(baseURL), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("获取模型列表失败: %v", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("获取模型列表失败: %v", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("获取模型列表失败（HTTP %d）: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("获取模型列表失败: %v", err)
	}
	return extractModelIDs(decoded), nil
}

func extractModelIDs(payload map[string]any) []string {
	records, _ := payload["data"].([]any)
	if len(records) == 0 {
		records, _ = payload["models"].([]any)
	}
	ids := make([]string, 0, len(records))
	seen := make(map[string]bool, len(records))
	for _, item := range records {
		id := ""
		switch value := item.(type) {
		case string:
			id = value
		case map[string]any:
			id = asString(value["id"])
		}
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

func finishReasonTruncated(payload map[string]any) bool {
	choices, _ := payload["choices"].([]any)
	if len(choices) == 0 {
		return false
	}
	first, _ := choices[0].(map[string]any)
	return strings.TrimSpace(asString(first["finish_reason"])) == "length"
}

func extractMessageContent(payload map[string]any) (string, error) {
	choices, _ := payload["choices"].([]any)
	if len(choices) == 0 {
		return "", fmt.Errorf("LLM response missing choices: %v", payload)
	}
	first, _ := choices[0].(map[string]any)
	message, _ := first["message"].(map[string]any)

	switch content := message["content"].(type) {
	case string:
		if trimmed := strings.TrimSpace(content); trimmed != "" {
			return trimmed, nil
		}
	case []any:
		parts := make([]string, 0, len(content))
		for _, item := range content {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if text, ok := record["text"].(string); ok && asString(record["type"]) == "text" && text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) > 0 {
			return strings.TrimSpace(strings.Join(parts, "\n")), nil
		}
	}
	return "", fmt.Errorf("LLM response missing message content: %v", payload)
}

func asString(value any) string {
	text, _ := value.(string)
	return text
}

type DemoClient struct{}

func NewDemoClient() *DemoClient { return &DemoClient{} }

func (d *DemoClient) CreateChatCompletion(messages []Message, temperature float64) (string, error) {
	prompt := latestUserContent(messages)
	if strings.Contains(prompt, "目录深挖助手") || strings.Contains(prompt, "JSON 数组") {
		return "[]", nil
	}
	if strings.Contains(prompt, "主题介绍文档") {
		return buildTopicSummary(prompt), nil
	}
	return buildChatAnswer(prompt), nil
}

func latestUserContent(messages []Message) string {
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Role == "user" {
			return messages[index].Content
		}
	}
	return ""
}

func buildChatAnswer(prompt string) string {
	topic := guessTopic(prompt)
	if topic != "" && topic != "讨论主题" {
		return fmt.Sprintf("可以，我们可以继续从%s、场景、风险和下一步建议这几个方向深入。", topic)
	}
	return "可以，我们可以继续从背景、现状、关键因素和下一步建议几个方向深入。"
}

func buildTopicSummary(prompt string) string {
	topic := guessTopic(prompt)
	if topic == "" {
		topic = "讨论主题"
	}
	nodes := []model.OutlineNode{
		{
			Title:   "主题定义",
			Summary: "明确当前讨论的对象、边界和基本概念。",
			Status:  "已讨论",
			Children: []model.OutlineNode{
				{Title: topic + "的定义", Status: "待展开"},
				{Title: "讨论边界", Status: "待展开"},
			},
		},
		{
			Title:   "核心拆解",
			Summary: "把主题拆成若干可继续追问的分析面。",
			Status:  "待展开",
			Children: []model.OutlineNode{
				{Title: "现状分析", Status: "待展开"},
				{Title: "关键因素", Status: "待展开"},
				{Title: "影响链路", Status: "待展开"},
			},
		},
		{
			Title:   "进一步追问",
			Summary: "保留后续值得继续深入的问题。",
			Status:  "建议补充",
			Children: []model.OutlineNode{
				{Title: "有哪些数据需要补充", Status: "建议补充"},
				{Title: "哪些变量会改变判断", Status: "建议补充"},
			},
		},
	}

	payload := map[string]any{
		"title":    topic,
		"overview": fmt.Sprintf("当前讨论围绕%s展开，已经形成了一个可以持续追问和逐步细化的主题脉络。", topic),
		"outline":  nodes,
		"key_points": []string{
			"主题聚焦于" + topic,
			"回答需要和之前的讨论保持连贯",
		},
		"discussed_points": []string{"已完成主题定义和初步拆解"},
		"open_questions":   []string{"还可以继续深入分析哪些细节"},
		"next_steps":       []string{"继续补充事实、拆解结构并形成更完整的文档"},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

var topicKeywords = []string{
	"小红书",
	"商品",
	"供需关系",
	"商业模式",
	"用户群体",
	"个人号",
	"品牌",
	"产品",
	"方案",
	"系统",
	"项目",
	"平台",
}

var guessTopicPattern = regexp.MustCompile(`[\x{4E00}-\x{9FA5}A-Za-z0-9]{2,12}`)

func guessTopic(prompt string) string {
	for _, keyword := range topicKeywords {
		if strings.Contains(prompt, keyword) {
			return keyword
		}
	}
	if match := guessTopicPattern.FindString(prompt); match != "" {
		return match
	}
	return "讨论主题"
}
