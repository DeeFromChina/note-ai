package web

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"noteai/internal/chat"
	"noteai/internal/config"
	"noteai/internal/deepseek"
	"noteai/internal/llm"
	"noteai/internal/model"
	"noteai/internal/plugin"
	"noteai/internal/store"
	"noteai/internal/update"
	"noteai/internal/version"
)

const (
	DefaultLLMBaseURL = "https://api.openai.com/v1"
	DefaultLLMModel   = "gpt-4o-mini"
)

type SessionSummary = model.SessionSummary

type Server struct {
	settings        config.Settings
	sessionStore    *store.SessionStore
	topicStore      *store.TopicStore
	credentialStore *deepseek.CredentialStore
	linkStore       *deepseek.LinkStore
	chatService     *chat.Service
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
	pluginRegistry  *plugin.Registry
	pluginSup       *plugin.Supervisor
	pluginBridge    *plugin.Bridge
	pluginAPI       *plugin.API
	pluginAudit     *plugin.AuditLog
	composerHub     *plugin.ComposerHub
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
	notifyStore, err := store.NewNotifyStore(settings.DataDir)
	if err != nil {
		return nil, err
	}
	s := &Server{
		settings:        settings,
		sessionStore:    sessions,
		topicStore:      topics,
		credentialStore: deepseek.NewCredentialStore(settings.DataDir),
		linkStore:       deepseek.NewLinkStore(settings.DataDir),
		updateChecker:   update.NewChecker(),
		notifyStore:     notifyStore,
		bootID:          newBootID(),
		jobs:            newJobManager(),
		llmConfigStore:  store.NewLLMConfigStore(settings.DataDir),
	}
	s.settings = applyLLMConfig(s.settings, s.llmConfigStore)
	s.llmSettings = s.settings
	s.rebuildLLMServices()

	registry, err := plugin.NewRegistry(settings.DataDir)
	if err != nil {
		return nil, err
	}
	s.pluginRegistry = registry
	s.pluginSup = plugin.NewSupervisor(registry, version.Current())
	s.pluginSup.SetDataDir(settings.DataDir)
	s.pluginAudit = plugin.NewAuditLog(settings.DataDir)
	s.composerHub = plugin.NewComposerHub()
	s.pluginBridge = plugin.NewBridge(plugin.BridgeDeps{
		HostVersion: version.Current(),
		Locale:      "zh-CN",
		Sessions:    sessions,
		Topics:      topics,
		LLM:         func() llm.Client { return chat.DefaultClient(s.currentLLMSettings()) },
		Models: func() ([]string, error) {
			current := s.currentLLMSettings()
			return llm.ListModels(current.BaseURL, current.APIKey, current.TimeoutSeconds)
		},
		DataDir:  settings.DataDir,
		Audit:    s.pluginAudit,
		Composer: s.composerHub,
	}, registry, s.pluginSup)
	s.pluginAPI = plugin.NewAPI(registry, s.pluginSup, s.currentUser)
	// 非法中心地址（非 HTTPS 且非回环）不会带进运行态：SetPluginCenter 内部已降级为空，
	// 这里只把原因打印出来，避免「配了地址却静默不生效」难以排查。
	if err := s.pluginAPI.SetPluginCenter(settings.PluginCenterURL); err != nil {
		fmt.Printf("plugin center disabled: %v\n", err)
	}
	s.pluginAPI.SetPluginCenterPubKey(settings.PluginCenterPubKey)
	s.pluginAPI.SetPluginCenterSubmitToken(settings.PluginCenterSubmitToken)
	s.pluginAPI.SetAudit(s.pluginAudit)

	s.mux = s.buildMux()
	return s, nil
}

// identityProbe 探测指定凭据的账号身份，返回 identity、label 与 verified。
// 抽象为函数类型，便于启动期补测逻辑在单测中注入假探测函数。
type identityProbe func(credentials deepseek.Credentials) (identity, label string, verified bool)

// BackfillIdentities 启动后后台补测 identity 为空的账号身份。
// 探测成功则回填 identity 并把历史数据从 fingerprint 目录归并到身份目录；
// 失败静默跳过，下次启动再试。供服务启动后异步调用，不阻塞启动流程。
func (s *Server) BackfillIdentities() {
	s.backfillIdentities(s.probeAccountIdentity)
}

