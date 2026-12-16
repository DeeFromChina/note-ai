package plugin

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"noteai/internal/dataformat"
)

const (
	manifestFileName = "plugin.json"
	stateFileName    = "state.json"
	binDirName       = "bin"
	webDirName       = "web"
	dataDirName      = "data"

	maxArchiveBytes = 256 << 20
)

var (
	ErrNotInstalled   = errors.New("plugin not installed")
	ErrAlreadyExists  = errors.New("plugin already installed")
	ErrUnsafeArchive  = errors.New("unsafe archive entry")
	ErrInvalidArchive = errors.New("invalid plugin archive")
	// ErrOwnerMismatch 表示该插件已被另一个用户安装，不允许跨用户接管其工作区数据。
	ErrOwnerMismatch = errors.New("plugin is owned by another user")
	// ErrChecksumMismatch 表示安装包摘要与预期不符，包可能在传输中被篡改。
	ErrChecksumMismatch = errors.New("plugin archive checksum mismatch")
	// ErrManifestIDMismatch 表示包内清单的 id 与插件中心目录条目的 id 不一致：
	// 用户点的条目与实际装上的插件不是同一个，必须拒绝，否则中心可借条目 id 安装任意包。
	ErrManifestIDMismatch = errors.New("plugin manifest id does not match catalog entry")
	// ErrManifestMismatch 表示包内清单的版本或权限与目录条目不一致，
	// 会让用户看到「中心展示的权限」与实际申请权限不符，因此同样拒绝安装。
	ErrManifestMismatch = errors.New("plugin manifest does not match catalog entry")
	// ErrPrivilegedPermission 表示白名单内的官方插件申请了白名单没有为它列出的特权能力。
	ErrPrivilegedPermission = errors.New("plugin declares a privileged permission outside its whitelist")
	// ErrStyleScope 表示插件样式表含全局作用域选择器，会越出插件根容器影响宿主界面。
	ErrStyleScope = errors.New("plugin stylesheet declares a global scope selector")
)

// Trust 描述安装包的来源可信度，决定前端是否要给出「未知来源」告警。
const (
	// TrustVerified 表示包来自插件中心且校验和（以及配置了公钥时的签名）校验通过。
	TrustVerified = "verified"
	// TrustUnverified 表示包来自用户手填地址或本地文件，只保证结构合法，未验证来源。
	TrustUnverified = "unverified"
	// TrustOfficial 表示该插件同时满足「内置官方白名单」与「来源 verified」两个条件，
	// 是宿主唯一认可的官方身份，可申请普通插件拿不到的特权能力。
	TrustOfficial = "official"
)

// officialPlugins 是编译期写死的官方插件白名单，键为插件 ID，值为该插件可申请的特权能力。
// 白名单只存在于宿主二进制内，插件包无法声明或修改自己是不是官方插件；
// 清单里伪造 official 字段不会生效，因为解析时根本没有对应字段。
var officialPlugins = map[string][]string{
	// 归纳插件：唯一被允许把归纳结果写回宿主主题文档的插件。
	"note-ai.topic-summary": {"topics.write"},
}

// privilegedPermissions 是只能由官方插件持有的特权能力。
// 普通插件即便在清单里声明并在授权页勾选，也不会被真正授予。
var privilegedPermissions = map[string]bool{
	"topics.write": true,
}

// IsOfficial 判断某个安装态是否具备官方身份。
// 判定只认安装时写入的 Trust，不看清单声明，避免插件自我提权。
func IsOfficial(state State) bool {
	return state.Trust == TrustOfficial
}

// officialPermissions 返回白名单插件被允许申请的特权能力集合；非官方插件返回 nil。
func officialPermissions(id string) []string {
	return officialPlugins[id]
}

