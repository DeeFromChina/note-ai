# 需求：DeepSeek 浏览器登录的调试端口冲突与目标页面误匹配

> 状态：已完成
> 建立日期：2026-12-11
> 确认日期：2026-12-11
> 完成日期：2026-12-11
> 规则依据：`common_rules.md` H 节（R1–R6）与 I 节（N1–N9）、`project_rules.md`「需求文档」「需求落地与偏移防控」

## 1. 目标

登录前校验 CDP 调试端口可用性（被占用则自动顺延到空闲端口），且只在确认存在 DeepSeek 页面后才建立 CDP 连接；找不到 DeepSeek 页面立即失败并给出可读原因，不再空等超时。

## 2. 需求清单

| 编号 | 需求 | 验收标准 | 实现锚点（知识库文档 + 符号名，禁止写行号） |
|---|---|---|---|
| RQ-20261211-01 | 启动 Chrome 前检测调试端口；端口被任何进程占用时，在基础端口之后顺延查找空闲端口，并将实际端口回传给任务状态 | 预先占住基础端口再发起登录，登录任务仍能启动并成功写入凭证；任务状态中的端口为实际使用的端口 | `FLOWS.md#4-浏览器登录抓凭据` · 符号 `resolveDebugPort`、`launchChrome`、`BrowserLoginResult` |
| RQ-20261211-02 | 查找 CDP 目标页时只接受 `deepseek.com` 页面，取消「找不到就取任意 page target」的兜底 | 端口上只有非 DeepSeek 页面时，登录任务在目标页查找阶段即失败，错误信息指明未找到 DeepSeek 页面，而非等待 180 秒后报登录超时 | `FLOWS.md#4-浏览器登录抓凭据` · 符号 `findDeepSeekTarget` |
| RQ-20261211-03 | 为端口顺延与目标页匹配补充单元测试 | `go test ./internal/deepseek/` 中新增用例覆盖「端口被占用时顺延」与「无 DeepSeek 页面时失败」，全部通过 | 符号 `resolveDebugPort`、`findDeepSeekTarget` |

## 3. 范围

- 改哪一层：Go 后端（`go/internal/deepseek`、`go/internal/web`），不改内嵌前端与页面模板
- 以哪套实现为准：`go/internal/deepseek/browser_login.go` 是浏览器登录的唯一实现，前端仅轮询任务状态
- 入口在哪：改已有符号 `ExtractCredentialsFromBrowser` 的内部行为；对外 API 路由 `POST /api/deepseek/login` 与 `GET /api/deepseek/login/{jobId}` 的形状不变
- 允许改动的文件清单（超出即违规，需先改需求并确认）：
  - `go/internal/deepseek/browser_login.go`
  - `go/internal/deepseek/browser_login_test.go`（新增）
  - `go/internal/web/deepseek_handlers.go`
  - `go/internal/web/jobs.go`
  - `knowledge/FLOWS.md`
  - `knowledge/INDEX.md`
  - `requirements/20261211-deepseek-login-port.md`
  - `requirements/README.md`

## 4. 不做什么

- 不改 `POST /api/deepseek/login` 的请求/响应结构与前端调用方式
- 不改凭证存储格式与 `CredentialStore` 行为
- 不改 CDP WebSocket 协议实现、`userToken` 读取表达式、Cookie 组装规则
- 不改 `deepseek.com` 之外的域名匹配规则，也不新增对其它站点的支持
- 不主动杀掉任何已存在的 Chrome 进程（只避开被占用的端口）
- 不改 `-dev` 调试模式与本次 UI 改造涉及的任何前端文件

## 5. 验收方式

- 命令：`cd go && go test ./...`
- 命令：`python3 tools/kb_sync.py --verify`（断链必须为 0）
- 人工检查点：占住 9222 端口后发起登录，Chrome 在顺延端口启动并能完成登录；把 Chrome 指向非 DeepSeek 页面时，任务立即返回「未找到 DeepSeek 页面」类错误

## 6. 对基线的影响

- 影响类型：修改既有行为
- 影响的基线需求编号：`FR-ACCOUNT-02`
- 是否回写基线：否。基线条款「浏览器登录抓取凭据做成后台任务、接口立即返回 202」未被改变，本次只是让任务内部的失败更快、更可读；待基线下次修订时补注 `RQ-20261211-*`。

## 7. 待确认项

- [x] 端口被占用时的处理策略：采用「顺延到空闲端口」而非「直接报错」，理由是不中断用户登录、且不误杀他人浏览器进程
- [x] `findDeepSeekTarget` 取消兜底后，若用户在登录窗口内跳转到非 DeepSeek 页面，将直接失败并提示重新登录，不再静默等待
- [x] 需求理解是否正确（用户已授权修复，2026-12-11）

## 交付核对（收尾时填写）

| 编号 | 状态 | 证据（符号 / 命令结果 / 人工检查点结论） |
|---|---|---|
| RQ-20261211-01 | 已实现 | 新增 `resolveDebugPort` / `isPortAvailable`；端到端验证：用 Python 占住 9222 后触发 `POST /api/deepseek/login`，Chrome 实际监听 9223，任务状态 `{"port":9223,"status":"running"}`（新增 `jobManager.updateLoginPort` 回填实际端口）；单测 `TestResolveDebugPortSkipsOccupied`、`TestResolveDebugPortUsesBaseWhenFree` 通过 |
| RQ-20261211-02 | 已实现 | `findDeepSeekTarget` 已移除 fallback 分支，只返回 `deepseek.com` 页面，找不到时返回 `ChromeLaunchError`；单测 `TestFindDeepSeekTargetRejectsNonDeepSeekPage`（仅 `127.0.0.1:8765` 页面时报错）、`TestFindDeepSeekTargetMatchesDeepSeekPage` 通过 |
| RQ-20261211-03 | 已实现 | 新增 `go/internal/deepseek/browser_login_test.go`，4 个用例；`cd go && go test ./...` 全部通过；`python3 tools/kb_sync.py --verify` 断链 0；`--verify-requirements` 通过 |

## 变更记录

| 日期 | 变更点 | 原因 |
|---|---|---|
| 2026-12-11 | 新建 | 2026-12-11 登录卡在「加载中」，根因是 9222 被 12 月 9 日残留 headless Chrome 占用，且 `findDeepSeekTarget` 兜底连到了无关页面 |
| 2026-12-11 | 范围新增 `go/internal/web/jobs.go` 与 `knowledge/INDEX.md` | 端到端验证时发现任务状态仍显示初始端口 9222 而非实际的 9223，需新增 `jobManager.updateLoginPort` 回填；`INDEX.md` 需补入 `resolveDebugPort` / `findDeepSeekTarget` 两条定位条目 |