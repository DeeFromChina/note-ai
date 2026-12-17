# Note AI 插件开发者指南

<!-- kb-sources: go/internal/plugin/bridge.go, go/internal/plugin/composer.go, go/internal/plugin/manifest.go, go/internal/plugin/registry.go, go/internal/web/assets/js/plugins-panel.js, tools/e2e_plugin_ui.py, tools/kb_sync.py -->

> 适用版本：插件协议 `note-ai.plugin/v1`（宿主 v0.4.0 起）
> 定位：**插件开发的唯一事实来源**。清单字段、打包规则、安装入口、侧车契约、前端渲染、宿主能力、沙箱边界、调试与验收，全部以本文为准，不必再翻源码。
> 本文只描述宿主**已经实现并稳定**的行为；未实现的字段会明确标注「保留」，不写任何预期能力。

## 0. 先读这一页

| 你想做什么 | 看第几节 |
|---|---|
| 十分钟内跑起一个能装能开的插件 | 1. 快速开始 |
| 知道包里该放哪些文件 | 2. 插件包结构 |
| 写 `plugin.json`、搞清每个字段的默认值与合法值 | 3. 清单字段详解 |
| 打包、装进宿主、验证安装成功 | 4. 打包与安装 |
| 写一个侧车进程、被宿主拉起并健康检查通过 | 5. 侧车开发 |
| 在右侧面板里渲染界面（推荐） | 6. 前端视图开发 |
| 读会话、代调模型、拿宿主信息 | 7. 宿主能力网关 |
| 搞清「插件能碰什么、不能碰什么」 | 8. 沙箱与安全约束 |
| 出问题时怎么定位 | 9. 调试与排错 |
| 交付前自查 | 10. 验收清单 |

**四条硬边界先记住**（违反任一条都会导致插件装不上或跑不起来）：

1. 只支持 `kind: "sidecar"`。宿主不会加载任何进程内插件。
2. 权限白名单共六项：`sessions.read`、`llm.complete`、`llm.models`、`host.info`、`chat.composer`，以及唯一的一项**特权**能力 `topics.write`。声明白名单之外的值，清单直接解析失败。`topics.write` 只有官方插件才真正拿得到授权（见 3.3）。
3. 前端视图跑在 `sandbox="allow-scripts"` 的隔离 iframe 里，没有同源权限。插件自己不能直接请求宿主接口拿登录态资源，必须走宿主注入的桥。
4. 插件**不能改用户要发送的内容**。唯一的写入通道是「往输入框插文本」，由用户决定是否保留、编辑、发送；宿主不在发送路径上调用任何插件。

---

## 1. 快速开始

### 1.1 最小可用插件长什么样

一个能装、能被宿主拉起、能在右侧面板显示的插件，只需要三个文件：

```
my-plugin/
├── plugin.json          # 清单，必须在包根
├── bin/my-plugin        # 侧车可执行文件（按平台命名）
└── web/
    ├── app.js           # panel 视图入口脚本
    └── app.css          # 可选样式
```

### 1.2 最小清单

```json
{
  "id": "com.example.hello",
  "name": "Hello Plugin",
  "version": "1.0.0",
  "summary": "最小示例：在右侧面板显示一句话",
  "author": { "name": "Example" },
  "kind": "sidecar",
  "min_host_version": "0.4.0",
  "permissions": ["host.info"],
  "runtime": {
    "entry": "bin/my-plugin-${os}-${arch}",
    "health_path": "/healthz"
  },
  "contributes": {
    "views": [
      {
        "id": "hello",
        "title": "Hello",
        "entry": "web/app.js",
        "styles": ["web/app.css"],
        "mount": "panel"
      }
    ]
  }
}
```

清单里没写的字段会走默认值，详见第 3 节。`schema` 不写也合法，默认就是 `note-ai.plugin/v1`。

### 1.3 最小侧车

侧车只需要实现一个健康检查端点，其余端点按需增加：

```go
package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"msg": "hello from sidecar"})
	})

	// Unix Socket 由宿主通过环境变量下发；非 Unix 平台宿主会给 TCP 地址。
	if sock := os.Getenv("NOTE_AI_PLUGIN_SOCKET"); sock != "" {
		_ = os.Remove(sock)
		ln, err := net.Listen("unix", sock)
		if err != nil {
			panic(err)
		}
		_ = http.Serve(ln, mux)
		return
	}
	_ = http.ListenAndServe(os.Getenv("NOTE_AI_PLUGIN_LISTEN"), mux)
}
```

### 1.4 最小前端（panel 视图）

```js
window.NoteAI.host.register({
  id: "com.example.hello",
  views: [
    {
      id: "hello",
      mount: "panel",
      render(root, host) {
        root.innerHTML = '<p>插件已运行，宿主版本 ' + host.version + '</p>';
        host.api.fetch("/hello")
          .then((res) => res.json())
          .then((data) => {
            root.innerHTML = "<p>" + data.msg + "</p>";
          });
        return () => { root.innerHTML = ""; };
      },
    },
  ],
});
```

`render` 的返回值如果是函数，会在视图切换时被当作清理钩子调用。

### 1.5 装进宿主

打包 → 插件中心「从文件安装」→ 在权限页勾选权限 → 在面板打开视图。三步细节见第 4 节。

---

## 2. 插件包结构

宿主安装时会**把包整体解压到 `plugins/<插件 id>/`**，包内相对路径原样保留。因此包内布局就是运行时布局。

| 包内路径 | 是否必需 | 说明 |
|---|---|---|
| `plugin.json` | 必需 | 清单，必须位于包根；缺失直接判为非法包 |
| `runtime.entry` 指向的文件 | 必需 | 侧车可执行文件，安装时会校验它确实存在 |
| `web/` 目录 | panel / side-nav 视图需要 | 前端资源根，宿主按 `/api/plugins/<id>/web/<相对路径>` 暴露 |
| `data/` | 禁止放用户数据 | 这是旧版遗留位置，用户数据应写宿主下发的 `NOTE_AI_PLUGIN_DATA_DIR` |

两条容易踩的规则：

- **`web/` 是硬编码的资源根**，视图的 `entry` 与 `styles` 都要写相对它的路径（例如 `web/app.js`，不要写绝对路径或 `../`）。
- **不要在包里放用户数据**。插件包会被整体替换（升级、重装），包内数据会丢；持久化数据必须写到 `NOTE_AI_PLUGIN_DATA_DIR`，该目录位于插件工作区，与插件包分离。

宿主侧的两条路径（由宿主管理，插件只通过环境变量感知）：

