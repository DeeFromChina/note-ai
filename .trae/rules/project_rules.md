# Note AI 项目规则

## 与 common_rules 的关系

- 同目录下的 `common_rules.md` 是**跨项目通用纪律的主副本**，原样复制到各项目使用；本文件是 Note AI 的**项目专属补充**，两者同时加载。
- 本文件可以**加严** `common_rules.md` 的约束（如更小的单次读取行数、更严的检索上限），但**不得放宽**其中任何一条；两者冲突时以更严的一条为准。
- 若 `common_rules.md` 在本项目中被修改，改的是**本项目的副本**，不影响其他项目；需要反向回流上游时，把差异单独提交给上游主副本，不要直接改上游文件。
- `common_rules.md` 中要求由项目文件承担的「定位路径、命令、禁区、模块地图」，在本文件对应章节给出：代码定位见下节「知识库」，模块边界见 `knowledge/MODULES.md`，常用命令见「常用命令」。
- 分段阈值：本项目沿用 `common_rules.md` 的通用下限（单文件单次 ≤1000 行）；涉及 `knowledge/SYMBOLS.md` 等生成物的大文件时，只读命中区间，不整读。源码文件另受下节「代码规模与拆分」的 ≤800 行上限约束，读取时按实际拆分后的行数处理。

## 知识库（代码定位第一入口）

本项目在 `knowledge/` 下维护一套代码定位索引，**涉及"XX 在哪实现 / 哪个文件负责 XX"时先查表，禁止直接全局搜索**。

- 入口：`knowledge/INDEX.md`（表 A 按任务 / 表 B 按模块 / 表 C 按符号 / 表 D 按问题类型）
- 内容：`knowledge/MODULES.md`（模块边界）、`API.md`（接口）、`CONFIG.md`（配置）、`FLOWS.md`（链路与设计理由）、`GLOSSARY.md`（术语）
- 未命中才用 Grep / SearchCodebase，命中后**必须**把新条目补回 `INDEX.md`
- 锚点写真实符号名，**禁止写行号**；精确行号查 `knowledge/SYMBOLS.md`
- 改完代码涉及符号增删改时，**必须**跑：

```bash
python3 tools/kb_sync.py --update    # 重建符号表与 manifest
python3 tools/kb_sync.py --verify    # 校验断链，必须为 0
python3 tools/kb_sync.py --verify-requirements  # 校验需求文档编号/验收标准/锚点/索引
```

- `knowledge/SYMBOLS.md` 与 `knowledge/.kb-manifest.json` 是生成物，**不要手工编辑**
- 详细规范见 `.trae/skills/project-kb/SKILL.md` 与 `knowledge/KB_DESIGN.md`
- **同一任务连续 3 次未命中目标文件 → 停止该任务，先更新知识库再重跑**：把缺失的定位补进 `knowledge/INDEX.md`（必要时同步 `MODULES.md` / `FLOWS.md`），跑 `python3 tools/kb_sync.py --update` 后再重新执行该任务，直到能快速命中目标文件；不得继续堆同义关键词反复搜。

## 需求文档（开工前必须确认）

`common_rules.md` H 节的 R1–R6 在本项目落地为 `requirements/`。**任何任务开工前必须先写需求文档并取得用户确认**，顺序固定为：需求文档 → 用户确认 → 任务计划 → 执行 → 验收。

- 目录：`requirements/`，一需求一文件，命名 `YYYYMMDD-<需求关键词>.md`（如 `20261211-plugin-panel-resize.md`）。
- 模板：`requirements/_TEMPLATE.md`，新建时复制模板，六项（目标 / 需求清单 / 范围 / 不做什么 / 验收方式 / 对基线的影响）不得删项。
- 索引：`requirements/README.md` 维护一张表（日期 / 需求 / 状态 / 确认时间 / 完成时间），每新增一篇补一行，状态变更时更新。
- 范围一栏必须用「任务范围确认」节的三问填写：改哪一层、以哪套实现为准、入口在哪；并**列出本次允许改动的文件清单**（供 `common_rules.md` N3 的范围闸门逐文件核对）。
- 验收一栏必须是可执行命令（如 `cd go && go test ./...`、`python3 tools/e2e_plugin_ui.py`），禁止写「自测通过」这类无法复现的表述。
- 归属：`requirements/` 不参与构建、不被 `tools/kb_sync.py` 扫描（它只扫 `knowledge/*.md` 与 `docs/*.md`），且纳入版本控制（与 `docs/` 默认排除不同）。
- 极简改动（如改错别字、改单行文案）可在文档「待确认项」写「极简改动，无需确认」，仍需用户点头后才能动手。
- 变更时更新原文档并标出变更点，不要新建第二篇；需求作废时状态改「已作废」并保留文件。

