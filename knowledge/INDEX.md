# 项目知识库索引（INDEX）

<!-- kb-sources: docs/prototype-workspace.html, go/build.sh, go/cmd/note-ai-migrate/main.go, go/cmd/note-ai-migrate/main_test.go, go/cmd/note-ai/main.go, go/cmd/note-ai/main_test.go, go/internal/article/article.go, go/internal/article/article_test.go, go/internal/auth/auth.go, go/internal/chat/chat.go, go/internal/chat/chat_test.go, go/internal/chat/payload_parity_test.go, go/internal/config/config.go, go/internal/dataformat/format.go, go/internal/deepseek/browser_login.go, go/internal/deepseek/client.go, go/internal/deepseek/completion.go, go/internal/deepseek/credentials.go, go/internal/deepseek/decode.go, go/internal/deepseek/deepseek_test.go, go/internal/deepseek/httpget.go, go/internal/deepseek/jsonutil.go, go/internal/deepseek/link_store.go, go/internal/deepseek/parity_test.go, go/internal/deepseek/pow.go, go/internal/deepseek/pow_test.go, go/internal/deepseek/process_unix.go, go/internal/deepseek/process_windows.go, go/internal/deepseek/realdata_verify_test.go, go/internal/deepseek/seed_prompt.go, go/internal/deepseek/session_manager.go, go/internal/deepseek/stream.go, go/internal/deepseek/stream_test.go, go/internal/deepseek/sync.go, go/internal/deepseek/transcript.go, go/internal/llm/llm.go, go/internal/llm/llm_test.go, go/internal/model/model.go, go/internal/responses/responses.go, go/internal/responses/responses_test.go, go/internal/store/article_store.go, go/internal/store/llm_config_store.go, go/internal/store/notify_store.go, go/internal/store/notify_store_test.go, go/internal/store/session_segment.go, go/internal/store/session_store.go, go/internal/store/store_test.go, go/internal/store/timeutil.go, go/internal/store/timeutil_test.go, go/internal/store/topic_store.go, go/internal/topic/concepts.go, go/internal/topic/digest.go, go/internal/topic/digest_test.go, go/internal/topic/outline.go, go/internal/topic/prompt.go, go/internal/topic/updater.go, go/internal/topic/updater_test.go, go/internal/update/update.go, go/internal/update/update_test.go, go/internal/version/version.go, go/internal/web/article_handlers.go, go/internal/web/assets/css/article.css, go/internal/web/assets/css/base.css, go/internal/web/assets/css/chat.css, go/internal/web/assets/css/layout.css, go/internal/web/assets/css/responsive.css, go/internal/web/assets/css/sidebar.css, go/internal/web/assets/css/topic.css, go/internal/web/assets/js/articles.js, go/internal/web/assets/js/chat.js, go/internal/web/assets/js/core.js, go/internal/web/assets/js/deepseek.js, go/internal/web/assets/js/main.js, go/internal/web/assets/js/sessions.js, go/internal/web/assets/js/state.js, go/internal/web/auth_handlers.go, go/internal/web/auth_handlers_test.go, go/internal/web/chat_handlers.go, go/internal/web/chat_handlers_test.go, go/internal/web/deepseek_handlers.go, go/internal/web/deepseek_handlers_test.go, go/internal/web/embed.go, go/internal/web/index.html, go/internal/web/jobs.go, go/internal/web/llm_handlers.go, go/internal/web/llm_handlers_test.go, go/internal/web/server.go, go/internal/web/session_handlers.go, go/internal/web/session_paging_test.go, go/internal/web/topic_isolation_test.go, go/internal/web/version_handlers.go, go/internal/web/version_handlers_test.go, go/pow-solver/bench_test.go, go/pow-solver/build.sh, go/pow-solver/cmd/pow-solver/main.go, go/pow-solver/keccak.go, go/pow-solver/solve.go, go/pow-solver/solve_test.go, python/note_ai/__init__.py, python/note_ai/auth.py, python/note_ai/chat_service.py, python/note_ai/cli.py, python/note_ai/config.py, python/note_ai/deepseek_credentials.py, python/note_ai/deepseek_pow.py, python/note_ai/deepseek_request_queue.py, python/note_ai/deepseek_session_manager.py, python/note_ai/deepseek_web_client.py, python/note_ai/llm_client.py, python/note_ai/models.py, python/note_ai/outline.py, python/note_ai/responses_service.py, python/note_ai/storage.py, python/note_ai/topic_document.py, python/note_ai/web/index.html, python/note_ai/web_app.py, python/scripts/gen_parity_fixtures.py, python/tests/test_auth.py, python/tests/test_chat_service.py, python/tests/test_chat_service_deepseek.py, python/tests/test_deepseek_credentials.py, python/tests/test_deepseek_session_manager.py, python/tests/test_deepseek_web_client.py, python/tests/test_responses_endpoint.py, python/tests/test_responses_service.py, python/tests/test_storage_security.py, python/tests/test_web_app.py, release.sh, scripts/diff_live_apis.py, scripts/diff_session_writes.py, tools/kb_sync.py -->