```
<数据目录>/plugins/<插件 id>/      插件包根，会被整体替换
<数据目录>/workspaces/<插件 id>/   插件工作区，安装态与用户数据都在这里
```

---

## 3. 清单字段详解

清单解析入口是 `ParseManifest`，校验与默认值填充全部在 `Manifest.Normalize` 里完成。**下表就是校验规则的唯一事实来源**：写了不在表里的值，安装会失败。

### 3.1 顶层字段

| 字段 | 类型 | 默认值 | 规则 |
|---|---|---|---|
| `schema` | string | `note-ai.plugin/v1` | 只能等于该值，其它值报 `unsupported manifest schema` |
| `id` | string | 无 | 必填，首尾必须小写字母或数字，中间允许 `.` `_` `-`，总长 2–64；精确正则见下方代码块 |
| `name` | string | 无 | 必填，去空格后不能为空 |
| `version` | string | 无 | 必填，建议语义化版本；与 `min_host_version` 比较时按数字段逐段比 |
| `summary` | string | 空 | 插件中心与详情页展示的一句话简介 |
| `author` | object | 空 | `{ "name": "...", "url": "..." }`，`url` 可省略 |
| `license` | string | 空 | 许可证标识，如 `MIT`，仅展示 |
| `kind` | string | `sidecar` | 只能等于 `sidecar` |
| `min_host_version` | string | 空 | 空表示不限制；宿主版本低于此值时拒绝安装 |
| `permissions` | string[] | `[]` | 只能取第 3.3 节的六项，其它值报 `unknown permission` |
| `runtime` | object | 见 3.2 | 侧车运行参数，`entry` 必填 |
| `contributes` | object | 见 3.4 | 视图、命令、设置项 |

`id` 的校验由 [manifest.go](../go/internal/plugin/manifest.go) 里的 `pluginIDPattern` 完成，含义是：首字符与末字符必须是小写字母或数字，中间最多 62 个字符，可取小写字母、数字、`.`、`_`、`-`，总长 2–64。常见错法是用了大写、以下划线或点开头、以符号结尾、长度不足 2 位。

`id` 是最关键的一项：它同时决定插件包目录名、工作区目录名、资源 URL 前缀与网关鉴权绑定关系。**插件发布后不要改 id**，改了等于变成另一个插件，旧插件的设置与权限不会跟随。

### 3.2 `runtime`

| 字段 | 类型 | 默认值 | 规则 |
|---|---|---|---|
| `protocol` | string | `http` | 只能等于 `http` |
| `transport` | string | `unix` | 取 `unix` 或 `tcp`；Windows 上 `unix` 会被自动降级为 `tcp` |
| `entry` | string | 无 | **必填**，包内相对路径；支持 `${os}` 与 `${arch}` 占位，安装时按宿主平台展开后校验文件存在 |
| `health_path` | string | `/healthz` | 健康检查路径，宿主启动后轮询该路径直到返回 200 |
| `manifest_path` | string | `/manifest` | **保留字段**，当前宿主不请求该路径，仅为将来预留 |

`entry` 的 `${os}` / `${arch}` 展开规则：取 Go 的 `GOOS` / `GOARCH` 值，例如 `bin/plugin-${os}-${arch}` 在 Apple 芯片 Mac 上会展开为 `bin/plugin-darwin-arm64`。多平台发布时用这套占位最省事。

### 3.3 `permissions`（白名单共六项，其中一项为特权）

| 权限 | 授予后能做 | 风险等级 | 对应网关端点 |
|---|---|---|---|
| `sessions.read` | 读会话标题、消息、主题文档 | 中 | `/plugin-bridge/v1/sessions`、`/sessions/{id}/title|messages|topic`（GET） |
| `llm.complete` | 把提示词交给宿主代调模型（消耗用户 API Key） | 高 | `/plugin-bridge/v1/llm/complete` |
| `llm.models` | 读可用模型名称（不含地址与密钥） | 低 | `/plugin-bridge/v1/llm/models` |
| `host.info` | 读宿主版本、界面语言 | 低 | `/plugin-bridge/v1/host/info` |
| `chat.composer` | 往输入框插入提示词文本（只写不读） | 中 | `/plugin-bridge/v1/composer/insert` |
| `topics.write` | **特权**：把主题文档写回宿主（覆盖 `GET /topic` 读到的那份） | 高 | `/plugin-bridge/v1/sessions/{id}/topic`（PUT） |

规则：

- 声明白名单之外的值 → 清单解析失败，安装被拒。
- **安装时一律不授予权限**（opt-in）。用户必须在权限页逐项勾选，插件才能调对应端点。
- 撤销权限即时生效：运行中的侧车下一次调用该端点立刻返回 403，并带上缺失的权限名。
- 视图可以声明 `requires`，宿主只在权限齐全时才把入口暴露出来，避免用户点进一个必然 403 的页面。
- **只有 `topics.write` 是特权能力**，且按「插件 + 能力」粒度授予，需要两个条件同时满足：① 插件 id 在宿主编译期写死的官方白名单里，并且该能力被白名单为这个插件明确列出（当前仅 `note-ai.topic-summary` 的 `topics.write`）；② 插件来源为 `verified`。两者同时满足才被判定为「官方插件」。
- **声明了特权能力但不在自己白名单里的插件，安装阶段直接失败**（`403`，错误信息含 `declares a privileged permission outside its whitelist`），不再「先装上再静默丢弃」。这样问题在你自己的安装流程里就能暴露，不会等到用户勾选后才发现 `PUT /topic` 返回 403。
- 具备官方身份但声明了白名单没有为它列出的特权能力，同样在安装阶段被拒。
- `chat.composer` 不是特权能力：任何插件只要勾选就能插输入框。因为它是「只写不读 + 用户可移除」，风险由用户自己把关，不需要来源校验。
- 这层设计的原因：写回宿主数据是唯一会**改变宿主事实**的能力，只允许可信来源使用；普通插件要影响宿主，只能走「插输入框、由用户决定」，因此不存在多插件钩子的排序或优先级问题。

### 3.3.1 官方插件身份（`trust`）

| 判定项 | 取值 | 说明 |
|---|---|---|
| 白名单 id | 宿主编译期常量 | 当前只有 `note-ai.topic-summary`；插件发布后改 id 即失去官方身份 |
| 来源 | `verified` | 由插件中心/安装入口写入的安装态字段，普通本地包为 `unverified` |