## 需求落地与偏移防控

`common_rules.md` I 节的 N1–N9 在本项目落地为下面几条，用于杜绝「任务跑完了、需求没实现」。

- **两条线**：`requirements/20261211-project-requirements.md` 是项目基线（长期有效，回答「这个项目要做成什么」）；`requirements/YYYYMMDD-*.md` 是单次改造需求（做完即冻结）。每次改造都必须在一节写明「对基线的影响」，与基线咬合。
- **编号规则**：基线需求用 `FR-<域>-<序号>`（域取 SESSION / TOPIC / ARTICLE / PLUGIN / ACCOUNT / LLM / DATA / RUNTIME / UI），单次改造需求用 `RQ-<YYYYMMDD>-<序号>`；改造文档必须写明本次影响哪些 `FR-*` 编号，基线文档也记录哪些 `RQ-*` 曾改动过它。
- **锚点规则**：需求文档只写「`knowledge/` 中的文档名 + 真实符号名」，**禁止写行号，禁止罗列改哪个文件**；实现细节一律留给知识库，避免代码重构后需求文档变成过期副本。
- **范围闸门**：改动文件超出需求「范围」栏清单即违规，必须停手改需求并取得确认后再继续；不得以「顺便」「反正相关」为由扩大改动面。
- **逐条交付**：收尾时按编号给出「已实现 / 部分实现 / 未实现 / 未验证」四态与证据，无证据只能标「未验证」；禁止用「测试全绿」整体结论代替逐条核对。
- **四处回写**：需求文档（勾选 + 证据 + 变更记录）、`requirements/README.md`（状态与完成时间）、知识库（涉及符号增删改时跑 `--update` 与 `--verify`）、基线（新增能力 / 修改既有行为 / 删除能力必须回写，纯重构不回写）。
- **偏移四查**：范围偏移（对照「范围」栏逐文件核对 `git diff --name-only`）、需求偏移（逐条跑验收命令与人工检查点）、知识偏移（`kb_sync --verify` 断链为 0）、基线腐化（按「对基线的影响」栏判定）。前三项每次交付必做，第四项每次改造必写结论。
- **对不上即停**：用户指出对不上、实现与需求不符、需要碰「不做什么」栏、或需求不可验收时，立即停机重对齐，不得边猜边继续。
- **降级显式**：做不到的需求不得静默缩小范围，必须写明原因、降级后的行为与替代方案，经用户确认后才可交付。

## 需求文档版本化与防篡改（不靠翻 Trae 日志求证）

要解决的问题：需求文档被改动后，用户只能人工翻 Trae 日志比对原话才能求证，成本高到无法日常化；本项目已因此吃过一次亏（`logs/incidents/20261211-side-nav-restore.md`）。本节把「求证」从翻日志改成看 git 与看文档。

核心思路：**日志只是用户原话的临时载体，文档才是永久载体。** 原话一旦按 R-TRACE-1 落盘，就不必再翻日志；文档一旦按 R-TRACE-2 进 git，任何篡改都会表现为一条 diff。

