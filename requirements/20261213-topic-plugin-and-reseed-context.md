# 需求：归纳移交官方插件、宿主不保留归纳逻辑；会话切分注入最后 5 轮问答；插件写输入框

> 状态：已完成
> 确认：用户 2026-12-13 回复「按你的建议来」，四项待确认项按推荐方案定案
> 依据：用户 2026-12-13 指令原文
> ① 「将归纳归类为插件，我们不保留归纳的逻辑。」
> ② 「在当前会话因上下文导致被deepseek网页端限额的时候，需要新建会话，将原本会话的最后5个问答和最新的问题，都发给新的会话。」
> ③ 「因上下文导致被网页端限额：A，429是并发报错，不是限额报错。」
> ④ 「5 条 user + 5 条 assistant 共 10 条消息（按轮），但是要注意，可能这10条消息的上下文也可能很长，如果超长了就降级，才有你之前查到所谓的6000字符。即10条消息超了，看看8条超，超了就6条，以此类推。」
> ⑤ 「由于新建会话续写是我们项目的需求，而归纳总结是我们分离出去的插件，等于是官方插件，加一个验证功能，只开发给归纳总结这个唯一插件使用。而每次的请求，如果想加，不应该是在发送时去请求，而应该是插件将提示词加到输入框中，由用户决定是否添加和发送，而不是发送的时候还要影响发送内容。这样我们就不需要考虑钩子的调用顺序，由插件自己来决定。」
> 关联：`requirements/20261211-project-requirements.md`（基线）、`requirements/20261213-article-plugin-takeover.md`

## 1. 目标

按「谁负责什么」切成三层，发送路径上**不调用任何插件**：

| 层 | 负责方 | 内容 |
|---|---|---|
| L1 宿主自有 | 宿主 | 会话切分续写：最后 5 轮问答 + 当前问题，超长按轮降级（4/3/2/1 轮） |
| L2 官方插件特权 | 宿主校验 + 归纳插件 | 归纳生成完全在插件内；插件经官方身份校验后，可把归纳结果写回宿主主题文档 |
| L3 普通插件 | 插件 + 用户 | 插件只能把提示词**写入输入框**，由用户决定是否编辑、是否发送 |

因此：宿主不生成任何归纳内容；发送时宿主不调用插件，无延迟、无优先级、无调用顺序问题。

## 2. 需求清单

