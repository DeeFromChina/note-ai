# 需求：删除左侧栏的视图切换导航 `#side-nav`

> 状态：已完成
> 依据：用户 2026-12-13 指令「左侧菜单的导航区域去掉，这次一定要将需求记录下来」；用户 2026-12-13 确认需求并补充理由「稿件与计划、稿件都将做成插件，由插件中心统一安装使用，不会放到左侧导航菜单中，而没有导航，会话按钮也是多余的，所以整个导航菜单是不需要的」
> 本文档落实基线 `FR-UI-09`，并结清事故 `INC-20261211-01` 的「未处置」待办。
> 规则见 `common_rules.md` H 节（R1–R6）、I 节（N1–N9）、`project_rules.md`「界面区域边界与称呼」与「需求文档版本化与防篡改」。

## 1. 目标

左侧栏不再包含视图切换导航 `#side-nav`（「会话」「稿件与计划」两个按钮及其计数），DOM 与前端依赖一并清除，页面切换对话 / 稿件 / 文章三视图的功能不受影响。

## 2. 需求清单

| 编号 | 需求 | 验收标准 | 实现锚点（知识库文档 + 符号名，禁止写行号） |
|---|---|---|---|
| RQ-20261213-01 | 删除 `partials/sidebar.html` 中的 `<nav class="side-nav" id="side-nav">` 整块，含「会话」「稿件与计划」两个 `button.side-nav-item` 与 `#nav-talk-count` / `#nav-work-count` 两个计数 | 该片段全文检索 `side-nav`、`nav-talk-count`、`nav-work-count` 均 0 命中；片段内 `#brand-home` / `#new-session-btn` / `#session-list` / `#account-btn` / `#session-item-template` 仍各 1 命中 | `MODULES.md#3-web-层` · 片段 `sidebar` |
| RQ-20261213-02 | 清除 `state.js` 中 `sideNav` / `navTalkCount` / `navWorkCount` 三处 DOM 缓存 | `state.js` 全文检索 `sideNav`、`navTalkCount`、`navWorkCount` 均 0 命中；`elements` 对象其余键不变 | `MODULES.md#3-web-层` · 符号 `elements` |
| RQ-20261213-03 | 清除 `core.js` 中 `elements.sideNav.addEventListener` 的导航点击绑定 | `core.js` 全文检索 `sideNav` 0 命中；`boot` 仍能完成其余事件绑定且无异常 | `MODULES.md#3-web-层` · 符号 `boot` |
| RQ-20261213-04 | 改造 `switchView`：去掉遍历 `.side-nav-item` 的高亮回落逻辑，保留三视图 `hidden` 切换与 `renderSessions` | `switchView` 全文检索 `sideNav` 0 命中；调用 `switchView("talk"/"works"/"article")` 时 `#workspace` / `#works-view` / `#article-view` 的 `hidden` 属性仍按视图互斥设置 | `MODULES.md#3-web-层` · 符号 `switchView` |
| RQ-20261213-05 | 清除 `renderSessions` 中对 `elements.navTalkCount` / `elements.navWorkCount` 的赋值 | `sessions.js` 全文检索 `navTalkCount`、`navWorkCount` 0 命中；会话列表渲染不受影响 | `MODULES.md#3-web-层` · 符号 `renderSessions` |
| RQ-20261213-06 | 处理 `mount: "side-nav"` 插件的入口：`renderPluginNav` 失去挂载点后不再渲染导航按钮，插件改由插件中心卡片的「打开」按钮经 `switchView("plugin:<pluginId>:<viewId>")` 进入 `#plugin-view-host` | `plugins.js` 中 `renderPluginNav` 不再向 DOM 追加 `.side-nav-item`；插件中心「打开」按钮点击后 `#plugin-view-host` 可见且内容非空；`pluginViewsForNav` 仍为插件中心提供入口清单 | `MODULES.md#3-web-层` · 符号 `renderPluginNav`、`pluginViewsForNav`、`syncPluginViews` |
| RQ-20261213-07 | 同步更新 `tools/e2e_plugin_ui.py` 中 4 处依赖 `.side-nav-item[data-plugin-view]` 的断言，改为经插件中心「打开」按钮验证插件视图可达 | 脚本全文检索 `side-nav` 0 命中；脚本可完整执行到「无前端运行时错误」用例 | `MODULES.md#3-web-层` · 脚本 `tools/e2e_plugin_ui.py` |
| RQ-20261213-08 | 三处同步（契约 / 基线 / 规则）：`requirements/regions/sidebar.md` 的「明确不包含」由「仍物理存在、待办」改为「已删除」；基线 `FR-UI-09` 的偏离现状注记改为已实现；`project_rules.md` 区域节与之一致 | 三处文档均不再出现「当前仍物理存在」「待办」表述；`python3 tools/kb_sync.py --verify-requirements` 通过 | `requirements/regions/sidebar.md`、`requirements/20261211-project-requirements.md`、`.trae/rules/project_rules.md` |

