package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const proxyTimeout = 180 * time.Second

// API 是宿主对前端暴露的插件管理接口。
type API struct {
	registry *Registry
	sup      *Supervisor
	owner    func(r *http.Request) string
	// centerURL 是插件中心地址，用于目录拉取与「中心安装」的来源可信判定。
	centerURL string
	client    *http.Client
	audit     *AuditLog
}

func NewAPI(registry *Registry, sup *Supervisor, owner func(*http.Request) string) *API {
	return &API{
		registry: registry,
		sup:      sup,
		owner:    owner,
		client:   &http.Client{Timeout: 60 * time.Second},
	}
}

// SetAudit 注入审计日志。未注入时授权变更仍生效，只是不留审计记录。
func (a *API) SetAudit(audit *AuditLog) {
	a.audit = audit
}

// SetPluginCenter 设置插件中心地址。为空时只支持本地包与自定义地址安装。
func (a *API) SetPluginCenter(baseURL string) {
	a.centerURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("/api/plugins", a.handlePlugins)
	mux.HandleFunc("/api/plugins/", a.handlePlugin)
	mux.HandleFunc("/api/plugin-center/catalog", a.handleCatalog)
}

// pluginView 是返回给前端的插件视图，把清单与运行态合并成前端可直接消费的结构。
type pluginView struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Version     string         `json:"version"`
	Summary     string         `json:"summary"`
	Author      Author         `json:"author"`
	License     string         `json:"license"`
	Pricing     Pricing        `json:"pricing"`
	Activation  Activation     `json:"activation"`
	Permissions []string       `json:"permissions"`
	Granted     []string       `json:"granted_permissions"`
	Views       []View         `json:"views"`
	Commands    []Command      `json:"commands"`
	Settings    []Setting      `json:"settings"`
	Values      map[string]any `json:"values"`
	Enabled     bool           `json:"enabled"`
	Running     bool           `json:"running"`
	Licensed    bool           `json:"licensed"`
	ExpiresAt   string         `json:"expires_at,omitempty"`
	TrialEnds   string         `json:"trial_ends_at,omitempty"`
	LastError   string         `json:"last_error,omitempty"`
	InstalledAt string         `json:"installed_at"`
	// Source 是安装来源（插件中心下载地址、用户输入的 URL、上传文件名或本地路径）。
	Source string `json:"source,omitempty"`
	// Trust 为 verified 表示来源已由插件中心摘要校验；unverified 表示来源未知。
	Trust string `json:"trust,omitempty"`
}

// nonNil 把 nil 切片归一化为空切片，保证前端拿到的是 [] 而不是 null。
func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func buildPluginView(item Installed, running bool) pluginView {
	manifest := item.Manifest
	return pluginView{
		ID:          manifest.ID,
		Name:        manifest.Name,
		Version:     manifest.Version,
		Summary:     manifest.Summary,
		Author:      manifest.Author,
		License:     manifest.License,
		Pricing:     manifest.Pricing,
		Activation:  manifest.Activation,
		Permissions: nonNil(manifest.Permissions),
		Granted:     nonNil(item.State.GrantedPermissions),
		Views:       nonNil(manifest.Contributes.Views),
		Commands:    nonNil(manifest.Contributes.Commands),
		Settings:    nonNil(manifest.Contributes.Settings),
		Values:      item.Settings(),
		Enabled:     item.State.Enabled,
		Running:     running,
		Licensed:    item.State.License.Active(),
		ExpiresAt:   item.State.License.ExpiresAt,
		TrialEnds:   item.State.License.TrialEnds,
		LastError:   item.State.LastError,
		InstalledAt: item.State.InstalledAt,
		Source:      item.State.Source,
		Trust:       item.State.Trust,
	}
}

