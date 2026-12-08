package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"noteai/internal/dataformat"
	"noteai/internal/model"
)

const (
	topicJSONSuffix = ".json"
	topicMDSuffix   = ".md"
)

type TopicStore struct {
	baseDir string
	cacheMu sync.RWMutex
	cache   map[string]string
}

func NewTopicStore(dataDir string) (*TopicStore, error) {
	base := dataformat.TopicsDir(dataDir)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	return &TopicStore{baseDir: base, cache: map[string]string{}}, nil
}

func topicFile(dir, sessionID, suffix string) string {
	return filepath.Join(dir, sessionID+suffix)
}

func topicExists(dir, sessionID string) bool {
	info, err := os.Stat(topicFile(dir, sessionID, topicJSONSuffix))
	return err == nil && !info.IsDir()
}

func topicCacheKey(owner, sessionID string) string {
	if owner == "" {
		return ""
	}
	return ownerDirName(owner) + "\x00" + sessionID
}

func (t *TopicStore) cacheGet(owner, sessionID string) (string, bool) {
	key := topicCacheKey(owner, sessionID)
	if key == "" {
		return "", false
	}
	t.cacheMu.RLock()
	defer t.cacheMu.RUnlock()
	dir, ok := t.cache[key]
	return dir, ok
}

func (t *TopicStore) cachePut(owner, sessionID, dir string) {
	key := topicCacheKey(owner, sessionID)
	if key == "" {
		return
	}
	t.cacheMu.Lock()
	defer t.cacheMu.Unlock()
	t.cache[key] = dir
}

func (t *TopicStore) cacheDrop(owner, sessionID string) {
	key := topicCacheKey(owner, sessionID)
	if key == "" {
		return
	}
	t.cacheMu.Lock()
	defer t.cacheMu.Unlock()
	delete(t.cache, key)
}

func (t *TopicStore) resolveDir(sessionID, owner string) (string, bool) {
	if dir, ok := t.cacheGet(owner, sessionID); ok {
		if topicExists(dir, sessionID) {
			return dir, true
		}
		t.cacheDrop(owner, sessionID)
	}
	if owner != "" {
		candidates := []string{filepath.Join(t.baseDir, ownerDirName(owner))}
		if ownerDirName(owner) != LegacyOwnerDir {
			candidates = append(candidates, filepath.Join(t.baseDir, LegacyOwnerDir))
		}
		for _, candidate := range candidates {
			if !topicExists(candidate, sessionID) {
				continue
			}
			t.cachePut(owner, sessionID, candidate)
			return candidate, true
		}
		return "", false
	}
	entries, err := os.ReadDir(t.baseDir)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == dataformat.ArchiveDirName {
			continue
		}
		candidate := filepath.Join(t.baseDir, name)
		if !topicExists(candidate, sessionID) {
			continue
		}
		t.cachePut(owner, sessionID, candidate)
		return candidate, true
	}
	return "", false
}

