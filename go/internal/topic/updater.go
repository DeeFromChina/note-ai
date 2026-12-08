package topic

import (
	"encoding/json"
	"fmt"
	"strings"

	"noteai/internal/llm"
	"noteai/internal/model"
	"noteai/internal/store"
)

const (
	transcriptMaxMessages  = 20
	transcriptMessageChars = 700
	transcriptMaxChars     = 6000
	summaryMaxTokens       = 1500
)

type Updater struct {
	client    llm.Client
	engine    *SuggestionEngine
	maxTokens int
}

func NewUpdater(client llm.Client) *Updater {
	return &Updater{client: client, engine: NewSuggestionEngine()}
}

func (u *Updater) SetMaxTokens(maxTokens int) {
	if maxTokens > 0 {
		u.maxTokens = maxTokens
	}
}

func (u *Updater) effectiveMaxTokens() int {
	if u.maxTokens > 0 {
		return u.maxTokens
	}
	return summaryMaxTokens
}

func (u *Updater) effectiveDigestMaxTokens() int {
	if u.maxTokens > 0 {
		return u.maxTokens
	}
	return digestMaxTokens
}

func (u *Updater) Update(messages []model.ChatMessage, latestQuestion, latestAnswer string, existing *model.TopicDocument) (model.TopicDocument, error) {
	transcript := renderTranscript(messages)
	turns := countAssistantTurns(messages)
	if existing != nil && existing.Turns+1 > turns {
		turns = existing.Turns + 1
	}
	rebuild := needsRebuild(turns)

	existingMarkdown := "暂无主题文档。"
	if existing != nil && !rebuild {
		existingMarkdown = store.RenderTopicMarkdown(*existing)
	}

	suggestionText := strings.Join([]string{transcript, latestQuestion, latestAnswer}, "\n")
	suggestedOutline := u.engine.BuildSuggestions(suggestionText)
	suggestedOutlineJSON := marshalIndent(suggestedOutline)

	prompt := buildSummaryPrompt(suggestedOutlineJSON, existingMarkdown, transcript, latestQuestion, latestAnswer)

	response, err := u.complete([]llm.Message{
		{Role: "system", Content: "你擅长把持续对话整理成结构化主题文档，并且只输出 JSON。"},
		{Role: "user", Content: prompt},
	}, 0.2, u.effectiveMaxTokens())
	if err != nil {
		return model.TopicDocument{}, err
	}

	payload, err := parseJSONObject(response)
	if err != nil {
		return model.TopicDocument{}, err
	}
	document := topicDocumentFromMap(payload)

	outline := markSource(cloneNodes(document.Outline), sourceLLM)
	if existing != nil && !rebuild {
		inheritState(outline, existing.Outline)
	}
	if existing == nil || rebuild {
		outline = mergeOutlineNodes(outline, suggestedOutline)
	}
	outline = u.engine.EnrichOutline(outline, suggestionText)
	outline = u.engine.PruneOutline(outline, suggestionText)
	document.Outline = outline
	document.UpdatedAt = model.UTCNowISO()
	document.Turns = turns
	return document, nil
}

func inheritState(outline, previous []model.OutlineNode) {
	for index := range outline {
		prior, ok := findNode(previous, outline[index].Title)
		if !ok {
			continue
		}
		outline[index].Hits = prior.Hits
		outline[index].Misses = prior.Misses
		if prior.Source != "" {
			outline[index].Source = prior.Source
		}
		inheritState(outline[index].Children, prior.Children)
	}
}

func findNode(nodes []model.OutlineNode, title string) (model.OutlineNode, bool) {
	key := conceptKey(title)
	for _, node := range nodes {
		if conceptKey(node.Title) == key {
			return node, true
		}
	}
	return model.OutlineNode{}, false
}

func (u *Updater) complete(messages []llm.Message, temperature float64, maxTokens int) (string, error) {
	if client, ok := u.client.(llm.OptionedClient); ok {
		return client.CreateChatCompletionWithOptions(messages, llm.Options{Temperature: temperature, MaxTokens: maxTokens})
	}
	return u.client.CreateChatCompletion(messages, temperature)
}

func cloneNodes(nodes []model.OutlineNode) []model.OutlineNode {
	cloned := make([]model.OutlineNode, 0, len(nodes))
	for _, node := range nodes {
		cloned = append(cloned, cloneNode(node))
	}
	return cloned
}

