package topic

// conceptGroups 是主题大纲的概念词典：概念键 → 中文别名集合。
// 属于领域业务数据，与大纲合并逻辑分文件存放，便于单独维护。
var conceptGroups = map[string][]string{
	"product_scope":      {"商品概况", "产品概况", "基础信息"},
	"product_definition": {"商品定义", "产品定义"},
	"supply_demand":      {"供需关系", "供需分析", "供需平衡"},
	"supply":             {"供应端", "供给端", "供给侧", "供应侧", "产能", "供应商"},
	"demand":             {"需求端", "需求侧", "消费需求", "需求分析", "用户需求"},
	"inventory":          {"库存", "库销比", "库存水位"},
	"sales":              {"销量", "销售量", "销售表现", "出货量"},
	"price":              {"价格", "定价", "价格带"},
	"channel":            {"渠道", "销售渠道", "分销渠道"},
	"competition":        {"竞争格局", "竞品", "竞争对手", "市场份额"},
	"risk":               {"风险", "不确定性"},
	"metrics":            {"跟踪指标", "观察指标", "关键指标", "指标"},
	"user":               {"用户", "用户画像", "目标用户"},
	"scenario":           {"使用场景", "应用场景", "场景"},
	"function":           {"功能设计", "核心功能", "模块设计"},
	"process":            {"流程", "业务流程", "交互流程"},
	"data":               {"数据", "数据结构", "数据指标"},
}

// conceptOrder 规定概念在提纲中的展示顺序，与 conceptGroups 的键保持一致。
var conceptOrder = []string{
	"product_scope", "product_definition", "supply_demand", "supply", "demand",
	"inventory", "sales", "price", "channel", "competition", "risk", "metrics",
	"user", "scenario", "function", "process", "data",
}