// verifyCatalogMatch 校验包内清单与用户所点的目录条目是否同一个插件。
// 只校验调用方显式给出的期望值：自定义地址与本地安装没有目录条目，全部为空即跳过。
func verifyCatalogMatch(manifest Manifest, opts InstallOptions) error {
	if opts.ExpectedID != "" && manifest.ID != opts.ExpectedID {
		return fmt.Errorf("%w: catalog id %q, archive id %q", ErrManifestIDMismatch, opts.ExpectedID, manifest.ID)
	}
	if opts.ExpectedVersion != "" && manifest.Version != opts.ExpectedVersion {
		return fmt.Errorf("%w: catalog version %q, archive version %q", ErrManifestMismatch, opts.ExpectedVersion, manifest.Version)
	}
	if opts.ExpectedPermissions != nil && !samePermissionSet(opts.ExpectedPermissions, manifest.Permissions) {
		return fmt.Errorf("%w: catalog permissions %v, archive permissions %v", ErrManifestMismatch, opts.ExpectedPermissions, manifest.Permissions)
	}
	return nil
}

// verifyPrivilegedDeclarations 校验特权能力声明是否在白名单允许范围内。
// 白名单插件只能申请白名单为它列出的特权；非白名单插件声明任何特权都在这里被拒绝。
func verifyPrivilegedDeclarations(manifest Manifest) error {
	for _, permission := range manifest.Permissions {
		if !privilegedPermissions[permission] {
			continue
		}
		if !containsPermission(officialPlugins[manifest.ID], permission) {
			return fmt.Errorf("%w: %s declares %q", ErrPrivilegedPermission, manifest.ID, permission)
		}
	}
	return nil
}

// stripPrivilegedFor 只保留「该插件确实有权持有」的特权能力。
// 非官方插件清空全部特权；官方插件也只保留白名单为它列出的那几项。
func stripPrivilegedFor(id string, isOfficial bool, permissions []string) []string {
	kept := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		if privilegedPermissions[permission] {
			if !isOfficial || !containsPermission(officialPlugins[id], permission) {
				continue
			}
		}
		kept = append(kept, permission)
	}
	return kept
}

func containsPermission(permissions []string, target string) bool {
	for _, permission := range permissions {
		if permission == target {
			return true
		}
	}
	return false
}

// globalScopeSelectorPattern 匹配插件样式表里会越出插件根容器的选择器。
// 插件视图渲染在 #note-ai-panel-root 内，凡是直接选中 html / body / * / :root 的规则，
// 都可能改写宿主 chrome 的字号、颜色、边距乃至可见性，因此在安装期就拦下来。
var globalScopeSelectorPattern = regexp.MustCompile(`(?m)^\s*(?:@[^\n{]*)?\s*(?:html|body|\*|:root)\s*[,{:]`)

// verifyStyleScope 在安装期检查插件声明的每个样式表，含全局作用域选择器则拒绝安装。
// 前端已用 @scope 与宿主 !important 做运行时兜底，这里再加一道安装期闸门，
// 让「会污染宿主的包」根本进不来，而不是等到渲染时靠兜底盖住。
func verifyStyleScope(manifest Manifest, stageDir string) error {
	for _, view := range manifest.Contributes.Views {
		for _, style := range view.Styles {
			path := filepath.Join(stageDir, filepath.FromSlash(style))
			content, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("%w: stylesheet %s missing", ErrInvalidArchive, style)
			}
			if match := globalScopeSelectorPattern.Find(content); match != nil {
				selector := strings.TrimSpace(string(match))
				return fmt.Errorf("%w: %s in %s", ErrStyleScope, selector, style)
			}
		}
	}
	return nil
}

// samePermissionSet 比较两组权限是否等价：顺序与重复不影响判定。
func samePermissionSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]int, len(a))
	for _, permission := range a {
		set[permission]++
	}
	for _, permission := range b {
		set[permission]--
		if set[permission] < 0 {
			return false
		}
	}
	return true
}

