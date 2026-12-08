package article

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"noteai/internal/llm"
	"noteai/internal/model"
	"noteai/internal/store"
)

var (
	ErrEmptySession     = errors.New("session_id cannot be empty")
	ErrEmptyInstruction = errors.New("instruction cannot be empty")
	ErrInvalidScope     = errors.New("invalid scope")
)

const rewriteMaxTokens = 1600

type Service struct {
	llmClient    llm.Client
	sessionStore *store.SessionStore
	topicStore   *store.TopicStore
	articleStore *store.ArticleStore
	maxTokens    int
}

func NewService(llmClient llm.Client, sessionStore *store.SessionStore, topicStore *store.TopicStore, articleStore *store.ArticleStore) *Service {
	return &Service{
		llmClient:    llmClient,
		sessionStore: sessionStore,
		topicStore:   topicStore,
		articleStore: articleStore,
	}
}

type summaryItem struct {
	Title  string
	Detail string
	Status string
}

func mapStatus(status string) string {
	switch status {
	case "已讨论":
		return "in"
	case "建议补充":
		return "new"
	default:
		return "gap"
	}
}

func flattenOutline(nodes []model.OutlineNode) []summaryItem {
	const limit = 12
	out := make([]summaryItem, 0, limit)
	seen := map[string]bool{}
	push := func(node model.OutlineNode) {
		if len(out) >= limit {
			return
		}
		title := strings.TrimSpace(node.Title)
		if title == "" {
			title = "未命名"
		}
		if seen[title] {
			return
		}
		seen[title] = true
		out = append(out, summaryItem{Title: title, Detail: node.Summary, Status: mapStatus(node.Status)})
	}
	for _, node := range nodes {
		push(node)
	}
	if len(out) < limit {
		var walk func(list []model.OutlineNode)
		walk = func(list []model.OutlineNode) {
			for _, node := range list {
				if len(out) >= limit {
					return
				}
				push(node)
				if len(node.Children) > 0 {
					walk(node.Children)
				}
			}
		}
		walk(nodes)
	}
	return out
}

func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		trimmed = strings.TrimLeft(trimmed, "#>*`- ")
		return strings.TrimSpace(trimmed)
	}
	return ""
}

func demandTitle(text string) string {
	if idx := strings.Index(text, "用户需求"); idx >= 0 {
		rest := strings.TrimLeft(text[idx+len("用户需求"):], "：: ")
		if line := firstLine(rest); line != "" {
			return truncateRunes(line, 28)
		}
	}
	return truncateRunes(firstLine(text), 28)
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func newArticleID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("art-%d", len(buf))
	}
	return "art-" + hex.EncodeToString(buf[:])
}

