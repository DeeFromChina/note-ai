# 需求：插件可调用的宿主接口白名单与插件中心授权管理

> 状态：已完成
> 确认时间：2026-12-13（用户答复「按你的来」）
> 完成时间：2026-12-13
> 遗留：`RQ-20261213-07` 为「部分实现」——前端实现与脚本断言已完成，但 `tools/e2e_plugin_ui.py` 需传入 `.nap` 插件包，当前仓库与数据目录均无该产物，e2e 未执行，见 §9 交付核对表。
> 依据：用户 2026-12-13 指令「宿主路由可以让插件调用，但是要做好信息安全，插件中心可以让用户管理设置，什么信息可以提供给插件……这里的宿主接口要形成列表，我来确认这些宿主接口哪些可以外放」
> 关联：`requirements/20261213-article-plugin-takeover.md`（同一轮对话，稿件后端删除后宿主能力如何向插件外放）

## 1. 目标

把「宿主有哪些接口可以开放给插件」整理成一份逐条可勾选的清单，由用户逐项确认，确认结果落地为宿主网关的能力白名单 + 插件中心可视化授权管理。判定达成：用户对清单每一条给出「可外放 / 不可外放」结论，且插件中心能按插件逐项勾选授权，未授权的接口对该插件返回 403。

## 2. 背景与现状（已核实）

### 2.1 现有外放通道

宿主只有一个面向插件的通道：`/plugin-bridge/v1`，实现在 `go/internal/plugin/bridge.go`，注册 4 个端点：

| 端点 | 方法 | 需要的权限 | 实际返回 |
|---|---|---|---|
| `/plugin-bridge/v1/context` | GET | 无（仅校验 token + 安装态） | 宿主版本、插件 ID、owner、语言、**已授权权限列表**、数据目录、插件设置、License 状态 |
| `/plugin-bridge/v1/sessions` | GET | `sessions.read` | 当前 owner 的会话摘要列表 |
| `/plugin-bridge/v1/sessions/{id}/{title\|messages\|topic}` | GET | `sessions.read` | 标题 / 消息尾部 / 归纳文档 |
| `/plugin-bridge/v1/llm/complete` | POST | `llm.complete` | 用**宿主已配置的凭证**代插件完成一次 LLM 调用，只回文本 |

鉴权方式：`X-Plugin-Token`，每次侧车启动随机生成、与插件 ID 绑定；`owner` 由宿主按安装态注入，插件无法伪造。

### 2.2 权限声明与实际能力的错位（必须修）

`manifest.go` 的 `supportedPermissions` 声明了 4 项，但网关只实现了 2 项：

| 权限 | 声明 | 网关实现 | 结论 |
|---|---|---|---|
| `sessions.read` | 有 | 有（`handleSessions`、`handleSession`） | 生效 |
| `llm.complete` | 有 | 有（`handleLLMComplete`） | 生效 |
| `sessions.write` | 有 | **无** | 能勾选、勾了没用 |
| `files.read` | 有 | **无** | 能勾选、勾了没用 |

插件中心 `plugins-market.js` 已为 4 项都做了中文标签与勾选框，用户能勾选两个实际不存在的权限。这是当前的安全隐患：**授权界面承诺的能力大于网关实际校验的能力**，一旦后续补上端点而忘记收紧，历史勾选会自动生效。

### 2.3 宿主自身路由的敏感度实测

宿主 `server.go` 注册的接口（不含插件相关），按「被插件调用会不会出事」分级：

