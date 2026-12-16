package migrate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"noteai/internal/dataformat"
	"noteai/internal/deepseek"
	"noteai/internal/model"
	"noteai/internal/store"
)

type legacySessionFixture struct {
	SessionID string              `json:"session_id"`
	Title     string              `json:"title"`
	User      string              `json:"user"`
	UpdatedAt string              `json:"updated_at"`
	Pinned    bool                `json:"pinned"`
	Messages  []model.ChatMessage `json:"messages"`
}

func writeLegacyFixture(t *testing.T, dataDir, fileName string, fixture legacySessionFixture) string {
	t.Helper()
	sessionsDir := filepath.Join(dataDir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatalf("create sessions dir: %v", err)
	}
	raw, err := json.Marshal(fixture)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	path := filepath.Join(sessionsDir, fileName)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}

func TestConvertOneStreamsMessagesAndVerifies(t *testing.T) {
	dataDir := t.TempDir()
	legacy := legacySessionFixture{
		SessionID: "legacy-session",
		Title:     "旧会话标题",
		User:      "local",
		UpdatedAt: "2026-11-20T08:00:00+00:00",
		Pinned:    true,
		Messages: []model.ChatMessage{
			{Role: "user", Content: "第一条问题", CreatedAt: "2026-11-20T07:59:00+00:00"},
			{Role: "assistant", Content: "第一条回答", CreatedAt: "2026-11-20T08:00:00+00:00"},
		},
	}
	path := writeLegacyFixture(t, dataDir, "legacy-session.json", legacy)

	sessionStore, err := store.NewSessionStore(dataDir)
	if err != nil {
		t.Fatalf("new session store: %v", err)
	}

	record, err := convertOne(sessionStore, path, 1, "deepseek-owner")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if record.SessionID != "legacy-session" || record.Messages != 2 {
		t.Fatalf("unexpected record: %+v", record)
	}

	meta, ok := sessionStore.Meta("legacy-session")
	if !ok {
		t.Fatal("migrated session missing meta")
	}
	if meta.Title != legacy.Title || meta.Owner != "deepseek-owner" {
		t.Fatalf("meta mismatch: %+v", meta)
	}
	if !meta.Pinned {
		t.Fatal("pinned flag lost during migration")
	}
	if meta.LastSeq != 2 || meta.MessageCount != 2 {
		t.Fatalf("unexpected counters: %+v", meta)
	}
	if meta.CreatedAt != "2026-11-20T07:59:00+00:00" {
		t.Fatalf("created_at should come from first message, got %q", meta.CreatedAt)
	}
	if meta.UpdatedAt != legacy.UpdatedAt {
		t.Fatalf("updated_at should come from legacy header, got %q", meta.UpdatedAt)
	}

	messages := sessionStore.Load("legacy-session")
	if len(messages) != 2 {
		t.Fatalf("messages: got %d want 2", len(messages))
	}
	if messages[0].Content != "第一条问题" || messages[1].Content != "第一条回答" {
		t.Fatalf("message content mismatch: %+v", messages)
	}
}

func TestConvertOneIsIdempotentWhenContentMatches(t *testing.T) {
	dataDir := t.TempDir()
	legacy := legacySessionFixture{
		SessionID: "repeat-session",
		Title:     "重复迁移",
		User:      "local",
		Messages: []model.ChatMessage{
			{Role: "user", Content: "问题", CreatedAt: "2026-11-20T07:59:00+00:00"},
			{Role: "assistant", Content: "回答", CreatedAt: "2026-11-20T08:00:00+00:00"},
		},
	}
	path := writeLegacyFixture(t, dataDir, "repeat-session.json", legacy)

	sessionStore, err := store.NewSessionStore(dataDir)
	if err != nil {
		t.Fatalf("new session store: %v", err)
	}

	if _, err := convertOne(sessionStore, path, 200, "local"); err != nil {
		t.Fatalf("first convert: %v", err)
	}
	if _, err := convertOne(sessionStore, path, 200, "local"); err != nil {
		t.Fatalf("second convert should be idempotent: %v", err)
	}
	if count := sessionStore.MessageCount("repeat-session"); count != 2 {
		t.Fatalf("duplicate append detected: %d messages", count)
	}
}