| 编号 | 约束 |
|---|---|
| R-TRACE-1 | **用户原话必须落盘**：每条需求文档的变更记录「依据」列写入用户指令原文（≥10 字，带引号与日期）。禁止只写「按用户要求」这类无法比对原话的表述 |
| R-TRACE-2 | **需求文档单独提交**：`requirements/` 的改动与代码改动分开 commit，提交信息格式 `req(<编号>): <一句话>`。这样 `git log -p requirements/` 一条命令即完整需求变更史 |
| R-TRACE-3 | **小步提交**：一次需求变更一次提交，不攒批。攒批会让 diff 混在一起，无法定位「哪一步改错了」 |
| R-TRACE-4 | **禁止改写历史**：已提交的需求文档不得用 `--amend` / `rebase` 覆盖；修正错误只追加「撤回」行并保留原行（与「反向变更不得覆盖原记录」一致） |
| R-TRACE-5 | **交付即提交**：任务验收通过后，当轮就把需求文档、基线、事故记录一并提交。未提交的文档等于没有历史，被改了无法回滚 |
| R-TRACE-6 | **用户侧最小动作**：用户只需在任务结束时确认「这次改动可以提交」，其余（写依据、拆提交、写提交信息）由执行方完成；用户不提交时，执行方必须明确提示「当前文档未版本化，被改无法追溯」 |
| R-TRACE-7 | **原话优先于转述**：用户指令含删除 / 移除 / 不要 / 保留 等否定或限定词时，必须在需求文档逐字引用，不得改写成「调整为」「优化为」等中性表述 |

**用户自查三步（不需要翻日志）**

1. `git log --oneline -- requirements/` —— 需求改过几次、每次改了什么。
2. `git log -p requirements/<文件>` —— 某次具体改了哪几行。
3. 打开文档看变更记录「依据」列 —— 每条变更是否都有 `RQ-*` 编号或用户原话；没有依据的就是可疑变更。

## 界面区域边界与称呼（区域所有权登记）

`common_rules.md` N1–N2 要求每条需求有编号、锚点与验收命令，但没要求登记「界面由哪些区域构成、每个区域包含什么」。本项目因此出过一次事故：用户 2026-12-11 明确要求删除左侧栏的视图切换导航（`#side-nav`，原话「并不是页面上不可见，而是该nav区域的代码删掉」），后续改动把它当成「误删」恢复回来，并连带改写了需求文档。根因是基线从未登记左侧栏到底包含哪些元素——删掉不违反任何需求，加回来也不违反任何需求。

本节把界面切成**三个常驻区（左侧栏 / 中间列 / 右侧插件面板）+ 一个浮层区（全局浮层区）+ 一个骨架件（分隔条）**，称呼、DOM 锚点、包含与不包含的元素全部显式登记。**未登记的元素不属于任何区域，改动它即视为越界。**

### 〇、区域事实来源（2026-12-12 起）

页面已按区域拆为 `go/internal/web/partials/` 下 5 个片段（`sidebar` / `main-column` / `view-chat` / `plugin-panel` / `overlays`），元素清单已下沉到 `requirements/regions/` 下的 4 份契约：

| 区域 | 契约文件 | 归属片段文件 |
|---|---|---|
| 左侧栏 | `requirements/regions/sidebar.md` | `partials/sidebar.html` |
| 中间列 | `requirements/regions/main-column.md` | `partials/main-column.html`（只组合 `view-chat`） |
| 右侧插件面板 | `requirements/regions/plugin-panel.md` | `partials/plugin-panel.html` |
| 全局浮层区 | `requirements/regions/overlays.md` | `partials/overlays.html` |

**改任一区域前，先读该区域的契约**；只需打开对应片段文件与契约，不必通读整页与整份基线。本节下文保留区域称呼与纪律，元素清单以契约为准（契约更详，但不得与本节的称呼、锚点、「明确不包含」结论相悖）。

### 一、区域唯一称呼（禁用别名）

| 唯一称呼 | 代码 / DOM 锚点 | 禁用别名（出现即视为表述不准确，需求须改写后才能开工） |
|---|---|---|
| 左侧栏 | `aside.sidebar` | 侧边栏、左侧菜单、左栏、左侧导航、导航栏 |
| 中间列 | `.main-column` | 主区、中间区；「对话区」只指其内部的对话视图 |
| 右侧插件面板 | `#plugin-browser` | 右侧栏、右栏、伪浏览器；「插件中心」只是它的第一个固定页签 |
| 全局浮层区 | `#auth-shell` 与各模态框、菜单、`#toast`、`#plugin-view-host` | 弹窗层、遮罩层 |
| 分隔条（骨架件） | `#plugin-resizer` | 拖拽条、分割线 |

### 二、各区域边界

#### 左侧栏（`aside.sidebar`）

