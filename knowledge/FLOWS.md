# 关键链路（FLOWS）

<!-- kb-sources: go/cmd/note-ai/main.go, go/internal/chat/chat.go, go/internal/deepseek/browser_login.go, go/internal/deepseek/completion.go, go/internal/deepseek/sync.go, go/internal/web/chat_handlers.go, go/internal/web/jobs.go -->

> 记录"为什么这么设计"与调用时序。接口清单见 API.md，配置见 CONFIG.md。

## 1. 启动流程

```
main
 ├─ resolveRootDir          确定项目根（.app 内为上级目录）
 ├─ loadBundleEnv           读取 .env（可执行文件同目录 / Resources）
 ├─ 解析 -data 参数          未指定则 defaultDataDir
 ├─ ensureDataFormat        校验 schema，旧格式则拒绝启动并提示迁移
 ├─ redirectLog             日志写入 data/note-ai.log
 ├─ NewServer               装配各模块
 ├─ listen                  8000 起找空闲端口
 └─ openInBrowser           打开浏览器
```

macOS `.app`（`bundled && darwin && !-daemon`）走启动器分支：

```
runLauncher
 ├─ ensureDataFormat        先校验，失败直接弹窗（不静默退出）
 ├─ findRunningInstance     已有实例 → 打开浏览器后退出
 └─ spawnDaemon             以 -daemon=true 脱离会话启动自身
     └─ 轮询 /api/health     最多 daemonStartWindow(10s)，返回实际端口
         └─ openInBrowser    打开真实 URL
```

设计要点：

- **旧格式拒绝启动**是刻意的。自动升级一旦出错会静默损坏数据，宁可让用户显式跑迁移工具。
- **端口顺延**而非固定失败，避免开发时反复被杀进程。
- `.app` 场景下数据目录不在包内，而在 `Application Support`，避免签名后被写坏。
- **启动器不常驻**：`LSUIElement=true` 的进程没有 NSApplication 事件循环，收不到 macOS 的 `reopen` 事件，双击图标会「点了没反应」。把主入口做成一次性启动器后，每次点击都是全新启动，绕开了这个限制。
- **daemon 用 `Setsid` 脱离会话**：启动器退出后服务仍存活，不随启动器一起被回收。
- **`acquireDaemonLock` 文件锁**：并发双击会拉起多个启动器，没有锁时后到的服务因端口占用顺延到下一个端口，会出现两个实例。
- **`findRunningInstance` 校验 `app: "note-ai"`**：端口可能被别的服务占用，只凭 200 状态码会把陌生服务当成自己。

## 2. 一次提问（/api/chat）

```
handleChat
 ├─ stream=true?
 │   └─ Server.streamChat            以 SSE 增量输出（事件 session / thinking / delta / answer / done / error）
 │       └─ chatOptionsFromPayload    解析 thinking / search 开关，包装成 deepseek.CompletionOptions
 └─ chat.Service.Ask（或 AskStream，带 StreamCallbacks）
     ├─ sessionStore.GetOwner          已有 owner 冲突则拒绝（ErrForeignOwner）
     ├─ sessionStore.LoadTail          取最近 contextMessageWindow(40) 条消息
     ├─ 有 DeepSeek SessionManager?
     │   ├─ 是 → manager.Ask / manager.AskStream(history, options)   种子提示词在续写分支内构造
     │   └─ 否 → 直接返回 ErrNoDeepSeekCredentials，无任何付费 API 兜底
     └─ sessionStore.Append            写入本轮 user/assistant 两条消息
```

整条链路**没有任何插件调用、没有提示词钩子、没有归纳生成**：归纳由官方插件自行拉增量后写回（见第 10 节的特权端点）。

流式链路（`stream=true`）：

```
Server.streamChat
 ├─ responses.RenderSSE + Flush       每个事件后立即 flush
 ├─ chat.Service.AskStream
 │   ├─ StreamingAnswerer? → AskStream  透传 deepseek.StreamDelta（按 Kind 分流）
 │   └─ 否则回退到 Ask                 无流式实现时仍返回完整回答
 ├─ thinking 事件                     思考片段增量（KindThinking），前端渲染为可折叠「思考过程」块
 ├─ delta 事件                        回答增量，前端实时追加并渲染 Markdown
 ├─ answer 事件                       回答结束即推送
 └─ done 事件                         落盘完成后推送 chatPayload
```

