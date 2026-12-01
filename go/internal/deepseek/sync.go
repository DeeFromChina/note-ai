package deepseek

import (
	"errors"
	"sort"
	"strings"

	"noteai/internal/model"
	"noteai/internal/store"
)

var (
	ErrEmptySession  = errors.New("该会话没有可导入的有效问答内容")
	ErrNoCredentials = &WebError{Message: "尚未配置 DeepSeek 凭证，请先在网页端登录并保存 Cookie"}
)

type ImportedSession struct {
	SessionID     string `json:"session_id"`
	ChatSessionID string `json:"chat_session_id"`
	Title         string `json:"title"`
	MessageCount  int    `json:"message_count"`
	Status        string `json:"status"`
	Error         string `json:"error"`
}

type SyncResult struct {
	TotalWebSessions int               `json:"total_web_sessions"`
	ImportedCount    int               `json:"imported_count"`
	MergedCount      int               `json:"merged_count"`
	SkippedCount     int               `json:"skipped_count"`
	FailedCount      int               `json:"failed_count"`
	Imported         []ImportedSession `json:"imported"`
	Merged           []ImportedSession `json:"merged"`
	Skipped          []ImportedSession `json:"skipped"`
	Failed           []ImportedSession `json:"failed"`
}

func NewSyncResult() *SyncResult {
	return &SyncResult{
		Imported: []ImportedSession{},
		Merged:   []ImportedSession{},
		Skipped:  []ImportedSession{},
		Failed:   []ImportedSession{},
	}
}

func (r *SyncResult) appendImported(item ImportedSession) {
	r.Imported = append(r.Imported, item)
	r.ImportedCount = len(r.Imported)
}

func (r *SyncResult) appendMerged(item ImportedSession) {
	r.Merged = append(r.Merged, item)
	r.MergedCount = len(r.Merged)
}

func (r *SyncResult) appendSkipped(item ImportedSession) {
	r.Skipped = append(r.Skipped, item)
	r.SkippedCount = len(r.Skipped)
}

func (r *SyncResult) appendFailed(item ImportedSession) {
	r.Failed = append(r.Failed, item)
	r.FailedCount = len(r.Failed)
}

type Importer struct {
	client       *Client
	linkStore    *LinkStore
	sessionStore *store.SessionStore
	topicStore   *store.TopicStore
	topicUpdater TopicUpdater
	pageSize     int
}

type TopicUpdater interface {
	Update(messages []model.ChatMessage, latestQuestion, latestAnswer string, existing *model.TopicDocument) (*model.TopicDocument, error)
}

func NewImporter(client *Client, linkStore *LinkStore, sessionStore *store.SessionStore, topicStore *store.TopicStore, topicUpdater TopicUpdater) *Importer {
	return &Importer{
		client:       client,
		linkStore:    linkStore,
		sessionStore: sessionStore,
		topicStore:   topicStore,
		topicUpdater: topicUpdater,
		pageSize:     pageSize,
	}
}

