# Note AI 项目基线需求

> 状态：已确认
> 建立日期：2026-12-11
> 确认日期：2026-12-11
> 规则依据：`common_rules.md` H 节（R1–R6）与 I 节（N1–N9）、`project_rules.md`「需求文档」「需求落地与偏移防控」
> 本文档回答「这个项目要做成什么、每条需求做到什么程度算完成」。
> **不回答「改哪个文件、哪个符号怎么改」**——实现细节一律查 `knowledge/`，本文只写锚点。

## 0. 阅读约定

- 编号：`FR-<域>-<序号>`。域取 SESSION / TOPIC / ARTICLE / PLUGIN / ACCOUNT / LLM / DATA / RUNTIME / UI。
- 每条需求四栏：需求描述、验收标准、实现锚点、关联改造（`RQ-*`，无则空）。
- 验收标准必须可判定：能跑命令的写命令，只能人眼确认的写「看到什么即算通过」。
- 实现锚点只写「`knowledge/` 文档名 + 真实符号名」，**禁止写行号、禁止写改哪个文件**。
- 单次改造需求以 `requirements/YYYYMMDD-*.md` 独立成篇，交付后回填本文的「关联改造」栏与第 7 节变更记录。

## 1. 项目定位与主线目标

**一句话定位**：开源的本地 AI 会话续写工具，同时把对话沉淀成可持续更新的主题文档。

**主线目标（唯一不可让步的产品承诺）**：当 DeepSeek 因「历史会话」或「上下文过长」要求新建会话时，用户不需要手动复述前文，程序自动新建会话并注入上下文，接着往下写。

三条支撑性目标：

1. **数据本地自持**：会话、主题文档、凭据全部以文件形式存在用户本机，只有主动提问时才把当前这一轮问题发给模型。
2. **讨论沉淀成文档**：每轮回答后自动更新一份主题文档，同时产出机器可读 `json` 与人类可读 `markdown`。
3. **开箱即用**：静态编译、无运行时依赖、无需 API Key，绑定账号即可用；未绑定时可用本地演示模式熟悉界面。

## 2. 用户场景

| 场景 | 用户处境 | 期望结果 |
|---|---|---|
| S1 会话被迫中断 | 聊到一半被要求「新建会话」，结论与待办都在上一轮 | 无需复述，直接接着问，回答引用上文结论 |
| S2 讨论需要留档 | 长线调研的结论散在聊天框里，无法带走 | 每轮自动更新的主题文档可直接复制或换工具使用 |
| S3 数据要自己保管 | 不愿把聊天记录放在第三方服务器 | 全部数据在本机目录，可整体备份、迁移到新电脑 |
| S4 历史会话要接上 | 网页端历史会话不能再提问 | 同步导入后在本机接着聊，不受网页端会话策略限制 |
| S5 讨论要变成稿件 | 想基于会话产出可发布文章 | 稿件工作台可从会话生成、拆分、改稿、排期、导出 |

## 3. 功能需求

### 3.1 SESSION 会话续写（主线能力）

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-SESSION-01 | 每一轮问答都写入本机会话记录，按所有者隔离、按分片存储 | 提问后 `sessions/<owner>/<id>/` 下新增分片，重启程序后该会话仍可完整读取 | `FLOWS.md#一次提问` · `SessionStore.Append` |
| FR-SESSION-02 | 会话不可用时自动新建会话，首个请求注入「最近 5 轮问答（5 user + 5 assistant）+ 当前问题」继续回答；总字符超 6000 时按轮降级 5→4→3→2→1，整轮保留不切断单轮 | 制造「历史会话不可提问」场景后提问，能继续得到回答且引用上文结论；超长历史降级后注入条数依次为 8/6/4/2 条，不存在半轮 | `FLOWS.md#3-deepseek-补全含续写` · `buildSeedPrompt`、`trimHistory` |
| FR-SESSION-03 | 上下文窗口固定取最近 40 条消息，不随会话长度增长 | 长会话提问时传给模型的上下文条数恒为 40 | `MODULES.md#4-chat` · `contextMessageWindow` |
| FR-SESSION-04 | 会话列表支持分页加载与按时间分组，会话详情支持 `limit` / `before_seq` 分页 | 会话超过一页时首屏只加载首页，滚动可续加载；详情分页不重复、不丢消息 | `API.md#3-会话` · `SessionStore.LoadRange` |
| FR-SESSION-05 | 支持会话标题修改、置顶与删除；删除会话时连带删除其主题文档 | 改名后列表与详情一致；置顶会话排在最前；删除后会话与主题文档都不再出现 | `API.md#3-会话` · `handleSessionTitle`、`handleSessionPin`、`handleSessionDelete` |
| FR-SESSION-06 | 会话按所有者隔离，已有 owner 与请求 owner 不一致时拒绝读写 | 用另一账号请求他人会话返回拒绝，且不产生任何写入 | `FLOWS.md#一次提问` · `ErrForeignOwner` |
| FR-SESSION-07 | 单次回答被长度上限截断时自动续写拉取剩余部分，用户无感知 | 触发截断的长回答能完整落地，末尾无缺失 | `FLOWS.md#3-deepseek-补全含续写` · `resumeTruncatedAnswer` |
| FR-SESSION-08 | 支持流式输出：`stream=true` 时按 `session` / `thinking` / `delta` / `answer` / `done` / `error` 六类事件增量推送；不传则与一次性 JSON 行为完全一致 | 传 `stream=true` 时前端实时追加文本，回答结束即可显示气泡，`done` 事件随即到达，不等待任何归纳 | `API.md#4-聊天` · `streamChat`、`RenderSSE` |

