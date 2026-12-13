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
)

// Trust 描述安装包的来源可信度，决定前端是否要给出「未知来源」告警。
const (
	// TrustVerified 表示包来自插件中心且校验和（以及配置了公钥时的签名）校验通过。
	TrustVerified = "verified"
	// TrustUnverified 表示包来自用户手填地址或本地文件，只保证结构合法，未验证来源。
	TrustUnverified = "unverified"
)

// InstallOptions 描述一次安装的来源信息。
// Owner 记录到安装态，保证插件不会被另一个用户接管；
// Source 与 Trust 让前端能区分「插件中心安装」和「任意地址安装」。
type InstallOptions struct {
	Owner  string
	Source string
	Trust  string
	// ExpectedSHA256 非空时校验安装包摘要，不匹配直接拒绝安装。
	ExpectedSHA256 string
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
	License            License        `json:"license"`
	LastError          string         `json:"last_error,omitempty"`
}

// License 记录授权状态。免费插件恒为 valid。
type License struct {
	Valid     bool   `json:"valid"`
	SKU       string `json:"sku,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
	TrialEnds string `json:"trial_ends_at,omitempty"`
}

func (l License) Active() bool {
	if !l.Valid {
		return false
	}
	if l.ExpiresAt == "" {
		return true
	}
	deadline, err := time.Parse(time.RFC3339, l.ExpiresAt)
	if err != nil {
		return true
	}
	return time.Now().UTC().Before(deadline)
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
		Trust:       opts.Trust,
		Enabled:     true,
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
		Settings:    manifest.DefaultSettings(),
		License:     defaultLicense(manifest),
	}
	if exists {
		state.Owner = existing.State.Owner
		state.InstalledAt = existing.State.InstalledAt
		state.Enabled = existing.State.Enabled
		state.GrantedPermissions = existing.State.GrantedPermissions
		state.License = existing.State.License
		for key, value := range existing.State.Settings {
			state.Settings[key] = value
		}
		// 升级时来源信息以本次为准，便于前端如实展示当前包的可信度。
		if opts.Source == "" {
			state.Source = existing.State.Source
		}
		if opts.Trust == "" {
			state.Trust = existing.State.Trust
		}
	} else {
		// 权限一律 opt-in：安装时不授予任何能力，由用户在授权确认页逐项勾选。
		state.GrantedPermissions = []string{}
	}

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

func (r *Registry) SetLicense(id string, license License) (Installed, error) {
	return r.update(id, func(state *State) {
		state.License = license
	})
}

func (r *Registry) SetPermissions(id string, permissions []string) (Installed, error) {
	return r.update(id, func(state *State) {
		// 保持空切片而非 nil，JSON 序列化时统一输出 []，前端无需区分 null 与空数组。
		state.GrantedPermissions = append(make([]string, 0, len(permissions)), permissions...)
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

func defaultLicense(manifest Manifest) License {
	if manifest.Pricing.Model == PricingFree || manifest.Activation.Type == ActivationNone {
		return License{Valid: true}
	}
	license := License{Valid: false, SKU: manifest.Pricing.SKU}
	if manifest.Pricing.TrialDays > 0 {
		license.Valid = true
		license.TrialEnds = time.Now().UTC().AddDate(0, 0, manifest.Pricing.TrialDays).Format(time.RFC3339)
		license.ExpiresAt = license.TrialEnds
	}
	return license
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