| 编号 | 需求 | 验收标准 | 实现锚点（知识库文档 + 符号名，禁止写行号） |
|---|---|---|---|
| RQ-20261213-01 | 删除宿主归纳生成包 `go/internal/topic`（全量归纳、`DigestIncremental` 增量分块、`splitDigestChunks`、`mergeOutlineNodes`、`buildDigestPrompt`、概念词典）及测试 | `go/internal/topic/` 不存在；全仓检索 `internal/topic` 0 命中；`cd go && go test ./...` 通过 | `MODULES.md#9-topic` · `TopicStore` |
| RQ-20261213-02 | 删除提问链路的归纳编排：`Service.digestSession`、`Service.buildFallbackDocument`、`Service.topicUpdater`、`topic.NewUpdater` 装配 | 检索 `digestSession`、`buildFallbackDocument`、`topicUpdater` 于 `go/internal/chat` 0 命中 | `FLOWS.md#一次提问` · `Service.AskStream` |
| RQ-20261213-03 | 提问结果不再返回归纳产物：`chat.Result` 移除 `TopicDocument` / `TopicJSONPath` / `TopicMarkdownPath` / `TopicDegraded` / `TopicError`；`/api/chat` 响应不含 `topic_document`、`topic_markdown`、`topic_degraded`、`topic_error` | 检索上述字段于 `go/internal/chat`、`go/internal/web/chat_handlers.go` 0 命中；响应 JSON 键集合不含这 4 键 | `API.md#4-聊天` · `chatPayload` |
| RQ-20261213-04 | 删除历史同步导入的归纳生成：`Importer.topicUpdater`、`writeTopic` 的 LLM 分支、`fallbackTopicDocument`、`generate_topics` 开关 | 检索 `writeTopic`、`fallbackTopicDocument`、`generateTopics`、`generate_topics` 于 `go/` 0 命中；同步导入仍导入消息与标题 | `FLOWS.md#5-历史同步导入` · `Importer.Sync` |
| RQ-20261213-05 | 删除前端对归纳产物的依赖：`core.js` 的「本轮归纳未完全成功」提示、以 `topic_document?.title` 兜底会话标题 | 检索 `topic_degraded`、`topic_document` 于 `go/internal/web/assets/js` 0 命中；会话标题正常渲染 | `MODULES.md#3-web-层` · `renderSessionTitle` |
| RQ-20261213-06 | 新建会话种子提示词只含「最后 5 轮问答 + 当前问题」，彻底去掉主题文档摘要（`recap`）段；`recap` 参数从 `chat.Service`、`SessionManager.Ask/AskStream` 全链路移除 | `go/internal/chat`、`go/internal/deepseek` 生产代码检索 `recap`、`DefaultMaxRecapChars` 0 命中；`TestParitySeed` 断言种子提示词不含「【主题文档摘要】」段 | `FLOWS.md#3-deepseek-补全含续写` · `buildSeedPrompt` |
| RQ-20261213-07 | 「5 个问答」按轮对齐并支持超长降级：起点 5 轮（5 user + 5 assistant 共 10 条），整轮保留、永不切断单轮；总字符超 `DefaultMaxHistoryChars`（6000）时按 5→4→3→2→1 轮逐级降级，取第一个不超限档位；1 轮仍超限保留最后 1 轮 | 12 轮历史不超长 → 注入 10 条；加长到超 6000 字符 → 依次降为 8/6/4/2 条；仅 3 轮 → 6 条；任何档位下不存在单条被截断、不存在半轮 | `FLOWS.md#一次提问` · `trimHistory` |
| RQ-20261213-08 | 会话切分触发条件只认「会话失效」：`InvalidChatSessionError` 触发新建会话；HTTP 429 属并发冲突，仍按现有退避重试，**不**触发新建会话 | 单测：`invalid chat session id` → `Reseeded=true`；429 重试成功 → 不重开；429 重试耗尽 → 报错且不新建会话 | `FLOWS.md#一次提问` · `SessionManager.ask`、`startGeneration` |
| RQ-20261213-09 | 宿主保留主题文档**存储与只读**：`store.TopicStore`、`/plugin-bridge/v1/sessions/{id}/topic`、会话详情 `topic_document` 字段保留；宿主自身不再写入 | `TopicStore` 读写与 owner 隔离测试通过；插件读 `/topic` 返回既有文档 | `MODULES.md#8-store` · `TopicStore.Load` |
| RQ-20261213-10 | 官方插件身份校验：宿主内置官方插件白名单（ID + 允许的特权能力），且要求来源为 `verified`；两者同时满足才标记 `Trust = official`，并据此授予特权能力；未命中白名单的插件即使来源 verified 也拿不到特权 | 白名单内且 verified → `official` 且可拿特权；白名单内但 unverified → 拒绝；白名单外 → 无特权；篡改清单声明 `official: true` 无效 | `API.md#46-插件管理` · `Registry.Install`、`TrustOfficial` |
| RQ-20261213-11 | 新增特权端点 `PUT /plugin-bridge/v1/sessions/{id}/topic`（权限 `topics.write`），**仅 `official` 插件可用**；写入 `data/topics/` 供 `/topic` 与会话详情读取 | 非 official 插件调用返回 403；official 插件写入成功且 `/topic` 读回一致；owner 不匹配返回 404 | `API.md#46-插件管理` · `Bridge.handleSession`、`TopicStore.Save` |
| RQ-20261213-12 | 归纳更新时机由插件自行决定：宿主不在提问链路上调用、通知或唤醒插件；插件通过 `GET /sessions/{id}/messages` 自行拉取增量（游标由插件自己维护） | `go/internal/chat` 检索 `DigestIncremental`、`digestSession` 0 命中；`go/internal/topic` 目录不存在；提问耗时与是否安装归纳插件无关 | `FLOWS.md#一次提问` · `Service.AskStream` |
| RQ-20261213-13 | 插件写输入框：新增权限 `chat.composer` 与前端 RPC `composer.insert`，插件只能把文本**插入**宿主输入框（模式为 append / prepend / replace_if_empty），用户可编辑、可删除、可不发送；宿主不在发送时调用插件 | 授予 `chat.composer` 的插件可插入文本且输入框可见；未授予 → RPC 被拒；插件无法读取输入框内容；发送请求体与输入框内容逐字节一致 | `MODULES.md#3-web-层` · `composerApplyInsert`、`handlePanelRpc` |
| RQ-20261213-14 | 发送路径零插件调用（反向断言）：`/api/chat` 与 DeepSeek 补全路径上不存在任何插件 HTTP 调用；不存在提示词钩子端点 | 检索 `hooks/prompt`、`PromptHook`、`prompt.before_send`、`prompt.before_reseed`、`chat.prompt.hook` 于 `go/` 与 `go/internal/web/assets/js` 均 0 命中 | `FLOWS.md#一次提问` · `SessionManager.ask` |
| RQ-20261213-15 | 文档同步：基线 `FR-TOPIC-01`~`07` 标注归纳移交官方插件、`FR-SESSION-02` 改为「最后 5 轮问答 + 当前问题（超长按轮降级）」、`FR-PLUGIN-11` 增加 `topics.write` / `chat.composer` 与官方插件校验；知识库 `FLOWS.md` / `MODULES.md` / `INDEX.md` / `API.md` / `project_rules.md` 同步 | `python3 tools/kb_sync.py --verify` 0 断链；`python3 tools/kb_sync.py --verify-requirements` 0 处问题 | `requirements/20261211-project-requirements.md`、`knowledge/FLOWS.md` |
| RQ-20261213-16 | 输入框注入的后端通道（面板未打开时也能用）：新增 `POST /plugin-bridge/v1/composer/insert`（权限 `chat.composer`），插件侧车可直接投递 `{text, mode, marker}`；宿主把内容缓存在待投递队列，前端下一次轮询取走并写入输入框；面板 iframe 的 `composer.insert` RPC 与此端点共用同一队列 | 面板关闭时官方插件调用该端点 → 前端输入框在 3s 内出现文本；未授予 `chat.composer` → 403；队列按 owner 隔离，不串用户 | `API.md#46-插件管理` · `Bridge.handleComposerInsert`、`ComposerHub.Enqueue` |
| RQ-20261213-17 | 注入来源可见：插件插入的文本以 `marker` 包裹（`<!--plugin:{id}-->…<!--/plugin:{id}-->`），前端在输入框上方渲染一行「插件 X 已插入提示词」与「移除」按钮；用户可一键剥离该段 | 插入后出现来源行；点「移除」后输入框回到插入前内容；不同插件插入的段落各自可移除 | `MODULES.md#3-web-层` · `composerRenderNotices`、`composerRemoveSource` |
| RQ-20261213-18 | 主题文档写回后刷新会话列表：`PUT /topic` 成功后宿主标记「会话列表待刷新」，前端下一次轮询 `GET /api/composer/pending` 取走该标记并刷新当前会话标题与列表摘要，无需用户切页 | 写回后列表标题在下一轮轮询（≤3s）内更新；未写回时该标记为 false | `API.md#4-聊天` · `handleComposerPending`、`ComposerHub.MarkSessionsDirty` |

