package plugin

import (
	"bytes"
	"context"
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
	// centerPubKey 是校验中心目录签名的 ed25519 公钥（base64）。
	// 为空时中心安装一律拒绝：没有公钥就无法证明条目出自中心。
	centerPubKey string
	// centerSubmitToken 是提交插件到中心时的鉴权令牌，作为 X-Plugin-Token 请求头
	// 由宿主服务端添加，不暴露给浏览器。
	centerSubmitToken string
	client            *http.Client
	audit             *AuditLog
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
// 非 HTTPS 且非回环地址一律拒绝，并把中心降级为「未配置」：
// 宁可中心不可用，也不带着明文地址去拉目录（目录与下载地址都会被中间人替换）。
func (a *API) SetPluginCenter(baseURL string) error {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		a.centerURL = ""
		return nil
	}
	if err := validateCenterURL(trimmed); err != nil {
		a.centerURL = ""
		return err
	}
	a.centerURL = trimmed
	return nil
}

// SetPluginCenterPubKey 设置校验目录签名用的 ed25519 公钥（base64）。
// 为空等同于不启用签名校验，此时中心安装一律拒绝（fail closed）。
func (a *API) SetPluginCenterPubKey(publicKey string) {
	a.centerPubKey = strings.TrimSpace(publicKey)
}

// SetPluginCenterSubmitToken 设置提交插件到中心时的鉴权令牌（X-Plugin-Token 请求头）。
func (a *API) SetPluginCenterSubmitToken(token string) {
	a.centerSubmitToken = strings.TrimSpace(token)
}

// validateCenterURL 校验插件中心地址：必须是 http/https，且 http 只允许回环地址。
func validateCenterURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("%w: %s", ErrCenterURLInvalid, raw)
	}
	switch parsed.Scheme {
	case "https":
		return nil
	case "http":
		if !isLoopbackHost(parsed.Hostname()) {
			return fmt.Errorf("%w: %s", ErrCenterURLInsecure, raw)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported scheme %q", ErrCenterURLInvalid, parsed.Scheme)
	}
}

// isLoopbackHost 判断主机名是否为回环地址，本地开发允许用 http 直连。
func isLoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1", "[::1]":
		return true
	}
	return false
}

func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("/api/plugins", a.handlePlugins)
	mux.HandleFunc("/api/plugins/", a.handlePlugin)
	mux.HandleFunc("/api/plugin-center/catalog", a.handleCatalog)
	mux.HandleFunc("/api/plugin-center/upload", a.handleCenterUpload)
	mux.HandleFunc("/api/plugin-center/preview", a.handleCenterPreview)
}

