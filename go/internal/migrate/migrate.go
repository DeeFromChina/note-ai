// Package migrate 提供 schema 1 → 2 的一次性数据迁移逻辑。
//
// 迁移语义：先转换、逐条校验、全部通过后才归档原始文件，失败时原始文件保持不动，
// 不静默损坏数据。主程序启动时（ensureDataFormat）与独立的 note-ai-migrate 工具共用本包。
package migrate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"noteai/internal/dataformat"
	"noteai/internal/deepseek"
	"noteai/internal/model"
	"noteai/internal/store"
)

const (
	topicJSONSuffix = ".json"
	topicMDSuffix   = ".md"
)

// archiveDirName 与 store、dataformat 共用同一契约常量，避免迁移归档目录名漂移。
var archiveDirName = dataformat.ArchiveDirName

type legacyHeader struct {
	SessionID string
	Title     string
	User      string
	UpdatedAt string
	Pinned    *bool
}

// FileResult 单个旧格式会话文件的迁移结果。
type FileResult struct {
	File       string `json:"file"`
	SessionID  string `json:"session_id"`
	Owner      string `json:"owner"`
	Messages   int    `json:"messages"`
	Digest     string `json:"digest"`
	Pinned     bool   `json:"pinned"`
	MigratedAt string `json:"migrated_at"`
}

type manifest struct {
	Tool       string       `json:"tool"`
	Version    string       `json:"version"`
	Schema     int          `json:"schema"`
	MigratedAt string       `json:"migrated_at"`
	Files      []FileResult `json:"files"`
}

// TopicResult 单个旧格式主题文档的迁移结果。
type TopicResult struct {
	File      string `json:"file"`
	SessionID string `json:"session_id"`
	Owner     string `json:"owner"`
	Digest    string `json:"digest"`
}

// Options 迁移选项。
type Options struct {
	BatchSize int
}

// Result 迁移结果汇总。
type Result struct {
	SessionsMigrated int          `json:"sessions_migrated"`
	TopicsMigrated   int          `json:"topics_migrated"`
	SessionFailures  []string     `json:"session_failures,omitempty"`
	TopicFailures    []string     `json:"topic_failures,omitempty"`
	Files            []FileResult `json:"-"`
	Topics           []TopicResult `json:"-"`
}

// outcome 是 convertAll 的内部汇总，Run/DryRun 据此决定归档与返回。
type outcome struct {
	files           []FileResult
	topics          []TopicResult
	sessionFailures []string
	topicFailures   []string
}

func (o *outcome) hasFailures() bool {
	return len(o.sessionFailures) > 0 || len(o.topicFailures) > 0
}

func (o *outcome) result() *Result {
	return &Result{
		SessionsMigrated: len(o.files),
		TopicsMigrated:   len(o.topics),
		SessionFailures:  o.sessionFailures,
		TopicFailures:    o.topicFailures,
		Files:            o.files,
		Topics:           o.topics,
	}
}

// Run 执行完整迁移：检测 → 加锁 → 转换并校验 → 全部通过后归档 → 写 schema 标记。
// 数据已是当前 schema 时直接返回空结果；失败时原始文件保持不动并返回错误。
func Run(dataDir string, opts Options) (*Result, error) {
	batchSize := normalizeBatch(opts.BatchSize)

	if marker, ok := dataformat.Read(dataDir); ok && marker.Schema >= dataformat.CurrentSchema {
		return &Result{}, nil
	}

	release, err := acquireLock(dataDir)
	if err != nil {
		return nil, err
	}
	defer release()

	o, err := convertAll(dataDir, dataDir, batchSize)
	if err != nil {
		return nil, err
	}
	result := o.result()

	if o.hasFailures() {
		return result, fmt.Errorf("有 %d 个文件未通过转换或校验，原始文件保持不动", len(o.sessionFailures)+len(o.topicFailures))
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if len(o.files) > 0 {
		if err := archiveLegacy(dataDir, o.files, now); err != nil {
			return result, fmt.Errorf("归档原始文件失败（原始文件未删除）: %w", err)
		}
		if err := archiveTopics(dataDir, o.topics); err != nil {
			return result, fmt.Errorf("归档原始主题文件失败（原始文件未删除）: %w", err)
		}
	}

	if err := writeMarker(dataDir, now, len(o.files) > 0); err != nil {
		return result, fmt.Errorf("写入版本标记失败: %w", err)
	}

	return result, nil
}

// DryRun 只做转换与校验，写入临时目录，不改动真实数据目录。
func DryRun(dataDir string, opts Options) (*Result, error) {
	batchSize := normalizeBatch(opts.BatchSize)

	if marker, ok := dataformat.Read(dataDir); ok && marker.Schema >= dataformat.CurrentSchema {
		return &Result{}, nil
	}

	tmpDir, err := os.MkdirTemp("", "note-ai-migrate-dryrun-*")
	if err != nil {
		return nil, fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	o, err := convertAll(dataDir, tmpDir, batchSize)
	if err != nil {
		return nil, err
	}
	return o.result(), nil
}

// Purge 删除会话与主题的归档目录，需在确认迁移无误后执行。
// 返回是否真的删除了归档目录。
func Purge(dataDir string) (bool, error) {
	archiveDir := filepath.Join(dataDir, "sessions", archiveDirName)
	topicArchiveDir := filepath.Join(dataDir, "topics", archiveDirName)
	if _, err := os.Stat(archiveDir); err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("检查归档目录失败: %w", err)
	}
	if _, err := os.Stat(topicArchiveDir); err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("检查主题归档目录失败: %w", err)
	}

	_, sessionErr := os.Stat(archiveDir)
	_, topicErr := os.Stat(topicArchiveDir)
	sessionExists := !os.IsNotExist(sessionErr)
	topicExists := !os.IsNotExist(topicErr)
	if !sessionExists && !topicExists {
		return false, nil
	}

	for _, dir := range []string{archiveDir, topicArchiveDir} {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			return false, fmt.Errorf("删除归档目录失败: %w", err)
		}
	}
	return true, nil
}

