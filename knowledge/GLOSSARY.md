# 术语表（GLOSSARY）

<!-- kb-sources: go/internal/dataformat/format.go, go/internal/deepseek/completion.go, go/internal/deepseek/link_store.go, go/internal/deepseek/pow.go, go/internal/deepseek/seed_prompt.go, go/internal/llm/llm.go, go/internal/responses/responses.go, go/internal/store/session_store.go, go/internal/store/topic_store.go, go/internal/topic/outline.go, go/internal/topic/updater.go -->

> 只收录本项目特有、容易混淆的术语。通用编程概念不在此列。

## 会话（Session）

一次持续的对话记录。本地用 `session-id` 标识，磁盘上是一个目录，内含 `meta.json` 与 `segments/` 分片文件。

- 存储：`go/internal/store/session_store.go`
- ID 规则：`ValidateSessionID`（白名单字符，防路径穿越）

## 主题文档（Topic Document）

对某个会话的**结构化提炼**：摘要 + 大纲树（节点含标题、状态、子节点）。每个会话对应一份，存为 `.json`，同时渲染为 `.md`。

- 生成：`go/internal/topic/updater.go`
- 存储与渲染：`go/internal/store/topic_store.go` 的 `RenderTopicMarkdown`
- 模型：`model.TopicDocument`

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
位置：`ownerDirName`、`TopicStore` 的 owner 参数。

## 降级 / Demo 模式

无 API key 或无网络时，用 `DemoClient` 生成模板化回答，保证功能可演示。
位置：`go/internal/llm/llm.go` 的 `DemoClient`。

## Responses API

OpenAI 的一种接口形态（区别于 Chat Completions）。本项目提供兼容实现，支持流式与 response id 续接。
位置：`go/internal/responses/responses.go`。

## 对齐夹具（Parity Fixture）

Go 版与 Python 版行为对齐的测试数据。由 Python 侧生成，Go 侧消费，确保两版输出一致。
位置：各 `internal/*/testdata/`；生成脚本 `python/scripts/gen_parity_fixtures.py`。