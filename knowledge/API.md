

# HTTP 接口清单（API）

<!-- kb-sources: go/internal/model/model.go, go/internal/plugin/api.go, go/internal/plugin/bridge.go, go/internal/web/auth_handlers.go, go/internal/web/chat_handlers.go, go/internal/web/deepseek_handlers.go, go/internal/web/jobs.go, go/internal/web/server.go, go/internal/web/session_handlers.go, go/internal/web/version_handlers.go -->

> 路由注册总表见 `go/internal/web/server.go` 的 `buildMux`。

## 鉴权约定

- 除公开路径外，所有 `/api/*` 都需要登录态。
- 公开路径白名单：`/api/health`、`/api/auth/me`、`/api/auth/register`、`/api/auth/login`、`/api/auth/logout`、`/api/version`。
- Responses 接口（`/v1/responses`、`/api/v1/responses`）走 Bearer 校验，不走 Cookie 登录态。
- Responses 的 Bearer 密钥来自环境变量 `NOTE_AI_API_KEY`（`responsesAuthorized`），**留空即不校验**；该密钥与 `LLM_API_KEY` 无关。
- 判定逻辑：`go/internal/web/server.go` 的 `isPublicPath` 与 `requireLogin`。

## 1. 基础

| 方法 | 路径 | 说明 | 处理符号 |
|---|---|---|---|
| GET | / | 返回前端页面 | handleIndex |
| GET | /api/health | 健康检查 | 匿名函数 |
| GET | /api/version | 当前版本与更新状态 | handleVersion |

## 2. 认证

| 方法 | 路径 | 说明 | 处理符号 |
|---|---|---|---|
| GET | /api/auth/me | 当前登录用户 | handleAuthMe |
| POST | /api/auth/register | 注册 | handleRegister |
| POST | /api/auth/login | 登录 | handleLogin |
| POST | /api/auth/logout | 登出 | handleLogout |

## 3. 会话

`/api/session/` 为前缀路由，由 `handleSession` 按方法与后缀分发：

| 方法 | 路径 | 说明 | 处理符号 |
|---|---|---|---|
| GET | /api/session/{id} | 会话详情（支持 `limit` / `before_seq` 分页） | writeSessionPayload |
| POST | /api/session/{id}/title | 修改会话标题 | handleSessionTitle |
| POST | /api/session/{id}/pin | 置顶 / 取消置顶 | handleSessionPin |
| DELETE | /api/session/{id} | 删除会话（连带主题文档） | handleSessionDelete |
| GET | /api/sessions | 会话列表（含摘要、排序） | handleSessions |

分页参数：`pageLimit`、`pageBeforeSeq`（`go/internal/web/session_handlers.go`）。

## 4. 聊天

| 方法 | 路径 | 说明 | 处理符号 |
|---|---|---|---|
| POST | /api/chat | 普通提问，返回回答 | handleChat |
| POST | /api/chat（`"stream":true`） | 同上，但以 SSE 增量输出 | handleChat → Server.streamChat |
| GET | /api/composer/pending | 前端轮询：取走插件注入输入框的文本与会话刷新标记（浏览器会话鉴权） | handleComposerPending |
| POST | /v1/responses | OpenAI Responses API（支持流式） | handleResponses |
| POST | /api/v1/responses | 同上（带 `/api` 前缀的等价入口） | handleResponses |

流式输出由 `streamResponses` 处理，SSE 渲染在 `RenderSSE`。

`/api/chat` 传 `"stream": true` 时响应为 `text/event-stream`，事件序列：

| 事件 | 载荷 | 含义 |
|---|---|---|
| `session` | `session_id` | 会话已确定，前端可先渲染气泡 |
| `thinking` | `text` | 思考过程增量片段（仅 `thinking=true` 时出现） |
| `delta` | `text` | 本轮回答增量片段 |
| `answer` | `session_id`、`answer` | 完整回答（增量与最终文本不一致时补发） |
| `done` | 同同步响应 `chatPayload` | 与同步响应字段完全一致（不含任何主题归纳字段） |
| `error` | `error` | 生成失败 |

