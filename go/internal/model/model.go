package model

import (
	"strings"
	"time"
)

const isoLayoutMicro = "2006-01-02T15:04:05.000000-07:00"
const isoLayoutPlain = "2006-01-02T15:04:05-07:00"

func UTCNowISO() string {
	now := time.Now().UTC()
	if now.Nanosecond()/1000 == 0 {
		return now.Format(isoLayoutPlain)
	}
	return now.Format(isoLayoutMicro)
}

type ChatMessage struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

type OutlineNode struct {
	Title    string        `json:"title"`
	Summary  string        `json:"summary"`
	Status   string        `json:"status"`
	Children []OutlineNode `json:"children"`
}

type TopicDocument struct {
	Title           string        `json:"title"`
	Overview        string        `json:"overview"`
	Outline         []OutlineNode `json:"outline"`
	KeyPoints       []string      `json:"key_points"`
	DiscussedPoints []string      `json:"discussed_points"`
	OpenQuestions   []string      `json:"open_questions"`
	NextSteps       []string      `json:"next_steps"`
	UpdatedAt       string        `json:"updated_at"`
	Turns           int           `json:"turns"`
}

type SessionRecord struct {
	SessionID string        `json:"session_id"`
	Title     string        `json:"title"`
	User      string        `json:"user"`
	Messages  []ChatMessage `json:"messages"`
	Pinned    *bool         `json:"pinned,omitempty"`
	UpdatedAt string        `json:"updated_at,omitempty"`
}

func NewChatMessage(role, content string) ChatMessage {
	return ChatMessage{Role: role, Content: content, CreatedAt: UTCNowISO()}
}

func ToStringList(value []string) []string {
	out := make([]string, 0, len(value))
	for _, item := range value {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
