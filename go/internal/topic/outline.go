package topic

import (
	"regexp"
	"strings"

	"noteai/internal/model"
)

const (
	statusDiscussed = "已讨论"
	statusPending   = "待展开"
	statusSuggested = "建议补充"

	sourceLLM  = "llm"
	sourceSeed = "seed"

	maxTopLevelNodes   = 6
	maxChildNodes      = 5
	maxOutlineDepth    = 3
	outlineRebuildStep = 12

	demoteDiscussedMisses = 6
	demotePendingMisses   = 2
)

var titleNoisePattern = regexp.MustCompile(`[\s\-_.,:;()（）【】\[\]/]+`)

func normalizeTitle(title string) string {
	return titleNoisePattern.ReplaceAllString(strings.ToLower(title), "")
}

func conceptKey(title string) string {
	normalized := normalizeTitle(title)
	for _, key := range conceptOrder {
		for _, alias := range conceptGroups[key] {
			normalizedAlias := normalizeTitle(alias)
			if strings.Contains(normalized, normalizedAlias) || strings.Contains(normalizedAlias, normalized) {
				return key
			}
		}
	}
	return normalized
}

func containsAny(text string, keywords []string) bool {
	lowered := strings.ToLower(text)
	for _, keyword := range keywords {
		if strings.Contains(lowered, strings.ToLower(keyword)) {
			return true
		}
	}
	return false
}

func cloneNode(node model.OutlineNode) model.OutlineNode {
	children := make([]model.OutlineNode, 0, len(node.Children))
	for _, child := range node.Children {
		children = append(children, cloneNode(child))
	}
	return model.OutlineNode{
		Title:    node.Title,
		Summary:  node.Summary,
		Status:   node.Status,
		Children: children,
		Source:   node.Source,
		Hits:     node.Hits,
		Misses:   node.Misses,
	}
}

func mergeOutlineNodes(base, additions []model.OutlineNode) []model.OutlineNode {
	merged := make([]model.OutlineNode, 0, len(base))
	for _, node := range base {
		merged = append(merged, cloneNode(node))
	}
	for _, candidate := range additions {
		merged = mergeOne(merged, candidate)
	}
	return merged
}

func mergeOne(existing []model.OutlineNode, candidate model.OutlineNode) []model.OutlineNode {
	key := conceptKey(candidate.Title)
	index := -1
	for offset := range existing {
		if conceptKey(existing[offset].Title) == key {
			index = offset
			break
		}
	}
	if index < 0 {
		created := cloneNode(candidate)
		if created.Source == "" {
			created.Source = sourceLLM
		}
		return append(existing, created)
	}

	existing[index].Summary = pickSummary(existing[index].Summary, candidate.Summary)
	existing[index].Status = pickStatus(existing[index].Status, candidate.Status)
	existing[index].Children = mergeOutlineNodes(existing[index].Children, candidate.Children)
	if existing[index].Source == "" {
		existing[index].Source = sourceLLM
	}
	return existing
}

func pickSummary(current, incoming string) string {
	if incoming == "" {
		return current
	}
	if current == "" {
		return incoming
	}
	if len([]rune(incoming)) > len([]rune(current)) {
		return incoming
	}
	return current
}

func statusScore(status string) int {
	switch status {
	case statusDiscussed:
		return 2
	case statusPending:
		return 1
	default:
		return 0
	}
}

func pickStatus(current, incoming string) string {
	if statusScore(incoming) > statusScore(current) {
		return incoming
	}
	return current
}

func conceptMentioned(text, title string) bool {
	if titleMentioned(text, title) {
		return true
	}
	key := conceptKey(title)
	if key == normalizeTitle(title) {
		return false
	}
	for _, alias := range conceptGroups[key] {
		if strings.Contains(strings.ToLower(text), strings.ToLower(alias)) {
			return true
		}
	}
	return false
}

func titleMentioned(text, title string) bool {
	return strings.Contains(normalizeTitle(text), normalizeTitle(title))
}

type SuggestionEngine struct{}

func NewSuggestionEngine() *SuggestionEngine { return &SuggestionEngine{} }

func (e *SuggestionEngine) BuildSuggestions(text string) []model.OutlineNode {
	suggestions := make([]model.OutlineNode, 0, 8)

	if containsAny(text, []string{"商品", "产品", "单品", "sku", "供需", "供应", "需求", "库存", "销量", "销售"}) {
		suggestions = append(suggestions, productAnalysisOutline()...)
	}
	if containsAny(text, []string{"设计", "方案", "产品功能", "功能设计", "系统设计"}) {
		suggestions = append(suggestions, solutionDesignOutline()...)
	}
	return markSource(mergeOutlineNodes(nil, suggestions), sourceSeed)
}

func markSource(nodes []model.OutlineNode, source string) []model.OutlineNode {
	for index := range nodes {
		if nodes[index].Source == "" {
			nodes[index].Source = source
		}
		markSource(nodes[index].Children, source)
	}
	return nodes
}

