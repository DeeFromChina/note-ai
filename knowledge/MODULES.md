# 模块边界（MODULES）

<!-- kb-sources: go/build.sh, go/cmd/note-ai-migrate/main.go, go/cmd/note-ai/main.go, go/internal/chat/chat.go, go/internal/config/config.go, go/internal/dataformat/format.go, go/internal/deepseek/client.go, go/internal/llm/llm.go, go/internal/responses/responses.go, go/internal/store/session_store.go, go/internal/store/topic_store.go, go/internal/topic/updater.go, go/internal/update/update.go, go/internal/version/version.go, go/internal/web/assets/css/article.css, go/internal/web/assets/css/base.css, go/internal/web/assets/css/chat.css, go/internal/web/assets/css/layout.css, go/internal/web/assets/css/responsive.css, go/internal/web/assets/css/sidebar.css, go/internal/web/assets/css/topic.css, go/internal/web/assets/js/articles.js, go/internal/web/assets/js/chat.js, go/internal/web/assets/js/core.js, go/internal/web/assets/js/deepseek.js, go/internal/web/assets/js/main.js, go/internal/web/assets/js/sessions.js, go/internal/web/assets/js/state.js, go/internal/web/server.go, python/note_ai/web_app.py, release.sh -->

> 每个模块一行：**职责边界 / 依赖方向 / 对外符号**。设计理由与调用时序见 FLOWS.md。

## 1. 主程序入口（go/cmd/note-ai）

| 项 | 内容 |
|---|---|
| 职责 | 解析启动参数、确定根目录与数据目录、校验数据格式、装配 Server、监听端口、打开浏览器 |
| 依赖 | config、dataformat、web、version |
| 对外符号 | `main`、`listen`、`defaultDataDir`、`bundleRoot`、`ensureDataFormat` |
| 边界 | 只做"装配与启动"，不承载业务逻辑 |

## 2. 迁移工具（go/cmd/note-ai-migrate）

| 项 | 内容 |
|---|---|
| 职责 | 把 schema 1 的 `sessions/*.json` 迁移为 schema 2 的分片目录结构；支持 `-dry-run` 校验与 `-purge` 清理归档 |
| 依赖 | dataformat、store |
| 边界 | 独立可执行程序，不依赖 Web 服务；原始文件归档到 `_legacy` 目录而非删除 |

## 3. web 层（go/internal/web）

| 项 | 内容 |
|---|---|
| 职责 | HTTP 路由注册、鉴权中间件、请求解析与响应封装、后台任务管理、前端资源内嵌 |
| 依赖 | chat、deepseek、responses、store、topic、config、version、update |
| 对外符号 | `NewServer`、`Handler`、`buildMux`、`jobManager` |
| 边界 | 只做协议层转换，不直接读写磁盘文件 |

文件分工：

| 文件 | 负责 |
|---|---|
| server.go | 装配、路由、鉴权、会话列表 |
| auth_handlers.go | 注册 / 登录 / 登出 / 下发 token |
| chat_handlers.go | `/api/chat` 与 `/v1/responses` |
| session_handlers.go | 会话详情、分页、标题、置顶、删除 |
| deepseek_handlers.go | 账号、登录、凭据校验、同步 |
| version_handlers.go | 版本与更新状态 |
| jobs.go | 登录 / 同步后台任务状态 |
| embed.go | `go:embed` 内嵌 index.html 与 assets |

前端资源分工（`assets/` 由 `embed.go` 的 `all:assets` 整体内嵌，`index.html` 按顺序引入）：

| 文件 | 负责 |
|---|---|
| go/internal/web/assets/js/state.js | 全局状态 `state` 与 DOM 元素缓存 `elements` |
| go/internal/web/assets/js/core.js | `boot` / `resolveSession` / 认证 / `apiFetch` / `onSubmit` 等基础逻辑 |
| go/internal/web/assets/js/sessions.js | 会话列表、时间分组、分页加载、会话菜单 |
| go/internal/web/assets/js/chat.js | 消息渲染、Markdown、问答导航、主题面板、会话增删改 |
| go/internal/web/assets/js/deepseek.js | DeepSeek 账号与登录、凭据、同步任务、LLM 配置 |
| go/internal/web/assets/js/articles.js | 稿件工作台、文章生成拆分、段落批注、排期发布 |
| go/internal/web/assets/js/main.js | 仅调用 `boot()`，必须最后加载 |
| go/internal/web/assets/css/base.css | 变量、重置、滚动条、品牌标记 |
| go/internal/web/assets/css/layout.css | 页面骨架、侧边导航、稿件列表与表单 |
| go/internal/web/assets/css/article.css | 文章视图、改稿子会话、批注、模态框基础 |
| go/internal/web/assets/css/sidebar.css | 侧边栏、账号菜单、会话项、聊天/主题面板骨架 |
| go/internal/web/assets/css/chat.css | 引导卡片、消息气泡、Markdown 渲染、输入区 |
| go/internal/web/assets/css/topic.css | 主题面板、大纲树、模态框与表单按钮 |
| go/internal/web/assets/css/responsive.css | 响应式断点 |

