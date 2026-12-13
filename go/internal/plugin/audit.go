package plugin

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const auditFileName = "plugin-audit.jsonl"

// AuditEntry 是一条插件能力审计记录：授权变更与能力调用都写这里，
// 让用户能在插件中心查到「谁在什么时候被授予了什么、又用了多少次」。
type AuditEntry struct {
	At         string `json:"at"`
	PluginID   string `json:"plugin_id"`
	Action     string `json:"action"`
	Permission string `json:"permission,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

const (
	AuditActionGrant  = "grant"
	AuditActionRevoke = "revoke"
	AuditActionCall   = "call"
)

// AuditLog 以 JSONL 追加写入数据目录，读取时按时间倒序返回。
// 追加写保证单条记录失败不会破坏既有历史，也便于外部工具直接消费。
type AuditLog struct {
	path string
	mu   sync.Mutex
}

func NewAuditLog(dataDir string) *AuditLog {
	return &AuditLog{path: filepath.Join(dataDir, auditFileName)}
}

// Record 追加一条审计记录。失败不返回错误：审计是旁路，
// 不能因为磁盘问题让插件授权或调用本身失败。
func (l *AuditLog) Record(entry AuditEntry) {
	if l == nil {
		return
	}
	if entry.At == "" {
		entry.At = time.Now().UTC().Format(time.RFC3339)
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return
	}
	file, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(raw, '\n'))
}

// List 返回指定插件的审计记录（pluginID 为空时返回全部），按时间倒序取前 limit 条。
func (l *AuditLog) List(pluginID string, limit int) []AuditEntry {
	if l == nil {
		return []AuditEntry{}
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	file, err := os.Open(l.path)
	if err != nil {
		return []AuditEntry{}
	}
	defer file.Close()

	entries := make([]AuditEntry, 0, limit)
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var entry AuditEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		if pluginID != "" && entry.PluginID != pluginID {
			continue
		}
		entries = append(entries, entry)
		if len(entries) > limit {
			entries = entries[1:]
		}
	}
	for left, right := 0, len(entries)-1; left < right; left, right = left+1, right-1 {
		entries[left], entries[right] = entries[right], entries[left]
	}
	return entries
}

// Counts 统计某插件各权限的调用次数。一次扫描完成全部统计，
// 避免按权限逐个读文件；不设上限，保证用量展示是真实累计值。
func (l *AuditLog) Counts(pluginID string) map[string]int {
	out := map[string]int{}
	if l == nil {
		return out
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	file, err := os.Open(l.path)
	if err != nil {
		return out
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var entry AuditEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		if entry.Action != AuditActionCall || entry.PluginID != pluginID || entry.Permission == "" {
			continue
		}
		out[entry.Permission]++
	}
	return out
}