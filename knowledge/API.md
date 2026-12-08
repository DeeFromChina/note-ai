<!-- kb-sources: go/internal/web/auth_handlers.go, go/internal/web/chat_handlers.go, go/internal/web/deepseek_handlers.go, go/internal/web/jobs.go, go/internal/web/server.go, go/internal/web/session_handlers.go, go/internal/web/version_handlers.go, python/note_ai/web_app.py -->


e# HTTP 接口清单（API）

> 路由注册总表见 `go/internal/web/server.go` 的 `buildMux`。Go 与 Python 两版接口保持一致。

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
| POST | /api/chat | 普通提问，返回回答与主题路径 | handleChat |
| POST | /api/chat（`"stream":true`） | 同上，但以 SSE 增量输出 | handleChat → Server.streamChat |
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
| `done` | 同同步响应 `chatPayload` | 含主题文档等全部字段 |
| `error` | `error` | 生成失败 |

请求体可选开关（缺省均 false，行为与改造前一致）：

| 字段 | 含义 | 处理符号 |
|---|---|---|
| `thinking` | 开启 DeepSeek 思考模式，`thinking_enabled` | chatOptionsFromPayload |
| `search` | 开启 DeepSeek 联网搜索，`search_enabled` | chatOptionsFromPayload |

不传 `stream` 时行为与改造前完全一致（一次性 JSON）。

`/api/chat` 响应由 `chatPayload` 组装，关键字段：

| 字段 | 含义 |
|---|---|
| `answer` | 本轮回答正文 |
| `topic_document` | 最新主题文档（含 `digested_seq` 游标） |
| `topic_markdown` | 由主题文档渲染出的 Markdown |
| `topic_degraded` | 本轮归纳是否未完全成功（部分块失败，已成功的块已落盘） |
| `topic_error` | 归纳失败原因；`topic_degraded=false` 时为空 |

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