请求体可选开关（缺省均 false，行为与改造前一致）：

| 字段 | 含义 | 处理符号 |
|---|---|---|
| `thinking` | 开启 DeepSeek 思考模式，`thinking_enabled` | chatOptionsFromPayload |
| `search` | 开启 DeepSeek 联网搜索，`search_enabled` | chatOptionsFromPayload |

不传 `stream` 时行为与改造前完全一致（一次性 JSON）。

`/api/chat` 响应由 `chatPayload` 组装，只有五个字段：

| 字段 | 含义 |
|---|---|
| `session_id` | 本轮所属会话 id |
| `session_title` | 会话标题 |
| `answer` | 本轮回答正文 |
| `messages` | 会话末尾 2 条消息（供前端增量渲染） |
| `total_messages` | 会话消息总数 |

**响应不含任何主题归纳字段**（`topic_document` / `topic_markdown` / `topic_degraded` / `topic_error` 均已移除）。归纳已移交官方插件，宿主不在提问链路生成归纳，插件通过 `GET/PUT /plugin-bridge/v1/sessions/{id}/topic` 自行读写。`chat_handlers_test.go` 有负向断言守住这一点。

`/api/session/{id}`（`writeSessionPayload`）仍返回 `topic_document` 与 `topic_markdown`，用于前端展示已有文档；无文档时 `topic_document` 为 `null`、`topic_markdown` 为空串。`TopicDocument` 的字段定义见 `go/internal/model/model.go`。

## 4.5 稿件与排期

`/api/article/` 为前缀路由，由 `handleArticle` 按后缀分发；`/api/articles` 由 `handleArticles` 处理。

| 方法 | 路径 | 说明 | 处理符号 |
|---|---|---|---|
| GET | /api/articles | 当前用户全部稿件列表 | handleArticles |
| POST | /api/articles | 生成稿件（`session_id`）；`mode=split` 时按 `title` 另起一篇 | handleArticles |
| GET | /api/article/{id} | 稿件详情（含段落与改稿子会话） | handleArticle |
| DELETE | /api/article/{id} | 删除稿件 | handleArticle |
| POST | /api/article/{id}/segment | 更新指定段落正文（`index` / `md`） | handleArticle |
| POST | /api/article/{id}/plan | 更新排期（`channel` / `at` / `status`） | handleArticle |
| POST | /api/article/{id}/publish | 标记发布 | handleArticle |
| POST | /api/article/{id}/regenerate | 依据当前归纳重新生成全文 | handleArticle |
| POST | /api/article/{id}/revise | 改稿子会话（`scope` = full / segment，`index`，`instruction`） | handleArticle |
| GET | /api/article/{id}/markdown | 导出 Markdown 正文 | handleArticle |

稿件读写全部落在 `data/articles/`，与 `sessions/`、`topics/` 互不影响。

## 4.6 插件管理

宿主管理接口由 `go/internal/plugin/api.go` 的 `API.Register` 挂载。

| 方法 | 路径 | 说明 | 处理符号 |
|---|---|---|---|
| GET | /api/plugins | 已安装插件列表（含来源 `source`、信任标记 `trust`、沙箱状态 `sandbox` 与 `privileged_permissions` 特权清单） | handlePlugins |
| POST | /api/plugins?center=1&id=… | 从插件中心安装（目录摘要 + ed25519 验签 + 清单一致性校验，`trust=verified`） | handleInstallFromCenter |
| POST | /api/plugins?url=… | 用户输入插件地址安装（`trust=unverified`） | handleInstallFromURL |
| POST | /api/plugins | multipart 上传插件包安装（`trust=unverified`） | handleInstallUpload |
| GET | /api/plugin-center/catalog | 代理拉取插件中心目录 | handleCatalog |
| * | /api/plugins/{id}/… | 插件详情、启停、设置、卸载、静态资源与业务代理 | handlePlugin |

