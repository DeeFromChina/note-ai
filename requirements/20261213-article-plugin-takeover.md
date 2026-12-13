# 需求：宿主不再保留稿件与文章视图，由插件接管界面

> 状态：已完成
> 依据：用户 2026-12-13 指令「`view-works.html` 和 `view-article.html` 应该要从我们项目上删除，由各自的插件来接管，我们不保留他们的代码」
> 关联：`requirements/20261213-side-nav-removal.md`（同一决策链：稿件与计划、稿件改由插件中心统一提供）

## 1. 目标

宿主（`go/internal/web/`）不再保留「稿件列表」与「文章正文」两套界面代码，也不再保留稿件业务后端；这两个界面的渲染职责与稿件业务由插件承担。宿主只保留插件所需的宿主能力，经 `/plugin-bridge/v1` 网关按权限白名单开放（会话读取与 LLM 调用），不保留任何稿件接口。

## 2. 需求清单

| 编号 | 需求 | 验收标准 | 实现锚点（知识库文档 + 符号名，禁止写行号） |
|---|---|---|---|
| RQ-20261213-09 | 删除中间列的稿件视图片段 `view-works.html` 及 `main-column.html` 中对它的引用 | `grep -c 'view-works' go/internal/web/partials/main-column.html` = 0；渲染结果不含 `#works-view`；`#work-filter`、`#work-summary`、`#work-list` 均 0 命中 | `MODULES.md#3-web-层` · 模板 `view-works` |
| RQ-20261213-10 | 删除中间列的文章视图片段 `view-article.html` 及 `main-column.html` 中对它的引用 | `grep -c 'view-article' go/internal/web/partials/main-column.html` = 0；渲染结果不含 `#article-view`；`#article-body`、`#article-rail`、`#sub-chat` 均 0 命中 | `MODULES.md#3-web-层` · 模板 `view-article` |
| RQ-20261213-11 | 删除宿主前端稿件与文章界面逻辑 `articles.js`（含 `switchView` 的 works / article 分支、`renderWorks`、`renderArticleBody`、改稿与排期交互） | `index.html` 不再加载 `articles.js`；`switchView` 只处理 `talk` 与 `plugin:*`；`grep -c 'articles.js' index.html` = 0 | `MODULES.md#3-web-层` · 符号 `switchView`、`renderWorks`、`renderArticleBody` |
| RQ-20261213-12 | 清除 `state.js` 中稿件与文章相关的 DOM 缓存与状态字段 | 检索 `worksView`、`articleView`、`articleBody`、`articleRail`、`workFilter`、`workList`、`workSummary`、`subChat`、`subInput`、`scopeAll` 于 `state.js` 均为 0 命中；`state` 中不再有 `articles`、`currentArticleId`、`articlesLoading` | `MODULES.md#3-web-层` · 符号 `elements`、`state` |
| RQ-20261213-13 | 清除 `core.js` 中「生成文章」按钮绑定与 `refreshArticles()` 启动调用 | 检索 `generateArticleButton`、`generateArticle`、`refreshArticles` 于 `core.js` 均为 0 命中；`boot` 仍完成其余绑定且无异常 | `MODULES.md#3-web-层` · 符号 `boot` |
| RQ-20261213-14 | 删除对话视图标题栏的「生成文章」按钮 `#generate-article-btn` | `grep -c 'generate-article-btn' go/internal/web/partials/view-chat.html` = 0；渲染结果 0 命中 | `MODULES.md#3-web-层` · 模板 `view-chat` |
| RQ-20261213-15 | 清除 `sessions.js` 中会话项「有稿件」标记逻辑 `articlesOfSession` / `bookmarkOf` 对 `state.articles` 的依赖 | 检索 `articlesOfSession`、`state.articles` 于 `sessions.js` 均为 0 命中；会话列表仍正常渲染 | `MODULES.md#3-web-层` · 符号 `renderSessions`、`bookmarkOf` |
| RQ-20261213-16 | 删除宿主稿件后端栈：`go/internal/article` 包、`go/internal/store/article_store.go`、`go/internal/web/article_handlers.go`，以及 `server.go` 中 `articleService` / `articleStore` 装配与 `/api/articles`、`/api/article/` 路由注册 | 检索 `articleService`、`articleStore`、`handleArticles`、`handleArticle` 于 `go/internal/web` 均为 0 命中；`go build ./...` 与 `go test ./...` 通过；插件经 `/proxy` 调 `/api/articles` 仍正常返回 | `MODULES.md#95-article` · 符号 `Service` |
| RQ-20261213-17 | 三处同步（契约 / 基线 / 规则）：中间列契约删除稿件与文章两视图登记；基线 `FR-UI-04` 标注改由插件提供；`project_rules.md` 区域节同步 | 三处文档均不再把 `#works-view` / `#article-view` 登记为宿主中间列元素；`kb_sync --verify-requirements` 通过 | `requirements/regions/main-column.md`、`requirements/20261211-project-requirements.md`、`.trae/rules/project_rules.md` |
| RQ-20261213-18 | 更新 `DirectoryV3.xml` 备注：移除 `view-works.html`、`view-article.html` 两条 | 检索 `view-works`、`view-article` 于 `DirectoryV3.xml` 均为 0 命中 | `requirements/README.md`（目录备注文件，无代码符号） |
| RQ-20261213-19 | 删除宿主历史稿件数据目录 `data/articles/`（当前含 `local/art-51d52776341dbb68.json` 一篇） | 该目录不存在；插件工作区 `workspaces/note-ai.article-workspace/data/articles/` 不受影响 | `dataformat` · 常量 `ArticlesDirName` |

