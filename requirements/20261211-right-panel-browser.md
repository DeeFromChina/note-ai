# 需求：右侧栏改为伪浏览器，插件中心固定为首个标签页

> 状态：已完成
> 建立日期：2026-12-11
> 规则依据：`common_rules.md` H 节（R1–R6）与 I 节（N1–N9）、`project_rules.md`「需求文档」「需求落地与偏移防控」

## 1. 目标

右侧栏整体替换为 `docs/prototype-plugin-browser.html` 的伪浏览器外壳：登录后常驻显示，插件中心作为**固定且不可关闭的第一个标签页**，其余标签页承载插件的 `mount: "panel"` 视图；归纳文档不再由宿主渲染（后续以插件形式接入）。

## 2. 需求清单

| 编号 | 需求 | 验收标准 | 实现锚点（知识库文档 + 符号名，禁止写行号） |
|---|---|---|---|
| RQ-20261211-01 | 右侧栏整栏改为伪浏览器外壳并常驻显示，不再以「是否安装了 `mount: panel` 插件」作为显示前提 | 未安装任何 `mount: panel` 插件时，右侧仍显示标签条 + 地址栏 + 视口；左侧会话列表与对话区布局不受影响 | `MODULES.md#3-web-层` · 符号 `syncPluginPanel` |
| RQ-20261211-02 | 插件中心作为固定首个标签页：始终排在第一、无关闭按钮、带固定标记，且关闭动作对其无效 | 打开并关闭任意其他标签页后，插件中心仍在第一位且不出现关闭按钮；点击其关闭区域不会移除该页 | `MODULES.md#3-web-层` · 符号 `openPanelTab`、`closePanelTab`、`renderPanelTabs` |
| RQ-20261211-03 | 插件中心标签页在隔离 iframe 内渲染：已安装插件列表 + 「打开」按钮 + 安装入口；卡片操作经 `postMessage` 回传宿主执行 | 点击插件中心页可见插件列表；点「打开」切换到对应插件的 panel 视图；点「安装插件」弹出宿主既有安装弹窗 | `MODULES.md#3-web-层` · 符号 `renderPanelFrame`、`pluginViewsForPanel` |
| RQ-20261211-04 | 移除宿主内的归纳文档面板与其折叠逻辑，归纳文档改为后续以插件形式接入 | 页面中不再存在归纳文档面板元素；相关折叠按钮与其事件绑定被移除；控制台无 JS 报错 | `MODULES.md#3-web-层` · 符号 `boot`、`elements` |
| RQ-20261211-05 | 伪浏览器保留原型的交互与尺寸：分隔条拖拽 360px–72vw、收起态为 48px 圆点导航、刷新按钮、`plugin://<插件id>/<视图id>` 地址栏 | 拖拽可改变宽度；收起后点圆点可恢复；刷新重载当前视图；地址栏随当前页变化 | `MODULES.md#3-web-层` · 符号 `bindPluginResizer`、`setPanelCollapsed` |

## 3. 范围

- 改哪一层：内嵌前端（`go/internal/web/index.html` 页面模板 + `go/internal/web/assets/js` + `go/internal/web/assets/css`），不改 Go 后端
- 以哪套实现为准：右侧栏的样式、布局与交互以 `docs/prototype-plugin-browser.html` 为**唯一事实来源**；插件的安装、授权、启停、卸载业务逻辑仍以现有 `go/internal/web/assets/js/plugins-market.js` 与 Go API 为准
- 入口在哪：改已有符号 `syncPluginPanel` / `renderPanelTabs` / `renderPanelFrame` / `setPanelCollapsed` 的行为，由 `boot()` 调用链触发
- 允许改动的文件清单（超出即违规，需先改需求并确认）：
  - `go/internal/web/index.html`
  - `go/internal/web/assets/js/plugins-panel.js`
  - `go/internal/web/assets/js/plugins-center.js`（本次新增：插件中心从 `plugins-panel.js` 拆出，满足单文件 ≤800 行）
  - `go/internal/web/assets/js/plugins-market.js`
  - `go/internal/web/assets/js/state.js`
  - `go/internal/web/assets/js/core.js`
  - `go/internal/web/assets/js/chat.js`
  - `go/internal/web/assets/js/sessions.js`
  - `go/internal/web/assets/css/sidebar.css`
  - `go/internal/web/assets/css/layout.css`
  - `go/internal/web/assets/css/responsive.css`
  - `tools/e2e_plugin_ui.py`（入口随插件中心迁移，脚本需同步）
  - `tools/kb_sync.py`（新增文件需登记进符号扫描白名单）
  - `knowledge/MODULES.md`
  - `knowledge/FLOWS.md`
  - `knowledge/INDEX.md`
  - `requirements/20261211-right-panel-browser.md`
  - `requirements/README.md`

## 4. 不做什么

- 不新增或修改任何 Go 后端 API 与数据结构
- 不实现「归纳文档插件」本体，仅移除宿主内渲染
- 不改插件安装三种来源（中心 / 地址 / 文件）的业务逻辑与校验规则
- 不改左侧会话列表、对话区与稿件工作台

## 5. 验收方式

- 命令：`cd go && go test ./...`
- 命令：`python3 tools/kb_sync.py --verify`（涉及符号增删改，必须为 0 断链）
- 人工检查点：登录后右侧为伪浏览器外壳；插件中心始终在第一个标签页且无法关闭；安装一个含 `mount: "panel"` 视图的插件后出现新页签且可切换与关闭；拖拽可改宽；收起后点圆点可恢复
- E2E：`python3 tools/e2e_plugin_ui.py <宿主地址> <插件包>`（入口选择器若随本次改动变化，需同步调整脚本后跑通）

## 6. 对基线的影响

