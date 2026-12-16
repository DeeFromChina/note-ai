package plugin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"noteai/internal/llm"
	"noteai/internal/model"
	"noteai/internal/store"
)

// BridgeDeps 是宿主能力网关所需的外部依赖，由 web.Server 注入，
// 这样 plugin 包不反向依赖 web 包，避免循环引用。
type BridgeDeps struct {
	HostVersion string
	Locale      string
	Sessions    *store.SessionStore
	Topics      *store.TopicStore
	LLM         func() llm.Client
	// Models 用宿主已配置的凭证拉取可用模型清单，凭证不出宿主。
	Models  func() ([]string, error)
	DataDir string
	Audit   *AuditLog
	// Composer 是插件写输入框的投递队列，以及「会话列表需刷新」的信号位。
	Composer *ComposerHub
}

// Bridge 实现插件协议 v1 的宿主能力网关。
// 鉴权方式：插件侧车每次调用都要带 X-Plugin-Token，宿主校验 token 与插件 ID 的绑定关系。
type Bridge struct {
	deps     BridgeDeps
	registry *Registry
	sup      *Supervisor
}

func NewBridge(deps BridgeDeps, registry *Registry, sup *Supervisor) *Bridge {
	return &Bridge{deps: deps, registry: registry, sup: sup}
}

// Register 把网关路由挂到宿主 mux 上。
// 每个端点都必须对应 supportedPermissions 中的一项能力，
// 否则会出现「能勾选但不生效」的空权限。
func (b *Bridge) Register(mux *http.ServeMux) {
	mux.HandleFunc(bridgePrefix+"/context", b.handleContext)
	mux.HandleFunc(bridgePrefix+"/sessions", b.handleSessions)
	mux.HandleFunc(bridgePrefix+"/sessions/", b.handleSession)
	mux.HandleFunc(bridgePrefix+"/llm/complete", b.handleLLMComplete)
	mux.HandleFunc(bridgePrefix+"/llm/models", b.handleLLMModels)
	mux.HandleFunc(bridgePrefix+"/host/info", b.handleHostInfo)
	mux.HandleFunc(bridgePrefix+"/composer/insert", b.handleComposerInsert)
}

const bridgePrefix = "/plugin-bridge/v1"

type bridgeContext struct {
	HostVersion string         `json:"host_version"`
	PluginID    string         `json:"plugin_id"`
	Owner       string         `json:"owner"`
	Locale      string         `json:"locale"`
	Permissions []string       `json:"permissions"`
	DataDir     string         `json:"data_dir"`
	Settings    map[string]any `json:"settings"`
}

// authorize 校验插件身份并返回对应的安装态。
// owner 一律取自安装态，不信任请求头：插件自己就能改请求头，
// 若按头里的 owner 放行，插件可以冒充任意用户读取他人会话。
// 请求头仅用于一致性校验，与安装态不符直接拒绝。
func (b *Bridge) authorize(w http.ResponseWriter, r *http.Request) (Installed, string, bool) {
	token := strings.TrimSpace(r.Header.Get("X-Plugin-Token"))
	pluginID := strings.TrimSpace(r.Header.Get("X-Plugin-Id"))
	claimedOwner := strings.TrimSpace(r.Header.Get("X-Note-AI-Owner"))

	if token == "" || pluginID == "" {
		writeBridgeError(w, http.StatusUnauthorized, "missing plugin credentials")
		return Installed{}, "", false
	}
	rt, ok := b.sup.Get(pluginID)
	if !ok || rt.Token != token {
		writeBridgeError(w, http.StatusUnauthorized, "invalid plugin token")
		return Installed{}, "", false
	}
	installed, err := b.registry.Get(pluginID)
	if err != nil {
		writeBridgeError(w, http.StatusUnauthorized, "plugin not installed")
		return Installed{}, "", false
	}
	if !installed.State.Enabled {
		writeBridgeError(w, http.StatusForbidden, "plugin is disabled")
		return Installed{}, "", false
	}

	owner := installed.State.Owner
	if claimedOwner != "" && owner != "" && claimedOwner != owner {
		writeBridgeError(w, http.StatusForbidden, "owner mismatch")
		return Installed{}, "", false
	}
	return installed, owner, true
}

func (b *Bridge) requirePermission(w http.ResponseWriter, installed Installed, permission string) bool {
	if !installed.HasPermission(permission) {
		writeBridgeError(w, http.StatusForbidden, "missing permission: "+permission)
		return false
	}
	return true
}

func (b *Bridge) handleContext(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	installed, owner, ok := b.authorize(w, r)
	if !ok {
		return
	}
	payload := bridgeContext{
		HostVersion: b.deps.HostVersion,
		PluginID:    installed.Manifest.ID,
		Owner:       owner,
		Locale:      b.deps.Locale,
		Permissions: installed.State.GrantedPermissions,
		DataDir:     installed.DataDir(),
		Settings:    installed.Settings(),
	}
	writeBridgeJSON(w, http.StatusOK, payload)
}