func fallbackSummary(doc *model.TopicDocument, messages []model.ChatMessage) []summaryItem {
	if len(doc.DiscussedPoints) > 0 {
		out := make([]summaryItem, 0, len(doc.DiscussedPoints))
		for index, text := range doc.DiscussedPoints {
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			title := demandTitle(text)
			if title == "" {
				title = fmt.Sprintf("讨论要点 %d", index+1)
			}
			out = append(out, summaryItem{Title: title, Detail: text, Status: "in"})
			if len(out) >= 10 {
				break
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if len(doc.KeyPoints) > 0 {
		out := make([]summaryItem, 0, len(doc.KeyPoints))
		for index, text := range doc.KeyPoints {
			title := truncateRunes(strings.TrimSpace(text), 28)
			if title == "" {
				title = fmt.Sprintf("要点 %d", index+1)
			}
			out = append(out, summaryItem{Title: title, Status: "in"})
			if len(out) >= 10 {
				break
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	out := make([]summaryItem, 0, 6)
	for index, message := range messages {
		if message.Role != "assistant" {
			continue
		}
		title := truncateRunes(firstLine(message.Content), 28)
		if title == "" {
			title = fmt.Sprintf("回答 %d", index+1)
		}
		out = append(out, summaryItem{Title: title, Detail: message.Content, Status: "in"})
		if len(out) >= 6 {
			break
		}
	}
	return out
}

func summaryOf(doc *model.TopicDocument, messages []model.ChatMessage) []summaryItem {
	if items := flattenOutline(doc.Outline); len(items) > 0 {
		return items
	}
	return fallbackSummary(doc, messages)
}

func buildSegments(items []summaryItem) []model.ArticleSegment {
	segments := make([]model.ArticleSegment, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.Detail) == "" {
			segments = append(segments, model.ArticleSegment{
				Origin:  "gap",
				MD:      "",
				Intent:  fmt.Sprintf("「%s」这一条在归纳里还是空的，正文里缺这一段。", item.Title),
				Comment: "这一段目前没有内容，文章读到这里会断掉。",
				Advice:  "在下方对话里让 AI 补写，或自己写这一段。",
			})
			continue
		}
		brief := len([]rune(item.Detail)) < 40
		intent := fmt.Sprintf("「%s」：会话里已经讨论过，这一段把它收拢成可读的正文。", item.Title)
		if item.Status != "in" {
			intent = fmt.Sprintf("「%s」：会话里只提到了方向，这一段需要展开。", item.Title)
		}
		comment := "这一段信息完整、结构清楚，是当前文档里比较扎实的一节。"
		advice := "可以再补一句你自己的判断，避免整篇都是归纳腔。"
		if brief {
			comment = "这一段偏短，信息量不够，读者会在这里失去线索。"
			advice = "补一个具体事实或例子，让这一节能独立站住。"
		}
		segments = append(segments, model.ArticleSegment{
			Origin:  "ai",
			MD:      item.Detail,
			Intent:  intent,
			Comment: comment,
			Advice:  advice,
		})
	}
	return segments
}

func (s *Service) loadContext(owner, sessionID string) (*model.TopicDocument, []model.ChatMessage, string, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, nil, "", ErrEmptySession
	}
	doc, err := s.topicStore.Load(owner, sessionID)
	if err != nil {
		return nil, nil, "", err
	}
	if doc == nil {
		doc = &model.TopicDocument{Title: s.sessionStore.GetTitle(sessionID)}
	}
	messages := s.sessionStore.LoadTail(sessionID, 40)
	title := strings.TrimSpace(doc.Title)
	if title == "" {
		title = strings.TrimSpace(s.sessionStore.GetTitle(sessionID))
	}
	if title == "" {
		title = "未命名主题"
	}
	return doc, messages, title, nil
}

func stripChannelPrefix(title string) string {
	for _, prefix := range []string{"小红书：", "小红书:", "知乎：", "知乎:"} {
		title = strings.TrimPrefix(title, prefix)
	}
	return strings.TrimSpace(title)
}

func (s *Service) Generate(owner, sessionID string) (*model.Article, error) {
	doc, messages, title, err := s.loadContext(owner, sessionID)
	if err != nil {
		return nil, err
	}
	segments := buildSegments(summaryOf(doc, messages))
	sessionTitle := s.sessionStore.GetTitle(sessionID)
	if strings.TrimSpace(sessionTitle) == "" {
		sessionTitle = title
	}
	article := model.Article{
		ID:              newArticleID(),
		Title:           stripChannelPrefix(title),
		SourceSessionID: sessionID,
		SourceLabel:     fmt.Sprintf("来自会话「%s」", sessionTitle),
		Status:          "draft",
		Written:         len(segments),
		Segments:        segments,
		SubChat:         []model.ArticleSubMessage{{Role: "ai", Text: fmt.Sprintf("这是「%s」的改稿对话，只影响这一篇。", stripChannelPrefix(title))}},
		UpdatedAt:       model.UTCNowISO(),
	}
	return s.articleStore.Save(owner, article)
}

func (s *Service) Split(owner, sessionID, baseTitle string) (*model.Article, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, ErrEmptySession
	}
	sessionTitle := s.sessionStore.GetTitle(sessionID)
	if strings.TrimSpace(sessionTitle) == "" {
		sessionTitle = strings.TrimSpace(baseTitle)
	}
	if strings.TrimSpace(sessionTitle) == "" {
		sessionTitle = "未命名会话"
	}
	if strings.TrimSpace(baseTitle) == "" {
		baseTitle = sessionTitle
	}
	article := model.Article{
		ID:              newArticleID(),
		Title:           stripChannelPrefix(baseTitle) + " · 另起一篇",
		SourceSessionID: sessionID,
		SourceLabel:     fmt.Sprintf("来自会话「%s」", sessionTitle),
		Status:          "draft",
		Written:         0,
		Segments: []model.ArticleSegment{{
			Origin:  "gap",
			MD:      "",
			Intent:  "先定这一篇要写什么，再从归纳里挑对应的几条。",
			Comment: "新拆出来的一篇，还没有正文。",
			Advice:  "在下方对话里说清主题，或点段落里的「自己写这一段」起头。",
		}},
		SubChat:   []model.ArticleSubMessage{{Role: "ai", Text: "这是新拆出来的一篇，改稿对话也只作用于它。"}},
		UpdatedAt: model.UTCNowISO(),
	}
	return s.articleStore.Save(owner, article)
}

func (s *Service) Regenerate(owner, articleID string) (*model.Article, error) {
	article, err := s.articleStore.Load(owner, articleID)
	if err != nil {
		return nil, err
	}
	if article == nil {
		return nil, fmt.Errorf("article '%s' not found", articleID)
	}
	doc, messages, _, err := s.loadContext(owner, article.SourceSessionID)
	if err != nil {
		return nil, err
	}
	article.Segments = buildSegments(summaryOf(doc, messages))
	article.Written = len(article.Segments)
	article.UpdatedAt = model.UTCNowISO()
	return s.articleStore.Save(owner, *article)
}

func (s *Service) UpdateSegment(owner, articleID string, index int, md string) (*model.Article, error) {
	article, err := s.articleStore.Load(owner, articleID)
	if err != nil {
		return nil, err
	}
	if article == nil {
		return nil, fmt.Errorf("article '%s' not found", articleID)
	}
	if index < 0 || index >= len(article.Segments) {
		return nil, fmt.Errorf("segment index out of range")
	}
	next := strings.TrimSpace(md)
	article.Segments[index].MD = next
	if next == "" {
		article.Segments[index].Origin = "gap"
	} else if article.Segments[index].Origin != "user" {
		article.Segments[index].Origin = "user"
	}
	article.UpdatedAt = model.UTCNowISO()
	return s.articleStore.Save(owner, *article)
}

func (s *Service) UpdatePlan(owner, articleID string, plan *model.ArticlePlan, status string) (*model.Article, error) {
	article, err := s.articleStore.Load(owner, articleID)
	if err != nil {
		return nil, err
	}
	if article == nil {
		return nil, fmt.Errorf("article '%s' not found", articleID)
	}
	article.Plan = plan
	if status != "" {
		article.Status = status
	}
	article.UpdatedAt = model.UTCNowISO()
	return s.articleStore.Save(owner, *article)
}

func (s *Service) Delete(owner, articleID string) error {
	return s.articleStore.Delete(owner, articleID)
}

func (s *Service) List(owner string) ([]model.Article, error) {
	return s.articleStore.List(owner)
}

func (s *Service) Get(owner, articleID string) (*model.Article, error) {
	return s.articleStore.Load(owner, articleID)
}

func articleMarkdown(article *model.Article) string {
	parts := []string{"# " + article.Title}
	for _, segment := range article.Segments {
		if strings.TrimSpace(segment.MD) == "" {
			continue
		}
		parts = append(parts, segment.MD)
	}
	return strings.Join(parts, "\n\n") + "\n"
}

func (s *Service) Markdown(owner, articleID string) (string, error) {
	article, err := s.articleStore.Load(owner, articleID)
	if err != nil {
		return "", err
	}
	if article == nil {
		return "", fmt.Errorf("article '%s' not found", articleID)
	}
	return articleMarkdown(article), nil
}

func (s *Service) Revise(owner, articleID string, scope string, index int, instruction string) (*model.Article, error) {
	instruction = strings.TrimSpace(instruction)
	if instruction == "" {
		return nil, ErrEmptyInstruction
	}
	article, err := s.articleStore.Load(owner, articleID)
	if err != nil {
		return nil, err
	}
	if article == nil {
		return nil, fmt.Errorf("article '%s' not found", articleID)
	}

	if scope != "all" && scope != "segment" {
		return nil, ErrInvalidScope
	}
	if scope == "segment" && (index < 0 || index >= len(article.Segments)) {
		return nil, fmt.Errorf("segment index out of range")
	}

	targets := make([]int, 0, len(article.Segments))
	if scope == "all" {
		for i, segment := range article.Segments {
			if strings.TrimSpace(segment.MD) == "" || i == index {
				targets = append(targets, i)
			}
		}
		if len(targets) == 0 {
			for i := range article.Segments {
				targets = append(targets, i)
			}
		}
	} else {
		targets = append(targets, index)
	}

	label := "全文"
	if scope == "segment" {
		label = fmt.Sprintf("第 %d 段", index+1)
	}
	article.SubChat = append(article.SubChat, model.ArticleSubMessage{
		Role: "user",
		Text: fmt.Sprintf("（%s）%s", label, instruction),
	})

	for _, i := range targets {
		segment := &article.Segments[i]
		next, err := s.rewriteSegment(article, segment, instruction)
		if err != nil {
			return nil, err
		}
		segment.MD = next
		if segment.Origin == "gap" || segment.Origin == "user" {
			segment.Origin = "ai"
		}
	}

	reply := fmt.Sprintf("只改了%s，其他段落和原会话都没动。", label)
	if scope == "all" {
		reply = "按全文改了一版，其余段落保持原样。你可以逐段看批注再决定要不要留。"
	}
	article.SubChat = append(article.SubChat, model.ArticleSubMessage{Role: "ai", Text: reply})
	article.UpdatedAt = model.UTCNowISO()
	return s.articleStore.Save(owner, *article)
}

func (s *Service) rewriteSegment(article *model.Article, segment *model.ArticleSegment, instruction string) (string, error) {
	if s.llmClient == nil {
		return segment.MD, nil
	}
	system := strings.TrimSpace(`
你是一位中文写作编辑。请按用户要求改写给定段落，只输出改写后的正文 Markdown，不要解释。
`)
	prompt := fmt.Sprintf("文章标题：%s\n段落立意：%s\n现有正文：\n%s\n\n改写要求：%s",
		article.Title, segment.Intent, segment.MD, instruction)
	reply, err := s.complete([]llm.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: prompt},
	}, 0.5, s.effectiveMaxTokens(rewriteMaxTokens))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(reply), nil
}

func (s *Service) SetMaxTokens(maxTokens int) {
	s.maxTokens = maxTokens
}

func (s *Service) effectiveMaxTokens(fallback int) int {
	if s.maxTokens > 0 {
		return s.maxTokens
	}
	return fallback
}

func (s *Service) complete(messages []llm.Message, temperature float64, maxTokens int) (string, error) {
	if client, ok := s.llmClient.(llm.OptionedClient); ok {
		return client.CreateChatCompletionWithOptions(messages, llm.Options{Temperature: temperature, MaxTokens: maxTokens})
	}
	return s.llmClient.CreateChatCompletion(messages, temperature)
}