> **这是定位代码的第一入口。** 先在这里查表，命中后直接读目标文件对应符号，不要全局扫描。
> 未命中时才用 Grep / SearchCodebase，命中后请把新条目补回本文件。

## 锚点约定

| 写法 | 含义 | 如何定位 |
|---|---|---|
| `符号:名称` | 函数 / 类型 / 常量 | 在 `SYMBOLS.md` 查行号，或直接读文件内该符号 |
| `章节:标题` | 文档或 HTML 的章节 | 在目标文件中搜索该标题 |
| `文件全文` | 短文件（<200 行） | 直接读该文件 |

> 正文与 INDEX 一律**禁止写行号**，行号随代码移动会失效；精确行号只在 `SYMBOLS.md` 里由脚本生成。

---

## 表 A：按任务查

### A1 启动与运行

| 我想… | 目标文件 | 锚点 |
|---|---|---|
| 看程序启动流程 | go/cmd/note-ai/main.go | 符号:main |
| 看端口怎么定（8000 起顺延） | go/cmd/note-ai/main.go | 符号:listen |
| 看数据目录在不同平台怎么选 | go/cmd/note-ai/main.go | 符号:defaultDataDir |
| 看 macOS .app 里根目录怎么识别 | go/cmd/note-ai/main.go | 符号:bundleRoot |
| 看启动时如何校验数据格式 | go/cmd/note-ai/main.go | 符号:ensureDataFormat |
| 看浏览器怎么被自动打开 | go/cmd/note-ai/main.go | 符号:openInBrowser |
| 看日志重定向到文件 | go/cmd/note-ai/main.go | 符号:redirectLog |
| 看 Python 版命令行入口 | python/note_ai/cli.py | 符号:main |
| 看 Python 版 Web 服务启动 | python/note_ai/cli.py | 符号:_run_server |

### A2 HTTP 服务与路由

| 我想… | 目标文件 | 锚点 |
|---|---|---|
| 看所有路由怎么注册 | go/internal/web/server.go | 符号:buildMux |
| 看鉴权中间件与公开路径白名单 | go/internal/web/server.go | 符号:isPublicPath |
| 看服务初始化装配各模块 | go/internal/web/server.go | 符号:NewServer |
| 看会话列表与详情接口 | go/internal/web/session_handlers.go | 符号:handleSession |
| 看会话标题修改 | go/internal/web/session_handlers.go | 符号:handleSessionTitle |
| 看会话置顶 | go/internal/web/session_handlers.go | 符号:handleSessionPin |
| 看会话删除 | go/internal/web/session_handlers.go | 符号:handleSessionDelete |
| 看分页参数怎么解析 | go/internal/web/session_handlers.go | 符号:pageLimit / 符号:pageBeforeSeq |
| 看聊天接口 | go/internal/web/chat_handlers.go | 符号:handleChat |
| 看聊天接口 SSE 流式输出 | go/internal/web/chat_handlers.go | 符号:streamChat |
| 看思考/联网开关如何解析 | go/internal/web/chat_handlers.go | 符号:chatOptionsFromPayload |
| 看 Responses 兼容接口 | go/internal/web/chat_handlers.go | 符号:handleResponses |
| 看模型配置（API Key / Base URL / 超时 / 输出上限）读写接口 | go/internal/web/llm_handlers.go | 符号:handleLLMConfig |
| 看模型列表自动获取接口 | go/internal/web/llm_handlers.go | 符号:handleLLMModels |
| 看上游 `/models` 拉取与解析 | go/internal/llm/llm.go | 符号:ListModels |
| 看单轮 max_tokens 限制与截断重试 | go/internal/llm/llm.go | 符号:CreateChatCompletionWithOptions |
| 看模型配置如何覆盖启动配置 | go/internal/web/server.go | 符号:applyLLMConfig |
| 看认证接口 | go/internal/web/auth_handlers.go | 文件全文 |
| 看版本接口 | go/internal/web/version_handlers.go | 文件全文 |
| 看前端资源怎么内嵌 | go/internal/web/embed.go | 文件全文 |
| 看 Python 版路由分发 | python/note_ai/web_app.py | 符号:NoteAIWebApp.handle |