// resolveTrust 把「安装来源的可信度」与「插件是否在白名单内」合并成最终身份：
// 只有来源 verified 且 ID 命中白名单，才升级为 official；
// 其余一律保持调用方给出的原始可信度（verified / unverified）。
func resolveTrust(pluginID, sourceTrust string) string {
	if sourceTrust != TrustVerified {
		return sourceTrust
	}
	if _, ok := officialPlugins[pluginID]; !ok {
		return TrustVerified
	}
	return TrustOfficial
}

// InstallOptions 描述一次安装的来源信息。
// Owner 记录到安装态，保证插件不会被另一个用户接管；
// Source 与 Trust 让前端能区分「插件中心安装」和「任意地址安装」。
type InstallOptions struct {
	Owner  string
	Source string
	Trust  string
	// ExpectedSHA256 非空时校验安装包摘要，不匹配直接拒绝安装。
	ExpectedSHA256 string
	// ExpectedID 非空时校验包内清单的 id：用户点的目录条目与真正装上的插件
	// 必须是同一个，否则中心可以借条目 id 安装任意包。
	ExpectedID string
	// ExpectedVersion 非空时校验包内清单的版本与目录条目一致。
	ExpectedVersion string
	// ExpectedPermissions 非 nil 时校验包内清单申请的权限与目录条目一致，
	// 避免中心展示的权限与实际申请权限不符。
	ExpectedPermissions []string
}

// State 是宿主侧保存的插件安装态，存放在插件工作区（workspaces/<id>/state.json），
// 与插件包（plugins/<id>）分离：升级或重装只替换包内容，用户设置、授权与数据都不会丢。
type State struct {
	ID                 string         `json:"id"`
	Owner              string         `json:"owner,omitempty"`
	Source             string         `json:"source,omitempty"`
	Trust              string         `json:"trust,omitempty"`
	Enabled            bool           `json:"enabled"`
	InstalledAt        string         `json:"installed_at"`
	UpdatedAt          string         `json:"updated_at"`
	GrantedPermissions []string       `json:"granted_permissions"`
	Settings           map[string]any `json:"settings"`
	LastError          string         `json:"last_error,omitempty"`
}

// Installed 是清单 + 安装态的组合视图。
// RootDir 是插件包目录（只读，可整体替换）；WorkspaceDir 是插件工作区（可读写）。
type Installed struct {
	Manifest     Manifest
	State        State
	RootDir      string
	WorkspaceDir string
}

// DataDir 返回插件唯一被允许持久化用户数据的目录。
// 它位于插件工作区内部，与插件包目录分离，因此升级插件不会影响用户数据。
func (i Installed) DataDir() string {
	return filepath.Join(i.WorkspaceDir, dataDirName)
}

func (i Installed) WebDir() string {
	return filepath.Join(i.RootDir, webDirName)
}

func (i Installed) Settings() map[string]any {
	values := i.Manifest.DefaultSettings()
	for key, value := range i.State.Settings {
		values[key] = value
	}
	return values
}

func (i Installed) HasPermission(permission string) bool {
	for _, granted := range i.State.GrantedPermissions {
		if granted == permission {
			return true
		}
	}
	return false
}

// Registry 管理插件包与插件工作区两条路径：
// baseDir 是插件包根（plugins/），可被整体替换；workspaceDir 是工作区根（workspaces/），
// 存放安装态与用户数据，二者分离是「插件只能操作自己工作区」这一约束的物理基础。
type Registry struct {
	baseDir      string
	workspaceDir string
	mu           sync.RWMutex
	items        map[string]*Installed
}

func NewRegistry(dataDir string) (*Registry, error) {
	base := dataformat.PluginsDir(dataDir)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	workspaces := dataformat.WorkspacesDir(dataDir)
	if err := os.MkdirAll(workspaces, 0o755); err != nil {
		return nil, err
	}
	registry := &Registry{baseDir: base, workspaceDir: workspaces, items: map[string]*Installed{}}
	if err := registry.scan(); err != nil {
		return nil, err
	}
	return registry, nil
}