思考 / 联网开关链路：

```
前端 toggle-thinking / toggle-search（aria-pressed + localStorage 记忆）
 └─ POST /api/chat { thinking, search }
     ├─ chatOptionsFromPayload        → deepseek.CompletionOptions
     ├─ chat.Service.AskStream(options)
     ├─ SessionManager.AskStream(options)
     └─ Client.streamCompletion       → 请求体 search_enabled / thinking_enabled
```

设计要点：

- **上下文窗口固定 40 条**（`contextMessageWindow`，定义在 `chat.go`）：太长会让模型迷失重点，太短会丢上下文。
- **左侧回答只有一条路径**：固定走 DeepSeek 网页端接口（`deepseek.SessionManager.Ask` / `AskStream`），**不存在付费 API 兜底**。凭证缺失时 `Ask` 直接返回 `ErrNoDeepSeekCredentials`，由 `writeChatError` 映射为 502，前端提示用户重新绑定账号。这与右侧主题归纳 / 文章改稿走付费 API 是两条硬隔离链路。
- **授权失效单独识别为可重绑状态**：DeepSeek 在 HTTP 200 里返回业务码 `40003`（`msg: Authorization Failed`）时，`Client.request` 调 `bizErrorFromPayload` 转成 401 `WebError`；`classifyError` 再把 401/403 统一映射为 HTTP 403 + 错误码 `deepseek_auth_required`，前端据此弹确认框并直接复用 `rebindAccount` 重新登录，而不是展示 PoW 挑战缺失之类的原始报文。
- **SSE 为可选开关**：`stream` 参数缺省时行为与改造前完全一致，一次性返回 `chatPayload`；`stream=true` 才走 `Server.streamChat`，字段结构不变，仅把"一次性输出"换成"增量 + 最终汇总"。
- **思考与联网默认关闭**：`thinking` / `search` 缺省为 false，请求体里 `thinking_enabled` / `search_enabled` 显式取 `CompletionOptions` 的值，不再硬编码，因此旧客户端行为完全不变。
- **思考内容只走 `thinking` 事件**：`chat.askManager` 按 `StreamDelta.Kind` 分流，`KindThinking` 走 `StreamCallbacks.Thinking`，只有 `KindResponse` 才进入正文增量，避免推理文本混进回答与落盘内容。
- **搜索与辅助片段不进正文**：`normalizeKind` 把 `SEARCH*` 归为 `KindSearch`、其余未知类型归为 `KindAuxiliary`，两者都不透传，防止检索结果或 TIP 片段污染气泡。
- **回答与主题归纳彻底解耦**：`answer` 事件在回答生成后立刻推送，`done` 事件在落盘后推送；宿主不再等待任何归纳，归纳由官方插件异步完成并写回。
- **已输出增量后不再重试**：`CompleteStream` 用 `emitted` 标记，一旦有增量就不重试，避免重复内容叠加。
- **写入失败即终止**：`streamChat` 里写事件返回错误后置 `closed`，后续回调全部短路，避免连接断开后继续写导致的 panic。
- **owner 隔离**：会话已有 owner 且与请求 owner 不一致时直接拒绝，防止跨账号读写。

## 3. DeepSeek 补全（含续写）

```
SessionManager.ask
 ├─ 有 ChatSessionID → 直接续写：client.CompleteStream(question, chatSessionID, parentMessageID)
 └─ 无链接或 InvalidChatSession（网页端会话被强制切分）
     └─ startGeneration
         ├─ buildSeedPrompt(history, question, maxHistoryChars)
         │   └─ trimHistory   取最近 DefaultSeedRounds(5) 轮；超 maxChars 逐轮降级 4→3→2→1
         ├─ client.CreateSession    新建网页端会话
         └─ client.CompleteStream(prompt, 新 sessionID, nil)

Client.Complete
 └─ completeOnce
     ├─ powHeader            计算 PoW 放入请求头
     ├─ streamRequest        发起 SSE 请求
     ├─ ParseCompletionStream 逐块解析增量
     ├─ needsContinue?       回答是否被截断
     │   └─ resumeTruncatedAnswer → streamContinue 拉取剩余
     └─ 失败重试：backoffDuration 指数退避
```

