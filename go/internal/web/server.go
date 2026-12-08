package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"noteai/internal/article"
	"noteai/internal/auth"
	"noteai/internal/chat"
	"noteai/internal/config"
	"noteai/internal/deepseek"
	"noteai/internal/store"
	"noteai/internal/update"
)

const LocalOwner = "local"

const (
	DefaultLLMBaseURL = "https://api.openai.com/v1"
	DefaultLLMModel   = "gpt-4o-mini"
)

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
	articleService  *article.Service
	articleStore    *store.ArticleStore
	llmConfigStore  *store.LLMConfigStore
	llmSettings     config.Settings
	llmMu           sync.Mutex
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
	chatAnswerer    chat.Answerer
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
	articleStore, err := store.NewArticleStore(settings.DataDir)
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
		articleStore:    articleStore,
		llmConfigStore:  store.NewLLMConfigStore(settings.DataDir),
	}
	s.settings = applyLLMConfig(s.settings, s.llmConfigStore)
	s.llmSettings = s.settings
	s.rebuildLLMServices()
	s.mux = s.buildMux()
	return s, nil
}

func applyLLMConfig(settings config.Settings, llmStore *store.LLMConfigStore) config.Settings {
	settings = normalizeLLMSettings(settings)
	stored, ok := llmStore.Load()
	if !ok {
		return settings
	}
	if strings.TrimSpace(stored.APIKey) != "" {
		settings.APIKey = strings.TrimSpace(stored.APIKey)
	}
	if strings.TrimSpace(stored.BaseURL) != "" {
		settings.BaseURL = strings.TrimSpace(stored.BaseURL)
	}
	if strings.TrimSpace(stored.Model) != "" {
		settings.Model = strings.TrimSpace(stored.Model)
	}
	if stored.TimeoutSeconds > 0 {
		settings.TimeoutSeconds = stored.TimeoutSeconds
	}
	if stored.MaxTokens > 0 {
		settings.MaxTokens = stored.MaxTokens
	}
	return settings
}

func normalizeLLMSettings(settings config.Settings) config.Settings {
	if strings.TrimSpace(settings.BaseURL) == "" {
		settings.BaseURL = DefaultLLMBaseURL
	}
	if strings.TrimSpace(settings.Model) == "" {
		settings.Model = DefaultLLMModel
	}
	return settings
}

func (s *Server) rebuildLLMServices() {
	s.llmMu.Lock()
	defer s.llmMu.Unlock()
	s.chatService = chat.NewService(s.llmSettings, nil, s.chatManager, s.sessionStore, s.topicStore)
	s.articleService = article.NewService(chat.DefaultClient(s.llmSettings), s.sessionStore, s.topicStore, s.articleStore)
	s.articleService.SetMaxTokens(s.llmSettings.MaxTokens)
}

func (s *Server) updateLLMSettings(apply func(*config.Settings)) {
	s.llmMu.Lock()
	defer s.llmMu.Unlock()
	apply(&s.llmSettings)
	s.chatService = chat.NewService(s.llmSettings, nil, s.chatManager, s.sessionStore, s.topicStore)
	s.articleService = article.NewService(chat.DefaultClient(s.llmSettings), s.sessionStore, s.topicStore, s.articleStore)
	s.articleService.SetMaxTokens(s.llmSettings.MaxTokens)
}

func (s *Server) currentLLMSettings() config.Settings {
	s.llmMu.Lock()
	defer s.llmMu.Unlock()
	return s.llmSettings
}

func (s *Server) llmChat() *chat.Service {
	s.llmMu.Lock()
	defer s.llmMu.Unlock()
	return s.chatService
}

func (s *Server) llmArticles() *article.Service {
	s.llmMu.Lock()
	defer s.llmMu.Unlock()
	return s.articleService
}

func (s *Server) chatManager() chat.Answerer {
	s.deepseekMu.Lock()
	override := s.chatAnswerer
	s.deepseekMu.Unlock()
	if override != nil {
		return override
	}
	manager := s.sessionManager()
	if manager == nil {
		return nil
	}
	return manager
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
	return withLocalCORS(s.requireLogin(s.mux))
}

func withLocalCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if !isLocalOrigin(origin) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLocalOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	switch parsed.Hostname() {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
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
	mux.HandleFunc("/api/articles", s.handleArticles)
	mux.HandleFunc("/api/article/", s.handleArticle)
	mux.HandleFunc("/api/chat", s.handleChat)
	mux.HandleFunc("/api/llm/config", s.handleLLMConfig)
	mux.HandleFunc("/api/llm/models", s.handleLLMModels)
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
	metas := s.sessionStore.ListMetas(owner)
	summaries := make([]SessionSummary, 0, len(metas))

	for _, meta := range metas {
		topicDoc, _ := s.topicStore.Load(owner, meta.SessionID)

		title := strings.TrimSpace(meta.Title)
		if title == "" {
			if topicDoc != nil {
				title = topicDoc.Title
			} else {
				title = meta.SessionID
			}
		}

		updatedAt := store.LatestLocalActivity(meta.UpdatedAt, meta.LastMessageAt)
		if updatedAt == "" && topicDoc != nil {
			updatedAt = topicDoc.UpdatedAt
		}

		turns := meta.AssistantTurns
		if topicDoc != nil {
			turns = topicDoc.Turns
		}

		summaries = append(summaries, SessionSummary{
			SessionID: meta.SessionID,
			Title:     title,
			UpdatedAt: updatedAt,
			Turns:     turns,
			Preview:   truncateRunes(meta.LastPreview, 80),
			Pinned:    meta.Pinned,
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