| 项 | 内容 |
|---|---|
| 职责 | 品牌入口、新建主题、会话列表、账号绑定与状态 |
| 包含元素 | 品牌区 `#brand-home`；新建主题按钮 `#new-session-btn`；会话列表 `#session-list`（含 `#session-item-template` 生成的会话项）；账号区 `#account-btn` / `#account-avatar` / `#account-name` / `#account-sub` |
| **明确不包含** | 视图切换导航（`#side-nav` 及「会话 / 稿件与计划 / 插件市场」按钮与 `#nav-talk-count` / `#nav-work-count` / `#nav-plugin-count` 计数；已于 2026-12-13 按 `RQ-20261213-01` 删除，稿件与计划、稿件改由插件中心统一提供）；稿件列表；插件入口；任何模态框 |

#### 中间列（`.main-column`）

宿主只保留对话视图，由 `switchView` 切换（`state.view` 取 `talk` / `plugin:*`）；插件视图在右侧插件面板内渲染，不占用中间列。

| 视图 | DOM 锚点 | 包含元素 | 明确不包含 |
|---|---|---|---|
| 对话视图 | `#workspace`（`main.workspace`） | 标题栏 `#session-title` 与 `.header-actions`（`#update-pill` / `#header-logout-btn` / `#llm-config-btn` / `#browser-toggle-btn`）；消息流 `#chat-stream`；问题导航 `#chat-nav`；输入区 `#composer-form`（`#message-input` / `#status-text` / `#toggle-thinking` / `#toggle-search` / `#send-button`） | 稿件列表；文章正文；插件视图 |

**明确不包含**：宿主不再内置稿件视图与文章视图。`#works-view`、`#work-filter`、`#work-summary`、`#work-list`、`#article-view`、`#article-body`、`#article-rail`、`#sub-chat`、`#scope-all`、`#generate-article-btn` 等锚点一律不得出现在中间列；对应界面由插件 `note-ai.article-workspace` 提供。

#### 右侧插件面板（`#plugin-browser`）

| 项 | 内容 |
|---|---|
| 职责 | 常驻伪浏览器外壳，承载 `mount: "panel"` 插件视图与固定的插件中心首页签 |
| 包含元素 | 收起态圆点导航 `#browser-rail`；页签条 `#browser-tabs`；重载按钮 `#browser-reload-btn`；地址栏 `#browser-address`；隔离 iframe `#browser-frame`（`sandbox="allow-scripts"`） |
| **明确不包含** | 会话列表；对话输入区；任何宿主渲染的主题文档面板 |
| 相邻骨架 | 分隔条 `#plugin-resizer`；折叠开关 `#browser-toggle-btn` 位于中间列标题栏，但行为属本区域 |

#### 全局浮层区

| 项 | 内容 |
|---|---|
| 包含元素 | 登录 / 注册页 `#auth-shell`；模型配置 `#llm-config-modal`；通用确认 `#confirm-modal`；插件安装 `#plugin-install-modal`；插件详情 `#plugin-modal`；会话菜单 `#session-menu`；账号菜单 `#account-menu`；轻提示 `#toast`；旧版插件内联视图宿主 `#plugin-view-host`（运行时挂到 `.main-stack`） |
| 边界 | 浮层只做临时交互，关闭后不得改变三个常驻区与骨架件的结构；`#plugin-view-host` 是 `mount: "side-nav"` 插件视图的渲染位置，左侧栏导航已于 2026-12-13 按 `RQ-20261213-01` 删除，该宿主改由插件中心「打开」按钮经 `switchView("plugin:<pluginId>:<viewId>")` 进入，其去留必须单独决策，不得因「左侧栏没有导航了」而顺手删除 |

### 三、区域改动纪律