设计要点：

- **SSE 而非一次性 JSON**：网页端就是流式，必须按流解析才能拿到完整回答。
- **截断续写单独成链路**：DeepSeek 单次回答有长度上限，不续写会丢后半段。
- **重试带退避**：网页端接口不稳定，固定间隔重试容易连续失败。
- **续写按「轮」降级，不是按字符硬截**：`trimHistory` 先按 user 消息切轮，从 5 轮开始尝试，整轮超 `maxChars` 就减一轮（8 条→6 条→…），直到只剩最后 1 轮为止，避免把一句问答切成两半。
- **触发条件是「会话失效」不是 429**：429 属并发报错，由退避重试处理；只有 `InvalidChatSession`（网页端因上下文超限强制切分）才走 `startGeneration` 新建会话。
- **续写不改发送内容**：种子提示词只在新建会话的第一个请求内构造，后续轮次仍是用户原话，宿主不在发送时调用任何插件。

## 4. 浏览器登录抓凭据

```
handleDeepseekLogin
 └─ jobs.startLogin(port)              创建后台任务，返回 jobId + 202
     └─ go runBrowserLogin
         └─ deepseek.ExtractCredentialsFromBrowser(port, timeout, userDataDir, headless, pollInterval)
             ├─ findChromeExecutable  定位 Chrome
             ├─ resolveDebugPort      从基础端口向后顺延，取第一个空闲端口
             ├─ launchChrome          以实际端口启动
             ├─ waitForDebugger       等待 CDP 就绪
             ├─ findDeepSeekTarget    找到 DeepSeek 页面 target
             ├─ dialCDP               建立 WebSocket
             ├─ parseUserToken        从存储中提取 token
             └─ buildCookieHeader     组装 Cookie
```

设计要点：

- **走浏览器而非逆向登录接口**：降低被封风险，也让用户可见地完成登录。
- **任务化而非同步等待**：登录可能要几十秒，接口立即返回 202 + jobId，避免 HTTP 超时。
- **前端轮询 `GET /api/deepseek/login/{jobId}`** 获取进度；任务结果由 `finishLogin` 落定。
- **调试端口必须先探空再启动**：CDP 探测固定走 `127.0.0.1`，若该端口已被其它进程占用，`waitForDebugger` 会误判「就绪」，后续连到没有登录态的浏览器上，表现为一直等待直到超时。因此 `resolveDebugPort` 在启动前用监听探测顺延端口，`BrowserLoginResult.Port` 回传实际端口供任务状态记录。
- **只接受 DeepSeek 页面 target**：`findDeepSeekTarget` 不做「找不到就取任意 page」的兜底，否则会把端口被占伪装成登录超时，错误信息也无法定位。找不到时立即返回可读错误。

## 5. 历史同步导入

```
handleDeepseekSync
 └─ jobs.startSync(generateTopics)     返回 jobId + 202
     └─ go runHistorySync(jobID, owner, generateTopics, force)
         └─ deepseek.NewImporter(...).Sync(&owner, generateTopics, force)
             ├─ 拉取远端会话列表
             ├─ alreadyImported?     跳过已导入
             ├─ consolidate           多条链接归并为一个本地会话
             ├─ importOne             写入会话与消息
             └─ writeTopic            可选：同时生成主题文档
```

设计要点：

- **归并而非简单复制**：同一远端会话可能对应多条链接，需合并去重。
- **generateTopics 可选**：批量导入时生成主题很耗时，做成开关。
- **force 控制覆盖**：默认跳过已导入会话，`force=true` 才重新拉取。

## 6. 数据格式迁移（schema 1 → 2）