### A3 聊天与 LLM

| 我想… | 目标文件 | 锚点 |
|---|---|---|
| 看一次提问的完整处理 | go/internal/chat/chat.go | 符号:Service.Ask |
| 看流式提问与回调 | go/internal/chat/chat.go | 符号:Service.AskStream / 符号:StreamCallbacks |
| 看上下文窗口怎么截断 | go/internal/chat/chat.go | 符号:contextMessageWindow |
| 看系统提示词怎么构造 | go/internal/chat/chat.go | 符号:buildSystemPrompt |
| 看 LLM 抽象与 OpenAI 实现 | go/internal/llm/llm.go | 符号:Client |
| 看无 API Key 时的演示实现 | go/internal/chat/chat.go | 符号:DefaultClient |
| 看 OpenAI Responses API 兼容层 | go/internal/responses/responses.go | 符号:Service.Create |
| 看流式响应如何组装 SSE | go/internal/responses/responses.go | 符号:RenderSSE |
| 看 response id 的编解码 | go/internal/responses/responses.go | 符号:BuildResponseID / 符号:ParseResponseID |

### A4 DeepSeek 网页端集成

| 我想… | 目标文件 | 锚点 |
|---|---|---|
| 看补全请求主流程（含重试） | go/internal/deepseek/completion.go | 符号:Complete |
| 看思考/联网开关参数定义 | go/internal/deepseek/completion.go | 符号:CompletionOptions |
| 看单次请求与流式接收 | go/internal/deepseek/completion.go | 符号:completeOnce |
| 看回答被截断后如何续写 | go/internal/deepseek/completion.go | 符号:resumeTruncatedAnswer |
| 看是否需要续写的判定 | go/internal/deepseek/completion.go | 符号:needsContinue |
| 看 SSE 流如何解析 | go/internal/deepseek/stream.go | 符号:splitSSEBlocks |
| 看 PoW 挑战怎么求解 | go/internal/deepseek/pow.go | 符号:SolvePow |
| 看浏览器登录抓取凭据 | go/internal/deepseek/browser_login.go | 符号:ExtractCredentialsFromBrowser |
| 看账号凭据怎么存取 | go/internal/deepseek/credentials.go | 符号:CredentialStore |
| 看会话链接（本地 ↔ 远端） | go/internal/deepseek/link_store.go | 符号:LinkStore |
| 看历史会话同步导入 | go/internal/deepseek/sync.go | 符号:Importer.Sync |
| 看续写种子提示词构造 | go/internal/deepseek/seed_prompt.go | 符号:buildSeedPrompt |
| 看会话记录解析与轮次切分 | go/internal/deepseek/transcript.go | 符号:parseTranscript |
| 看账号/登录/同步接口 | go/internal/web/deepseek_handlers.go | 符号:handleDeepseekLogin |
| 看后台任务状态管理 | go/internal/web/jobs.go | 符号:jobManager |

### A5 存储与数据格式

| 我想… | 目标文件 | 锚点 |
|---|---|---|
| 看会话文件布局与分片 | go/internal/store/session_store.go | 符号:NewSessionStore |
| 看会话 ID 校验（防路径穿越） | go/internal/store/session_store.go | 符号:ValidateSessionID |
| 看会话分页读取 | go/internal/store/session_store.go | 符号:SessionStore.LoadPage |
| 看会话追加写入 | go/internal/store/session_store.go | 符号:SessionStore.Append |
| 看按所有者隔离目录 | go/internal/store/session_store.go | 符号:ownerDirName |
| 看主题文档读写与缓存 | go/internal/store/topic_store.go | 符号:TopicStore.Load |
| 看主题 Markdown 渲染 | go/internal/store/topic_store.go | 符号:RenderTopicMarkdown |
| 看 schema 版本标记读写 | go/internal/dataformat/format.go | 符号:Read / 符号:Write |
| 看旧格式（schema 1）检测 | go/internal/dataformat/format.go | 符号:HasLegacySessions |
| 看当前 schema 常量 | go/internal/dataformat/format.go | 符号:CurrentSchema |

### A6 主题文档生成

