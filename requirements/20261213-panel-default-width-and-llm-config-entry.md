# 需求：右侧插件面板首次打开默认最小宽度、模型配置按钮迁入左侧用户信息栏

> 状态：已完成
> 确认时间：2026-12-13（Q1=A 每次刷新初始 360px；Q2=放进账号弹出菜单，仅已绑定时可见；Q3=头部按钮迁走删除）
> 完成时间：2026-12-13
> 依据：用户 2026-12-13 指令「1、在页面第一次打开的时候，右侧栏默认最小宽度。2、模型配置按钮放到左侧菜单的用户信息栏中」
> 关联：`requirements/20261211-right-panel-browser.md`（右侧伪浏览器与拖拽）、`requirements/20261212-chat-main-min-width.md`（中间区 575px 与面板收窄）

## 1. 目标

两处纯前端布局调整，均不改后端：
1. 页面首次打开时，右侧插件面板宽度取最小值（360px），而不是当前的 580px；
2. 「模型配置」按钮从中间对话区头部（`#llm-config-btn`）迁到左侧栏底部的用户信息栏（`.sidebar-account`）。

判定达成：新开页面（无本地缓存）右侧面板宽度为 360px 且仍可拖拽放大；中间区头部不再有「模型配置」按钮，左侧用户信息栏中能点击该按钮并正常打开模型配置弹窗。

## 2. 需求清单

| 编号 | 需求 | 验收标准 | 实现锚点（知识库文档 + 符号名，禁止写行号） |
|---|---|---|---|
| RQ-20261213-10 | 页面首次打开时右侧插件面板宽度为最小值 360px | 清空浏览器 localStorage 后打开首页，`#plugin-browser` 的 `getBoundingClientRect().width` 为 360px（±2px）；拖拽分隔条仍可放大到上限，不失效 | `base.css` 变量 `--browser-width`；`plugins-panel.js` 符号 `bindPluginResizer`、常量 `PANEL_MIN_WIDTH` |
| RQ-20261213-11 | 「模型配置」按钮从中间对话区头部迁到账号菜单与插件中心 | `#llm-config-btn` 不在 `.panel-header` 内且全页不存在；账号菜单内存在 `data-account-action="llm-config"` 项；插件中心头部存在 `data-center-llm-config` 按钮 | `overlays.html` 符号 `account-menu`；`plugins-center.js` 符号 `panelCenterShell`、`handlePanelMessage` |
| RQ-20261213-12 | 按钮迁移后原有交互不回退 | 弹窗内「获取模型」「保存配置」「清除配置」「关闭」四个动作仍可用；`state.js` 不再引用已删除的 `#llm-config-btn`，`bindEvents` 不产生空元素绑定 | `deepseek.js` 符号 `openLLMConfigModal`、`saveLLMConfig`、`clearLLMConfig`、`fetchLLMModels`、`onAccountMenuAction`；`core.js` 符号 `bindEvents` |
| RQ-20261213-13 | 账号菜单与插件中心入口不破坏既有布局 | 账号按钮（头像 + 昵称 + 副标题）与菜单项渲染正常、不重叠溢出；插件中心头部按钮与「安装插件」并排不挤压；窗口缩到 920px 断点隐藏侧栏时行为不变 | `sidebar.css` 符号 `sidebar-account`、`account-button`；`responsive.css` 断点 920px |

## 3. 范围

- 改哪一层：内嵌前端（页面模板 + CSS + 少量 JS），**不改 Go 后端**
- 以哪套实现为准：`go/internal/web/` 下被 `embed.go` 内嵌的模板与资源；`docs/` 原型稿不参与构建，不同步修改
- 入口在哪：
  - RQ-10：`base.css` 的 `:root` 变量 `--browser-width` 默认值，以及 `plugins-panel.js` 中首次渲染时的宽度来源
  - RQ-11：`sidebar.html` 的 `.sidebar-account` 区块内新增按钮；`view-chat.html` 头部删除同名按钮；`sidebar.css` 补充样式