```
note-ai-migrate -dry-run    只读校验，输出将要迁移的清单
note-ai-migrate             正式迁移
 ├─ sessions/*.json  → sessions/<owner>/<id>/ + segments/
 ├─ topics/*.json    → topics/<owner>/
 └─ 原始文件归档到 _legacy/
note-ai-migrate -purge      确认后清理 _legacy 归档
```

设计要点：

- **原始文件只归档不删除**：迁移出错可回滚。
- **先 dry-run 再正式迁移**：迁移不可逆，必须让用户先看到影响面。
- **迁移是独立程序而非启动时自动执行**：见启动流程的设计要点。

## 7. 版本检查

```
handleVersion
 └─ update.Checker.Status
     ├─ fetch                拉取 GitHub 最新 release
     ├─ isNewer              版本比较
     └─ 缓存到 data/update/
```

设计要点：检查结果缓存，避免每次打开页面都请求 GitHub。

## 8. 插件安装（三种来源）

```
POST /api/plugins
 ├─ ?center=1&id=…   handleInstallFromCenter
 │    ├─ GET <center>/api/catalog        拉目录，定位条目
 │    ├─ 校验 download_sha256 非空
 │    ├─ verifyCatalogSignature()        ed25519 验签（公钥为空即拒绝）
 │    ├─ downloadArchive(download_url)   下载到临时文件（限体积）
 │    └─ Registry.Install(Expected*)     摘要 + 清单一致性校验 → trust=verified
 ├─ ?url=…            handleInstallFromURL
 │    ├─ downloadArchive(url)
 │    └─ Registry.Install()              trust=unverified
 └─ multipart 上传     handleInstallUpload
      └─ Registry.Install()              trust=unverified
```

`Registry.Install` 内部：

1. 解压插件包到临时目录，逐条路径做前缀校验（拒绝 `..` 与包外软链）。
2. 读取 `plugin.json` 并 `Normalize`（schema / id / 权限白名单 / 版本下限）。
3. 校验 owner 一致性、安装包摘要（`verifyArchiveDigest`）。
4. `verifyCatalogMatch`：清单的 `id` / `version` / `permissions` 必须与目录条目一致（仅中心安装传入期望值）。
5. `verifyPrivilegedDeclarations`：声明了白名单外的特权能力直接拒装（`ErrPrivilegedPermission`）。
6. 包内容落到 `plugins/<id>`（可整体替换），安装态写到 `workspaces/<id>/state.json`。
7. 已有工作区时保留 `settings` / `granted_permissions`，只更新包；`stripPrivilegedFor` 按插件粒度回收特权。

设计要点：
- **包与状态分离**：升级只替换包，用户设置、权限与数据都不丢。
- **中心安装强制摘要 + 签名**：中心不给 `download_sha256` 即拒绝；目录条目缺 `signature` 或验签失败同样拒绝，不做降级。
- **公钥为空即 fail closed**：`centerPubKey` 未配置时中心安装一律返回 502，只能走自定义地址/本地上传。
- **中心地址强制 HTTPS**：`SetPluginCenter` 校验协议，`http` 只放行回环地址，非法地址静默降级为空（目录接口 503）。
- **来源可追溯**：`State.Source` + `State.Trust` 长期保留，前端对 `unverified` 常驻告警标签。

## 9. 插件侧车启动与沙箱

```
Supervisor.Start(id, owner)
 ├─ Registry.Get(id)                        读清单 + 安装态
 ├─ randomToken / unixSocketPath / freeListenAddr
 ├─ buildSandboxCommand(spec, binary, args)  macOS 套 sandbox-exec
 ├─ cmd.Env ← 注入工作区相关变量
 │    NOTE_AI_PLUGIN_WORKSPACE / DATA_DIR / ROOT / TOKEN / OWNER / HOST_*
 ├─ cmd.Start + waitHealthy(/healthz, 2s)
 ├─ 启动成功后清空历史 last_error     避免旧失败长期挂在插件卡片上
 └─ watch()  崩溃指数退避重启，连续 5 次失败自动停用
```

沙箱边界（`buildSandboxProfile`）：