## 4. chat（go/internal/chat）

| 项 | 内容 |
|---|---|
| 职责 | 编排一次提问：读取历史、裁剪上下文窗口、构造系统提示、调用 LLM、按 `digested_seq` 增量分块归纳主题文档 |
| 依赖 | llm、store、topic、model |
| 对外符号 | `Service`、`Service.Ask`、`Service.digestSession`、`Service.buildFallbackDocument`、`Service.TopicMarkdown` |
| 边界 | 不关心 HTTP，不关心具体 LLM 实现（通过 `llm.Client` 接口） |

关键常量：`contextMessageWindow = 40`（上下文窗口只取最近 40 条消息）。

## 5. deepseek（go/internal/deepseek）

| 项 | 内容 |
|---|---|
| 职责 | 与 DeepSeek 网页端交互的全链路：浏览器登录抓凭据、PoW 求解、SSE 流式补全、截断续写、历史同步导入 |
| 依赖 | store、topic、model；子模块 pow-solver |
| 对外符号 | `Client`、`Client.Complete`、`ExtractCredentialsFromBrowser`、`CredentialStore`、`LinkStore`、`Importer` |
| 边界 | 只负责"如何拿到回答"与"如何同步历史"，不决定业务呈现 |

文件分工：

| 文件 | 负责 |
|---|---|
| client.go | HTTP 客户端、浏览器请求头、错误类型 |
| completion.go | 补全主流程、流式接收、截断续写、重试退避 |
| stream.go | SSE 解析、增量分发 |
| pow.go | PoW 挑战解析与求解 |
| browser_login.go | Chrome 启动、CDP 连接、凭据提取 |
| credentials.go | 账号凭据存储与切换 |
| link_store.go | 本地会话 ↔ 远端会话 ID 映射 |
| sync.go | 历史会话同步导入 |
| seed_prompt.go | 续写种子提示词构造 |
| transcript.go | 会话记录解析、问答轮次切分 |

## 6. responses（go/internal/responses）

| 项 | 内容 |
|---|---|
| 职责 | 对外暴露 OpenAI Responses API 兼容形态：请求解析、响应 id 编解码、SSE 渲染、token 估算 |
| 依赖 | deepseek |
| 对外符号 | `Service`、`Service.Create`、`Service.Stream`、`RenderSSE`、`BuildResponseID`、`ParseResponseID` |
| 边界 | 兼容层，不改变底层补全行为 |

## 7. llm（go/internal/llm）

| 项 | 内容 |
|---|---|
| 职责 | LLM 客户端抽象：`Client` 接口 + OpenAI 兼容实现 + 离线 Demo 实现；输出被 `finish_reason=length` 截断时自动翻倍 `max_tokens` 重试 |
| 依赖 | 无（最底层） |
| 对外符号 | `Client`、`OpenAICompatibleClient`、`DemoClient`、`Message`、`Options`、`nextMaxTokens` |
| 边界 | 不感知业务；`DemoClient` 用于无网络/无 key 时的本地演示；重试上限 3 次、`max_tokens` 封顶 `maxTokensCeiling`(16384) |

## 8. store（go/internal/store）

| 项 | 内容 |
|---|---|
| 职责 | 会话与主题文档的持久化：分片读写、分页、按 seq 范围增量读取、缓存、按所有者隔离、路径安全校验 |
| 依赖 | model、dataformat |
| 对外符号 | `SessionStore`、`SessionStore.LoadRange`、`SessionStore.LastSeq`、`TopicStore`、`ArticleStore`、`ValidateSessionID`、`RenderTopicMarkdown` |
| 边界 | 只管"存与取"，不关心数据语义；所有磁盘路径经 `ValidateSessionID` 校验防穿越 |

文件分工：

| 文件 | 负责 |
|---|---|
| session_store.go | 会话元数据、分页、追加、标题/置顶/删除等对外 API |
| session_segment.go | 分片读写、索引重建、JSON 行编解码等底层 IO |
| topic_store.go | 主题文档读写 |
| article_store.go | 稿件文件读写 |
| llm_config_store.go | LLM 模型配置持久化 |
| notify_store.go | 通知记录 |
| timeutil.go | 时间解析与格式化工具 |

## 9. topic（go/internal/topic）

| 项 | 内容 |
|---|---|
| 职责 | 依据对话增量生成/刷新主题文档：增量分块归纳、大纲合并、建议引擎、提示词构造 |
| 依赖 | llm、model、store |
| 对外符号 | `Updater`、`SuggestionEngine`、`mergeOutlineNodes`、`buildSummaryPrompt`、`buildDigestPrompt`、`DigestIncremental`、`DigestReadBatch` |
| 边界 | 只产出 `model.TopicDocument`，落盘由 store 负责 |