func (i *Importer) Sync(owner *string, generateTopics, force bool) (*SyncResult, error) {
	sessions, err := i.client.FetchSessions(i.pageSize)
	if err != nil {
		return nil, err
	}
	result := NewSyncResult()
	result.TotalWebSessions = len(sessions)

	for _, session := range sessions {
		chatSessionID := asText(session["id"])
		if chatSessionID == "" {
			continue
		}
		localID := ImportedSessionID(chatSessionID)
		title := asText(session["title"])
		if title == "" {
			title = chatSessionID
		}
		updatedAt := optionalTimestampToISO(session["updated_at"])

		relatedLinks := i.linkStore.LinksForChat(chatSessionID)
		usableLinks := make([]SessionLink, 0, len(relatedLinks))
		for _, link := range relatedLinks {
			if i.sessionStore.MessageCount(link.LocalSessionID) > 0 {
				usableLinks = append(usableLinks, link)
			} else {
				_ = i.linkStore.Delete(link.LocalSessionID)
			}
		}

		incompatible := false
		for _, link := range usableLinks {
			if !i.ownerCompatible(link.LocalSessionID, owner) {
				incompatible = true
				break
			}
		}
		if incompatible {
			result.appendSkipped(ImportedSession{
				SessionID:     localID,
				ChatSessionID: chatSessionID,
				Title:         title,
				MessageCount:  i.sessionStore.MessageCount(localID),
				Status:        "skipped",
			})
			continue
		}

		if !force && len(usableLinks) > 0 {
			if len(usableLinks) > 1 {
				survivorID, merged := i.consolidate(chatSessionID, usableLinks, title, owner, updatedAt)
				if merged {
					result.appendMerged(ImportedSession{
						SessionID:     survivorID,
						ChatSessionID: chatSessionID,
						Title:         i.titleOr(survivorID, title),
						MessageCount:  i.sessionStore.MessageCount(survivorID),
						Status:        "merged",
					})
					continue
				}
				usableLinks = nil
			} else {
				only := usableLinks[0]
				result.appendSkipped(ImportedSession{
					SessionID:     only.LocalSessionID,
					ChatSessionID: chatSessionID,
					Title:         i.titleOr(only.LocalSessionID, title),
					MessageCount:  i.sessionStore.MessageCount(only.LocalSessionID),
					Status:        "skipped",
				})
				continue
			}
		}

		if !force && i.alreadyImported(localID, owner) {
			result.appendSkipped(ImportedSession{
				SessionID:     localID,
				ChatSessionID: chatSessionID,
				Title:         title,
				MessageCount:  i.sessionStore.MessageCount(localID),
				Status:        "skipped",
			})
			continue
		}

		err := i.importOne(chatSessionID, localID, title, owner, generateTopics, updatedAt)
		if err != nil {
			if errors.Is(err, ErrEmptySession) {
				result.appendSkipped(ImportedSession{
					SessionID:     localID,
					ChatSessionID: chatSessionID,
					Title:         title,
					MessageCount:  0,
					Status:        "skipped",
					Error:         err.Error(),
				})
				continue
			}
			result.appendFailed(ImportedSession{
				SessionID:     localID,
				ChatSessionID: chatSessionID,
				Title:         title,
				MessageCount:  0,
				Status:        "failed",
				Error:         err.Error(),
			})
			continue
		}
		result.appendImported(ImportedSession{
			SessionID:     localID,
			ChatSessionID: chatSessionID,
			Title:         title,
			MessageCount:  i.sessionStore.MessageCount(localID),
			Status:        "imported",
		})
	}
	return result, nil
}

func (i *Importer) titleOr(sessionID, fallback string) string {
	if title := i.sessionStore.GetTitle(sessionID); title != "" {
		return title
	}
	return fallback
}

func (i *Importer) alreadyImported(localID string, owner *string) bool {
	if _, ok := i.linkStore.Get(localID); !ok {
		return false
	}
	record := i.sessionStore.LoadRecord(localID)
	recordOwner := strings.TrimSpace(record.User)
	if owner != nil && recordOwner != "" && recordOwner != *owner {
		return true
	}
	return len(record.Messages) > 0
}

func (i *Importer) ownerCompatible(localSessionID string, owner *string) bool {
	if owner == nil {
		return true
	}
	recordOwner := i.sessionStore.GetOwner(localSessionID)
	return recordOwner == "" || recordOwner == *owner
}

