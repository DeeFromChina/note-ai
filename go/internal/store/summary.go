package store

import (
	"strings"

	"noteai/internal/model"
)

const summaryPreviewRunes = 80

// BuildSessionSummaries 汇总某个 owner 的会话摘要，供宿主列表接口与插件网关共用，
// 保证两条路径返回完全一致的排序与字段取值。
func BuildSessionSummaries(sessions *SessionStore, topics *TopicStore, owner string) []model.SessionSummary {
	metas := sessions.ListMetas(owner)
	summaries := make([]model.SessionSummary, 0, len(metas))

	for _, meta := range metas {
		var topicDoc *model.TopicDocument
		if topics != nil {
			topicDoc, _ = topics.Load(owner, meta.SessionID)
		}

		title := strings.TrimSpace(meta.Title)
		if title == "" {
			if topicDoc != nil {
				title = strings.TrimSpace(topicDoc.Title)
			}
		}
		if title == "" {
			title = sessions.FirstQuestionTitle(meta.SessionID)
		}
		if title == "" {
			title = meta.SessionID
		}

		updatedAt := LatestLocalActivity(meta.UpdatedAt, meta.LastMessageAt)
		if updatedAt == "" && topicDoc != nil {
			updatedAt = topicDoc.UpdatedAt
		}

		turns := meta.AssistantTurns
		if topicDoc != nil {
			turns = topicDoc.Turns
		}

		summaries = append(summaries, model.SessionSummary{
			SessionID: meta.SessionID,
			Title:     title,
			UpdatedAt: updatedAt,
			Turns:     turns,
			Preview:   truncateRunes(meta.LastPreview, summaryPreviewRunes),
			Pinned:    meta.Pinned,
		})
	}

	sortSummaries(summaries)
	return summaries
}

func sortSummaries(items []model.SessionSummary) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && lessSummary(items[j], items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func lessSummary(a, b model.SessionSummary) bool {
	if a.Pinned != b.Pinned {
		return a.Pinned
	}
	aKey := SortKey(a.UpdatedAt)
	bKey := SortKey(b.UpdatedAt)
	if !aKey.Equal(bKey) {
		return aKey.After(bKey)
	}
	return strings.Compare(a.SessionID, b.SessionID) < 0
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	count := 0
	for index := range value {
		if count == limit {
			return value[:index]
		}
		count++
	}
	return value
}