| 编号 | 约束 |
|---|---|
| R-REGION-1 | 新增或删除任一区域内的元素，必须在**同一次改动**内更新：① 该区域的契约（`requirements/regions/`）② 基线第 3.10 节 ③ 本节。三处的区域称呼、DOM 锚点、「明确不包含」结论必须一致（契约可更详，但不得出现本节没有的元素或反向表述），不一致即视为越界 |
| R-REGION-2 | 描述元素时只能使用上表的唯一称呼；出现禁用别名（如「右侧栏」「左侧菜单」）视为表述不准确，需求文档须改写后才能开工 |
| R-REGION-3 | 删除类需求必须写明元素所属区域，并把该元素登记进该区域的「明确不包含」；只写「去掉某段代码」不写所属区域，视为需求未写完 |
| R-REGION-4 | 一个 RQ 编号只允许改一个区域；跨区域改动必须拆成多个 RQ。共享骨架件（`#plugin-resizer`、`.page-shell`、`.main-stack`）例外，但须在需求中单独列出 |
| R-REGION-5 | 「明确不包含」栏是硬约束：任何改动让该栏中的元素重新出现，都必须在需求文档给出用户明确指令原文与日期，否则不得执行 |
| R-REGION-6 | **纯搬移例外**：DOM 结构、`id`、`class`、文案、嵌套层级均不变的文件拆分（如把单页拆成多个片段）可跨区域，但必须在需求文档显式声明「纯重构 + DOM 不变」，并给出「搬移后 DOM 等价」的验收证据；一旦搬移中改了任一 DOM 属性，即回到 `R-REGION-4` 的逐区域拆分 |

### 四、需求文本完整性四条硬规则

- **区域所有权必须显式**：基线中每个界面区域必须有「包含 / 明确不包含」的元素清单。只写「双栏布局」这类概括描述视为需求未写完；未登记的元素，删除或新增都不算变更，属漏洞。
- **删除类需求必须成对写反向断言**：任何「删除 / 移除某元素」的需求，必须在同一条需求内写明① 目标选择器 ② 「该选择器不得出现在 DOM 中」的断言位置。只有「去掉」没有断言，视为需求未写完，不得开工。
- **变更记录必须有依据列**：`| 日期 | 变更点 | 依据 | 原因 |`，依据列只能填两类值：① `RQ-<YYYYMMDD>-<序号>`；② 带日期的用户指令原文（≥10 字，含引号）。禁止填写推导性理由（如「初版误删」「为兼容某入口」）作为依据——那是原因，不是依据。
- **反向变更不得覆盖原记录**：撤回一条历史变更时，保留原行并追加一行「撤回 + 依据」，不得直接改写或删除原行，以便 `git log` 可追溯；修正错误需求同理，只追加不覆盖。

## 事故记录（P1 级不可接受结果）

`common_rules.md` G 节记「慢」，本节记「错」。两者目录分开、模板分开，不得混放。

- 目录：`logs/incidents/`，一事故一文件，命名 `YYYYMMDD-<事故关键词>.md`；模板 `_TEMPLATE.md`；索引 `README.md`（每新增一篇补一行）。
- 触发条件（任一满足即必须记录）：① 用户明确指令被反向执行；② 需求文档被无依据改写；③ 已交付功能回归或数据受损；④ 用户指出「这种事不能再发生」。
- 必记九项：摘要 / 影响 / 时间线 / 证据链 / 根因 / 已处置 / 未处置 / 防复发机制 / 复盘结论。
- 时间线与证据链必须可指认：写日志文件路径、git 提交号、代码现状或用户原话，禁止「疑似」「大概」。
- 「未处置」栏是硬约束：未处置项不得留空，必须写成待办编号 + 阻塞点，收尾汇报时逐条列出。
- 与 `logs/slow-scenarios/` 的分工：慢任务记「效率」，事故记「正确性」；同一事件既是慢又是错时，两边各记一篇并互相引用，不合并。
- 收敛：同一根因归类第 2 次出现，必须当次改规则或流程，并在「已处置」写明改了哪一条。

## 私有代码与开源仓分离（私有实现不入公开仓库）

本项目公开托管在 `https://github.com/DeeFromChina/note-ai.git`，但仓库同时承载不对外发布的私有实现，**不能把私有实现推到公开仓库**。本节规定代码如何分居，避免「想提交又不敢提交」导致需求文档也失去版本化。

核心原则：**公开仓保持可构建、可发布；私有实现放本地未跟踪目录或私有仓。** 公开仓里只允许出现「接口 + 桩实现」，不允许出现私有业务逻辑、密钥、内部策略。