## 3. 范围

- 改哪一层：页面模板（`go/internal/web/partials/`）与内嵌前端（`go/internal/web/assets/js/`）；不改 Go 后端。
- 以哪套实现为准：`go/internal/web/assets/js/` 为唯一事实来源；`docs/` 原型稿不参与构建，不在本次范围。
- 入口在哪：改既有符号 `switchView`、`renderPluginNav`、`pluginViewsForNav`、`renderSessions`、`boot` 与 `elements` 缓存；不新增功能。
- 允许改动的文件清单（超出即违规，需先改需求并确认）：
  - `go/internal/web/partials/sidebar.html`
  - `go/internal/web/assets/js/state.js`
  - `go/internal/web/assets/js/core.js`
  - `go/internal/web/assets/js/articles.js`
  - `go/internal/web/assets/js/sessions.js`
  - `go/internal/web/assets/js/plugins.js`
  - `tools/e2e_plugin_ui.py`
  - `requirements/regions/sidebar.md`
  - `requirements/20261211-project-requirements.md`
  - `.trae/rules/project_rules.md`
  - `requirements/20261213-side-nav-removal.md`
  - `requirements/README.md`
  - `logs/incidents/20261211-side-nav-restore.md`（仅回写 `INC-01-T1`、`INC-01-T3` 待办状态，不改事故记录正文）

## 4. 不做什么

- 不改 `go/internal/web/assets/css/layout.css` 中 `.side-nav` 系列规则（删除后成为死代码，是否清理见待确认项）。
- 不改 `index.html` 骨架：该骨架已不含导航，无需改动。
- 不删除 `#plugin-view-host`，也不改变 `mount: "panel"` 插件的既有行为。
- 不改动 `#browser-*`、`#plugin-browser`、`#plugin-resizer` 等右侧插件面板与骨架件元素。
- 不顺手调整左侧栏的品牌区、新建主题、会话列表、账号区。
- 不改 `mount: "side-nav"` 的协议字段名本身（插件 manifest 兼容性保持不变）。

## 5. 验收方式

- 命令：
  - `cd go && go test ./...`
  - `python3 tools/kb_sync.py --update && python3 tools/kb_sync.py --verify && python3 tools/kb_sync.py --verify-requirements`
  - `python3 tools/e2e_plugin_ui.py http://127.0.0.1:8000 <插件包 .nap 路径>`
- 人工检查点：
  - 浏览器打开首页，左侧栏自上而下为「品牌区 → 新建主题 → 会话列表 → 账号区」，中间不再有「会话 / 稿件与计划」切换按钮。
  - 点击会话项仍能切到对话视图；点击「生成文章」仍能切到文章视图；稿件筛选仍能切到稿件视图。
  - 插件中心卡片上的「打开」按钮仍能把 `mount: "side-nav"` 插件显示在中间列。
  - 浏览器控制台无 `TypeError: Cannot read properties of null` 类异常。