| 接口 | 方法 | 内容 | 敏感度 | 实测依据 |
|---|---|---|---|---|
| `/api/health` | GET | 存活探针 | 无 | 无业务数据 |
| `/api/version` | GET | 版本与更新状态 | 低 | `version_handlers.go` 只回版本号与 bootID |
| `/api/auth/me` | GET | 当前登录用户 | 中 | 回用户身份，可用于探测账号 |
| `/api/auth/register`、`/login`、`/logout` | POST | 注册 / 登录 / 登出 | **高** | 登录会签发会话凭据，等于交出账号控制权 |
| `/api/sessions` | GET | 会话列表 | 中 | 需登录；已由 bridge `sessions.read` 覆盖，无需再外放 |
| `/api/session/{id}` | GET/POST/DELETE | 会话读写删 | **高** | 写与删会破坏用户数据，已由 bridge 只读覆盖 |
| `/api/chat` | POST | 发起对话（写消息 + 落盘） | **高** | 会写用户会话数据 |
| `/api/llm/config` | GET/POST | LLM 配置 | **极高** | **GET 明文返回 `api_key`**（`llm_handlers.go` 第 26–30 行 `payload["api_key"] = stored.APIKey`） |
| `/api/llm/models` | GET | 模型列表 | 中 | 需登录，回模型清单 |
| `/v1/responses`、`/api/v1/responses` | POST | OpenAI 兼容推理入口 | **高** | 可无限消耗用户额度 |
| `/api/deepseek/credentials` | GET/POST | DeepSeek 凭证 | **极高** | GET 回凭证状态与账号，POST 写入 cookie/bearer |
| `/api/deepseek/accounts` | GET/POST/DELETE | 多账号管理 | **极高** | 可切换 / 删除用户账号 |
| `/api/deepseek/verify`、`/sync`、`/sync/{job}`、`/login`、`/login/{job}` | GET/POST | 凭证校验、历史同步、浏览器登录 | **极高** | 同步会把用户历史拉进本地；浏览器登录直接代用户登录 |
| `/api/articles`、`/api/article/{id}` | GET/POST | 稿件（**本次删除**） | — | RQ-20261213-16 删除 |

## 3. 用户确认清单（2026-12-13 已确认）

规则：默认全部「不可外放」；「可外放」即允许插件通过网关调用该能力，并归入指定权限。用户 2026-12-13 答复「按你的来」，即全部采纳下表建议列。

### A. 凭证类

| 编号 | 接口 | 建议 | 结论 |
|---|---|---|---|
| EX-01 | `/api/llm/config` GET（明文 api_key） | 不可外放。插件要用 LLM 走 `llm.complete`，凭证不出宿主 | **不可外放** |
| EX-02 | `/api/llm/config` POST（改宿主凭证） | 不可外放。插件不应改写用户全局配置 | **不可外放** |
| EX-03 | `/api/deepseek/credentials` | 不可外放。等同交出 DeepSeek 账号 | **不可外放** |
| EX-04 | `/api/deepseek/accounts` | 不可外放。可切换 / 删除用户账号 | **不可外放** |
| EX-05 | `/api/deepseek/verify` `/sync` `/login` 系列 | 不可外放。会代用户登录、拉取历史 | **不可外放** |

### B. 会话数据类

| 编号 | 接口 | 建议 | 结论 |
|---|---|---|---|
| EX-06 | 会话**只读**（标题 / 消息 / 归纳文档） | 可外放，归入 `sessions.read`。bridge 已实现，插件正常工作依赖它 | **可外放** → `sessions.read` |
| EX-07 | 会话**写入**（`/api/chat`、`/api/session/{id}` POST） | 不可外放。插件不该替用户发消息、改标题 | **不可外放** |
| EX-08 | 会话**删除**（`/api/session/{id}` DELETE） | 不可外放。破坏性操作 | **不可外放** |
| EX-09 | `sessions.write` 权限（当前空实现） | 补端点或移除，不能留「能勾不生效」 | **移除权限**（插件写自己的 `workspaces/<id>/`，不该碰宿主会话） |

### C. LLM 能力类

| 编号 | 接口 | 建议 | 结论 |
|---|---|---|---|
| EX-10 | `/plugin-bridge/v1/llm/complete`（代理推理，凭证不出宿主） | 可外放，归入 `llm.complete`。即「插件 2 让宿主调用 LLM」的正解 | **可外放** → `llm.complete` |
| EX-11 | `/v1/responses` `/api/v1/responses`（直连推理） | 不可外放。绕过权限与计量，可无限消耗额度 | **不可外放** |
| EX-12 | `/api/llm/models` | 可外放，归入新权限 `llm.models`。只读模型清单，便于插件做模型选择 | **可外放** → 新增 `llm.models` |
| EX-13 | LLM 调用**计量 / 配额**（当前无） | 若 EX-10 外放，需按插件计次并可在插件中心查看用量 | **需要**（按插件计次） |

