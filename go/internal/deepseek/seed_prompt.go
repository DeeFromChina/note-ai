package deepseek

import (
	"strings"

	"noteai/internal/model"
)

const (
	DefaultMaxHistoryChars = 6000
	DefaultMaxRecapChars   = 2500
)

func buildSeedPrompt(recap string, history []model.ChatMessage, question string, maxHistoryChars, maxRecapChars int) string {
	trimmedRecap := strings.TrimSpace(recap)
	recent := trimHistory(history, maxHistoryChars)
	trimmedQuestion := strings.TrimSpace(question)
	if trimmedRecap == "" && len(recent) == 0 {
		return trimmedQuestion
	}

	sections := []string{
		"我们此前在另一个会话里持续讨论同一个主题。网页端会话已被强制切分，" +
			"下面是此前讨论的要点与最近几轮对话，请在此基础上继续回答，不要把它当成新话题。",
	}

	if trimmedRecap != "" {
		if len([]rune(trimmedRecap)) > maxRecapChars {
			trimmedRecap = strings.TrimRight(string([]rune(trimmedRecap)[:maxRecapChars]), " ") + "\n……（摘要已截断）"
		}
		sections = append(sections, "【主题文档摘要】\n"+trimmedRecap)
	}

	if len(recent) > 0 {
		lines := make([]string, 0, len(recent))
		for _, message := range recent {
			role := "助手"
			if message.Role == "user" {
				role = "用户"
			}
			lines = append(lines, role+"："+strings.TrimSpace(message.Content))
		}
		sections = append(sections, "【最近对话】\n"+strings.Join(lines, "\n\n"))
	}

	sections = append(sections, "【当前问题】\n"+trimmedQuestion)
	return strings.Join(sections, "\n\n")
}

func trimHistory(history []model.ChatMessage, maxChars int) []model.ChatMessage {
	messages := make([]model.ChatMessage, 0, len(history))
	for _, message := range history {
		if strings.TrimSpace(message.Content) != "" {
			messages = append(messages, message)
		}
	}

	kept := make([]model.ChatMessage, 0, len(messages))
	used := 0
	for index := len(messages) - 1; index >= 0; index-- {
		cost := len([]rune(messages[index].Content))
		if len(kept) > 0 && used+cost > maxChars {
			break
		}
		kept = append(kept, messages[index])
		used += cost
	}
	for left, right := 0, len(kept)-1; left < right; left, right = left+1, right-1 {
		kept[left], kept[right] = kept[right], kept[left]
	}
	return kept
}
