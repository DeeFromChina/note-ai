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
	Role        string       `json:"role"`
	Content     string       `json:"content"`
	CreatedAt   string       `json:"created_at"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// Attachment 是消息附件的元数据；文件本体由 DeepSeek 侧持有，本地仅存引用。
type Attachment struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	IsImage bool   `json:"is_image"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
}

type OutlineNode struct {
	Title    string        `json:"title"`
	Summary  string        `json:"summary"`
	Status   string        `json:"status"`
	Children []OutlineNode `json:"children"`
	Source   string        `json:"source,omitempty"`
	Hits     int           `json:"hits,omitempty"`
	Misses   int           `json:"misses,omitempty"`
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
	DigestedSeq     int64         `json:"digested_seq"`
}

type SessionRecord struct {
	SessionID string        `json:"session_id"`
	Title     string        `json:"title"`
	User      string        `json:"user"`
	Messages  []ChatMessage `json:"messages"`
	Pinned    *bool         `json:"pinned,omitempty"`
	UpdatedAt string        `json:"updated_at,omitempty"`
}

// SessionSummary 是宿主与插件共享的会话摘要视图。
type SessionSummary struct {
	SessionID string `json:"session_id"`
	Title     string `json:"title"`
	UpdatedAt string `json:"updated_at"`
	Turns     int    `json:"turns"`
	Preview   string `json:"preview"`
	Pinned    bool   `json:"pinned"`
}

// CompletionRequest 是插件经由宿主网关发起 LLM 调用的请求体。
type CompletionRequest struct {
	Messages    []LLMMessage `json:"messages"`
	Temperature float64      `json:"temperature"`
	MaxTokens   int          `json:"max_tokens"`
}

type LLMMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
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