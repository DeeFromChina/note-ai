package deepseek

import (
	"regexp"
	"sort"
	"strings"

	"noteai/internal/model"
)

const (
	userToolResultPrefix      = "[user tool call result]"
	userToolInstructionPrefix = "[tool instruction]"
	importedSessionPrefix     = "ds-"
)

var sectionMarkers = []string{"[important]:", "[developer]:", "[system]:", "[assistant]:", "<permissions", "<codex"}

var transcriptBodyStops = []string{userToolResultPrefix, "<output>", "[important]:", "[developer]:", "[system]:"}

var harnessPromptPrefixes = []string{
	userToolInstructionPrefix,
	"You are a helpful assistant. You will be presented with a user prompt",
	"Generate a concise UI title",
	"You will receive a JSON string containing a list of callable tools",
}

var (
	toolCallBlock    = regexp.MustCompile(`(?s)<tool_call>.*?</tool_call>`)
	toolCallUnclosed = regexp.MustCompile(`(?s)<tool_call>.*$`)
	envContextBlock  = regexp.MustCompile(`(?s)<environment_context>.*?</environment_context>`)
	turnAbortedBlock = regexp.MustCompile(`(?s)<turn_aborted>.*?</turn_aborted>`)
	transcriptSplit  = regexp.MustCompile(`\[(user|assistant|developer|system|important)\]:`)
	dsmlTags         = regexp.MustCompile(`<[^>]*｜[^>]*>|<\|[^>]*\|>|</?(?:tool_call|tool|tool_use|call|params)>`)
)

type Turn struct {
	Role string
	Body string
}

func parseTranscript(content string) []Turn {
	matches := transcriptSplit.FindAllStringSubmatchIndex(content, -1)
	if len(matches) == 0 {
		return nil
	}
	turns := make([]Turn, 0, len(matches))
	for index, match := range matches {
		role := content[match[2]:match[3]]
		bodyStart := match[1]
		bodyEnd := len(content)
		if index+1 < len(matches) {
			bodyEnd = matches[index+1][0]
		}
		body := content[bodyStart:bodyEnd]

		var cleaned string
		switch role {
		case "user":
			cleaned = cleanUserBody(body)
		case "assistant":
			cleaned = cleanAssistantBody(body)
		default:
			continue
		}
		if cleaned != "" {
			turns = append(turns, Turn{Role: role, Body: cleaned})
		}
	}
	return turns
}

func stripHarness(text string) string {
	text = turnAbortedBlock.ReplaceAllString(text, "")
	return envContextBlock.ReplaceAllString(text, "")
}

func cutAtStops(text string) string {
	cut := len(text)
	for _, marker := range transcriptBodyStops {
		if index := strings.Index(text, marker); index != -1 && index < cut {
			cut = index
		}
	}
	return strings.TrimSpace(text[:cut])
}

func cutTrailingSections(text string) string {
	cut := len(text)
	for _, marker := range sectionMarkers {
		if index := strings.Index(text, marker); index != -1 && index < cut {
			cut = index
		}
	}
	return strings.TrimSpace(text[:cut])
}

func cutAtHarness(text string) string {
	cut := len(text)
	for _, marker := range harnessPromptPrefixes {
		if index := strings.Index(text, marker); index > 0 && index < cut {
			cut = index
		}
	}
	return strings.TrimSpace(text[:cut])
}

func cleanUserBody(body string) string {
	text := cutAtHarness(cutAtStops(stripHarness(body)))
	for _, prefix := range harnessPromptPrefixes {
		if strings.HasPrefix(text, prefix) {
			return ""
		}
	}
	return text
}

func cleanAssistantBody(body string) string {
	text := cutAtStops(stripHarness(body))
	text = toolCallBlock.ReplaceAllString(text, "")
	text = toolCallUnclosed.ReplaceAllString(text, "")
	return strings.TrimSpace(cleanDSMLTags(text))
}

func cleanDSMLTags(text string) string {
	return strings.TrimSpace(dsmlTags.ReplaceAllString(text, ""))
}

func extractUserQuestion(content string) string {
	text := strings.TrimSpace(content)
	if text == "" {
		return ""
	}
	if turns := parseTranscript(text); len(turns) > 0 {
		var questions []string
		for _, turn := range turns {
			if turn.Role == "user" {
				questions = append(questions, turn.Body)
			}
		}
		if len(questions) > 0 {
			return questions[len(questions)-1]
		}
		return ""
	}
	if hasAnyPrefix(text, userToolResultPrefix, userToolInstructionPrefix) {
		return ""
	}
	if hasAnyPrefix(text, harnessPromptPrefixes...) {
		return ""
	}
	return cutAtHarness(cutTrailingSections(stripHarness(text)))
}