| 我想… | 目标文件 | 锚点 |
|---|---|---|
| 看主题文档如何随对话更新 | go/internal/chat/chat.go | 符号:Service.digestSession |
| 看增量归纳如何按 seq 游标续传 | go/internal/topic/digest.go | 符号:DigestIncremental |
| 看对话如何切分成归纳块 | go/internal/topic/digest.go | 符号:splitDigestChunks |
| 看增量块如何并进已有文档 | go/internal/topic/digest.go | 符号:mergeDigestDocument |
| 看按 seq 范围读取增量消息 | go/internal/store/session_store.go | 符号:SessionStore.LoadRange |
| 看全量归纳（同步导入用） | go/internal/topic/updater.go | 符号:Updater.Update |
| 看大纲合并与建议 | go/internal/topic/outline.go | 符号:mergeOutlineNodes |
| 看大纲节点如何淘汰与状态降级 | go/internal/topic/outline.go | 符号:pruneNodes |
| 看节点命中/未命中计数如何跨轮继承 | go/internal/topic/updater.go | 符号:inheritState |
| 看多久触发一次完整重建 | go/internal/topic/outline.go | 符号:needsRebuild |
| 看概念词典（业务词条，改词条找这里） | go/internal/topic/concepts.go | 符号:conceptGroups |
| 看概念展示顺序 | go/internal/topic/concepts.go | 符号:conceptOrder |
| 看主题提示词构造 | go/internal/topic/prompt.go | 符号:buildSummaryPrompt |
| 看增量归纳提示词构造 | go/internal/topic/prompt.go | 符号:buildDigestPrompt |

### A6.5 稿件与排期

| 我想… | 目标文件 | 锚点 |
|---|---|---|
| 看稿件怎么从会话归纳生成 | go/internal/article/article.go | 符号:Service.Generate |
| 看归纳条目如何映射为文章段落 | go/internal/article/article.go | 符号:flattenOutline / 符号:buildSegments |
| 看会话无 outline 时的兜底归纳 | go/internal/article/article.go | 符号:fallbackSummary |
| 看单会话多稿件怎么拆分 | go/internal/article/article.go | 符号:Service.Split |
| 看稿件重新生成 | go/internal/article/article.go | 符号:Service.Regenerate |
| 看段落正文直接改写 | go/internal/article/article.go | 符号:Service.UpdateSegment |
| 看排期与状态流转 | go/internal/article/article.go | 符号:Service.UpdatePlan |
| 看改稿子会话（全文 / 单段） | go/internal/article/article.go | 符号:Service.Revise |
| 看稿件导出 Markdown | go/internal/article/article.go | 符号:articleMarkdown / 符号:Service.Markdown |
| 看稿件存储布局与缓存 | go/internal/store/article_store.go | 符号:ArticleStore |
| 看稿件接口路由与参数 | go/internal/web/article_handlers.go | 符号:handleArticles |
| 看稿件数据结构定义 | go/internal/model/model.go | 符号:Article / 符号:ArticleSegment / 符号:ArticlePlan |
| 看稿件目录约定 | go/internal/dataformat/format.go | 符号:ArticlesDir |

### A7 配置与构建发布

| 我想… | 目标文件 | 锚点 |
|---|---|---|
| 看环境变量怎么加载 | go/internal/config/config.go | 符号:FromEnv |
| 看 .env 解析规则 | go/internal/config/config.go | 符号:LoadDotEnv |
| 看全部配置字段 | go/internal/config/config.go | 符号:Settings |
| 看跨平台构建与打包 | go/build.sh | 文件全文 |
| 看 Windows 图标资源生成 | go/build.sh | 符号:ensure_windows_resources |
| 看 macOS .app 组装 | go/build.sh | 符号:package_macos_app |
| 看发版流程 | release.sh | 文件全文 |
| 看图标怎么生成 | go/assets/icon/make_icon.py | 文件全文 |

### A8 测试与对齐

| 我想… | 目标文件 | 锚点 |
|---|---|---|
| 看 Go 与 Python 行为对齐测试 | go/internal/chat/payload_parity_test.go | 文件全文 |
| 看增量归纳切块 / 游标续传测试 | go/internal/topic/digest_test.go | 文件全文 |
| 看归纳失败兜底与长会话多块测试 | go/internal/chat/chat_test.go | 符号:TestAskFallsBackWhenFirstChunkFails / 符号:TestAskDigestsLongConversationInMultipleChunks |
| 看 LoadRange 游标读取测试 | go/internal/store/store_test.go | 符号:TestSessionStoreLoadRangeFollowsSeqCursor |
| 看 max_tokens 截断重试测试 | go/internal/llm/llm_test.go | 文件全文 |
| 看 SSE 解析测试 | go/internal/deepseek/stream_test.go | 文件全文 |
| 看 PoW 求解测试 | go/internal/deepseek/pow_test.go | 文件全文 |
| 看会话分页测试 | go/internal/web/session_paging_test.go | 文件全文 |
| 看主题隔离测试 | go/internal/web/topic_isolation_test.go | 文件全文 |
| 看生成对齐夹具的脚本 | python/scripts/gen_parity_fixtures.py | 文件全文 |
| 看 Go/Python 接口差异对比 | scripts/diff_live_apis.py | 文件全文 |
| 看 Go/Python 写入差异对比 | scripts/diff_session_writes.py | 文件全文 |