## 3. 范围

- 改哪一层：Go 后端（`chat` / `deepseek` / `web` / `plugin` / `store`）+ 内嵌前端 JS + 需求与知识库文档。
- 以哪套实现为准：归纳生成以官方插件为唯一事实来源；宿主只提供主题文档存储、只读端点、特权写回端点，以及输入框注入通道。
- 入口在哪：删除 `Service.digestSession`、`Service.buildFallbackDocument`、`Importer.writeTopic`、`fallbackTopicDocument`；改写 `buildSeedPrompt`、`trimHistory`；新增 `Registry.Install` 的官方白名单校验、`Bridge` 的 `PUT /topic`、前端 `handlePanelRpc` 的 `composer.insert`。
- 允许改动的文件清单（超出即违规，需先改需求并确认）：
  - `go/internal/chat/chat.go`、`chat_test.go`、`payload_parity_test.go`
  - `go/internal/topic/`（整包删除）
  - `go/internal/deepseek/session_manager.go`、`seed_prompt.go`、`sync.go`、`transcript.go`、`deepseek_test.go`、`parity_test.go`
  - `go/internal/deepseek/testdata/python_expected.json`（移除 recap 期望）、`testdata/seed_fixtures.json`（随 recap 一并删除）
  - `go/internal/plugin/manifest.go`、`bridge.go`、`registry.go`、`audit.go`、`api.go`、`plugin_test.go`
  - `go/internal/web/server.go`、`chat_handlers.go`、`chat_handlers_test.go`、`deepseek_handlers.go`、`deepseek_handlers_test.go`、`jobs.go`、`session_handlers.go`
  - `go/internal/store/summary.go`、`summary_test.go`、`topic_store.go`
  - `go/internal/web/assets/js/core.js`、`sessions.js`、`plugins-panel.js`、`composer.js`、`index.html`
  - `tools/kb_sync.py`（`SCAN_FILES` 补 `composer.js`：`assets` 目录被 `SKIP_PARTS` 跳过，不补则前端锚点无法解析）
  - `knowledge/FLOWS.md`、`MODULES.md`、`INDEX.md`、`API.md`
  - `requirements/20261211-project-requirements.md`、`requirements/README.md`、`.trae/rules/project_rules.md`