func hasAnyPrefix(text string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func extractAssistantAnswer(fragments []any) string {
	parts := make([]string, 0, len(fragments))
	for _, fragment := range fragments {
		item, ok := fragment.(map[string]any)
		if !ok {
			continue
		}
		if asText(item["type"]) != "RESPONSE" {
			continue
		}
		text := asString(item["content"])
		if strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}
	return cleanAssistantBody(strings.Join(parts, "\n"))
}

func asString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func expandRequest(content string) []model.ChatMessage {
	turns := parseTranscript(content)
	if len(turns) == 0 {
		if question := extractUserQuestion(content); question != "" {
			return []model.ChatMessage{{Role: "user", Content: question}}
		}
		return nil
	}
	messages := make([]model.ChatMessage, 0, len(turns))
	for _, turn := range turns {
		messages = append(messages, model.ChatMessage{Role: turn.Role, Content: turn.Body})
	}
	return messages
}

func findReplay(ordered []map[string]any) (int, []Turn) {
	bestIndex := -1
	var bestTurns []Turn
	for index, item := range ordered {
		if strings.ToUpper(asText(item["role"])) != "USER" {
			continue
		}
		fragments, _ := item["fragments"].([]any)
		for _, fragment := range fragments {
			fragmentMap, ok := fragment.(map[string]any)
			if !ok {
				continue
			}
			if asText(fragmentMap["type"]) != "REQUEST" {
				continue
			}
			turns := parseTranscript(asString(fragmentMap["content"]))
			if len(turns) >= 2 && len(turns) > len(bestTurns) {
				bestIndex = index
				bestTurns = turns
			}
		}
	}
	return bestIndex, bestTurns
}

func ConvertHistoryMessages(rawMessages []any) []model.ChatMessage {
	ordered := make([]map[string]any, 0, len(rawMessages))
	for _, item := range rawMessages {
		if entry, ok := item.(map[string]any); ok {
			ordered = append(ordered, entry)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		a, _ := toFloat(ordered[i]["message_id"])
		b, _ := toFloat(ordered[j]["message_id"])
		return a < b
	})

	replayIndex, replayTurns := findReplay(ordered)

	messages := make([]model.ChatMessage, 0, len(ordered))
	for index, item := range ordered {
		if replayIndex >= 0 && index < replayIndex {
			continue
		}
		createdAt := timestampToISO(item["inserted_at"])
		if index == replayIndex {
			for _, turn := range replayTurns {
				messages = append(messages, model.ChatMessage{
					Role:      turn.Role,
					Content:   turn.Body,
					CreatedAt: createdAt,
				})
			}
			continue
		}
		role := strings.ToUpper(asText(item["role"]))
		fragments, _ := item["fragments"].([]any)
		switch role {
		case "USER":
			var expanded []model.ChatMessage
			for _, fragment := range fragments {
				fragmentMap, ok := fragment.(map[string]any)
				if !ok {
					continue
				}
				if asText(fragmentMap["type"]) != "REQUEST" {
					continue
				}
				expanded = append(expanded, expandRequest(asString(fragmentMap["content"]))...)
			}
			for i := range expanded {
				expanded[i].CreatedAt = createdAt
			}
			messages = append(messages, expanded...)
		case "ASSISTANT":
			content := strings.TrimSpace(extractAssistantAnswer(fragments))
			if content == "" {
				continue
			}
			messages = append(messages, model.ChatMessage{
				Role:      "assistant",
				Content:   content,
				CreatedAt: createdAt,
			})
		}
	}
	return collapseTurns(messages)
}

func collapseTurns(messages []model.ChatMessage) []model.ChatMessage {
	kept := make([]model.ChatMessage, 0, len(messages))
	for _, message := range messages {
		content := strings.TrimSpace(message.Content)
		if content == "" {
			continue
		}
		if len(kept) > 0 && kept[len(kept)-1].Role == message.Role && message.Role == "assistant" {
			if strings.Contains(kept[len(kept)-1].Content, content) {
				continue
			}
			kept[len(kept)-1].Content = kept[len(kept)-1].Content + "\n\n" + content
			continue
		}
		if len(kept) > 0 && kept[len(kept)-1].Role == "user" && content == kept[len(kept)-1].Content {
			continue
		}
		kept = append(kept, model.ChatMessage{
			Role:      message.Role,
			Content:   content,
			CreatedAt: message.CreatedAt,
		})
	}
	for len(kept) > 0 && kept[0].Role == "assistant" {
		kept = kept[1:]
	}
	return kept
}

func lastMessageID(rawMessages []any) *int64 {
	var maxValue int64
	found := false
	for _, item := range rawMessages {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		seconds, ok := toFloat(entry["message_id"])
		if !ok {
			continue
		}
		value := int64(seconds)
		if !found || value > maxValue {
			maxValue = value
			found = true
		}
	}
	if !found {
		return nil
	}
	return &maxValue
}

func fallbackTopicDocument(title string, messages []model.ChatMessage) model.TopicDocument {
	var questions []string
	var answers []string
	for _, message := range messages {
		switch message.Role {
		case "user":
			questions = append(questions, message.Content)
		case "assistant":
			answers = append(answers, message.Content)
		}
	}
	overview := ""
	if len(answers) > 0 {
		overview = answers[0]
	} else if len(questions) > 0 {
		overview = questions[0]
	}
	discussed := make([]string, 0, 10)
	for _, question := range questions {
		if len(discussed) >= 10 {
			break
		}
		discussed = append(discussed, truncateChars(question, 200))
	}
	return model.TopicDocument{
		Title:           title,
		Overview:        truncateChars(overview, 500),
		Outline:         []model.OutlineNode{},
		KeyPoints:       []string{},
		DiscussedPoints: discussed,
		OpenQuestions:   []string{},
		NextSteps:       []string{},
		Turns:           len(answers),
		UpdatedAt:       nowISO(),
	}
}