---

## 表 B：按模块查

| 模块 | 目录 | 职责 | 详见 |
|---|---|---|---|
| 主程序入口 | go/cmd/note-ai | 参数解析、数据格式校验、启动服务 | MODULES.md#1 |
| 迁移工具 | go/cmd/note-ai-migrate | schema 1 → 2 迁移 | MODULES.md#2 |
| web 层 | go/internal/web | HTTP 路由、鉴权、请求处理、前端内嵌 | MODULES.md#3 |
| chat | go/internal/chat | 提问编排、上下文窗口、主题联动 | MODULES.md#4 |
| deepseek | go/internal/deepseek | 网页端登录、PoW、补全、同步 | MODULES.md#5 |
| responses | go/internal/responses | OpenAI Responses API 兼容 | MODULES.md#6 |
| llm | go/internal/llm | LLM 客户端抽象 | MODULES.md#7 |
| store | go/internal/store | 会话与主题持久化 | MODULES.md#8 |
| topic | go/internal/topic | 主题文档生成 | MODULES.md#9 |
| article | go/internal/article | 稿件生成、拆分、批注、改稿、排期 | MODULES.md#9.5 |
| dataformat | go/internal/dataformat | schema 版本标记 | MODULES.md#10 |
| config | go/internal/config | 配置加载 | MODULES.md#11 |
| update / version | go/internal/update, go/internal/version | 版本检查与版本号 | MODULES.md#12 |
| pow-solver | go/pow-solver | 独立 PoW 求解子模块 | MODULES.md#13 |
| Python 参考实现 | python/note_ai | Go 版行为对齐基准 | MODULES.md#14 |

---

## 表 C：按符号查

不手写，直接查 `SYMBOLS.md`（由 `tools/kb_sync.py --update` 全自动生成）。

---

## 表 E：按文件查（全量覆盖）

> 表 A 按"任务"给入口，本表按"文件"兜底。**任何扫描范围内的源文件在本表都有一行**，索引覆盖率 108/108（含 `docs/prototype-workspace.html`）。

### E1 Go 主程序与入口

| 文件 | 职责 |
|---|---|
| go/cmd/note-ai/main.go | 启动装配：根目录、数据目录、格式校验、端口、开浏览器 |
| go/cmd/note-ai/main_test.go | 入口层测试（根目录识别、端口选择） |
| go/cmd/note-ai-migrate/main.go | schema 1 → 2 迁移 CLI（dry-run / purge） |
| go/cmd/note-ai-migrate/main_test.go | 迁移逻辑测试 |

### E2 web 层