func renderTranscript(messages []model.ChatMessage) string {
	if len(messages) == 0 {
		return "暂无对话"
	}
	if len(messages) > transcriptMaxMessages {
		messages = messages[len(messages)-transcriptMaxMessages:]
	}
	lines := make([]string, 0, len(messages))
	budget := transcriptMaxChars
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		role := "助手"
		if message.Role == "user" {
			role = "用户"
		}
		content := truncateRunes(strings.TrimSpace(message.Content), transcriptMessageChars)
		line := fmt.Sprintf("%d. %s: %s", index+1, role, content)
		if len([]rune(line)) > budget && len(lines) > 0 {
			break
		}
		budget -= len([]rune(line))
		lines = append(lines, line)
	}
	for left, right := 0, len(lines)-1; left < right; left, right = left+1, right-1 {
		lines[left], lines[right] = lines[right], lines[left]
	}
	return strings.Join(lines, "\n")
}

func truncateRunes(text string, limit int) string {
	if limit <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

func countAssistantTurns(messages []model.ChatMessage) int {
	count := 0
	for _, message := range messages {
		if message.Role == "assistant" {
			count++
		}
	}
	return count
}

func marshalIndent(value any) string {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func parseJSONObject(rawText string) (map[string]any, error) {
	stripped := strings.TrimSpace(rawText)
	var payload map[string]any
	if err := json.Unmarshal([]byte(stripped), &payload); err == nil {
		return payload, nil
	}
	start := strings.Index(stripped, "{")
	end := strings.LastIndex(stripped, "}")
	if start < 0 || end < 0 || end <= start {
		return nil, fmt.Errorf("Topic summary is not valid JSON: %s", rawText)
	}
	if err := json.Unmarshal([]byte(stripped[start:end+1]), &payload); err != nil {
		return nil, fmt.Errorf("Topic summary is not valid JSON: %s", rawText)
	}
	return payload, nil
}

func parseJSONArray(rawText string) ([]any, error) {
	stripped := strings.TrimSpace(rawText)
	var payload any
	if err := json.Unmarshal([]byte(stripped), &payload); err == nil {
		if list, ok := payload.([]any); ok {
			return list, nil
		}
		return nil, fmt.Errorf("Outline refinement must be a JSON array: %s", rawText)
	}
	start := strings.Index(stripped, "[")
	end := strings.LastIndex(stripped, "]")
	if start < 0 || end < 0 || end <= start {
		return nil, fmt.Errorf("Outline refinement is not valid JSON array: %s", rawText)
	}
	var list []any
	if err := json.Unmarshal([]byte(stripped[start:end+1]), &list); err != nil {
		return nil, fmt.Errorf("Outline refinement is not valid JSON array: %s", rawText)
	}
	return list, nil
}

func topicDocumentFromMap(payload map[string]any) model.TopicDocument {
	return model.TopicDocument{
		Title:           asString(payload["title"]),
		Overview:        asString(payload["overview"]),
		Outline:         outlineNodesFromAny(payload["outline"]),
		KeyPoints:       stringListFromAny(payload["key_points"]),
		DiscussedPoints: stringListFromAny(payload["discussed_points"]),
		OpenQuestions:   stringListFromAny(payload["open_questions"]),
		NextSteps:       stringListFromAny(payload["next_steps"]),
	}
}

func outlineNodesFromAny(value any) []model.OutlineNode {
	list, ok := value.([]any)
	if !ok {
		return []model.OutlineNode{}
	}
	nodes := make([]model.OutlineNode, 0, len(list))
	for _, item := range list {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		nodes = append(nodes, outlineNodeFromMap(record))
	}
	return nodes
}

func outlineNodeFromMap(record map[string]any) model.OutlineNode {
	status := strings.TrimSpace(asString(record["status"]))
	if status == "" {
		status = statusPending
	}
	return model.OutlineNode{
		Title:    strings.TrimSpace(asString(record["title"])),
		Summary:  strings.TrimSpace(asString(record["summary"])),
		Status:   status,
		Children: outlineNodesFromAny(record["children"]),
	}
}

func stringListFromAny(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func asString(value any) string {
	text, _ := value.(string)
	return text
}
