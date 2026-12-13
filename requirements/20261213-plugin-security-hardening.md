# 需求：插件中心与官方身份的四处安全缺口修复（P0–P3）

> 状态：已完成
> 提出时间：2026-12-13
> 完成时间：2026-12-14
> 依据：用户 2026-12-13 指令「我觉得P0~P3都做，插件方还没发版，还能修改。我们不要再有漏的地方了」
> 关联：`requirements/20261213-plugin-host-api-exposure.md`（同一链路的授权与网关）、`docs/官方插件接入要求.md`（宿主内部策略，不入库）

## 1. 目标

把已排查出的四处安全缺口全部补上：插件中心安装的「包内清单 id 与目录条目 id 不一致」、插件中心地址未强制 HTTPS、中心目录无签名导致「中心被篡改即可投毒」、官方白名单的特权能力未按插件粒度生效。判定达成：四条需求各自的反向用例被构造出来时安装/调用被拒绝，且现有中心安装与官方归纳插件的正常路径不受影响。

## 2. 需求清单

| 编号 | 需求 | 验收标准 | 实现锚点（知识库文档 + 符号名，禁止写行号） |
|---|---|---|---|
| RQ-20261213-01 | 中心安装必须校验「包内清单 id == 目录条目 id」：`InstallOptions` 增加期望 ID，`Registry.Install` 解析清单后比对，不符返回专用错误并拒绝安装 | 构造目录条目 `id=note-ai.alpha`、包内 `plugin.json` 的 `id=note-ai.beta`，中心安装返回非 2xx，且 `Registry.Get("note-ai.alpha")` / `Registry.Get("note-ai.beta")` 均为「未安装」 | `FLOWS.md#8-插件安装三种来源` · `Registry.Install`、`InstallOptions.ExpectedID` |
| RQ-20261213-02 | 插件中心地址强制 HTTPS，仅 `localhost` / `127.0.0.1` / `::1` 放行 `http`；非法地址在设置阶段即被拒绝，宿主降级为「未配置中心」而不是带着不安全地址继续跑 | `SetPluginCenter("http://plugins.example.com")` 返回错误且 `centerURL` 为空，随后 `/api/plugin-center/catalog` 返回 503；`SetPluginCenter("https://plugins.example.com")` 与 `http://127.0.0.1:PORT` 正常接受 | `FLOWS.md#8-插件安装三种来源` · `API.SetPluginCenter`、`validateCenterURL` |
| RQ-20261213-03 | 中心目录条目必须带 ed25519 签名，宿主用内置公钥验签；签名覆盖 `id` / `version` / `download_sha256` / `min_host_version`。验签失败、缺签名、公钥未内置三种情况一律拒绝中心安装，不降级 | 篡改目录条目的 `download_sha256` 后重算不了签名，安装被拒绝；删掉 `signature` 字段同样被拒绝；公钥为空时中心安装全部拒绝 | `FLOWS.md#8-插件安装三种来源` · `catalogSignaturePayload`、`verifyCatalogSignature` |
| RQ-20261213-04 | 官方白名单的 value 真正生效：官方插件只能申请白名单为其列出的特权能力，声明白名单外的特权能力直接拒装；授权阶段也只保留白名单内的特权，非官方插件全部特权一律丢弃 | 官方归纳插件声明 `topics.write` 可正常安装；把它改成声明未在白名单内的特权能力则安装失败；非官方插件勾选 `topics.write` 后 `granted_permissions` 不含该项，调用 `PUT /topic` 返回 403 | `MODULES.md#96-plugin` · `officialPermissions`、`stripPrivilegedFor`、`API.buildPluginView` |

## 3. 范围

- 改哪一层：Go 后端（`go/internal/plugin`、`go/internal/config`、`go/internal/web`）+ 内嵌前端（插件中心授权页置灰逻辑）+ 文档（`docs/PLUGIN_DEVELOPER_GUIDE.md`、`knowledge/`）
- 以哪套实现为准：信任判定唯一事实来源是 `go/internal/plugin/registry.go`；目录条目与验签唯一事实来源是 `go/internal/plugin/api.go` 与新增的目录签名文件；前端只做展示，不做任何信任判定
- 入口在哪：`API.handleInstallFromCenter`（P0/P2/P3）、`API.SetPluginCenter`（P1）、`Registry.Install`（P0/P3）、`plugins-market.js` 的授权勾选渲染（P3）
- 允许改动的文件清单（超出即违规，需先改需求并确认）：
  - `requirements/20261213-plugin-security-hardening.md`（本文档）
  - `requirements/README.md`（索引补一行）
  - `go/internal/plugin/registry.go`
  - `go/internal/plugin/api.go`
  - `go/internal/plugin/catalog.go`（新增，目录条目签名规范化与验签）
  - `go/internal/config/config.go`
  - `go/internal/web/server.go`
  - `go/internal/web/assets/js/plugins-market.js`
  - `go/internal/plugin/plugin_test.go`
  - `docs/PLUGIN_DEVELOPER_GUIDE.md`
  - `knowledge/API.md`、`knowledge/FLOWS.md`、`knowledge/MODULES.md`

## 4. 不做什么

- 不做插件包内容的额外签名（包完整性由 `download_sha256` 绑定，签名字段已把摘要纳入签名范围）
- 不引入证书链 / 时间戳 / 吊销列表，公钥为编译期内置的单把 ed25519 公钥
- 不改网关鉴权模型、不改 `sessions.*` 端点的 owner 规则
- 不改插件侧车沙箱策略
- 不做插件中心的部署与服务端实现（属插件方交付物）
- 不重构安装流程的既有结构，只在现有函数内增加校验点