### 3.2 TOPIC 主题归纳与大纲（归纳已移交官方插件）

> 宿主不再生成任何归纳内容，本节需求由官方插件 `note-ai.topic-summary` 侧车承接；宿主只保留主题文档存储、只读端点与特权写回端点。

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-TOPIC-01 | 归纳生成由官方插件完成，宿主不保留归纳逻辑：`go/internal/topic` 包不存在，提问链路无 `digestSession` 调用 | 全仓检索 `internal/topic` 0 命中；`go/internal/chat` 检索 `digestSession`、`topicUpdater` 0 命中；连续提问两轮后 `data/topics/` 不由宿主新增 | `FLOWS.md#一次提问` · `Service.AskStream` |
| FR-TOPIC-02 | 宿主保留主题文档存储与只读能力，插件可读回既有文档 | `GET /plugin-bridge/v1/sessions/{id}/topic` 返回既有文档；跨 owner 返回 404 | `API.md#46-插件管理` · `Bridge.handleSession`、`TopicStore.Load` |
| FR-TOPIC-03 | 官方插件可通过特权端点写回主题文档，非官方插件无写回通道 | 非 official 调用 `PUT /topic` 返回 403；official 写入后 `/topic` 读回一致 | `API.md#46-插件管理` · `Bridge.handleTopicWrite` |
| FR-TOPIC-04 | 主题文档同时保留机器可读 `json` 与人类可读 `markdown`，由宿主统一渲染 | 写入后 `topics/<owner>/` 下 `json` 与 `md` 同步存在且内容一致 | `MODULES.md#9-topic` · `RenderTopicMarkdown`、`TopicStore.Save` |
| FR-TOPIC-05 | 归纳失败或未安装插件不得影响提问：提问链路不等待、不调用插件 | 卸载归纳插件后提问正常返回且耗时不变 | `FLOWS.md#一次提问` · `SessionManager.ask` |
| FR-TOPIC-06 | 归纳时机、分块策略、大纲合并、建议引擎全部由插件自行决定，宿主不持有这些算法 | 检索 `mergeOutlineNodes`、`SuggestionEngine`、`splitDigestChunks` 于 `go/` 0 命中 | `MODULES.md#9-topic` · `TopicDocument` |
| FR-TOPIC-07 | 写回后宿主标记会话列表待刷新，前端轮询感知并更新标题与摘要，无需用户切页 | 写回后前端在下一轮轮询内刷新列表 | `API.md#4-聊天` · `handleComposerPending`、`ComposerHub.MarkSessionsDirty` |

### 3.3 ARTICLE 稿件工作台（已移交插件）

> 宿主不再内置稿件业务，本节需求由插件 `note-ai.article-workspace` 侧车承接，宿主只提供会话读取与 LLM 能力。

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-ARTICLE-01 | 可从指定会话归纳生成稿件，含段落结构与标题 | 选一个会话生成稿件后，稿件段落按讨论顺序覆盖主要结论 | `MODULES.md#95-article` |
| FR-ARTICLE-02 | 支持单会话拆分为多篇稿件，按标题区分 | 对同一会话连续生成两篇不同标题稿件，两篇互不覆盖 | `MODULES.md#95-article` |
| FR-ARTICLE-03 | 支持单段落正文更新，不影响其他段落 | 只改第 N 段后，其余段落内容逐字节不变 | `MODULES.md#95-article` |
| FR-ARTICLE-04 | 支持排期字段（渠道 / 时间 / 状态）更新与发布标记 | 设置渠道与时间后重开稿件，排期信息完整保留；标记发布后状态为已发布 | `MODULES.md#95-article` |
| FR-ARTICLE-05 | 支持改稿子会话，可按全文或按段落给指令重写 | 按段落改稿后仅该段变化；按全文改稿后全文重写且段落数不丢 | `MODULES.md#95-article` |
| FR-ARTICLE-06 | 支持导出 Markdown 正文 | 导出的 Markdown 与稿件段落内容一致，可直接复制使用 | `MODULES.md#95-article` |
| FR-ARTICLE-07 | 稿件读写只落在稿件目录，不改动会话与主题文档 | 生成、改稿、删除稿件后，会话与主题文档内容不变 | `MODULES.md#95-article` |