文件分工：

| 文件 | 负责 |
|---|---|
| outline.go | 大纲合并算法、建议引擎 |
| concepts.go | 概念词典与展示顺序（领域业务数据，与算法分离） |
| prompt.go | 摘要 / 精炼 / 增量归纳提示词构造 |
| updater.go | 全量归纳 `Update`，以及 token 预算等共用辅助 |
| digest.go | 增量分块归纳：`DigestIncremental`、`splitDigestChunks`、`mergeDigestDocument` |

## 9.5 article（go/internal/article）

| 项 | 内容 |
|---|---|
| 职责 | 稿件工作台业务层：从会话归纳生成文章、单会话多稿件拆分、段落正文更新、排期状态流转、改稿子会话、Markdown 导出 |
| 依赖 | llm、model、store |
| 对外符号 | `Service`、`NewService`、`Service.Generate`、`Service.Split`、`Service.Regenerate`、`Service.UpdateSegment`、`Service.UpdatePlan`、`Service.Revise`、`Service.Markdown` |
| 边界 | 只读写 `data/articles/` 下的稿件文件，**不改动** `sessions/` 与 `topics/`；改稿子会话存于稿件自身 `SubChat`，与源会话隔离 |

文件分工：

| 文件 | 负责 |
|---|---|
| article.go | 归纳映射、段落构建、生成/拆分/重新生成、段落与排期更新、改稿、Markdown 导出 |
| article_test.go | 纯函数测试：状态映射、去重、兜底段落、Markdown 导出 |

## 10. dataformat（go/internal/dataformat）

| 项 | 内容 |
|---|---|
| 职责 | 数据格式版本标记：读写 `.data-version.json`、检测旧格式、给出迁移提示；并集中定义数据目录的磁盘布局名 |
| 依赖 | 无 |
| 对外符号 | `CurrentSchema`、`Read`、`Write`、`EnsureCurrent`、`HasLegacySessions`、`SessionsDir`、`TopicsDir`、`ArticlesDir` |
| 边界 | 只判断"能不能启动"，不做实际迁移（迁移在 cmd/note-ai-migrate） |

关键常量：`CurrentSchema = 2`、`MarkerFileName = ".data-version.json"`、`LegacySchema = 1`。

磁盘布局契约常量：`SessionsDirName`、`TopicsDirName`、`ArticlesDirName`、`ArchiveDirName`。这三个名字被 store（读写）、migrate（归档）、dataformat（旧格式检测）共同依赖，**必须以此处为唯一事实来源**，不要在其他包内重复写字面量。

## 11. config（go/internal/config）

| 项 | 内容 |
|---|---|
| 职责 | 读取 `.env` 与环境变量，生成 `Settings` |
| 依赖 | 无 |
| 对外符号 | `Settings`、`FromEnv`、`LoadDotEnv` |
| 边界 | 只做配置加载与默认值填充 |

## 12. update / version

| 模块 | 职责 | 对外符号 |
|---|---|---|
| go/internal/update | 对比 GitHub 最新 tag，判断是否有新版本 | `Checker`、`Checker.Status` |
| go/internal/version | 版本号变量，构建时由 ldflags 注入 | `Version`、`Current` |

## 13. pow-solver（go/pow-solver）

| 项 | 内容 |
|---|---|
| 职责 | 独立的 DeepSeek PoW 求解子模块（含定制 Keccak 实现与命令行入口） |
| 依赖 | 无（独立 go.mod） |
| 对外符号 | `Challenge`、`Solve`、`DeepSeekHash` |
| 边界 | 可单独构建与基准测试，不依赖主模块 |

## 14. Python 参考实现（python/note_ai）

| 项 | 内容 |
|---|---|
| 职责 | Go 版的历史行为参考：曾用于对照接口与数据格式 |
| 依赖 | 独立 pyproject.toml |
| 对外符号 | `create_app`、`NoteAIWebApp`、`main` |
| 边界 | **本地参考物，不入库、不发布、不参与 CI** |

重要事实（避免误判）：

- `python/` 被 `.gitignore` 显式排除，标注为 "local-only reference material (not published)"，**git 跟踪文件数为 0**。
- `go/build.sh` 不打包它，`release.sh` 不涉及它，GitHub Actions 不运行它。
- 因此它**不能**充当"持续对齐基准"——没有版本控制与 CI 保障的代码无法保证与 Go 版同步。
- 其前端 `python/note_ai/web/` 停留在旧版本（缺少 `update-pill`、`chat-nav` 等组件），已与 `go/internal/web/` 实质分叉。
- 结论：修改 Go 版时**无需**同步此目录；如需复用其中逻辑，应先评估是否值得迁移进主仓。