两条同时满足 → `trust = official`，`IsOfficial(state)` 为真；任一不满足 → 保持原可信度（`verified` 或 `unverified`）。官方身份只影响 `topics.write` 的授予，**不会**让插件跳过 `sessions.read` 等普通权限的勾选流程，也不会扩大沙箱边界。清单里没有「我是官方插件」这样的字段，插件无法自我声明。

降级规则：同 id 重装但来源不再是 `verified` 时，已授予的 `topics.write` 会被回收，下一次调用即 403。

### 3.4 `contributes`

**views[]**（视图）：

| 字段 | 类型 | 默认值 | 规则 |
|---|---|---|---|
| `id` | string | 无 | 必填；视图级唯一，宿主用它拼 `plugin:<插件 id>:<视图 id>` |
| `title` | string | 无 | 必填，导航与页签标题 |
| `entry` | string | 无 | 必填，相对 `web/` 的入口脚本 |
| `styles` | string[] | `[]` | 相对 `web/` 的样式表列表 |
| `mount` | string | `side-nav` | 只能取 `side-nav` / `panel` / `command`，决定「安装后是否自动开页签」，见第 6 节 |
| `requires` | string[] | `[]` | 需要宿主已授予的权限；未满足则入口不展示 |

**commands[]**（命令）：`{ "id": "...", "title": "..." }`。`id` 或 `title` 为空会被丢弃。当前宿主**只登记命令、不提供任何触发入口**，属于预留。

**settings[]**（设置项）：

| 字段 | 类型 | 默认值 | 规则 |
|---|---|---|---|
| `key` | string | 无 | 必填，为空会被丢弃；这是写进设置对象的键名 |
| `type` | string | `text` | 前端按 `boolean` / `number` / 其它当文本 渲染 |
| `title` | string | 空 | 表单里显示的标签，空则回落显示 `key` |
| `default` | any | 无 | 默认值；为 `null` 时不写入设置对象 |
| `min` | int | 无 | 仅 `number` 类型生效 |
| `max` | int | 无 | 仅 `number` 类型生效 |

设置项的默认值会在安装时写入安装态；升级同 id 插件时，用户已改过的值会保留，不会被默认值覆盖。

---

## 4. 打包与安装

### 4.1 打包规范

| 项 | 规则 |
|---|---|
| 支持的格式 | `zip` 或 `tar.gz`，由文件头前两字节判定（`PK` 开头按 zip，否则按 tar.gz） |
| 包大小上限 | 256 MB，超过直接拒绝 |
| 包内路径 | 必须以 `plugin.json` 在包根为起点，**不要**在包里再套一层同名目录 |
| 路径穿越 | 每个条目都经 `safeJoin` 校验，含 `..` 或指向包外的软链会被拒绝 |
| 文件权限 | 归档里权限位为 0 的按 644 落地；可执行文件在非 Windows 平台启动前会被宿主补 755 |
| 软链接 | tar 只处理目录与普通文件，符号链接等其它类型被跳过 |

> **`.nap` 是什么**：`.nap`（**N**ote **A**I **P**lugin）是插件包在插件中心链路里的约定扩展名，**本质上就是一个 ZIP 归档**，内容与 `.zip` 完全一致——`plugin.json` 在包根、加上侧车与前端资源，没有独立格式。宿主按文件头前两字节判定格式（不认扩展名），插件中心也按 zip 读取并解析包根 `plugin.json`。因此**提交到插件中心时 `.zip` 与 `.nap` 都可以**，中心只是在转存时统一以 `.nap` 命名（下载文件名形如 `{id}-{version}.nap`）；把一个 `.zip` 改名为 `.nap` 不影响能否安装。

推荐打包命令（在插件目录内执行，保证 `plugin.json` 在包根）：

```bash
# 先交叉编译各平台侧车，命名与清单里的 ${os}-${arch} 对齐
GOOS=darwin  GOARCH=arm64 go build -o bin/my-plugin-darwin-arm64  .
GOOS=darwin  GOARCH=amd64 go build -o bin/my-plugin-darwin-amd64  .
GOOS=windows GOARCH=amd64 go build -o bin/my-plugin-windows-amd64.exe .
GOOS=linux   GOARCH=amd64 go build -o bin/my-plugin-linux-amd64   .

# 打包
zip -r my-plugin-1.0.0.zip plugin.json bin web
```

> 注意：清单的 `runtime.entry` 必须是**单个路径**，宿主只校验并启动这一个文件。多平台产物靠 `${os}` / `${arch}` 占位，让同一条清单在不同平台上解析到不同文件名。

### 4.2 三种安装入口

| 入口 | 请求形态 | 信任标记 | 摘要校验 | 签名校验 |
|---|---|---|---|---|
| 插件中心 | `POST /api/plugins?center=1&id=<插件 id>` | `verified` | 必须，中心未给 `download_sha256` 即拒绝安装 | 必须，目录条目须带 ed25519 签名（见 4.4） |
| 自定义地址 | `POST /api/plugins?url=<可下载地址>` | `unverified` | 无 | 无 |
| 本地文件上传 | `POST /api/plugins` + `multipart/form-data`，字段名 `package` | `unverified` | 无 | 无 |
| 本地路径（开发用） | `POST /api/plugins?path=<绝对路径>` | `unverified` | 无 | 无 |

规则细节：

- **插件中心必须提供 SHA-256**。中心目录条目缺 `download_sha256` 时，宿主返回 502 并给出明确原因，**不会降级成不校验**。这是防止「中心审核过的包」被中途替换。
- **插件中心地址必须使用 HTTPS**。宿主启动时校验 `NOTE_AI_PLUGIN_CENTER_URL`：`http://` 只允许 `localhost` / `127.0.0.1` / `::1`，其它明文地址会被判为非法，宿主直接把中心降级为「未配置」，目录接口返回 503。这样目录内容与下载地址都不会以明文暴露给中间人。
- **包内清单必须与目录条目一致**：安装时宿主比对 `plugin.json` 的 `id`、`version`、`permissions` 与用户所点的目录条目，任一不符直接拒绝（`409`）。因此中心上架的条目与实际包必须严格对应，不能拿 A 的条目发 B 的包，也不能展示低权限、实装高权限。
- `verified` 与 `unverified` 会长期记录在安装态，前端列表如实展示，用户可以据此判断包的可信度。
- 同一个插件 id 只属于安装它的用户。换用户安装会返回 403（owner 不匹配），避免第二个用户读到第一个用户的工作区数据。
- 已安装同 id 再装一次视为**升级**：只替换插件包，用户设置、已授予权限、安装时间、owner 全部保留。

### 4.3 安装后发生什么