### 3.4 PLUGIN 插件系统

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-PLUGIN-01 | 提供三种安装入口（插件中心 / 地址 / 上传文件），并长期记录来源与信任标记；插件中心地址强制 HTTPS，仅回环地址放行明文，非法地址降级为「未配置中心」 | 三种入口各装一次均成功；列表能区分 `verified` 与 `unverified`；配置非回环 `http://` 中心地址时目录接口返回 503 | `FLOWS.md#8-插件安装三种来源` · `Registry.Install`、`API.SetPluginCenter` |
| FR-PLUGIN-02 | 插件中心安装必须校验安装包 SHA-256 与目录条目 ed25519 签名，且包内清单的 `id` / `version` / `permissions` 必须与目录条目一致；摘要缺失、签名缺失或验签失败、公钥未内置、清单与条目不符，任一情况即拒绝安装，不降级 | 构造无摘要 / 无签名 / 被篡改摘要 / 公钥为空的中心条目，安装均被拒绝且给出明确原因；构造条目 id 与包内清单 id 不符，安装被拒绝 | `FLOWS.md#8-插件安装三种来源` · `verifyArchiveDigest`、`verifyCatalogSignature`、`verifyCatalogMatch` |
| FR-PLUGIN-03 | 插件包与插件工作区分离：升级只替换包，用户设置、授权与数据不丢 | 安装→改设置→升级同 id 新包，设置与授权仍在 | `FLOWS.md#8-插件安装三种来源` · `PluginWorkspaceDir` |
| FR-PLUGIN-04 | 安装解压时逐条校验路径，拒绝 `..` 与包外软链，防路径穿越 | 构造含 `../` 的恶意包，安装失败且宿主目录无任何写入 | `MODULES.md#96-plugin` · `Registry.Install` |
| FR-PLUGIN-05 | 侧车进程启动后做健康检查，崩溃按指数退避重启，连续多次失败自动停用 | 杀掉侧车进程后自动重启；连续失败达阈值后插件标记为停用 | `FLOWS.md#9-插件侧车启动与沙箱` · `Supervisor.Start` |
| FR-PLUGIN-06 | 插件进程读不到宿主数据目录、写不了宿主目录，只能读写自身工作区（macOS 用沙箱策略） | 在插件内尝试读宿主数据目录被拒绝；读写自身工作区正常 | `FLOWS.md#9-插件侧车启动与沙箱` · `buildSandboxCommand` |
| FR-PLUGIN-07 | 插件调用宿主能力必须带绑定 token，owner 一律取自安装态，请求头 owner 不一致直接拒绝 | 伪造 owner 请求头调用网关返回拒绝；token 与 id 不匹配亦拒绝 | `FLOWS.md#10-插件调用宿主能力网关鉴权` · `Bridge.authorize` |
| FR-PLUGIN-08 | 插件代调用模型时密钥由宿主持有，插件侧不接触任何密钥 | 插件上下文与响应中均不出现密钥字段 | `FLOWS.md#10-插件调用宿主能力网关鉴权` · `handleLLMComplete` |
| FR-PLUGIN-09 | 清单校验包含 schema、权限白名单、挂载点类型与版本下限，版本比较按语义化版本 | 低于版本下限的插件安装被拒绝；越权权限声明被拒绝 | `MODULES.md#96-plugin` · `Manifest`、`CompareVersions` |
| FR-PLUGIN-10 | 三种挂载点各有明确的前端承载方式：`side-nav` 注入左侧导航并复用宿主文档，`panel` 由右侧伪浏览器承载于隔离 iframe，`command` 仅登记命令入口、暂不渲染界面；未声明 `mount` 的视图按 `side-nav` 处理 | 同一插件包分别声明三种挂载点后，`side-nav` 视图出现在左侧导航、`panel` 视图出现在右侧面板、`command` 视图不出现在任何界面 | `MODULES.md#96-plugin` · `MountSideNav`、`MountPanel`、`MountCommand` |
| FR-PLUGIN-11 | 宿主能力白名单按端点授权：`supportedPermissions` 中每一项权限都必须在 `/plugin-bridge/v1` 有对应端点并被权限校验，不允许「可勾选但无端点」的空权限；特权能力（当前仅 `topics.write`）按「插件 + 能力」粒度生效——只有编译期白名单为该插件明确列出的特权能力才可申请，且来源须为 `verified`；非官方插件或声明白名单外特权能力的包直接拒装 | 声明未实现权限的清单安装失败；已授权插件调未授予权限的端点返回 403 且提示缺失权限名；非官方插件声明 `topics.write` 安装被拒；官方插件声明白名单外特权能力安装被拒 | `API.md#46-插件管理` · `supportedPermissions`、`Bridge.requirePermission`、`TrustOfficial`、`verifyPrivilegedDeclarations`、`stripPrivilegedFor` |
| FR-PLUGIN-12 | 插件中心按插件逐项展示可授权能力（中文名 + 风险等级 + 说明），安装时默认全部不授权，撤销即时生效，授权变更与能力调用均留审计记录且可查看 | 安装后确认弹窗中所有权限默认不勾选；撤销后运行中侧车下次请求即 403；详情弹窗能看到授予 / 撤销记录与各权限调用次数 | `MODULES.md#96-plugin` · `pluginPermissionsForm`、`AuditLog.Record`、`API.handleAudit` |
| FR-PLUGIN-13 | 插件可把提示词写入用户输入框（`chat.composer`）：面板内走 RPC `composer.insert`，面板关闭时走 `POST /plugin-bridge/v1/composer/insert`，两条通道共用同一队列；插件无法读取输入框内容，是否发送由用户决定 | 授权插件插入文本后输入框出现内容与来源行；未授权返回 403；插件读不到输入框内容 | `API.md#46-插件管理` · `ComposerHub.Enqueue`、`Bridge.handleComposerInsert`、`handleComposerPending` |