### D. 基础信息类

| 编号 | 接口 | 建议 | 结论 |
|---|---|---|---|
| EX-14 | `/api/health` | 可外放，归入 `host.info`。无业务数据 | **可外放** → 新增 `host.info` |
| EX-15 | `/api/version` | 可外放，归入 `host.info` | **可外放** → 新增 `host.info` |
| EX-16 | `/api/auth/me` | 不可外放。owner 已由 `/context` 提供，无需暴露登录身份 | **不可外放** |
| EX-17 | `files.read` 权限（当前空实现） | 定义可读范围或移除 | **移除权限**（插件读自身工作区直接用文件系统，无需走网关） |

### E. 授权管理界面

| 编号 | 需求 | 结论 |
|---|---|---|
| EX-18 | 插件中心按插件逐项展示可授权能力（中文名 + 说明 + 风险等级），用户可勾选 / 撤销 | **需要** |
| EX-19 | 撤销授权后**立即**对该插件生效（运行中的侧车下次请求即 403，不需重启） | **需要** |
| EX-20 | 每次授权变更写入审计记录（时间 / 插件 / 权限 / 动作），可在插件中心查看 | **需要** |
| EX-21 | 插件安装时默认全部不授权，需用户显式勾选后才生效 | **需要** |

### 3.1 最终权限白名单（确认后的目标形态）

| 权限 | 覆盖端点 | 说明 |
|---|---|---|
| `sessions.read` | `/plugin-bridge/v1/sessions`、`/sessions/{id}/{title\|messages\|topic}` | 会话只读 |
| `llm.complete` | `/plugin-bridge/v1/llm/complete` | 代理推理，凭证不出宿主，按插件计次 |
| `llm.models` | `/plugin-bridge/v1/llm/models` | 只读模型清单 |
| `host.info` | `/plugin-bridge/v1/host/info` | 版本、语言、License 等非业务信息 |
| ~~`sessions.write`~~ | 无 | **移除**（EX-09） |
| ~~`files.read`~~ | 无 | **移除**（EX-17） |

`/plugin-bridge/v1/context` 不占权限（仅校验 token 与安装态），保持现状。

### 3.2 本轮改造需求清单（EX 结论的落地拆分）

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| RQ-20261213-01 | 权限白名单收敛为 4 项：移除 `sessions.write`、`files.read`，新增 `llm.models`、`host.info`；声明集合外权限的清单校验直接失败 | `supportedPermissions` 只含 4 项；声明 `files.read` 的清单解析返回错误 | `MODULES.md#96-plugin` · `supportedPermissions`、`ParseManifest` |
| RQ-20261213-02 | 新增 `/plugin-bridge/v1/llm/models` 端点，需 `llm.models` 权限，只回模型名 | 授权后返回模型数组；未授权返回 403 | `API.md#4.6-插件管理` · `Bridge.handleLLMModels` |
| RQ-20261213-03 | 新增 `/plugin-bridge/v1/host/info` 端点，需 `host.info` 权限，只回版本、语言、插件 ID 与授权状态 | 响应中不含数据目录路径、用户身份与任何凭证字段 | `API.md#4.6-插件管理` · `Bridge.handleHostInfo` |
| RQ-20261213-04 | 端点级权限校验：每个受保护端点按安装态已授权权限放行，未授权返回 403 且 body 含 `missing permission: <权限名>` | 未授权插件调 `sessions`、`llm.complete`、`llm.models`、`host.info` 均 403 | `FLOWS.md#10-插件调用宿主能力网关鉴权` · `Bridge.requirePermission` |
| RQ-20261213-05 | 授权变更与能力调用写入审计：授予 / 撤销 / 调用三类事件以 JSONL 追加写入数据目录，写失败不阻塞主流程 | 授权一次记一条 grant、撤销一次记一条 revoke、调 `llm.complete` 记一条 call | `MODULES.md#96-plugin` · `AuditLog.Record`、`API.recordPermissionChange` |
| RQ-20261213-06 | 新增审计只读接口 `/api/plugins/{id}/audit`，返回该插件审计记录与各权限调用次数 | GET 返回 200，body 含 `entries` 与 `calls`；插件不存在返回 404 | `API.md#4.6-插件管理` · `API.handleAudit`、`AuditLog.Counts` |
| RQ-20261213-07 | 插件中心按插件逐项展示能力（中文名 + 风险等级 + 说明），安装确认弹窗默认全部不勾选，详情弹窗展示能力使用记录 | 安装弹窗所有勾选框默认未选中；详情弹窗含「能力使用记录」区块并展示调用次数与授权变更 | `MODULES.md#96-plugin` · `pluginPermissionsForm`、`loadPluginAudit` |
| RQ-20261213-08 | 撤销授权即时生效：运行中的侧车下一次请求即被拒绝，无需重启插件 | 撤销后同一 token 调已撤销权限端点返回 403 | `FLOWS.md#10-插件调用宿主能力网关鉴权` · `Bridge.requirePermission` |
| RQ-20261213-09 | 知识库与需求索引同步：网关端点表、模块分工、符号索引与需求索引全部回写 | `kb_sync --verify` 0 断链；`--verify-requirements` 通过 | `API.md#4.6-插件管理` · `Bridge.Register` |