func TestConvertOneDetectsConflictingExistingSession(t *testing.T) {
	dataDir := t.TempDir()
	legacy := legacySessionFixture{
		SessionID: "conflict-session",
		Title:     "冲突",
		User:      "local",
		Messages: []model.ChatMessage{
			{Role: "user", Content: "原始问题", CreatedAt: "2026-11-20T07:59:00+00:00"},
		},
	}
	path := writeLegacyFixture(t, dataDir, "conflict-session.json", legacy)

	sessionStore, err := store.NewSessionStore(dataDir)
	if err != nil {
		t.Fatalf("new session store: %v", err)
	}
	if _, err := sessionStore.Append("conflict-session", []model.ChatMessage{
		{Role: "user", Content: "不同的内容", CreatedAt: "2026-11-20T09:00:00+00:00"},
	}, store.MetaPatch{}); err != nil {
		t.Fatalf("seed conflict: %v", err)
	}

	if _, err := convertOne(sessionStore, path, 200, "local"); err == nil {
		t.Fatal("expected conflict error when content differs")
	}
}

func TestConvertOneHandlesMessagesBeforeSessionID(t *testing.T) {
	dataDir := t.TempDir()
	sessionsDir := filepath.Join(dataDir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatalf("create sessions dir: %v", err)
	}

	raw := []byte(`{"messages":[{"role":"user","content":"先出现的问题","created_at":"2026-11-20T07:59:00+00:00"}],"session_id":"late-id","title":"字段顺序不同","user":"local"}`)
	path := filepath.Join(sessionsDir, "unordered.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	sessionStore, err := store.NewSessionStore(dataDir)
	if err != nil {
		t.Fatalf("new session store: %v", err)
	}

	record, err := convertOne(sessionStore, path, 200, "local")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if record.SessionID != "late-id" {
		t.Fatalf("session id resolved to %q, want late-id", record.SessionID)
	}
	if sessionStore.MessageCount("late-id") != 1 {
		t.Fatalf("message not migrated under late-id")
	}
}

func TestArchiveLegacyMovesOriginalsAndWritesManifest(t *testing.T) {
	dataDir := t.TempDir()
	legacy := legacySessionFixture{
		SessionID: "archive-session",
		Title:     "归档",
		User:      "local",
		Messages: []model.ChatMessage{
			{Role: "user", Content: "问题", CreatedAt: "2026-11-20T07:59:00+00:00"},
		},
	}
	path := writeLegacyFixture(t, dataDir, "archive-session.json", legacy)

	sessionStore, err := store.NewSessionStore(dataDir)
	if err != nil {
		t.Fatalf("new session store: %v", err)
	}
	record, err := convertOne(sessionStore, path, 200, "local")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	if err := archiveLegacy(dataDir, []FileResult{record}, "2026-12-01T00:00:00Z"); err != nil {
		t.Fatalf("archive: %v", err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("original legacy file should be moved away")
	}

	archived := filepath.Join(dataDir, "sessions", archiveDirName, "archive-session.json")
	if _, err := os.Stat(archived); err != nil {
		t.Fatalf("archived file missing: %v", err)
	}

	manifestPath := filepath.Join(dataDir, "sessions", archiveDirName, "manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var payload manifest
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if payload.Tool != dataformat.LegacyToolName || payload.Schema != dataformat.CurrentSchema {
		t.Fatalf("unexpected manifest: %+v", payload)
	}
	if len(payload.Files) != 1 || payload.Files[0].SessionID != "archive-session" {
		t.Fatalf("manifest files mismatch: %+v", payload.Files)
	}
}

func TestListLegacyFilesSkipsDirectoriesAndHiddenFiles(t *testing.T) {
	dataDir := t.TempDir()
	sessionsDir := filepath.Join(dataDir, "sessions")
	if err := os.MkdirAll(filepath.Join(sessionsDir, "local"), 0o755); err != nil {
		t.Fatalf("create nested dir: %v", err)
	}
	for _, name := range []string{"keep.json", ".hidden.json", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(sessionsDir, name), []byte("{}"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	files, err := listLegacyFiles(dataDir)
	if err != nil {
		t.Fatalf("list legacy files: %v", err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "keep.json" {
		t.Fatalf("unexpected files: %v", files)
	}
}

func TestMigrateTopicsMovesIntoOwnerDir(t *testing.T) {
	dataDir := t.TempDir()
	legacy := legacySessionFixture{
		SessionID: "topic-session",
		Title:     "带主题的会话",
		User:      "alice",
		Messages: []model.ChatMessage{
			{Role: "user", Content: "问题", CreatedAt: "2026-11-20T07:59:00+00:00"},
			{Role: "assistant", Content: "回答", CreatedAt: "2026-11-20T08:00:00+00:00"},
		},
	}
	path := writeLegacyFixture(t, dataDir, "topic-session.json", legacy)

	topicDoc := model.TopicDocument{Title: "主题标题", UpdatedAt: "2026-11-20T08:00:00+00:00", Turns: 1}
	topicsDir := filepath.Join(dataDir, "topics")
	if err := os.MkdirAll(topicsDir, 0o755); err != nil {
		t.Fatalf("create topics dir: %v", err)
	}
	raw, err := json.Marshal(topicDoc)
	if err != nil {
		t.Fatalf("marshal topic: %v", err)
	}
	if err := os.WriteFile(filepath.Join(topicsDir, "topic-session.json"), raw, 0o644); err != nil {
		t.Fatalf("write topic json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(topicsDir, "topic-session.md"), []byte("# 主题标题\n"), 0o644); err != nil {
		t.Fatalf("write topic markdown: %v", err)
	}

	sessionStore, err := store.NewSessionStore(dataDir)
	if err != nil {
		t.Fatalf("new session store: %v", err)
	}
	if _, err := convertOne(sessionStore, path, 200, "alice"); err != nil {
		t.Fatalf("convert session: %v", err)
	}

	results, failed, err := migrateTopics(sessionStore, dataDir, dataDir)
	if err != nil {
		t.Fatalf("migrate topics: %v", err)
	}
	if len(failed) != 0 {
		t.Fatalf("unexpected failures: %v", failed)
	}
	if len(results) != 1 || results[0].SessionID != "topic-session" || results[0].Owner != "alice" {
		t.Fatalf("unexpected results: %+v", results)
	}

	topicStore, err := store.NewTopicStore(dataDir)
	if err != nil {
		t.Fatalf("new topic store: %v", err)
	}
	loaded, err := topicStore.Load("alice", "topic-session")
	if err != nil || loaded == nil {
		t.Fatalf("load migrated topic: %v", err)
	}
	if loaded.Title != topicDoc.Title || loaded.Turns != topicDoc.Turns {
		t.Fatalf("topic content mismatch: %+v", loaded)
	}

	if err := archiveTopics(dataDir, results); err != nil {
		t.Fatalf("archive topics: %v", err)
	}
	for _, name := range []string{"topic-session.json", "topic-session.md"} {
		if _, err := os.Stat(filepath.Join(topicsDir, name)); !os.IsNotExist(err) {
			t.Errorf("%s should be archived", name)
		}
		if _, err := os.Stat(filepath.Join(topicsDir, archiveDirName, name)); err != nil {
			t.Errorf("%s missing in archive: %v", name, err)
		}
	}
}

func TestMigrateTopicsFailsWhenSessionMissing(t *testing.T) {
	dataDir := t.TempDir()
	topicsDir := filepath.Join(dataDir, "topics")
	if err := os.MkdirAll(topicsDir, 0o755); err != nil {
		t.Fatalf("create topics dir: %v", err)
	}
	raw, _ := json.Marshal(model.TopicDocument{Title: "孤儿主题"})
	if err := os.WriteFile(filepath.Join(topicsDir, "orphan.json"), raw, 0o644); err != nil {
		t.Fatalf("write orphan topic: %v", err)
	}

	sessionStore, err := store.NewSessionStore(dataDir)
	if err != nil {
		t.Fatalf("new session store: %v", err)
	}
	results, failed, err := migrateTopics(sessionStore, dataDir, dataDir)
	if err != nil {
		t.Fatalf("migrate topics: %v", err)
	}
	if len(results) != 0 || len(failed) != 1 {
		t.Fatalf("orphan topic should fail, results=%v failed=%v", results, failed)
	}
}

func TestResolveOwner(t *testing.T) {
	if got := resolveOwner(t.TempDir()); got != "" {
		t.Fatalf("无凭证时应返回空 owner，got %q", got)
	}

	dataDir := t.TempDir()
	credentials := deepseek.NewCredentialStore(dataDir)
	if _, err := credentials.SaveWithIdentity(deepseek.Credentials{Cookie: "c", Bearer: "b"}, "label", "identity-1"); err != nil {
		t.Fatalf("save with identity: %v", err)
	}
	if got := resolveOwner(dataDir); got != "identity-1" {
		t.Fatalf("identity 优先，got %q want identity-1", got)
	}

	dataDir2 := t.TempDir()
	credentials2 := deepseek.NewCredentialStore(dataDir2)
	key, err := credentials2.Save(deepseek.Credentials{Cookie: "c", Bearer: "b"}, "label")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if got := resolveOwner(dataDir2); got != key {
		t.Fatalf("无 identity 应退回 fingerprint，got %q want %q", got, key)
	}
}