| 编号 | 约束 |
|---|---|
| R-PRIV-1 | **默认私有，显式公开**：新增文件默认不进公开仓，只有确认不含私有逻辑、密钥、内部策略时才 `git add`。禁止 `git add -A` / `git add .` 一把梭 |
| R-PRIV-2 | **私有实现放独立目录并 gitignore**：私有插件源码放 `private/`（或 `plugins-private/`）并写入 `.gitignore`；公开仓只留目录说明，不放实现 |
| R-PRIV-3 | **公开仓留接口不留实现**：`go/internal/plugin/` 只放运行时与能力网关（`API.Register`、`bridge`、`manifest`）；私有插件的业务实现不得进入该目录 |
| R-PRIV-4 | **前端私有视图同样隔离**：含私有逻辑的前端文件不得留在 `go/internal/web/assets/js/` 的公开部分；必须拆到 `private/` 并由构建脚本按需注入，或改为运行时从私有插件加载 |
| R-PRIV-5 | **禁止把密钥写进代码**：私有相关密钥、接口地址、校验串一律走环境变量或本地配置，`.env` 已在 `.gitignore` 中，不得回填到源码或注释 |
| R-PRIV-6 | **提交前逐文件确认**：提交前必须跑 `git status --porcelain` 逐条看，对每个新增文件回答「是否含私有逻辑」，答不上来就不提交 |
| R-PRIV-7 | **需求文档与规则始终公开**：`requirements/`、`.trae/rules/`、`logs/incidents/` 不含私有实现，必须进公开仓——它们正是「被改了能追溯」的载体，不能因为怕泄露而一并排除 |
| R-PRIV-8 | **私有仓方案**：若私有实现需要版本化，建独立私有仓（如 `note-ai-private`），或在本仓用 git submodule 指向私有仓；不得把私有代码塞进公开仓的历史里再删（历史不可删干净） |

**推荐目录布局**

```
note-ai/                    公开仓
├── go/internal/plugin/     运行时 + 能力网关（无私有逻辑）
├── go/internal/web/assets/ 公开前端（不含私有业务逻辑）
├── requirements/           需求文档（公开，需版本化）
├── docs/PLUGIN_DEVELOPER_GUIDE.md  插件开发者指南（公开，白名单例外）
├── docs/其他文档           本地知识空间（.gitignore 默认排除）
├── .trae/rules/            规则（公开）
├── logs/incidents/         事故记录（公开）
└── private/                私有实现（.gitignore 排除）
    ├── plugins/            私有插件源码
    └── web/                私有前端片段
```

**`docs/` 的白名单例外**：`.gitignore` 用 `docs/*` + `!docs/PLUGIN_DEVELOPER_GUIDE.md` 只放行插件开发者指南一份文件，其余 `docs/` 内容仍不入公开仓。该指南只描述已发布的 `note-ai.plugin/v1` 契约，不含私有实现、密钥与内部策略，符合 R-PRIV-3 的「公开仓只留接口」原则。新增公开文档时必须逐份评估并显式加白名单，禁止把 `docs/` 整体放开。

**提交前自检（三步）**

1. `git status --porcelain` —— 逐文件判断是否含私有逻辑。
2. `git diff --cached` —— 确认暂存区没有内部策略 / 密钥字样。
3. 单独提交需求文档：`git add requirements/ && git commit -m "req(...): ..."`。

## 任务范围确认（先反问再动手）

本项目前后端同仓、且同一能力常有多套实现（Go 后端 + 内嵌前端资源、原型 HTML、历史实现残留），用户提任务时往往不指明改哪一层。`common_rules.md` S8 在本项目落地为下面三问，**任一问无法从任务描述中直接确定，就先反问再动手**。

1. **改哪一层**：Go 后端（`go/internal/...`）、内嵌前端（`go/internal/web/assets`）、页面模板（`go/internal/web/index.html`）、还是原型稿（`docs/`，不参与构建）？
2. **以哪套实现为准**：同一能力存在多份实现时（例如 `docs/` 原型与 `assets/` 实际前端、旧脚本与新脚本），先问清以哪一份为唯一事实来源，避免改到废弃实现。
3. **入口在哪**：是改已有符号的行为，还是新增功能？若是新增，是接到哪个既有入口（哪个按钮 / 哪个 API 路由 / 哪个 `boot()` 调用链）？

