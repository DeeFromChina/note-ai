package store

import (
	"os"
	"path/filepath"
	"reflect"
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

func TestSessionStoreSavePreservesPinnedAndCreatedAt(t *testing.T) {
	dir := t.TempDir()
	store, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	title := "原始标题"
	owner := "local"
	updatedAt := model.UTCNowISO()
	messages := []model.ChatMessage{
		{Role: "user", Content: "你好", CreatedAt: "2026-11-26T10:00:00+00:00"},
	}
	if _, err := store.Save("session-1", messages, &title, &owner, &updatedAt); err != nil {
		t.Fatal(err)
	}
	first, err := readMeta(filepath.Join(dir, "sessions", "local", "session-1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPinned("session-1", true); err != nil {
		t.Fatal(err)
	}

	// 模拟 force 重新同步：换 title、换 updatedAt，重新全量写入。
	newTitle := "服务端标题"
	newUpdatedAt := "2026-12-01T10:00:00+00:00"
	newMessages := []model.ChatMessage{
		{Role: "user", Content: "你好", CreatedAt: "2026-11-26T10:00:00+00:00"},
		{Role: "assistant", Content: "回复", CreatedAt: "2026-11-26T10:00:05+00:00"},
	}
	if _, err := store.Save("session-1", newMessages, &newTitle, &owner, &newUpdatedAt); err != nil {
		t.Fatal(err)
	}

	meta, err := readMeta(filepath.Join(dir, "sessions", "local", "session-1"))
	if err != nil {
		t.Fatal(err)
	}
	if !meta.Pinned {
		t.Error("重新保存后 pinned 应保留为 true")
	}
	if meta.CreatedAt != first.CreatedAt {
		t.Errorf("重新保存后 created_at = %q, want %q", meta.CreatedAt, first.CreatedAt)
	}
	if meta.UpdatedAt != newUpdatedAt {
		t.Errorf("updated_at = %q, want %q", meta.UpdatedAt, newUpdatedAt)
	}
	if meta.Title != newTitle {
		t.Errorf("title = %q, want %q", meta.Title, newTitle)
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

func TestSessionStoreLoadRangeFollowsSeqCursor(t *testing.T) {
	dir := t.TempDir()
	sessions, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	owner := "local"
	title := "增量读取"
	updatedAt := model.UTCNowISO()
	messages := []model.ChatMessage{
		{Role: "user", Content: "第一问", CreatedAt: "2026-11-26T10:00:00+00:00"},
		{Role: "assistant", Content: "第一答", CreatedAt: "2026-11-26T10:00:01+00:00"},
		{Role: "user", Content: "第二问", CreatedAt: "2026-11-26T10:00:02+00:00"},
		{Role: "assistant", Content: "第二答", CreatedAt: "2026-11-26T10:00:03+00:00"},
	}
	if _, err := sessions.Save("session-range", messages, &title, &owner, &updatedAt); err != nil {
		t.Fatal(err)
	}
	if last := sessions.LastSeq("session-range"); last != 4 {
		t.Fatalf("last seq: got %d want 4", last)
	}

	records, err := sessions.LoadRange("session-range", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 4 {
		t.Fatalf("full range: got %d want 4", len(records))
	}
	for index, record := range records {
		if record.Seq != int64(index+1) {
			t.Errorf("record %d seq: got %d want %d", index, record.Seq, index+1)
		}
	}

	tail, err := sessions.LoadRange("session-range", 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(tail) != 2 || tail[0].Seq != 3 || tail[0].Content != "第二问" {
		t.Fatalf("tail range should start after seq 2, got %+v", tail)
	}

	limited, err := sessions.LoadRange("session-range", 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 2 || limited[1].Seq != 2 {
		t.Fatalf("limit should cap the batch, got %+v", limited)
	}
}

func TestSessionStoreLoadPageSeqPaginatesBackwards(t *testing.T) {
	dir := t.TempDir()
	sessions, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	owner := "local"
	title := "翻页读取"
	updatedAt := model.UTCNowISO()
	messages := []model.ChatMessage{
		{Role: "user", Content: "一", CreatedAt: "2026-12-14T10:00:00+00:00"},
		{Role: "assistant", Content: "二", CreatedAt: "2026-12-14T10:00:01+00:00"},
		{Role: "user", Content: "三", CreatedAt: "2026-12-14T10:00:02+00:00"},
		{Role: "assistant", Content: "四", CreatedAt: "2026-12-14T10:00:03+00:00"},
		{Role: "user", Content: "五", CreatedAt: "2026-12-14T10:00:04+00:00"},
	}
	if _, err := sessions.Save("session-page", messages, &title, &owner, &updatedAt); err != nil {
		t.Fatal(err)
	}

	first, nextBefore, hasMore, err := sessions.LoadPageSeq("session-page", 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || first[0].Seq != 4 || first[1].Seq != 5 {
		t.Fatalf("first page should be seq 4,5, got %+v", first)
	}
	if !hasMore || nextBefore != 3 {
		t.Fatalf("first page cursor: hasMore=%v nextBefore=%d, want true/3", hasMore, nextBefore)
	}

	second, nextBefore, hasMore, err := sessions.LoadPageSeq("session-page", nextBefore, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 2 || second[0].Seq != 2 || second[1].Seq != 3 {
		t.Fatalf("second page should be seq 2,3, got %+v", second)
	}
	if !hasMore || nextBefore != 1 {
		t.Fatalf("second page cursor: hasMore=%v nextBefore=%d, want true/1", hasMore, nextBefore)
	}

	third, nextBefore, hasMore, err := sessions.LoadPageSeq("session-page", nextBefore, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(third) != 1 || third[0].Seq != 1 {
		t.Fatalf("third page should be seq 1, got %+v", third)
	}
	if hasMore || nextBefore != 0 {
		t.Fatalf("last page cursor: hasMore=%v nextBefore=%d, want false/0", hasMore, nextBefore)
	}

	total := len(first) + len(second) + len(third)
	if total != len(messages) {
		t.Fatalf("paged total = %d, want %d", total, len(messages))
	}
}

func TestSessionStoreLoadPageSeqKeepsMessageShape(t *testing.T) {
	dir := t.TempDir()
	sessions, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	owner := "local"
	title := "结构对齐"
	updatedAt := model.UTCNowISO()
	messages := []model.ChatMessage{
		{Role: "user", Content: "问题", CreatedAt: "2026-12-14T10:00:00+00:00"},
		{Role: "assistant", Content: "回答", CreatedAt: "2026-12-14T10:00:01+00:00"},
	}
	if _, err := sessions.Save("session-shape", messages, &title, &owner, &updatedAt); err != nil {
		t.Fatal(err)
	}

	records, _, _, err := sessions.LoadPageSeq("session-shape", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	plain, _, _, err := sessions.LoadPage("session-shape", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != len(plain) {
		t.Fatalf("seq page len = %d, plain page len = %d", len(records), len(plain))
	}
	for index := range records {
		if !reflect.DeepEqual(records[index].ToMessage(), plain[index]) {
			t.Errorf("message %d mismatch: seq=%+v plain=%+v", index, records[index], plain[index])
		}
	}
}

func TestSessionStoreLoadRangeUnknownSession(t *testing.T) {
	dir := t.TempDir()
	sessions, err := NewSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.LoadRange("missing-session", 0, 10); err == nil {
		t.Fatal("expected error for unknown session")
	}
	if last := sessions.LastSeq("missing-session"); last != 0 {
		t.Fatalf("last seq for unknown session: got %d want 0", last)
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