## 3. 范围

- 改哪一层：页面模板（`go/internal/web/partials/`）、内嵌前端（`go/internal/web/assets/js/`）与宿主稿件后端栈（`go/internal/article`、`article_store.go`、`article_handlers.go`）。
- 以哪套实现为准：插件 `note-ai.article-workspace` 为稿件界面与业务后端的唯一事实来源；宿主只保留插件网关（`/plugin-bridge/v1`）与插件管理接口。
- 入口在哪：删除既有符号 `switchView` 的 works / article 分支、`renderWorks`、`renderArticleBody`，以及宿主 `handleArticles` / `handleArticle` 路由；不新增功能。
- 允许改动的文件清单（超出即违规，需先改需求并确认）：
  - `go/internal/web/partials/view-works.html`（删除）
  - `go/internal/web/partials/view-article.html`（删除）
  - `go/internal/web/partials/main-column.html`
  - `go/internal/web/partials/view-chat.html`
  - `go/internal/web/assets/js/articles.js`（删除）
  - `go/internal/web/assets/css/article.css`（删除）
  - `go/internal/web/assets/js/state.js`
  - `go/internal/web/assets/js/core.js`
  - `go/internal/web/assets/js/chat.js`
  - `go/internal/web/assets/js/sessions.js`
  - `go/internal/web/index.html`
  - `go/internal/web/article_handlers.go`（删除）
  - `go/internal/web/server.go`
  - `go/internal/article/article.go`（删除）
  - `go/internal/article/article_test.go`（删除）
  - `go/internal/store/article_store.go`（删除）
  - `go/internal/model/model.go`（仅当确认 `Article` 系列类型无其他使用者时删）
  - `requirements/regions/main-column.md`
  - `requirements/20261211-project-requirements.md`
  - `.trae/rules/project_rules.md`
  - `requirements/20261213-article-plugin-takeover.md`
  - `requirements/README.md`
  - `knowledge/INDEX.md`、`knowledge/MODULES.md`、`docs/需求文档.md`（知识库断链清理）
  - `DirectoryV3.xml`
  - `~/Library/Application Support/note-ai/data/articles/`（宿主历史稿件数据目录，删除）

## 4. 不做什么

- 不改插件 `note-ai.article-workspace` 的任何代码（插件属独立分发物，不在本仓）。
- 不改插件网关 `/plugin-bridge/v1/{context,sessions,sessions/,llm/complete}` 与插件管理接口 `/api/plugins/*`、`/api/plugin-center/catalog`。
- 不改 `layout.css` / `article.css` 中 `.works-view`、`.article-view` 系列规则（成为死代码，是否清理见待确认项）。
- 不改右侧插件面板、左侧栏、全局浮层区任何元素。
- 不改 `#plugin-view-host` 与插件挂载协议。
- 不迁移宿主 `data/articles/` 下的历史稿件数据到插件工作区（迁移方案见待确认项）。

## 5. 验收方式

- 命令：
  - `cd go && go build ./... && go test ./...`
  - `python3 tools/kb_sync.py --update && python3 tools/kb_sync.py --verify && python3 tools/kb_sync.py --verify-requirements`
  - 反向断言：`grep -rn 'works-view\|article-view\|articles.js\|articleService\|ArticleStore' go/internal` 应为 0 命中
- 人工检查点：
  - 浏览器打开首页，中间列只有对话视图；不再有「稿件与计划」页与文章正文页。
  - 对话标题栏不再有「生成文章」按钮。
  - 插件中心「打开」稿件视图后，列表、改稿、排期、发布、导出功能正常（数据由插件侧车自身提供，不经宿主接口）。
  - 宿主 `curl -s localhost:<port>/api/articles` 应返回 404（路由已删）。
  - 浏览器控制台无 `TypeError: Cannot read properties of null` 类异常。
- 知识库校验：`python3 tools/kb_sync.py --verify` 断链必须为 0。

## 6. 反向断言（删除 / 移除类需求必填）

