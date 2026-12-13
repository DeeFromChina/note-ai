package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const SchemaV1 = "note-ai.plugin/v1"

const (
	KindSidecar = "sidecar"

	TransportUnix = "unix"
	TransportTCP  = "tcp"

	ProtocolHTTP = "http"

	PricingFree         = "free"
	PricingPaid         = "paid"
	PricingSubscription = "subscription"
	PricingOneTime      = "one_time"

	ActivationLicense = "license"
	ActivationNone    = "none"

	MountSideNav = "side-nav"
	MountPanel   = "panel"
	MountCommand = "command"
)

var pluginIDPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,62})[a-z0-9]$`)

// supportedPermissions 是宿主对外声明的全部插件能力，每一项都必须在
// bridge.go 中有对应端点且被 requirePermission 校验；声明了却没有端点，
// 会出现「能勾选、勾了不生效」的空权限，属于安全缺口。
var supportedPermissions = map[string]bool{
	"sessions.read": true,
	"llm.complete":  true,
	"llm.models":    true,
	"host.info":     true,
}

var (
	ErrInvalidManifest     = errors.New("invalid plugin manifest")
	ErrUnsupportedKind     = errors.New("unsupported plugin kind")
	ErrUnsupportedSchema   = errors.New("unsupported manifest schema")
	ErrHostVersionTooLow   = errors.New("host version too low for plugin")
	ErrUnknownPermission   = errors.New("unknown permission")
	ErrMissingRuntimeEntry = errors.New("runtime.entry is required")
	ErrMissingViews        = errors.New("contributes.views[].entry is required")
)

type Author struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

type Pricing struct {
	Model     string `json:"model"`
	Currency  string `json:"currency,omitempty"`
	Amount    int    `json:"amount,omitempty"`
	SKU       string `json:"sku,omitempty"`
	TrialDays int    `json:"trial_days,omitempty"`
}

type Activation struct {
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

type Runtime struct {
	Protocol     string `json:"protocol"`
	Transport    string `json:"transport"`
	Entry        string `json:"entry"`
	HealthPath   string `json:"health_path"`
	ManifestPath string `json:"manifest_path"`
}

type View struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Icon     string   `json:"icon"`
	Entry    string   `json:"entry"`
	Styles   []string `json:"styles,omitempty"`
	Mount    string   `json:"mount"`
	Requires []string `json:"requires,omitempty"`
}

type Command struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type Setting struct {
	Key     string `json:"key"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Default any    `json:"default"`
	Min     *int   `json:"min,omitempty"`
	Max     *int   `json:"max,omitempty"`
}

type Contributes struct {
	Views    []View    `json:"views"`
	Commands []Command `json:"commands"`
	Settings []Setting `json:"settings"`
}

type Manifest struct {
	Schema         string      `json:"schema"`
	ID             string      `json:"id"`
	Name           string      `json:"name"`
	Version        string      `json:"version"`
	Summary        string      `json:"summary"`
	Author         Author      `json:"author"`
	License        string      `json:"license"`
	Kind           string      `json:"kind"`
	MinHostVersion string      `json:"min_host_version"`
	Permissions    []string    `json:"permissions"`
	Pricing        Pricing     `json:"pricing"`
	Activation     Activation  `json:"activation"`
	Runtime        Runtime     `json:"runtime"`
	Contributes    Contributes `json:"contributes"`
}