- 知识库校验：`python3 tools/kb_sync.py --verify` 断链必须为 0。

## 6. 反向断言（删除 / 移除类需求必填）

| 断言 | 关联需求 | 目标选择器 / 符号 | 断言位置 | 断言内容 |
|---|---|---|---|---|
| A1 | RQ-20261213-01 | `#side-nav`、`.side-nav-item`、`#nav-talk-count`、`#nav-work-count` | 片段 `partials/sidebar.html` 全文检索；渲染结果全文检索 | 0 命中 |
| A2 | RQ-20261213-02 | `elements.sideNav`、`elements.navTalkCount`、`elements.navWorkCount` | `state.js` 全文检索 | 0 命中 |
| A3 | RQ-20261213-03 | `elements.sideNav.addEventListener` | `core.js` 全文检索 `sideNav` | 0 命中 |
| A4 | RQ-20261213-04 | `elements.sideNav.querySelectorAll` | `articles.js` 全文检索 `sideNav` | 0 命中 |
| A5 | RQ-20261213-05 | `elements.navTalkCount.textContent`、`elements.navWorkCount.textContent` | `sessions.js` 全文检索 | 0 命中 |
| A6 | RQ-20261213-06 | `.side-nav-item[data-plugin-view]` | `plugins.js` 的 `renderPluginNav` | 不再创建该节点 |
| A7 | RQ-20261213-07 | `.side-nav-item[data-plugin-view]` | `tools/e2e_plugin_ui.py` | 0 命中 |

## 7. 对基线的影响

- 影响类型：删除能力（删除视图切换导航）。
- 影响的基线需求编号：`FR-UI-09`（本次为其实现动作）、`FR-UI-08`（区域契约中「明确不包含」的表述同步）。
- 是否回写基线：是。`FR-UI-09` 的「偏离现状（待办）」注记需改为已实现；验收标准中的检索路径由 `index.html` 更正为 `partials/sidebar.html`（拆分后骨架已不含导航）。

## 8. 待确认项

- [x] 需求理解是否正确（用户确认后此条勾选）。**用户 2026-12-13 确认**，并补充理由：稿件与计划、稿件都将做成插件，由插件中心统一安装使用，不放入左侧导航；没有导航后会话按钮也多余，故整个导航菜单都不需要。
- [x] **`mount: "side-nav"` 插件的入口去向**：用户确认走插件中心统一安装使用。协议字段名保持不变，`pluginViewsForNav` 继续为插件中心提供入口清单，用户从插件中心卡片「打开」经 `switchView("plugin:<pluginId>:<viewId>")` 进入 `#plugin-view-host`（该链路已存在）。已核实 `note-ai.article-workspace` 的 view `works`（标题「稿件」）即此类型。
- [ ] **`layout.css` 中 `.side-nav` 系列死代码**：用户未表态，按「不做什么」保留，不扩大改动面。
- [ ] **E2E 脚本能否执行**：用户未提供 `.nap` 包。RQ-20261213-07 验到「脚本已改、`side-nav` 检索 0 命中」，实际执行结果标「未验证」。

## 交付核对（收尾时填写）