1. 校验摘要（若提供）→ 解压到临时 staging 目录 → 校验路径安全。
2. 读 `plugin.json`，跑完整清单校验与默认值填充。
3. 展开 `runtime.entry` 占位，校验该文件在包内存在。
4. 若同 id 已存在，迁移旧版包内 `data/` 到工作区，再替换插件包目录。
5. 写入安装态：`enabled = true`，`granted_permissions = []`，设置取清单默认值。
6. 后续由用户在插件中心点「启动」或首次请求代理时自动拉起侧车。

### 4.4 中心目录条目签名（插件方必读）

中心安装的唯一信任来源是「签名」而不是「地址」。宿主内置一把 ed25519 公钥，只接受能被这把公钥验过的目录条目。

**签名载荷**（UTF-8 文本，字段间用单个 `\n` 分隔，末尾不加换行，顺序不可变）：

```
note-ai-plugin-catalog-v1
<id>
<version>
<download_sha256>
<min_host_version>
<permissions>
```

- `download_sha256` 必须小写十六进制；宿主在验签前会先 `trim` 并转小写，中心侧也应按同一规范生成，避免大小写差异导致验签失败。
- `permissions` 为**排序后逗号拼接**的字符串（`sort.Strings` 字典序），空数组记为空字符串；中心侧须用完全相同的排序规则生成，否则验签失败。
- 五个字段在签名时取**去首尾空白后**的值。
- 签名算法：`ed25519`，私钥由中心保管，公钥以 base64（32 字节原始公钥）形式内置到宿主。

**目录条目新增字段**：

| 字段 | 类型 | 说明 |
|---|---|---|
| `signature` | string | 上述载荷的 ed25519 签名，base64 编码。缺该字段 → 宿主拒绝安装（`502`） |

**拒绝规则（全部 fail closed，不降级）**：

| 情况 | 结果 |
|---|---|
| 条目没有 `signature` | 拒绝安装，`502` |
| 签名与条目内容不符（如 `download_sha256` 被改） | 拒绝安装，`502` |
| 宿主编译期未内置公钥（或 `NOTE_AI_PLUGIN_CENTER_PUBKEY` 为空） | 拒绝安装，`502` |
| 公钥不是合法的 32 字节 ed25519 公钥 | 拒绝安装，`502` |

> 结论对插件方：**没有签名能力的中心，其中心安装入口不可用**。此时只能走「自定义地址」或「本地上传」（均为 `unverified`）。这是有意的取舍——宁可中心安装暂不可用，也不接受无法验证来源的条目。

**验证顺序**（宿主侧）：拉目录 → 命中条目 → 检查 `download_sha256` 非空 → **验签** → 下载包 → 校验摘要 → 校验清单与条目一致 → 写入安装态。验签排在下载之前，签名不过就不会浪费带宽。

---

## 5. 侧车开发

侧车是插件唯一的运行形态：一个独立的、由宿主拉起的 HTTP 服务进程。宿主与侧车之间是**双向 HTTP**：

```
宿主  --HTTP(带 token)-->  侧车   普通业务请求（经 /api/plugins/<id>/proxy/* 转发）
侧车  --HTTP(带 token)-->  宿主   能力调用（/plugin-bridge/v1/*）
```

### 5.1 传输方式与监听地址

| transport | 条件 | 侧车监听 |
|---|---|---|
| `unix` | 默认；Windows 上自动降级为 `tcp` | `NOTE_AI_PLUGIN_SOCKET` 给出的 Unix Socket 路径 |
| `tcp` | 显式声明，或 Windows 平台 | `NOTE_AI_PLUGIN_LISTEN` 给出的 `host:port` |

Unix Socket 路径由宿主生成，位于插件包目录内；路径过长时会自动回落到目录内哈希短名、再回落到系统临时目录（macOS 上 Socket 路径可用长度只有 103 字节）。**插件不要自己造 Socket 路径，一律读环境变量**。

启动侧车前宿主会删除同名旧 Socket 文件，因此插件不必处理「上次残留」的情况，但仍建议在 `net.Listen` 前 `os.Remove` 一次以防手动调试时冲突。

### 5.2 环境变量清单（宿主注入，插件只读）

| 变量 | 含义 |
|---|---|
| `NOTE_AI_PLUGIN_ID` | 插件 id，与清单一致 |
| `NOTE_AI_PLUGIN_TOKEN` | 本次启动随机生成的鉴权 token，**每次启动都不同** |
| `NOTE_AI_PLUGIN_DATA_DIR` | 用户数据目录，插件唯一被允许持久化的位置 |
| `NOTE_AI_PLUGIN_WORKSPACE` | 插件工作区根（`DATA_DIR` 是其子目录） |
| `NOTE_AI_PLUGIN_ROOT` | 插件包根目录，只读语义，不要往里写 |
| `NOTE_AI_PLUGIN_SOCKET` | Unix Socket 路径；`tcp` 传输时为空 |
| `NOTE_AI_PLUGIN_LISTEN` | TCP 监听地址；`unix` 传输时为空 |
| `NOTE_AI_OWNER` | 当前安装态归属用户，网关侧数据隔离以此为准 |
| `NOTE_AI_HOST_URL` | 宿主能力网关基址，拼上 `/plugin-bridge/v1` 即为完整前缀 |
| `NOTE_AI_HOST_SOCKET` | 宿主网关的 Unix Socket 路径（若宿主以 Socket 暴露） |
| `NOTE_AI_HOST_VERSION` | 宿主版本号，用于运行时判断能力差异 |

两条关键约定：

- **token 每次启动都变**。插件不要在启动时把 token 缓存到磁盘，重启后旧 token 必然失效。
- **owner 以安装态为准**。插件即使自己伪造 `X-Note-AI-Owner` 请求头，只要与安装态不一致就会被 403 拒绝。

### 5.3 健康检查与启动时序

宿主启动侧车的时序是固定的：

1. 校验安装态：插件未启用 → 拒绝启动。
2. 校验 `runtime.entry` 文件存在，非 Windows 平台补 755 权限。
3. 生成随机 token，分配 Socket 或 TCP 端口，组装环境变量。
4. 以插件包根为工作目录启动进程，stdout / stderr 收进环形日志缓冲。
5. 轮询 `health_path`（默认 `/healthz`）直到返回 **200**：总超时 10 秒，轮询间隔 200 毫秒。
6. 健康检查通过后，插件才算「运行中」，代理请求才会被转发。

因此：**侧车必须在 10 秒内把 HTTP 服务拉起来并让健康检查返回 200**，否则视为启动失败。健康检查只认状态码 200，其它状态码一律继续轮询直到超时。

### 5.4 崩溃与重启