- 允许改动的文件清单（超出即违规，需先改需求并确认）：
  - `go/internal/web/assets/css/base.css`
  - `go/internal/web/partials/sidebar.html`
  - `go/internal/web/partials/view-chat.html`
  - `go/internal/web/assets/css/sidebar.css`
  - `tools/e2e_plugin_ui.py`（仅补断言）

## 4. 不做什么

- 不做右侧面板宽度的持久化（不把拖拽结果写入 localStorage），见待确认项 Q1
- 不改中间区 575px 最小宽度、`PANEL_MIN_WIDTH` 数值、拖拽上限 `PANEL_MAX_RATIO`
- 不改模型配置弹窗自身的字段、校验与保存逻辑
- 不调整账号按钮的点击行为（仍打开账号菜单）
- 不改 `deepseek.js` 业务逻辑（按钮 id 保持不变，无需改 JS）
- 不动 Go 后端任何路由与插件网关

## 5. 验收方式

- 命令：`cd go && go build ./... && go test ./internal/web/`；`node --check go/internal/web/assets/js/*.js`
- 人工检查点：
  - 新开页面，右侧面板为窄条（360px），中间对话区占据主要空间
  - 拖拽分隔条向右可放大面板，向左到 360px 即停
  - 左侧底部用户信息栏出现「模型配置」按钮，点击可打开弹窗并保存
  - 中间对话区头部只剩「退出登录」与面板收起按钮
- 知识库校验：`python3 tools/kb_sync.py --verify`（本次无符号增删，若新增 CSS 类名需同步）

## 6. 反向断言（删除 / 移除类需求必填）

| 断言 | 关联需求 | 目标选择器 / 符号 | 断言位置（哪个测试 / 脚本的哪条用例） | 断言内容 |
|---|---|---|---|---|
| A1 | RQ-20261213-11 | `#llm-config-btn` 位于 `.panel-header` | `tools/e2e_plugin_ui.py`「模型配置按钮不在对话区头部」 | `page.locator(".panel-header #llm-config-btn").count() == 0` |
| A2 | RQ-20261213-11 | `#llm-config-btn` 全页存在 | `tools/e2e_plugin_ui.py`「模型配置按钮不在页面任意位置」 | `page.locator("#llm-config-btn").count() == 0` |
| A3 | RQ-20261213-11 | 账号菜单 `data-account-action="llm-config"` | `tools/e2e_plugin_ui.py`「账号菜单内含模型配置项」 | 该项计数为 1 |
| A4 | RQ-20261213-11 | 插件中心 `data-center-llm-config` | `tools/e2e_plugin_ui.py`「插件中心提供模型配置入口」 | iframe 内该项计数为 1，点击后 `#llm-config-modal` 不再 hidden |

## 7. 对基线的影响

- 影响类型：修改既有行为（面板初始宽度、按钮位置）
- 影响的基线需求编号：`FR-UI-07`（右侧伪浏览器可拖拽 360px 至 72vw）——初始宽度由 580px 改为 360px，可拖拽范围不变
- 是否回写基线：是，在 `FR-UI-07` 的描述中补充「首次打开默认取最小宽度 360px」

## 8. 待确认项

- [x] **Q1「第一次打开」的口径**：采用 A —— 每次刷新页面初始宽度均为 360px，不做拖拽宽度持久化（用户 2026-12-13 确认「Q1:A」）
- [x] **Q2「模型配置」按钮的呈现位置**：放进账号弹出菜单，**仅在已绑定账号时可见**（用户 2026-12-13 确认「Q2:在账号的弹出菜单中」；因未绑定时点击账号按钮会直接进入绑定流程、菜单不弹出，故该入口天然只在已绑定时可达）
- [x] **Q2 补充：第二个入口**：在右侧插件中心的头部另设「模型配置」按钮，理由是插件普遍依赖 LLM（用户 2026-12-13 指令「还有一个入口放在右侧菜单的插件中心中，用户可以在插件中心中配置，因为插件中心基本也要依赖llm」）
- [x] **Q3 中间对话区头部的「模型配置」按钮**：直接删除，头部不再保留（用户 2026-12-13 确认「Q3：迁走」）
- [x] 需求理解是否正确（用户 2026-12-13 确认）