func (t *TopicStore) dirFor(sessionID, owner string, create bool) (string, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return "", err
	}
	if dir, ok := t.resolveDir(valid, owner); ok {
		return dir, nil
	}
	dir := filepath.Join(t.baseDir, ownerDirName(owner))
	if create {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func (t *TopicStore) jsonPath(sessionID, owner string, create bool) (string, error) {
	dir, err := t.dirFor(sessionID, owner, create)
	if err != nil {
		return "", err
	}
	valid, _ := ValidateSessionID(sessionID)
	return topicFile(dir, valid, topicJSONSuffix), nil
}

func (t *TopicStore) mdPath(sessionID, owner string, create bool) (string, error) {
	dir, err := t.dirFor(sessionID, owner, create)
	if err != nil {
		return "", err
	}
	valid, _ := ValidateSessionID(sessionID)
	return topicFile(dir, valid, topicMDSuffix), nil
}

func (t *TopicStore) Load(owner, sessionID string) (*model.TopicDocument, error) {
	path, err := t.jsonPath(sessionID, owner, false)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var doc model.TopicDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	doc.KeyPoints = model.ToStringList(doc.KeyPoints)
	doc.DiscussedPoints = model.ToStringList(doc.DiscussedPoints)
	doc.OpenQuestions = model.ToStringList(doc.OpenQuestions)
	doc.NextSteps = model.ToStringList(doc.NextSteps)
	return &doc, nil
}

func (t *TopicStore) Save(owner, sessionID string, doc model.TopicDocument) (string, string, error) {
	jsonPath, err := t.jsonPath(sessionID, owner, true)
	if err != nil {
		return "", "", err
	}
	mdPath, err := t.mdPath(sessionID, owner, true)
	if err != nil {
		return "", "", err
	}
	if err := writeJSON(jsonPath, doc); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(mdPath, []byte(RenderTopicMarkdown(doc)), 0o644); err != nil {
		return "", "", err
	}
	valid, _ := ValidateSessionID(sessionID)
	t.cachePut(owner, valid, filepath.Dir(jsonPath))
	return jsonPath, mdPath, nil
}

func (t *TopicStore) MarkdownPath(owner, sessionID string) (string, error) {
	return t.mdPath(sessionID, owner, false)
}

func (t *TopicStore) Delete(owner, sessionID string) error {
	jsonPath, err := t.jsonPath(sessionID, owner, false)
	if err != nil {
		return err
	}
	mdPath, err := t.mdPath(sessionID, owner, false)
	if err != nil {
		return err
	}
	for _, path := range []string{jsonPath, mdPath} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if valid, err := ValidateSessionID(sessionID); err == nil {
		t.cacheDrop(owner, valid)
	}
	return nil
}

func (t *TopicStore) ListSessionIDs(owner string) []string {
	owner = strings.TrimSpace(owner)
	var dirs []string
	if owner != "" {
		dirs = append(dirs, filepath.Join(t.baseDir, ownerDirName(owner)))
		if ownerDirName(owner) != LegacyOwnerDir {
			dirs = append(dirs, filepath.Join(t.baseDir, LegacyOwnerDir))
		}
	} else {
		entries, err := os.ReadDir(t.baseDir)
		if err != nil {
			return []string{}
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == dataformat.ArchiveDirName {
				continue
			}
			dirs = append(dirs, filepath.Join(t.baseDir, name))
		}
	}

	seen := map[string]bool{}
	type entry struct {
		id      string
		modTime int64
	}
	var list []entry
	for _, ownerDir := range dirs {
		items, err := os.ReadDir(ownerDir)
		if err != nil {
			continue
		}
		for _, item := range items {
			if item.IsDir() || !strings.HasSuffix(item.Name(), topicJSONSuffix) {
				continue
			}
			id := strings.TrimSuffix(item.Name(), topicJSONSuffix)
			if seen[id] {
				continue
			}
			info, err := item.Info()
			if err != nil {
				continue
			}
			seen[id] = true
			list = append(list, entry{id: id, modTime: info.ModTime().UnixNano()})
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].modTime != list[j].modTime {
			return list[i].modTime > list[j].modTime
		}
		return list[i].id < list[j].id
	})
	ids := make([]string, 0, len(list))
	for _, item := range list {
		ids = append(ids, item.id)
	}
	return ids
}

func RenderTopicMarkdown(doc model.TopicDocument) string {
	overview := doc.Overview
	if overview == "" {
		overview = "暂无概览"
	}
	sections := []string{
		"# " + doc.Title,
		"",
		fmt.Sprintf("> 最后更新: %s", doc.UpdatedAt),
		fmt.Sprintf("> 累计轮次: %d", doc.Turns),
		"",
		"## 主题概览",
		overview,
		"",
		"## 讨论目录",
		renderOutline(doc.Outline, 0, ""),
		"",
		"## 核心观点",
		renderBullets(doc.KeyPoints),
		"",
		"## 已讨论内容",
		renderBullets(doc.DiscussedPoints),
		"",
		"## 待深入问题",
		renderBullets(doc.OpenQuestions),
		"",
		"## 下一步建议",
		renderBullets(doc.NextSteps),
		"",
	}
	return strings.Join(sections, "\n")
}

func renderBullets(items []string) string {
	if len(items) == 0 {
		return "- 暂无"
	}
	lines := make([]string, 0, len(items))
	for _, item := range items {
		lines = append(lines, "- "+item)
	}
	return strings.Join(lines, "\n")
}

func renderOutline(nodes []model.OutlineNode, depth int, prefix string) string {
	if len(nodes) == 0 {
		return "- 暂无"
	}
	var lines []string
	for index, node := range nodes {
		currentPrefix := fmt.Sprintf("%d", index+1)
		if prefix != "" {
			currentPrefix = fmt.Sprintf("%s.%d", prefix, index+1)
		}
		indent := strings.Repeat("  ", depth)
		suffix := ""
		if node.Status != "" {
			suffix = fmt.Sprintf("（%s）", node.Status)
		}
		lines = append(lines, fmt.Sprintf("%s%s. %s%s", indent, currentPrefix, node.Title, suffix))
		if node.Summary != "" {
			lines = append(lines, fmt.Sprintf("%s   - %s", indent, node.Summary))
		}
		if len(node.Children) > 0 {
			lines = append(lines, renderOutline(node.Children, depth+1, currentPrefix))
		}
	}
	return strings.Join(lines, "\n")
}
