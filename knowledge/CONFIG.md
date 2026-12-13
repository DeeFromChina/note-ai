# 配置项（CONFIG）

<!-- kb-sources: go/build.sh, go/cmd/note-ai/main.go, go/internal/config/config.go, go/internal/dataformat/format.go, go/internal/llm/llm.go -->

## 环境变量

加载顺序：`.env` 文件 → 系统环境变量（**已存在的环境变量优先，不被 .env 覆盖**）。
实现：`go/internal/config/config.go` 的 `LoadDotEnv` 与 `FromEnv`。

| 变量 | 默认值 | 说明 |
|---|---|---|
| LLM_API_KEY | 空 | OpenAI 兼容服务的密钥 |
| LLM_BASE_URL | https://api.openai.com/v1 | 兼容服务地址 |
| LLM_MODEL | gpt-4o-mini | 模型名 |
| LLM_TIMEOUT_SECONDS | 60 | 请求超时秒数 |
| LLM_MAX_TOKENS | 空（按链路默认） | 单轮最大输出 tokens；留空时增量归纳 4096（`digestMaxTokens`）、同步导入全量归纳 1500（`summaryMaxTokens`）、改稿 1600（`rewriteMaxTokens`）。左侧对话走 DeepSeek 网页端，不受此值影响。输出被 `finish_reason=length` 截断时自动翻倍重试，最多 3 次、封顶 16384（见 `go/internal/llm/llm.go` 的 `maxTokensCeiling`） |
| NOTE_AI_DATA_DIR | 见下方数据目录 | 数据目录，支持相对路径（相对项目根） |
| NOTE_AI_SINGLE_USER | false | 单用户模式，跳过注册限制 |
| NOTE_AI_PLUGIN_CENTER_URL | 空 | 插件中心地址。**强制 HTTPS**，`http://` 仅放行 `localhost`/`127.0.0.1`/`::1`；非法地址被降级为「未配置」，中心安装与目录接口不可用 |
| NOTE_AI_PLUGIN_CENTER_PUBKEY | 空 | 插件中心目录条目的 ed25519 验签公钥，32 字节原始公钥的 base64。**为空即 fail closed**：中心安装一律拒绝（502），不降级 |
| NOTE_AI_API_KEY | 空 | `/v1/responses` 的 Bearer 校验密钥；**留空则不校验，任何人可调** |
| NOTE_AI_CHROME_PATH | 空 | 浏览器登录 DeepSeek 时使用的 Chrome 可执行文件路径 |

布尔值解析支持：`1/true/yes/on` 与 `0/false/no/off`。

## 数据目录选择

| 平台 | 默认路径 |
|---|---|
| macOS | `~/Library/Application Support/note-ai/data` |
| Windows | `%LOCALAPPDATA%/note-ai/data` |
| Linux | `$XDG_DATA_HOME/note-ai/data` 或 `~/.local/share/note-ai/data` |

实现：`go/cmd/note-ai/main.go` 的 `defaultDataDir`。

`.env` 查找路径（打包后）：
- 可执行文件同目录的 `.env`
- macOS `.app` 下 `Contents/Resources/.env`
实现：`bundleEnvPaths`。

## 端口

- 默认监听 8000，被占用时在 `[8000, 8020]` 内顺延（`portScanAttempts = 20`）。
- 该区间全部被占用则回退到系统分配的随机空闲端口。
- 实际端口以启动日志与终端输出为准。
实现：`go/cmd/note-ai/main.go` 的 `listen`。

## 数据格式标记

文件：数据目录下的 `.data-version.json`。

| 字段 | 说明 |
|---|---|
| schema | 当前格式版本（当前为 2） |
| written_by | 写入方标识，如 `note-ai x.y.z` |
| migrated_at | 迁移时间（迁移后写入） |
| migrated_by | 迁移工具标识 |

关键常量：`CurrentSchema = 2`、`LegacySchema = 1`。
实现：`go/internal/dataformat/format.go`。

**schema 1 数据不会被程序自动升级**：检测到旧格式会拒绝启动并提示先跑迁移工具。这是有意设计，见 FLOWS.md。

## 数据目录布局

```
data/
├── .data-version.json        格式版本标记
├── .note-ai.lock             单实例锁
├── note-ai.log               运行日志
├── auth/                     账号凭据
├── deepseek/                 账号、会话链接
├── update/                   版本检查缓存
├── sessions/
│   ├── <owner>/              按所有者隔离
│   │   └── <session-id>/
│   │       ├── meta.json
│   │       └── segments/     消息分片
│   └── _legacy/              迁移归档
└── topics/
    ├── <owner>/
    │   └── <session-id>.json / .md
    └── _legacy/              迁移归档
```

## 构建相关

| 项 | 说明 |
|---|---|
| 版本注入 | `-ldflags "-X .../version.Version=<版本>"` |
| macOS 图标 | `assets/NoteAI.icns` → `Contents/Resources` + `CFBundleIconFile` |
| Windows 图标 | `assets/NoteAI.ico` → `rsrc_windows_{amd64,arm64}.syso` |

实现：`go/build.sh`。