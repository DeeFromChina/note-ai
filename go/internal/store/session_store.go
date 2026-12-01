package store

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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
	Seq       int64  `json:"seq"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

func (l segmentLine) toMessage() model.ChatMessage {
	return model.ChatMessage{Role: l.Role, Content: l.Content, CreatedAt: l.CreatedAt}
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

	messages := make([]model.ChatMessage, len(collected))
	for index := range collected {
		messages[len(collected)-1-index] = collected[index].toMessage()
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
	return messages, nextBefore, hasMore, nil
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
		line := segmentLine{Seq: seq, Role: message.Role, Content: message.Content, CreatedAt: message.CreatedAt}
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
	if dir, ok := s.resolveDir(valid); ok {
		if meta, err := readMeta(dir); err == nil {
			ownerName = meta.Owner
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
	if title != nil {
		meta.Title = strings.TrimSpace(*title)
	}
	if updatedAt != nil && *updatedAt != "" {
		meta.UpdatedAt = *updatedAt
	}
	if err := writeMeta(tmp, meta); err != nil {
		return "", err
	}
	if err := s.appendLocked(tmp, &meta, messages, MetaPatch{}); err != nil {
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
	return strings.TrimSpace(meta.Title)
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

func readMeta(dir string) (SessionMeta, error) {
	raw, err := os.ReadFile(filepath.Join(dir, metaFileName))
	if err != nil {
		return SessionMeta{}, err
	}
	var meta SessionMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return SessionMeta{}, err
	}
	return meta, nil
}

func writeMeta(dir string, meta SessionMeta) error {
	return writeJSON(filepath.Join(dir, metaFileName), meta)
}

func segmentFileName(firstSeq int64) string {
	return fmt.Sprintf("%s%0*d%s", segmentPrefix, segmentNameWidth, firstSeq, segmentSuffix)
}

func parseSegmentName(name string) (int64, bool) {
	if !strings.HasPrefix(name, segmentPrefix) || !strings.HasSuffix(name, segmentSuffix) {
		return 0, false
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(name, segmentPrefix), segmentSuffix)
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

func listSegments(dir string) ([]segmentInfo, error) {
	entries, err := os.ReadDir(filepath.Join(dir, segmentsDirName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	segments := make([]segmentInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		firstSeq, ok := parseSegmentName(entry.Name())
		if !ok {
			continue
		}
		segments = append(segments, segmentInfo{name: entry.Name(), firstSeq: firstSeq})
	}
	sort.Slice(segments, func(i, j int) bool {
		return segments[i].firstSeq < segments[j].firstSeq
	})
	return segments, nil
}

func readSegmentLines(path string) ([]segmentLine, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = file.Close()
	}()

	reader := bufio.NewReaderSize(file, 64*1024)
	lines := make([]segmentLine, 0, 256)
	for {
		raw, err := reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 {
			var line segmentLine
			if jsonErr := json.Unmarshal(trimmed, &line); jsonErr == nil && line.Role != "" {
				lines = append(lines, line)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return lines, err
		}
	}
	return lines, nil
}

func (s *SessionStore) IterateMessages(sessionID string, fn func(index int, message model.ChatMessage) error) (int, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return 0, err
	}
	dir, ok := s.resolveDir(valid)
	if !ok {
		return 0, ErrSessionNotFound
	}
	segments, err := listSegments(dir)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, segment := range segments {
		err := scanSegmentLines(filepath.Join(dir, segmentsDirName, segment.name), func(line segmentLine) error {
			count++
			return fn(count-1, line.toMessage())
		})
		if err != nil {
			return count, err
		}
	}
	return count, nil
}

func scanSegmentLines(path string, fn func(line segmentLine) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() {
		_ = file.Close()
	}()

	reader := bufio.NewReaderSize(file, 64*1024)
	for {
		raw, err := reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 {
			var line segmentLine
			if jsonErr := json.Unmarshal(trimmed, &line); jsonErr == nil && line.Role != "" {
				if fnErr := fn(line); fnErr != nil {
					return fnErr
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func loadAllMessages(dir string) ([]model.ChatMessage, error) {
	segments, err := listSegments(dir)
	if err != nil {
		return nil, err
	}
	messages := make([]model.ChatMessage, 0, 64)
	for _, segment := range segments {
		lines, err := readSegmentLines(filepath.Join(dir, segmentsDirName, segment.name))
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			messages = append(messages, line.toMessage())
		}
	}
	return messages, nil
}

func previewText(value string, limit int) string {
	trimmed := strings.TrimSpace(value)
	if limit <= 0 {
		return ""
	}
	count := 0
	for index := range trimmed {
		if count == limit {
			return trimmed[:index]
		}
		count++
	}
	return trimmed
}

func writeJSON(path string, payload interface{}) error {
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}