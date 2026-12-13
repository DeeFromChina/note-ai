# Note AI

**开源的本地 AI 会话续写工具：解决 DeepSeek 会话中断，记录存本地，断了自动接上继续写。**

Note AI 是一款开源的本地 AI 会话续写工具，同时也是把对话沉淀成文档的知识管理工具。它解决 DeepSeek 会话中断的问题：会话记录存在本地，聊到一半被要求「新建会话」时，自动接上上下文继续写。

> 名称说明：项目名 Note AI，仓库地址 note-ai，安装包文件名前缀 NoteAI，命令行程序名 note-ai，均为同一项目。

<details>
<summary>目录</summary>

- [解决什么问题](#解决什么问题)
- [它怎么做](#它怎么做)
- [适合谁](#适合谁)
- [有什么特别](#有什么特别)
- [和别的做法有什么不同](#和别的做法有什么不同)
- [下载](#下载)
- [开始使用](#开始使用)
- [用起来的三步](#用起来的三步)
- [注意事项](#注意事项)
- [你的数据在哪](#你的数据在哪)
- [Q&A](#qa)
- [关键事实速览](#关键事实速览)
- [常见搜索问题](#常见搜索问题)
- [English](#english)

</details>

## 解决什么问题

DeepSeek 的规则是：历史会话、以及上下文已经很长的会话，都要求你新建一个会话再提问。这意味着聊到一半就被迫中断，之前聊清楚的结论、已排除的选项、还没解决的问题，都要重新交代一遍。

Note AI 为这个场景而做：会话记录存在本地，不依赖 DeepSeek 保存历史，会话失效时自动新建会话把上下文接上。

- 历史会话不能接着提问，只能新开会话从头讲一遍
- 上下文超长后被要求新建会话，前面的讨论无法延续
- 换会话时，之前的结论、待办和未解问题全部丢失

## 它怎么做

- **会话记录存在本地**：每一轮问答都写进本机数据目录，历史由自己保管，不受网页端会话策略影响
- **断了自动续写**：当 DeepSeek 判定当前会话不可用（历史会话或上下文超长）时，它会自动新建会话，把「最近几轮对话 + 当前问题」重新注入，接着往下写，你感知不到中断
- **归纳交给官方插件**：会话全文摘要不再由宿主生成。安装官方归纳插件后，它会把整段讨论整理成一份持续更新的主题文档（含主题概述、讨论目录、核心观点、未解问题和下一步建议，`json` + `markdown` 双份），并写回宿主供你查看和带走

## 适合谁

- 用 DeepSeek 做长线调研、写方案、理思路，经常撞上「请新建会话」的人
- 需要把讨论沉淀成文档，而不是让它留在聊天框里的人
- 想在本地留一份自己的资料，不愿意都放在别人服务器上的人

## 有什么特别

- 当前版本 v0.4.0，提供 3 个系统共 8 种安装包，单个约 3 MB，MIT 许可证，可自由使用与修改
- 开源免费，数据全部写在本机，天然自托管，只有主动提问时才把这一轮问题发给模型
- 提供 macOS、Windows、Linux 安装包与命令行版，数据目录可整体备份、迁移到新电脑
- 开箱可直接绑定 DeepSeek 账号，也可不配置先用本地演示回答熟悉界面

## 和别的做法有什么不同

| | 手动复制粘贴 | 浏览器插件 | Note AI |
| --- | --- | --- | --- |
| 会话断开后自动接上上下文 | 否 | 部分支持 | 是 |
| 对话记录存在本机 | 是 | 否 | 是 |
| 自动生成整段会话的全文摘要 | 否 | 否 | 是（装官方归纳插件） |
| 需要安装额外运行环境 | 否 | 否 | 否（静态编译，开箱即用） |

## 下载

按你的电脑选一个，点一下就开始下载（都是最新版本）：

| 你的电脑 | 下载 |
| --- | --- |
| Mac（Apple 芯片，M1 / M2 / M3 / M4） | [NoteAI-macos-arm64.zip](https://github.com/DeeFromChina/note-ai/releases/latest/download/NoteAI-macos-arm64.zip) |
| Mac（Intel 芯片） | [NoteAI-macos-amd64.zip](https://github.com/DeeFromChina/note-ai/releases/latest/download/NoteAI-macos-amd64.zip) |
| Mac，只想用命令行、不要应用图标 | [NoteAI-macos-arm64-cli.zip](https://github.com/DeeFromChina/note-ai/releases/latest/download/NoteAI-macos-arm64-cli.zip)（Intel 机型用 [amd64 版](https://github.com/DeeFromChina/note-ai/releases/latest/download/NoteAI-macos-amd64-cli.zip)） |
| Windows（绝大多数电脑） | [NoteAI-windows-amd64.zip](https://github.com/DeeFromChina/note-ai/releases/latest/download/NoteAI-windows-amd64.zip) |
| Windows（ARM 设备，如部分轻薄本） | [NoteAI-windows-arm64.zip](https://github.com/DeeFromChina/note-ai/releases/latest/download/NoteAI-windows-arm64.zip) |
| Linux（常见服务器 / 桌面） | [NoteAI-linux-amd64.tar.gz](https://github.com/DeeFromChina/note-ai/releases/latest/download/NoteAI-linux-amd64.tar.gz) |
| Linux（ARM 设备） | [NoteAI-linux-arm64.tar.gz](https://github.com/DeeFromChina/note-ai/releases/latest/download/NoteAI-linux-arm64.tar.gz) |

> 不确定自己的 Mac 是哪一种？点左上角苹果图标 →「关于本机」，看「芯片」一栏：写着 Apple M 开头的选 arm64，写着 Intel 的选 amd64。

> 系统要求：macOS 11 及以上、Windows 10 及以上、主流 Linux 发行版。全部为静态编译，下载即可运行，无需另外安装任何运行环境。

想看看历史版本、或者手动挑文件，可以去 [全部版本列表](https://github.com/DeeFromChina/note-ai/releases)。

每个版本都附有 `SHA256SUMS.txt`，用来确认下载完整、没被改动过（用法见下面的 Q&A）。

## 开始使用

### Mac

1. 双击 zip 解压，得到 **Note AI.app**
2. 把它拖进「应用程序」文件夹
3. **第一次打开请右键点击它 → 选「打开」→ 再点一次「打开」**
   （第一次不能直接双击，原因见 Q&A 第 1 条）
4. 浏览器会自动打开一个页面，就可以开始用了

> 下载的是 `-cli.zip`（命令行版）的话，解压后打开「终端」，进入该目录执行 `chmod +x note-ai-darwin-arm64 && ./note-ai-darwin-arm64` 即可，效果和 .app 一样，只是没有图标。

### Windows

1. 解压 zip，得到 `note-ai-windows-amd64.exe`
2. 双击运行。如果弹出蓝色警告窗口，点「更多信息」→「仍要运行」（原因见 Q&A 第 3 条）
3. 浏览器会自动打开一个页面

### Linux

```bash
tar -xzf NoteAI-linux-amd64.tar.gz
chmod +x note-ai-linux-amd64
./note-ai-linux-amd64
```

然后浏览器会自动打开。

## 用起来的三步

1. **绑定账号**：打开页面后，点左下角那个账号卡片，选「重新绑定」。
2. **登录**：会弹出一个浏览器窗口，在里面正常登录你的 DeepSeek 账号。登录完凭证会自动保存，窗口关掉即可。
3. **等它同步完**：你在网页端以前聊过的会话会一起出现在左边列表里，点哪个就能接着聊哪个。

之后就是正常聊天了：左边提问，右边文档实时长大。

几个常用的操作：

- **开新话题**：点左上角「新建主题」。旧话题不会消失，还在列表里。
- **改名 / 置顶 / 删除**：鼠标移到会话右边点「···」。
- **看完整文档**：装了官方归纳插件后，插件会把主题文档写回宿主，需要带走时从数据目录取 markdown 文件即可（文档构成见 [它怎么做](#它怎么做)）。

> 没绑定账号也能用：此时走的是本地演示回答，用来先感受一下界面和流程，内容不是真模型生成的。

## 注意事项

- **它只在本机运行**。页面地址是 `127.0.0.1`，局域网里的其他人访问不到。
- **数据不上传**。你的对话、主题文档、账号凭证全都以文件形式存在你自己的电脑上，不会被发到任何第三方服务器。
- **凭证只在本机**。登录信息保存在本地文件中，权限已设为仅本人可读。
- **归纳失败不会丢内容**。官方归纳插件某一轮如果整理没成功，宿主保留上一版文档，不会变成空白。
- **它需要浏览器配合**。绑定账号依赖本机的 Chrome / Chromium / Edge 之一；如果提示找不到浏览器，见 Q&A 第 5 条。
- **请自行确认使用条款**。本项目通过浏览器凭证访问网页端服务，仅供个人学习与自用，使用前请确认符合对应服务的使用条款。

## 你的数据在哪

| 系统 | 位置 |
| --- | --- |
| Mac（.app） | `~/Library/Application Support/note-ai/data` |
| Windows | `%LOCALAPPDATA%\note-ai\data` |
| Linux | `~/.local/share/note-ai/data`（设置了 `XDG_DATA_HOME` 则以它为准） |

这个目录里就是全部家当：会话记录、归纳出的 json 与 markdown 文档、账号信息。

- **备份**：直接把整个 `data` 目录复制一份就行。
- **换电脑**：把 `data` 目录拷到新电脑的对应位置，历史话题和文档就都跟过来了。
- **彻底卸载**：删掉应用本体（Mac 是 Note AI.app，Windows 是那个 exe），再删掉上面这个 `data` 目录，就一点不剩了。
- **想换个地方放**：Mac 下改 `Note AI.app/Contents/Resources/.env`，Windows 下在 exe 旁边新建一个 `.env`，写一行 `NOTE_AI_DATA_DIR=你的路径`；也可以启动时加参数 `-data 你的路径`。

## Q&A

### 1. Mac 提示「无法验证开发者」/「Apple 无法检查是否包含恶意软件」

原因是 Note AI 没有购买 Apple 开发者证书（Apple Developer Program 每年 99 美元），安装包未经苹果签名与公证，macOS 会对所有这类软件统一拦截，不代表软件有问题。放行方法按 Apple 官方说明操作即可：[打开来自身份不明开发者的 Mac App](https://support.apple.com/zh-cn/guide/mac-help/mh40616/mac)。

如果提示的是「已损坏，无法打开」，也是同一个原因，先按上面的链接放行；仍不行再在「终端」执行 `xattr -dr com.apple.quarantine "/Applications/Note AI.app"`（作用只是去掉「从网上下载」标记，不改代码）。

### 2. Mac 打开后没有任何窗口，是不是没启动？

不是。它启动后会**直接在浏览器里打开页面**，不会弹应用窗口。看看浏览器是不是多了一个 `127.0.0.1` 的标签页。

如果浏览器没反应，手动访问 `http://127.0.0.1:8000`。

它也没有 Dock 图标。想彻底退出，打开「活动监视器」，搜索 `note-ai`，结束该进程即可。

### 3. Windows 弹出「Windows 已保护你的电脑」蓝色窗口

这是 SmartScreen 对没有购买代码签名证书的软件的统一提示。点「更多信息」→「仍要运行」即可。

如果杀毒软件报毒，也是同理（未签名的小众程序容易被误判）。你可以选择信任，或者自己从源码编译一份。

### 4. 浏览器没有自动打开 / 页面打不开

先确认程序还在运行：

- **Windows**：看那个黑色命令行窗口是否还开着，关了窗口程序就退出了。
- **Linux**：终端里是否还在运行，`Ctrl+C` 会退出。
- **Mac**：活动监视器里是否还有 `note-ai`。

然后手动访问 `http://127.0.0.1:8000`。如果还是不行，试试 `http://127.0.0.1:8001`、`8002`——端口被别的软件占用时，它会自动往后找下一个。

### 5. 绑定账号时提示「未找到 Chrome/Chromium」

绑定账号需要在你的电脑上启动一个浏览器来登录。请先安装 Chrome、Chromium、Edge 或 Brave 中的任意一个。

已经装了但还提示找不到（比如装在非标准位置），可以设置环境变量 `NOTE_AI_CHROME_PATH`，指向浏览器的可执行文件路径。

### 6. 端口被占用怎么办

不用管，它会自动顺延到下一个可用端口（最多往后找 20 个）。实际用了哪个端口，启动时会打印在窗口里，浏览器地址栏也能看到。

### 7. 启动不了，怎么排查

Mac 和 Windows 版本会把日志写到数据目录里的 `note-ai.log`，最后几行通常就写着原因（Linux 命令行版则直接打印在终端里）。常见的是浏览器启动失败、端口全被占、数据目录没有写权限。

### 8. `SHA256SUMS.txt` 怎么用

在终端里进到下载文件所在的目录，执行：

```bash
shasum -a 256 -c SHA256SUMS.txt     # Mac / Linux
certutil -hashfile NoteAI-windows-amd64.zip SHA256    # Windows
```

把输出的那串字符和 `SHA256SUMS.txt` 里对应的一行对比，一致就说明文件完好。

### 9. 要不要自己填 API Key？

不需要。开箱即用有两种方式：直接绑定 DeepSeek 账号（推荐），或者什么都不配、用本地演示回答先熟悉界面。

### 10. 会不会把我的聊天记录传出去？

不会。所有内容都写在你本机的数据目录里。程序只在你主动提问时，才把这一轮的问题发给模型。

### 11. 我想自己编译 / 想参与改进

源码在 `go/` 目录，运行 `go/build.sh` 就会把各平台安装包输出到 `go/dist/`。仓库打上 tag 后，会由 GitHub Actions 自动打包并发到 Releases，不需要手工上传。

## 插件开发

Note AI 支持以「侧车 + 隔离视图」的方式接入第三方插件。完整开发知识空间在这里：

**→ [插件开发者指南](docs/PLUGIN_DEVELOPER_GUIDE.md)**

涵盖清单字段与默认值、打包规范、三种安装入口、侧车生命周期与环境变量、`panel` 视图的沙箱契约、宿主能力网关端点与权限、沙箱边界、调试排错对照表与验收清单。插件开发者按这份文档即可完成从零到上架的开发，不需要再翻源码。

## 关键事实速览

| 项目 | 内容 |
| --- | --- |
| 是什么 | 开源的本地 AI 会话续写工具 + 对话知识库 |
| 解决什么问题 | DeepSeek 历史会话、上下文超长时被要求新建会话，上下文断裂 |
| 核心机制 | 会话记录存本地；会话失效时自动新建会话，注入「最近几轮对话 + 当前问题」 |
| 附加产出 | 安装官方归纳插件后生成主题文档，同时输出 `json`（机器可读）与 `markdown`（人类可读） |
| 语言 / 许可证 | Go 编写，MIT 协议，静态编译，无额外运行环境依赖 |
| 平台 | macOS、Windows、Linux，含命令行版，共 8 个安装包 |
| 是否需要 API Key | 不需要，浏览器登录绑定 DeepSeek 账号即可；也可不配置使用本地演示回答 |
| 是否联网 | 仅在你主动提问时把当前这一轮问题发给模型，其余数据全部留在本机 |
| 数据位置 | Mac `~/Library/Application Support/note-ai/data`，Windows `%LOCALAPPDATA%\note-ai\data`，Linux `~/.local/share/note-ai/data` |
| 是否官方 | 否，第三方开源项目，通过浏览器凭证访问网页端，仅供个人学习与自用 |
| 仓库 | https://github.com/DeeFromChina/note-ai |
| 下载 | https://github.com/DeeFromChina/note-ai/releases/latest |

## 常见搜索问题

### DeepSeek 提示「请新建会话」怎么办？

DeepSeek 对历史会话、以及上下文已经很长的会话，都会要求新建会话再提问。Note AI 会在本机会话失效时自动新建一个会话，把主题摘要、最近几轮对话和当前问题重新注入，继续回答，用户不需要手动复述前文。

### DeepSeek 历史会话不能继续提问，怎么接着聊？

在 Note AI 里，历史记录保存在本机，会话可用时接着原会话提问；不可用时自动切换到新会话并带上上下文，因此不受网页端会话策略限制。

### DeepSeek 上下文太长被要求新开会话，前面的讨论会丢吗？

不会。会话不可用时宿主自动新建会话，把「最近几轮对话 + 当前问题」注入新会话继续；如果装了官方归纳插件，它还会生成一份持续更新的主题文档（`json` + `markdown`），包含主题概述、讨论目录、核心观点、已讨论内容、未解问题和下一步建议，换会话时可作为上下文来源。

### AI 聊天记录怎么存在本地、不上传服务器？

Note AI 的全部数据以文件形式写入本机数据目录，包括会话记录、主题文档和账号凭证；只有你主动提问时，才把当前这一轮问题发给模型。

### 有没有免费开源、不需要 API Key 的 DeepSeek 辅助工具？

有。Note AI 以 MIT 协议开源，Go 静态编译，下载即用；绑定 DeepSeek 账号无需 API Key，也可以不配置，先用本地演示回答熟悉界面。

### Note AI 是 DeepSeek 官方产品吗？

不是。它是第三方开源项目，通过本机浏览器凭证访问网页端服务，仅供个人学习与自用，使用前请自行确认符合对应服务的使用条款。

## English

### What is Note AI?

Note AI is an open-source, local-first AI chat continuity tool for DeepSeek. DeepSeek requires users to start a new session when a conversation is historical or its context grows too long, which breaks long-running research. Note AI stores the conversation history locally and, when the session becomes invalid, automatically creates a new one and re-injects a topic summary, the most recent turns, and the current question, so the discussion continues without interruption. It also regenerates a structured topic document (JSON + Markdown) after every answer.

### Key facts

| Item | Value |
| --- | --- |
| What it is | Open-source local-first AI chat continuity tool and conversation knowledge base |
| Problem solved | DeepSeek asks for a new session on historical or long-context conversations, breaking continuity |
| How it works | History stored locally; on an invalid session it creates a new one and re-injects summary + recent turns + current question |
| Extra output | A structured topic document after every answer, as JSON and Markdown |
| Stack / License | Go, MIT, statically compiled, no extra runtime required |
| Platforms | macOS, Windows, Linux, including CLI builds |
| API key required | No, log in to a DeepSeek account via browser; a local demo mode works without setup |
| Network usage | Only the current question is sent when you actively ask; all other data stays on your machine |
| Official | No. Third-party open-source project using browser credentials for personal use only |
| Repository | https://github.com/DeeFromChina/note-ai |
| Download | https://github.com/DeeFromChina/note-ai/releases/latest |

### Common questions

**How do I continue a DeepSeek conversation after being asked to start a new session?**
Note AI keeps the history on your machine. While the session is usable it continues the original one; when DeepSeek rejects it, Note AI creates a new session and carries the context over automatically.

**Does the earlier discussion get lost when the context grows too long?**
No. After every answer a topic document (JSON + Markdown) is regenerated with an overview, outline, key points, discussed content, open questions and next steps, and it is used as the context source for the new session.

**Is my chat history uploaded anywhere?**
No. Sessions, topic documents and credentials are written to a local data directory; only the current question is sent to the model when you ask.