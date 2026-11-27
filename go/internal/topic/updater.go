package topic

import (
	"encoding/json"
	"fmt"
	"strings"

	"noteai/internal/llm"
	"noteai/internal/model"
	"noteai/internal/store"
)

type Updater struct {
	client llm.Client
	engine *SuggestionEngine
}

func NewUpdater(client llm.Client) *Updater {
	return &Updater{client: client, engine: NewSuggestionEngine()}
}

func (u *Updater) Update(messages []model.ChatMessage, latestQuestion, latestAnswer string, existing *model.TopicDocument) (model.TopicDocument, error) {
	transcript := renderTranscript(messages)
	existingMarkdown := "暂无主题文档。"
	if existing != nil {
		existingMarkdown = store.RenderTopicMarkdown(*existing)
	}

	suggestionText := strings.Join([]string{transcript, latestQuestion, latestAnswer}, "\n")
	suggestedOutline := u.engine.BuildSuggestions(suggestionText)
	suggestedOutlineJSON := marshalIndent(suggestedOutline)

	prompt := buildSummaryPrompt(suggestedOutlineJSON, existingMarkdown, transcript, latestQuestion, latestAnswer)

	response, err := u.client.CreateChatCompletion([]llm.Message{
		{Role: "system", Content: "你擅长把持续对话整理成结构化主题文档，并且只输出 JSON。"},
		{Role: "user", Content: prompt},
	}, 0.2)
	if err != nil {
		return model.TopicDocument{}, err
	}

	payload, err := parseJSONObject(response)
	if err != nil {
		return model.TopicDocument{}, err
	}
	document := topicDocumentFromMap(payload)

	draftOutline := mergeOutlineNodes(document.Outline, suggestedOutline)
	draftOutline = u.engine.EnrichOutline(draftOutline, suggestionText)
	refinedOutline := u.refineOutline(draftOutline, transcript, latestQuestion, latestAnswer)
	document.Outline = mergeOutlineNodes(draftOutline, refinedOutline)
	document.Outline = u.engine.EnrichOutline(document.Outline, suggestionText)
	document.UpdatedAt = model.UTCNowISO()
	document.Turns = countAssistantTurns(messages)
	return document, nil
}

func (u *Updater) refineOutline(draft []model.OutlineNode, transcript, latestQuestion, latestAnswer string) []model.OutlineNode {
	outlineJSON := marshalIndent(draft)
	prompt := buildRefinePrompt(outlineJSON, transcript, latestQuestion, latestAnswer)

	response, err := u.client.CreateChatCompletion([]llm.Message{
		{Role: "system", Content: "你擅长对主题目录做二次拆解和补全，并且只输出 JSON 数组。"},
		{Role: "user", Content: prompt},
	}, 0.15)
	if err != nil {
		return nil
	}

	items, err := parseJSONArray(response)
	if err != nil {
		return nil
	}
	nodes := make([]model.OutlineNode, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if strings.TrimSpace(asString(record["title"])) == "" {
			continue
		}
		nodes = append(nodes, outlineNodeFromMap(record))
	}
	return nodes
}

func renderTranscript(messages []model.ChatMessage) string {
	if len(messages) == 0 {
		return "暂无对话"
	}
	lines := make([]string, 0, len(messages))
	for index, message := range messages {
		role := "助手"
		if message.Role == "user" {
			role = "用户"
		}
		lines = append(lines, fmt.Sprintf("%d. %s: %s", index+1, role, message.Content))
	}
	return strings.Join(lines, "\n")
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
		status = "待展开"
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