- 侧车进程异常退出后，宿主按**指数退避**重启：首次等 1 秒，之后翻倍，单次最长 30 秒。
- 连续失败达到 **5 次**后，宿主把插件标记为出错并**自动停用**，不再无限重启。
- 停用后需要用户在插件中心手动重新启用。
- 错误信息里会带上侧车日志的末尾片段（约 400 字节），定位启动失败时先看这里。

### 5.5 宿主 → 侧车的业务请求

插件前端不直接访问侧车，而是走宿主的代理：

```
前端：POST /api/plugins/<插件 id>/proxy/<侧车路径>
宿主：转发到侧车，自动带上 X-Plugin-Token / X-Plugin-Id / X-Note-AI-Owner
```

代理规则：

- 未运行时自动拉起侧车；拉起失败时返回 502（插件被停用时返回 403）。
- 单次请求超时 **180 秒**。
- 透传侧车的响应头与状态码，但会剔除 `Content-Length` 与 `Transfer-Encoding`，由宿主重新计算。
- 请求体与 `Content-Type` 原样透传给侧车。

因此侧车只需要实现普通的 HTTP 路由，路径设计可以自由发挥，但**不要依赖任何只有宿主才知道的鉴权头**——这些头是宿主加的，侧车不需要也不应该校验它们（需要知道调用者身份时，用网关的 `/context` 端点）。

---

## 6. 前端视图开发

三种挂载点的承载方式不同，**这是最容易做错的一节**。

| mount | 承载方式 | 是否有渲染入口 | 适合 |
|---|---|---|---|
| `panel` | 右侧伪浏览器的隔离 iframe，**安装后自动开一个页签** | 有，`render(root, host)` | 需要界面的插件（推荐） |
| `side-nav` | 右侧伪浏览器的隔离 iframe，**不自动开页签，由「打开」按钮按需开** | 有，`render(root, host)` | 需要界面但不想抢占首次视野的插件 |
| `command` | 仅登记，不出现在任何界面 | 无 | 预留 |

未声明 `mount` 的视图按 `side-nav` 处理。**新插件建议一律用 `panel`**：隔离更彻底，装完即可见。

**`mount` 只决定「安装后是否自动开页签」，不决定渲染位置。** 只要视图声明了 `entry` 且所需权限已授予，宿主就把它放进右侧伪浏览器的隔离 iframe 渲染，与 `mount` 取值无关；插件中心卡片上的「打开」按钮、面板内的 `host.openView()` 都只开右侧页签，不会切换到宿主中间区。宿主不再为任何插件视图提供中间区渲染入口。

### 6.1 `panel` 视图（推荐）

#### 运行环境

宿主为每个 panel 视图生成一个 `srcdoc` 页面，塞进 `sandbox="allow-scripts"` 的 iframe：

- **没有 `allow-same-origin`**，因此是 opaque origin：读不到宿主 DOM、读不到宿主的 localStorage / Cookie、也拿不到宿主的登录态。
- 页面结构由宿主提供：顶部标题栏（插件名、视图名、已授予权限标签）、中部 `<main id="note-ai-panel-root">`、底部说明栏。
- 插件自己的样式与入口脚本被**内联**进这个页面。

#### 为什么资源要内联

宿主会先用**带登录态**的请求把 `styles` 与 `entry` 取回来，再把内容内联进 `srcdoc`。原因是：`sandbox="allow-scripts"` 的 iframe 是 opaque origin，宿主登录 Cookie（SameSite=Lax）不会随它的子资源请求发送，如果插件在页面里写 `<link href>` 或 `<script src>`，请求会被宿主的登录校验拦成 401。

**所以：panel 视图的入口脚本里不要写任何 `<link rel=stylesheet>` 或 `<script src>`。** 需要额外资源时，把文件放进包里，由 `styles` 声明，或通过 `host.api.fetch` 走代理取数据。

#### 样式作用域约束（安装期校验）

宿主页面是插件与宿主 chrome 共用的同一份文档，所以 `styles` 里声明的样式表会被限制在插件根容器内运行。为守住这条边界，安装时会静态检查每个 `styles` 文件：

- **禁止**出现裸 `html`、`body`、`*`、`:root` 选择器（含写在 `@media` / `@supports` 里）。命中任一条，安装直接失败，错误信息会指出命中的选择器与所在文件。
- **推荐**所有规则都以插件自己的根类名开头，例如 `.np-wrap`、`.np-header`；需要主题变量时用 `.np-wrap{--np-accent:...}`，不要写 `:root{...}`。
- 运行时也不要往 `head` 追加全局 `style`：宿主会把自身 chrome 样式表钉在文档末尾并带 `!important`，插件的全局声明不会生效，只会让你的界面表现与预期不符。

需要覆盖宿主主题色时，请读宿主注入的 CSS 变量（如 `var(--accent)`）来适配，而不是改写宿主变量。

#### `window.NoteAI.host` 完整契约

| 成员 | 类型 | 说明 |
|---|---|---|
| `version` | string | 桥协议版本，当前恒为 `"v1"` |
| `pluginId` | string | 当前插件 id |
| `viewId` | string | 当前视图 id |
| `settings` | object | 插件设置项的当前值（已合并默认值） |
| `locale` | string | 界面语言，当前恒为 `"zh-CN"` |
| `api.fetch(path, init)` | `(string, object) => Promise` | 走宿主代理请求侧车，见下 |
| `currentSessionId()` | `() => string` | 当前会话 id；无持久化会话时返回空串 |
| `toast(text)` | `(string) => void` | 在宿主弹一条轻提示 |
| `composer.insert(text, options)` | `(string, object) => Promise` | 把文本插入宿主输入框；**只写不读**，见下 |
| `openSession(id)` | `(string) => void` | 让宿主切换到指定会话 |
| `openView(id)` | `(string) => void` | 打开本插件的另一个视图（只能打开自己的） |
| `register(plugin)` | `(object) => void` | 注册视图并触发渲染，见下 |

#### `host.api.fetch` 的语义

```js
const res = await host.api.fetch("/hello", { method: "POST", body: "..." });
// res = { ok, status, headers: { get(name) }, text(), json() }
```

- `path` **必须以 `/` 开头**，宿主会自动拼成 `/api/plugins/<插件 id>/proxy<path>`。你写的路径就是侧车的路径，不用关心代理前缀。
- 请求由宿主以自身登录态发出，因此能过宿主的登录校验；插件侧永远接触不到登录 Cookie。
- 返回对象是精简版 `Response`：有 `ok`、`status`、`headers.get()`、`text()`、`json()`，**没有** `blob()`、`arrayBuffer()`、流式读取。
- 支持 `method`、`body`、`headers` 三个字段；其它字段会被忽略。

