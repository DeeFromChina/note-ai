# 关键链路（FLOWS）

<!-- kb-sources: go/cmd/note-ai/main.go, go/internal/chat/chat.go, go/internal/deepseek/browser_login.go, go/internal/deepseek/completion.go, go/internal/deepseek/sync.go, go/internal/topic/updater.go, go/internal/web/chat_handlers.go, go/internal/web/jobs.go -->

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

设计要点：

- **旧格式拒绝启动**是刻意的。自动升级一旦出错会静默损坏数据，宁可让用户显式跑迁移工具。
- **端口顺延**而非固定失败，避免开发时反复被杀进程。
- `.app` 场景下数据目录不在包内，而在 `Application Support`，避免签名后被写坏。

## 2. 一次提问（/api/chat）

```
handleChat
 ├─ stream=true?
 │   └─ Server.streamChat            以 SSE 增量输出（事件 session / thinking / delta / answer / done / error）
 │       └─ chatOptionsFromPayload    解析 thinking / search 开关，包装成 deepseek.CompletionOptions
 └─ chat.Service.Ask（或 AskStream，带 StreamCallbacks）
     ├─ sessionStore.GetOwner          已有 owner 冲突则拒绝（ErrForeignOwner）
     ├─ sessionStore.LoadTail          取最近 contextMessageWindow(40) 条消息
     ├─ topicStore.Load                读取已有主题文档
     ├─ 有 DeepSeek SessionManager?
     │   ├─ 是 → manager.Ask / manager.AskStream(history, recap, options)    recap 为已有主题 Markdown（截断至 recapMaxChars）
     │   └─ 否 → 直接返回 ErrNoDeepSeekCredentials，无任何付费 API 兜底
     ├─ sessionStore.Append            写入本轮 user/assistant 两条消息
     ├─ chat.Service.digestSession     按 digested_seq 增量归纳主题文档
     │   ├─ sessionStore.LoadRange     从 digested_seq 之后分批读（每批 DigestReadBatch=500 条）
     │   ├─ topic.Updater.DigestIncremental
     │   │   └─ splitDigestChunks      按 digestChunkChars(6000) 切块，对齐问答轮次
     │   ├─ 每块成功后立即 topicStore.Save（断点续传）
     │   ├─ afterSeq 取 document.DigestedSeq（未推进即停止，避免重复读同一批）
     │   └─ 失败 → TopicDegraded=true，保留已成功的块，未成功的块下一轮重试
     └─ topicStore.Save                落盘 json + md
```

流式链路（`stream=true`）：

```
Server.streamChat
 ├─ responses.RenderSSE + Flush       每个事件后立即 flush
 ├─ chat.Service.AskStream
 │   ├─ StreamingAnswerer? → AskStream  透传 deepseek.StreamDelta（按 Kind 分流）
 │   └─ 否则回退到 Ask                 无流式实现时仍返回完整回答
 ├─ thinking 事件                     思考片段增量（KindThinking），前端渲染为可折叠「思考过程」块
 ├─ delta 事件                        回答增量，前端实时追加并渲染 Markdown
 ├─ answer 事件                       回答结束即推送（不必等主题归纳完成）
 └─ done 事件                         主题归纳完成后推送 chatPayload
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
- **SSE 为可选开关**：`stream` 参数缺省时行为与改造前完全一致，一次性返回 `chatPayload`；`stream=true` 才走 `Server.streamChat`，字段结构不变，仅把"一次性输出"换成"增量 + 最终汇总"。
- **思考与联网默认关闭**：`thinking` / `search` 缺省为 false，请求体里 `thinking_enabled` / `search_enabled` 显式取 `CompletionOptions` 的值，不再硬编码，因此旧客户端行为完全不变。
- **思考内容只走 `thinking` 事件**：`chat.askManager` 按 `StreamDelta.Kind` 分流，`KindThinking` 走 `StreamCallbacks.Thinking`，只有 `KindResponse` 才进入正文增量，避免推理文本混进回答与落盘内容。
- **搜索与辅助片段不进正文**：`normalizeKind` 把 `SEARCH*` 归为 `KindSearch`、其余未知类型归为 `KindAuxiliary`，两者都不透传，防止检索结果或 TIP 片段污染气泡。
- **回答与主题归纳分阶段推送**：`answer` 事件在回答生成后立刻推送，前端先把气泡定型并提示"正在整理主题文档"，`done` 事件在归纳结束后补齐主题文档，避免用户为归纳耗时干等。
- **增量不一致时补发完整回答**：`AnswerDone` 里比对已推送增量与最终 `reply.Text`，不一致才补 `answer` 事件，保证前端文本与落盘一致（例如截断续写导致增量缺尾）。
- **已输出增量后不再重试**：`CompleteStream` 用 `emitted` 标记，一旦有增量就不重试，避免重复内容叠加。
- **写入失败即终止**：`streamChat` 里写事件返回错误后置 `closed`，后续回调全部短路，避免连接断开后继续写导致的 panic。
- **主题归纳是增量分块的，不是全量重算**：`digested_seq` 是唯一检查点，只把该 seq 之后的对话喂给模型；已归纳过的内容不再重复发送，因此长会话不会因为 transcript 截断而丢历史。
- **分块按 6000 字符预算切分并对齐问答轮次**：超长单条消息用滑窗重叠 400 字符切分（`digestChunkOverlap`），避免一句回答被硬切断后语义丢失。
- **每块成功立即落盘**：`DigestIncremental` 的 `onProgress` 回调里调用 `topicStore.Save`，中途失败时已完成的块不会白算，下一轮从 `digested_seq` 继续。
- **游标只在整条消息消化完才推进**：`digestChunk.Cursor` 由 `splitDigestChunks` 设定，超长单条消息拆成多片时只有最后一片带游标（其余为 0），避免"半条消息已推进游标 → 剩下半条永远读不到"的丢消息问题。
- **分批循环以游标为准**：`digestSession` 每轮读完一批后把 `afterSeq` 更新为 `document.DigestedSeq`；若该值没前进说明这批一块都没消化，直接返回，避免死循环重复读同一批。
- **归纳失败不再永久卡死**：旧实现失败后直接原样沿用旧文档，导致后续轮次永不重试。现在 `digestSession` 返回 `persisted` 标记，只要有任意一块成功落盘就保留该文档（失败块不推进 `digested_seq`，下一轮自动重试），只有一块都没成功时才用 `buildFallbackDocument` 兜底。
- **主题更新与回答生成在同一次请求内完成**：保证主题文档永远与对话同步，不依赖后台任务。
- **owner 隔离**：会话已有 owner 且与请求 owner 不一致时直接拒绝，防止跨账号读写。

## 3. DeepSeek 补全（含续写）

```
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

## 4. 浏览器登录抓凭据

```
handleDeepseekLogin
 └─ jobs.startLogin(port)              创建后台任务，返回 jobId + 202
     └─ go runBrowserLogin
         └─ deepseek.ExtractCredentialsFromBrowser(port, timeout, userDataDir, headless, pollInterval)
             ├─ findChromeExecutable  定位 Chrome
             ├─ launchChrome          以调试端口启动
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