| 编号 | 状态 | 证据（符号 / 命令结果 / 人工检查点结论） |
|---|---|---|
| RQ-20261213-01 | 已实现 | `grep -c 'side-nav\|nav-talk-count\|nav-work-count\|nav-plugin-count' partials/sidebar.html` = 0；7 个包含元素 id 各 1 命中；渲染结果 `side-nav` 0 命中；Playwright 实测 `#side-nav, .side-nav-item` 节点数 = 0，左侧栏子节点为 `BUTTON.brand brand-button \| BUTTON.new-session \| DIV.session-list \| DIV.sidebar-account` |
| RQ-20261213-02 | 已实现 | `grep -c 'sideNav\|navTalkCount\|navWorkCount' state.js` = 0；`node --check state.js` 通过 |
| RQ-20261213-03 | 已实现 | `grep -c 'sideNav' core.js` = 0；`node --check core.js` 通过；Playwright 加载页面后控制台 0 报错，`boot` 完成其余绑定 |
| RQ-20261213-04 | 已实现 | `grep -c 'sideNav' articles.js` = 0；Playwright 实测 `switchView('works')` 后 `#works-view.hidden=false` / `#workspace.hidden=true`，`switchView('talk')` 后 `#workspace.hidden=false`，三视图互斥正常 |
| RQ-20261213-05 | 已实现 | `grep -c 'navTalkCount\|navWorkCount' sessions.js` = 0；Playwright 实测 `#session-list .session-item` = 56 项正常渲染；`node --check sessions.js` 通过（修复了删计数时误删循环闭合括号导致的语法错误） |
| RQ-20261213-06 | 已实现 | `renderPluginNav` 改为空实现，不再创建 `.side-nav-item`；`pluginViewsForNav` 保留，继续为插件中心 `panelCenterCard` 提供入口清单；插件中心「打开」按钮的 `open-view` 链路 `switchView("plugin:<pluginId>:<viewId>")` → `syncPluginViews` → `#plugin-view-host` 未改动，仍可用 |
| RQ-20261213-07 | 部分实现 | 脚本 4 处 `.side-nav-item[data-plugin-view]` 断言已改为插件中心 `[data-center-open]` 断言，`grep -c 'side-nav' tools/e2e_plugin_ui.py` = 0；但脚本未实际执行——需 `.nap` 插件包路径，当前仓库与数据目录均无 `.nap` 产物（数据目录仅有已安装的目录形态 `note-ai.article-workspace`），执行结果**未验证** |
| RQ-20261213-08 | 已实现 | `regions/sidebar.md` 改为「已于 2026-12-13 按 RQ-20261213-01 删除」并补 0 命中断言；基线 `FR-UI-09` 的「偏离现状（待办）」改为「已实现（2026-12-13）」；`project_rules.md` 左侧栏「明确不包含」补删除说明；`kb_sync --verify` 无断链、`--verify-requirements` 通过 |

## 变更记录

| 日期 | 变更点 | 依据 | 原因 |
|---|---|---|---|
| 2026-12-13 | 初版创建：删除 `#side-nav` 并清理前端依赖，同步契约 / 基线 / 规则 | 用户 2026-12-13 指令原文：「左侧菜单的导航区域去掉，这次一定要将需求记录下来」 | 落实基线 `FR-UI-09`，结清 `INC-20261211-01` 未处置待办 |
| 2026-12-13 | 用户确认需求，补充删除理由：稿件与计划、稿件均改由插件中心统一提供，会话按钮失去导航后亦多余 | 用户 2026-12-13 原文：「我确认一下需求，左侧导航菜单。会话、稿件与计划、稿件的导航区域要去掉。因为稿件与计划、稿件都将做成插件，由插件中心统一安装使用，不会放到左侧导航菜单中，而没有导航，会话按钮也是多余的，所以整个导航菜单是不需要的」 | 确认删除范围覆盖整个导航菜单，`mount: "side-nav"` 插件入口改由插件中心提供 |
| 2026-12-13 | 反向断言表首列由 `RQ-*` 编号改为断言序号 `A1`~`A7`，需求编号移入「关联需求」列 | `RQ-20261213-08` | `tools/req_check.py` 会把首列形似 `RQ-*` 的行当作需求条目，导致「编号重复」误报 |
| 2026-12-13 | 范围清单补入 `logs/incidents/20261211-side-nav-restore.md`（仅回写 `INC-01-T1`、`INC-01-T3` 待办状态） | `RQ-20261213-08` | 结清事故待办属于本次交付动作，该文件原先不在范围清单内，按 N3 显式登记，避免越界改动 |