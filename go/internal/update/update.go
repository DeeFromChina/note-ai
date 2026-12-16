package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBaseURL = "https://api.github.com"
	releasePath    = "/repos/DeeFromChina/note-ai/releases/latest"

	// MinAutoUpdateVersion 是「可自动下载并安装更新」的最低版本。
	// 该版本对应 schema 1 时代起点（dataformat.LegacyToolVersion = v0.2.0），
	// 从它开始程序才具备 schema 标记与自动迁移机制。低于它的极旧构建缺少迁移能力，
	// 自动升级存在数据兼容风险，应提示用户手动下载安装。
	MinAutoUpdateVersion = "0.2.0"
)

type Status struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	HasUpdate bool   `json:"has_update"`
	// Outdated 表示当前版本过旧，缺少自动迁移机制，需用户手动下载安装。
	Outdated  bool   `json:"outdated"`
	URL       string `json:"url"`
	AssetURL  string `json:"asset_url"`
	AssetName string `json:"asset_name"`
}

type releaseInfo struct {
	TagName string         `json:"tag_name"`
	HTMLURL string         `json:"html_url"`
	Assets  []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type Checker struct {
	BaseURL string
	Client  *http.Client
}

func NewChecker() *Checker {
	return &Checker{
		BaseURL: defaultBaseURL,
		Client:  &http.Client{Timeout: 5 * time.Second},
	}
}

func (c *Checker) Status(ctx context.Context, current string) Status {
	current = strings.TrimSpace(current)
	// 过旧判定与在线检查无关：低于最低支持版本即视为无迁移机制的极旧构建。
	outdated := isNewer(MinAutoUpdateVersion, current)
	if !comparable(current) {
		return Status{Current: current, Outdated: outdated}
	}
	release, err := c.fetch(ctx)
	if err != nil {
		return Status{Current: current, Outdated: outdated}
	}
	latest := normalizeTag(release.TagName)
	if latest == "" {
		return Status{Current: current, Outdated: outdated}
	}
	assetURL, assetName := assetURL(release.Assets, runtime.GOARCH)
	return Status{
		Current:   current,
		Latest:    latest,
		HasUpdate: isNewer(latest, current),
		Outdated:  outdated,
		URL:       release.HTMLURL,
		AssetURL:  assetURL,
		AssetName: assetName,
	}
}

// assetURL 在 release assets 中匹配当前架构的 macOS 安装包下载地址。
func assetURL(assets []releaseAsset, goarch string) (string, string) {
	want := "NoteAI-macos-" + goarch + ".zip"
	for _, asset := range assets {
		if asset.Name == want && asset.BrowserDownloadURL != "" {
			return asset.BrowserDownloadURL, asset.Name
		}
	}
	return "", ""
}

func (c *Checker) fetch(ctx context.Context) (releaseInfo, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+releasePath, nil)
	if err != nil {
		return releaseInfo{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "note-ai-updater")

	response, err := c.client().Do(request)
	if err != nil {
		return releaseInfo{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return releaseInfo{}, fmt.Errorf("github release lookup failed with %d", response.StatusCode)
	}

	var info releaseInfo
	if err := json.NewDecoder(response.Body).Decode(&info); err != nil {
		return releaseInfo{}, err
	}
	if normalizeTag(info.TagName) == "" {
		return releaseInfo{}, fmt.Errorf("github release missing tag_name")
	}
	return info, nil
}

func (c *Checker) baseURL() string {
	if strings.TrimSpace(c.BaseURL) == "" {
		return defaultBaseURL
	}
	return strings.TrimRight(c.BaseURL, "/")
}

func (c *Checker) client() *http.Client {
	if c.Client == nil {
		return &http.Client{Timeout: 5 * time.Second}
	}
	return c.Client
}

func comparable(current string) bool {
	if current == "" || current == "dev" {
		return false
	}
	_, ok := parseVersion(current)
	return ok
}

func normalizeTag(tag string) string {
	trimmed := strings.TrimSpace(tag)
	trimmed = strings.TrimPrefix(trimmed, "v")
	trimmed = strings.TrimPrefix(trimmed, "V")
	if _, ok := parseVersion(trimmed); !ok {
		return ""
	}
	return trimmed
}

func isNewer(latest, current string) bool {
	latestParts, ok := parseVersion(latest)
	if !ok {
		return false
	}
	currentParts, ok := parseVersion(current)
	if !ok {
		return false
	}
	length := len(latestParts)
	if len(currentParts) > length {
		length = len(currentParts)
	}
	for index := 0; index < length; index++ {
		latestPart := 0
		if index < len(latestParts) {
			latestPart = latestParts[index]
		}
		currentPart := 0
		if index < len(currentParts) {
			currentPart = currentParts[index]
		}
		if latestPart != currentPart {
			return latestPart > currentPart
		}
	}
	return false
}

func parseVersion(raw string) ([]int, bool) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, "v")
	trimmed = strings.TrimPrefix(trimmed, "V")
	if trimmed == "" {
		return nil, false
	}
	if index := strings.IndexAny(trimmed, "-+"); index >= 0 {
		trimmed = trimmed[:index]
	}
	parts := strings.Split(trimmed, ".")
	numbers := make([]int, 0, len(parts))
	for _, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}
		numbers = append(numbers, number)
	}
	return numbers, true
}