func ParseManifest(raw []byte) (Manifest, error) {
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	if err := manifest.Normalize(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func (m Manifest) Clone() Manifest {
	out := m
	out.Permissions = append([]string(nil), m.Permissions...)
	out.Contributes.Views = append([]View(nil), m.Contributes.Views...)
	out.Contributes.Commands = append([]Command(nil), m.Contributes.Commands...)
	out.Contributes.Settings = append([]Setting(nil), m.Contributes.Settings...)
	return out
}

func (m *Manifest) Normalize() error {
	if strings.TrimSpace(m.Schema) == "" {
		m.Schema = SchemaV1
	}
	if m.Schema != SchemaV1 {
		return fmt.Errorf("%w: %s", ErrUnsupportedSchema, m.Schema)
	}
	m.ID = strings.TrimSpace(m.ID)
	if !pluginIDPattern.MatchString(m.ID) {
		return fmt.Errorf("%w: id %q does not match %s", ErrInvalidManifest, m.ID, pluginIDPattern.String())
	}
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidManifest)
	}
	m.Version = strings.TrimSpace(m.Version)
	if m.Version == "" {
		return fmt.Errorf("%w: version is required", ErrInvalidManifest)
	}
	m.Kind = strings.TrimSpace(m.Kind)
	if m.Kind == "" {
		m.Kind = KindSidecar
	}
	if m.Kind != KindSidecar {
		return fmt.Errorf("%w: %s", ErrUnsupportedKind, m.Kind)
	}
	m.Runtime.Protocol = strings.TrimSpace(m.Runtime.Protocol)
	if m.Runtime.Protocol == "" {
		m.Runtime.Protocol = ProtocolHTTP
	}
	if m.Runtime.Protocol != ProtocolHTTP {
		return fmt.Errorf("%w: runtime.protocol %q", ErrInvalidManifest, m.Runtime.Protocol)
	}
	m.Runtime.Transport = strings.TrimSpace(m.Runtime.Transport)
	if m.Runtime.Transport == "" {
		m.Runtime.Transport = TransportUnix
	}
	if m.Runtime.Transport != TransportUnix && m.Runtime.Transport != TransportTCP {
		return fmt.Errorf("%w: runtime.transport %q", ErrInvalidManifest, m.Runtime.Transport)
	}
	m.Runtime.Entry = strings.TrimSpace(m.Runtime.Entry)
	if m.Runtime.Entry == "" {
		return ErrMissingRuntimeEntry
	}
	if m.Runtime.HealthPath == "" {
		m.Runtime.HealthPath = "/healthz"
	}
	if m.Runtime.ManifestPath == "" {
		m.Runtime.ManifestPath = "/manifest"
	}
	if m.Pricing.Model == "" {
		m.Pricing.Model = PricingFree
	}
	if m.Activation.Type == "" {
		if m.Pricing.Model == PricingFree {
			m.Activation.Type = ActivationNone
		} else {
			m.Activation.Type = ActivationLicense
		}
	}

	normalized := make([]string, 0, len(m.Permissions))
	for _, permission := range m.Permissions {
		key := strings.TrimSpace(permission)
		if key == "" {
			continue
		}
		if !supportedPermissions[key] {
			return fmt.Errorf("%w: %s", ErrUnknownPermission, key)
		}
		normalized = append(normalized, key)
	}
	m.Permissions = normalized

	views := make([]View, 0, len(m.Contributes.Views))
	for _, view := range m.Contributes.Views {
		view.ID = strings.TrimSpace(view.ID)
		view.Title = strings.TrimSpace(view.Title)
		view.Entry = strings.TrimSpace(view.Entry)
		if view.ID == "" || view.Title == "" || view.Entry == "" {
			return ErrMissingViews
		}
		if view.Mount == "" {
			view.Mount = MountSideNav
		}
		if view.Mount != MountSideNav && view.Mount != MountPanel && view.Mount != MountCommand {
			return fmt.Errorf("%w: view.mount %q", ErrInvalidManifest, view.Mount)
		}
		views = append(views, view)
	}
	m.Contributes.Views = views

	commands := make([]Command, 0, len(m.Contributes.Commands))
	for _, command := range m.Contributes.Commands {
		command.ID = strings.TrimSpace(command.ID)
		command.Title = strings.TrimSpace(command.Title)
		if command.ID == "" || command.Title == "" {
			continue
		}
		commands = append(commands, command)
	}
	m.Contributes.Commands = commands

	settings := make([]Setting, 0, len(m.Contributes.Settings))
	for _, setting := range m.Contributes.Settings {
		setting.Key = strings.TrimSpace(setting.Key)
		if setting.Key == "" {
			continue
		}
		settings = append(settings, setting)
	}
	m.Contributes.Settings = settings

	return nil
}

func (m Manifest) CheckHostVersion(hostVersion string) error {
	required := strings.TrimSpace(m.MinHostVersion)
	if required == "" {
		return nil
	}
	// 本地源码构建的版本号为 dev，语义上是最新代码，不应被插件的版本下限拦住。
	host := strings.TrimSpace(hostVersion)
	if host == "" || host == "dev" {
		return nil
	}
	if CompareVersions(host, required) < 0 {
		return fmt.Errorf("%w: requires >= %s, host is %s", ErrHostVersionTooLow, required, host)
	}
	return nil
}

func (m Manifest) DefaultSettings() map[string]any {
	values := make(map[string]any, len(m.Contributes.Settings))
	for _, setting := range m.Contributes.Settings {
		if setting.Default == nil {
			continue
		}
		values[setting.Key] = setting.Default
	}
	return values
}

func (m Manifest) BinaryEntry(goos, goarch string) string {
	entry := m.Runtime.Entry
	entry = strings.ReplaceAll(entry, "${os}", goos)
	entry = strings.ReplaceAll(entry, "${arch}", goarch)
	return entry
}

// CompareVersions 按数字段比较语义化版本，返回 -1 / 0 / 1。
func CompareVersions(a, b string) int {
	left := splitVersion(a)
	right := splitVersion(b)
	length := len(left)
	if len(right) > length {
		length = len(right)
	}
	for i := 0; i < length; i++ {
		var lv, rv int
		if i < len(left) {
			lv = left[i]
		}
		if i < len(right) {
			rv = right[i]
		}
		if lv != rv {
			if lv < rv {
				return -1
			}
			return 1
		}
	}
	return 0
}

func splitVersion(value string) []int {
	trimmed := strings.TrimSpace(value)
	trimmed = strings.TrimPrefix(trimmed, "v")
	parts := strings.SplitN(trimmed, "-", 2)
	segments := strings.Split(parts[0], ".")
	out := make([]int, 0, len(segments))
	for _, segment := range segments {
		number := 0
		for _, r := range segment {
			if r < '0' || r > '9' {
				break
			}
			number = number*10 + int(r-'0')
		}
		out = append(out, number)
	}
	return out
}

func parseVersionStrict(value string) ([]int, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, false
	}
	segments := strings.Split(trimmed, ".")
	out := make([]int, 0, len(segments))
	for _, segment := range segments {
		number, err := strconv.Atoi(segment)
		if err != nil {
			return nil, false
		}
		out = append(out, number)
	}
	return out, true
}