func normalizeBatch(batchSize int) int {
	if batchSize <= 0 {
		return 200
	}
	return batchSize
}

func writeMarker(dataDir, migratedAt string, migrated bool) error {
	marker := dataformat.Marker{
		Schema:    dataformat.CurrentSchema,
		WrittenBy: dataformat.LegacyToolName + " " + dataformat.LegacyToolVersion,
	}
	if migrated {
		marker.MigratedAt = migratedAt
		marker.MigratedBy = dataformat.LegacyToolName + " " + dataformat.LegacyToolVersion
	}
	return dataformat.Write(dataDir, marker)
}

// convertAll 扫描 dataDir 的旧格式文件，转换写入 workDir 并逐条校验。
// 不归档、不写 marker，由 Run/DryRun 决定后续动作。
func convertAll(dataDir, workDir string, batchSize int) (*outcome, error) {
	legacyFiles, err := listLegacyFiles(dataDir)
	if err != nil {
		return nil, fmt.Errorf("扫描旧格式会话失败: %w", err)
	}

	o := &outcome{}
	if len(legacyFiles) == 0 {
		return o, nil
	}

	sessionStore, err := store.NewSessionStore(workDir)
	if err != nil {
		return nil, fmt.Errorf("初始化新格式存储失败: %w", err)
	}

	owner := resolveOwner(dataDir)

	for _, file := range legacyFiles {
		record, err := convertOne(sessionStore, file, batchSize, owner)
		if err != nil {
			o.sessionFailures = append(o.sessionFailures, fmt.Sprintf("%s: %v", filepath.Base(file), err))
			continue
		}
		o.files = append(o.files, record)
	}

	topicResults, topicFailed, err := migrateTopics(sessionStore, dataDir, workDir)
	if err != nil {
		return nil, fmt.Errorf("迁移主题文档失败: %w", err)
	}
	o.topics = topicResults
	o.topicFailures = topicFailed

	return o, nil
}

func acquireLock(dataDir string) (func(), error) {
	path := dataformat.LockPath(dataDir)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("检测到 %s，说明有迁移进程正在运行；请先关闭 note-ai，如确认无进程占用可手动删除该文件", path)
		}
		return nil, fmt.Errorf("创建锁文件失败: %w", err)
	}
	fmt.Fprintf(file, "pid=%d\nstarted=%s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
	_ = file.Close()
	return func() { _ = os.Remove(path) }, nil
}

func listLegacyFiles(dataDir string) ([]string, error) {
	sessionsDir := filepath.Join(dataDir, "sessions")
	entries, err := os.ReadDir(sessionsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
			continue
		}
		files = append(files, filepath.Join(sessionsDir, name))
	}
	sort.Strings(files)
	return files, nil
}

// resolveOwner 返回旧数据迁移后的归属账号（owner）。
// 优先使用激活 DeepSeek 账号的稳定 Identity，其次退回账号 fingerprint；
// 均不可得时返回空串，旧数据将落入 _local 目录。
func resolveOwner(dataDir string) string {
	credentials := deepseek.NewCredentialStore(dataDir)
	if identity := strings.TrimSpace(credentials.ActiveIdentity()); identity != "" {
		return identity
	}
	return credentials.ActiveKey()
}