func (a *API) handlePlugins(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		items := a.registry.List()
		views := make([]pluginView, 0, len(items))
		for _, item := range items {
			_, running := a.sup.Get(item.Manifest.ID)
			views = append(views, buildPluginView(item, running))
		}
		writeBridgeJSON(w, http.StatusOK, map[string]any{
			"plugins": views,
			"sandbox": SandboxSummary(),
		})
	case http.MethodPost:
		a.handleInstall(w, r)
	default:
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *API) handleInstall(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		a.handleInstallUpload(w, r)
		return
	}
	// 支持两种安装模式：
	// 1) 插件中心：query 带 center=1 与 id，宿主按中心地址拉取并校验摘要；
	// 2) 自定义地址：query 带 url，用户直接给出任意可下载地址。
	if r.URL.Query().Get("center") != "" {
		a.handleInstallFromCenter(w, r)
		return
	}
	if target := strings.TrimSpace(r.URL.Query().Get("url")); target != "" {
		a.handleInstallFromURL(w, r, target)
		return
	}
	archivePath := strings.TrimSpace(r.URL.Query().Get("path"))
	if archivePath == "" {
		writeBridgeError(w, http.StatusBadRequest, "query param path, url or center is required")
		return
	}
	if _, err := os.Stat(archivePath); err != nil {
		writeBridgeError(w, http.StatusBadRequest, "archive not found: "+archivePath)
		return
	}
	installed, err := a.registry.Install(archivePath, InstallOptions{
		Owner:  a.owner(r),
		Source: "local-path",
		Trust:  TrustUnverified,
	})
	if err != nil {
		a.writeInstallError(w, err)
		return
	}
	_, running := a.sup.Get(installed.Manifest.ID)
	writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin": buildPluginView(installed, running)})
}

func (a *API) writeInstallError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, ErrAlreadyExists):
		status = http.StatusConflict
	case errors.Is(err, ErrOwnerMismatch):
		status = http.StatusForbidden
	case errors.Is(err, ErrChecksumMismatch):
		status = http.StatusConflict
	}
	writeBridgeError(w, status, err.Error())
}

// handleInstallUpload 接收浏览器上传的插件包：先落到临时目录，再交给注册表安装，
// 这样前端可以用系统文件选择器安装，不必要求用户手填绝对路径。
func (a *API) handleInstallUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxArchiveBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid upload: "+err.Error())
		return
	}
	file, header, err := r.FormFile("package")
	if err != nil {
		writeBridgeError(w, http.StatusBadRequest, "form field package is required")
		return
	}
	defer file.Close()

	stageDir, err := os.MkdirTemp("", "note-ai-plugin-*")
	if err != nil {
		writeBridgeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.RemoveAll(stageDir)

	name := filepath.Base(header.Filename)
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "plugin.nap"
	}
	archivePath := filepath.Join(stageDir, name)
	target, err := os.Create(archivePath)
	if err != nil {
		writeBridgeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := io.Copy(target, file); err != nil {
		target.Close()
		writeBridgeError(w, http.StatusBadRequest, err.Error())
		return
	}
	target.Close()

	installed, err := a.registry.Install(archivePath, InstallOptions{
		Owner:  a.owner(r),
		Source: "upload",
		Trust:  TrustUnverified,
	})
	if err != nil {
		a.writeInstallError(w, err)
		return
	}
	_, running := a.sup.Get(installed.Manifest.ID)
	writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin": buildPluginView(installed, running)})
}

// downloadArchive 把远端安装包下载到临时文件，并限制体积，避免被超大文件拖垮磁盘。
// 返回的清理函数必须在安装结束后调用。
func (a *API) downloadArchive(target string) (string, func(), error) {
	request, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return "", nil, err
	}
	response, err := a.client.Do(request)
	if err != nil {
		return "", nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("下载失败：HTTP %d", response.StatusCode)
	}

	stageDir, err := os.MkdirTemp("", "note-ai-plugin-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(stageDir) }

	archivePath := filepath.Join(stageDir, "plugin.nap")
	file, err := os.Create(archivePath)
	if err != nil {
		cleanup()
		return "", nil, err
	}
	written, err := io.Copy(file, io.LimitReader(response.Body, maxArchiveBytes+1))
	closeErr := file.Close()
	if err != nil {
		cleanup()
		return "", nil, err
	}
	if closeErr != nil {
		cleanup()
		return "", nil, closeErr
	}
	if written > maxArchiveBytes {
		cleanup()
		return "", nil, fmt.Errorf("%w: archive exceeds %d bytes", ErrInvalidArchive, maxArchiveBytes)
	}
	return archivePath, cleanup, nil
}