## 4. 不做什么

- 不实现发送时提示词钩子：没有 `prompt.before_send` / `prompt.before_reseed` 端点，没有插件链式调用与优先级。
- 宿主不在提问链路里调用、通知或唤醒任何插件（RQ-12）。
- 不改插件仓库（`plugins-private/`）：归纳逻辑与输入框插入的插件侧实现由插件项目自行完成。
- 不删除已有主题文档数据（`data/topics/`）：只停止宿主生成，历史文档保留可读。
- 不删除 `TopicStore` 与 `/topic` 只读端点（RQ-09）。
- 不把 429 当作会话失效（RQ-08）。
- 不改 40 条 `contextMessageWindow` 的正常提问上下文窗口。
- 不新增「插件直接改写发送内容」的能力（插件只能写输入框）。

## 5. 验收方式

- 命令：`cd go && go test ./...`；`python3 tools/kb_sync.py --verify`；`python3 tools/kb_sync.py --verify-requirements`
- 人工检查点：连续提问两轮后 `data/topics/` 不再由宿主新增；制造 `invalid chat session id` 后提问能接着上文；安装非官方插件后提问耗时不变；官方插件写入后 `/topic` 能读回。
- 知识库校验：`python3 tools/kb_sync.py --verify` 必须 0 断链。

## 6. 反向断言（删除 / 移除类需求必填）

