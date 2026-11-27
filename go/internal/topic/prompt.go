package topic

func buildSummaryPrompt(suggestedOutlineJSON, existingMarkdown, transcript, latestQuestion, latestAnswer string) string {
	return `你是一个主题文档整理助手。你的任务不是回答问题，而是把一次持续讨论沉淀成一份“主题介绍文档”。

请基于以下信息，输出一个 JSON 对象，不要输出 Markdown，不要输出代码块，不要补充解释文字。

要求：
1. 文档必须体现整个主题，而不是只总结最后一个问题。
2. 如果这轮讨论让主题更深入，要把新增理解合并到整体文档里。
3. 保留尚未解决的问题，便于后续继续讨论。
4. 所有字段都必须存在。
5. ` + "`outline`" + ` 必须是目录树数组，每个节点都要有 ` + "`title`、`summary`、`status`、`children`" + `。
6. ` + "`key_points`、`discussed_points`、`open_questions`、`next_steps`" + ` 必须是字符串数组。
7. 所有内容使用中文。
8. 目录生成必须精准、完整，不能只复述用户已问到的小点。
9. 当讨论涉及某个分析维度时，要主动补齐同层常见关键维度。
10. 例如讨论“商品的供需关系”时，目录至少要考虑供应端、需求端、库存、销量、价格，并视情况补充渠道、竞争、风险、指标。
11. 优先继承并细化已有目录，不要每轮都推翻重建。
12. 目录命名要专业、避免重叠，层级控制在 2 到 3 层。

输出 JSON 结构：
{
  "title": "主题标题",
  "overview": "用 3 到 5 句话介绍整个主题的核心内容",
  "outline": [
    {
      "title": "一级目录",
      "summary": "这个目录下主要讨论什么",
      "status": "已讨论/待展开/建议补充",
      "children": [
        {
          "title": "二级目录",
          "summary": "这个子目录的聚焦点",
          "status": "已讨论/待展开/建议补充",
          "children": []
        }
      ]
    }
  ],
  "key_points": ["核心观点 1", "核心观点 2"],
  "discussed_points": ["已经讨论过的点 1", "已经讨论过的点 2"],
  "open_questions": ["还需要继续深入的问题 1"],
  "next_steps": ["下一步建议 1"]
}

建议补齐的目录骨架：
` + suggestedOutlineJSON + `

已有主题文档：
` + existingMarkdown + `

完整讨论记录：
` + transcript + `

最新一轮用户问题：
` + latestQuestion + `

最新一轮模型回答：
` + latestAnswer
}

func buildRefinePrompt(outlineJSON, transcript, latestQuestion, latestAnswer string) string {
	return `你是一个目录深挖助手。你的任务不是总结全文，而是检查一份主题目录是否还能继续细化。

请基于讨论上下文，对目录做二次拆解，目标是让它更适合后续持续讨论和写成完整文档。

细化原则：
1. 先判断每个一级目录下是否缺少同层关键维度。
2. 对仍然抽象的节点，继续往下拆一层，让目录更可讨论、更可写作。
3. 子目录要尽量互斥、完整，避免重复表达。
4. 不要为了凑数硬拆；只有在确实存在自然下一级维度时才补充。
5. 如果上下文只提到了一个切入点，也要根据主题主动补全相关分析面。
6. 保留已有目录，不要删除已经合理的节点，只做补充和细化。
7. 层级控制在 2 到 3 层。
8. 所有内容使用中文，只输出 JSON 数组，不要输出代码块，不要补充解释。

当前目录草案：
` + outlineJSON + `

完整讨论记录：
` + transcript + `

最新一轮用户问题：
` + latestQuestion + `

最新一轮模型回答：
` + latestAnswer
}