## 5. 验收方式

- 命令：`cd go && go build ./... && go vet ./... && go test ./...`
- 人工检查点：插件中心地址填 `http://` 非回环地址时前端提示「插件中心地址必须使用 HTTPS」，且目录页显示未配置；官方归纳插件授权页只出现 `topics.write` 可勾选的特权项
- 知识库校验：`python3 tools/kb_sync.py --verify` 必须 0 断链；`python3 tools/kb_sync.py --check` 必须无漂移

## 6. 反向断言（删除 / 移除类需求必填）

无（四条需求均为新增校验点，不删除既有元素或行为）。

## 7. 对基线的影响

- 影响类型：修改既有行为
- 影响的基线需求编号：`FR-PLUGIN-01`（中心安装的信任标记判定收紧）、`FR-PLUGIN-02`（摘要校验外增加签名与清单一致性）、`FR-PLUGIN-11`（特权能力从「全局剔除」收紧为「按插件白名单生效」）
- 是否回写基线：是。三条需求的验收标准需同步补充「包内 id 与目录条目一致」「目录签名验签通过」「特权能力按插件粒度」三个判定条件。

## 8. 待确认项

- [x] P2 签名算法与载荷格式：采用 ed25519，签名载荷为四行文本（`note-ai-plugin-catalog-v1` / `id` / `version` / `download_sha256` / `min_host_version`），`signature` 字段为 base64 编码的签名字节。是否按此格式（插件方需按同一格式生成签名）→ 用户 2026-12-13 确认「按建议来」
- [x] P2 公钥来源：宿主编译期内置一把公钥（默认占位、发版前填入中心公钥），并允许 `NOTE_AI_PLUGIN_CENTER_PUBKEY` 覆盖与测试注入；公钥为空时中心安装一律拒绝（fail closed）。是否接受 fail closed（意味着中心未部署签名能力前，中心安装不可用，只能走上传/地址安装）→ 用户 2026-12-13 确认采纳 fail closed
- [x] P3 越权声明处置：官方插件声明了白名单外的特权能力时直接拒装（推荐，错误更早暴露），而非静默丢弃。是否采纳「拒装」→ 用户 2026-12-13 确认采纳拒装
- [x] P0 是否同时校验「包内 version / permissions 与目录条目一致」（超出 id 一项）；建议一并校验，避免中心展示的权限与实际申请权限不一致 → 用户 2026-12-13 确认同时校验
- [x] 需求理解是否正确（用户确认后此条勾选）→ 用户 2026-12-13 确认「按你建议的来」

## 交付核对（收尾时填写）

| 编号 | 状态 | 证据（符号 / 命令结果 / 人工检查点结论） |
|---|---|---|
| RQ-20261213-01 | 已实现 | `InstallOptions.ExpectedID` + `verifyCatalogMatch`（`registry.go`）；`TestCenterInstallRejectsManifestIDMismatch` PASS，构造 `id=note-ai.alpha` 条目配 `id=note-ai.beta` 包被拒 |
| RQ-20261213-02 | 已实现 | `API.SetPluginCenter` 返回 error + `validateCenterURL` + `isLoopbackHost`（`api.go`）；`TestSetPluginCenterRequiresHTTPS` PASS，`http://plugins.example.com` 被拒且中心降级为空 |
| RQ-20261213-03 | 已实现 | `catalogSignaturePayload` / `parseCatalogPublicKey` / `verifyCatalogSignature`（`catalog.go`）；`TestCenterInstallRejectsTamperedCatalogSignature`、`TestCenterInstallRejectsMissingSignature`、`TestCenterInstallRejectsMissingPublicKey` 三条均 PASS |
| RQ-20261213-04 | 已实现 | `officialPlugins` value 参与校验 + `verifyPrivilegedDeclarations` + `stripPrivilegedFor`（`registry.go`）+ `buildPluginView` 返回 `privileged_permissions`（`api.go`）；`TestOfficialPluginCannotDeclareUnlistedPrivilegedPermission`、`TestNonOfficialPluginCannotDeclarePrivilegedPermission`、`TestBridgeTopicWriteRequiresOfficialIdentity` 均 PASS |

验收命令结果：`cd go && go build ./... && go vet ./... && go test ./...` 全部通过（exit 0，`noteai/internal/plugin` ok）；`python3 tools/kb_sync.py --update && --verify` 通过，121 个源文件、12 份文档、0 断链。

## 变更记录

| 日期 | 变更点 | 依据 | 原因 |
|---|---|---|---|
| 2026-12-13 | 初版：确立 P0–P3 四条需求与验收标准 | 用户 2026-12-13 指令「我觉得P0~P3都做，插件方还没发版，还能修改。我们不要再有漏的地方了」 | 补齐四处安全缺口 |
| 2026-12-13 | 5 个待确认项全部按建议采纳并勾选 | 用户 2026-12-13 指令「按你建议的来，同时要更新文档，插件方等着文档更新」 | 确认实现方向，解锁开工 |
| 2026-12-14 | 交付：四条需求标为已实现并附证据，状态改「已交付」；新增文档同步范围（`docs/官方插件接入要求.md`、`knowledge/CONFIG.md`） | 同上 | 收尾回写需求、索引、知识库与基线 |