| 删除项 | 关联需求 | 目标选择器 / 符号 | 断言位置 | 断言内容 |
|---|---|---|---|---|
| 归纳生成包 | `RQ-20261213-01` | `internal/topic`、`topic.NewUpdater` | `go test ./...` 编译 | 全仓检索 0 命中，目录不存在 |
| 提问链路归纳编排 | `RQ-20261213-02` | `digestSession`、`buildFallbackDocument`、`topicUpdater` | `go/internal/chat/chat_test.go` | 检索 0 命中 |
| 提问结果归纳产物 | `RQ-20261213-03` | `topic_document`、`topic_markdown`、`topic_degraded`、`topic_error` | `go/internal/web/chat_handlers_test.go` 响应键集合用例 | 响应 JSON 不含这 4 键 |
| 同步导入归纳生成 | `RQ-20261213-04` | `writeTopic`、`fallbackTopicDocument`、`generate_topics` | `go/internal/web/deepseek_handlers_test.go` | 检索 0 命中 |
| 前端归纳依赖 | `RQ-20261213-05` | `topic_degraded`、`topic_document` | 前端检索 | `go/internal/web/assets/js` 0 命中 |
| 主题摘要 recap | `RQ-20261213-06` | `recap`、`DefaultMaxRecapChars` | `go/internal/deepseek` 单测 | 检索 0 命中，种子 prompt 无摘要段 |
| 宿主归纳游标 | `RQ-20261213-12` | `DigestIncremental`、`digested_seq` | `go/` 检索 | 检索 0 命中 |
| 发送时提示词钩子 | `RQ-20261213-14` | `hooks/prompt`、`PromptHook`、`prompt.before_send`、`prompt.before_reseed`、`chat.prompt.hook` | `go/` 与前端检索 | 全部 0 命中 |

## 7. 对基线的影响

- 影响类型：删除能力 + 修改既有行为 + 新增能力
- 影响的基线需求编号：`FR-TOPIC-01`~`FR-TOPIC-07`（归纳移交官方插件）、`FR-SESSION-02`（切分注入最后 5 轮并降级）、`FR-ACCOUNT-05`（同步导入不生成主题文档）、`FR-PLUGIN-11`（新增 `topics.write`、`chat.composer`、官方插件校验）
- 是否回写基线：是

## 8. 待确认项

- [x] 「最后 5 个问答」按轮理解，超长按轮降级（用户已确认 ④）
- [x] 429 不作为会话失效（用户已确认 ③）
- [x] 发送路径不调用插件；插件只能写输入框（用户已确认 ⑤）
- [x] 归纳移交官方插件，加官方身份校验，特权只给这一个插件（用户已确认 ⑤）
- [x] 官方插件识别方式：编译期白名单 ID + 来源 `verified` 双条件（用户 2026-12-13「按你的建议来」）
- [x] 官方插件特权范围：仅「写回主题文档」`topics.write`（同上）
- [x] 输入框注入：新增侧车端点 `POST /composer/insert` + 队列，面板关闭时仍可用（RQ-16）（同上）
- [x] 注入来源可见：`marker` 包裹 + 输入框上方来源行与「移除」按钮（RQ-17）（同上）
- [x] 写回后刷新会话列表：`sessions_dirty` 标记 + 前端轮询 `GET /api/composer/pending`（RQ-18）（同上）
- [x] 插件注入文本进入历史：由插件自行用 `marker` 标记并在读取时剔除，宿主不剥离（同上）

## 交付核对（收尾时填写）

