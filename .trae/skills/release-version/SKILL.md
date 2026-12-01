---
name: "release-version"
description: "Publishes a new Note AI version to GitHub by running ./release.sh (tests, README version sync, tag, push) which triggers the Release workflow. Invoke when the user asks to release/publish/ship a new version or bump the version."
---

# Release Version

将 Note AI 新版本发布到 GitHub。真正的构建与 Release 发布由 GitHub Actions 的
`.github/workflows/release.yml` 完成，本地脚本只负责「校验 → 测试 → 同步版本号 → 打 tag → 推送」。

## 何时调用

用户说「发布新版本」「发版」「release」「bump 版本」「发布到 GitHub」时调用。

## 前置条件

- 当前在 `main` 分支，工作区干净（无未提交改动）
- 已配置 `origin` 远端（`https://github.com/DeeFromChina/note-ai.git`）
- 推送权限有效（tag 推送会触发构建）

## 执行步骤

1. 先检查状态，避免在脏工作区发版：

```bash
git status --short && git rev-parse --abbrev-ref HEAD
```

有未提交改动时，先提交它们（不要用 `--dry-run` 掩盖问题）。

2. 演练确认版本号是否符合预期（不产生任何远端变更）：

```bash
./release.sh --bump minor --dry-run
```

3. 正式发布：

```bash
./release.sh --bump minor -y
```

也可以指定精确版本：`./release.sh 0.3.0 -y`

## 版本号选择

遵循语义化版本：

- `patch`：修 bug、文案调整
- `minor`：新增功能（例如「启动时检查新版本并提示」这类改动）
- `major`：不兼容的数据格式或使用方式变更

脚本默认 `--bump patch`。省略版本号时，取「本地 tag 与远端 tag 中较大的版本」作为基准自增，
因此本地 tag 落后于远端时也不会算出倒退的版本号；若指定的版本号不大于当前最新版本，脚本会拒绝发布。

## 脚本做了什么

1. 校验分支、工作区是否干净、版本号格式
2. 检查远端连通性，拉取远端 tag 列表（失败时可自动绕过 DNS 污染）
3. 取本地与远端 tag 的较大者作为当前版本，按 `--bump` 规则算出新版本
4. 拦截三种异常：远端已有同版本、新版本不大于当前版本、本地 tag 指向其他提交
5. `go test ./...`
6. 把 `README.md` 里「当前版本 vX.Y.Z」同步为新版本（保留原文件权限）
7. 提交 `chore(release): vX.Y.Z`
8. 创建附注 tag `vX.Y.Z` 并推送分支与 tag
9. 输出 Actions 与 Release 链接

## 失败后如何重试

脚本是幂等的，直接重跑同一条命令即可：

- 远端已有该 tag → 提示「该版本已发布」并正常退出，不会重复推送
- 本地已有该 tag 且指向当前提交 → 进入「续推模式」，跳过提交与打 tag，只补推
- 本地已有该 tag 但指向其他提交 → 报错并提示先删除该 tag

## 非交互环境

在 CI、脚本调用或其他没有 stdin 的环境里执行时，务必加 `-y` 跳过交互确认。
未加 `-y` 且无法读取输入时，脚本会明确报错「无法读取确认输入（非交互环境请加 -y 跳过确认）」，
不会静默退出。

## 边界处理

- 版本号含前导零（如 `0.08.0`）时按十进制解析，自增得到 `0.8.1` 而不是报错
- 远端 tag 用精确字符串匹配，`v0-3-0` 这类形式不会被误判为 `v0.3.0`
- 仓库缺少 `README.md` 时跳过版本号同步与 `git add`，不会因 `set -e` 中断发版

## 发布后验证

1. 打开 Actions 进度页，确认 `unix` / `macos` / `release` 三个 job 通过
2. 确认 Release 页面包含 8 个安装包与 `SHA256SUMS.txt`
3. 用旧版本程序启动，确认右上角出现「发现新版本」提示
   （依据 `GET /api/version` 的 `should_notify`，每次启动只提示一次）

## 注意事项

- 不要手动改 README 的版本号，脚本会自动同步
- 不要在脏工作区强行发版，`release.sh` 会直接报错退出
- tag 一旦推送无法轻易撤销；打错版本号时需先在 GitHub 删除 Release 与 tag，再重新发布
- 发版只推送 tag，不修改 workflow 的构建逻辑；若需改打包内容，改 `go/build.sh`
- 若 `github.com` 的 DNS 被污染（解析到非 140.82.x.x 地址导致连接超时），脚本会自动探测真实 IP
  并用 `http.curloptResolve` 绕过，日志里会打印「改用直连 IP …（绕过 DNS 污染）」