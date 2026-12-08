package topic

func buildDigestPrompt(existingMarkdown, suggestedOutlineJSON, transcript string) string {
	return `你是一个主题文档整理助手。你的任务不是回答问题，而是把一段“增量对话片段”增量地合并进一份“主题介绍文档”。

请基于以下信息，输出一个 JSON 对象，不要输出 Markdown，不要输出代码块，不要补充解释文字。

要求：
1. 输出的是“合并之后”的完整文档，而不是只总结本片段。
2. 已有主题文档是已经沉淀的累计成果，除非与本片段明确矛盾，否则必须保留其中的标题、概览、目录和观点。
3. 本片段中新出现、且已有文档没有覆盖的内容，必须补充进对应目录和观点列表。
4. 本片段没有涉及的旧目录不要删除，保持原有状态即可。
5. 如果本片段确实展开了某个目录，把它的状态更新为“已讨论”。
6. 所有字段都必须存在。
7. ` + "`outline`" + ` 必须是目录树数组，每个节点都要有 ` + "`title`、`summary`、`status`、`children`" + `。
8. ` + "`key_points`、`discussed_points`、`open_questions`、`next_steps`" + ` 必须是字符串数组。
9. 所有内容使用中文。
10. 目录只能围绕真实讨论过的内容展开，不要凭空堆砌片段里没有涉及的领域。
11. 状态必须如实反映当前进度：片段中已经展开过的用“已讨论”，被提到但还没展开的用“待展开”，尚未涉及只是建议的用“建议补充”。
12. 目录命名要专业、避免重叠，层级控制在 2 到 3 层，一级目录不超过 6 个，每个节点子目录不超过 5 个。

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

已有主题文档：
` + existingMarkdown + `

建议补齐的目录骨架：
` + suggestedOutlineJSON + `

本次增量讨论片段：
` + transcript
}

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
8. 目录只能围绕本次对话真实讨论过的内容展开，不要凭空堆砌用户没有涉及的领域。
9. 只有在对话中确实出现某个分析维度时，才补充它的同层子节点；没有依据就不要新增。
10. 每个节点都要有明确依据：要么来自对话内容，要么是用户可以直接继续追问的自然下一步。
11. 已有主题文档只是参考，不是必须照搬的模板。若已有节点与本次讨论不符、已过时或与主题无关，可以合并、降级状态或直接删除。
12. 状态必须如实反映当前进度：对话中已经展开过的用“已讨论”，被提到但还没展开的用“待展开”，尚未涉及只是建议的用“建议补充”。不要把没讨论过的节点标成“已讨论”。
13. 目录命名要专业、避免重叠，层级控制在 2 到 3 层，一级目录不超过 6 个，每个节点子目录不超过 5 个。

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
