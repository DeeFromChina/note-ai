package dataformat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	CurrentSchema  = 2
	MarkerFileName = ".data-version.json"
	LockFileName   = ".note-ai.lock"

	LegacyToolName    = "note-ai-migrate"
	LegacyToolVersion = "v0.2.0"
	LegacySchema      = 1
)

// 数据目录的磁盘布局名属于跨模块契约（store 读写、migrate 归档、dataformat 校验
// 都依赖它），集中在此处定义，避免各处字面量漂移。
const (
	SessionsDirName = "sessions"
	TopicsDirName   = "topics"
	ArticlesDirName = "articles"
	ArchiveDirName  = "_legacy"
)

func SessionsDir(dataDir string) string {
	return filepath.Join(dataDir, SessionsDirName)
}

func TopicsDir(dataDir string) string {
	return filepath.Join(dataDir, TopicsDirName)
}

func ArticlesDir(dataDir string) string {
	return filepath.Join(dataDir, ArticlesDirName)
}

type Marker struct {
	Schema     int    `json:"schema"`
	WrittenBy  string `json:"written_by"`
	MigratedAt string `json:"migrated_at,omitempty"`
	MigratedBy string `json:"migrated_by,omitempty"`
}

func MarkerPath(dataDir string) string {
	return filepath.Join(dataDir, MarkerFileName)
}

func LockPath(dataDir string) string {
	return filepath.Join(dataDir, LockFileName)
}

func Read(dataDir string) (Marker, bool) {
	raw, err := os.ReadFile(MarkerPath(dataDir))
	if err != nil {
		return Marker{}, false
	}
	var marker Marker
	if err := json.Unmarshal(raw, &marker); err != nil {
		return Marker{}, false
	}
	if marker.Schema <= 0 {
		return Marker{}, false
	}
	return marker, true
}

func Write(dataDir string, marker Marker) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return err
	}
	tmp := MarkerPath(dataDir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, MarkerPath(dataDir))
}

func EnsureCurrent(dataDir, writtenBy string) error {
	if _, ok := Read(dataDir); ok {
		return nil
	}
	return Write(dataDir, Marker{Schema: CurrentSchema, WrittenBy: writtenBy})
}

func HasLegacySessions(dataDir string) bool {
	entries, err := os.ReadDir(SessionsDir(dataDir))
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".json") {
			return true
		}
	}
	return false
}

func ToolFor(schema int) string {
	if schema <= LegacySchema {
		return LegacyToolName
	}
	return LegacyToolName
}

func Describe(schema int) string {
	if schema <= LegacySchema {
		return "schema 1（v0.2.0 及更早版本）"
	}
	return fmt.Sprintf("schema %d", schema)
}