func (s *Server) backfillIdentities(probe identityProbe) {
	for key, identity := range s.credentialStore.AccountIdentities() {
		if identity != "" {
			continue
		}
		credentials, ok := s.credentialStore.LoadByKey(key)
		if !ok {
			continue
		}
		detected, _, verified := probe(credentials)
		if !verified || detected == "" || detected == key {
			continue
		}
		if err := s.credentialStore.SetIdentity(key, detected); err != nil {
			log.Printf("backfill identity %s: %v", key, err)
			continue
		}
		if err := store.MigrateOwnerAlias(s.settings.DataDir, key, detected); err != nil {
			log.Printf("migrate owner alias %s -> %s: %v", key, detected, err)
			continue
		}
		log.Printf("backfilled identity %s -> %s", key, detected)
	}
}

// SetPluginHostURL 在监听端口确定后告知插件运行时宿主网关地址。
func (s *Server) SetPluginHostURL(baseURL string) {
	if s.pluginSup != nil {
		s.pluginSup.SetBridge(baseURL, "")
	}
}

// StartPlugins 启动所有已启用且授权有效的插件，供宿主启动时预热。
func (s *Server) StartPlugins(owner string) {
	if s.pluginSup == nil {
		return
	}
	for _, item := range s.pluginRegistry.List() {
		if !item.State.Enabled {
			continue
		}
		_, _ = s.pluginSup.Start(context.Background(), item.Manifest.ID, owner)
	}
}

// ShutdownPlugins 停止所有插件侧车进程。
func (s *Server) ShutdownPlugins() {
	if s.pluginSup != nil {
		s.pluginSup.Shutdown()
	}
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
}

func (s *Server) updateLLMSettings(apply func(*config.Settings)) {
	s.llmMu.Lock()
	defer s.llmMu.Unlock()
	apply(&s.llmSettings)
	s.chatService = chat.NewService(s.llmSettings, nil, s.chatManager, s.sessionStore, s.topicStore)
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
	return withLocalCORS(s.requireDeepSeek(s.mux))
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
	"/api/health":               true,
	"/api/version":              true,
	"/api/update/install":       true,
	"/api/deepseek/login":       true,
	"/api/deepseek/credentials": true,
	"/api/deepseek/accounts":    true,
	"/api/deepseek/verify":      true,
}

func (s *Server) requireDeepSeek(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || s.isPublicPath(r) {
			next.ServeHTTP(w, r)
			return
		}
		if s.currentOwner() == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先绑定 DeepSeek 账号"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isPublicPath(r *http.Request) bool {
	if apiPublicPaths[r.URL.Path] {
		return true
	}
	// DeepSeek 登录状态查询（/api/deepseek/login/{jobID}）属于登录流程，未绑定前也可访问。
	if strings.HasPrefix(r.URL.Path, "/api/deepseek/login/") {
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
		// app 字段让重复启动的进程能确认对端确实是 note-ai，而不是别的服务占了同一端口。
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "app": "note-ai"})
	})
	mux.HandleFunc("/api/version", s.handleVersion)
	mux.HandleFunc("/api/update/install", s.handleUpdateInstall)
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
	mux.HandleFunc("/api/files", s.handleFileUpload)
	mux.HandleFunc("/api/composer/pending", s.handleComposerPending)
	mux.HandleFunc("/api/llm/config", s.handleLLMConfig)
	mux.HandleFunc("/api/llm/models", s.handleLLMModels)
	mux.HandleFunc("/v1/responses", s.handleResponses)
	mux.HandleFunc("/api/v1/responses", s.handleResponses)
	if s.pluginAPI != nil {
		s.pluginAPI.Register(mux)
	}
	if s.pluginBridge != nil {
		s.pluginBridge.Register(mux)
	}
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
	return s.currentOwner()
}

// currentOwner 返回当前激活第三方账号的数据隔离标识（owner）。
// 优先使用 profile 探测到的稳定身份 Identity，探测不到时退回账号 fingerprint。
func (s *Server) currentOwner() string {
	key := s.credentialStore.ActiveKey()
	if key == "" {
		return ""
	}
	if identity := s.credentialStore.ActiveIdentity(); identity != "" {
		return identity
	}
	return key
}

// DefaultOwner 返回无请求上下文时的当前 owner，供启动期插件预热使用。
func (s *Server) DefaultOwner() string {
	return s.currentOwner()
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
	return store.BuildSessionSummaries(s.sessionStore, s.topicStore, owner)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	serveEmbedded(w, r, "index.html")
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}