| 文件 | 职责 |
|---|---|
| go/internal/web/server.go | 路由注册、鉴权中间件、Server 装配 |
| go/internal/web/auth_handlers.go | 注册 / 登录 / 登出 / 当前用户 |
| go/internal/web/session_handlers.go | 会话详情、分页、标题、置顶、删除 |
| go/internal/web/chat_handlers.go | `/api/chat` 与 `/v1/responses`（含 SSE） |
| go/internal/web/llm_handlers.go | `/api/llm/config` 模型配置读写（API Key / Base URL / Model）、`/api/llm/models` 模型列表拉取 |
| go/internal/web/deepseek_handlers.go | 凭据、账号、登录任务、同步任务 |
| go/internal/web/version_handlers.go | 版本与更新状态 |
| go/internal/web/jobs.go | 登录 / 同步后台任务状态管理 |
| go/internal/web/embed.go | `go:embed` 内嵌前端资源 |
| go/internal/web/index.html | 前端页面骨架（内嵌资源源文件） |
| go/internal/web/assets/js/state.js | 前端全局状态与 DOM 元素缓存（`state` / `elements`） |
| go/internal/web/assets/js/core.js | 启动、认证、基础工具（`boot` / `onAuthSubmit` / `apiFetch` / `onSubmit`） |
| go/internal/web/assets/js/sessions.js | 会话列表、分组、加载与会话菜单（`refreshSessions` / `renderSessions` / `onSessionMenuAction`） |
| go/internal/web/assets/js/chat.js | 消息渲染、Markdown（含表格与嵌套列表）、思考过程分段、导航、主题面板与会话增删改（`renderMarkdown` / `renderTable` / `splitTableRow` / `isTableSeparator` / `formatInline` / `splitThinking` / `renderThinking` / `renderTopic` / `appendMessages`） |
| go/internal/web/assets/js/deepseek.js | DeepSeek 账号、登录、凭据与同步任务、LLM 配置（`renderAccountMenu` / `saveLLMConfig` / `pollHistorySync`） |
| go/internal/web/assets/js/articles.js | 稿件工作台、文章生成拆分、段落批注、排期发布（`renderWorks` / `renderArticleBody` / `renderArticleRail`） |
| go/internal/web/assets/js/main.js | 入口调用（`boot()`），必须最后加载 |
| go/internal/web/assets/css/base.css | 全局变量、基础重置、滚动条（含 `.brand-mark` 品牌标记） |
| go/internal/web/assets/css/layout.css | 页面骨架、侧边导航、稿件列表与表单 |
| go/internal/web/assets/css/article.css | 文章视图、改稿子会话、批注与模态框基础 |
| go/internal/web/assets/css/sidebar.css | 侧边栏、账号菜单、会话项、聊天/主题面板骨架 |
| go/internal/web/assets/css/chat.css | 引导卡片、消息气泡、Markdown 渲染、输入区 |
| go/internal/web/assets/css/topic.css | 主题面板、大纲树、模态框与表单按钮 |
| go/internal/web/assets/css/responsive.css | 响应式断点（1080px / 920px） |
| go/internal/web/auth_handlers_test.go | 认证接口测试 |
| go/internal/web/chat_handlers_test.go | 聊天接口测试 |
| go/internal/web/llm_handlers_test.go | 模型配置接口测试（鉴权 / 保存 / 持久化 / 清除） |
| go/internal/web/deepseek_handlers_test.go | DeepSeek 接口测试 |
| go/internal/web/version_handlers_test.go | 版本接口测试 |
| go/internal/web/session_paging_test.go | 会话分页测试 |
| go/internal/web/topic_isolation_test.go | 主题文档按 owner 隔离测试 |

### E3 chat / auth / model

| 文件 | 职责 |
|---|---|
| go/internal/chat/chat.go | 提问编排：上下文窗口、主题联动、DeepSeek 单链路（无付费兜底） |
| go/internal/chat/chat_test.go | 提问编排测试（含增量归纳失败兜底、跨批续传、长会话多块、超长消息切分） |
| go/internal/chat/payload_parity_test.go | Go 与 Python 请求载荷对齐测试 |
| go/internal/auth/auth.go | 用户名 / 密码校验与哈希 |
| go/internal/model/model.go | 核心数据模型：消息、大纲节点、主题文档、会话记录 |

### E4 deepseek

| 文件 | 职责 |
|---|---|
| go/internal/deepseek/client.go | HTTP 客户端、浏览器请求头、错误类型 |
| go/internal/deepseek/completion.go | 补全主流程、流式接收、截断续写、重试退避 |
| go/internal/deepseek/stream.go | SSE 解析与增量分发 |
| go/internal/deepseek/pow.go | PoW 挑战解析与求解 |
| go/internal/deepseek/browser_login.go | Chrome 启动、CDP 连接、凭据提取 |
| go/internal/deepseek/credentials.go | 账号凭据存储与切换 |
| go/internal/deepseek/link_store.go | 本地会话 ↔ 远端会话 ID 映射 |
| go/internal/deepseek/sync.go | 历史会话同步导入 |
| go/internal/deepseek/session_manager.go | 会话级生成管理：续写轮次、重置 |
| go/internal/deepseek/seed_prompt.go | 续写种子提示词构造 |
| go/internal/deepseek/transcript.go | 会话记录解析与问答轮次切分 |
| go/internal/deepseek/decode.go | JSON 字节解码辅助 |
| go/internal/deepseek/httpget.go | 简单 GET（原始字节 / JSON） |
| go/internal/deepseek/jsonutil.go | 原子写 JSON、时间格式转换 |
| go/internal/deepseek/process_unix.go | Unix 平台进程控制（构建标签） |
| go/internal/deepseek/process_windows.go | Windows 平台进程控制（构建标签） |
| go/internal/deepseek/deepseek_test.go | DeepSeek 模块测试 |
| go/internal/deepseek/parity_test.go | 与 Python 版行为对齐测试 |
| go/internal/deepseek/realdata_verify_test.go | 真实数据校验测试 |
| go/internal/deepseek/pow_test.go | PoW 求解测试 |
| go/internal/deepseek/stream_test.go | SSE 解析测试 |

