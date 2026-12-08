package topic

import (
	"fmt"
	"strings"

	"noteai/internal/llm"
	"noteai/internal/model"
	"noteai/internal/store"
)

const (
	digestChunkChars   = 6000
	digestChunkOverlap = 400
	digestMessageCost  = 12
	digestListLimit    = 12
	digestWindowFloor  = 400
	digestMaxTokens    = 4096
)

const DigestReadBatch = 500

type DigestMessage struct {
	Seq     int64
	Role    string
	Content string
}

type digestChunk struct {
	Messages []DigestMessage
	Cursor   int64
}

func (c digestChunk) lastSeq() int64 {
	return c.Cursor
}

func splitDigestChunks(messages []DigestMessage, budget int) []digestChunk {
	if len(messages) == 0 {
		return nil
	}
	if budget <= 0 {
		budget = digestChunkChars
	}

	chunks := make([]digestChunk, 0, 4)
	current := digestChunk{}
	size := 0
	flush := func() {
		if len(current.Messages) == 0 {
			return
		}
		current.Cursor = current.Messages[len(current.Messages)-1].Seq
		chunks = append(chunks, current)
		current = digestChunk{}
		size = 0
	}

	for _, message := range messages {
		cost := messageCost(message)
		if cost > budget {
			flush()
			pieces := splitLongMessage(message, budget)
			for index, piece := range pieces {
				cursor := int64(0)
				if index == len(pieces)-1 {
					cursor = message.Seq
				}
				chunks = append(chunks, digestChunk{Messages: []DigestMessage{piece}, Cursor: cursor})
			}
			continue
		}
		if size+cost > budget && len(current.Messages) > 0 {
			flush()
		}
		current.Messages = append(current.Messages, message)
		size += cost
	}
	flush()
	return chunks
}

func messageCost(message DigestMessage) int {
	return len([]rune(message.Content)) + len([]rune(message.Role)) + digestMessageCost
}

func splitLongMessage(message DigestMessage, budget int) []DigestMessage {
	runes := []rune(message.Content)
	window := budget - digestMessageCost
	if window < digestWindowFloor {
		window = digestWindowFloor
	}
	step := window - digestChunkOverlap
	if step <= 0 {
		step = window
	}
	pieces := make([]DigestMessage, 0, 2)
	for start := 0; start < len(runes); start += step {
		end := start + window
		if end > len(runes) {
			end = len(runes)
		}
		pieces = append(pieces, DigestMessage{Seq: message.Seq, Role: message.Role, Content: string(runes[start:end])})
		if end == len(runes) {
			break
		}
	}
	if len(pieces) == 0 {
		pieces = append(pieces, message)
	}
	return pieces
}

func renderChunkTranscript(chunk digestChunk) string {
	if len(chunk.Messages) == 0 {
		return "暂无新增对话"
	}
	lines := make([]string, 0, len(chunk.Messages))
	for index, message := range chunk.Messages {
		role := "助手"
		if message.Role == "user" {
			role = "用户"
		}
		lines = append(lines, fmt.Sprintf("%d. %s: %s", index+1, role, strings.TrimSpace(message.Content)))
	}
	return strings.Join(lines, "\n")
}

func (u *Updater) DigestIncremental(messages []DigestMessage, existing *model.TopicDocument, turns int, onProgress func(model.TopicDocument)) (model.TopicDocument, error) {
	document := model.TopicDocument{
		Outline:         []model.OutlineNode{},
		KeyPoints:       []string{},
		DiscussedPoints: []string{},
		OpenQuestions:   []string{},
		NextSteps:       []string{},
	}
	if existing != nil {
		document = *existing
		if document.Outline == nil {
			document.Outline = []model.OutlineNode{}
		}
	}
	if turns > document.Turns {
		document.Turns = turns
	}

	pending := make([]DigestMessage, 0, len(messages))
	for _, message := range messages {
		if message.Seq > 0 && message.Seq <= document.DigestedSeq {
			continue
		}
		pending = append(pending, message)
	}
	return u.DigestChunks(pending, document, document.Turns, onProgress)
}