| 编号 | 状态 | 证据（符号 / 命令结果 / 人工检查点结论） |
|---|---|---|
| RQ-20261213-01 | 已实现 | `go/internal/topic/` 已整包删除（`concepts.go`/`digest.go`/`outline.go`/`prompt.go`/`updater.go` 及测试均为删除态）；`grep -rn 'internal/topic' go/` 0 命中；`cd go && go build ./... && go test ./...` 通过 |
| RQ-20261213-02 | 已实现 | `grep -rn 'digestSession\|buildFallbackDocument\|topicUpdater' go/internal/chat` 0 命中；`Service.AskStream` 单测 `TestAskStreamEmitsDeltasAndAnswer` PASS |
| RQ-20261213-03 | 已实现 | `chat_handlers_test.go` 的 `TestChatEndpointReturnsContract` 与 `TestChatEndpointStreamsSSE` 均断言响应键集合不含 `topic_degraded`/`topic_error`/`topic_document`/`topic_markdown`，PASS |
| RQ-20261213-04 | 已实现 | `deepseek_handlers_test.go` 断言 `job["generate_topics"]` 必须已移除，PASS；`writeTopic`、`fallbackTopicDocument`、`generateTopics` 于生产代码 0 命中（`generate_topics` 仅出现在该负向断言） |
| RQ-20261213-05 | 已实现 | `grep -rn 'topic_document\|topic_degraded' go/internal/web/assets/js` 0 命中；`renderSessionTitle` 仅用会话标题字段 |
| RQ-20261213-06 | 已实现 | `seed_prompt.go` 的 `buildSeedPrompt` 已无摘要段；`TestParitySeed` 断言种子提示词不含「【主题文档摘要】」且以「【当前问题】」结尾，PASS；`recap`/`DefaultMaxRecapChars` 于生产代码 0 命中，`testdata/python_expected.json` 的 seed 期望已同步移除 |
| RQ-20261213-07 | 已实现 | `TestTrimHistoryKeepsWholeRounds` PASS：12 轮 → 保留 10 条（首 user 尾 assistant，按轮边界切）；`maxChars=4` → 4 条；`maxChars=1` → 2 条（单轮仍超限也保留最后 1 轮）；无单条截断 |
| RQ-20261213-08 | 部分实现 | 实现完成：`InvalidChatSessionError` 由 `client.go`/`completion.go` 在 `invalid chat session id` 时构造，`SessionManager.ask` 捕获后转 `startGeneration` 并回 `Reseeded=true`；`isRetryable` 含 429 且只做退避重试不重开会话。**缺口**：`SessionManager` 依赖硬编码 `DeepSeekOrigin`，无可注入 base URL，暂无对应单测（见遗留） |
| RQ-20261213-09 | 已实现 | `TestTopicStoreRoundTrip`、`TestTopicStoreIsolatesOwners`、`TestTopicStoreRejectsPathTraversal`、`TestTopicDocumentIsolatedPerOwner`、`TestSessionDeleteRemovesTopic` 全部 PASS |
| RQ-20261213-10 | 已实现 | `TestOfficialRequiresWhitelistAndVerified`、`TestPrivilegedPermissionOnlyForOfficial`、`TestReinstallDowngradeRevokesPrivileged` PASS；白名单 + `verified` 双条件由 `Registry.Install` 与 `TrustOfficial` 判定 |
| RQ-20261213-11 | 已实现 | `TestBridgeTopicWriteRequiresOfficialIdentity`（非 official → 403）、`TestBridgeTopicWriteSucceedsForOfficial`（写入后 `/topic` 读回一致）PASS；端点注册于 `Bridge.Register` |
| RQ-20261213-12 | 已实现 | `grep -rn 'DigestIncremental' go/` 0 命中；`go/internal/topic` 目录不存在；`Service.AskStream` 与 `SessionManager.ask` 链路无插件调用 |
| RQ-20261213-13 | 已实现 | `composer.js` 的 `composerApplyInsert` 支持 append/prepend/replace_if_empty 且只写不读；`plugins-panel.js` 的 `handlePanelRpc` 处理 `composer.insert`；`manifest.go` 的 `supportedPermissions` 含 `chat.composer` |
| RQ-20261213-14 | 已实现 | `grep -rn 'hooks/prompt\|PromptHook\|prompt.before_send\|prompt.before_reseed\|chat.prompt.hook' go/` 与前端目录均 0 命中 |
| RQ-20261213-15 | 已实现 | `python3 tools/kb_sync.py --verify` 通过（120 个源文件、11 份文档、0 断链）；`--verify-requirements` 通过（11 份需求文档、151 条需求、0 处问题）；基线 `FR-TOPIC-01`~`07`、`FR-SESSION-02`、`FR-PLUGIN-11`、`FR-ACCOUNT-05` 已回写 |
| RQ-20261213-16 | 已实现 | `TestBridgeComposerInsertQueuesText`（202 + 入队内容与 marker 一致）、`TestBridgeComposerInsertRejectsMissingPermission`（403）、`TestBridgeComposerInsertRejectsEmptyText`（400）、`TestComposerPendingDrainsOwnerQueue`、`TestComposerPendingIsolatedByOwner` 全部 PASS |
| RQ-20261213-17 | 部分实现 | 前端符号已实现：`composer.js` 的 `composerRenderNotices`（渲染「插件 X 已插入提示词」+「移除」）与 `composerRemoveSource`（按 block 剥离并压缩空行）、`composerMarkerClose` 与插件侧剔除规则对齐。**缺口**：无前端自动化测试，UI 人工点检未执行（见遗留） |
| RQ-20261213-18 | 已实现 | `TestComposerPendingDrainsOwnerQueue` 断言 `sessions_dirty=true`；`Bridge.handleTopicWrite` 成功后调用 `ComposerHub.MarkSessionsDirty`；前端 `composerPoll` 在该标记为真时触发 `refreshSessions` |

