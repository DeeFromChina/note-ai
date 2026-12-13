# 模块边界（MODULES）

<!-- kb-sources: go/build.sh, go/cmd/note-ai-migrate/main.go, go/cmd/note-ai/main.go, go/internal/chat/chat.go, go/internal/config/config.go, go/internal/dataformat/format.go, go/internal/deepseek/client.go, go/internal/llm/llm.go, go/internal/plugin/bridge.go, go/internal/responses/responses.go, go/internal/store/session_store.go, go/internal/store/topic_store.go, go/internal/update/update.go, go/internal/version/version.go, go/internal/web/assets/css/base.css, go/internal/web/assets/css/chat.css, go/internal/web/assets/css/layout.css, go/internal/web/assets/css/responsive.css, go/internal/web/assets/css/sidebar.css, go/internal/web/assets/css/topic.css, go/internal/web/assets/js/chat.js, go/internal/web/assets/js/composer.js, go/internal/web/assets/js/core.js, go/internal/web/assets/js/deepseek.js, go/internal/web/assets/js/main.js, go/internal/web/assets/js/plugins-center.js, go/internal/web/assets/js/plugins-market.js, go/internal/web/assets/js/plugins-panel.js, go/internal/web/assets/js/plugins.js, go/internal/web/assets/js/sessions.js, go/internal/web/assets/js/state.js, go/internal/web/index.html, go/internal/web/partials/main-column.html, go/internal/web/partials/overlays.html, go/internal/web/partials/plugin-panel.html, go/internal/web/partials/sidebar.html, go/internal/web/partials/view-chat.html, go/internal/web/server.go, release.sh -->

> 每个模块一行：**职责边界 / 依赖方向 / 对外符号**。设计理由与调用时序见 FLOWS.md。

## 1. 主程序入口（go/cmd/note-ai）

| 项 | 内容 |
|---|---|
| 职责 | 解析启动参数、确定根目录与数据目录、校验数据格式、装配 Server、监听端口、打开浏览器 |
| 依赖 | config、dataformat、web、version |
| 对外符号 | `main`、`listen`、`defaultDataDir`、`bundleRoot`、`ensureDataFormat`、`openInBrowser`、`findRunningInstance` |
| 边界 | 只做"装配与启动"，不承载业务逻辑 |

文件分工：

| 文件 | 负责 |
|---|---|
| main.go | 参数解析、目录解析、数据格式校验、服务装配与监听、浏览器打开、已有实例探测 |
| launcher_darwin.go | macOS `.app` 启动器：探测/拉起后台服务（`-daemon=true`）、脱离会话、并发锁、失败弹窗 |
| launcher_other.go | 非 macOS 平台空实现，保证跨平台编译 |

macOS `.app` 采用「启动器 + 守护进程」双层结构：`Info.plist` 的 `LSUIElement=true` 让应用不出现在 Dock，主进程只做一次性启动器（拉起 `-daemon=true` 的后台服务后立刻退出），因此每次双击图标都是一次全新启动，不依赖 LaunchServices 的 `reopen` 事件——纯 Go 进程没有 NSApplication 事件循环，收不到该事件。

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
| 依赖 | chat、deepseek、responses、store、plugin、config、version、update |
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
| composer_handlers.go | `/api/composer/pending`：前端轮询取走插件注入的输入框文本与会话刷新标记 |
| version_handlers.go | 版本与更新状态 |
| jobs.go | 登录 / 同步后台任务状态 |
| embed.go | `go:embed` 内嵌页面与 assets；`renderPage` 用 `text/template` 组合骨架与区域片段，`-dev` 下每次请求重读磁盘 |

页面模板分工（`index.html` 只是骨架，区域内容在 `partials/` 下，由 `{{template}}` 引入；每个区域对应 `requirements/regions/` 一份契约）：

| 文件 | 负责 |
|---|---|
| go/internal/web/index.html | 骨架：`<head>`、`<body>`、区域占位与脚本；不含任何区域内容 |
| go/internal/web/partials/overlays.html | 全局浮层区：登录浮层、各类菜单与模态框、`#toast` |
| go/internal/web/partials/sidebar.html | 左侧栏：品牌、新建主题、会话列表、账号区 |
| go/internal/web/partials/main-column.html | 中间列容器，只引用对话视图；稿件与文章视图由插件提供 |
| go/internal/web/partials/view-chat.html | 对话视图 `#workspace` |
| go/internal/web/partials/plugin-panel.html | 右侧插件面板 `#plugin-browser` |

前端资源分工（`assets/` 由 `embed.go` 的 `all:assets` 整体内嵌，`index.html` 按顺序引入）：