func (b *Bridge) handleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	installed, owner, ok := b.authorize(w, r)
	if !ok {
		return
	}
	if !b.requirePermission(w, installed, "sessions.read") {
		return
	}
	if owner == "" {
		writeBridgeError(w, http.StatusBadRequest, "owner is required")
		return
	}
	summaries := store.BuildSessionSummaries(b.deps.Sessions, b.deps.Topics, owner)
	writeBridgeJSON(w, http.StatusOK, map[string]any{"sessions": summaries})
}

func (b *Bridge) handleSession(w http.ResponseWriter, r *http.Request) {
	installed, owner, ok := b.authorize(w, r)
	if !ok {
		return
	}
	if owner == "" {
		writeBridgeError(w, http.StatusBadRequest, "owner is required")
		return
	}

	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, bridgePrefix+"/sessions/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		writeBridgeError(w, http.StatusNotFound, "not found")
		return
	}
	sessionID, err := url.PathUnescape(parts[0])
	if err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	if _, err := store.ValidateSessionID(sessionID); err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	if b.deps.Sessions.GetOwner(sessionID) != owner {
		writeBridgeError(w, http.StatusNotFound, "session not found")
		return
	}

	// 主题文档是唯一可写的资源，且只有官方插件能写；其余资源一律只读。
	if parts[1] == "topic" && r.Method == http.MethodPut {
		b.handleTopicWrite(w, r, installed, owner, sessionID)
		return
	}

	if r.Method != http.MethodGet {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !b.requirePermission(w, installed, "sessions.read") {
		return
	}

	switch parts[1] {
	case "title":
		writeBridgeJSON(w, http.StatusOK, map[string]any{"title": b.deps.Sessions.GetTitle(sessionID)})
	case "messages":
		limit := parseBridgeLimit(r.URL.Query().Get("limit"))
		before, err := parseBridgeBefore(r.URL.Query().Get("before"))
		if err != nil {
			writeBridgeError(w, http.StatusBadRequest, err.Error())
			return
		}
		records, nextBefore, hasMore, err := b.deps.Sessions.LoadPageSeq(sessionID, before, limit)
		if err != nil {
			writeBridgeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if records == nil {
			records = []store.SeqMessage{}
		}
		writeBridgeJSON(w, http.StatusOK, map[string]any{
			"messages":    records,
			"next_before": nextBefore,
			"has_more":    hasMore,
		})
	case "topic":
		doc, err := b.deps.Topics.Load(owner, sessionID)
		if err != nil {
			writeBridgeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeBridgeJSON(w, http.StatusOK, map[string]any{"topic_document": doc})
	default:
		writeBridgeError(w, http.StatusNotFound, "not found")
	}
}

// handleTopicWrite 是唯一的特权写入口：只有官方插件且持有 topics.write 才能调用。
// 双重校验缺一不可——官方身份防伪造来源，topics.write 防未勾选就写。
func (b *Bridge) handleTopicWrite(w http.ResponseWriter, r *http.Request, installed Installed, owner, sessionID string) {
	if !IsOfficial(installed.State) {
		writeBridgeError(w, http.StatusForbidden, "official plugin required")
		return
	}
	if !b.requirePermission(w, installed, "topics.write") {
		return
	}

	var doc model.TopicDocument
	if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	// UpdatedAt 由宿主盖章，插件传什么都会被覆盖，避免文档时间线被插件写乱。
	doc.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	if _, _, err := b.deps.Topics.Save(owner, sessionID, doc); err != nil {
		writeBridgeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// 标题可能随归纳结果变化，标记会话列表待刷新，由前端轮询后重绘。
	if b.deps.Composer != nil {
		b.deps.Composer.MarkSessionsDirty(owner)
	}
	if b.deps.Audit != nil {
		b.deps.Audit.Record(AuditEntry{
			PluginID:   installed.Manifest.ID,
			Action:     AuditActionCall,
			Permission: "topics.write",
			Detail:     "session=" + sessionID,
		})
	}
	writeBridgeJSON(w, http.StatusOK, map[string]any{"topic_document": doc})
}

func (b *Bridge) handleLLMComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	installed, _, ok := b.authorize(w, r)
	if !ok {
		return
	}
	if !b.requirePermission(w, installed, "llm.complete") {
		return
	}

	var request model.CompletionRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if len(request.Messages) == 0 {
		writeBridgeError(w, http.StatusBadRequest, "messages is required")
		return
	}
	messages := make([]llm.Message, 0, len(request.Messages))
	for _, message := range request.Messages {
		role := strings.TrimSpace(message.Role)
		if role == "" {
			role = "user"
		}
		messages = append(messages, llm.Message{Role: role, Content: message.Content})
	}

	client := b.deps.LLM()
	if client == nil {
		writeBridgeError(w, http.StatusServiceUnavailable, "llm is not configured")
		return
	}

	temperature := request.Temperature
	if temperature <= 0 {
		temperature = 0.4
	}
	maxTokens := request.MaxTokens
	if maxTokens <= 0 {
		if values := installed.Settings(); values != nil {
			if raw, ok := values["rewrite_max_tokens"]; ok {
				maxTokens = asInt(raw)
			}
		}
	}

	content, err := completeWithOptions(client, messages, temperature, maxTokens)
	if err != nil {
		writeBridgeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if b.deps.Audit != nil {
		b.deps.Audit.Record(AuditEntry{
			PluginID:   installed.Manifest.ID,
			Action:     AuditActionCall,
			Permission: "llm.complete",
			Detail:     "messages=" + strconv.Itoa(len(messages)),
		})
	}
	writeBridgeJSON(w, http.StatusOK, map[string]any{"content": content})
}

// handleLLMModels 用宿主已配置的凭证拉取模型清单，只回模型名，
// 不回 base_url 与 api_key，插件据此做模型选择。
func (b *Bridge) handleLLMModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	installed, _, ok := b.authorize(w, r)
	if !ok {
		return
	}
	if !b.requirePermission(w, installed, "llm.models") {
		return
	}
	if b.deps.Models == nil {
		writeBridgeError(w, http.StatusServiceUnavailable, "llm is not configured")
		return
	}
	models, err := b.deps.Models()
	if err != nil {
		writeBridgeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if models == nil {
		models = []string{}
	}
	writeBridgeJSON(w, http.StatusOK, map[string]any{"models": models})
}

// hostInfo 是允许外放的最小宿主信息集：只有版本与语言，
// 不含数据目录、用户身份与任何凭证。
type hostInfo struct {
	HostVersion string `json:"host_version"`
	Locale      string `json:"locale"`
	PluginID    string `json:"plugin_id"`
}

func (b *Bridge) handleHostInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	installed, _, ok := b.authorize(w, r)
	if !ok {
		return
	}
	if !b.requirePermission(w, installed, "host.info") {
		return
	}
	writeBridgeJSON(w, http.StatusOK, hostInfo{
		HostVersion: b.deps.HostVersion,
		Locale:      b.deps.Locale,
		PluginID:    installed.Manifest.ID,
	})
}

func completeWithOptions(client llm.Client, messages []llm.Message, temperature float64, maxTokens int) (string, error) {
	if optioned, ok := client.(llm.OptionedClient); ok {
		return optioned.CreateChatCompletionWithOptions(messages, llm.Options{
			Temperature: temperature,
			MaxTokens:   maxTokens,
		})
	}
	return client.CreateChatCompletion(messages, temperature)
}

// handleComposerInsert 让插件把一段文本投递到用户的输入框。
// 插件无法读取输入框内容，只能按 mode 决定插入位置；
// 用户看到来源提示后可自行编辑、删除或直接不发送。
func (b *Bridge) handleComposerInsert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	installed, owner, ok := b.authorize(w, r)
	if !ok {
		return
	}
	if !b.requirePermission(w, installed, "chat.composer") {
		return
	}
	if b.deps.Composer == nil {
		writeBridgeError(w, http.StatusServiceUnavailable, "composer is unavailable")
		return
	}

	var payload struct {
		Text   string `json:"text"`
		Mode   string `json:"mode"`
		Marker string `json:"marker"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if strings.TrimSpace(payload.Text) == "" {
		writeBridgeError(w, http.StatusBadRequest, "text is required")
		return
	}
	switch payload.Mode {
	case "", ComposerAppend, ComposerPrepend, ComposerReplaceIfEmpty:
	default:
		writeBridgeError(w, http.StatusBadRequest, "invalid mode")
		return
	}

	b.deps.Composer.Enqueue(owner, ComposerInsert{
		PluginID: installed.Manifest.ID,
		Text:     payload.Text,
		Mode:     payload.Mode,
		Marker:   payload.Marker,
	})
	if b.deps.Audit != nil {
		b.deps.Audit.Record(AuditEntry{
			PluginID:   installed.Manifest.ID,
			Action:     AuditActionCall,
			Permission: "chat.composer",
			Detail:     "mode=" + payload.Mode,
		})
	}
	writeBridgeJSON(w, http.StatusAccepted, map[string]any{"queued": true})
}

func parseBridgeLimit(raw string) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value <= 0 {
		return 40
	}
	if value > 200 {
		return 200
	}
	return value
}

// parseBridgeBefore 解析翻页游标。缺省或空串表示「从最新往回取」。
// 与 limit 的静默回落不同，游标写错会导致整页重复或漏读，故非法值直接报错。
func parseBridgeBefore(raw string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	value, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid before: %q", trimmed)
	}
	if value < 0 {
		return 0, fmt.Errorf("invalid before: %q", trimmed)
	}
	return value, nil
}

func asInt(value any) int {
	switch item := value.(type) {
	case int:
		return item
	case int64:
		return int(item)
	case float64:
		return int(item)
	case json.Number:
		if number, err := item.Int64(); err == nil {
			return int(number)
		}
	case string:
		if number, err := strconv.Atoi(strings.TrimSpace(item)); err == nil {
			return number
		}
	}
	return 0
}

func writeBridgeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeBridgeError(w http.ResponseWriter, status int, message string) {
	writeBridgeJSON(w, status, map[string]any{"error": message})
}