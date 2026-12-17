package store

import (
	"os"
	"path/filepath"
	"testing"

	"noteai/internal/model"
)

func TestMigrateLegacyOwner(t *testing.T) {
	dir := t.TempDir()

	sessions, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	topics, err := NewTopicStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	legacy := "local"
	title := "旧会话"
	updatedAt := model.UTCNowISO()
	messages := []model.ChatMessage{
		{Role: "user", Content: "你好", CreatedAt: "2026-11-26T10:00:00+00:00"},
	}
	if _, err := sessions.Save("session-legacy", messages, &title, &legacy, &updatedAt); err != nil {
		t.Fatal(err)
	}
	if _, _, err := topics.Save(legacy, "session-legacy", model.TopicDocument{Title: "旧主题"}); err != nil {
		t.Fatal(err)
	}

	if err := MigrateLegacyOwner(dir, "new-owner"); err != nil {
		t.Fatal(err)
	}

	// 会话目录迁移 + meta owner 更新
	if _, err := os.Stat(filepath.Join(dir, "sessions", "local")); !os.IsNotExist(err) {
		t.Errorf("sessions/local 应被移除，err=%v", err)
	}
	meta, err := readMeta(filepath.Join(dir, "sessions", "new-owner", "session-legacy"))
	if err != nil {
		t.Fatal(err)
	}
	if meta.Owner != "new-owner" {
		t.Errorf("meta owner = %q, want %q", meta.Owner, "new-owner")
	}

	// 主题目录迁移
	if _, err := os.Stat(filepath.Join(dir, "topics", "local")); !os.IsNotExist(err) {
		t.Errorf("topics/local 应被移除，err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "topics", "new-owner", "session-legacy.json")); err != nil {
		t.Errorf("topic json 应已迁移: %v", err)
	}

	// 集成校验：迁移后 ListMetas 能看到
	fresh, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range fresh.ListMetas("new-owner") {
		if m.SessionID == "session-legacy" {
			found = true
		}
	}
	if !found {
		t.Error("迁移后 ListMetas(new-owner) 应包含 session-legacy")
	}

	// 幂等：二次迁移不报错、不丢数据
	if err := MigrateLegacyOwner(dir, "new-owner"); err != nil {
		t.Fatalf("二次迁移应幂等: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "sessions", "new-owner", "session-legacy")); err != nil {
		t.Errorf("二次迁移后会话应仍在: %v", err)
	}
}

func TestMigrateLegacyOwnerSkipsExisting(t *testing.T) {
	dir := t.TempDir()

	sessions, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	newTitle := "新账号已有会话"
	newOwner := "new-owner"
	updatedAt := model.UTCNowISO()
	messages := []model.ChatMessage{{Role: "user", Content: "x", CreatedAt: "2026-11-26T10:00:00+00:00"}}
	if _, err := sessions.Save("dup", messages, &newTitle, &newOwner, &updatedAt); err != nil {
		t.Fatal(err)
	}

	legacyTitle := "旧账号同名会话"
	legacy := "local"
	if _, err := sessions.Save("dup", messages, &legacyTitle, &legacy, &updatedAt); err != nil {
		t.Fatal(err)
	}

	if err := MigrateLegacyOwner(dir, "new-owner"); err != nil {
		t.Fatal(err)
	}

	// 目标已存在同名会话时跳过：目标内容不被覆盖
	meta, err := readMeta(filepath.Join(dir, "sessions", "new-owner", "dup"))
	if err != nil {
		t.Fatal(err)
	}
	if meta.Title != newTitle {
		t.Errorf("目标会话被覆盖，title = %q, want %q", meta.Title, newTitle)
	}
	// 源会话保留在 local 目录，未丢数据
	if _, err := os.Stat(filepath.Join(dir, "sessions", "local", "dup")); err != nil {
		t.Errorf("同名冲突时源会话应保留在 local: %v", err)
	}
}

func TestMigrateOwnerAlias(t *testing.T) {
	dir := t.TempDir()

	sessions, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	topics, err := NewTopicStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	fromOwner := "20faa91aaa84e962"
	toOwner := "fee5c440-29db-42e3-b3e1-8e972523b82a"
	title := "旧账号会话"
	updatedAt := model.UTCNowISO()
	messages := []model.ChatMessage{{Role: "user", Content: "你好", CreatedAt: "2026-11-26T10:00:00+00:00"}}
	if _, err := sessions.Save("ds-abc", messages, &title, &fromOwner, &updatedAt); err != nil {
		t.Fatal(err)
	}
	if _, _, err := topics.Save(fromOwner, "ds-abc", model.TopicDocument{Title: "旧主题"}); err != nil {
		t.Fatal(err)
	}

	if err := MigrateOwnerAlias(dir, fromOwner, toOwner); err != nil {
		t.Fatal(err)
	}

	// 会话目录迁移 + meta owner 更新
	if _, err := os.Stat(filepath.Join(dir, "sessions", "20faa91aaa84e962")); !os.IsNotExist(err) {
		t.Errorf("源 owner 目录应被移除，err=%v", err)
	}
	meta, err := readMeta(filepath.Join(dir, "sessions", "fee5c440-29db-42e3-b3e1-8e972523b82a", "ds-abc"))
	if err != nil {
		t.Fatal(err)
	}
	if meta.Owner != toOwner {
		t.Errorf("meta owner = %q, want %q", meta.Owner, toOwner)
	}

	// 主题目录迁移
	if _, err := os.Stat(filepath.Join(dir, "topics", "20faa91aaa84e962")); !os.IsNotExist(err) {
		t.Errorf("源 topic 目录应被移除，err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "topics", "fee5c440-29db-42e3-b3e1-8e972523b82a", "ds-abc.json")); err != nil {
		t.Errorf("topic json 应已迁移: %v", err)
	}

	// 幂等：二次迁移不报错、不丢数据
	if err := MigrateOwnerAlias(dir, fromOwner, toOwner); err != nil {
		t.Fatalf("二次迁移应幂等: %v", err)
	}

	// 相同 owner 或空源 owner 直接返回
	if err := MigrateOwnerAlias(dir, fromOwner, fromOwner); err != nil {
		t.Fatalf("相同 owner 应直接返回: %v", err)
	}
	if err := MigrateOwnerAlias(dir, "", toOwner); err != nil {
		t.Fatalf("空源 owner 应直接返回: %v", err)
	}
}