### E5 store

| 文件 | 职责 |
|---|---|
| go/internal/store/session_store.go | 会话元数据、分页、追加、标题/置顶/删除等对外 API |
| go/internal/store/session_segment.go | 分片文件读写、段名解析、meta 读写等底层 IO |
| go/internal/store/topic_store.go | 主题文档读写与 Markdown 渲染 |
| go/internal/store/article_store.go | 稿件读写、按 owner 目录隔离、缓存 |
| go/internal/store/llm_config_store.go | LLM 模型配置（`llm_config.json`）读写与清除 |
| go/internal/store/notify_store.go | 启动通知去重记录 |
| go/internal/store/timeutil.go | 时间戳解析、排序键、最近活动时间 |
| go/internal/store/store_test.go | 存储层测试（会话往返、owner 隔离、LoadRange 游标读取） |
| go/internal/store/notify_store_test.go | 通知存储测试 |
| go/internal/store/timeutil_test.go | 时间工具测试 |

### E6 topic / responses / llm / 基础设施

| 文件 | 职责 |
|---|---|
| go/internal/topic/updater.go | 依据对话增量刷新主题文档（全量路径，同步导入用） |
| go/internal/topic/digest.go | 增量分块归纳：切块、按块调用、按块推进 digested_seq |
| go/internal/topic/outline.go | 大纲合并、建议引擎、概念子节点 |
| go/internal/topic/concepts.go | 概念词典与展示顺序（领域业务数据） |
| go/internal/topic/prompt.go | 主题摘要 / 精炼提示词构造 |
| go/internal/topic/updater_test.go | 主题更新测试 |
| go/internal/topic/digest_test.go | 增量归纳测试：切块预算、游标续传、失败保留已成功块 |
| go/internal/responses/responses.go | OpenAI Responses API 兼容：请求解析、SSE、id 编解码 |
| go/internal/responses/responses_test.go | Responses 兼容层测试 |
| go/internal/llm/llm.go | LLM 客户端接口、OpenAI 兼容实现、Demo 实现 |
| go/internal/llm/llm_test.go | LLM 客户端测试：截断后 max_tokens 翻倍重试、封顶与默认值 |
| go/internal/dataformat/format.go | schema 版本标记读写与旧格式检测 |
| go/internal/config/config.go | `.env` 与环境变量加载 |
| go/internal/update/update.go | GitHub 版本检查与缓存 |
| go/internal/update/update_test.go | 版本检查测试 |
| go/internal/version/version.go | 版本号变量（构建时 ldflags 注入） |

### E6.5 article

| 文件 | 职责 |
|---|---|
| go/internal/article/article.go | 稿件生成、拆分、段落更新、排期、改稿子会话、Markdown 导出 |
| go/internal/article/article_test.go | 归纳映射、段落构建、Markdown 导出测试 |

### E7 pow-solver

| 文件 | 职责 |
|---|---|
| go/pow-solver/solve.go | PoW 求解主逻辑 |
| go/pow-solver/keccak.go | 定制 Keccak 哈希实现 |
| go/pow-solver/cmd/pow-solver/main.go | pow-solver 命令行入口 |
| go/pow-solver/build.sh | pow-solver 独立构建脚本 |
| go/pow-solver/solve_test.go | 求解正确性测试 |
| go/pow-solver/bench_test.go | 哈希与求解性能基准 |

### E8 Python 参考实现

