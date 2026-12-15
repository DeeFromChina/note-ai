package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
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

type migratedFile struct {
	File       string `json:"file"`
	SessionID  string `json:"session_id"`
	Owner      string `json:"owner"`
	Messages   int    `json:"messages"`
	Digest     string `json:"digest"`
	Pinned     bool   `json:"pinned"`
	MigratedAt string `json:"migrated_at"`
}

type manifest struct {
	Tool       string         `json:"tool"`
	Version    string         `json:"version"`
	Schema     int            `json:"schema"`
	MigratedAt string         `json:"migrated_at"`
	Files      []migratedFile `json:"files"`
}

func main() {
	dataFlag := flag.String("data", "data", "数据目录，需与 note-ai 使用的一致")
	dryRun := flag.Bool("dry-run", false, "只做转换与校验，不改动真实数据目录")
	purge := flag.Bool("purge", false, "确认迁移无误后，删除归档目录 sessions/_legacy")
	batchSize := flag.Int("batch", 200, "每批写入的消息条数，控制内存占用")
	flag.Parse()

	abs, err := filepath.Abs(*dataFlag)
	if err != nil {
		exitf("解析数据目录失败: %v", err)
	}

	fmt.Printf("%s %s\n", dataformat.LegacyToolName, dataformat.LegacyToolVersion)
	fmt.Printf("数据目录: %s\n", abs)

	if *purge {
		runPurge(abs)
		return
	}

	if *batchSize <= 0 {
		exitf("batch 必须大于 0")
	}

	if marker, ok := dataformat.Read(abs); ok && marker.Schema >= dataformat.CurrentSchema {
		fmt.Printf("当前数据已经是 schema %d，无需迁移。\n", marker.Schema)
		return
	}

	release, err := acquireLock(abs)
	if err != nil {
		exitf("%v", err)
	}
	defer release()

	legacyFiles, err := listLegacyFiles(abs)
	if err != nil {
		exitf("扫描旧格式会话失败: %v", err)
	}
	if len(legacyFiles) == 0 {
		if !*dryRun {
			if err := dataformat.Write(abs, dataformat.Marker{
				Schema:    dataformat.CurrentSchema,
				WrittenBy: dataformat.LegacyToolName + " " + dataformat.LegacyToolVersion,
			}); err != nil {
				exitf("写入版本标记失败: %v", err)
			}
		}
		fmt.Println("没有发现 schema 1 的旧会话文件，已标记为 schema 2。")
		return
	}

	fmt.Printf("发现 %d 个旧格式会话文件，开始转换（batch=%d）\n", len(legacyFiles), *batchSize)

	workDir := abs
	cleanup := func() {}
	if *dryRun {
		tmpDir, err := os.MkdirTemp("", "note-ai-migrate-dryrun-*")
		if err != nil {
			exitf("创建临时目录失败: %v", err)
		}
		workDir = tmpDir
		cleanup = func() { _ = os.RemoveAll(tmpDir) }
		fmt.Printf("dry-run：转换结果写入临时目录 %s，校验后自动清理\n", tmpDir)
	}
	defer cleanup()

	sessionStore, err := store.NewSessionStore(workDir)
	if err != nil {
		exitf("初始化新格式存储失败: %v", err)
	}

	owner := resolveOwner(abs)

	results := make([]migratedFile, 0, len(legacyFiles))
	failed := make([]string, 0)
	for _, file := range legacyFiles {
		record, err := convertOne(sessionStore, file, *batchSize, owner)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", filepath.Base(file), err))
			fmt.Printf("  [失败] %s: %v\n", filepath.Base(file), err)
			continue
		}
		results = append(results, record)
		fmt.Printf("  [通过] %s -> %s（%d 条消息）\n", filepath.Base(file), record.SessionID, record.Messages)
	}

	if len(failed) > 0 {
		fmt.Printf("\n有 %d 个文件未通过转换或校验，原始文件保持不动。\n", len(failed))
		for _, item := range failed {
			fmt.Printf("  - %s\n", item)
		}
		os.Exit(1)
	}

	topicResults, topicFailed, err := migrateTopics(sessionStore, abs, workDir)
	if err != nil {
		exitf("迁移主题文档失败: %v", err)
	}
	if len(topicFailed) > 0 {
		fmt.Printf("\n有 %d 个主题文档未通过转换或校验，原始文件保持不动。\n", len(topicFailed))
		for _, item := range topicFailed {
			fmt.Printf("  - %s\n", item)
		}
		os.Exit(1)
	}
	fmt.Printf("主题文档：%d 个已迁移并校验通过\n", len(topicResults))

	if *dryRun {
		fmt.Printf("\ndry-run 完成：%d 个会话、%d 个主题文档全部转换并校验通过，真实数据未做任何改动。\n",
			len(results), len(topicResults))
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if err := archiveLegacy(abs, results, now); err != nil {
		exitf("归档原始文件失败（原始文件未删除）: %v", err)
	}
	if err := archiveTopics(abs, topicResults); err != nil {
		exitf("归档原始主题文件失败（原始文件未删除）: %v", err)
	}

	if err := dataformat.Write(abs, dataformat.Marker{
		Schema:     dataformat.CurrentSchema,
		WrittenBy:  dataformat.LegacyToolName + " " + dataformat.LegacyToolVersion,
		MigratedAt: now,
		MigratedBy: dataformat.LegacyToolName + " " + dataformat.LegacyToolVersion,
	}); err != nil {
		exitf("写入版本标记失败: %v", err)
	}

	fmt.Printf("\n迁移完成：%d 个会话、%d 个主题文档已转换为 schema %d。\n",
		len(results), len(topicResults), dataformat.CurrentSchema)
	fmt.Printf("原始文件已归档到 %s 与 %s，确认无误后可执行 %s -purge 删除。\n",
		filepath.Join(abs, "sessions", archiveDirName),
		filepath.Join(abs, "topics", archiveDirName),
		dataformat.LegacyToolName)
}