func (r *Registry) BaseDir() string {
	return r.baseDir
}

func (r *Registry) WorkspaceBaseDir() string {
	return r.workspaceDir
}

func (r *Registry) workspacePath(id string) string {
	return filepath.Join(r.workspaceDir, id)
}

func (r *Registry) scan() error {
	entries, err := os.ReadDir(r.baseDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		item, err := r.load(entry.Name())
		if err != nil {
			continue
		}
		r.items[item.Manifest.ID] = item
	}
	return nil
}

func (r *Registry) load(id string) (*Installed, error) {
	root := filepath.Join(r.baseDir, id)
	raw, err := os.ReadFile(filepath.Join(root, manifestFileName))
	if err != nil {
		return nil, err
	}
	manifest, err := ParseManifest(raw)
	if err != nil {
		return nil, err
	}
	workspace := r.workspacePath(id)
	// 安装态一律从工作区读取。旧版本把 state.json 写在插件包目录里，
	// 这里兼容迁移一次，把历史安装态搬进工作区，避免用户升级后丢授权。
	statePath := filepath.Join(workspace, stateFileName)
	legacyStatePath := filepath.Join(root, stateFileName)
	if _, err := os.Stat(statePath); err != nil {
		if legacy, legacyErr := os.ReadFile(legacyStatePath); legacyErr == nil {
			if mkErr := os.MkdirAll(workspace, 0o755); mkErr == nil {
				if writeErr := os.WriteFile(statePath, legacy, 0o600); writeErr == nil {
					_ = os.Remove(legacyStatePath)
				}
			}
		}
	}
	state := State{ID: manifest.ID, Enabled: true, Settings: map[string]any{}}
	if stateRaw, err := os.ReadFile(statePath); err == nil {
		var loaded State
		if json.Unmarshal(stateRaw, &loaded) == nil {
			if loaded.Settings == nil {
				loaded.Settings = map[string]any{}
			}
			state = loaded
		}
	}
	return &Installed{Manifest: manifest, State: state, RootDir: root, WorkspaceDir: workspace}, nil
}

func (r *Registry) List() []Installed {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Installed, 0, len(r.items))
	for _, item := range r.items {
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Manifest.ID < out[j].Manifest.ID })
	return out
}

func (r *Registry) Get(id string) (Installed, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	item, ok := r.items[id]
	if !ok {
		return Installed{}, ErrNotInstalled
	}
	return *item, nil
}

