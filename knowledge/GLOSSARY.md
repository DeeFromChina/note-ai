# 术语表（GLOSSARY）

<!-- kb-sources: go/internal/chat/chat.go, go/internal/dataformat/format.go, go/internal/deepseek/completion.go, go/internal/deepseek/link_store.go, go/internal/deepseek/pow.go, go/internal/deepseek/seed_prompt.go, go/internal/llm/llm.go, go/internal/plugin/registry.go, go/internal/plugin/sandbox_darwin.go, go/internal/responses/responses.go, go/internal/store/session_store.go, go/internal/store/topic_store.go, go/internal/topic/digest.go, go/internal/topic/outline.go, go/internal/topic/updater.go -->

> 只收录本项目特有、容易混淆的术语。通用编程概念不在此列。

## 会话（Session）

一次持续的对话记录。本地用 `session-id` 标识，磁盘上是一个目录，内含 `meta.json` 与 `segments/` 分片文件。

- 存储：`go/internal/store/session_store.go`
- ID 规则：`ValidateSessionID`（白名单字符，防路径穿越）

## 主题文档（Topic Document）

对某个会话的**结构化提炼**：摘要 + 大纲树（节点含标题、状态、子节点）。每个会话对应一份，存为 `.json`，同时渲染为 `.md`。

- 增量归纳入口：`go/internal/chat/chat.go` 的 `Service.digestSession`（对话链路）
- 全量归纳入口：`go/internal/topic/updater.go` 的 `Updater.Update`（历史同步导入用）
- 增量分块实现：`go/internal/topic/digest.go` 的 `DigestIncremental`
- 存储与渲染：`go/internal/store/topic_store.go` 的 `RenderTopicMarkdown`
- 模型：`model.TopicDocument`

## 归纳游标（Digested Seq）

主题文档字段 `digested_seq`（`model.TopicDocument.DigestedSeq`），记录**已经归纳到哪条消息的 seq**。

- 作用：增量归纳的唯一检查点，`LoadRange(sessionID, digested_seq, ...)` 只读取之后的新消息
- 推进时机：每个归纳块成功合并后，取该块的 `digestChunk.Cursor` 更新
- 超长单条消息被拆成多个分片时，只有**最后一个分片**带游标，其余分片游标为 0，确保整条消息完整消化后才推进
- 失败语义：不推进即表示该块未消化，下一轮会自动重试

## 归纳块（Digest Chunk）

增量归纳的处理单元，由 `splitDigestChunks` 按 `digestChunkChars`（6000 字符）预算切分，尽量对齐完整的问/答轮次；单条超长消息用滑窗重叠 400 字符（`digestChunkOverlap`）切分。

- 每块独立调用一次 LLM，做「已有文档 + 本块增量」的合并
- 每块成功即落盘，实现断点续传

## 归纳兜底（Fallback Document）

当一轮归纳**没有任何块成功落盘**时，`Service.buildFallbackDocument` 生成的占位文档，避免右侧面板空白。

- 判定依据：`digestSession` 返回的 `persisted` 标记（任一 `onProgress` 回调里 `topicStore.Save` 成功即置 true）
- 已有文档时兜底只刷新 `turns` 与 `updated_at`，不覆盖已沉淀内容
- 只要有一块成功，即使其余块失败也不兜底，失败块靠未推进的 `digested_seq` 在下一轮重试

## 稿件（Article）

从某个会话的归纳结果生成的**可编辑文章**。一个会话可以产出多篇稿件，彼此独立归档、独立排期、独立改稿。

- 生成与拆分：`go/internal/article/article.go` 的 `Service.Generate` / `Service.Split`
- 存储：`go/internal/store/article_store.go` 的 `ArticleStore`，落在 `data/articles/`
- 模型：`model.Article`

## 段落批注（Article Segment）

稿件的正文单元。每段含 `md`（正文）、`intent`（立意）、`comment`（点评）、`advice`（建议）四个字段，对应界面上的 Word 式批注。

- 来源 `origin`：`ai`（AI 补全）、`user`（采纳改写）、`gap`（待补）
- 构建：`buildSegments`；更新：`Service.UpdateSegment`

## 改稿子会话（Article Sub Chat）

挂在**稿件**而非会话上的对话。用户可在其中要求 AI 改写全文或指定段落，结果只影响该稿件，源会话与归纳文档不变。

- 数据结构：`model.ArticleSubMessage`，存在稿件 `SubChat` 字段
- 入口：`Service.Revise`（`scope` = full / segment）