## 4. 范围

- 改哪一层：插件网关（`go/internal/plugin/bridge.go`、`manifest.go`）、插件管理 API（`go/internal/plugin/api.go`）、插件中心前端（`assets/js/plugins-market.js`、`plugins-panel.js`）。
- 以哪套实现为准：以 `/plugin-bridge/v1` 网关为唯一外放通道；**不**把宿主 `/api/*` 路由直接暴露给插件。
- 入口：插件后端 → `hostbridge.Client` → `/plugin-bridge/v1/*`。

## 5. 不做什么

- 不把宿主 `/api/*` 直接开放给插件（否则等于插件拿到用户浏览器同等的登录态，权限模型失效）。
- 不向插件下发任何凭证原文（`api_key`、`cookie`、`bearer`）。
- 不做插件之间的权限隔离之外的细粒度字段级过滤（本轮只做端点级）。
- 不改动本次稿件插件接管相关的删除范围（见 `20261213-article-plugin-takeover.md`）。

## 6. 验收方式

- 清单逐条有结论，无「待定」。
- 未授权插件调 `/plugin-bridge/v1/sessions` 返回 403 且 body 含 `missing permission: sessions.read`。
- 未授权插件调 `/plugin-bridge/v1/llm/complete` 返回 403。
- 声明了 `sessions.write` / `files.read` 的插件，不再出现「可勾选但无对应端点」的状态。
- `go build ./...` 与 `go test ./...` 通过。

## 7. 对基线的影响

- 影响类型：新增能力（宿主能力外放白名单 + 授权管理）。
- 影响的基线需求编号：`FR-PLUGIN-*` 权限相关条目需扩充为「按端点授权」。
- 是否回写基线：是，待清单确认后回写。

## 8. 待确认项

- [x] 第 3 节 A–E 全部条目的结论：用户 2026-12-13 答复「按你的来」，全部采纳建议列。
- [x] 同意「宿主 `/api/*` 一律不直接外放，只经 `/plugin-bridge/v1` 网关」这一原则。
- [x] `sessions.write`、`files.read` 两个空权限：**均移除**。

## 9. 交付核对