// Install 安装或升级插件包。opts 描述来源与信任信息；
// 安装态一律落在工作区，插件包单独落在 plugins/<id>，两者互不影响。
func (r *Registry) Install(archivePath string, opts InstallOptions) (Installed, error) {
	if err := os.MkdirAll(r.baseDir, 0o755); err != nil {
		return Installed{}, err
	}
	if err := verifyArchiveDigest(archivePath, opts.ExpectedSHA256); err != nil {
		return Installed{}, err
	}
	stageDir, err := os.MkdirTemp(r.baseDir, ".staging-*")
	if err != nil {
		return Installed{}, err
	}
	defer os.RemoveAll(stageDir)

	if err := extractArchive(archivePath, stageDir); err != nil {
		return Installed{}, err
	}

	manifestRaw, err := os.ReadFile(filepath.Join(stageDir, manifestFileName))
	if err != nil {
		return Installed{}, fmt.Errorf("%w: %s missing", ErrInvalidArchive, manifestFileName)
	}
	manifest, err := ParseManifest(manifestRaw)
	if err != nil {
		return Installed{}, err
	}

	// 包内清单必须与用户点的目录条目是同一个插件：id、版本、权限三者一致，
	// 否则中心可以拿一个条目把任意包塞进来，或展示低权限、实装高权限。
	if err := verifyCatalogMatch(manifest, opts); err != nil {
		return Installed{}, err
	}
	// 特权能力只对白名单里为该插件明确列出的项开放，越权声明在安装前就拒绝，
	// 而不是等到授权环节再静默丢弃——那样用户会以为自己申请成功了。
	if err := verifyPrivilegedDeclarations(manifest); err != nil {
		return Installed{}, err
	}
	// 插件样式若含全局作用域选择器，渲染时会越出插件根容器改写宿主界面，
	// 在安装期就拒绝，避免用户装上之后才发现宿主外观被改。
	if err := verifyStyleScope(manifest, stageDir); err != nil {
		return Installed{}, err
	}

	entry := manifest.BinaryEntry(runtime.GOOS, runtime.GOARCH)
	if _, err := os.Stat(filepath.Join(stageDir, filepath.FromSlash(entry))); err != nil {
		return Installed{}, fmt.Errorf("%w: binary %s missing", ErrInvalidArchive, entry)
	}

	target := filepath.Join(r.baseDir, manifest.ID)
	workspace := r.workspacePath(manifest.ID)
	r.mu.Lock()
	defer r.mu.Unlock()

	existing, exists := r.items[manifest.ID]
	// 同一个插件只属于安装它的用户：换了 owner 就是换了数据归属，必须拒绝，
	// 否则第二个用户能读到第一个用户的工作区数据。
	if exists && existing.State.Owner != "" && opts.Owner != "" && existing.State.Owner != opts.Owner {
		return Installed{}, ErrOwnerMismatch
	}
	state := State{
		ID:          manifest.ID,
		Owner:       opts.Owner,
		Source:      opts.Source,
		Trust:       resolveTrust(manifest.ID, opts.Trust),
		Enabled:     true,
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
		Settings:    manifest.DefaultSettings(),
	}
	if exists {
		state.Owner = existing.State.Owner
		state.InstalledAt = existing.State.InstalledAt
		state.Enabled = existing.State.Enabled
		state.GrantedPermissions = existing.State.GrantedPermissions
		for key, value := range existing.State.Settings {
			state.Settings[key] = value
		}
		// 升级时来源信息以本次为准，便于前端如实展示当前包的可信度。
		if opts.Source == "" {
			state.Source = existing.State.Source
		}
		if opts.Trust == "" {
			state.Trust = resolveTrust(manifest.ID, existing.State.Trust)
		}
	} else {
		// 权限一律 opt-in：安装时不授予任何能力，由用户在授权确认页逐项勾选。
		state.GrantedPermissions = []string{}
	}

	// 特权能力按插件粒度回收：非官方插件不得持有任何特权，
	// 官方插件也只能持有白名单为它列出的那几项，避免「曾经官方过」留下永久后门。
	state.GrantedPermissions = stripPrivilegedFor(manifest.ID, IsOfficial(state), state.GrantedPermissions)

	// 旧版本把用户数据放在插件包内（plugins/<id>/data），替换插件包前先把它挪到工作区，
	// 否则 os.RemoveAll 会把用户数据一起删掉。
	legacyData := filepath.Join(target, dataDirName)
	if info, statErr := os.Stat(legacyData); statErr == nil && info.IsDir() {
		if err := os.MkdirAll(workspace, 0o755); err != nil {
			return Installed{}, err
		}
		if err := moveTree(legacyData, filepath.Join(workspace, dataDirName)); err != nil {
			return Installed{}, err
		}
	}

	if err := os.RemoveAll(target); err != nil {
		return Installed{}, err
	}
	if err := os.Rename(stageDir, target); err != nil {
		return Installed{}, err
	}
	if err := os.MkdirAll(filepath.Join(workspace, dataDirName), 0o755); err != nil {
		return Installed{}, err
	}

	installed := &Installed{Manifest: manifest, State: state, RootDir: target, WorkspaceDir: workspace}
	if err := writeState(workspace, state); err != nil {
		return Installed{}, err
	}
	r.items[manifest.ID] = installed
	return *installed, nil
}