#### `host.composer.insert` 的语义

这是插件影响用户输入的**唯一**通道，只写不读：宿主不会把输入框里已有的内容回传给插件。

```js
await host.composer.insert("请基于上次讨论继续", {
  mode: "append",                              // append | prepend | replace_if_empty
  marker: "<!--plugin:com.example.hello-->",   // 可选，由插件自己生成
});
```

| 字段 | 默认值 | 说明 |
|---|---|---|
| `text` | 无 | **必填**，去空白后为空会被拒绝 |
| `mode` | `append` | `append` 追加到末尾、`prepend` 插到开头、`replace_if_empty` 仅当输入框为空时写入 |
| `marker` | 空 | 网关层原样转发不解析；但前端写入输入框时会用它包裹成「开标记 + 文本 + 关标记」，规则是 `<!--plugin:x-->` → `<!--/plugin:x-->`。插件读回历史时须用同样规则剔除自己注入过的段落 |

行为要点：

- 插入后输入框上方会出现「插件 X 已插入提示词」的来源行和「移除」按钮，用户点一下就能剥离该插件注入的段落。
- **两种通道的时序不同**：在 `panel` 视图里调用是同步立即写入输入框；侧车走 `POST /plugin-bridge/v1/composer/insert` 是入队，前端最多每 3 秒轮询一次（`GET /api/composer/pending`）才真正写入。因此网关返回的 202 `{ queued: true }` 只代表入队，不代表已经落进输入框。
- 同一插件连续插入多次会各占一条来源记录，移除时按来源整体剥离。
- 宿主**不会**在发送请求时调用任何插件，也不会拼接插件文本到发送内容。用户看到的、改过的、最终发出去的是输入框里的内容。
- 这条能力不需要官方身份：任何插件勾选 `chat.composer` 后都能用。
- `mode` 为 `replace_if_empty` 且输入框已有非空内容时，插入会被静默跳过（不报错、不留来源行）。

#### 注册与渲染

```js
window.NoteAI.host.register({
  id: "com.example.hello",
  views: [
    {
      id: "hello",
      mount: "panel",
      render(root, host) {
        // root 就是 <main id="note-ai-panel-root">
        // 返回函数会在视图关闭 / 切换时被调用，用来解绑事件、清定时器
        const timer = setInterval(() => { /* ... */ }, 1000);
        return () => clearInterval(timer);
      },
    },
  ],
});
```

匹配规则：宿主先找 `views` 里 `id` 等于当前 `viewId` 的项；找不到就取第一个 `mount` 为 `panel` 或未声明 `mount` 的项。两者都没有，或目标项没有 `render` 函数，则静默不渲染。

`render` 抛异常时，宿主把异常信息写进 `root` 而不是让整个页面白屏，便于自查。

#### 会话切换事件

当前会话变化时，宿主会向 iframe 推一条消息，桥内部已处理并更新 `host.currentSessionId()` 的返回值。**插件不需要自己监听 `message` 事件**，直接调 `host.currentSessionId()` 拿最新值即可。

### 6.2 `side-nav` 视图

`side-nav` 与 `panel` 的**运行环境完全相同**：都跑在右侧伪浏览器的 `sandbox="allow-scripts"` 隔离 iframe 内，宿主能力同样通过 postMessage RPC 开放，`host` 对象的成员与 6.1 节一致。

两者唯一差别是**安装后是否自动开页签**：

- `panel`：装完即自动开一个页签，用户立刻能看到。
- `side-nav`：不自动开页签，等用户从插件中心卡片点「打开」，或由其他插件视图调 `host.openView()` 才开。

所以选 `side-nav` 的合理理由只有一个：**你有界面，但不想在安装完成时抢占用户视野**。若没有这个诉求，直接选 `panel`。

> 早期版本曾把 `side-nav` 视图直接注入宿主页面、渲染在中间主区（无沙箱、同源）。该承载路径已不再承接任何入口，插件不应依赖它。**不要在代码里假设自己能访问宿主 DOM 或全局变量**，这类访问在隔离 iframe 内会失败。

### 6.3 `command` 视图

只登记，不出现在右侧面板或任何菜单。当前宿主没有命令面板入口，因此**声明 `command` 不会产生任何可见效果**，属于预留能力。

---

## 7. 宿主能力网关

网关前缀固定为 `/plugin-bridge/v1`，是侧车访问宿主数据的**唯一**通道。

### 7.1 鉴权

每次请求必须同时带：

| 请求头 | 内容 |
|---|---|
| `X-Plugin-Token` | 宿主启动侧车时注入的 token |
| `X-Plugin-Id` | 插件 id |
| `X-Note-AI-Owner` | 可选；若带且与安装态 owner 不一致则 403 |

校验顺序：token 与插件 id 必须匹配**当前运行中的**侧车实例（token 与 id 不匹配即 401）→ 插件必须已安装且已启用 → owner 一致性。

**owner 一律取自安装态，不信任请求头**。这是多用户场景下防止串数据的核心。

### 7.2 端点清单

| 端点 | 方法 | 需要的权限 | 返回 |
|---|---|---|---|
| `/plugin-bridge/v1/context` | GET | 无 | 宿主版本、插件 id、owner、语言、已授予的权限、数据目录、设置项 |
| `/plugin-bridge/v1/sessions` | GET | `sessions.read` | 当前 owner 的会话摘要列表 |
| `/plugin-bridge/v1/sessions/{id}/title` | GET | `sessions.read` | `{ title }` |
| `/plugin-bridge/v1/sessions/{id}/messages` | GET | `sessions.read` | `{ messages, next_before, has_more }`；`limit` 默认 40、上限 200，`before` 为翻页游标 |
| `/plugin-bridge/v1/sessions/{id}/topic` | GET | `sessions.read` | `{ topic_document }` |
| `/plugin-bridge/v1/sessions/{id}/topic` | PUT | `topics.write` + 官方插件 | 写回主题文档；返回 `{ topic_document }`（含宿主盖章后的 `updated_at`） |
| `/plugin-bridge/v1/composer/insert` | POST | `chat.composer` | 入队一条输入框注入；返回 202 `{ queued: true }` |
| `/plugin-bridge/v1/llm/complete` | POST | `llm.complete` | `{ content }` |
| `/plugin-bridge/v1/llm/models` | GET | `llm.models` | `{ models }`（只有名称） |
| `/plugin-bridge/v1/host/info` | GET | `host.info` | 宿主版本、语言、插件 id |