| 编号 | 状态 | 证据（符号 / 命令结果 / 人工检查点结论） |
|---|---|---|
| RQ-20261213-01 | 已实现 | `supportedPermissions` 仅含 `sessions.read`、`llm.complete`、`llm.models`、`host.info` 四项；`go test ./internal/plugin/ -run TestParseManifestRejectsRemovedEmptyPermissions` PASS；`grep -rn 'sessions\.write\|files\.read' go/internal go/cmd` 仅命中 `plugin_test.go` 的负向断言，实现代码 0 命中（`go/dist/` 为历史构建产物，不属源码） |
| RQ-20261213-02 | 已实现 | `Bridge.handleLLMModels` 注册于 `Bridge.Register`；子用例「模型列表只返回模型名」PASS（返回 2 个模型名、无 base_url / api_key） |
| RQ-20261213-03 | 已实现 | `Bridge.handleHostInfo` 只回 `host_version`、`locale`、`plugin_id`、`license_valid`；子用例「宿主信息不含敏感字段」PASS（断言响应不含数据目录路径与 `api_key`） |
| RQ-20261213-04 | 已实现 | `Bridge.requirePermission` 对 `sessions`、`llm.complete`、`llm.models`、`host.info` 逐个校验；子用例「未授予的权限端点一律 403」PASS |
| RQ-20261213-05 | 已实现 | `AuditLog.Record` 以 JSONL 追加写 `plugin-audit.jsonl`，写失败仅返回不阻断；`API.recordPermissionChange` 按差集记 grant / revoke；`handleLLMComplete` 调用后记 call；`TestPermissionChangeWritesAudit` PASS（grant 1 条、revoke 1 条） |
| RQ-20261213-06 | 已实现 | `API.handleAudit` 返回 `entries` 与 `calls`，插件不存在返回 404；`AuditLog.Counts` 一次扫描统计全部权限；`TestPermissionChangeWritesAudit` 内断言 `calls["llm.complete"] == 1`、缺失插件 404 均 PASS |
| RQ-20261213-07 | 部分实现 | `pluginPermissionsForm` 默认不勾选（`checkedByDefault` 仅详情弹窗显式传 true 时生效，安装确认不传）、`pluginPermissionMeta` 含中文名 / 风险等级 / 说明、详情弹窗新增「能力使用记录」区块并调用 `loadPluginAudit`；`node --check plugins-market.js` 通过。运行时 e2e **未执行**：`tools/e2e_plugin_ui.py` 需 `.nap` 插件包，仓库与数据目录均无该产物，断言「权限默认全部不勾选」「详情弹窗展示能力使用记录」已写入脚本但结果**未验证** |
| RQ-20261213-08 | 已实现 | 权限每次请求从安装态重读，撤销无需重启；子用例「撤销授权后运行中的侧车立即 403」PASS（body 含 `missing permission: sessions.read`） |
| RQ-20261213-09 | 已实现 | `python3 tools/kb_sync.py --update` 与 `--verify` 通过（123 个源文件、10 份文档、0 断链）；`--verify-requirements` 通过（9 份文档 / 128 条需求）；`API.md` 网关端点表补 `llm/models`、`host/info`、`/api/plugins/{id}/audit`，`MODULES.md` 补 `audit.go` 分工，`INDEX.md` 符号定位同步 |

## 变更记录

| 日期 | 变更点 | 依据 | 原因 |
|---|---|---|---|
| 2026-12-13 | 初版创建：整理宿主全部路由的外放敏感度，形成 21 条待确认清单 | 用户 2026-12-13 原文：「宿主路由可以让插件调用，但是要做好信息安全，插件中心可以让用户管理设置，什么信息可以提供给插件……这里的宿主接口要形成列表，我来确认这些宿主接口哪些可以外放」 | 把「哪些能力可外放」的决策权交回用户，并暴露现有权限声明与网关实现的错位 |
| 2026-12-13 | 状态转「已确认」：EX-01~EX-21 全部按建议列定案；新增 §3.1 最终权限白名单（4 项生效 + 2 项移除） | 用户 2026-12-13 答复「按你的来」 | 确认完成，可进入任务计划与执行 |
| 2026-12-13 | 补 §3.2 需求清单，拆 RQ-20261213-01~09 共 9 条可验收需求；回写基线 `FR-PLUGIN-11`、`FR-PLUGIN-12` | `project_rules.md` 的 I 节（需求即可验收清单、改造必回写基线） | 原文档只有决策清单没有可验收需求，无法逐条核对交付 |
| 2026-12-13 | 状态转「已完成」，补 §9 交付核对表，逐条给 9 条需求的状态与证据；`requirements/README.md` 索引同步 | 同上 | 交付闭环：无逐条证据的「已完成」视为未交付 |
| 2026-12-13 | 补测试：`TestParseManifestRejectsRemovedEmptyPermissions`、撤销授权后侧车即时 403、审计 `calls` 计数与缺失插件 404 | `go test ./internal/plugin/` 全量通过 | RQ-01 / RQ-06 / RQ-08 原先只有实现无对应断言 |