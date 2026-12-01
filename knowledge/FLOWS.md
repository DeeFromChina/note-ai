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
 └─ chat.Service.Ask
     ├─ sessionStore.GetOwner          已有 owner 冲突则拒绝（ErrForeignOwner）
     ├─ sessionStore.LoadTail          取最近 contextMessageWindow(40) 条消息
     ├─ topicStore.Load                读取已有主题文档
     ├─ 有 DeepSeek SessionManager?
     │   ├─ 是 → manager.Ask(history, recap)    recap 为已有主题 Markdown
     │   └─ 否 → llmClient.CreateChatCompletion(buildChatMessages)
     ├─ sessionStore.Append            写入本轮 user/assistant 两条消息
     ├─ topicUpdater.Update            依据窗口内对话刷新主题文档
     │   └─ 失败 → buildFallbackDocument 降级，标记 TopicDegraded
     └─ topicStore.Save                落盘 json + md
```

设计要点：

- **上下文窗口固定 40 条**（`contextMessageWindow`，定义在 `chat.go`）：太长会让模型迷失重点，太短会丢上下文。
- **主题更新与回答生成在同一次请求内完成**：保证主题文档永远与对话同步，不依赖后台任务。
- **主题生成失败会降级**：`buildFallbackDocument` 生成兜底文档，同时返回 `TopicDegraded=true` 与 `TopicError`，避免整次提问因主题失败而失败。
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