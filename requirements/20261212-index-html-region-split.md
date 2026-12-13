# 需求：`index.html` 按「左中右」拆分，需求文档同步按区域拆分

> 状态：已完成
> 依据：用户 2026-12-12 指令「能将index.html拆分成不同的文件吗，按左中右的方式来拆，需求文档也按这个来拆。我觉得agent会理解有误，是因为一个页面的功能太多了，那我就拆细，这个就不会错」；用户 2026-12-12 确认「可以，拆分吧」
> 遗留：`RQ-20261212-10` 为「部分实现」——`tools/e2e_plugin_ui.py` 需传入 `.nap` 插件包，当前仓库无该产物，e2e 未执行，见交付核对表。

## 1. 目标

把「一个 431 行的页面模板 + 一份大而全的基线」拆成「每区域一个片段文件 + 每区域一份契约文档」，使改左侧栏时只需打开左侧栏的文件与契约，不必通读整页与整份基线。

## 2. 需求清单

| 编号 | 需求 | 验收标准 | 实现锚点（知识库文档 + 符号名，禁止写行号） |
|---|---|---|---|
| RQ-20261212-10 | 将 `go/internal/web/index.html` 拆为「骨架 + 区域片段」：`index.html` 只保留 `<head>`、`<body>`、区域占位与脚本；新增 `go/internal/web/partials/` 下 7 个片段：`overlays.html`、`sidebar.html`、`main-column.html`、`view-chat.html`、`view-works.html`、`view-article.html`、`plugin-panel.html` | `partials/` 下 7 个文件齐备；每个文件 ≤800 行；`index.html` 仅含骨架与脚本，断言不含 `id="chat-stream"`、`id="plugin-browser"`、`id="session-list"` 任一区域内容；服务端返回的 HTML 与原页面 DOM 等价（现有 `tools/e2e_plugin_ui.py` 全通过） | `MODULES.md#3-web-层` · 符号 `serveEmbedded` |
| RQ-20261212-11 | `embed.go` 改为模板组合：用 `template.ParseFS` 拼装骨架与片段，对外仍只返回一个完整 HTML；`-dev` 调试模式每次请求重新解析磁盘片段，改片段刷新即生效 | `cd go && go test ./...` 通过；首页响应含 `id="app-shell"` 与 `id="plugin-browser"`；`-dev` 模式下修改任一 `partials/*.html` 后刷新浏览器即生效，无需重启 | `MODULES.md#3-web-层` · 符号 `serveEmbedded`、`SetDevRoot`、`handleIndex` |
| RQ-20261212-12 | 需求文档按区域拆细：新建 `requirements/regions/` 下 4 份区域契约（`sidebar.md`、`main-column.md`、`plugin-panel.md`、`overlays.md`），每份登记「归属片段文件 / 唯一称呼 / DOM 锚点 / 包含元素 / 明确不包含 / 禁用别名 / 验收断言」；基线第 `3.10` 节改为指向契约的索引，`project_rules.md` 区域节改为「契约即唯一事实来源」，不再三处各存一份元素清单 | 4 份契约齐备且六项字段完整；基线 `3.10` 不再重复元素清单、改为链接；`python3 tools/kb_sync.py --verify-requirements` 通过；`project_rules.md` 区域节与基线 `3.10` 称呼、锚点仍逐字一致 | `MODULES.md#3-web-层` · 符号 `boot`、`switchView` |

## 3. 范围