插件侧车回调宿主能力的网关前缀为 `/plugin-bridge/v1`（`go/internal/plugin/bridge.go`）：

| 方法 | 路径 | 说明 | 处理符号 |
|---|---|---|---|
| GET | /plugin-bridge/v1/context | 插件运行上下文（owner、权限、设置） | handleContext |
| GET | /plugin-bridge/v1/sessions | 会话列表（需 `sessions.read`） | handleSessions |
| GET | /plugin-bridge/v1/sessions/{id}/… | 标题 / 消息 / 归纳文档（需 `sessions.read`） | handleSession |
| PUT | /plugin-bridge/v1/sessions/{id}/topic | 写回主题文档（需 `topics.write`，**仅 official 插件**） | handleTopicWrite |
| POST | /plugin-bridge/v1/composer/insert | 把文本投递到用户输入框（需 `chat.composer`），面板关闭时仍可用 | handleComposerInsert |
| POST | /plugin-bridge/v1/llm/complete | 代调用模型（需 `llm.complete`，密钥由宿主持有） | handleLLMComplete |
| GET | /plugin-bridge/v1/llm/models | 可用模型清单（需 `llm.models`，只回模型名） | handleLLMModels |
| GET | /plugin-bridge/v1/host/info | 宿主版本 / 语言 / 插件 ID（需 `host.info`） | handleHostInfo |

网关鉴权：`X-Plugin-Token` + `X-Plugin-Id` 绑定校验；owner 一律取自安装态，请求头 `X-Note-AI-Owner` 仅用于一致性校验，不符直接拒绝。
权限白名单由 `supportedPermissions` 唯一维护，**每个权限必须在网关有对应端点**，不允许「能勾选但无端点」的空权限。
特权能力 `topics.write` 只授予 `Trust = official` 的插件：`Registry.Install` 用编译期白名单 ID + 来源 `verified` 双条件判定身份，非官方插件即使清单声明也会被 `stripPrivileged` 丢弃。

插件管理侧另有审计只读接口：

| 方法 | 路径 | 说明 | 处理符号 |
|---|---|---|---|
| GET | /api/plugins/{id}/audit | 该插件权限变更与能力调用记录、各权限调用次数 | handleAudit |

## 5. DeepSeek 账号与同步

| 方法 | 路径 | 说明 | 处理符号 |
|---|---|---|---|
| GET | /api/deepseek/credentials | 当前凭据状态（脱敏） | handleDeepseekCredentials |
| GET | /api/deepseek/accounts | 账号列表 | handleDeepseekAccounts |
| POST | /api/deepseek/verify | 校验凭据有效性 | handleDeepseekVerify |
| POST | /api/deepseek/login | 发起浏览器登录任务 | handleDeepseekLogin |
| GET | /api/deepseek/login/{jobId} | 查询登录任务状态 | handleDeepseekLoginJob → handleDeepseekLoginStatus |
| POST | /api/deepseek/sync | 发起历史同步任务 | handleDeepseekSync |
| GET | /api/deepseek/sync/{jobId} | 查询同步任务状态 | handleDeepseekSyncJob → handleDeepseekSyncStatus |

登录与同步均**立即返回 202 + job_id**，状态由前端轮询 `{jobId}` 接口获取。
后台任务状态结构由 `jobState` / `jobManager` 管理（`go/internal/web/jobs.go`）。

## 6. 响应约定

- JSON 响应统一由 `writeJSON` 输出。
- 错误响应统一走各模块的 `writeXxxError`（如 `writeChatError`、`writeDeepseekError`、`writeAuthError`）。
- 状态码：成功 200/201，参数错误 400，未登录 401，无权限 403，不存在 404，冲突 409。