func exitf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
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

func convertOne(sessionStore *store.SessionStore, file string, batchSize int, owner string) (migratedFile, error) {
	fallbackID := strings.TrimSuffix(filepath.Base(file), ".json")

	header, err := scanLegacyHeader(file, fallbackID)
	if err != nil {
		return migratedFile{}, err
	}
	valid, err := store.ValidateSessionID(header.SessionID)
	if err != nil {
		return migratedFile{}, fmt.Errorf("会话 ID 非法: %w", err)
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
			return migratedFile{}, fmt.Errorf("读取已存在的会话失败: %w", err)
		}
		digest, count, err := streamLegacyDigest(file, valid)
		if err != nil {
			return migratedFile{}, err
		}
		if existingDigest != digest || existing.MessageCount != count {
			return migratedFile{}, fmt.Errorf("新格式中已存在同名会话 %s 且内容不同，请人工确认", valid)
		}
		return migratedFile{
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
		return migratedFile{}, err
	}
	if count == 0 {
		if _, err := sessionStore.Append(valid, nil, patch); err != nil {
			return migratedFile{}, fmt.Errorf("写入会话元数据失败: %w", err)
		}
	}

	digest, err := verifyOne(sessionStore, file, valid, owner, header, count)
	if err != nil {
		return migratedFile{}, err
	}

	return migratedFile{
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

func archiveLegacy(dataDir string, results []migratedFile, migratedAt string) error {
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

type migratedTopic struct {
	File      string `json:"file"`
	SessionID string `json:"session_id"`
	Owner     string `json:"owner"`
	Digest    string `json:"digest"`
}

func migrateTopics(sessionStore *store.SessionStore, dataDir, workDir string) ([]migratedTopic, []string, error) {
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

	results := make([]migratedTopic, 0, len(entries))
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

		results = append(results, migratedTopic{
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

func archiveTopics(dataDir string, results []migratedTopic) error {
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

func runPurge(dataDir string) {
	archiveDir := filepath.Join(dataDir, "sessions", archiveDirName)
	topicArchiveDir := filepath.Join(dataDir, "topics", archiveDirName)
	if _, err := os.Stat(archiveDir); err != nil && !os.IsNotExist(err) {
		exitf("检查归档目录失败: %v", err)
	}
	if _, err := os.Stat(topicArchiveDir); err != nil && !os.IsNotExist(err) {
		exitf("检查主题归档目录失败: %v", err)
	}
	if _, err := os.Stat(archiveDir); os.IsNotExist(err) {
		if _, err := os.Stat(topicArchiveDir); os.IsNotExist(err) {
			fmt.Println("没有可删除的归档目录，无需处理。")
			return
		}
	}
	for _, dir := range []string{archiveDir, topicArchiveDir} {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			exitf("删除归档目录失败: %v", err)
		}
		fmt.Printf("已删除归档目录 %s\n", dir)
	}
}