// handleInstallFromURL 处理「用户输入插件地址安装」。
// 这类包来源未知，安装后标记为 unverified，前端会提示用户谨慎授予权限。
func (a *API) handleInstallFromURL(w http.ResponseWriter, r *http.Request, target string) {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		writeBridgeError(w, http.StatusBadRequest, "invalid plugin url")
		return
	}
	// 只允许 http/https，避免 file:// 等协议被用来读取本机任意文件。
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		writeBridgeError(w, http.StatusBadRequest, "unsupported url scheme: "+parsed.Scheme)
		return
	}
	archivePath, cleanup, err := a.downloadArchive(target)
	if err != nil {
		writeBridgeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer cleanup()

	installed, err := a.registry.Install(archivePath, InstallOptions{
		Owner:  a.owner(r),
		Source: target,
		Trust:  TrustUnverified,
	})
	if err != nil {
		a.writeInstallError(w, err)
		return
	}
	_, running := a.sup.Get(installed.Manifest.ID)
	writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin": buildPluginView(installed, running)})
}

// catalogEntry 是插件中心返回的目录条目。签名校验依赖 DownloadSHA256：
// 宿主下载后按该摘要比对，摘要不符即拒绝安装。
type catalogEntry struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	Summary        string   `json:"summary"`
	Author         Author   `json:"author"`
	Pricing        Pricing  `json:"pricing"`
	Permissions    []string `json:"permissions"`
	DownloadURL    string   `json:"download_url"`
	DownloadSHA256 string   `json:"download_sha256"`
	MinHostVersion string   `json:"min_host_version"`
	PublishedAt    string   `json:"published_at,omitempty"`
}

