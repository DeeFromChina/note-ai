# Note AI 项目规则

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
```

- `knowledge/SYMBOLS.md` 与 `knowledge/.kb-manifest.json` 是生成物，**不要手工编辑**
- 详细规范见 `.trae/skills/project-kb/SKILL.md` 与 `knowledge/KB_DESIGN.md`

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

## 注意事项

- `python/` 是**本地参考物**（`.gitignore` 标注 "local-only reference material (not published)"，git 跟踪数为 0），不参与构建、发布与 CI。修改 Go 版时**无需**同步它；其前端 `python/note_ai/web/` 已与 `go/internal/web/` 分叉，不要当作对齐基准。
- 数据目录的磁盘布局名（`sessions` / `topics` / `_legacy`）以 `go/internal/dataformat` 的 `SessionsDirName` / `TopicsDirName` / `ArchiveDirName` 为**唯一事实来源**，不要在 store、migrate 等包里重复写字面量。
- 主题大纲的概念词典在 `go/internal/topic/concepts.go`，属领域业务数据，与合并算法 `outline.go` 分离存放。
- `spctl -a` 显示 rejected 属正常现象：App 只做了 ad-hoc 签名，没有 Apple 开发者证书。本地自建且已清除 quarantine 的 App 可直接双击打开。
- App 设置了 `LSUIElement=true`，没有 Dock 图标；退出用 `pkill -f "Contents/MacOS/note-ai"` 或「活动监视器」搜 `note-ai`。
- 提交代码前先跑 `cd go && go test ./...`；未经用户明确要求，不要执行 git commit。