// Uninstall 卸载插件。插件包（plugins/<id>）总是被删除；
// 工作区（workspaces/<id>，含用户数据与安装态）默认保留，只有 purgeData=true 才一并删除。
// 这样用户误卸载后重装，数据还在。
func (r *Registry) Uninstall(id string, purgeData bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok {
		return ErrNotInstalled
	}
	if err := os.RemoveAll(item.RootDir); err != nil {
		return err
	}
	if purgeData {
		if err := os.RemoveAll(item.WorkspaceDir); err != nil {
			return err
		}
	}
	delete(r.items, id)
	return nil
}

func (r *Registry) SetEnabled(id string, enabled bool) (Installed, error) {
	return r.update(id, func(state *State) {
		state.Enabled = enabled
	})
}

func (r *Registry) UpdateSettings(id string, values map[string]any) (Installed, error) {
	return r.update(id, func(state *State) {
		if state.Settings == nil {
			state.Settings = map[string]any{}
		}
		for key, value := range values {
			state.Settings[key] = value
		}
	})
}

func (r *Registry) SetPermissions(id string, permissions []string) (Installed, error) {
	return r.update(id, func(state *State) {
		// 保持空切片而非 nil，JSON 序列化时统一输出 []，前端无需区分 null 与空数组。
		granted := append(make([]string, 0, len(permissions)), permissions...)
		// 特权能力按插件粒度过滤：授权页可选不代表能生效。
		granted = stripPrivilegedFor(state.ID, IsOfficial(*state), granted)
		state.GrantedPermissions = granted
	})
}

func (r *Registry) MarkError(id, message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok {
		return
	}
	item.State.LastError = message
	_ = writeState(item.WorkspaceDir, item.State)
}

func (r *Registry) update(id string, mutate func(*State)) (Installed, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok {
		return Installed{}, ErrNotInstalled
	}
	mutate(&item.State)
	item.State.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := writeState(item.WorkspaceDir, item.State); err != nil {
		return Installed{}, err
	}
	return *item, nil
}

func writeState(dir string, state State) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	// 0600：安装态含用户授权与设置，属于用户本地状态，只允许本用户读取。
	return os.WriteFile(filepath.Join(dir, stateFileName), raw, 0o600)
}

// verifyArchiveDigest 校验安装包 SHA256。expected 为空表示调用方不要求校验
// （例如用户从本地文件安装）；非空时摘要不符一律拒绝，防止包在传输中被替换。
func verifyArchiveDigest(archivePath, expected string) error {
	want := strings.ToLower(strings.TrimSpace(expected))
	if want == "" {
		return nil
	}
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != want {
		return ErrChecksumMismatch
	}
	return nil
}

// ArchiveSHA256 返回安装包摘要，供插件中心比对签名清单。
func ArchiveSHA256(archivePath string) (string, error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// readManifestFromArchive 只读取并解析插件包根目录的 plugin.json，不展开整个包。
// 与 extractArchive 的区别是：这里不落盘其它文件，供上传预览这种「只看清单」的场景用。
func readManifestFromArchive(archivePath string) (Manifest, error) {
	info, err := os.Stat(archivePath)
	if err != nil {
		return Manifest{}, err
	}
	if info.Size() > maxArchiveBytes {
		return Manifest{}, fmt.Errorf("%w: archive exceeds %d bytes", ErrInvalidArchive, maxArchiveBytes)
	}
	header := make([]byte, 4)
	file, err := os.Open(archivePath)
	if err != nil {
		return Manifest{}, err
	}
	_, readErr := file.Read(header)
	_ = file.Close()
	if readErr != nil && readErr != io.EOF {
		return Manifest{}, readErr
	}
	if len(header) >= 2 && string(header[:2]) == "PK" {
		return readManifestFromZip(archivePath)
	}
	return readManifestFromTarGz(archivePath)
}

func readManifestFromZip(archivePath string) (Manifest, error) {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrInvalidArchive, err)
	}
	defer reader.Close()
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if filepath.Clean(entry.Name) != manifestFileName {
			continue
		}
		rc, err := entry.Open()
		if err != nil {
			return Manifest{}, fmt.Errorf("%w: %v", ErrInvalidArchive, err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(rc, 1<<20))
		rc.Close()
		if readErr != nil {
			return Manifest{}, fmt.Errorf("%w: %v", ErrInvalidArchive, readErr)
		}
		return ParseManifest(raw)
	}
	return Manifest{}, fmt.Errorf("%w: %s missing", ErrInvalidArchive, manifestFileName)
}