- 改哪一层：页面模板（`go/internal/web/index.html` 与新增 `go/internal/web/partials/`）+ 内嵌服务（`go/internal/web/embed.go`）+ 文档层（`requirements/regions/`、基线、规则）。
- 以哪套实现为准：以当前 `go/internal/web/index.html` 的 DOM 结构为唯一事实来源；`docs/` 原型稿不作依据。
- 入口在哪：改已有入口 `handleIndex` → `serveEmbedded` 的取页逻辑，不新增路由、不新增前端脚本。
- 允许改动的文件清单（超出即违规，需先改需求并确认）：
  - `go/internal/web/index.html`
  - `go/internal/web/partials/overlays.html`（新增）
  - `go/internal/web/partials/sidebar.html`（新增）
  - `go/internal/web/partials/main-column.html`（新增）
  - `go/internal/web/partials/view-chat.html`（新增）
  - `go/internal/web/partials/view-works.html`（新增）
  - `go/internal/web/partials/view-article.html`（新增）
  - `go/internal/web/partials/plugin-panel.html`（新增）
  - `go/internal/web/embed.go`
  - `requirements/regions/README.md`（新增）
  - `requirements/regions/sidebar.md`（新增）
  - `requirements/regions/main-column.md`（新增）
  - `requirements/regions/plugin-panel.md`（新增）
  - `requirements/regions/overlays.md`（新增）
  - `requirements/20261211-project-requirements.md`
  - `requirements/README.md`
  - `.trae/rules/project_rules.md`
  - `knowledge/MODULES.md`
  - `knowledge/INDEX.md`

## 4. 不做什么

- 不改任何 DOM 结构、`id`、`class`、文案与元素嵌套层级（纯搬移，只允许 `<template>` 元素因归属区域而换位置）。
- 不删除 `#side-nav`、不改 `state.js` / `articles.js` / `plugins.js` 任何符号——该动作仍属 `INC-01-T1`，须另立 RQ。
- 不新增前端脚本、不改 CSS、不改 `assets/` 下任何文件。
- 不拆基线中的非 UI 域（SESSION / TOPIC / ARTICLE / PLUGIN / ACCOUNT / LLM / DATA / RUNTIME），本次只拆 UI 区域。
- 不引入第三方模板库，只用标准库 `text/template`。

## 5. 验收方式

- 命令：
  - `cd go && go test ./...`
  - `python3 tools/e2e_plugin_ui.py`（需先本地起服务）
  - `python3 tools/kb_sync.py --update && python3 tools/kb_sync.py --verify`
  - `python3 tools/kb_sync.py --verify-requirements`
- 人工检查点：浏览器打开首页，左侧栏会话列表、中间三视图切换、右侧插件面板页签与 iframe、登录浮层与各模态框，外观与拆分前逐像素一致。
- 反向断言：拆分后 `index.html` 全文不含 `id="chat-stream"` / `id="plugin-browser"` / `id="session-list"`；`partials/` 下每个文件均可被 `{{template}}` 引用且不重复定义同名模板。

## 6. 反向断言（删除 / 移除类需求必填）

本次为纯搬移，非删除类需求，无删除断言；但有「骨架不得再承载区域内容」的等价断言，见第 5 节。

## 7. 对基线的影响

- 影响类型：纯重构（DOM 与行为不变）。
- 影响的基线需求编号：`FR-UI-08`（区域登记的组织方式由「基线内嵌清单」改为「基线指向区域契约」，需求语义不变）。
- 是否回写基线：是。`3.10` 节改为索引式，元素清单下沉到 `requirements/regions/*.md`；`FR-UI-09` 的「偏离现状」待办保持不变。

## 8. 待确认项

- [x] 拆分粒度：中间列是否再拆成 `view-chat` / `view-works` / `view-article` 三个片段（本方案拆，共 7 个片段），还是只拆成 `main-column.html` 一个（共 5 个片段）。→ 用户 2026-12-12 确认「拆分吧」，按 7 个片段执行。
- [x] 区域契约放在 `requirements/regions/` 子目录（不被 `req_check.py` 机器校验）是否可接受；若要机器校验，需另立 RQ 扩展 `tools/req_check.py`。→ 已按此方案落地，机器校验待另立 RQ。
- [ ] 是否顺带新增 `tools/check_regions.py`（按契约校验锚点存在与「明确不包含」0 命中）；本方案暂列为可选，不纳入本次范围。
- [x] `R-REGION-4`（一个 RQ 只改一个区域）与本次跨区域纯重构冲突，拟新增 `R-REGION-6`：DOM 不变的纯搬移可跨区域，但必须在需求中显式声明「纯重构 + DOM 不变」。→ 已在 `project_rules.md` 区域节新增 `R-REGION-6`。
- [x] 需求理解是否正确（用户确认后此条勾选）。→ 用户 2026-12-12 回复「可以，拆分吧」。