// pluginView 是返回给前端的插件视图，把清单与运行态合并成前端可直接消费的结构。
type pluginView struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Version     string         `json:"version"`
	Summary     string         `json:"summary"`
	Author      Author         `json:"author"`
	License     string         `json:"license"`
	Permissions []string       `json:"permissions"`
	Granted     []string       `json:"granted_permissions"`
	Views       []View         `json:"views"`
	Commands    []Command      `json:"commands"`
	Settings    []Setting      `json:"settings"`
	Values      map[string]any `json:"values"`
	Enabled     bool           `json:"enabled"`
	Running     bool           `json:"running"`
	LastError   string         `json:"last_error,omitempty"`
	InstalledAt string         `json:"installed_at"`
	// Source 是安装来源（插件中心下载地址、用户输入的 URL、上传文件名或本地路径）。
	Source string `json:"source,omitempty"`
	// Trust 为 verified 表示来源已由插件中心摘要校验；unverified 表示来源未知；
	// official 表示白名单内的官方插件且来源已验证，可持有特权能力。
	Trust string `json:"trust,omitempty"`
	// Official 是 Trust 的布尔视图，供前端在授权页据此展示特权能力的可勾选状态。
	Official bool `json:"official"`
	// PrivilegedPermissions 是该插件被白名单允许申请的特权能力。
	// 非官方插件恒为空：前端据此按插件粒度置灰，而不是「只要是官方就全放开」。
	PrivilegedPermissions []string `json:"privileged_permissions"`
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
	// 只有官方插件才拿得到特权清单，且只返回白名单为它列出的那几项。
	var privileged []string
	if IsOfficial(item.State) {
		privileged = officialPermissions(manifest.ID)
	}
	return pluginView{
		ID:                    manifest.ID,
		Name:                  manifest.Name,
		Version:               manifest.Version,
		Summary:               manifest.Summary,
		Author:                manifest.Author,
		License:               manifest.License,
		Permissions:           nonNil(manifest.Permissions),
		Granted:               nonNil(item.State.GrantedPermissions),
		Views:                 nonNil(manifest.Contributes.Views),
		Commands:              nonNil(manifest.Contributes.Commands),
		Settings:              nonNil(manifest.Contributes.Settings),
		Values:                item.Settings(),
		Enabled:               item.State.Enabled,
		Running:               running,
		LastError:             item.State.LastError,
		InstalledAt:           item.State.InstalledAt,
		Source:                item.State.Source,
		Trust:                 item.State.Trust,
		Official:              IsOfficial(item.State),
		PrivilegedPermissions: nonNil(privileged),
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

// restartRunningAfterInstall 在安装（含升级）成功后，若该插件侧车正在运行，
// 先停再起，让侧车加载新代码；未运行则不动，保留惰性启动语义。
// 重启失败不回滚安装，只把错误记录到插件卡片。
func (a *API) restartRunningAfterInstall(ctx context.Context, id, owner string) {
	if _, running := a.sup.Get(id); !running {
		return
	}
	a.sup.Stop(id)
	if _, err := a.sup.Start(ctx, id, owner); err != nil {
		a.registry.MarkError(id, "restart after install failed: "+err.Error())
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
	a.restartRunningAfterInstall(r.Context(), installed.Manifest.ID, a.owner(r))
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
	// 包与目录条目不匹配：中心给的条目和真正装上的插件不是同一个，按冲突处理。
	case errors.Is(err, ErrManifestIDMismatch), errors.Is(err, ErrManifestMismatch):
		status = http.StatusConflict
	// 越权声明特权能力属于清单非法，直接拒绝安装。
	case errors.Is(err, ErrPrivilegedPermission):
		status = http.StatusForbidden
	// 签名与公钥问题：来源无法验证，返回 502 表明「中心侧不可信/未就绪」。
	case errors.Is(err, ErrCatalogSignatureMissing),
		errors.Is(err, ErrCatalogSignatureInvalid),
		errors.Is(err, ErrCatalogPublicKeyMissing),
		errors.Is(err, ErrCatalogPublicKeyInvalid):
		status = http.StatusBadGateway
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
	a.restartRunningAfterInstall(r.Context(), installed.Manifest.ID, a.owner(r))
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
	a.restartRunningAfterInstall(r.Context(), installed.Manifest.ID, a.owner(r))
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
	Permissions    []string `json:"permissions"`
	DownloadURL    string   `json:"download_url"`
	DownloadSHA256 string   `json:"download_sha256"`
	MinHostVersion string   `json:"min_host_version"`
	PublishedAt    string   `json:"published_at,omitempty"`
	// Signature 是中心用 ed25519 私钥对 id / version / download_sha256 / min_host_version /
	// permissions 的签名（base64）。缺签名或验签失败一律拒绝安装。
	Signature string `json:"signature,omitempty"`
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
	// 现阶段只对接免费插件：目录按 pricing=free 过滤，付费/授权模型后续再接。
	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, a.centerURL+"/api/plugins/catalog?pricing=free", nil)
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

// handleCenterUpload 把前端「上传插件」表单原样转发到插件中心的上传接口
// POST /api/plugins/submit，并在服务端追加 X-Plugin-Token 鉴权头（不暴露给浏览器）。
// multipart 请求体与 Content-Type 原样透传，中心的响应（状态码 + JSON）原样回给前端。
func (a *API) handleCenterUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if a.centerURL == "" {
		writeBridgeError(w, http.StatusServiceUnavailable, "plugin center is not configured")
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		writeBridgeError(w, http.StatusBadRequest, "multipart/form-data is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxArchiveBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid upload: "+err.Error())
		return
	}
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, a.centerURL+"/api/plugins/submit", bytes.NewReader(body))
	if err != nil {
		writeBridgeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	request.Header.Set("Content-Type", r.Header.Get("Content-Type"))
	if a.centerSubmitToken != "" {
		request.Header.Set("X-Plugin-Token", a.centerSubmitToken)
	}
	response, err := a.client.Do(request)
	if err != nil {
		writeBridgeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		writeBridgeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		detail := strings.TrimSpace(string(responseBody))
		if len(detail) > 200 {
			detail = detail[:200]
		}
		writeBridgeError(w, http.StatusBadGateway, fmt.Sprintf("plugin center returned HTTP %d: %s", response.StatusCode, detail))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(response.StatusCode)
	_, _ = w.Write(responseBody)
}

// manifestPreview 是上传页选包后回填表单用的清单摘要，字段与表单一一对应。
type manifestPreview struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	Summary        string   `json:"summary"`
	AuthorName     string   `json:"author_name"`
	AuthorURL      string   `json:"author_url"`
	MinHostVersion string   `json:"min_host_version"`
	Permissions    []string `json:"permissions"`
}

// handleCenterPreview 只读取并解析安装包根目录的 plugin.json，供上传页回填表单，
// 不落盘插件、不安装。这样表单里的 id/name/version 等以包内清单为准，
// 从根上避免「表单 plugin_id 与包内 id 不一致」被插件中心拒掉。
func (a *API) handleCenterPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBridgeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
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

	stageDir, err := os.MkdirTemp("", "note-ai-plugin-preview-*")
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

	manifest, err := readManifestFromArchive(archivePath)
	if err != nil {
		writeBridgeError(w, http.StatusBadRequest, "无法解析插件包清单："+err.Error())
		return
	}

	writeBridgeJSON(w, http.StatusOK, manifestPreview{
		ID:             manifest.ID,
		Name:           manifest.Name,
		Version:        manifest.Version,
		Summary:        manifest.Summary,
		AuthorName:     manifest.Author.Name,
		AuthorURL:      manifest.Author.URL,
		MinHostVersion: manifest.MinHostVersion,
		Permissions:    manifest.Permissions,
	})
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

	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, a.centerURL+"/api/plugins/catalog?pricing=free", nil)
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
	// 验签在下载之前完成：签名不过就不必浪费带宽，也避免「先下载再发现不可信」。
	// 公钥为空、缺签名、签名不符三种情况全部拒绝，不降级为「只校验摘要」。
	if err := verifyCatalogSignature(entry, a.centerPubKey); err != nil {
		a.writeInstallError(w, err)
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
		// 包内清单必须与用户点的目录条目一致，否则中心可借条目 id 安装任意包，
		// 或展示低权限条目、实装高权限插件。
		ExpectedID:          entry.ID,
		ExpectedVersion:     entry.Version,
		ExpectedPermissions: nonNil(entry.Permissions),
	})
	if err != nil {
		a.writeInstallError(w, err)
		return
	}
	a.restartRunningAfterInstall(r.Context(), installed.Manifest.ID, a.owner(r))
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
			if errors.Is(startErr, ErrPluginDisabled) {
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
			if errors.Is(err, ErrPluginDisabled) {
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
		// 特权能力只对官方插件开放：非官方插件即使在清单里声明并勾选，也不授予。
		if privilegedPermissions[permission] && !IsOfficial(item.State) {
			continue
		}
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