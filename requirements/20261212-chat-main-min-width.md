# 需求：中间对话区最小宽度 575px，`.chat-main` 右侧留白改为动态收缩

> 状态：已完成
> 建立日期：2026-12-12
> 确认时间：2026-12-12（用户确认 Q1 留白无最小宽度、Q2 优先保中间区、Q3 ≤920px 断点不变）
> 完成时间：2026-12-12
> 规则依据：`common_rules.md` H 节（R1–R6）与 I 节（N1–N9）、`project_rules.md`「需求文档（开工前必须确认）」「需求落地与偏移防控」「任务范围确认」

## 1. 目标

拖拽右侧伪浏览器分隔条或缩放窗口时，中间对话区不再被无限挤压（下限 575px），且 `.chat-main` 为问题导航 rail 预留的右侧留白随可用宽度收缩而变小，不再固定 48px。

## 2. 需求清单

| 编号 | 需求 | 验收标准 | 实现锚点（知识库文档 + 符号名，禁止写行号） |
|---|---|---|---|
| RQ-20261212-01 | 中间对话区（`.main-column`）设最小宽度 575px；拖拽分隔条与窗口缩放都不得把它压到 575px 以下，空间不足时由右侧面板收窄承担 | 窗口 1440px 下把分隔条拖到最左，用 `getBoundingClientRect()` 量 `.main-column` 宽度 ≥575px，`.browser` 停在剩余空间；窗口缩到 1000px 时 `.main-column` 仍 ≥575px，面板自动变窄 | `MODULES.md#3-web-层` · 符号 `bindPluginResizer` |
| RQ-20261212-02 | `.chat-main` 的 `padding-right` 由固定 48px 改为随可用宽度收缩的动态值：宽时保持 48px，被挤压时连续变小，**不设最小留白，可收缩到 0** | 中间区宽度 ≥875px 时 `.chat-main` 计算后 `padding-right` 为 48px；缩到 575px 时为 0，且随宽度连续变化而非跳变 | `MODULES.md#3-web-层` · 文件 `go/internal/web/assets/css/sidebar.css` |

## 3. 范围

- 改哪一层：内嵌前端 CSS（`go/internal/web/assets/css`）+ 右侧面板拖拽 JS（`go/internal/web/assets/js/plugins-panel.js`）；不改 Go 后端，不改 `index.html` 结构
- 以哪套实现为准：以实际参与构建的 `layout.css` / `sidebar.css` / `responsive.css` / `base.css` 为唯一事实来源；`docs/prototype-plugin-browser.html` 仅作视觉参考，不参与构建
- 入口在哪：改已有样式规则 `.main-column` / `.browser` / `.chat-main`，以及已有符号 `bindPluginResizer` 内的宽度钳制；不新增按钮、路由或页面
- 允许改动的文件清单（超出即违规，需先改需求并确认）：
  - `go/internal/web/assets/css/base.css`
  - `go/internal/web/assets/css/layout.css`
  - `go/internal/web/assets/css/sidebar.css`
  - `go/internal/web/assets/css/responsive.css`
  - `go/internal/web/assets/js/plugins-panel.js`
  - `requirements/20261212-chat-main-min-width.md`
  - `requirements/20261211-project-requirements.md`
  - `requirements/README.md`

## 4. 不做什么

- 不改右侧伪浏览器的其他交互（页签切换、收起 rail 圆点、iframe RPC、地址栏与刷新）
- 不改 ≤920px 断点下隐藏 `.chat-nav`、`padding-right` 归零的既有规则
- 不改对话流 780px 最大宽度、composer 间距、`--browser-width` 默认值
- 不新增 JS 文件、不新增后端 API、不改数据格式

## 5. 验收方式