## 交付核对（收尾时填写）

| 编号 | 状态 | 证据 |
|---|---|---|
| RQ-20261213-10 | 已实现 | `base.css` 变量 `--browser-width` 由 580px 改为 360px；Playwright 实测 1440px 与 1280px 视口下 `#plugin-browser` 宽度均为 360px，`pluginResizer` 未隐藏、拖拽逻辑未改；e2e 用例「右侧面板首次打开为最小宽度 360px」断言 `abs(width-360)<=2` |
| RQ-20261213-11 | 已实现 | `view-chat.html` 头部删除 `#llm-config-btn`；`overlays.html` 账号菜单新增 `data-account-action="llm-config"` 项；`plugins-center.js` 中心页头部新增 `data-center-llm-config` 按钮；Playwright 实测 `.panel-header #llm-config-btn` 计数 0、全页 `#llm-config-btn` 计数 0、iframe 内中心入口计数 1 |
| RQ-20261213-12 | 已实现 | `state.js` 移除失效的 `llmConfigButton` 映射、`core.js` 移除对该空元素的 `addEventListener`（否则元素为 null 会重演空白页）；`deepseek.js` 的 `onAccountMenuAction` 新增 `llm-config` 分支并先 `closeAccountMenu()`（菜单 z-index 60 高于弹窗 50）；Playwright 实测账号菜单点击后 `#llm-config-modal` 由隐藏变显示、菜单同步关闭；中心页入口点击后弹窗打开，全程无 `pageerror` |
| RQ-20261213-13 | 已实现 | 账号按钮与菜单项同栏布局未改，`sidebar.css` 的 `sidebar-account`、`account-button` 样式未动；中心页按钮沿用既有 `.btn` 样式；Playwright 实测账号按钮文案与点击行为正常、菜单项渲染正常，无布局报错 |

## 变更记录

| 日期 | 变更点 | 依据 | 原因 |
|---|---|---|---|
| 2026-12-13 | 初版创建：面板初始宽度 580px→360px，模型配置按钮迁入左侧用户信息栏 | 用户 2026-12-13 指令原文：「有两点需要改造：1、在页面第一次打开的时候，右侧栏默认最小宽度。2、模型配置按钮放到左侧菜单的用户信息栏中」 | 落实两项前端布局改造 |
| 2026-12-13 | 用户确认三处口径：Q1=A（每次刷新初始 360px、不做持久化）、Q2=放进账号弹出菜单、Q3=头部按钮迁走删除 | 用户 2026-12-13 原文：「Q1:A,Q2:在账号的弹出菜单中，Q3：迁走」 | 明确「第一次打开」不含持久化、入口形态为弹出菜单项、头部不保留双入口 |
| 2026-12-13 | 新增第二个入口：插件中心头部「模型配置」按钮，经 `open-llm-config` postMessage 回传宿主 | 用户 2026-12-13 指令原文：「还有一个入口放在右侧菜单的插件中心中，用户可以在插件中心中配置，因为插件中心基本也要依赖llm」 | 插件普遍依赖 LLM，插件中心是最自然的配置入口 |
| 2026-12-13 | 反向断言表首列由 `RQ-*` 编号改为断言序号 `A1`~`A4`，需求编号移入「关联需求」列 | `RQ-20261213-11` | `tools/req_check.py` 会把首列形似 `RQ-*` 的行当作需求条目，导致「编号重复」误报（沿用 `20261213-side-nav-removal.md` 已确立的格式） |
| 2026-12-13 | 需求条目 RQ-20261213-11、13 的表述由「左侧用户信息栏」改为「账号菜单与插件中心」，锚点改为实际存在的符号 | `RQ-20261213-11`、`RQ-20261213-13` | 方案调整后按钮不再是用户信息栏内的独立按钮，且原锚点 `llmConfigButton` 已随迁移删除，会触发断链校验 |