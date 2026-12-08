package article

import (
	"testing"

	"noteai/internal/model"
)

func TestFlattenOutlineMapsStatus(t *testing.T) {
	nodes := []model.OutlineNode{
		{Title: "通勤穿搭", Summary: "三件套的搭配思路", Status: "已讨论"},
		{Title: "预算", Summary: "", Status: "待展开"},
		{Title: "配色", Summary: "同色系", Status: "建议补充"},
	}
	items := flattenOutline(nodes)
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}
	if items[0].Status != "in" || items[1].Status != "gap" || items[2].Status != "new" {
		t.Fatalf("unexpected statuses: %+v", items)
	}
}

func TestFlattenOutlineDeduplicatesTitles(t *testing.T) {
	nodes := []model.OutlineNode{
		{Title: "预算", Status: "已讨论"},
		{Title: "预算", Status: "待展开"},
	}
	items := flattenOutline(nodes)
	if len(items) != 1 {
		t.Fatalf("expected dedupe to 1 item, got %d", len(items))
	}
}

func TestBuildSegmentsGapForEmptyDetail(t *testing.T) {
	items := []summaryItem{
		{Title: "预算", Detail: "", Status: "gap"},
		{Title: "配色", Detail: "同色系搭配更容易显高级，也更容易复购。", Status: "in"},
	}
	segments := buildSegments(items)
	if len(segments) != 2 {
		t.Fatalf("expected 2 segments, got %d", len(segments))
	}
	if segments[0].Origin != "gap" || segments[0].MD != "" {
		t.Fatalf("expected first segment to be gap, got %+v", segments[0])
	}
	if segments[1].Origin != "ai" || segments[1].MD == "" {
		t.Fatalf("expected second segment to be ai with md, got %+v", segments[1])
	}
	if segments[1].Intent == "" || segments[1].Comment == "" || segments[1].Advice == "" {
		t.Fatalf("expected annotations to be filled, got %+v", segments[1])
	}
}

func TestArticleMarkdownSkipsEmptySegments(t *testing.T) {
	article := &model.Article{
		Title: "通勤穿搭",
		Segments: []model.ArticleSegment{
			{Origin: "ai", MD: "第一段正文"},
			{Origin: "gap", MD: ""},
			{Origin: "user", MD: "第三段正文"},
		},
	}
	md := articleMarkdown(article)
	if md == "" {
		t.Fatal("expected markdown output")
	}
	if want := "# 通勤穿搭\n\n第一段正文\n\n第三段正文\n"; md != want {
		t.Fatalf("unexpected markdown:\n%q", md)
	}
}

func TestStripChannelPrefix(t *testing.T) {
	cases := map[string]string{
		"小红书：通勤穿搭的三件套": "通勤穿搭的三件套",
		"知乎:如何做选题":     "如何做选题",
		"普通标题":         "普通标题",
	}
	for input, want := range cases {
		if got := stripChannelPrefix(input); got != want {
			t.Fatalf("stripChannelPrefix(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestDemandTitleExtractsRequirement(t *testing.T) {
	text := "## 用户需求\n请给出通勤穿搭的三件套建议，要具体到单品。"
	if got := demandTitle(text); got != "请给出通勤穿搭的三件套建议，要具体到单品。" {
		t.Fatalf("unexpected title: %q", got)
	}
}