- `(allow default)` 放行常规系统访问，保证任意语言侧车能启动。
- `(deny file-read* file-write* (subpath <宿主数据目录>))` 屏蔽宿主数据。
- 再显式 `allow` 本插件 `WorkspacesDir` 与只读 `RootDir`，让边界精确到「只放行自己」。
- Unix Socket 单独 `(allow file-write* (literal <socket>))`，否则 bind 报 `operation not permitted`。

设计要点：
- **黑名单而非白名单**：白名单会误伤 Go/Node 运行时导致 EPERM，黑名单既守住用户数据又兼容任意实现。
- **路径先解析软链**：macOS `/var` → `/private/var`，不解析会导致策略不命中（`realPath`）。
- **软链解析要容忍文件不存在**：`runtime.sock` 在 bind 前不存在，`EvalSymlinks` 必然失败；此时须先解析父目录再拼回文件名，否则 `/tmp` 未展开成 `/private/tmp`，策略路径与内核匹配路径不一致，socket 仍被拒。
- **Unix Socket 需要文件写权限**：socket 建在插件包目录内、处于被 deny 的宿主数据目录之下，`network-bind` 只放行网络动作，bind 还需 vnode 写权限。
- **owner 以安装态为准**：注入值来自 `State.Owner`，调用方无法覆盖。

## 10. 插件调用宿主能力（网关鉴权）

```
侧车 → /plugin-bridge/v1/*
 ├─ Bridge.authorize
 │    ├─ 校验 X-Plugin-Token 与 X-Plugin-Id 绑定
 │    ├─ owner 取自安装态（请求头仅一致性校验，不符直接拒绝）
 │    └─ 逐接口校验 HasPermission
 ├─ handleContext / handleSessions / handleSession
 ├─ handleTopicWrite                  PUT /sessions/{id}/topic：需 official + topics.write
 │    ├─ 非 official → 403（普通插件无写回通道）
 │    ├─ 盖章 UpdatedAt 后落盘，并 Composer.MarkSessionsDirty
 │    └─ 不回调插件、不广播插件事件
 ├─ handleComposerInsert              POST /composer/insert：需 chat.composer
 │    └─ 文本入 ComposerHub 队列，按 owner 隔离，等前端轮询取走
 ├─ handleLLMModels / handleHostInfo  只读能力，凭证与目录不外放
 └─ handleLLMComplete  宿主持有密钥，插件不接触
```

设计要点：**插件永远拿不到宿主数据目录的真实内容**，只能通过网关按 owner + 权限读取；跨 owner 的 `session_id` 一律 404，不暴露存在性。

三层能力边界（决定插件能做什么，也决定了不存在调用顺序问题）：

| 层 | 能力 | 触发方 | 是否影响发送内容 |
|---|---|---|---|
| L1 宿主自有 | 会话切分续写、最后 5 轮种子提示词 | `/api/chat` 内部 | 只影响新建会话的首个请求，且由宿主自己决定 |
| L2 官方插件特权 | 归纳生成 + `PUT /topic` 写回 | 插件侧车主动调用 | 不影响，写的是主题文档 |
| L3 普通插件 | `POST /composer/insert` 注入输入框 | 插件侧车主动调用 | 不影响，是否发送由用户决定 |

因为插件只能「自己决定何时调用」，宿主从不在发送路径上等待或唤醒插件，所以**不存在多插件钩子的调用优先级/排序问题**。

权限模型：白名单由 `supportedPermissions` 唯一维护，每个权限必须在网关有对应端点，**不允许「能勾选但无端点」的空权限**；安装时默认全部不授权，撤销后运行中的侧车下次请求即 403，无需重启。权限变更与能力调用由 `AuditLog` 追加写入 `plugin-audit.jsonl`。

官方身份：`Registry.Install` 用编译期白名单 ID（`officialPlugins`）与来源 `verified` **双条件**判定 `Trust = official`；只有 official 才被授予 `privilegedPermissions` 中的能力，非官方插件即使清单声明、或用户勾选，也会被 `stripPrivileged` 丢弃；重装为 unverified 会立即降级并撤销特权。