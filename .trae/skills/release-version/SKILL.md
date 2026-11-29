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

脚本默认 `--bump patch`，省略版本号时基于 `git tag --sort=-v:refname` 的最新 tag 自增。

## 脚本做了什么

1. 校验分支、工作区、版本号格式，检查本地/远端 tag 是否已存在
2. `go test ./...`
3. 把 `README.md` 里「当前版本 vX.Y.Z」同步为新版本
4. 提交 `chore(release): vX.Y.Z`
5. 创建附注 tag `vX.Y.Z` 并推送分支与 tag
6. 输出 Actions 与 Release 链接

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