### 3.5 ACCOUNT 账号、登录与历史同步

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-ACCOUNT-01 | 提供注册 / 登录 / 登出，除公开路径外所有接口需登录态 | 未登录访问会话接口返回未授权；登录后可正常读写 | `API.md#鉴权约定` · `requireLogin`、`isPublicPath` |
| FR-ACCOUNT-02 | 浏览器登录抓取凭据做成后台任务，接口立即返回 202 + 任务号，前端轮询进度 | 发起登录后立即拿到任务号，轮询可看到进度与最终结果 | `FLOWS.md#4-浏览器登录抓凭据` · `jobManager` |
| FR-ACCOUNT-03 | 账号凭据只存本机，权限仅本人可读 | 数据目录中凭据文件权限非全局可读；接口返回凭据为脱敏形态 | `MODULES.md#5-deepseek` · `CredentialStore` |
| FR-ACCOUNT-04 | 授权失效单独识别为「可重新绑定」状态，前端直接引导重绑，不暴露原始协议报文 | 凭据失效后提问返回可重绑错误码，前端弹重绑确认框 | `FLOWS.md#一次提问` · `deepseek_auth_required` |
| FR-ACCOUNT-05 | 历史同步导入支持归并去重、跳过已导入、`force` 覆盖重拉；导入只写消息与标题，不再生成主题文档 | 同步后历史会话出现在列表；再次同步不产生重复；`force` 能重新拉取；导入后 `data/topics/` 无新增 | `FLOWS.md#5-历史同步导入` · `Importer.Sync` |
| FR-ACCOUNT-06 | 支持单用户模式，跳过注册限制 | 开启单用户模式后无需注册限制即可使用 | `CONFIG.md#环境变量` · `NOTE_AI_SINGLE_USER` |

### 3.6 LLM 模型与演示模式

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-LLM-01 | 左侧对话固定走 DeepSeek 网页端链路，**不存在付费 API 兜底**；凭据缺失时直接报错并引导重绑 | 清空凭据后提问返回明确错误码，不发生任何付费接口调用 | `FLOWS.md#一次提问` · `ErrNoDeepSeekCredentials` |
| FR-LLM-02 | 右侧主题归纳、文章生成与改稿走 OpenAI 兼容接口，与左侧链路硬隔离 | 左侧对话不受 `LLM_*` 配置影响；右侧归纳可单独配置模型 | `MODULES.md#7-llm` · `OpenAICompatibleClient` |
| FR-LLM-03 | 输出被 `finish_reason=length` 截断时自动翻倍最大输出 tokens 重试，最多 3 次、封顶 16384 | 构造截断响应时能看到重试发生，最终输出完整 | `MODULES.md#7-llm` · `nextMaxTokens`、`finishReasonTruncated` |
| FR-LLM-04 | 无凭据、无网络时可用本地演示回答熟悉界面，且明确标识为演示内容 | 未绑定账号时可正常问答，界面标明演示模式 | `MODULES.md#7-llm` · `DemoClient` |
| FR-LLM-05 | 思考与联网开关默认关闭，开启后分别走思考增量事件与联网请求字段，不污染正文 | 默认提问无思考事件；开启思考后出现可折叠思考块且正文不含推理文本 | `FLOWS.md#一次提问` · `chatOptionsFromPayload` |
| FR-LLM-06 | 提供 OpenAI Responses API 兼容入口，支持流式；Bearer 密钥留空即不校验 | 不带密钥调用兼容接口在密钥留空时成功；设置密钥后无密钥调用被拒绝 | `API.md#4-聊天` · `responsesAuthorized`、`BuildResponseID` |

### 3.7 DATA 数据存储与迁移

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-DATA-01 | 数据目录带格式版本标记；检测到旧格式时拒绝启动并提示先迁移，**不做自动升级** | 用旧格式数据目录启动，程序拒绝启动并输出迁移提示 | `FLOWS.md#1-启动流程` · `EnsureCurrent`、`CurrentSchema` |
| FR-DATA-02 | 提供独立迁移工具，支持只读预演、正式迁移、归档清理三档；原始文件只归档不删除 | `-dry-run` 输出待迁移清单且不改动文件；正式迁移后原始文件出现在 `_legacy` | `FLOWS.md#6-数据格式迁移` · `note-ai-migrate` |
| FR-DATA-03 | 磁盘布局名以数据格式模块为唯一事实来源，其他模块不得重复写字面量 | 全仓检索布局名只在该模块定义处出现常量定义 | `MODULES.md#10-dataformat` · `SessionsDirName`、`TopicsDirName` |
| FR-DATA-04 | 整个数据目录可整体备份与迁移到新电脑，换机后历史与文档完整可用 | 复制数据目录到新位置后启动，会话列表与主题文档完整 | `CONFIG.md#数据目录选择` · `defaultDataDir` |
| FR-DATA-05 | 所有磁盘路径经统一校验防目录穿越 | 构造含 `../` 的会话 id 请求被拒绝 | `MODULES.md#8-store` · `ValidateSessionID` |
| FR-DATA-06 | 除主动提问外不上传任何数据；归纳与稿件均在本机落盘 | 断网后已存数据可正常浏览；无后台静默上传行为 | `README.md#注意事项` · `SessionStore`、`TopicStore` |

