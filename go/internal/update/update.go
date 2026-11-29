package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBaseURL = "https://api.github.com"
	releasePath    = "/repos/DeeFromChina/note-ai/releases/latest"
)

type Status struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	HasUpdate bool   `json:"has_update"`
	URL       string `json:"url"`
}

type releaseInfo struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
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
	if !comparable(current) {
		return Status{Current: current}
	}
	release, err := c.fetch(ctx)
	if err != nil {
		return Status{Current: current}
	}
	latest := normalizeTag(release.TagName)
	if latest == "" {
		return Status{Current: current}
	}
	return Status{
		Current:   current,
		Latest:    latest,
		HasUpdate: isNewer(latest, current),
		URL:       release.HTMLURL,
	}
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