## 排期（Article Plan）

稿件的发布计划：目标渠道、计划时间、状态（draft / scheduled / published）。

- 模型：`model.ArticlePlan`
- 更新：`Service.UpdatePlan`；发布：`Service` 的 publish 分支

## 大纲节点（Outline Node）

主题文档里的树节点。字段含标题、状态（如待办 / 完成）、摘要、子节点。
合并策略：标题归一化后去重合并，见 `go/internal/topic/outline.go` 的 `mergeOutlineNodes`。

## schema（数据格式版本）

数据目录的结构版本号。当前为 **2**。

- schema 1：旧版，`sessions/*.json` 单文件存整个会话
- schema 2：分片目录结构，按所有者隔离

检测与标记：`go/internal/dataformat/format.go`。旧格式**不会自动升级**，必须跑 `note-ai-migrate`。

## 续写（Continue）

DeepSeek 回答可能因长度上限被截断，客户端需要继续拉取剩余内容。

- 判定：`needsContinue`
- 续写请求：`streamContinue`
- 截断后补救：`resumeTruncatedAnswer`
- 位置：`go/internal/deepseek/completion.go`

## 种子提示词（Seed Prompt）

续写时发给模型的前置内容：包含会话回顾摘要 + 最近历史 + 新问题，让模型"接上话"。
位置：`go/internal/deepseek/seed_prompt.go` 的 `buildSeedPrompt`。

## PoW（Proof-of-Work）

DeepSeek 网页端请求前的计算挑战。客户端需算出一个满足难度条件的解并放入请求头。

- 挑战解析：`NewPowChallenge`
- 求解：`SolvePow`（独立子模块对应 `Solve` / `Challenge`）
- 位置：`go/internal/deepseek/pow.go`；独立子模块在 `go/pow-solver`

## 会话链接（Session Link）

本地会话 ID 与 DeepSeek 远端会话 ID 的映射关系，用于同步与续写时定位远端会话。
位置：`go/internal/deepseek/link_store.go`。

## 所有者（Owner）

会话与主题文档的归属者，用于多用户隔离。磁盘上体现为 `sessions/<owner>/` 这样的子目录。
位置：`ownerDirName`、`TopicStore` 的 owner 参数。插件安装态也记录 owner（`State.Owner`），网关一律以它为准，不信任插件请求头。

## 插件包（Plugin Package）

`plugins/<id>` 目录，存放可执行文件与前端静态资源，**可整体替换**，升级或重装只动这里。
位置：`go/internal/dataformat/format.go` 的 `PluginsDirName` / `PluginsDir`。

## 插件工作区（Plugin Workspace）

`workspaces/<id>` 目录，存放安装态 `state.json` 与用户数据 `data/`，**升级不丢**。插件唯一被允许持久化的位置。
位置：`go/internal/plugin/registry.go` 的 `Installed.WorkspaceDir` / `Installed.DataDir`；布局常量见 `WorkspacesDirName` / `PluginWorkspaceDir`。

## 信任标记（Trust）

插件安装来源的可信度：`verified` 表示由插件中心目录给出摘要并校验通过；`unverified` 表示用户自定义地址或本地文件。
位置：`go/internal/plugin/registry.go` 的 `TrustVerified` / `TrustUnverified`，随 `State.Trust` 持久化。

## 插件沙箱（Plugin Sandbox）

宿主为侧车进程加的文件系统边界。macOS 上用 `sandbox-exec` 黑名单策略：默认放行常规系统访问，显式屏蔽宿主数据目录，仅放行本插件工作区。
位置：`go/internal/plugin/sandbox_darwin.go` 的 `buildSandboxCommand` / `buildSandboxProfile`；开关见 `sandboxMode`。

## 降级 / Demo 模式

`DemoClient` 生成模板化回答，仅用于本地演示与单元测试；**左侧聊天链路不会在运行时降级到它**（凭证缺失直接报错）。
位置：`go/internal/llm/llm.go` 的 `DemoClient`。

## Responses API

OpenAI 的一种接口形态（区别于 Chat Completions）。本项目提供兼容实现，支持流式与 response id 续接。
位置：`go/internal/responses/responses.go`。

## 黄金样本（Golden Fixture）

行为对齐的测试数据快照，用于锁定关键函数的输出形态，防止重构造成静默回归。
位置：各 `internal/*/testdata/`，例如 `go/internal/deepseek/testdata/python_expected.json`。