### 3.8 RUNTIME 服务启动、打包与更新

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-RUNTIME-01 | 静态编译，无运行时依赖，下载即可运行 | 在无 Go / 无 Node 的机器上直接运行安装包成功 | `README.md#下载` · `go/build.sh` |
| FR-RUNTIME-02 | 默认监听 8000，被占用时在后 20 个端口内顺延，全部占用则回退系统随机空闲端口 | 先占 8000 再启动，程序自动落到 8001 并在日志打印实际端口 | `CONFIG.md#端口` · `listen` |
| FR-RUNTIME-03 | macOS `.app` 采用启动器 + 守护进程双层结构：启动器拉起后台服务后退出，用文件锁防止并发双击产生多实例 | 连续双击图标两次，只有一个服务实例存活 | `FLOWS.md#1-启动流程` · `runLauncher`、`acquireDaemonLock` |
| FR-RUNTIME-04 | macOS 应用不显示 Dock 图标，退出通过结束进程或活动监视器完成 | 启动后 Dock 无图标；结束进程后服务退出 | `project_rules.md#注意事项` · `LSUIElement` |
| FR-RUNTIME-05 | 启动后自动打开浏览器指向实际端口；已有实例时只打开浏览器不再起新服务 | 启动后浏览器自动打开且地址端口与实际监听一致 | `FLOWS.md#1-启动流程` · `openInBrowser`、`findRunningInstance` |
| FR-RUNTIME-06 | 版本检查结果缓存到数据目录，避免每次打开页面都请求远端 | 连续刷新页面时远端请求只发生一次（缓存期内） | `FLOWS.md#7-版本检查` · `Checker.Status` |
| FR-RUNTIME-07 | 运行日志写入数据目录日志文件，启动失败时最后几行能定位原因 | 制造端口全占用场景，日志末行给出可读原因 | `CONFIG.md#数据目录布局` · `redirectLog` |
| FR-RUNTIME-08 | 提供 macOS / Windows / Linux 三系统共 8 种安装包，每个版本附校验和清单 | 发布产物数量与清单一致，校验和可验证 | `project_rules.md#项目概览` · `release.sh` |

### 3.9 UI 前端界面

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-UI-01 | 主界面为左会话列表 + 右插件伪浏览器双栏；右侧常驻显示标签条、地址栏与视口，不再由宿主渲染主题文档 | 登录后右侧始终为伪浏览器外壳；左侧会话列表与对话区布局不受影响 | `MODULES.md#3-web-层` · `boot`、`syncPluginPanel` |
| FR-UI-02 | 流式回答实时追加并渲染 Markdown；思考过程折叠展示，不与正文混排 | 长回答逐字出现；开启思考时出现独立可折叠块 | `FLOWS.md#一次提问` · `resolveSession`、`apiFetch` |
| FR-UI-03 | 归纳文档改由插件承载，宿主内不再提供大纲树面板；插件经 `NoteAI.host.api.fetch` 自取数据渲染 | 宿主页面不存在归纳文档面板元素；装载归纳类插件后其视图可正常显示归纳内容 | `MODULES.md#96-plugin` · `pluginViewsForPanel` |
| FR-UI-04 | 提供稿件工作台：生成、拆分、段落编辑、排期、改稿、导出（已移交插件 `note-ai.article-workspace`，宿主不再内置） | 在工作台内完成一次生成到导出的完整流程 | `MODULES.md#95-article` |
| FR-UI-05 | 提供插件管理界面：列表、三种安装入口、启停、设置、授权、卸载；未验证来源常驻告警标签 | 三种入口均可在界面完成；`unverified` 插件显示告警标签 | `MODULES.md#96-plugin` · `API.Register` |
| FR-UI-06 | 界面在窄屏下按断点自适应，核心操作不丢失；中间对话区在任何窗口宽度下都不低于 575px 最小宽度（窄于该值时按窗口宽度收缩），`≤920px` 断点下隐藏问题导航、`padding-right` 归零的既有规则不变 | 窗口宽度缩小到移动端宽度后，会话列表与输入区仍可操作；窗口 ≥575px 时 `.main-column` 宽度 ≥575px | `MODULES.md#3-web-层` · `responsive.css`、`--chat-main-min-width` |
| FR-UI-07 | 右侧伪浏览器外壳承载 `mount: "panel"` 的插件视图：多标签页（标题 + 关闭 + 切换）、可拖拽分隔条（首次打开默认取最小宽度 360px，可拖拽至 72vw，且不得挤压中间对话区 575px 最小宽度；窗口不足时面板可低于 360px）、`plugin://<插件id>/<视图id>` 地址栏、收起态 rail 圆点导航、刷新按钮；视图运行在 `sandbox="allow-scripts"` 的隔离 iframe 内，宿主能力经 `postMessage` RPC 按权限开放；「插件中心」为固定首页签，不可关闭且始终置顶，并提供「模型配置」入口 | 安装含 `mount: "panel"` 视图的插件并授权后，右侧出现该页签并可拖拽改宽、切换/关闭页签、收起后点圆点恢复；首次打开面板宽度为 360px；拖到最左时中间区停在 575px 不再变窄；iframe 内可渲染视图且能通过桥取到会话数据；插件中心页签始终位于第一位、无关闭按钮，且可打开模型配置弹窗 | `MODULES.md#3-web-层` · `syncPluginPanel`、`openPanelTab`、`renderPanelFrame`、`bindPluginResizer`、`ensurePinnedPanelTab` |

