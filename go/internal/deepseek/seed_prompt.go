package deepseek

import (
	"strings"

	"noteai/internal/model"
)

const (
	DefaultMaxHistoryChars = 6000
	DefaultSeedRounds      = 5
)

func buildSeedPrompt(history []model.ChatMessage, question string, maxChars int) string {
	recent := trimHistory(history, DefaultSeedRounds, maxChars)
	trimmedQuestion := strings.TrimSpace(question)
	if len(recent) == 0 {
		return trimmedQuestion
	}

	sections := []string{
		"我们此前在另一个会话里持续讨论同一个主题。网页端会话已被强制切分，" +
			"下面是最近几轮对话，请在此基础上继续回答，不要把它当成新话题。",
	}

	lines := make([]string, 0, len(recent))
	for _, message := range recent {
		role := "助手"
		if message.Role == "user" {
			role = "用户"
		}
		lines = append(lines, role+"："+strings.TrimSpace(message.Content))
	}
	sections = append(sections, "【最近对话】\n"+strings.Join(lines, "\n\n"))

	sections = append(sections, "【当前问题】\n"+trimmedQuestion)
	return strings.Join(sections, "\n\n")
}

func trimHistory(history []model.ChatMessage, maxRounds, maxChars int) []model.ChatMessage {
	messages := make([]model.ChatMessage, 0, len(history))
	for _, message := range history {
		if strings.TrimSpace(message.Content) != "" {
			messages = append(messages, message)
		}
	}
	rounds := splitRounds(messages)
	for count := maxRounds; count >= 1; count-- {
		if count > len(rounds) {
			continue
		}
		kept := rounds[len(rounds)-count:]
		if count > 1 && runeLength(kept) > maxChars {
			continue
		}
		flattened := make([]model.ChatMessage, 0, count*2)
		for _, round := range kept {
			flattened = append(flattened, round...)
		}
		return flattened
	}
	return nil
}

func splitRounds(messages []model.ChatMessage) [][]model.ChatMessage {
	rounds := make([][]model.ChatMessage, 0, len(messages))
	for _, message := range messages {
		if message.Role == "user" || len(rounds) == 0 {
			rounds = append(rounds, []model.ChatMessage{message})
			continue
		}
		last := len(rounds) - 1
		rounds[last] = append(rounds[last], message)
	}
	return rounds
}

func runeLength(rounds [][]model.ChatMessage) int {
	total := 0
	for _, round := range rounds {
		for _, message := range round {
			total += len([]rune(message.Content))
		}
	}
	return total
}