func convertOne(sessionStore *store.SessionStore, file string, batchSize int, owner string) (FileResult, error) {
	fallbackID := strings.TrimSuffix(filepath.Base(file), ".json")

	header, err := scanLegacyHeader(file, fallbackID)
	if err != nil {
		return FileResult{}, err
	}
	valid, err := store.ValidateSessionID(header.SessionID)
	if err != nil {
		return FileResult{}, fmt.Errorf("会话 ID 非法: %w", err)
	}

	title := strings.TrimSpace(header.Title)
	owner = strings.TrimSpace(owner)
	updatedAt := strings.TrimSpace(header.UpdatedAt)
	patch := store.MetaPatch{Title: &title, Owner: &owner, UpdatedAt: &updatedAt}
	if header.Pinned != nil {
		pinned := *header.Pinned
		patch.Pinned = &pinned
	}

	if existing, ok := sessionStore.Meta(valid); ok {
		existingDigest, err := digestSession(sessionStore, valid)
		if err != nil {
			return FileResult{}, fmt.Errorf("读取已存在的会话失败: %w", err)
		}
		digest, count, err := streamLegacyDigest(file, valid)
		if err != nil {
			return FileResult{}, err
		}
		if existingDigest != digest || existing.MessageCount != count {
			return FileResult{}, fmt.Errorf("新格式中已存在同名会话 %s 且内容不同，请人工确认", valid)
		}
		return FileResult{
			File:       filepath.Base(file),
			SessionID:  valid,
			Owner:      existing.Owner,
			Messages:   count,
			Digest:     digest,
			Pinned:     existing.Pinned,
			MigratedAt: time.Now().UTC().Format(time.RFC3339),
		}, nil
	}

	count := 0
	createdAt := ""
	if err := streamLegacyMessages(file, valid, batchSize, func(batch []model.ChatMessage, first bool) error {
		if first {
			for _, message := range batch {
				if trimmed := strings.TrimSpace(message.CreatedAt); trimmed != "" {
					createdAt = trimmed
					break
				}
			}
			if createdAt != "" {
				patch.CreatedAt = &createdAt
			}
		}
		if _, err := sessionStore.Append(valid, batch, patch); err != nil {
			return err
		}
		count += len(batch)
		return nil
	}); err != nil {
		return FileResult{}, err
	}
	if count == 0 {
		if _, err := sessionStore.Append(valid, nil, patch); err != nil {
			return FileResult{}, fmt.Errorf("写入会话元数据失败: %w", err)
		}
	}

	digest, err := verifyOne(sessionStore, file, valid, owner, header, count)
	if err != nil {
		return FileResult{}, err
	}

	return FileResult{
		File:       filepath.Base(file),
		SessionID:  valid,
		Owner:      owner,
		Messages:   count,
		Digest:     digest,
		Pinned:     header.Pinned != nil && *header.Pinned,
		MigratedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func verifyOne(sessionStore *store.SessionStore, file, sessionID, owner string, header legacyHeader, wantCount int) (string, error) {
	meta, ok := sessionStore.Meta(sessionID)
	if !ok {
		return "", fmt.Errorf("校验失败: 新格式中找不到会话 %s", sessionID)
	}
	if meta.MessageCount != wantCount {
		return "", fmt.Errorf("校验失败: 消息数 %d != %d", meta.MessageCount, wantCount)
	}
	if meta.LastSeq != int64(wantCount) {
		return "", fmt.Errorf("校验失败: 序号总数 %d != %d", meta.LastSeq, wantCount)
	}

	wantTitle := strings.TrimSpace(header.Title)
	if strings.TrimSpace(meta.Title) != wantTitle {
		return "", fmt.Errorf("校验失败: 标题 %q != %q", meta.Title, wantTitle)
	}
	wantOwner := strings.TrimSpace(owner)
	if strings.TrimSpace(meta.Owner) != wantOwner {
		return "", fmt.Errorf("校验失败: 归属 %q != %q", meta.Owner, wantOwner)
	}
	wantUpdated := strings.TrimSpace(header.UpdatedAt)
	if wantUpdated != "" && strings.TrimSpace(meta.UpdatedAt) != wantUpdated {
		return "", fmt.Errorf("校验失败: 更新时间 %q != %q", meta.UpdatedAt, wantUpdated)
	}
	if header.Pinned != nil && meta.Pinned != *header.Pinned {
		return "", fmt.Errorf("校验失败: 置顶状态不一致")
	}

	wantDigest, wantDigestCount, err := streamLegacyDigest(file, sessionID)
	if err != nil {
		return "", fmt.Errorf("校验失败: 重新读取原始文件出错: %w", err)
	}
	if wantDigestCount != wantCount {
		return "", fmt.Errorf("校验失败: 原始文件消息数 %d != %d", wantDigestCount, wantCount)
	}
	gotDigest, err := digestSession(sessionStore, sessionID)
	if err != nil {
		return "", fmt.Errorf("校验失败: 读取新格式会话出错: %w", err)
	}
	if gotDigest != wantDigest {
		return "", fmt.Errorf("校验失败: 消息内容摘要不一致（存在数据损坏或顺序错乱）")
	}
	return gotDigest, nil
}

func digestSession(sessionStore *store.SessionStore, sessionID string) (string, error) {
	hasher := sha256.New()
	_, err := sessionStore.IterateMessages(sessionID, func(_ int, message model.ChatMessage) error {
		writeDigest(hasher, message)
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func writeDigest(hasher io.Writer, message model.ChatMessage) {
	_, _ = fmt.Fprintf(hasher, "%s\x00%s\x00%s\n", message.Role, message.Content, message.CreatedAt)
}

func scanLegacyHeader(file, fallbackID string) (legacyHeader, error) {
	handle, err := os.Open(file)
	if err != nil {
		return legacyHeader{}, err
	}
	defer func() { _ = handle.Close() }()

	decoder := json.NewDecoder(handle)
	decoder.UseNumber()

	header := legacyHeader{SessionID: fallbackID}
	if err := walkLegacyObject(decoder, func(key string) error {
		switch key {
		case "messages":
			return skipLegacyValue(decoder)
		case "session_id", "title", "user", "updated_at":
			var value string
			if err := decoder.Decode(&value); err != nil {
				return fmt.Errorf("解析字段 %s 失败: %w", key, err)
			}
			switch key {
			case "session_id":
				if trimmed := strings.TrimSpace(value); trimmed != "" {
					header.SessionID = trimmed
				}
			case "title":
				header.Title = value
			case "user":
				header.User = value
			case "updated_at":
				header.UpdatedAt = value
			}
			return nil
		case "pinned":
			var value bool
			if err := decoder.Decode(&value); err != nil {
				return fmt.Errorf("解析字段 pinned 失败: %w", err)
			}
			header.Pinned = &value
			return nil
		default:
			return skipLegacyValue(decoder)
		}
	}); err != nil {
		return legacyHeader{}, err
	}
	return header, nil
}

func streamLegacyMessages(file, sessionID string, batchSize int, emit func(batch []model.ChatMessage, first bool) error) error {
	handle, err := os.Open(file)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()

	decoder := json.NewDecoder(handle)
	decoder.UseNumber()

	batch := make([]model.ChatMessage, 0, batchSize)
	first := true
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := emit(batch, first); err != nil {
			return err
		}
		first = false
		batch = batch[:0]
		return nil
	}

	if err := walkLegacyObject(decoder, func(key string) error {
		if key != "messages" {
			return skipLegacyValue(decoder)
		}
		start, err := decoder.Token()
		if err != nil {
			return err
		}
		if delim, ok := start.(json.Delim); !ok || delim != '[' {
			return fmt.Errorf("messages 字段不是数组")
		}
		index := 0
		for decoder.More() {
			var message model.ChatMessage
			if err := decoder.Decode(&message); err != nil {
				return fmt.Errorf("解析第 %d 条消息失败: %w", index+1, err)
			}
			index++
			batch = append(batch, message)
			if len(batch) >= batchSize {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		_, err = decoder.Token()
		return err
	}); err != nil {
		return err
	}
	return flush()
}

func streamLegacyDigest(file, sessionID string) (string, int, error) {
	hasher := sha256.New()
	count := 0
	err := streamLegacyMessages(file, sessionID, 200, func(batch []model.ChatMessage, _ bool) error {
		for _, message := range batch {
			writeDigest(hasher, message)
			count++
		}
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hasher.Sum(nil)), count, nil
}

func walkLegacyObject(decoder *json.Decoder, handle func(key string) error) error {
	token, err := decoder.Token()
	if err != nil {
		return fmt.Errorf("读取 JSON 失败: %w", err)
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return fmt.Errorf("不是合法的会话 JSON 对象")
	}
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return err
		}
		key, ok := keyToken.(string)
		if !ok {
			return fmt.Errorf("非法的 JSON 键")
		}
		if err := handle(key); err != nil {
			return err
		}
	}
	_, err = decoder.Token()
	return err
}

func skipLegacyValue(decoder *json.Decoder) error {
	var raw json.RawMessage
	return decoder.Decode(&raw)
}

func archiveLegacy(dataDir string, results []FileResult, migratedAt string) error {
	sessionsDir := filepath.Join(dataDir, "sessions")
	archiveDir := filepath.Join(sessionsDir, archiveDirName)
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return err
	}

	for _, item := range results {
		source := filepath.Join(sessionsDir, item.File)
		target := filepath.Join(archiveDir, item.File)
		if _, err := os.Stat(source); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(source, target); err != nil {
			return err
		}
	}

	payload := manifest{
		Tool:       dataformat.LegacyToolName,
		Version:    dataformat.LegacyToolVersion,
		Schema:     dataformat.CurrentSchema,
		MigratedAt: migratedAt,
		Files:      results,
	}
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(archiveDir, "manifest.json"), encoded, 0o644)
}

func migrateTopics(sessionStore *store.SessionStore, dataDir, workDir string) ([]TopicResult, []string, error) {
	topicStore, err := store.NewTopicStore(workDir)
	if err != nil {
		return nil, nil, err
	}

	legacyDir := filepath.Join(dataDir, "topics")
	entries, err := os.ReadDir(legacyDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}

	results := make([]TopicResult, 0, len(entries))
	failed := make([]string, 0)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, topicJSONSuffix) {
			continue
		}
		sessionID := strings.TrimSuffix(name, topicJSONSuffix)
		valid, err := store.ValidateSessionID(sessionID)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: 会话 ID 非法: %v", name, err))
			continue
		}
		meta, ok := sessionStore.Meta(valid)
		if !ok {
			failed = append(failed, fmt.Sprintf("%s: 找不到对应会话 %s，无法确定归属账号", name, valid))
			continue
		}
		raw, err := os.ReadFile(filepath.Join(legacyDir, name))
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: 读取失败: %v", name, err))
			continue
		}
		var doc model.TopicDocument
		if err := json.Unmarshal(raw, &doc); err != nil {
			failed = append(failed, fmt.Sprintf("%s: 解析失败: %v", name, err))
			continue
		}

		_, _, err = topicStore.Save(meta.Owner, valid, doc)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: 写入新格式失败: %v", name, err))
			continue
		}

		loaded, err := topicStore.Load(meta.Owner, valid)
		if err != nil || loaded == nil {
			failed = append(failed, fmt.Sprintf("%s: 校验失败，新格式读取不到主题", name))
			continue
		}
		if loaded.Title != doc.Title || loaded.UpdatedAt != doc.UpdatedAt {
			failed = append(failed, fmt.Sprintf("%s: 校验失败，主题内容不一致", name))
			continue
		}

		results = append(results, TopicResult{
			File:      name,
			SessionID: valid,
			Owner:     meta.Owner,
			Digest:    topicDigest(raw),
		})

		mdName := sessionID + topicMDSuffix
		mdPath := filepath.Join(legacyDir, mdName)
		if _, err := os.Stat(mdPath); err != nil {
			continue
		}
		mdRaw, err := os.ReadFile(mdPath)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: 读取失败: %v", mdName, err))
			continue
		}
		newMDPath, err := topicStore.MarkdownPath(meta.Owner, valid)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: 解析新路径失败: %v", mdName, err))
			continue
		}
		if err := os.WriteFile(newMDPath, mdRaw, 0o644); err != nil {
			failed = append(failed, fmt.Sprintf("%s: 写入失败: %v", mdName, err))
		}
	}
	return results, failed, nil
}

func topicDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func archiveTopics(dataDir string, results []TopicResult) error {
	legacyDir := filepath.Join(dataDir, "topics")
	archiveDir := filepath.Join(legacyDir, archiveDirName)
	if len(results) == 0 {
		return nil
	}
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return err
	}
	for _, item := range results {
		for _, suffix := range []string{topicJSONSuffix, topicMDSuffix} {
			name := item.SessionID + suffix
			source := filepath.Join(legacyDir, name)
			target := filepath.Join(archiveDir, name)
			if _, err := os.Stat(source); err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return err
			}
			if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
				return err
			}
			if err := os.Rename(source, target); err != nil {
				return err
			}
		}
	}
	encoded, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(archiveDir, "manifest.json"), encoded, 0o644)
}