| 断言 | 关联需求 | 目标选择器 / 符号 | 断言位置 | 断言内容 |
|---|---|---|---|---|
| A1 | RQ-20261213-09 | `#works-view`、`#work-filter`、`#work-summary`、`#work-list` | `partials/` 全文检索；渲染结果全文检索 | 0 命中 |
| A2 | RQ-20261213-10 | `#article-view`、`#article-body`、`#article-rail`、`#sub-chat` | `partials/` 全文检索；渲染结果全文检索 | 0 命中 |
| A3 | RQ-20261213-11 | `articles.js`、`renderWorks`、`renderArticle` | `index.html` 与 `assets/js/` 全文检索 | 0 命中 |
| A4 | RQ-20261213-12 | `worksView`、`articleView`、`articleBody`、`articleRail`、`workFilter`、`workList`、`subChat`、`scopeAll` | `state.js` 全文检索 | 0 命中 |
| A5 | RQ-20261213-13 | `generateArticleButton`、`generateArticle`、`refreshArticles` | `core.js` 全文检索 | 0 命中 |
| A6 | RQ-20261213-14 | `#generate-article-btn` | `partials/view-chat.html` 全文检索 | 0 命中 |
| A7 | RQ-20261213-15 | `articlesOfSession`、`state.articles` | `sessions.js` 全文检索 | 0 命中 |
| A8 | RQ-20261213-16 | `/api/articles`、`/api/article/`、`articleService`、`articleStore` | `go/internal/web/server.go` 路由与装配处 | 0 命中（路由与字段均已删） |
| A9 | RQ-20261213-16 | `go/internal/article/`、`go/internal/store/article_store.go`、`go/internal/web/article_handlers.go` | 文件存在性 | 三个文件 / 目录均已不存在 |

## 7. 对基线的影响

- 影响类型：删除能力（宿主不再提供稿件与文章界面，也不再承载稿件业务后端）。
- 影响的基线需求编号：`FR-UI-04`（提供稿件工作台）、`FR-ARTICLE-01` ~ `FR-ARTICLE-07`（稿件业务能力）。
- 是否回写基线：是。
  - `FR-UI-04` 改为「稿件工作台由插件 `note-ai.article-workspace` 提供，宿主不内置该界面」，与 `FR-UI-03`（归纳文档改由插件承载）的处理方式一致。
  - `FR-ARTICLE-01` ~ `FR-ARTICLE-07` 的「实现锚点」从 `MODULES.md#95-article` 改为「插件 `note-ai.article-workspace` 侧车（不在本仓）」，能力描述保留但标注「由插件实现，宿主不内置」。
- `MODULES.md#95-article` 与 `API.md#4.5-稿件与排期` 需整体删除或标注「已移出宿主」。

## 8. 待确认项

- [x] **后端归属已确认（原判断更正）**：插件前端的 `ctx.api.fetch` 会自动加 `/proxy` 前缀，请求经宿主 `handleProxy` 转发到**插件自己的侧车**，不是宿主 `/api/articles`。侧车二进制内已含 `internal/httpapi/handler.go`、`internal/workspace/service.go`、`internal/model/model.go`，稿件业务后端已完整存在。确认：宿主稿件后端栈（`go/internal/article`、`article_store.go`、`article_handlers.go`、`server.go` 相关装配与路由）一并删除。
- [x] **历史稿件数据：已确认删除**。用户 2026-12-13 答复「历史的稿件不需要了，可删除」。宿主 `data/articles/`（含 `local/art-51d52776341dbb68.json`）整目录删除，不迁移；插件工作区 `workspaces/note-ai.article-workspace/data/articles/` 为空，不受影响。对应 RQ-20261213-19。
- [x] **删除后插件仍能取数：已确认**。用户 2026-12-13 答复「宿主路由可以让插件调用」。但该答复引出「宿主能力外放」新议题，见 `20261213-plugin-host-api-exposure.md`；本需求中稿件接口仍按 RQ-16 删除，稿件业务由插件侧车闭环。
- [x] **「各自的插件」指同一个插件**：当前数据目录只装了 `note-ai.article-workspace` 一个插件，它同时实现了 `works`（稿件列表）与 `article`（文章正文）两个视图（内部 `state.view` 切换）。确认：两个视图都由这同一个插件接管，不拆成两个插件。
- [x] **`view-article` 确实要删**：文章正文（含改稿子会话、段落批注）与稿件列表在插件内是同一套实现。确认：宿主两份都删，不留「只删 works 留 article」的中间态。
- [x] **`#generate-article-btn` 一并删除**：该按钮在对话标题栏，作用是「从当前会话生成稿件」。删掉后，用户生成稿件的入口只剩插件内部。
- [x] **会话项「有稿件」标记消失**：`sessions.js` 的 `bookmarkOf` 用 `state.articles` 给左侧栏会话项打标记，删除后左侧栏不再显示该标记。接受该表现变化。
- [x] **CSS 死代码处理**：`article.css` 整份删除（其规则全部服务于已删视图）；`layout.css` 中 `.works-view`、`.work-list` 等零散规则本次暂留，见「遗留项」。
- [x] 需求理解正确（用户 2026-12-13 明确「按你的来」「先做删除吧」）