| 文件 | 职责 |
|---|---|
| python/note_ai/__init__.py | 包导出 |
| python/note_ai/web_app.py | HTTP 服务与路由（Go 版行为基准） |
| python/note_ai/cli.py | 命令行入口：交互聊天与启动服务 |
| python/note_ai/auth.py | 用户名 / 密码校验与哈希 |
| python/note_ai/chat_service.py | 提问编排（对应 Go 版 `chat.Service`） |
| python/note_ai/config.py | 配置加载（对应 Go 版 `config`） |
| python/note_ai/llm_client.py | LLM 客户端：OpenAI 兼容 + Demo |
| python/note_ai/models.py | 数据模型：消息、大纲节点、主题文档 |
| python/note_ai/storage.py | 会话与主题持久化、路径安全校验 |
| python/note_ai/outline.py | 大纲合并与建议引擎 |
| python/note_ai/topic_document.py | 主题文档更新器 |
| python/note_ai/responses_service.py | Responses API 兼容层 |
| python/note_ai/deepseek_web_client.py | DeepSeek 网页端客户端与流式解析 |
| python/note_ai/deepseek_credentials.py | 浏览器启动与凭据提取 |
| python/note_ai/deepseek_pow.py | PoW 挑战与求解 |
| python/note_ai/deepseek_session_manager.py | 会话链接与凭据存储、生成管理 |
| python/note_ai/deepseek_request_queue.py | 串行请求队列（限流 / 排队超时） |
| python/note_ai/web/index.html | 前端页面（Python 版） |

### E9 Python 测试

| 文件 | 职责 |
|---|---|
| python/tests/test_auth.py | 认证逻辑测试 |
| python/tests/test_chat_service.py | 提问编排测试 |
| python/tests/test_chat_service_deepseek.py | DeepSeek 路径编排测试 |
| python/tests/test_deepseek_credentials.py | 凭据提取测试 |
| python/tests/test_deepseek_session_manager.py | 会话管理测试 |
| python/tests/test_deepseek_web_client.py | 网页端客户端测试 |
| python/tests/test_responses_endpoint.py | Responses 接口测试 |
| python/tests/test_responses_service.py | Responses 服务层测试 |
| python/tests/test_storage_security.py | 存储路径安全测试 |
| python/tests/test_web_app.py | Web 应用端到端测试 |

### E10 脚本与工具

| 文件 | 职责 |
|---|---|
| tools/kb_sync.py | 知识库同步：符号表生成、漂移检测、断链校验 |
| scripts/diff_live_apis.py | Go / Python 运行时接口差异对比 |
| scripts/diff_session_writes.py | Go / Python 会话写入差异对比 |
| python/scripts/gen_parity_fixtures.py | 生成对齐夹具 |
| go/build.sh | 交叉编译、macOS `.app` 组装、Windows 图标资源 |
| release.sh | 发版：测试、README 版本同步、打 tag、推送 |

### E11 设计文档与原型

| 文件 | 职责 |
|---|---|
| docs/prototype-workspace.html | 工作台交互原型：会话右栏分场景、单会话多稿件、改稿子会话、段落批注与 Markdown 正文 |

---

## 表 D：按问题类型查

| 问题类型 | 去哪 |
|---|---|
| 某个接口的路径 / 参数 / 返回 | API.md |
| 环境变量、端口、数据目录 | CONFIG.md |
| "为什么这样设计" / 关键链路 | FLOWS.md |
| 术语（会话、主题、schema、续写） | GLOSSARY.md |
| 模块边界与依赖 | MODULES.md |
| 知识库怎么维护、锚点怎么写 | KB_DESIGN.md |
| 产品需求基线（功能 / 数据模型 / 接口 / 验收） | docs/需求文档.md |
| 技术设计基线（分层 / 模块 / 关键流程） | docs/设计文档.md |
| 工作台交互原型（会话右栏 / 稿件拆分 / 改稿子会话 / 段落批注 / Markdown 正文） | docs/prototype-workspace.html（符号:boot / loadSessions / ensureSessionDetail / applyDetail / flattenOutline / fallbackSummary / buildSegments / renderRail / bindRailCommon / regenDoc / renderSubChat / renderArticleBody / renderArticleRail / articleMarkdown） |
| 原型对接本地主程序真实数据（会话列表 / 会话详情 / outline 展平 / localStorage 稿件持久化） | docs/prototype-workspace.html（符号:API_BASE / loadSessions / ensureSessionDetail / applyDetail / flattenOutline / fallbackSummary / demandTitle / loadArticles / persistArticles） |
| 左侧会话列表按时间分组（今天 / 昨天 / 最近 7 天 / 最近 30 天 / 更早） | docs/prototype-workspace.html（符号:renderSidebar / sessionGroups / dayKey） |
| 稿件与排期工作台（生成 / 拆分 / 段落批注 / 改稿子会话 / 排期发布） | go/internal/article/article.go（符号:Service） | go/internal/web/article_handlers.go（符号:handleArticles） | go/internal/web/assets/js/articles.js（符号:renderWorks / renderArticleBody / renderArticleRail） |

> 维护约定：新增文件补表 A/B；改符号名后跑 `python3 tools/kb_sync.py --update && python3 tools/kb_sync.py --verify`。