要点：

- `/context` **不需要任何权限**，用于插件启动时自检：确认自己被授予了哪些能力、数据目录在哪。建议侧车启动后第一件事就是调它。
- 会话相关端点都强制校验 `sessions.read`，且只返回**当前 owner 的**会话；请求别人的会话 id 会返回 404 而不是 403，避免泄露「该会话存在」这一信息。
- `/sessions/{id}/messages` 支持向更早方向翻页，用于读长会话的完整历史：
  - 不传 `before` 时返回**最新的一页**，与旧版本行为完全一致（老插件无需改动）。
  - `before` 是**含上界**的游标：只返回 `seq <= before` 的消息；非法值（非整数或负数）返回 400，不会静默回落，避免「以为翻页了其实拿到重复页」。
  - 响应三键：`messages`（每项含 `seq` / `role` / `content` / `created_at`，按 `seq` 升序）、`next_before`（下一页游标，`has_more=false` 时为 0）、`has_more`（是否还有更早消息）。
  - 取全量的写法：首屏不传 `before`，之后每次传上一次的 `next_before`，直到 `has_more=false`。`limit` 上限 200，数据全量存储，翻页即可取到第一条。
- `/llm/complete` 的请求体：`{ messages: [{ role, content }], temperature, max_tokens }`。`role` 缺省按 `user`；`temperature <= 0` 时用 0.4；`max_tokens <= 0` 时回落到插件设置里的 `rewrite_max_tokens`（若存在）。
- `PUT /sessions/{id}/topic` 的请求体就是一份完整的 `TopicDocument`。`updated_at` 由宿主盖章覆盖，插件传什么都会被忽略，避免文档时间线被写乱。非官方插件调用返回 403 `official plugin required`；官方插件缺 `topics.write` 也返回 403。写入成功后宿主会标记该 owner 的会话列表待刷新，前端下次轮询时重绘标题。
- `POST /composer/insert` 的请求体：`{ text, mode, marker }`。`text` 去空白后不能为空（否则 400），`mode` 只接受 `append` / `prepend` / `replace_if_empty`（空值按 `append`，其它值 400）。成功返回 202 `{ queued: true }`，**仅代表入队**，前端轮询后才真正写进输入框。宿主不提供读取输入框内容的端点。
- **模型密钥永远不出宿主**。插件拿到的只有生成结果与模型名称，任何端点都不会返回密钥或接口地址。
- 未授予权限时返回 403，并带上缺失的权限名，便于插件给出可读提示。

### 7.3 错误格式

网关错误统一是 `{ "error": "..." }` 结构，`error` 是给人看的短句。常见状态码：

| 状态码 | 含义 |
|---|---|
| 401 | 缺 token / token 与 id 不匹配 / 插件未安装 |
| 403 | 插件已停用 / owner 不一致 / 缺少所需权限 |
| 404 | 会话或子资源不存在（含跨 owner 访问） |
| 405 | 方法不匹配 |
| 502 | 下游（模型、插件中心）调用失败 |
| 503 | 宿主能力未配置（如 LLM 未设置） |

---

## 8. 沙箱与安全约束

### 8.1 侧车进程的边界

| 平台 | 隔离手段 |
|---|---|
| macOS | 用 `sandbox-exec` 加载 SBPL 策略，把进程限制在插件自身范围内 |
| Windows / Linux | 无等价的系统级手段，仅靠网关鉴权 + 路径校验 |

macOS 策略的实际效果（默认放行 + 精确屏蔽）：

- 宿主数据目录整体**禁止读写**：插件读不到会话、主题、其他插件的工作区。
- 插件**自己的**工作区允许读写。
- 插件包目录**只读**：便于侧车加载自身资源，但写入一律不给，防止自我篡改。
- Unix Socket 文件单独放行写与绑定（该文件物理上位于被屏蔽的目录下，必须显式放开）。

**setuid 系统工具在沙箱内无法执行**：macOS 内核不允许沙箱进程 `exec` setuid 二进制（setuid 会提权到 root、破坏沙箱边界，属内核级防提权，SBPL 策略无法放行）。典型例子是 `/bin/ps`（macOS 上为 setuid root），侧车直接调用会得到 `Operation not permitted`。这不是宿主策略刻意拦截，也无法通过改策略放开。

因此插件若要枚举进程，请改用非 setuid 的方式，它们走 `process-info` 类系统调用、沙箱默认放行：

- Go：`github.com/shirou/gopsutil/v3/process`，或直接调 `proc_listpids` / `proc_pidinfo`（libproc）。
- Python：`psutil.process_iter()`（psutil 的 C 扩展直接读 libproc，不 exec `ps`）。
- 也可用 `/usr/sbin/lsof`（非 setuid，实测在沙箱内可正常列出进程 FD）。

排障用开关：设置环境变量 `NOTE_AI_PLUGIN_SANDBOX=off`（或 `0` / `false` / `no`）可关闭沙箱，此时边界只靠网关约束。**这个开关只用于定位问题，不要在产品环境打开。**

### 8.2 前端资源的访问规则

插件前端资源走 `/api/plugins/<id>/web/<相对路径>`，规则是：

- 路径先做 `path.Clean` 归一化，再用相对路径校验拒绝 `..` 逃逸。
- 只允许白名单后缀：`js`、`mjs`、`css`、`json`、`svg`、`png`、`jpg`、`jpeg`、`webp`、`woff2`、`html`；其它后缀按 `application/octet-stream` 返回。
- 响应带 `Cache-Control: no-cache`，便于开发时改动即时生效。
- 插件被停用时，该路由返回 403。

### 8.3 插件**不能**做的事

把这张表当成硬约束，绕不过去：

| 不能做 | 原因 |
|---|---|
| 读宿主会话、主题、凭据 | 侧车被沙箱屏蔽宿主数据目录；唯一通道是网关，且需 `sessions.read` |
| 拿到用户的模型密钥 | 网关任何端点都不返回密钥 |
| 在 panel 视图里直接请求宿主接口拿登录态数据 | iframe 是 opaque origin，登录 Cookie 不发送 |
| 在 panel 视图里访问宿主 DOM / 全局变量 | 无 `allow-same-origin` |
| 写插件包目录 | 沙箱只给读权限 |
| 冒充别的插件调网关 | token 与插件 id 绑定，不匹配即 401 |
| 伪造 owner 读别人的数据 | owner 以安装态为准，不一致即 403 |
| 越权访问插件目录外的文件 | 解压期路径校验 + 运行期沙箱双重拦截 |
| 读输入框里用户已经输入的内容 | `composer.insert` 只写不读，没有读回接口 |
| 在发送请求时改写用户要发出的内容 | 宿主发送路径不调用任何插件，插件只能插输入框、由用户决定 |
| 非官方插件写回主题文档 | `topics.write` 只授予官方插件，非官方勾选后被丢弃，PUT 返回 403 |