| 文件 | 负责 |
|---|---|
| go/internal/web/assets/js/state.js | 全局状态 `state` 与 DOM 元素缓存 `elements` |
| go/internal/web/assets/js/core.js | `boot` / `resolveSession` / 认证 / `apiFetch` / `onSubmit` 等基础逻辑；并承载全局通用 UI 工具 `toast`、`openConfirmModal`、`closeConfirmModal` |
| go/internal/web/assets/js/sessions.js | 会话列表、时间分组、分页加载、会话菜单 |
| go/internal/web/assets/js/chat.js | 消息渲染、Markdown、问答导航、主题面板、会话增删改 |
| go/internal/web/assets/js/composer.js | 输入框注入：`composerApplyInsert`、`composerRenderNotices`、`composerRemoveSource`、`composerPoll`（每 3s 取走宿主队列并渲染来源行） |
| go/internal/web/assets/js/deepseek.js | DeepSeek 账号与登录、凭据、同步任务、LLM 配置 |
| go/internal/web/assets/js/plugins.js | 插件宿主桥接：`installPluginHost`、`refreshPlugins`、`renderPluginNav`、`loadPluginAssets` 与导航注入 |
| go/internal/web/assets/js/plugins-market.js | 插件安装与详情：`openPluginModal`、`togglePlugin`、`uninstallPlugin`、`installPluginFromFile` |
| go/internal/web/assets/js/plugins-center.js | 插件中心（伪浏览器固定首 tab）：`ensurePinnedPanelTab`、`activatePanelCenter`、`panelCenterCard`、`panelCenterShell` |
| go/internal/web/assets/js/plugins-panel.js | 右侧伪浏览器面板：`openPanelTab`、`renderPanelFrame`、`syncPluginPanel`、`bindPluginResizer`、iframe 隔离与 RPC |
| go/internal/web/assets/js/main.js | 仅调用 `boot()`，必须最后加载 |
| go/internal/web/assets/css/base.css | 变量、重置、滚动条、品牌标记 |
| go/internal/web/assets/css/layout.css | 页面骨架、侧边导航与表单 |
| go/internal/web/assets/css/sidebar.css | 侧边栏、账号菜单、会话项、聊天面板骨架 |
| go/internal/web/assets/css/chat.css | 引导卡片、消息气泡、Markdown 渲染、输入区 |
| go/internal/web/assets/css/topic.css | 模态框、表单与按钮（含模型选择、LLM 调参）；主题面板样式已随归纳移交插件移除 |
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

## 9. topic（已移交官方插件）

| 项 | 内容 |
|---|---|
| 现状 | 宿主不再包含 `go/internal/topic` 包，也不在提问链路生成任何归纳内容；归纳生成由官方插件 `note-ai.topic-summary` 侧车完成 |
| 宿主保留的能力 | 主题文档存储 `store.TopicStore`、只读端点 `GET /plugin-bridge/v1/sessions/{id}/topic`、特权写回 `PUT …/topic`（仅官方插件） |
| 边界 | 宿主只读、只存、只校验；归纳时机、分块、大纲与提示词全部由插件自行决定，宿主不调用也不唤醒插件 |

文件分工：

| 文件 | 负责 |
|---|---|
| go/internal/store/topic_store.go | 主题文档读写、owner 隔离、`RenderTopicMarkdown` |
| go/internal/chat/chat.go | `Service.TopicMarkdown` 只读渲染，不含生成逻辑 |
| go/internal/plugin/bridge.go | `handleTopicWrite` 特权写回：校验 official + `topics.write` 后落盘并标记会话待刷新 |

## 9.5 article（已移交插件）

| 项 | 内容 |
|---|---|
| 现状 | 宿主不再包含 `go/internal/article` 包与稿件后端栈，全部稿件业务由插件 `note-ai.article-workspace` 侧车实现 |
| 宿主保留的能力 | 会话读取与 LLM 调用，经 `/plugin-bridge/v1` 网关按权限白名单开放 |
| 边界 | 宿主不再读写 `data/articles/`；插件在自己的工作区 `workspaces/note-ai.article-workspace/` 内闭环 |

## 9.6 plugin（go/internal/plugin）

| 项 | 内容 |
|---|---|
| 职责 | 插件运行时：清单解析与校验、插件包安装/卸载、侧车进程守护、宿主能力网关、前端插件管理接口与业务代理 |
| 依赖 | model、store（经 BridgeDeps 注入）、dataformat |
| 对外符号 | `Manifest`、`Registry`、`Supervisor`、`Bridge`、`API`、`ComposerHub`、`CompareVersions` |
| 边界 | 宿主只提供数据读取、用户上下文与 LLM 代调用；插件业务逻辑全部在插件自身的独立项目里，宿主不内置任何插件功能 |