- 命令：`cd go && go test ./...`
- 命令：`python3 tools/kb_sync.py --verify`（必须 0 断链）
- 命令：`python3 tools/kb_sync.py --verify-requirements`（需求编号 / 验收标准 / 锚点 / 索引必须通过）
- 人工检查点：1440px 窗口下把分隔条拖到最左，中间区停在 575px、面板不再继续吃宽；1000px 窗口下中间区仍 ≥575px、面板自动收窄；1200px 时 `.chat-main` 的 `padding-right` 为 48px，缩到 575px 时约 32px 且连续变化；≤920px 时导航隐藏、`padding-right` 为 0 的既有行为不变

## 6. 对基线的影响

- 影响类型：修改既有行为
- 影响的基线需求编号：
  - `FR-UI-06`（窄屏按断点自适应）→ 修改：补充「中间对话区最小宽度 575px」约束
  - `FR-UI-07`（右侧伪浏览器可拖拽 360px 至 72vw）→ 修改：拖拽上限新增「不得挤压中间区 575px 最小宽度」，窗口不足时面板可低于 360px
- 是否回写基线：是（上述两条需更新描述与验收标准）

## 7. 待确认项

- [x] Q1 `padding-right` 动态公式取 `clamp(0px, calc((100% - 575px) * 0.16), 48px)`：中间区 ≥875px 时封顶 48px，575px 时收缩到 0，**不设最小留白**（用户 2026-12-12 确认「留白不要有最小宽度，允许没有留白的情况」）
- [x] Q2 窗口宽度不足以同时容纳「侧边栏 + 中间区 575px + 面板 360px」时，**优先保中间区 575px 不变**，由右侧面板收窄承担，极端窄窗下面板可被压到 360px 以下（用户 2026-12-12 确认「优先保中间区，中间区是不变的」）
- [x] Q3 ≤920px 断点维持现状（隐藏问题导航、`padding-right` 归零），中间区仍保留 575px 最小宽度（用户 2026-12-12 确认「也是不变」）
- [x] 需求理解正确（用户 2026-12-12 回复确认 Q1–Q3）

## 交付核对（收尾时填写）

逐条给出状态与证据；无证据只能标「未验证」，不得标「已实现」。

| 编号 | 状态 | 证据（符号 / 命令结果 / 人工检查点结论） |
|---|---|---|
| RQ-20261212-01 | 已实现 | `base.css` 新增 `--chat-main-min-width: 575px`；`layout.css` 的 `.main-column` 改为 `min-width: min(var(--chat-main-min-width), 100%)`（窗口 ≥575px 时锁定 575px，窗口更窄时按窗口收缩，避免横向溢出）；`plugins-panel.js` 的 `bindPluginResizer` 内 `clampWidth` 以 `stackWidth - CHAT_MAIN_MIN_WIDTH - resizer.offsetWidth` 计算面板上限。playwright 实测：1440px 视口把 `--browser-width` 从 1200px 拖到 575px，`.main-column` 恒为 575px、`.browser` 停在剩余空间；视口 1300 / 1200 / 1080 / 1000 / 960 / 920 / 880 / 800 / 700px 下 `.main-column` 均为 575px，`documentElement.scrollWidth` 等于视口宽度（无横向滚动） |
| RQ-20261212-02 | 已实现 | `sidebar.css` 的 `.chat-main` 改为 `padding-right: clamp(0px, calc((100% - var(--chat-main-min-width)) * 0.16), 48px)`，下限 0px 无最小留白。playwright 实测连续变化：`.main-column` 1070px → `48px`；750px → `28px`；770px → `31.19px`；870px → `47.19px`；970px → `48px`；595px → `3.19px`；575px → `0px`；≤920px 断点下 `responsive.css` 仍强制 `padding-right: 0`，既有行为不变 |

## 变更记录

| 日期 | 变更点 | 原因 |
|---|---|---|
| 2026-12-12 | 建立需求文档 | 用户反馈中间对话区被无限挤压、`.chat-main` 右侧留白固定 48px |
| 2026-12-12 | 用户确认 Q1–Q3 后完成实现并回写交付核对表 | 按 N4 逐条给出证据；按 N8 回写基线 `FR-UI-06` / `FR-UI-07` |