func (u *Updater) DigestChunks(messages []DigestMessage, existing model.TopicDocument, turns int, onProgress func(model.TopicDocument)) (model.TopicDocument, error) {
	document := existing
	if document.Outline == nil {
		document.Outline = []model.OutlineNode{}
	}
	if turns <= 0 {
		turns = document.Turns
	}

	chunks := splitDigestChunks(messages, digestChunkChars)
	for _, chunk := range chunks {
		transcript := renderChunkTranscript(chunk)
		existingMarkdown := "暂无主题文档。"
		if documentHasContent(document) {
			existingMarkdown = store.RenderTopicMarkdown(document)
		}
		suggested := u.engine.BuildSuggestions(transcript)
		suggestedJSON := marshalIndent(suggested)

		response, err := u.complete([]llm.Message{
			{Role: "system", Content: "你擅长把持续对话增量地合并进结构化主题文档，并且只输出 JSON。"},
			{Role: "user", Content: buildDigestPrompt(existingMarkdown, suggestedJSON, transcript)},
		}, 0.2, u.effectiveDigestMaxTokens())
		if err != nil {
			return document, err
		}
		payload, err := parseJSONObject(response)
		if err != nil {
			return document, err
		}

		document = u.mergeDigestDocument(document, topicDocumentFromMap(payload), suggested, transcript)
		document.Turns = turns
		document.UpdatedAt = model.UTCNowISO()
		if seq := chunk.lastSeq(); seq > document.DigestedSeq {
			document.DigestedSeq = seq
		}
		if onProgress != nil {
			onProgress(document)
		}
	}
	return document, nil
}

func (u *Updater) mergeDigestDocument(base model.TopicDocument, incoming model.TopicDocument, suggested []model.OutlineNode, chunkText string) model.TopicDocument {
	merged := base
	if title := strings.TrimSpace(incoming.Title); title != "" {
		merged.Title = title
	}
	merged.Overview = pickSummary(base.Overview, incoming.Overview)

	outline := markSource(cloneNodes(incoming.Outline), sourceLLM)
	outline = mergeOutlineNodes(outline, base.Outline)
	outline = mergeOutlineNodes(outline, markSource(cloneNodes(suggested), sourceSeed))
	inheritState(outline, base.Outline)
	outline = u.engine.EnrichOutline(outline, chunkText)
	outline = u.engine.PruneOutline(outline, chunkText)
	merged.Outline = trimOutlineDepth(outline, 1)

	merged.KeyPoints = mergeList(base.KeyPoints, incoming.KeyPoints, digestListLimit)
	merged.DiscussedPoints = mergeList(base.DiscussedPoints, incoming.DiscussedPoints, digestListLimit)
	merged.OpenQuestions = mergeList(base.OpenQuestions, incoming.OpenQuestions, digestListLimit)
	merged.NextSteps = mergeList(base.NextSteps, incoming.NextSteps, digestListLimit)
	return merged
}

func mergeList(base, incoming []string, limit int) []string {
	seen := make(map[string]bool, len(base)+len(incoming))
	merged := make([]string, 0, len(base)+len(incoming))
	appendItem := func(item string) {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			return
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			return
		}
		if limit > 0 && len(merged) >= limit {
			return
		}
		seen[key] = true
		merged = append(merged, trimmed)
	}
	for _, item := range base {
		appendItem(item)
	}
	for _, item := range incoming {
		appendItem(item)
	}
	return merged
}

func trimOutlineDepth(nodes []model.OutlineNode, depth int) []model.OutlineNode {
	if depth > maxOutlineDepth {
		return []model.OutlineNode{}
	}
	kept := make([]model.OutlineNode, 0, len(nodes))
	for _, node := range nodes {
		trimmed := node
		trimmed.Children = trimOutlineDepth(node.Children, depth+1)
		kept = append(kept, trimmed)
	}
	if depth == 1 && len(kept) > maxTopLevelNodes {
		kept = kept[:maxTopLevelNodes]
	}
	if depth > 1 && len(kept) > maxChildNodes {
		kept = kept[:maxChildNodes]
	}
	return kept
}

func documentHasContent(document model.TopicDocument) bool {
	if strings.TrimSpace(document.Title) != "" || strings.TrimSpace(document.Overview) != "" {
		return true
	}
	return len(document.Outline) > 0
}

func DocumentHasContent(document model.TopicDocument) bool {
	return documentHasContent(document)
}
