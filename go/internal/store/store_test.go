package store

import (
	"os"
	"path/filepath"
	"testing"

	"noteai/internal/model"
)

func TestSessionStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	title := "测试会话"
	owner := "local"
	updatedAt := model.UTCNowISO()
	messages := []model.ChatMessage{
		{Role: "user", Content: "你好", CreatedAt: "2026-11-26T10:00:00+00:00"},
		{Role: "assistant", Content: "你好，有什么可以帮你", CreatedAt: "2026-11-26T10:00:05+00:00"},
	}
	if _, err := store.Save("session-1", messages, &title, &owner, &updatedAt); err != nil {
		t.Fatal(err)
	}

	record := store.LoadRecord("session-1")
	if record.Title != title {
		t.Errorf("title = %q, want %q", record.Title, title)
	}
	if record.User != owner {
		t.Errorf("owner = %q, want %q", record.User, owner)
	}
	if len(record.Messages) != 2 {
		t.Errorf("messages = %d, want 2", len(record.Messages))
	}
	if store.GetTitle("session-1") != title {
		t.Error("GetTitle mismatch")
	}
}

func TestSessionStoreRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	store, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.Save("../escape", nil, nil, nil, nil); err == nil {
		t.Fatal("expected error for path traversal session id")
	}
	if _, err := ValidateSessionID("bad/../id"); err == nil {
		t.Fatal("expected validation failure")
	}
}

func TestSessionStoreVisibility(t *testing.T) {
	owner := "alice"
	record := model.SessionRecord{User: "alice"}
	if !IsVisibleTo(record, owner) {
		t.Error("owner should see own record")
	}
	if IsVisibleTo(record, "bob") {
		t.Error("other user must not see the record")
	}
	if !IsVisibleTo(model.SessionRecord{User: ""}, "bob") {
		t.Error("owner-less record stays visible for legacy data")
	}
}

func TestTopicMarkdownMatchesPythonShape(t *testing.T) {
	doc := model.TopicDocument{
		Title:    "示例主题",
		Overview: "",
		Outline: []model.OutlineNode{
			{
				Title:   "第一节",
				Summary: "小节说明",
				Status:  "已展开",
				Children: []model.OutlineNode{
					{Title: "子节点", Status: "待展开"},
				},
			},
		},
		KeyPoints: []string{"要点一", "要点二"},
		UpdatedAt: "2026-11-26T11:00:00+00:00",
		Turns:     3,
	}
	got := RenderTopicMarkdown(doc)

	expected := "# 示例主题\n\n> 最后更新: 2026-11-26T11:00:00+00:00\n> 累计轮次: 3\n\n" +
		"## 主题概览\n暂无概览\n\n## 讨论目录\n1. 第一节（已展开）\n   - 小节说明\n  1.1. 子节点（待展开）\n\n" +
		"## 核心观点\n- 要点一\n- 要点二\n\n## 已讨论内容\n- 暂无\n\n## 待深入问题\n- 暂无\n\n## 下一步建议\n- 暂无\n"
	if got != expected {
		t.Errorf("markdown mismatch:\ngot:\n%s\nwant:\n%s", got, expected)
	}
}

func TestTopicStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	topics, err := NewTopicStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	doc := model.TopicDocument{Title: "主题", UpdatedAt: model.UTCNowISO()}
	jsonPath, mdPath, err := topics.Save("alice", "session-2", doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(jsonPath); err != nil {
		t.Errorf("json file missing: %v", err)
	}
	if _, err := os.Stat(mdPath); err != nil {
		t.Errorf("markdown file missing: %v", err)
	}
	if filepath.Base(mdPath) != "session-2.md" {
		t.Errorf("unexpected markdown path: %s", mdPath)
	}
	if filepath.Base(filepath.Dir(jsonPath)) != ownerDirName("alice") {
		t.Errorf("topic should live under owner dir, got %s", jsonPath)
	}

	loaded, err := topics.Load("alice", "session-2")
	if err != nil || loaded == nil {
		t.Fatalf("load failed: %v", err)
	}
	if loaded.Title != "主题" {
		t.Errorf("title = %q", loaded.Title)
	}
}

func TestTopicStoreIsolatesOwners(t *testing.T) {
	dir := t.TempDir()
	topics, err := NewTopicStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := topics.Save("alice", "shared-id", model.TopicDocument{Title: "alice 的主题"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := topics.Save("bob", "shared-id", model.TopicDocument{Title: "bob 的主题"}); err != nil {
		t.Fatal(err)
	}

	aliceDoc, err := topics.Load("alice", "shared-id")
	if err != nil || aliceDoc == nil {
		t.Fatalf("load alice: %v", err)
	}
	if aliceDoc.Title != "alice 的主题" {
		t.Errorf("alice topic leaked: %q", aliceDoc.Title)
	}
	bobDoc, err := topics.Load("bob", "shared-id")
	if err != nil || bobDoc == nil {
		t.Fatalf("load bob: %v", err)
	}
	if bobDoc.Title != "bob 的主题" {
		t.Errorf("bob topic leaked: %q", bobDoc.Title)
	}

	if ids := topics.ListSessionIDs("alice"); len(ids) != 1 || ids[0] != "shared-id" {
		t.Errorf("alice list = %v", ids)
	}
}

func TestTopicStoreDeleteRemovesBothFiles(t *testing.T) {
	dir := t.TempDir()
	topics, err := NewTopicStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	jsonPath, mdPath, err := topics.Save("alice", "gone", model.TopicDocument{Title: "将被删除"})
	if err != nil {
		t.Fatal(err)
	}
	if err := topics.Delete("alice", "gone"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{jsonPath, mdPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("expected %s removed", path)
		}
	}
	if doc, _ := topics.Load("alice", "gone"); doc != nil {
		t.Error("topic still loadable after delete")
	}
}

func TestTopicStoreRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	topics, err := NewTopicStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := topics.Save("alice", "../escape", model.TopicDocument{Title: "x"}); err == nil {
		t.Fatal("expected error for path traversal session id")
	}
}
