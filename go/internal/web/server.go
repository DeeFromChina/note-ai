package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"noteai/internal/auth"
	"noteai/internal/chat"
	"noteai/internal/config"
	"noteai/internal/deepseek"
	"noteai/internal/store"
	"noteai/internal/update"
)

const LocalOwner = "local"

type SessionSummary struct {
	SessionID string `json:"session_id"`
	Title     string `json:"title"`
	UpdatedAt string `json:"updated_at"`
	Turns     int    `json:"turns"`
	Preview   string `json:"preview"`
	Pinned    bool   `json:"pinned"`
}

type Server struct {
	settings        config.Settings
	sessionStore    *store.SessionStore
	topicStore      *store.TopicStore
	authStore       *auth.Store
	credentialStore *deepseek.CredentialStore
	linkStore       *deepseek.LinkStore
	chatService     *chat.Service
	updateChecker   *update.Checker
	updateOnce      sync.Once
	updateStatus    update.Status
	notifyStore     *store.NotifyStore
	notifyMu        sync.Mutex
	bootID          string
	jobs            *jobManager
	deepseekMu      sync.Mutex
	deepseekCache   *deepseek.Client
	managerCache    *deepseek.SessionManager
	mux             *http.ServeMux
}

func NewServer(settings config.Settings) (*Server, error) {
	sessions, err := store.NewSessionStore(settings.DataDir)
	if err != nil {
		return nil, err
	}
	topics, err := store.NewTopicStore(settings.DataDir)
	if err != nil {
		return nil, err
	}
	authStore, err := auth.NewStore(settings.DataDir)
	if err != nil {
		return nil, err
	}
	notifyStore, err := store.NewNotifyStore(settings.DataDir)
	if err != nil {
		return nil, err
	}

	s := &Server{
		settings:        settings,
		sessionStore:    sessions,
		topicStore:      topics,
		authStore:       authStore,
		credentialStore: deepseek.NewCredentialStore(settings.DataDir),
		linkStore:       deepseek.NewLinkStore(settings.DataDir),
		updateChecker:   update.NewChecker(),
		notifyStore:     notifyStore,
		bootID:          newBootID(),
		jobs:            newJobManager(),
	}
	s.chatService = chat.NewService(settings, nil, s.sessionManager, sessions, topics)
	s.mux = s.buildMux()
	return s, nil
}

func (s *Server) sessionManager() *deepseek.SessionManager {
	s.deepseekMu.Lock()
	defer s.deepseekMu.Unlock()
	if s.managerCache != nil {
		return s.managerCache
	}
	client := s.deepseekCache
	if client == nil {
		credentials, ok := s.credentialStore.Load()
		if !ok {
			return nil
		}
		client = deepseek.NewClient(credentials, s.settings.TimeoutSeconds)
		s.deepseekCache = client
	}
	s.managerCache = deepseek.NewSessionManager(client, s.linkStore)
	return s.managerCache
}

func (s *Server) Handler() http.Handler {
	return s.requireLogin(s.mux)
}

var apiPublicPaths = map[string]bool{
	"/api/health":        true,
	"/api/auth/me":       true,
	"/api/auth/register": true,
	"/api/auth/login":    true,
	"/api/auth/logout":   true,
	"/api/version":       true,
}

func (s *Server) requireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || s.isPublicPath(r) {
			next.ServeHTTP(w, r)
			return
		}
		if s.currentUser(r) == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isPublicPath(r *http.Request) bool {
	if apiPublicPaths[r.URL.Path] {
		return true
	}
	return r.Method == http.MethodPost && r.URL.Path == "/api/v1/responses"
}

func (s *Server) deepseekClient() *deepseek.Client {
	s.deepseekMu.Lock()
	defer s.deepseekMu.Unlock()
	if s.deepseekCache != nil {
		return s.deepseekCache
	}
	credentials, ok := s.credentialStore.Load()
	if !ok {
		return nil
	}
	s.deepseekCache = deepseek.NewClient(credentials, s.settings.TimeoutSeconds)
	return s.deepseekCache
}

func (s *Server) resetDeepseek() {
	s.deepseekMu.Lock()
	defer s.deepseekMu.Unlock()
	s.deepseekCache = nil
	s.managerCache = nil
}