### 3.10 UI 界面区域登记（区域所有权）

本节是 `FR-UI-*` 的区域**索引**：**界面被切成哪几块、每块叫什么、锚点在哪、契约文件在哪**。各区域的元素清单已下沉到 `requirements/regions/` 下的独立契约，本节不再重复，避免「一处改动同步三份清单」。

> 事实来源优先级：`requirements/regions/*.md`（元素清单）＞ 本节（区域索引与称呼）＞ `project_rules.md` 区域节（纪律）。三处的区域称呼、DOM 锚点、「明确不包含」结论必须一致（`R-REGION-1`）。任何未登记的元素不属于任何区域，改动它即视为越界。

#### 区域索引

| 区域 | 唯一称呼 | DOM 锚点 | 归属片段文件 | 契约文件 | 禁用别名 |
|---|---|---|---|---|---|
| 常驻区 1 | 左侧栏 | `aside.sidebar` | `partials/sidebar.html` | [regions/sidebar.md](regions/sidebar.md) | 侧边栏、左侧菜单、左栏、左侧导航、导航栏 |
| 常驻区 2 | 中间列 | `.main-column` | `partials/main-column.html`（组合 `view-chat` / `view-works` / `view-article`） | [regions/main-column.md](regions/main-column.md) | 主区、中间区 |
| 常驻区 3 | 右侧插件面板 | `#plugin-browser` | `partials/plugin-panel.html` | [regions/plugin-panel.md](regions/plugin-panel.md) | 右侧栏、右栏、伪浏览器 |
| 浮层区 | 全局浮层区 | `#auth-shell` + 各模态框 / 菜单 / `#toast` / `#plugin-view-host` | `partials/overlays.html` | [regions/overlays.md](regions/overlays.md) | 弹窗层、遮罩层 |
| 骨架件 | 分隔条 | `#plugin-resizer` | `index.html` 骨架（不属任何片段） | [regions/main-column.md](regions/main-column.md) 末节 | 拖拽条、分割线 |

#### 页面骨架与片段组合

`index.html` 只保留 `<head>`、`<body>`、区域占位与脚本；四个区域内容由 `{{template}}` 引入：

```
index.html（骨架）
├── {{template "overlays" .}}       → partials/overlays.html
└── #app-shell
    ├── {{template "sidebar" .}}    → partials/sidebar.html
    └── .main-stack
        ├── {{template "main-column" .}}  → partials/main-column.html
        │   ├── view-chat    → partials/view-chat.html
        │   ├── view-works   → partials/view-works.html
        │   └── view-article → partials/view-article.html
        ├── #plugin-resizer（骨架内，无片段）
        └── {{template "plugin-panel" .}} → partials/plugin-panel.html
```

模板组合由 `serveEmbedded` → `renderPage` → `template.ParseFS` 完成；`-dev` 模式下每次请求重新解析磁盘片段，改片段刷新即生效。

#### 区域需求

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-UI-08 | 界面按「三个常驻区 + 一个浮层区 + 一个骨架件」登记，每个区域有唯一称呼、DOM 锚点、归属片段文件与「包含 / 明确不包含」清单（元素清单见 `requirements/regions/` 对应契约）；需求与代码注释中出现禁用别名视为表述不合规 | 本节区域索引与 `requirements/regions/` 4 份契约、`project_rules.md` 区域节的区域称呼与 DOM 锚点一致；4 份契约六项字段完整（归属片段文件 / 唯一称呼与禁用别名 / DOM 锚点 / 包含元素 / 明确不包含 / 验收断言）；契约内验收断言全部通过；全文检索禁用别名 0 命中 | `MODULES.md#3-web-层` · `boot`、`switchView`、`serveEmbedded` |
| FR-UI-09 | 左侧栏**不含**视图切换导航 `#side-nav`（含「会话 / 稿件与计划 / 插件市场」按钮与 `#nav-talk-count` / `#nav-work-count` / `#nav-plugin-count` 计数）；稿件与计划、稿件均由插件中心统一提供，不再占用左侧栏；该导航的删除依据为用户 2026-12-11 指令「并不是页面上不可见，而是该nav区域的代码删掉」与 2026-12-13 指令「左侧菜单的导航区域去掉」 | `partials/sidebar.html` 全文检索 `side-nav` 与 `nav-talk-count` / `nav-work-count` / `nav-plugin-count` 均 0 命中；`state.js` 不再缓存 `sideNav` / `navTalkCount` / `navWorkCount`；`core.js` / `articles.js` / `sessions.js` 中 `sideNav` 相关引用 0 命中；页面可正常切换对话 / 稿件 / 文章三视图 | `MODULES.md#3-web-层` · `boot`、`switchView`、`renderPluginNav` |