**遗留（降级说明）**

- RQ-20261213-08：会话失效与 429 的单测未补。原因：`Client` 的请求地址取自常量 `DeepSeekOrigin`，无注入点，补测需先重构 `Client` 增加 base URL 配置。降级后行为不变（实现已按需求落地），仅缺自动化证据；替代验证方式：手工制造 `invalid chat session id` 后提问能接上文。
- RQ-20261213-17：来源行与「移除」按钮无自动化测试。替代验证方式：面板内调用 `composer.insert` 后确认输入框出现来源行，点「移除」后文本回退。

## 变更记录

| 日期 | 变更点 | 依据 | 原因 |
| --- | --- | --- | --- |
| 2026-12-13 | 建立需求文档 | 用户原话①② | 现实现仍在宿主生成归纳、切分时注入归纳摘要，与原始需求不符 |
| 2026-12-13 | RQ-08 收窄为只认会话失效 | 用户原话「因上下文导致被网页端限额：A，429是并发报错，不是限额报错。」 | 429 是并发冲突，不应触发新建会话 |
| 2026-12-13 | RQ-07 增加按轮降级阶梯 | 用户原话「5 条 user + 5 条 assistant 共 10 条消息（按轮）……即10条消息超了，看看8条超，超了就6条，以此类推。」 | 上下文可能超长，需整轮降级而非按字符硬截 |
| 2026-12-13 | 撤销「发送时提示词钩子」方案（原 RQ-11~RQ-15 链式调用、优先级、并行 fan-out） | 用户原话「不应该是在发送时去请求，而应该是插件将提示词加到输入框中，由用户决定是否添加和发送……这样我们就不需要考虑钩子的调用顺序」 | 链式钩子必然需要排序与优先级；改为插件写输入框后，发送路径零插件调用，无排序问题 |
| 2026-12-13 | 新增 RQ-10 官方插件校验、RQ-11 特权写回 `topics.write`、RQ-12 归纳时机由插件自定、RQ-13 输入框注入、RQ-14 发送路径零插件调用 | 用户原话「归纳总结是我们分离出去的插件，等于是官方插件，加一个验证功能，只开发给归纳总结这个唯一插件使用」 | 归纳是唯一需要写回宿主数据的插件，用官方身份校验代替通用钩子框架 |
| 2026-12-13 | 新增 RQ-16 侧车输入框注入端点与队列、RQ-17 注入来源可见、RQ-18 写回后标记刷新会话列表；四项待确认项按推荐方案定案 | 用户原话「按你的建议来」 | 面板关闭时插件仍需注入；用户需要识别并一键移除插件注入段；写回后列表标题需即时刷新 |
| 2026-12-13 | 状态转「已完成」，补 §交付核对逐条证据；RQ-08、RQ-17 标「部分实现」并写降级原因与替代验证方式；同步删除 `testdata/seed_fixtures.json` 与 `python_expected.json` 中的 recap 期望 | 交付闭环要求 | 无逐条证据的「已完成」视为未交付；夹具残留 recap 会与「种子提示词无摘要段」断言矛盾 |