反问要求：

- 一次问完三问，不要一个问题一轮往返；用户回答部分时，只针对未确定项再补问。
- 用户明确表示「你自己判断」时，用 `knowledge/INDEX.md` 查表给出 2–3 个候选范围与各自影响，让用户选一，不得自行假定后就动手。
- 范围确认后才进入读取与编辑；确认过程不计入 `common_rules.md` A 节的检索上限，但确认后仍受其约束。

## 项目概览

- 后端：Go（静态编译，无运行时依赖），入口 `go/cmd/note-ai`，Web 服务 + 内嵌前端资源（`go/internal/web/assets`）。
- 打包脚本：`go/build.sh`，负责交叉编译与 macOS `.app` 组装。
- 发布：`./release.sh`（见 `.trae/skills/release-version/SKILL.md`），GitHub Actions 在 `.github/workflows/release.yml` 构建安装包。
- 数据目录（macOS `.app` 运行）：`~/Library/Application Support/note-ai/data`。

## 常用命令

- 测试：`cd go && go test ./...`
- 本地构建全部产物：`cd go && ./build.sh`（产物在 `go/dist`）
- 只构建本机 macOS `.app`：`cd go && VERSION=<版本号> APP_ARCH=$(uname -m) ./build.sh`
- 重新生成应用图标：`python3 go/assets/icon/make_icon.py`（依赖 Pillow + macOS 自带 `iconutil`）

## 应用图标

- 生成脚本：`go/assets/icon/make_icon.py`，产物为 `go/assets/NoteAI.icns`（macOS）、`go/assets/NoteAI.ico`（Windows）与 `go/assets/NoteAI-1024.png`。
- 设计沿用界面品牌标记：`#4d6bfe` 蓝色渐变圆角方块 + 白色字母 N（见 `go/internal/web/assets/css/base.css` 的 `.brand-mark`）。
- macOS：`build.sh` 把 `NoteAI.icns` 拷入 `Contents/Resources` 并在 `Info.plist` 写入 `CFBundleIconFile`。
- Windows：`build.sh` 的 `ensure_windows_resources` 对 `cmd/note-ai` 与 `cmd/note-ai-migrate` 两个目录分别用 `github.com/akavel/rsrc@v0.10.2` 把 `NoteAI.ico` 编译成 `rsrc_windows_{amd64,arm64}.syso`，Go 编译 Windows 目标时自动链接该资源；`.ico` 比 `.syso` 新时会自动重新生成。
- 修改图标后需重新构建并重新安装 App，然后 `touch "/Applications/Note AI.app"` 并重启 Finder/Dock 让系统刷新图标缓存。
- Windows exe 图标可通过解析 PE 的 `.rsrc` 节是否含 `RT_ICON(3)` 与 `RT_GROUP_ICON(14)` 验证。

## macOS 应用安装流程（构建并安装到 /Applications）

改动代码后，按以下步骤更新本机「应用程序」中的 Note AI：

1. 构建（在 `go` 目录下）：

   ```bash
   cd go
   VERSION=<版本号> APP_ARCH=arm64 ./build.sh
   ```

   `VERSION` 取当前最新 tag（`git describe --tags --abbrev=0 | sed 's/^v//'`）；Intel 机器把 `APP_ARCH` 换成 `amd64`。

2. 安装并清除隔离标记：

   ```bash
   ditto "go/dist/Note AI.app" "/Applications/Note AI.app"
   xattr -dr com.apple.quarantine "/Applications/Note AI.app"
   ```

3. 启动并验证：

   ```bash
   open -a "/Applications/Note AI.app"
   sleep 6
   ps aux | grep -v grep | grep "Contents/MacOS/note-ai"
   curl -s -o /dev/null -w "HTTP %{http_code}\n" http://127.0.0.1:8000/
   tail -5 "$HOME/Library/Application Support/note-ai/data/note-ai.log"
   ```

   端口被占用时程序会自动顺延（8000→8020），实际端口以日志为准。

## 数据格式迁移（schema 1 → schema 2）