文件分工：

| 文件 | 负责 |
|---|---|
| manifest.go | 清单结构、字段校验、权限白名单、挂载点类型、版本下限与语义化版本比较 |
| registry.go | `.nap` 包解压安装、卸载、状态持久化、设置与权限更新、路径穿越防护；插件包（`plugins/<id>`）与工作区（`workspaces/<id>`）分离，记录 owner / 来源 / 信任标记，支持安装包 SHA-256 校验；`verifyCatalogMatch` 校验清单与目录条目的 id/version/permissions 一致，`verifyPrivilegedDeclarations` 拒绝白名单外的特权声明，`stripPrivilegedFor` 按插件粒度过滤特权 |
| catalog.go | 中心目录条目签名：`catalogSignaturePayload` 生成五段规范化载荷，`verifyCatalogSignature` 用内置 ed25519 公钥验签；公钥为空时 fail closed |
| supervisor.go | 侧车启动、Unix Socket / TCP 传输、健康检查、崩溃退避重启、优雅终止；注入工作区环境变量并套上平台沙箱 |
| sandbox.go / sandbox_darwin.go / sandbox_other.go | 插件进程文件系统边界：macOS 用 `sandbox-exec` 黑名单策略屏蔽宿主数据目录，仅放行本插件工作区；非 macOS 为空实现 |
| bridge.go | 宿主能力网关 `/plugin-bridge/v1/*`：token 鉴权、端点级权限校验、owner 隔离（owner 以安装态为准，不信任请求头）、会话列表与详情、LLM 代调用、模型清单、宿主信息；另有特权写回 `handleTopicWrite`（仅 official + `topics.write`）与注入通道 `handleComposerInsert`（需 `chat.composer`） |
| composer.go | 输入框注入队列 `ComposerHub`：按 owner 隔离缓存 `ComposerInsert`，附带「会话列表待刷新」信号，由前端轮询取走；宿主不在发送路径调用插件 |
| audit.go | 插件能力审计：授予 / 撤销 / 调用三类记录以 JSONL 追加写入数据目录，提供按插件倒序读取与调用计数 |
| api.go | 宿主管理接口 `/api/plugins/*`：列表、三种安装入口（中心/地址/文件）、启停、设置、权限、静态资源、业务代理；另有 `/api/plugin-center/catalog` 目录拉取。中心地址由 `SetPluginCenter` 强制 HTTPS（`http` 仅放行回环），`SetPluginCenterPubKey` 注入验签公钥 |
| procattr_unix.go / procattr_windows.go | 跨平台进程组属性，保证终止时能带走子进程 |
| plugin_test.go | 清单解析、安装卸载、路径穿越、侧车启动、网关鉴权与接口测试 |
| sandbox_darwin_test.go | 沙箱边界专项测试：验证插件进程读不到宿主数据、写不了宿主目录、仅能读写自身工作区 |

## 10. dataformat（go/internal/dataformat）

| 项 | 内容 |
|---|---|
| 职责 | 数据格式版本标记：读写 `.data-version.json`、检测旧格式、给出迁移提示；并集中定义数据目录的磁盘布局名 |
| 依赖 | 无 |
| 对外符号 | `CurrentSchema`、`Read`、`Write`、`EnsureCurrent`、`HasLegacySessions`、`SessionsDir`、`TopicsDir`、`ArticlesDir`、`PluginsDir`、`WorkspacesDir`、`PluginWorkspaceDir` |
| 边界 | 只判断"能不能启动"，不做实际迁移（迁移在 cmd/note-ai-migrate） |

关键常量：`CurrentSchema = 2`、`MarkerFileName = ".data-version.json"`、`LegacySchema = 1`。

磁盘布局契约常量：`SessionsDirName`、`TopicsDirName`、`ArticlesDirName`、`PluginsDirName`、`WorkspacesDirName`、`ArchiveDirName`。这些名字被 store（读写）、migrate（归档）、plugin（安装与工作区）、dataformat（旧格式检测）共同依赖，**必须以此处为唯一事实来源**，不要在其他包内重复写字面量。

插件相关布局：`plugins/<id>` 是插件包目录（可整体替换），`workspaces/<id>` 是插件工作区（`state.json` + `data/`，升级不丢），二者分离由 `PluginsDirName` / `WorkspacesDirName` / `PluginWorkspaceDir` 定义。

## 11. config（go/internal/config）

| 项 | 内容 |
|---|---|
| 职责 | 读取 `.env` 与环境变量，生成 `Settings`（含 `PluginCenterURL`） |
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