func (e *SuggestionEngine) EnrichOutline(outline []model.OutlineNode, text string) []model.OutlineNode {
	enriched := mergeOutlineNodes(nil, outline)
	for index := range enriched {
		e.enrichNode(&enriched[index], text, 1)
	}
	return enriched
}

func (e *SuggestionEngine) enrichNode(node *model.OutlineNode, text string, depth int) {
	if depth >= maxOutlineDepth || len(node.Children) >= maxChildNodes {
		return
	}
	if conceptMentioned(text, node.Title) {
		additions := markSource(childrenForConcept(conceptKey(node.Title)), sourceSeed)
		node.Children = mergeOutlineNodes(node.Children, additions)
		if len(node.Children) > maxChildNodes {
			node.Children = node.Children[:maxChildNodes]
		}
	}
	for index := range node.Children {
		if node.Children[index].Status == statusSuggested && conceptMentioned(text, node.Children[index].Title) {
			node.Children[index].Status = statusPending
		}
		e.enrichNode(&node.Children[index], text, depth+1)
	}
}

func (e *SuggestionEngine) PruneOutline(outline []model.OutlineNode, text string) []model.OutlineNode {
	return pruneNodes(outline, text, 1)
}

func dropThreshold(source string) int {
	if source == sourceSeed {
		return 4
	}
	return 3
}

func pruneNodes(nodes []model.OutlineNode, text string, depth int) []model.OutlineNode {
	if len(nodes) == 0 {
		return nodes
	}
	if depth > maxOutlineDepth {
		return nil
	}
	kept := make([]model.OutlineNode, 0, len(nodes))
	for _, node := range nodes {
		mentioned := conceptMentioned(text, node.Title)
		if mentioned {
			node.Hits++
			node.Misses = 0
		} else {
			node.Misses++
			if node.Hits > 0 {
				node.Hits--
			}
		}
		node.Children = pruneNodes(node.Children, text, depth+1)
		if node.Status == statusDiscussed {
			if node.Misses >= demoteDiscussedMisses {
				node.Status = statusPending
			}
			kept = append(kept, node)
			continue
		}
		if !mentioned && node.Hits == 0 && len(node.Children) == 0 && node.Misses >= dropThreshold(node.Source) {
			continue
		}
		if node.Status == statusPending && node.Misses >= demotePendingMisses && node.Hits == 0 {
			node.Status = statusSuggested
		}
		kept = append(kept, node)
	}
	if depth == 1 && len(kept) > maxTopLevelNodes {
		kept = kept[:maxTopLevelNodes]
	}
	if depth > 1 && len(kept) > maxChildNodes {
		kept = kept[:maxChildNodes]
	}
	return kept
}

func needsRebuild(turns int) bool {
	return turns > 0 && turns%outlineRebuildStep == 0
}

func productAnalysisOutline() []model.OutlineNode {
	return []model.OutlineNode{
		{
			Title:   "商品概况",
			Summary: "明确当前讨论的商品范围、用途和所处市场。",
			Status:  "待展开",
			Children: []model.OutlineNode{
				{Title: "产品定义", Status: "待展开"},
				{Title: "应用场景", Status: "待展开"},
			},
		},
		{
			Title:   "供需关系分析",
			Summary: "围绕供给、需求和库存销量等核心变量拆解商品关系。",
			Status:  "待展开",
			Children: []model.OutlineNode{
				{Title: "供应端", Status: "建议补充"},
				{Title: "需求端", Status: "建议补充"},
				{Title: "库存", Status: "建议补充"},
				{Title: "销量", Status: "建议补充"},
				{Title: "价格", Status: "建议补充"},
			},
		},
		{
			Title:   "渠道与竞争",
			Summary: "补齐商品销售路径和竞争环境。",
			Status:  "建议补充",
			Children: []model.OutlineNode{
				{Title: "销售渠道", Status: "建议补充"},
				{Title: "竞争格局", Status: "建议补充"},
			},
		},
		{
			Title:   "风险与跟踪指标",
			Summary: "沉淀后续持续观察这个商品时应关注的信号。",
			Status:  "建议补充",
			Children: []model.OutlineNode{
				{Title: "风险点", Status: "建议补充"},
				{Title: "关键指标", Status: "建议补充"},
			},
		},
	}
}