func (a *API) handleCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if a.centerURL == "" {
		writeBridgeError(w, http.StatusServiceUnavailable, "plugin center is not configured")
		return
	}
	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, a.centerURL+"/api/catalog", nil)
	if err != nil {
		writeBridgeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	response, err := a.client.Do(request)
	if err != nil {
		writeBridgeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		writeBridgeError(w, http.StatusBadGateway, fmt.Sprintf("plugin center returned HTTP %d", response.StatusCode))
		return
	}
	var payload struct {
		Plugins []catalogEntry `json:"plugins"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&payload); err != nil {
		writeBridgeError(w, http.StatusBadGateway, "invalid catalog response: "+err.Error())
		return
	}
	writeBridgeJSON(w, http.StatusOK, map[string]any{"plugins": nonNil(payload.Plugins)})
}

// handleInstallFromCenter 处理「从插件中心安装」。
// 与自定义地址的区别是：下载地址与摘要都由中心给出，宿主强制校验摘要，
// 通过后标记为 verified，前端不必再提示未知来源。
func (a *API) handleInstallFromCenter(w http.ResponseWriter, r *http.Request) {
	if a.centerURL == "" {
		writeBridgeError(w, http.StatusServiceUnavailable, "plugin center is not configured")
		return
	}
	pluginID := strings.TrimSpace(r.URL.Query().Get("id"))
	if pluginID == "" {
		writeBridgeError(w, http.StatusBadRequest, "query param id is required")
		return
	}

	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, a.centerURL+"/api/catalog", nil)
	if err != nil {
		writeBridgeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	response, err := a.client.Do(request)
	if err != nil {
		writeBridgeError(w, http.StatusBadGateway, err.Error())
		return
	}
	var payload struct {
		Plugins []catalogEntry `json:"plugins"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&payload)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || decodeErr != nil {
		writeBridgeError(w, http.StatusBadGateway, "plugin center catalog unavailable")
		return
	}

	var entry catalogEntry
	found := false
	for _, item := range payload.Plugins {
		if item.ID == pluginID {
			entry = item
			found = true
			break
		}
	}
	if !found {
		writeBridgeError(w, http.StatusNotFound, "plugin not found in center: "+pluginID)
		return
	}
	// 中心必须给出摘要，否则宿主无法证明下载到的包就是中心审核过的那份。
	if strings.TrimSpace(entry.DownloadSHA256) == "" {
		writeBridgeError(w, http.StatusBadGateway, "plugin center did not provide a checksum")
		return
	}

	archivePath, cleanup, err := a.downloadArchive(entry.DownloadURL)
	if err != nil {
		writeBridgeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer cleanup()

	installed, err := a.registry.Install(archivePath, InstallOptions{
		Owner:          a.owner(r),
		Source:         entry.DownloadURL,
		Trust:          TrustVerified,
		ExpectedSHA256: entry.DownloadSHA256,
	})
	if err != nil {
		a.writeInstallError(w, err)
		return
	}
	_, running := a.sup.Get(installed.Manifest.ID)
	writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin": buildPluginView(installed, running)})
}

func (a *API) handlePlugin(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/plugins/"), "/")
	if rest == "" {
		writeBridgeError(w, http.StatusNotFound, "not found")
		return
	}
	parts := strings.Split(rest, "/")
	id := parts[0]

	if len(parts) == 1 {
		a.handlePluginRoot(w, r, id)
		return
	}

	switch parts[1] {
	case "enable", "disable":
		a.handleToggle(w, r, id, parts[1] == "enable")
	case "settings":
		a.handleSettings(w, r, id)
	case "license":
		a.handleLicense(w, r, id)
	case "permissions":
		a.handlePermissions(w, r, id)
	case "audit":
		a.handleAudit(w, r, id)
	case "start", "stop":
		a.handleLifecycle(w, r, id, parts[1] == "start")
	case "web":
		a.handleWebAsset(w, r, id, strings.Join(parts[2:], "/"))
	case "proxy":
		a.handleProxy(w, r, id, "/"+strings.Join(parts[2:], "/"))
	default:
		writeBridgeError(w, http.StatusNotFound, "not found")
	}
}

// handleProxy 把前端的插件业务请求代理到插件侧车，自动注入 token 与当前 owner，
// 这样插件前端只依赖 ctx.api.fetch，不必持有任何凭据。
func (a *API) handleProxy(w http.ResponseWriter, r *http.Request, id, target string) {
	item, err := a.registry.Get(id)
	if err != nil {
		writeBridgeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	if !item.State.Enabled {
		writeBridgeError(w, http.StatusForbidden, "plugin is disabled")
		return
	}

	owner := a.owner(r)
	sidecar, running := a.sup.Get(id)
	if !running {
		started, startErr := a.sup.Start(r.Context(), id, owner)
		if startErr != nil {
			status := http.StatusBadGateway
			if errors.Is(startErr, ErrPluginDisabled) || errors.Is(startErr, ErrLicenseInvalid) {
				status = http.StatusForbidden
			}
			writeBridgeError(w, status, startErr.Error())
			return
		}
		sidecar = started
	}

	var body io.Reader
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		body = r.Body
	}
	response, err := sidecar.Call(r.Context(), r.Method, target, owner, body, r.Header.Get("Content-Type"), proxyTimeout)
	if err != nil {
		writeBridgeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer response.Body.Close()

	for key, values := range response.Header {
		if strings.EqualFold(key, "Content-Length") || strings.EqualFold(key, "Transfer-Encoding") {
			continue
		}
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
}

func (a *API) handlePluginRoot(w http.ResponseWriter, r *http.Request, id string) {
	switch r.Method {
	case http.MethodGet:
		item, err := a.registry.Get(id)
		if err != nil {
			writeBridgeError(w, http.StatusNotFound, "plugin not installed")
			return
		}
		_, running := a.sup.Get(id)
		writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin": buildPluginView(item, running)})
	case http.MethodDelete:
		purge := r.URL.Query().Get("purge") == "1" || r.URL.Query().Get("purge") == "true"
		a.sup.Stop(id)
		if err := a.registry.Uninstall(id, purge); err != nil {
			writeBridgeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin_id": id, "uninstalled": true, "purged": purge})
	default:
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *API) handleToggle(w http.ResponseWriter, r *http.Request, id string, enable bool) {
	if r.Method != http.MethodPost {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	item, err := a.registry.SetEnabled(id, enable)
	if err != nil {
		writeBridgeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	if !enable {
		a.sup.Stop(id)
	}
	_, running := a.sup.Get(id)
	writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin": buildPluginView(item, running)})
}

func (a *API) handleLifecycle(w http.ResponseWriter, r *http.Request, id string, start bool) {
	if r.Method != http.MethodPost {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if start {
		owner := a.owner(r)
		if _, err := a.sup.Start(r.Context(), id, owner); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, ErrPluginDisabled) || errors.Is(err, ErrLicenseInvalid) {
				status = http.StatusForbidden
			}
			writeBridgeError(w, status, err.Error())
			return
		}
	} else {
		a.sup.Stop(id)
	}
	item, err := a.registry.Get(id)
	if err != nil {
		writeBridgeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	_, running := a.sup.Get(id)
	writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin": buildPluginView(item, running)})
}

func (a *API) handleSettings(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var payload struct {
		Values map[string]any `json:"values"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := a.registry.UpdateSettings(id, payload.Values)
	if err != nil {
		writeBridgeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	_, running := a.sup.Get(id)
	writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin": buildPluginView(item, running)})
}

func (a *API) handleLicense(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var payload struct {
		Valid     bool   `json:"valid"`
		SKU       string `json:"sku"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := a.registry.SetLicense(id, License{
		Valid:     payload.Valid,
		SKU:       strings.TrimSpace(payload.SKU),
		ExpiresAt: strings.TrimSpace(payload.ExpiresAt),
	})
	if err != nil {
		writeBridgeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	if !item.State.License.Active() {
		a.sup.Stop(id)
	}
	_, running := a.sup.Get(id)
	writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin": buildPluginView(item, running)})
}

func (a *API) handlePermissions(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var payload struct {
		Permissions []string `json:"permissions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	item, err := a.registry.Get(id)
	if err != nil {
		writeBridgeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	granted := make([]string, 0, len(payload.Permissions))
	for _, permission := range payload.Permissions {
		for _, declared := range item.Manifest.Permissions {
			if permission == declared {
				granted = append(granted, permission)
				break
			}
		}
	}
	updated, err := a.registry.SetPermissions(id, granted)
	if err != nil {
		writeBridgeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	a.recordPermissionChange(id, item.State.GrantedPermissions, granted)
	_, running := a.sup.Get(id)
	writeBridgeJSON(w, http.StatusOK, map[string]any{"plugin": buildPluginView(updated, running)})
}

// handleAudit 返回某插件的审计记录与各权限调用次数，供插件中心展示。
// 只读接口，不改任何状态。
func (a *API) handleAudit(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if _, err := a.registry.Get(id); err != nil {
		writeBridgeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	entries := a.audit.List(id, 100)
	calls := a.audit.Counts(id)
	writeBridgeJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"calls":   calls,
	})
}

// recordPermissionChange 按差集写审计：新增的记 grant，去掉的记 revoke。
// 撤销同样要留痕，用户才能在插件中心看到「某能力何时被收回」。
func (a *API) recordPermissionChange(id string, before, after []string) {
	if a.audit == nil {
		return
	}
	prev := make(map[string]bool, len(before))
	for _, permission := range before {
		prev[permission] = true
	}
	next := make(map[string]bool, len(after))
	for _, permission := range after {
		next[permission] = true
	}
	for _, permission := range after {
		if !prev[permission] {
			a.audit.Record(AuditEntry{PluginID: id, Action: AuditActionGrant, Permission: permission})
		}
	}
	for _, permission := range before {
		if !next[permission] {
			a.audit.Record(AuditEntry{PluginID: id, Action: AuditActionRevoke, Permission: permission})
		}
	}
}

// handleWebAsset 把插件的静态前端资源（JS / CSS）代理给浏览器，
// 前端只加载已启用插件的资源，插件之间通过 .np- 前缀隔离样式。
func (a *API) handleWebAsset(w http.ResponseWriter, r *http.Request, id, asset string) {
	item, err := a.registry.Get(id)
	if err != nil {
		writeBridgeError(w, http.StatusNotFound, "plugin not installed")
		return
	}
	if !item.State.Enabled {
		writeBridgeError(w, http.StatusForbidden, "plugin is disabled")
		return
	}
	cleaned := path.Clean("/" + asset)
	if cleaned == "/" {
		writeBridgeError(w, http.StatusNotFound, "not found")
		return
	}
	cleaned = strings.TrimPrefix(cleaned, "/"+webDirName+"/")
	target := filepath.Join(item.WebDir(), filepath.FromSlash(cleaned))
	relative, err := filepath.Rel(item.WebDir(), target)
	if err != nil || strings.HasPrefix(relative, "..") {
		writeBridgeError(w, http.StatusNotFound, "not found")
		return
	}
	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		writeBridgeError(w, http.StatusNotFound, "not found")
		return
	}
	file, err := os.Open(target)
	if err != nil {
		writeBridgeError(w, http.StatusNotFound, "not found")
		return
	}
	defer file.Close()

	w.Header().Set("Content-Type", pluginContentType(target))
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, file)
}

func pluginContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".woff2":
		return "font/woff2"
	case ".html":
		return "text/html; charset=utf-8"
	}
	return "application/octet-stream"
}

// ManifestPayload 用于把插件清单转成前端可直接渲染的 JSON。
func ManifestPayload(item Installed) ([]byte, error) {
	return json.Marshal(item.Manifest)
}