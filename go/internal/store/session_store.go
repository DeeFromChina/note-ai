package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"

	"noteai/internal/dataformat"
	"noteai/internal/model"
)

const (
	segmentsDirName  = "segments"
	metaFileName     = "meta.json"
	segmentPrefix    = "seg-"
	segmentSuffix    = ".jsonl"
	segmentNameWidth = 10
	MaxSegmentBytes  = 4 << 20
	LegacyOwnerDir   = "_local"
	DefaultPageSize  = 50
	maxPreviewRunes  = 80
	titleRunes       = 30
)

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var ErrInvalidSessionID = errors.New("invalid session_id")

var ErrSessionNotFound = errors.New("session not found")

func ValidateSessionID(sessionID string) (string, error) {
	if !sessionIDPattern.MatchString(sessionID) {
		return "", ErrInvalidSessionID
	}
	return sessionID, nil
}

type SessionMeta struct {
	SessionID      string `json:"session_id"`
	Owner          string `json:"owner"`
	Title          string `json:"title"`
	Pinned         bool   `json:"pinned"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	MessageCount   int    `json:"message_count"`
	AssistantTurns int    `json:"assistant_turns"`
	LastSeq        int64  `json:"last_seq"`
	CurrentSegment string `json:"current_segment"`
	LastPreview    string `json:"last_preview"`
	LastMessageAt  string `json:"last_message_at"`
}

type MetaPatch struct {
	Title     *string
	Owner     *string
	CreatedAt *string
	UpdatedAt *string
	Pinned    *bool
}

type segmentLine struct {
	Seq         int64              `json:"seq"`
	Role        string             `json:"role"`
	Content     string             `json:"content"`
	CreatedAt   string             `json:"created_at"`
	Attachments []model.Attachment `json:"attachments,omitempty"`
}

type SeqMessage struct {
	Seq         int64              `json:"seq"`
	Role        string             `json:"role"`
	Content     string             `json:"content"`
	CreatedAt   string             `json:"created_at"`
	Attachments []model.Attachment `json:"attachments,omitempty"`
}

func (m SeqMessage) ToMessage() model.ChatMessage {
	return model.ChatMessage{Role: m.Role, Content: m.Content, CreatedAt: m.CreatedAt, Attachments: m.Attachments}
}

func (l segmentLine) toMessage() model.ChatMessage {
	return model.ChatMessage{Role: l.Role, Content: l.Content, CreatedAt: l.CreatedAt, Attachments: l.Attachments}
}

type segmentInfo struct {
	name     string
	firstSeq int64
}

type SessionStore struct {
	baseDir string
	mu      sync.Mutex
	cacheMu sync.RWMutex
	cache   map[string]string
}

func NewSessionStore(dataDir string) (*SessionStore, error) {
	base := dataformat.SessionsDir(dataDir)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	return &SessionStore{baseDir: base, cache: map[string]string{}}, nil
}

func ownerDirName(owner string) string {
	trimmed := strings.TrimSpace(owner)
	if trimmed == "" {
		return LegacyOwnerDir
	}
	var builder strings.Builder
	changed := false
	for _, r := range trimmed {
		if isOwnerRune(r) {
			builder.WriteRune(r)
			continue
		}
		builder.WriteRune('_')
		changed = true
	}
	name := builder.String()
	if changed || len(name) > 64 {
		sum := sha256.Sum256([]byte(trimmed))
		if len(name) > 48 {
			name = name[:48]
		}
		name = fmt.Sprintf("%s-%x", name, sum[:8])
	}
	return name
}

func isOwnerRune(r rune) bool {
	if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
		return true
	}
	if r == '_' || r == '-' {
		return true
	}
	return unicode.Is(unicode.Han, r)
}

func sessionDir(baseDir, owner, sessionID string) string {
	return filepath.Join(baseDir, ownerDirName(owner), sessionID)
}

func isSessionDir(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, metaFileName))
	return err == nil && !info.IsDir()
}

func (s *SessionStore) cacheGet(sessionID string) (string, bool) {
	s.cacheMu.RLock()
	defer s.cacheMu.RUnlock()
	dir, ok := s.cache[sessionID]
	return dir, ok
}

func (s *SessionStore) cachePut(sessionID, dir string) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	s.cache[sessionID] = dir
}

func (s *SessionStore) cacheDrop(sessionID string) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	delete(s.cache, sessionID)
}

func (s *SessionStore) resolveDir(sessionID string) (string, bool) {
	if dir, ok := s.cacheGet(sessionID); ok {
		if isSessionDir(dir) {
			return dir, true
		}
		s.cacheDrop(sessionID)
	}
	entries, err := os.ReadDir(s.baseDir)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == dataformat.ArchiveDirName {
			continue
		}
		candidate := filepath.Join(s.baseDir, name, sessionID)
		if !isSessionDir(candidate) {
			continue
		}
		s.cachePut(sessionID, candidate)
		return candidate, true
	}
	return "", false
}

func (s *SessionStore) DirFor(sessionID string) (string, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return "", err
	}
	if dir, ok := s.resolveDir(valid); ok {
		return dir, nil
	}
	return sessionDir(s.baseDir, "", valid), nil
}

func (s *SessionStore) Meta(sessionID string) (SessionMeta, bool) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return SessionMeta{}, false
	}
	dir, ok := s.resolveDir(valid)
	if !ok {
		return SessionMeta{}, false
	}
	meta, err := readMeta(dir)
	if err != nil {
		return SessionMeta{}, false
	}
	return meta, true
}

func (s *SessionStore) ListMetas(owner string) []SessionMeta {
	owner = strings.TrimSpace(owner)
	var dirs []string
	if owner != "" {
		dirs = append(dirs, filepath.Join(s.baseDir, ownerDirName(owner)))
		if ownerDirName(owner) != LegacyOwnerDir {
			dirs = append(dirs, filepath.Join(s.baseDir, LegacyOwnerDir))
		}
	} else {
		entries, err := os.ReadDir(s.baseDir)
		if err != nil {
			return []SessionMeta{}
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == dataformat.ArchiveDirName {
				continue
			}
			dirs = append(dirs, filepath.Join(s.baseDir, name))
		}
	}

	seen := map[string]bool{}
	metas := make([]SessionMeta, 0, 32)
	for _, ownerDir := range dirs {
		entries, err := os.ReadDir(ownerDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			id := entry.Name()
			if seen[id] {
				continue
			}
			meta, err := readMeta(filepath.Join(ownerDir, id))
			if err != nil {
				continue
			}
			if meta.SessionID == "" {
				meta.SessionID = id
			}
			if owner != "" && !IsVisibleTo(model.SessionRecord{User: meta.Owner}, owner) {
				continue
			}
			seen[id] = true
			s.cachePut(id, filepath.Join(ownerDir, id))
			metas = append(metas, meta)
		}
	}

	sort.Slice(metas, func(i, j int) bool {
		if metas[i].UpdatedAt != metas[j].UpdatedAt {
			return metas[i].UpdatedAt > metas[j].UpdatedAt
		}
		return metas[i].SessionID < metas[j].SessionID
	})
	return metas
}

func (s *SessionStore) ListSessionIDs(owner *string) []string {
	ownerName := ""
	if owner != nil {
		ownerName = *owner
	}
	metas := s.ListMetas(ownerName)
	ids := make([]string, 0, len(metas))
	for _, meta := range metas {
		ids = append(ids, meta.SessionID)
	}
	return ids
}

func (s *SessionStore) LoadRecord(sessionID string) model.SessionRecord {
	record := model.SessionRecord{SessionID: sessionID, Messages: []model.ChatMessage{}}
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return record
	}
	dir, ok := s.resolveDir(valid)
	if !ok {
		return record
	}
	meta, err := readMeta(dir)
	if err != nil {
		return record
	}
	messages, err := loadAllMessages(dir)
	if err != nil {
		return record
	}
	if messages == nil {
		messages = []model.ChatMessage{}
	}
	record.SessionID = valid
	record.Title = meta.Title
	record.User = meta.Owner
	record.UpdatedAt = meta.UpdatedAt
	record.Messages = messages
	pinned := meta.Pinned
	record.Pinned = &pinned
	return record
}

func (s *SessionStore) Load(sessionID string) []model.ChatMessage {
	return s.LoadRecord(sessionID).Messages
}

func (s *SessionStore) LoadTail(sessionID string, limit int) []model.ChatMessage {
	messages, _, _, err := s.LoadPage(sessionID, 0, limit)
	if err != nil {
		return []model.ChatMessage{}
	}
	return messages
}

func (s *SessionStore) MessageCount(sessionID string) int {
	meta, ok := s.Meta(sessionID)
	if !ok {
		return 0
	}
	return meta.MessageCount
}

func (s *SessionStore) LoadPage(sessionID string, beforeSeq int64, limit int) ([]model.ChatMessage, int64, bool, error) {
	records, nextBefore, hasMore, err := s.LoadPageSeq(sessionID, beforeSeq, limit)
	if err != nil {
		return nil, 0, false, err
	}
	messages := make([]model.ChatMessage, len(records))
	for index := range records {
		messages[index] = records[index].ToMessage()
	}
	return messages, nextBefore, hasMore, nil
}

// LoadPageSeq 与 LoadPage 语义一致，但保留每条消息的 seq。
// 网关翻页需要 seq 作为精确检查点，Web 侧不需要，故单独提供而不改 ChatMessage。
func (s *SessionStore) LoadPageSeq(sessionID string, beforeSeq int64, limit int) ([]SeqMessage, int64, bool, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return nil, 0, false, err
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	dir, ok := s.resolveDir(valid)
	if !ok {
		return nil, 0, false, ErrSessionNotFound
	}
	segments, err := listSegments(dir)
	if err != nil {
		return nil, 0, false, err
	}

	collected := make([]segmentLine, 0, limit)
	for index := len(segments) - 1; index >= 0 && len(collected) < limit; index-- {
		segment := segments[index]
		if beforeSeq > 0 && segment.firstSeq > beforeSeq {
			continue
		}
		lines, err := readSegmentLines(filepath.Join(dir, segmentsDirName, segment.name))
		if err != nil {
			return nil, 0, false, err
		}
		for lineIndex := len(lines) - 1; lineIndex >= 0 && len(collected) < limit; lineIndex-- {
			line := lines[lineIndex]
			if beforeSeq > 0 && line.Seq > beforeSeq {
				continue
			}
			collected = append(collected, line)
		}
	}

	records := make([]SeqMessage, len(collected))
	for index := range collected {
		line := collected[index]
		records[len(collected)-1-index] = SeqMessage{
			Seq:         line.Seq,
			Role:        line.Role,
			Content:     line.Content,
			CreatedAt:   line.CreatedAt,
			Attachments: line.Attachments,
		}
	}

	oldest := int64(0)
	if len(collected) > 0 {
		oldest = collected[len(collected)-1].Seq
	}
	hasMore := oldest > 1
	nextBefore := int64(0)
	if hasMore {
		nextBefore = oldest - 1
	}
	return records, nextBefore, hasMore, nil
}

func (s *SessionStore) LoadRange(sessionID string, afterSeq int64, limit int) ([]SeqMessage, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return nil, err
	}
	dir, ok := s.resolveDir(valid)
	if !ok {
		return nil, ErrSessionNotFound
	}
	segments, err := listSegments(dir)
	if err != nil {
		return nil, err
	}
	collected := make([]SeqMessage, 0, 32)
	for _, segment := range segments {
		if limit > 0 && len(collected) >= limit {
			break
		}
		if err := scanSegmentLines(filepath.Join(dir, segmentsDirName, segment.name), func(line segmentLine) error {
			if line.Seq <= afterSeq {
				return nil
			}
			collected = append(collected, SeqMessage{
				Seq:         line.Seq,
				Role:        line.Role,
				Content:     line.Content,
				CreatedAt:   line.CreatedAt,
				Attachments: line.Attachments,
			})
			if limit > 0 && len(collected) >= limit {
				return errStopScan
			}
			return nil
		}); err != nil && !errors.Is(err, errStopScan) {
			return nil, err
		}
	}
	return collected, nil
}

func (s *SessionStore) LastSeq(sessionID string) int64 {
	meta, ok := s.Meta(sessionID)
	if !ok {
		return 0
	}
	return meta.LastSeq
}

func (s *SessionStore) Append(sessionID string, messages []model.ChatMessage, patch MetaPatch) (string, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	dir, meta, err := s.ensureDir(valid, patch.Owner)
	if err != nil {
		return "", err
	}
	if err := s.appendLocked(dir, &meta, messages, patch); err != nil {
		return "", err
	}
	return dir, nil
}

func (s *SessionStore) ensureDir(sessionID string, owner *string) (string, SessionMeta, error) {
	if dir, ok := s.resolveDir(sessionID); ok {
		meta, err := readMeta(dir)
		if err != nil {
			return "", SessionMeta{}, err
		}
		return dir, meta, nil
	}

	ownerName := ""
	if owner != nil {
		ownerName = strings.TrimSpace(*owner)
	}
	dir := sessionDir(s.baseDir, ownerName, sessionID)
	if err := os.MkdirAll(filepath.Join(dir, segmentsDirName), 0o755); err != nil {
		return "", SessionMeta{}, err
	}
	now := model.UTCNowISO()
	meta := SessionMeta{
		SessionID: sessionID,
		Owner:     ownerName,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := writeMeta(dir, meta); err != nil {
		return "", SessionMeta{}, err
	}
	s.cachePut(sessionID, dir)
	return dir, meta, nil
}

func (s *SessionStore) appendLocked(dir string, meta *SessionMeta, messages []model.ChatMessage, patch MetaPatch) error {
	if patch.Title != nil {
		meta.Title = strings.TrimSpace(*patch.Title)
	}
	if patch.Owner != nil && strings.TrimSpace(*patch.Owner) != "" {
		meta.Owner = strings.TrimSpace(*patch.Owner)
	}
	if patch.Pinned != nil {
		meta.Pinned = *patch.Pinned
	}
	if patch.CreatedAt != nil && strings.TrimSpace(*patch.CreatedAt) != "" {
		meta.CreatedAt = strings.TrimSpace(*patch.CreatedAt)
	}
	if len(messages) == 0 {
		if patch.UpdatedAt != nil && *patch.UpdatedAt != "" {
			meta.UpdatedAt = *patch.UpdatedAt
		}
		return writeMeta(dir, *meta)
	}

	segmentName := meta.CurrentSegment
	segmentPath := ""
	segmentSize := int64(0)
	if segmentName != "" {
		segmentPath = filepath.Join(dir, segmentsDirName, segmentName)
		if info, err := os.Stat(segmentPath); err == nil {
			segmentSize = info.Size()
		} else {
			segmentName = ""
		}
	}
	if segmentName == "" || segmentSize >= MaxSegmentBytes {
		segmentName = segmentFileName(meta.LastSeq + 1)
		meta.CurrentSegment = segmentName
		segmentPath = filepath.Join(dir, segmentsDirName, segmentName)
		segmentSize = 0
	}

	var buffer bytes.Buffer
	seq := meta.LastSeq
	for _, message := range messages {
		seq++
		line := segmentLine{Seq: seq, Role: message.Role, Content: message.Content, CreatedAt: message.CreatedAt, Attachments: message.Attachments}
		encoded, err := json.Marshal(line)
		if err != nil {
			return err
		}
		buffer.Write(encoded)
		buffer.WriteByte('\n')
	}

	file, err := os.OpenFile(segmentPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.Write(buffer.Bytes()); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}

	meta.LastSeq = seq
	meta.MessageCount += len(messages)
	for _, message := range messages {
		if message.Role == "assistant" {
			meta.AssistantTurns++
		}
		meta.LastPreview = previewText(message.Content, maxPreviewRunes)
		if message.CreatedAt != "" {
			meta.LastMessageAt = message.CreatedAt
		}
	}
	meta.UpdatedAt = model.UTCNowISO()
	if patch.UpdatedAt != nil && *patch.UpdatedAt != "" {
		meta.UpdatedAt = *patch.UpdatedAt
	}
	if meta.CreatedAt == "" {
		meta.CreatedAt = meta.UpdatedAt
	}
	return writeMeta(dir, *meta)
}

func (s *SessionStore) Save(sessionID string, messages []model.ChatMessage, title *string, owner *string, updatedAt *string) (string, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	ownerName := ""
	var existing *SessionMeta
	if dir, ok := s.resolveDir(valid); ok {
		if meta, err := readMeta(dir); err == nil {
			ownerName = meta.Owner
			copied := meta
			existing = &copied
		}
	}
	if owner != nil && strings.TrimSpace(*owner) != "" {
		ownerName = strings.TrimSpace(*owner)
	}
	if messages == nil {
		messages = []model.ChatMessage{}
	}

	dir := sessionDir(s.baseDir, ownerName, valid)
	tmp := dir + ".rewrite"
	if err := os.RemoveAll(tmp); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(tmp, segmentsDirName), 0o755); err != nil {
		return "", err
	}

	now := model.UTCNowISO()
	meta := SessionMeta{
		SessionID: valid,
		Owner:     ownerName,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if existing != nil {
		// 重写会话时保留置顶状态与原始创建时间，避免丢失用户自定义数据。
		meta.Pinned = existing.Pinned
		if existing.CreatedAt != "" {
			meta.CreatedAt = existing.CreatedAt
		}
	}
	if title != nil {
		meta.Title = strings.TrimSpace(*title)
	}
	if updatedAt != nil && *updatedAt != "" {
		meta.UpdatedAt = *updatedAt
	}
	if err := writeMeta(tmp, meta); err != nil {
		return "", err
	}
	patch := MetaPatch{}
	if updatedAt != nil && *updatedAt != "" {
		patch.UpdatedAt = updatedAt
	}
	if err := s.appendLocked(tmp, &meta, messages, patch); err != nil {
		return "", err
	}

	if _, err := os.Stat(dir); err == nil {
		backup := dir + ".bak"
		if err := os.RemoveAll(backup); err != nil {
			return "", err
		}
		if err := os.Rename(dir, backup); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, dir); err != nil {
			_ = os.Rename(backup, dir)
			return "", err
		}
		_ = os.RemoveAll(backup)
	} else if err := os.Rename(tmp, dir); err != nil {
		return "", err
	}

	s.cachePut(valid, dir)
	return dir, nil
}

func (s *SessionStore) GetTitle(sessionID string) string {
	meta, ok := s.Meta(sessionID)
	if !ok {
		return ""
	}
	if title := strings.TrimSpace(meta.Title); title != "" {
		return title
	}
	return s.FirstQuestionTitle(sessionID)
}

// FirstQuestionTitle 从会话首条用户消息提取标题，用于 meta.Title 为空的历史会话兜底。
func (s *SessionStore) FirstQuestionTitle(sessionID string) string {
	records, err := s.LoadRange(sessionID, 0, 2)
	if err != nil {
		return ""
	}
	for _, record := range records {
		if record.Role != "user" {
			continue
		}
		return truncateRunes(strings.TrimSpace(record.Content), titleRunes)
	}
	return ""
}

func (s *SessionStore) SetTitle(sessionID, title string) (string, error) {
	return s.Append(sessionID, nil, MetaPatch{Title: &title})
}

func (s *SessionStore) GetOwner(sessionID string) string {
	meta, ok := s.Meta(sessionID)
	if !ok {
		return ""
	}
	return strings.TrimSpace(meta.Owner)
}

func (s *SessionStore) SetPinned(sessionID string, pinned bool) (string, error) {
	return s.Append(sessionID, nil, MetaPatch{Pinned: &pinned})
}

func (s *SessionStore) Delete(sessionID string) error {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, ok := s.resolveDir(valid)
	if !ok {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	s.cacheDrop(valid)
	return nil
}

func IsVisibleTo(record model.SessionRecord, owner string) bool {
	recordOwner := strings.TrimSpace(record.User)
	return recordOwner == "" || recordOwner == owner
}