func solutionDesignOutline() []model.OutlineNode {
	return []model.OutlineNode{
		{
			Title:   "目标与范围",
			Summary: "界定这个方案要解决的问题和边界。",
			Status:  "建议补充",
			Children: []model.OutlineNode{
				{Title: "核心目标", Status: "建议补充"},
				{Title: "适用范围", Status: "建议补充"},
			},
		},
		{
			Title:   "用户与场景",
			Summary: "梳理谁会使用，以及在哪些场景下发生。",
			Status:  "建议补充",
			Children: []model.OutlineNode{
				{Title: "目标用户", Status: "建议补充"},
				{Title: "使用场景", Status: "建议补充"},
			},
		},
		{
			Title:   "功能与流程",
			Summary: "把解决方案拆成可落地的功能和步骤。",
			Status:  "建议补充",
			Children: []model.OutlineNode{
				{Title: "核心功能", Status: "建议补充"},
				{Title: "关键流程", Status: "建议补充"},
			},
		},
		{
			Title:   "数据与评估",
			Summary: "明确数据沉淀方式和效果衡量方式。",
			Status:  "建议补充",
			Children: []model.OutlineNode{
				{Title: "数据结构", Status: "建议补充"},
				{Title: "评估指标", Status: "建议补充"},
			},
		},
	}
}

func childrenForConcept(key string) []model.OutlineNode {
	switch key {
	case "product_scope":
		return []model.OutlineNode{
			{Title: "产品定义", Status: "待展开"},
			{Title: "应用场景", Status: "待展开"},
			{Title: "目标用户", Status: "建议补充"},
		}
	case "product_definition":
		return []model.OutlineNode{
			{Title: "核心属性", Status: "建议补充"},
			{Title: "边界与范围", Status: "建议补充"},
			{Title: "价值主张", Status: "建议补充"},
		}
	case "supply_demand":
		return []model.OutlineNode{
			{Title: "供应端", Status: "待展开"},
			{Title: "需求端", Status: "待展开"},
			{Title: "库存", Status: "待展开"},
			{Title: "销量", Status: "待展开"},
			{Title: "价格", Status: "待展开"},
		}
	case "supply":
		return []model.OutlineNode{
			{Title: "产能", Status: "建议补充"},
			{Title: "产量", Status: "建议补充"},
			{Title: "供应商格局", Status: "建议补充"},
			{Title: "成本结构", Status: "建议补充"},
		}
	case "demand":
		return []model.OutlineNode{
			{Title: "需求场景", Status: "建议补充"},
			{Title: "用户结构", Status: "建议补充"},
			{Title: "购买频次", Status: "建议补充"},
			{Title: "替代品", Status: "建议补充"},
		}
	case "inventory":
		return []model.OutlineNode{
			{Title: "库存水位", Status: "建议补充"},
			{Title: "库销比", Status: "建议补充"},
			{Title: "补库去库节奏", Status: "建议补充"},
		}
	case "sales":
		return []model.OutlineNode{
			{Title: "销量趋势", Status: "建议补充"},
			{Title: "渠道销量", Status: "建议补充"},
			{Title: "区域销量", Status: "建议补充"},
		}
	case "price":
		return []model.OutlineNode{
			{Title: "价格带", Status: "建议补充"},
			{Title: "价格弹性", Status: "建议补充"},
			{Title: "涨跌驱动因素", Status: "建议补充"},
		}
	case "channel":
		return []model.OutlineNode{
			{Title: "线上渠道", Status: "建议补充"},
			{Title: "线下渠道", Status: "建议补充"},
			{Title: "经销体系", Status: "建议补充"},
		}
	case "competition":
		return []model.OutlineNode{
			{Title: "主要竞品", Status: "建议补充"},
			{Title: "市场份额", Status: "建议补充"},
			{Title: "差异化优势", Status: "建议补充"},
		}
	case "risk":
		return []model.OutlineNode{
			{Title: "政策风险", Status: "建议补充"},
			{Title: "成本波动风险", Status: "建议补充"},
			{Title: "需求波动风险", Status: "建议补充"},
		}
	case "metrics":
		return []model.OutlineNode{
			{Title: "先行指标", Status: "建议补充"},
			{Title: "同步指标", Status: "建议补充"},
			{Title: "滞后指标", Status: "建议补充"},
		}
	case "user":
		return []model.OutlineNode{
			{Title: "用户画像", Status: "建议补充"},
			{Title: "核心诉求", Status: "建议补充"},
			{Title: "使用门槛", Status: "建议补充"},
		}
	case "scenario":
		return []model.OutlineNode{
			{Title: "高频场景", Status: "建议补充"},
			{Title: "关键痛点", Status: "建议补充"},
			{Title: "替代方案", Status: "建议补充"},
		}
	case "function":
		return []model.OutlineNode{
			{Title: "信息采集", Status: "建议补充"},
			{Title: "内容组织", Status: "建议补充"},
			{Title: "知识检索", Status: "建议补充"},
			{Title: "协同沉淀", Status: "建议补充"},
		}
	case "process":
		return []model.OutlineNode{
			{Title: "输入环节", Status: "建议补充"},
			{Title: "处理环节", Status: "建议补充"},
			{Title: "输出环节", Status: "建议补充"},
		}
	case "data":
		return []model.OutlineNode{
			{Title: "原始数据", Status: "建议补充"},
			{Title: "结构化结果", Status: "建议补充"},
			{Title: "效果指标", Status: "建议补充"},
		}
	}
	return nil
}