---

## 9. 调试与排错

### 9.1 开发期推荐流程

1. 本地编译出当前平台的侧车，放在包的 `bin/` 下。
2. 用本地路径入口安装，避免每次重新上传：
   `POST /api/plugins?path=<插件包 zip 的绝对路径>`
3. 装完在插件中心勾选所需权限（安装默认不授予权限）。
4. 打开 panel 视图，看右侧面板是否渲染；渲染失败时面板内会显示异常文本。
5. 改前端代码后重新打包再装一次（同 id 视为升级，设置与权限保留）。

### 9.2 常见故障对照

| 现象 | 多半原因 | 怎么确认 |
|---|---|---|
| 安装报 `plugin.json missing` | 包里多套了一层目录，清单不在包根 | 解压检查 `plugin.json` 是否在顶层 |
| 安装报 `binary ... missing` | `runtime.entry` 与实际文件名不一致，或 `${os}` / `${arch}` 展开后对不上 | 按宿主平台手算展开结果再核对包内文件名 |
| 安装报 `unknown permission` | `permissions` 里写了六项之外的值 | 对照第 3.3 节 |
| 安装报 `id ... does not match` | id 含大写、下划线开头、首尾是符号、长度不足 2 或超 64 | 对照 id 正则 |
| 安装报 `host version too low` | `min_host_version` 高于当前宿主 | 看宿主版本，或下调清单 |
| 启动失败，日志说健康检查超时 | 侧车 10 秒内没起来，或健康路径没返回 200 | 检查 `health_path` 与监听地址是否读的是环境变量 |
| 启动失败，日志说 binary missing | 可执行位或文件缺失 | 确认包内该文件存在；非 Windows 平台宿主会自动补 755 |
| 代理请求 403 | 插件被停用 | 插件中心看启用状态 |
| 网关调用 403 `missing permission` | 用户没勾该权限 | 让用户在权限页勾选 |
| 网关调用 401 | token 与 id 不匹配（多见于插件自己缓存了旧 token） | 每次启动都从环境变量读 token，不要落盘 |
| panel 页面空白但无报错 | `register` 没调、或 `views` 里没有匹配项、或目标项没有 `render` | 按 6.1 的匹配规则核对 |
| panel 里图片 / 字体加载 401 | 用了 `<link>` / `<script src>` 直连 | 改成 `styles` 声明或走 `host.api.fetch` |
| 侧车被自动停用 | 连续崩溃 5 次触发保护 | 看错误信息里的日志尾巴，先修崩溃再启用 |

### 9.3 端到端回归脚本

仓库自带插件 UI 端到端脚本，可以验证「安装 → 授予权限 → 打开面板」整条链路：

```bash
python3 tools/e2e_plugin_ui.py <宿主地址> <插件包路径>
```

前置条件：宿主已启动、已安装 playwright。脚本通过右侧伪浏览器的 iframe 定位插件中心卡片，覆盖安装与打开动作。

---

## 10. 验收清单

交付插件前逐条打勾。左列是宿主基线需求编号，右列是插件侧需要满足的对应行为。

| 基线需求 | 插件侧要满足 |
|---|---|
| FR-PLUGIN-01 | 三种安装入口（中心 / 地址 / 上传）都能装上；来源与信任标记在列表可见 |
| FR-PLUGIN-02 | 若走插件中心，中心目录必须给出 `download_sha256`，否则装不上（这是宿主行为，插件侧只需保证包不被改动） |
| FR-PLUGIN-03 | 升级同 id 新包后，设置、权限、用户数据全部还在；宿主会在升级后自动重启正在运行的侧车以加载新代码（未运行则保持惰性，首次请求才拉起） |
| FR-PLUGIN-04 | 包里不含 `..` 路径、不指向包外软链 |
| FR-PLUGIN-05 | 侧车能通过健康检查；被杀掉后能自动重启；不出现连续崩溃 |
| FR-PLUGIN-06 | 侧车不读写宿主数据目录，只读写 `NOTE_AI_PLUGIN_DATA_DIR` |
| FR-PLUGIN-07 | 所有网关调用都带 token 与插件 id；不伪造 owner 头 |
| FR-PLUGIN-08 | 插件侧代码与日志里不出现任何模型密钥 |
| FR-PLUGIN-09 | 清单 schema、权限、挂载点、版本下限全部合法 |
| FR-PLUGIN-10 | 视图 `mount` 与承载方式一致：`panel` / `side-nav` 都进右侧伪浏览器的隔离 iframe（`panel` 自动开页签、`side-nav` 按需开），`command` 不出界面 |
| FR-PLUGIN-11 | 只声明六项白名单权限，且每项都在网关有对应端点；若声明 `topics.write`，确认自己是官方插件（否则会被静默丢弃） |
| FR-PLUGIN-12 | 安装后默认无权限；撤销权限后侧车下次调用即 403；详情页能看到授予记录与调用记录 |
| FR-PLUGIN-13 | 若用 `chat.composer`：只往输入框插文本，不试图读回内容；`marker` 与自己剔除历史段落的规则一致 |
| FR-PLUGIN-14 | 不依赖「发送时钩子」：宿主不在发送路径调用插件，插件不能在用户发请求前改写内容 |

自查命令（在插件目录执行）：

```bash
# 1. 清单能被宿主解析（安装成功即代表通过）
# 2. 包内路径安全
unzip -l my-plugin-1.0.0.zip | grep -E '\.\./' && echo "存在路径穿越，必须修" || echo "路径安全"

# 3. 包大小
du -h my-plugin-1.0.0.zip   # 必须小于 256 MB
```

---

## 11. 与宿主知识库的关系

本文属于本地开发知识空间（`docs/` 目录），随代码一起被 `tools/kb_sync.py` 校验，因此**本文里出现的每个内部链接与每张表格里的文件路径、符号锚点都必须真实存在**。改动本文后请跑一次校验：

```bash
python3 tools/kb_sync.py --verify
```

`docs/` 不参与构建；除本文经 `.gitignore` 白名单放行、随公开仓库分发外，`docs/` 下其它文件仍不纳入版本控制。宿主实现侧的代码定位索引在 `knowledge/` 下，需要看某段实现落在哪个文件时先查 `knowledge/INDEX.md`。