## 8. 遗留项（已知但本次未处理）

- `layout.css` 中 `.works-view`、`.work-list`、`.work-card` 等规则已失去使用者，成为死代码；本次未清理，避免在同一轮扩大改动面，可另立需求统一清理。

## 交付核对（收尾时填写）

| 编号 | 状态 | 证据（符号 / 命令结果 / 人工检查点结论） |
|---|---|---|
| RQ-20261213-09 | 已实现 | `view-works.html` 已删除；`grep -c 'view-works' main-column.html` = 0 |
| RQ-20261213-10 | 已实现 | `view-article.html` 已删除；`grep -c 'view-article' main-column.html` = 0 |
| RQ-20261213-11 | 已实现 | `articles.js` 已删除且 `index.html` 不再引用；`switchView` 仅处理 `talk` |
| RQ-20261213-12 | 已实现 | `state.js` 检索 `worksView`/`articleView`/`articleBody`/`articleRail`/`workFilter`/`workList`/`workSummary`/`subChat`/`subInput`/`scopeAll` 均 0 命中 |
| RQ-20261213-13 | 已实现 | `core.js` 检索 `generateArticleButton`/`generateArticle`/`refreshArticles` 均 0 命中 |
| RQ-20261213-14 | 已实现 | `grep -c 'generate-article-btn' view-chat.html` = 0 |
| RQ-20261213-15 | 已实现 | `sessions.js` 检索 `articlesOfSession`/`state.articles` 均 0 命中；`bookmarkOf` 已移除 |
| RQ-20261213-16 | 已实现 | `go/internal/article`、`article_store.go`、`article_handlers.go` 均不存在；`server.go` 检索 `articleService`/`articleStore`/`handleArticles`/`handleArticle` 为 0；`go build ./...` 与 `go test ./...` 全部通过 |
| RQ-20261213-17 | 已实现 | `main-column.md`、基线 `FR-ARTICLE-01~07` 与 `FR-UI-04`、`project_rules.md` 三处均不再登记宿主稿件视图；`kb_sync --verify-requirements` 通过（9 份文档 / 117 条需求） |
| RQ-20261213-18 | 已实现 | `DirectoryV3.xml` 检索 `article`/`view-works`/`view-article` 均 0 命中 |
| RQ-20261213-19 | 已实现 | `~/Library/Application Support/note-ai/data/articles` 已删除，`data/` 下不再有 `articles/` 目录 |
| 附加：`article.css` | 已实现 | `assets/css/article.css` 已删除；`index.html` 不再引用该样式表 |
| 附加：知识库断链 | 已实现 | `kb_sync --verify` 通过（122 个源文件、10 份文档，无断链） |

## 变更记录

| 日期 | 变更点 | 依据 | 原因 |
|---|---|---|---|
| 2026-12-13 | 初版创建：删除宿主稿件与文章两个视图片段及前端逻辑，界面改由插件接管，保留数据接口 | 用户 2026-12-13 原文：「`view-works.html` 和 `view-article.html` 应该要从我们项目上删除，由各自的插件来接管，我们不保留他们的代码」 | 落实「稿件做成插件」决策，消除宿主与插件两份实现重复维护 |
| 2026-12-13 | 范围扩大：删除宿主稿件后端栈（`go/internal/article`、`article_store.go`、`article_handlers.go` 及 `server.go` 装配与路由）；RQ-16 由「保留接口」改为「删除接口」；新增 A8/A9 反向断言；基线影响扩至 `FR-ARTICLE-01~07` | 用户 2026-12-13 追问：「前端页面已经让插件实现了，后端不是也应该让插件实现吗？」 | 核实发现插件前端 `ctx.api.fetch` 经 `/proxy` 转发到插件自身侧车，宿主 `/api/articles` 并非插件数据源；宿主后端与插件侧车是两份重复实现 |
| 2026-12-13 | 执行完成：删除 4 个前端文件与 3 个后端文件（含 `article.css`、`model.Article` 系列类型），删除宿主历史稿件数据目录；清理知识库与需求锚点断链；范围清单补登 `article.css`、`chat.js`、`knowledge/*`、`data/articles/` | 用户 2026-12-13 指令「按你的来」「先做删除吧」 | 落实插件接管决策；`article.css` 全部规则服务于已删视图，随视图一并删除，避免遗留死样式 |