- 影响类型：修改既有行为 + 删除能力
- 影响的基线需求编号：
  - `FR-UI-01`（主界面为左会话列表 + 右主题文档双栏）→ 修改：右栏由主题文档改为伪浏览器
  - `FR-UI-03`（主题面板以大纲树呈现）→ 删除：宿主内大纲树移除，归纳改为插件形式
  - `FR-UI-07`（右侧伪浏览器外壳）→ 修改：由「仅有 panel 插件时显示」改为「常驻」，并新增固定插件中心页
  - `FR-PLUGIN-10`（三种挂载点承载方式）→ 修改：`panel` 承载不变，新增内置插件中心页
- 是否回写基线：是（上述四条均需更新描述与验收标准）

## 7. 待确认项

- [x] Q1 插件中心页的内容承载方式：**按原型在隔离 iframe 内渲染**（卡片操作经 `postMessage` 回传宿主执行）。理由：原型为唯一事实来源，且 iframe 隔离可让中心页与宿主样式解耦。
- [x] Q2 归纳文档移除后：**连 `topic_document` 的宿主渲染一起去掉**，但后端接口与 `state` 字段保留不动（归纳后续以插件形式接入，插件经 `NoteAI.host.api.fetch` 自取数据）。理由：避免留下无法验证的死代码，同时不破坏后端契约。
- [x] Q3 窄屏（≤1080px）：**按原型保持显示并收窄**，移除现有窄屏隐藏规则。
- [x] 需求理解正确（用户 2026-12-11 回复「按你的来」确认）

## 交付核对（收尾时填写）

逐条给出状态与证据；无证据只能标「未验证」，不得标「已实现」。

| 编号 | 状态 | 证据（符号 / 命令结果 / 人工检查点结论） |
|---|---|---|
| RQ-20261211-01 | 已实现 | `syncPluginPanel` 不再以 panel 视图存在为前提；`python3 tools/e2e_plugin_ui.py` 首项「右侧伪浏览器常驻显示」PASS，未装插件时宽度 580px、标签条 + 地址栏 + 视口均可见 |
| RQ-20261211-02 | 已实现 | `openPanelTab` / `closePanelTab` / `renderPanelTabs` 的 pinned 逻辑；E2E「插件中心固定为第一个页签」「固定页签没有关闭按钮」「插件中心页签始终保留」均 PASS |
| RQ-20261211-03 | 已实现 | `renderPanelFrame` 生成插件中心 iframe 内容，`handlePanelMessage` 转发 `open-view` / `open-install` 等操作；E2E「插件中心出现插件卡片」「详情弹窗展示三个区块」「启动按钮生效」「停用后卡片状态更新」「卸载后插件中心回到空状态」均 PASS |
| RQ-20261211-04 | 已实现 | `boot` / `elements` 中主题面板元素与折叠逻辑已移除；E2E「无前端运行时错误」PASS，`cd go && go test ./...` 全绿 |
| RQ-20261211-05 | 已实现 | `bindPluginResizer` / `setPanelCollapsed`；人工检查点：初始 580px、拖拽可改宽、收起 48px、点 rail 圆点恢复 580px、地址栏随当前页显示 `plugin://<插件id>/<视图id>` |

## 变更记录

| 日期 | 变更点 | 原因 |
|---|---|---|
| 2026-12-11 | 新建 | 右侧栏按原型改为伪浏览器，插件中心固定为第一个标签页 |
| 2026-12-11 | 变更：恢复侧边栏 `#side-nav`（会话 / 稿件与计划切换）及其计数与点击绑定 | 初版误删超出「不改左侧会话列表」范围，且会切断 `side-nav` 挂载点插件的唯一入口 |
| 2026-12-11 | 变更：`tools/e2e_plugin_ui.py` 增加幂等前置（清理遗留演示插件、时间戳用户名注册） | 脚本需可重复执行，避免历史数据与重复注册污染断言 |
| 2026-12-11 | 交付核对完成，5 条需求全部标「已实现」 | 见「交付核对」表证据 |
| 2026-12-12 | **撤回**上一行「2026-12-11 变更：恢复侧边栏 `#side-nav`」：该恢复无用户指令依据，且与用户同日明确指令相反；本行不删除原行，保留以供追溯 | 依据：用户 2026-12-11 指令原文「你的需求理解错了，并不是页面上不可见，而是该nav区域的代码删掉」；本需求文档范围栏亦写明「不改左侧会话列表」，`#side-nav` 属左侧栏内的视图切换导航，不在保护范围内 |
| 2026-12-13 | 补清理 `RQ-20261211-04` 的遗留死代码：`topic.css` 中随归纳文档面板下线而失效的 13 个类（`topic-header`、`topic-card`、`topic-overview`、`outline-tree`、`outline-node`、`outline-head`、`outline-status`、`outline-summary`、`compact-grid`、`depth-2`、`depth-3`、`modal-divider`、`modal-textarea`），以及 `plugins-market.js` 中从未被调用的 `pluginPriceLabel` | 依据：用户 2026-12-13 指令「检查页面上看不到、但代码里仍存在的隐藏入口/残留代码」；`topic.css` 剩余类经全仓检索已 0 死类，`pluginPriceLabel` 0 引用 |

> 撤回原因（与原记录「原因」列区分）：原记录把「会切断 `side-nav` 挂载点插件的唯一入口」当作恢复理由，属**推导性理由**，按 `project_rules.md#界面区域边界与称呼区域所有权登记` 第四节「变更记录必须有依据列」，推导性理由不得作为依据；挂载点迁移应在独立 RQ 中处理，不能作为反向覆盖用户指令的借口。`#side-nav` 的去留现由基线 `FR-UI-09` 约束：左侧栏**不含**该导航。