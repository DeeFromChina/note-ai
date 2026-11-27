package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"noteai/internal/model"
)

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var ErrInvalidSessionID = errors.New("invalid session_id")

func ValidateSessionID(sessionID string) (string, error) {
	if !sessionIDPattern.MatchString(sessionID) {
		return "", ErrInvalidSessionID
	}
	return sessionID, nil
}

type SessionStore struct {
	baseDir string
}

func NewSessionStore(dataDir string) (*SessionStore, error) {
	base := filepath.Join(dataDir, "sessions")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	return &SessionStore{baseDir: base}, nil
}

func (s *SessionStore) pathFor(sessionID string) (string, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.baseDir, valid+".json"), nil
}

func (s *SessionStore) LoadRecord(sessionID string) model.SessionRecord {
	record := model.SessionRecord{SessionID: sessionID, Messages: []model.ChatMessage{}}
	path, err := s.pathFor(sessionID)
	if err != nil {
		return record
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return record
	}
	var decoded model.SessionRecord
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return record
	}
	if decoded.SessionID == "" {
		decoded.SessionID = sessionID
	}
	if decoded.Messages == nil {
		decoded.Messages = []model.ChatMessage{}
	}
	return decoded
}

func (s *SessionStore) Load(sessionID string) []model.ChatMessage {
	return s.LoadRecord(sessionID).Messages
}

func (s *SessionStore) Save(sessionID string, messages []model.ChatMessage, title *string, owner *string, updatedAt *string) (string, error) {
	record := s.LoadRecord(sessionID)
	record.SessionID = sessionID
	if title != nil {
		record.Title = strings.TrimSpace(*title)
	}
	if owner != nil {
		record.User = *owner
	}
	if updatedAt != nil && *updatedAt != "" {
		record.UpdatedAt = *updatedAt
	}
	if messages == nil {
		messages = []model.ChatMessage{}
	}
	record.Messages = messages

	path, err := s.pathFor(sessionID)
	if err != nil {
		return "", err
	}
	if err := writeJSON(path, record); err != nil {
		return "", err
	}
	return path, nil
}

func (s *SessionStore) GetTitle(sessionID string) string {
	return strings.TrimSpace(s.LoadRecord(sessionID).Title)
}

func (s *SessionStore) SetTitle(sessionID, title string) (string, error) {
	record := s.LoadRecord(sessionID)
	record.SessionID = sessionID
	record.Title = strings.TrimSpace(title)
	if record.Messages == nil {
		record.Messages = []model.ChatMessage{}
	}
	path, err := s.pathFor(sessionID)
	if err != nil {
		return "", err
	}
	if err := writeJSON(path, record); err != nil {
		return "", err
	}
	return path, nil
}

func (s *SessionStore) GetOwner(sessionID string) string {
	return strings.TrimSpace(s.LoadRecord(sessionID).User)
}

func (s *SessionStore) SetPinned(sessionID string, pinned bool) (string, error) {
	record := s.LoadRecord(sessionID)
	record.SessionID = sessionID
	value := pinned
	record.Pinned = &value
	if record.Messages == nil {
		record.Messages = []model.ChatMessage{}
	}
	path, err := s.pathFor(sessionID)
	if err != nil {
		return "", err
	}
	if err := writeJSON(path, record); err != nil {
		return "", err
	}
	return path, nil
}

func (s *SessionStore) Delete(sessionID string) error {
	path, err := s.pathFor(sessionID)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *SessionStore) ListSessionIDs(owner *string) []string {
	entries, err := os.ReadDir(s.baseDir)
	if err != nil {
		return []string{}
	}

	type entry struct {
		id      string
		modTime int64
	}
	var list []entry
	for _, item := range entries {
		if item.IsDir() || !strings.HasSuffix(item.Name(), ".json") {
			continue
		}
		info, err := item.Info()
		if err != nil {
			continue
		}
		id := strings.TrimSuffix(item.Name(), ".json")
		if owner != nil && !IsVisibleTo(s.LoadRecord(id), *owner) {
			continue
		}
		list = append(list, entry{id: id, modTime: info.ModTime().UnixNano()})
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].modTime != list[j].modTime {
			return list[i].modTime > list[j].modTime
		}
		return list[i].id < list[j].id
	})

	ids := make([]string, 0, len(list))
	for _, item := range list {
		ids = append(ids, item.id)
	}
	return ids
}

func IsVisibleTo(record model.SessionRecord, owner string) bool {
	recordOwner := strings.TrimSpace(record.User)
	return recordOwner == "" || recordOwner == owner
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