> **已实现（2026-12-13，`RQ-20261213-01`~`RQ-20261213-08`）**：`#side-nav` 已从 `go/internal/web/partials/sidebar.html` 删除，`state.js` / `core.js` / `articles.js` / `sessions.js` 的相关引用同步清除；`renderPluginNav` 改为空实现，`mount: "side-nav"` 插件入口统一改由插件中心卡片的「打开」按钮进入 `#plugin-view-host`。事故 `INC-20261211-01` 的删除待办就此结清。

## 4. 非功能需求

| 编号 | 需求 | 验收标准 | 实现锚点 |
|---|---|---|---|
| FR-NFR-01 | 本地优先：除主动提问外，任何数据不出本机 | 断网浏览已存数据全部可用 | `README.md#注意事项` · `SessionStore` |
| FR-NFR-02 | 插件隔离：插件进程读不到宿主数据目录 | 沙箱专项测试通过 | `MODULES.md#96-plugin` · `sandbox_darwin_test.go` |
| FR-NFR-03 | 跨平台：macOS 11+ / Windows 10+ / 主流 Linux | 三平台安装包均可启动并完成一次提问 | `README.md#下载` · `go/build.sh` |
| FR-NFR-04 | 单文件不超过 800 行，接近上限即按职责拆分；**`docs/` 下的原型稿不受此约束**（不参与构建，仅作参考） | 全仓源码文件行数检查无超限（`docs/` 除外） | `project_rules.md#代码规模与拆分` · `kb_sync.py` |
| FR-NFR-05 | 性能阈值：本地会话列表 1000 条内首屏渲染 < 500ms；单次提问首字延迟 < 3s（不含模型思考与网络耗时） | 造 1000 条会话数据，首屏可见 < 500ms；提问后首个 `delta` 事件到达 < 3s | `MODULES.md#3-web-层` · `handleSessions`、`streamChat` |

## 5. 明确不做

| 编号 | 不做的事 | 理由 |
|---|---|---|
| FR-NONE-01 | 不提供付费 API 兜底来替代 DeepSeek 网页端对话 | 产品承诺是「用你自己的账号续写」，引入付费兜底会改变成本模型与定位 |
| FR-NONE-02 | 宿主不内置任何插件业务功能，插件逻辑全部在插件自身项目里 | 宿主只做运行时与能力网关，避免变成功能堆砌的单体 |
| FR-NONE-03 | 不做自动升级数据格式 | 自动迁移出错会静默损坏数据，宁可要求用户显式执行迁移 |
| FR-NONE-04 | 不做云端同步与多端账号体系 | 定位是本地优先，云同步会与「数据不出本机」冲突 |
| FR-NONE-05 | 不打包成 Docker / 容器形态 | 目标用户是桌面使用者，容器形态不解决其问题 |
| FR-NONE-06 | 不逆向 DeepSeek 登录接口，只用浏览器凭证 | 降低封禁风险，并让用户可见地完成登录 |

## 6. 验收清单（整体交付前必跑）

| 项 | 命令 / 动作 | 通过标准 |
|---|---|---|
| 单元测试 | `cd go && go test ./...` | 全部通过 |
| 知识库一致性 | `python3 tools/kb_sync.py --verify` | 0 断链 |
| 需求文档一致性 | `python3 tools/kb_sync.py --verify-requirements` | 0 处问题 |
| 插件前端回归 | `python3 tools/e2e_plugin_ui.py` | 全部用例通过 |
| 主线场景 | 人为制造会话失效后提问 | 无需复述即可续写（FR-SESSION-02） |
| 数据迁移 | `-dry-run` 后正式迁移 | 原始文件归档、数据可读（FR-DATA-02） |
| 插件沙箱 | 沙箱专项测试 | 插件读不到宿主数据（FR-PLUGIN-06） |

## 7. 变更记录