## 交付核对（收尾时填写）

| 编号 | 状态 | 证据（符号 / 命令结果 / 人工检查点结论） |
|---|---|---|
| RQ-20261212-10 | 部分实现 | 已实现部分：`partials/` 下 7 个片段齐备（`overlays` 154 行、`sidebar` 40、`main-column` 6、`view-chat` 124、`view-works` 20、`view-article` 37、`plugin-panel` 20，均 ≤800 行）；`index.html` 缩至 42 行且不含 `id="chat-stream"` / `id="plugin-browser"` / `id="session-list"`；片段内 109 个 `id` 全部出现在渲染结果中，渲染结果 111 个 `id` 无重复（多出的 2 个为骨架 `#app-shell`、`#plugin-resizer`）；渲染结果无残留 `{{`、`html`/`body` 与各标签均配平。未验证部分：`python3 tools/e2e_plugin_ui.py` **未执行**——该脚本要求传入 `.nap` 插件包路径，当前仓库内无任何 `.nap` 产物（`find . -name '*.nap'` 0 命中），缺少验收前置条件 |
| RQ-20261212-11 | 已实现 | `embed.go` 改用 `//go:embed index.html partials/*.html` + `template.ParseFS` + `ExecuteTemplate`；`cd go && go test ./...` 全部通过（`noteai/internal/web` ok）；`-dev` 模式首页 200、21853 字节，含 `id="app-shell"` / `id="side-nav"` / `id="chat-stream"` / `id="article-view"` / `id="plugin-browser"`；热加载实测：改 `partials/sidebar.html` 文案后刷新即出现改动（命中 2 次），还原后归零，无需重启 |
| RQ-20261212-12 | 已实现 | 新建 `requirements/regions/` 下 `README.md` + 4 份契约（`sidebar.md` / `main-column.md` / `plugin-panel.md` / `overlays.md`），每份六项字段齐备；基线 `3.10` 已改为索引式（区域索引表 + 骨架组合图），元素清单不再重复；`project_rules.md` 区域节新增「〇、区域事实来源」指向契约，`R-REGION-1` 改为三处同步（契约 / 基线 / 规则），新增 `R-REGION-6` 纯搬移例外；4 份契约内全部验收断言已实际执行并通过（`{{template}}` 引入各 1 次、各区域 `id` 逐一 1 次、跨区根节点 0 命中、`sandbox="allow-scripts"` 保留、`overlays` 位于 `#app-shell` 之前） |

## 变更记录

| 日期 | 变更点 | 依据 | 原因 |
|---|---|---|---|
| 2026-12-12 | 新建本需求，提出 `index.html` 按左中右拆分与需求文档按区域拆分 | 用户 2026-12-12 指令「能将index.html拆分成不同的文件吗，按左中右的方式来拆，需求文档也按这个来拆。我觉得agent会理解有误，是因为一个页面的功能太多了，那我就拆细，这个就不会错」 | 单页 431 行 + 单份基线承载全部区域，agent 改左侧栏需通读全页，易把相邻区域误判为同一改动范围，这是 `INC-20261211-01` 的直接诱因 |
| 2026-12-12 | 用户确认拆分粒度：中间列再拆为 `view-chat` / `view-works` / `view-article`，共 7 个片段 | 用户 2026-12-12 指令「可以，拆分吧」 | 按 7 片段执行，避免中间列单文件继续增长 |
| 2026-12-12 | 执行完成：`index.html` 缩为 42 行骨架，7 个片段落地，`embed.go` 改为 `template.ParseFS` 组合并支持 `-dev` 热加载；新建 `requirements/regions/` 4 份契约，基线 `3.10` 改为索引式，规则节新增 `R-REGION-6` | `RQ-20261212-10` / `RQ-20261212-11` / `RQ-20261212-12` | 按需求落地 |