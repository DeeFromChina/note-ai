package deepseek

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type SessionLink struct {
	LocalSessionID  string `json:"local_session_id"`
	ChatSessionID   string `json:"chat_session_id"`
	ParentMessageID *int64 `json:"parent_message_id"`
	Generation      int    `json:"generation"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

type LinkStore struct {
	path string
	mu   sync.Mutex
}

func NewLinkStore(dataDir string) *LinkStore {
	return &LinkStore{path: filepath.Join(dataDir, "deepseek", "session_links.json")}
}

func (s *LinkStore) loadAllUnlocked() map[string]SessionLink {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return map[string]SessionLink{}
	}
	var payload struct {
		Links map[string]SessionLink `json:"links"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Links == nil {
		return map[string]SessionLink{}
	}
	for key, link := range payload.Links {
		if link.LocalSessionID == "" {
			link.LocalSessionID = key
			payload.Links[key] = link
		}
		if link.Generation == 0 {
			link.Generation = 1
			payload.Links[key] = link
		}
	}
	return payload.Links
}

func (s *LinkStore) LoadAll() map[string]SessionLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadAllUnlocked()
}

func (s *LinkStore) Get(localSessionID string) (SessionLink, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	link, ok := s.loadAllUnlocked()[localSessionID]
	return link, ok
}

func (s *LinkStore) Save(link SessionLink) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	links := s.loadAllUnlocked()
	if link.Generation == 0 {
		link.Generation = 1
	}
	if link.CreatedAt == "" {
		link.CreatedAt = nowISO()
	}
	if link.UpdatedAt == "" {
		link.UpdatedAt = link.CreatedAt
	}
	links[link.LocalSessionID] = link
	return writeJSONAtomic(s.path, map[string]any{"links": links})
}

func (s *LinkStore) Delete(localSessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	links := s.loadAllUnlocked()
	if _, ok := links[localSessionID]; !ok {
		return nil
	}
	delete(links, localSessionID)
	return writeJSONAtomic(s.path, map[string]any{"links": links})
}

func (s *LinkStore) LinksForChat(chatSessionID string) []SessionLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.loadAllUnlocked()
	result := make([]SessionLink, 0, len(all))
	for _, link := range all {
		if link.ChatSessionID == chatSessionID {
			result = append(result, link)
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		return strings.Compare(result[i].LocalSessionID, result[j].LocalSessionID) < 0
	})
	return result
}

func ImportedSessionID(chatSessionID string) string {
	return strings.TrimSpace("ds-" + chatSessionID)
}