func readManifestFromTarGz(archivePath string) (Manifest, error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return Manifest{}, err
	}
	defer file.Close()
	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrInvalidArchive, err)
	}
	defer gzipReader.Close()
	tarReader := tar.NewReader(gzipReader)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Manifest{}, fmt.Errorf("%w: %v", ErrInvalidArchive, err)
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		if filepath.Clean(header.Name) != manifestFileName {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(tarReader, 1<<20))
		if readErr != nil {
			return Manifest{}, fmt.Errorf("%w: %v", ErrInvalidArchive, readErr)
		}
		return ParseManifest(raw)
	}
	return Manifest{}, fmt.Errorf("%w: %s missing", ErrInvalidArchive, manifestFileName)
}

func extractArchive(archivePath, destDir string) error {
	info, err := os.Stat(archivePath)
	if err != nil {
		return err
	}
	if info.Size() > maxArchiveBytes {
		return fmt.Errorf("%w: archive exceeds %d bytes", ErrInvalidArchive, maxArchiveBytes)
	}
	header := make([]byte, 4)
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	_, readErr := file.Read(header)
	_ = file.Close()
	if readErr != nil && readErr != io.EOF {
		return readErr
	}
	if len(header) >= 4 && string(header[:2]) == "PK" {
		return extractZip(archivePath, destDir)
	}
	return extractTarGz(archivePath, destDir)
}

func extractZip(archivePath, destDir string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidArchive, err)
	}
	defer reader.Close()
	for _, entry := range reader.File {
		target, err := safeJoin(destDir, entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		source, err := entry.Open()
		if err != nil {
			return err
		}
		mode := entry.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		if err := writeFileFromReader(target, source, mode); err != nil {
			source.Close()
			return err
		}
		source.Close()
	}
	return nil
}

func extractTarGz(archivePath, destDir string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidArchive, err)
	}
	defer gzipReader.Close()
	reader := tar.NewReader(gzipReader)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidArchive, err)
		}
		target, err := safeJoin(destDir, header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(header.Mode).Perm()
			if mode == 0 {
				mode = 0o644
			}
			if err := writeFileFromReader(target, reader, mode); err != nil {
				return err
			}
		default:
			continue
		}
	}
}

func writeFileFromReader(target string, reader io.Reader, mode os.FileMode) error {
	file, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := io.Copy(file, reader); err != nil {
		return err
	}
	return file.Close()
}

func safeJoin(baseDir, name string) (string, error) {
	cleaned := filepath.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	if cleaned == "/" {
		return "", fmt.Errorf("%w: empty entry name", ErrUnsafeArchive)
	}
	target := filepath.Join(baseDir, filepath.FromSlash(cleaned))
	relative, err := filepath.Rel(baseDir, target)
	if err != nil || strings.HasPrefix(relative, "..") {
		return "", fmt.Errorf("%w: %s", ErrUnsafeArchive, name)
	}
	return target, nil
}

// moveTree 把 source 目录内容搬迁到 dest（dest 可已存在）。
// 优先整目录 rename，跨设备时退化为复制 + 删除。
func moveTree(source, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if err := os.Rename(source, dest); err == nil {
		return nil
	}
	if err := copyTree(source, dest); err != nil {
		return err
	}
	return os.RemoveAll(source)
}

func copyTree(source, dest string) error {
	return filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, relative)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, info.Mode().Perm())
	})
}