func (s *Server) buildMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/auth/me", s.handleAuthMe)
	mux.HandleFunc("/api/auth/register", s.handleRegister)
	mux.HandleFunc("/api/auth/login", s.handleLogin)
	mux.HandleFunc("/api/auth/logout", s.handleLogout)
	mux.HandleFunc("/api/version", s.handleVersion)
	mux.HandleFunc("/api/sessions", s.handleSessions)
	mux.HandleFunc("/api/deepseek/credentials", s.handleDeepseekCredentials)
	mux.HandleFunc("/api/deepseek/accounts", s.handleDeepseekAccounts)
	mux.HandleFunc("/api/deepseek/verify", s.handleDeepseekVerify)
	mux.HandleFunc("/api/deepseek/sync", s.handleDeepseekSync)
	mux.HandleFunc("/api/deepseek/sync/", s.handleDeepseekSyncJob)
	mux.HandleFunc("/api/deepseek/login", s.handleDeepseekLogin)
	mux.HandleFunc("/api/deepseek/login/", s.handleDeepseekLoginJob)
	mux.HandleFunc("/api/session/", s.handleSession)
	mux.HandleFunc("/api/chat", s.handleChat)
	mux.HandleFunc("/v1/responses", s.handleResponses)
	mux.HandleFunc("/api/v1/responses", s.handleResponses)
	mux.HandleFunc("/", s.handleIndex)
	return mux
}

func (s *Server) handleDeepseekSyncJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	jobID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/deepseek/sync/"), "/")
	s.handleDeepseekSyncStatus(w, jobID)
}

func (s *Server) handleDeepseekLoginJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	jobID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/deepseek/login/"), "/")
	s.handleDeepseekLoginStatus(w, jobID)
}

func (s *Server) currentUser(r *http.Request) string {
	cookies := auth.ParseCookieHeader(r.Header.Get("Cookie"))
	token := cookies[auth.TokenCookieName]
	if username, ok := s.authStore.ResolveToken(token); ok {
		return username
	}
	if s.settings.SingleUser {
		return LocalOwner
	}
	return ""
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	user := s.currentUser(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":        user,
		"single_user": s.settings.SingleUser,
	})
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	user := s.currentUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": s.listSessions(user)})
}

func (s *Server) listSessions(owner string) []SessionSummary {
	ids := s.sessionStore.ListSessionIDs(&owner)
	summaries := make([]SessionSummary, 0, len(ids))

	for _, id := range ids {
		if !store.IsVisibleTo(s.sessionStore.LoadRecord(id), owner) {
			continue
		}
		messages := s.sessionStore.Load(id)
		record := s.sessionStore.LoadRecord(id)
		topicDoc, _ := s.topicStore.Load(id)

		lastContent := ""
		lastCreatedAt := ""
		if len(messages) > 0 {
			last := messages[len(messages)-1]
			lastContent = last.Content
			lastCreatedAt = last.CreatedAt
		}

		customTitle := s.sessionStore.GetTitle(id)
		title := customTitle
		if title == "" {
			if topicDoc != nil {
				title = topicDoc.Title
			} else {
				title = id
			}
		}

		updatedAt := store.LatestLocalActivity(record.UpdatedAt, lastCreatedAt)
		if updatedAt == "" && topicDoc != nil {
			updatedAt = topicDoc.UpdatedAt
		}

		turns := 0
		if topicDoc != nil {
			turns = topicDoc.Turns
		} else {
			for _, msg := range messages {
				if msg.Role == "assistant" {
					turns++
				}
			}
		}

		preview := truncateRunes(lastContent, 80)

		summaries = append(summaries, SessionSummary{
			SessionID: id,
			Title:     title,
			UpdatedAt: updatedAt,
			Turns:     turns,
			Preview:   preview,
			Pinned:    record.Pinned != nil && *record.Pinned,
		})
	}

	sortSummaries(summaries)
	return summaries
}

func sortSummaries(items []SessionSummary) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && lessSummary(items[j], items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func lessSummary(a, b SessionSummary) bool {
	if a.Pinned != b.Pinned {
		return a.Pinned
	}
	aKey := store.SortKey(a.UpdatedAt)
	bKey := store.SortKey(b.UpdatedAt)
	if !aKey.Equal(bKey) {
		return aKey.After(bKey)
	}
	return strings.Compare(a.SessionID, b.SessionID) < 0
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	serveEmbedded(w, r, "index.html")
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

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