func (i *Importer) consolidate(chatSessionID string, links []SessionLink, title string, owner *string, updatedAt *string) (string, bool) {
	survivorID := ImportedSessionID(chatSessionID)

	sorted := make([]SessionLink, len(links))
	copy(sorted, links)
	sort.SliceStable(sorted, func(a, b int) bool {
		left, right := sorted[a], sorted[b]
		leftCount := i.sessionStore.MessageCount(left.LocalSessionID)
		rightCount := i.sessionStore.MessageCount(right.LocalSessionID)
		if leftCount != rightCount {
			return leftCount > rightCount
		}
		leftTopic := i.hasTopic(owner, left.LocalSessionID)
		rightTopic := i.hasTopic(owner, right.LocalSessionID)
		if leftTopic != rightTopic {
			return leftTopic
		}
		return false
	})

	messages := i.sessionStore.Load(survivorID)
	survivorRecord := i.sessionStore.LoadRecord(survivorID)
	titleCandidate := strings.TrimSpace(survivorRecord.Title)
	pinned := survivorRecord.Pinned != nil && *survivorRecord.Pinned
	topic, _ := i.topicStore.Load(ownerValue(owner), survivorID)

	var parentMessageID *int64
	generation := 1
	createdAt := ""
	for _, link := range sorted {
		if link.LocalSessionID == survivorID {
			parentMessageID = link.ParentMessageID
			generation = link.Generation
			createdAt = link.CreatedAt
			break
		}
	}
	if generation == 0 {
		generation = 1
	}

	for _, link := range sorted {
		if link.LocalSessionID == survivorID {
			continue
		}
		candidateMessages := i.sessionStore.Load(link.LocalSessionID)
		if len(candidateMessages) > len(messages) {
			messages = candidateMessages
		}
		record := i.sessionStore.LoadRecord(link.LocalSessionID)
		candidateTitle := strings.TrimSpace(record.Title)
		if candidateTitle != "" && (titleCandidate == "" || titleCandidate == chatSessionID) {
			titleCandidate = candidateTitle
		}
		pinned = pinned || (record.Pinned != nil && *record.Pinned)
		if topic == nil {
			topic, _ = i.topicStore.Load(ownerValue(owner), link.LocalSessionID)
		}
		if parentMessageID == nil {
			parentMessageID = link.ParentMessageID
		}
		if createdAt == "" {
			createdAt = link.CreatedAt
		}
	}

	if len(messages) == 0 {
		return survivorID, false
	}

	survivorTitle := titleCandidate
	if survivorTitle == "" {
		survivorTitle = title
	}
	effectiveOwner := owner
	if effectiveOwner == nil {
		if existing := i.sessionStore.GetOwner(survivorID); existing != "" {
			value := existing
			effectiveOwner = &value
		}
	}
	if _, err := i.sessionStore.Save(survivorID, messages, &survivorTitle, effectiveOwner, updatedAt); err != nil {
		return survivorID, false
	}
	if pinned {
		_, _ = i.sessionStore.SetPinned(survivorID, true)
	}
	if topic != nil {
		_, _, _ = i.topicStore.Save(ownerValue(effectiveOwner), survivorID, *topic)
	} else {
		_, _, _ = i.topicStore.Save(ownerValue(effectiveOwner), survivorID, fallbackTopicDocument(survivorTitle, messages))
	}

	for _, link := range sorted {
		if link.LocalSessionID == survivorID {
			continue
		}
		duplicateID := link.LocalSessionID
		_ = i.sessionStore.Delete(duplicateID)
		_ = i.topicStore.Delete(ownerValue(effectiveOwner), duplicateID)
		_ = i.linkStore.Delete(duplicateID)
	}

	now := nowISO()
	if createdAt == "" {
		createdAt = now
	}
	_ = i.linkStore.Save(SessionLink{
		LocalSessionID:  survivorID,
		ChatSessionID:   chatSessionID,
		ParentMessageID: parentMessageID,
		Generation:      generation,
		CreatedAt:       createdAt,
		UpdatedAt:       now,
	})
	return survivorID, true
}

func ownerValue(owner *string) string {
	if owner == nil {
		return ""
	}
	return strings.TrimSpace(*owner)
}

func (i *Importer) hasTopic(owner *string, sessionID string) bool {
	doc, err := i.topicStore.Load(ownerValue(owner), sessionID)
	return err == nil && doc != nil
}

func (i *Importer) importOne(chatSessionID, localID, title string, owner *string, generateTopics bool, updatedAt *string) error {
	rawMessages, err := i.client.FetchHistory(chatSessionID)
	if err != nil {
		return err
	}
	messages := ConvertHistoryMessages(rawMessages)
	if len(messages) == 0 {
		return ErrEmptySession
	}

	if _, err := i.sessionStore.Save(localID, messages, &title, owner, updatedAt); err != nil {
		return err
	}
	now := nowISO()
	_ = i.linkStore.Save(SessionLink{
		LocalSessionID:  localID,
		ChatSessionID:   chatSessionID,
		ParentMessageID: lastMessageID(rawMessages),
		Generation:      1,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	i.writeTopic(owner, localID, title, messages, generateTopics)
	return nil
}

func (i *Importer) writeTopic(owner *string, localID, title string, messages []model.ChatMessage, generateTopics bool) {
	var document *model.TopicDocument
	if generateTopics && i.topicUpdater != nil {
		lastQuestion := ""
		lastAnswer := ""
		for index := len(messages) - 1; index >= 0; index-- {
			if lastQuestion == "" && messages[index].Role == "user" {
				lastQuestion = messages[index].Content
			}
			if lastAnswer == "" && messages[index].Role == "assistant" {
				lastAnswer = messages[index].Content
			}
			if lastQuestion != "" && lastAnswer != "" {
				break
			}
		}
		if updated, err := i.topicUpdater.Update(messages, lastQuestion, lastAnswer, nil); err == nil {
			document = updated
		}
	}
	if document == nil {
		fallback := fallbackTopicDocument(title, messages)
		document = &fallback
	}
	_, _, _ = i.topicStore.Save(ownerValue(owner), localID, *document)
}

func FormatSyncError(err error) string {
	return err.Error()
}
