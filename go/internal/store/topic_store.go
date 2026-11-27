package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"noteai/internal/model"
)

type TopicStore struct {
	baseDir string
}

func NewTopicStore(dataDir string) (*TopicStore, error) {
	base := filepath.Join(dataDir, "topics")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, err
	}
	return &TopicStore{baseDir: base}, nil
}

func (t *TopicStore) jsonPath(sessionID string) (string, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return "", err
	}
	return filepath.Join(t.baseDir, valid+".json"), nil
}

func (t *TopicStore) mdPath(sessionID string) (string, error) {
	valid, err := ValidateSessionID(sessionID)
	if err != nil {
		return "", err
	}
	return filepath.Join(t.baseDir, valid+".md"), nil
}

func (t *TopicStore) Load(sessionID string) (*model.TopicDocument, error) {
	path, err := t.jsonPath(sessionID)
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

func (t *TopicStore) Save(sessionID string, doc model.TopicDocument) (string, string, error) {
	jsonPath, err := t.jsonPath(sessionID)
	if err != nil {
		return "", "", err
	}
	mdPath, err := t.mdPath(sessionID)
	if err != nil {
		return "", "", err
	}
	if err := writeJSON(jsonPath, doc); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(mdPath, []byte(RenderTopicMarkdown(doc)), 0o644); err != nil {
		return "", "", err
	}
	return jsonPath, mdPath, nil
}

func (t *TopicStore) MarkdownPath(sessionID string) (string, error) {
	return t.mdPath(sessionID)
}

func (t *TopicStore) Delete(sessionID string) error {
	jsonPath, err := t.jsonPath(sessionID)
	if err != nil {
		return err
	}
	mdPath, err := t.mdPath(sessionID)
	if err != nil {
		return err
	}
	for _, path := range []string{jsonPath, mdPath} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (t *TopicStore) ListSessionIDs() []string {
	entries, err := os.ReadDir(t.baseDir)
	if err != nil {
		return []string{}
	}
	type entry struct {
		id      string
		modTime int64
	}
	var list []entry
	for _, item := range entries {
		if item.IsDir() || !strings.HasSuffix(item.Name(), ".json") {
			continue
		}
		info, err := item.Info()
		if err != nil {
			continue
		}
		list = append(list, entry{id: strings.TrimSuffix(item.Name(), ".json"), modTime: info.ModTime().UnixNano()})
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