程序启动时校验数据格式（`go/internal/dataformat`，当前 `CurrentSchema = 2`）。若数据目录仍是旧格式（`sessions/*.json`），程序会拒绝启动并提示迁移，这是预期行为，不要绕过。

正确流程：

1. 只读校验：`./dist/note-ai-migrate-darwin-arm64 -dry-run -data "<数据目录>"`
2. 备份数据：`ditto "<数据目录>" "<数据目录>-backup-$(date +%Y%m%d-%H%M%S)"`
3. 正式迁移：`./dist/note-ai-migrate-darwin-arm64 -data "<数据目录>"`
4. 确认无误后可清理归档：`./dist/note-ai-migrate-darwin-arm64 -purge -data "<数据目录>"`

原始文件会归档到 `sessions/_legacy`、`topics/_legacy`，不会删除。

## 代码规模与拆分

- **单个源码文件不得超过 800 行**（Go 源码、前端 JS/CSS、脚本均适用）；接近或超过该上限时必须拆分，不得以「再写一点」的方式继续堆长。
- 拆分按职责边界切，不按行数硬切：Go 按类型/职责拆到同包内独立文件，前端按模块拆到 `go/internal/web/assets/js/` 下独立文件并在入口处注册。
- 拆分属于重构：拆分后必须跑 `cd go && go test ./...`，前端改动需跑 `python3 tools/e2e_plugin_ui.py`；涉及符号增删改时同时跑 `python3 tools/kb_sync.py --update` 与 `--verify`。

## 场景日志（慢任务复盘）

`common_rules.md` G 节的 L1–L7 在本项目落地为 `logs/slow-scenarios/`，用于沉淀「非外部原因导致、单子任务超 15 分钟」的第一手记录。

- 目录：`logs/slow-scenarios/`，一场景一文件，命名 `YYYYMMDD-<场景关键词>.md`（如 `20261211-plugin-js-split.md`）。
- 模板：`logs/slow-scenarios/_TEMPLATE.md`，新建日志时复制该模板，按 L4 七项逐条填写，不得删项。
- 索引：`logs/slow-scenarios/README.md` 维护一张表（日期 / 场景 / 根因归类 / 是否已改进），每新增一篇日志必须补一行。
- 归属：`logs/` **不参与构建、不被 `tools/kb_sync.py` 扫描**（它只扫 `knowledge/*.md` 与 `docs/*.md`），因此日志不会污染知识库的 kb-sources 声明。
- 版本控制：`logs/` 默认纳入仓库（与 `docs/` 默认排除不同），以便跨机器与跨会话复盘；若某篇含敏感内容，先在文内脱敏，不要整目录忽略。
- 收敛要求：同一根因归类出现第 2 次，必须当次改 `project_rules.md` 或流程，并在该日志的「改进动作」里写明改了哪一条。

## 注意事项

- 项目为**纯 Go 实现**，`python/` 参考实现已移除。仓库内仅保留四个 Python 辅助脚本：`tools/kb_sync.py`（知识库同步与断链校验）、`tools/req_check.py`（需求文档校验，由 `kb_sync.py --verify-requirements` 委派调用）、`go/assets/icon/make_icon.py`（图标生成）与 `tools/e2e_plugin_ui.py`（插件前端 E2E 回归），它们不参与构建与发布；E2E 脚本需手动运行。
- 数据目录的磁盘布局名（`sessions` / `topics` / `_legacy`）以 `go/internal/dataformat` 的 `SessionsDirName` / `TopicsDirName` / `ArchiveDirName` 为**唯一事实来源**，不要在 store、migrate 等包里重复写字面量。
- 主题大纲的概念词典在 `go/internal/topic/concepts.go`，属领域业务数据，与合并算法 `outline.go` 分离存放。
- `spctl -a` 显示 rejected 属正常现象：App 只做了 ad-hoc 签名，没有 Apple 开发者证书。本地自建且已清除 quarantine 的 App 可直接双击打开。
- App 设置了 `LSUIElement=true`，没有 Dock 图标；退出用 `pkill -f "Contents/MacOS/note-ai"` 或「活动监视器」搜 `note-ai`。
- 提交代码前先跑 `cd go && go test ./...`；未经用户明确要求，不要执行 git commit。