| 日期 | 变更点 | 依据 | 原因 |
| --- | --- | --- | --- |
| 2026-12-11 | 建立基线，覆盖 9 个能力域共 63 条功能需求 + 5 条非功能需求 + 6 条明确不做 | — | 首次建立项目需求基线 |
| 2026-12-11 | 补 `FR-PLUGIN-10`（三种挂载点的前端承载方式）与 `FR-UI-07`（右侧伪浏览器外壳），功能需求增至 65 条 | — | 旧版 `docs/需求文档.md` 的 FR-G11（P1「插件中心与右侧伪浏览器外壳未完成」）未被本基线承接，导致右侧面板无对应需求条目，属基线腐化，按「变更时更新原文档并标出变更点」补录 |
| 2026-12-11 | 用户确认基线；补全 FR-NFR-05 性能阈值、明确 FR-NFR-04 对 `docs/` 的豁免 | — | 用户拍板：性能用建议值，`docs/` 不受 800 行约束 |
| 2026-12-11 | 落地自动化校验：新增 `tools/kb_sync.py --verify-requirements`（实现拆至 `tools/req_check.py`），校验编号/验收标准/锚点/索引/交付核对 | — | 让「需求落地」由人工纪律转为可执行检查，避免需求文档写错却无人发现 |
| 2026-12-11 | 改写 `FR-UI-01` / `FR-UI-03`（右侧改为插件伪浏览器、归纳文档由插件承载），并在 `FR-UI-07` 追加「插件中心固定首页签」 | `RQ-20261211-01`（`20261211-right-panel-browser.md`） | 按原型 `docs/prototype-plugin-browser.html` 把右侧栏整体改为伪浏览器，主题文档面板下线、归纳改以插件形式接入，属修改既有行为，按 N8 回写基线 |
| 2026-12-12 | 改写 `FR-UI-06`（补「中间对话区最小宽度 575px」约束）与 `FR-UI-07`（拖拽上限新增「不得挤压中间区 575px」，窗口不足时面板可低于 360px） | `RQ-20261212-01`、`RQ-20261212-02`（`20261212-chat-main-min-width.md`） | 中间对话区原无最小宽度约束会被无限挤压、`.chat-main` 右侧留白固定 48px 不随宽度收缩，属修改既有行为，按 N8 回写基线 |
| 2026-12-12 | 新增 `3.10 UI 界面区域登记` 与 `FR-UI-08`（五区域唯一称呼与包含/不包含清单）、`FR-UI-09`（左侧栏不含 `#side-nav`），功能需求增至 67 条；变更记录表新增「依据」列 | 用户 2026-12-12 指令原文：「补充至project_rules.md，对于现在项目的现况重新确认基线。每个区域都要有明确的边界和称呼，这样我们在后续的处理的时候，就不会产生歧义」 | 基线此前对左侧栏构成沉默，`#side-nav` 删除与恢复均不违反任何需求条目，导致用户 2026-12-11 的删除指令「并不是页面上不可见，而是该nav区域的代码删掉」被后续改动反向覆盖；按「区域所有权必须显式」补登记，并按「变更记录必须有依据列」补列 |
| 2026-12-12 | 新增 `logs/incidents/` 事故记录制度并归档 `INC-20261211-01`；新增版本化求证机制 `R-TRACE-1`~`7` 与私有实现分离机制 `R-PRIV-1`~`8`；`.gitignore` 增 `private/`、`plugins-private/` | 用户 2026-12-12 指令原文：「将这次的事情完整的经过都作为事故记录下来。还有，遇到这种情况，我不可能每次都翻阅trae日志来求证，需求文档也被改了，我该怎么做呢？如果提交上去git，〔涉及插件私有实现的部分已脱敏〕，我要怎么搞」 | 需求文档当时处于「已 add 未 commit」状态，无 diff 无回滚点，取证只能翻 Trae 日志；插件私有实现又无法整仓公开提交，两条诉求叠加会导致文档长期不版本化 |
| 2026-12-13 | 改写 `FR-UI-07`：初始宽度明确为「首次打开默认取最小宽度 360px」，并在插件中心固定页签描述中补充「提供模型配置入口」 | `RQ-20261213-10`、`RQ-20261213-11`（`20261213-panel-default-width-and-llm-config-entry.md`） | 面板初始宽度由 580px 改为 360px、模型配置按钮由对话区头部迁至账号菜单与插件中心，均属修改既有行为，按 N8 回写基线 |

> 「依据」列按 `project_rules.md#界面区域边界与称呼区域所有权登记` 第四节的硬规则填写：只能填 `RQ-*` 编号，或带日期的用户指令原文；`—` 表示该行早于该规则生效，保留可追溯性，不回填。

## 8. 确认结论

- [x] **性能阈值**：采纳建议值 —— 本地会话列表 1000 条内首屏渲染 < 500ms；单次提问首字延迟 < 3s（不含模型思考与网络耗时）。已写入 FR-NFR-05。
- [x] **FR-NFR-04 的适用边界**：`docs/` 下原型稿**不受** 800 行约束（不参与构建，仅作参考）。已写入 FR-NFR-04。
- [x] **UI 锚点精度**：接受先以模块级 + 函数级符号建立基线，后续补齐更细锚点。
- [x] **需求条数**：65 条功能需求粒度接受，暂不合并或拆细。
- [x] 需求理解正确（用户于 2026-12-11 确认）