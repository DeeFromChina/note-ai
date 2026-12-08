# 项目知识库（KB）设计方案

<!-- kb-sources: go/build.sh, go/internal/config/config.go, go/pow-solver/build.sh, python/scripts/gen_parity_fixtures.py, release.sh, tools/kb_sync.py -->

> 状态：已落地。知识库位于仓库根 `knowledge/`，配套脚本 `tools/kb_sync.py`。

## 1. 目标

把"找代码"从**全局扫描**变成**查表定位**：先查 `INDEX.md` 命中目标文件与符号，只读该符号附近片段，全程不触发全局搜索。

## 2. 核心原则

| 编号 | 原则 | 理由 |
|---|---|---|
| P1 | 知识库**不复制正文**，只做路由 + 增量事实 | 复制正文必然双份维护，漂移无法根治 |
| P2 | 人工文档**禁止写行号**，只写符号名 | 行号随代码移动失效，符号名不会 |
| P3 | 行号由脚本自动生成到 `SYMBOLS.md` | 抗漂移 |
| P4 | 自动发现靠 `.trae/rules/project_rules.md` 常驻锚点 | 新旧会话一致，不依赖人记忆 |

## 3. 分层结构

```
L0 锚点层   .trae/rules/project_rules.md   ← 会话自动注入，只放"去哪查"与硬规则
L1 索引层   knowledge/INDEX.md             ← 问题/关键词 → 目标文件 + 锚点
L2 内容层   knowledge/MODULES.md            ← 模块边界
            knowledge/API.md                ← 接口清单
            knowledge/CONFIG.md             ← 配置项
            knowledge/FLOWS.md              ← 关键链路与设计理由
            knowledge/GLOSSARY.md           ← 术语
L3 校验层   knowledge/SYMBOLS.md            ← 全量符号表（自动生成）
            knowledge/.kb-manifest.json     ← 源文件哈希 + 符号表（自动生成）
            tools/kb_sync.py                ← 漂移检测 / 符号表重建 / 断链校验
```

查询链路：**锚点 → INDEX 路由 → 单个内容文件 → 直接读源码锚点**。

## 4. 锚点写法

| 写法 | 含义 | 定位方式 |
|---|---|---|
| `符号:名称` | 函数 / 类型 / 常量 | 在目标文件搜 `func 名称` / `type 名称` / `def 名称`；精确行号查 `SYMBOLS.md` |
| `章节:标题` | 文档章节 | 在目标文件搜该标题 |
| `文件全文` | 短文件 | 直接读 |

Go 导出符号名首字母大写（如 `SolvePow`），小写为包内私有（如 `buildSeedPrompt`）。写锚点必须用**真实符号名**，`--verify` 会校验。

## 5. 脚本命令

| 命令 | 行为 | 输出 |
|---|---|---|
| `python3 tools/kb_sync.py --update` | 重建 `SYMBOLS.md` 与 `.kb-manifest.json` | 源文件数、符号数 |
| `python3 tools/kb_sync.py --check` | 比对哈希，报告漂移 | 变更文件 + 受影响 KB 章节 + 符号增删 |
| `python3 tools/kb_sync.py --verify` | 校验 KB 内路径与符号真实存在 | 断链清单，非零退出码 |
| `python3 tools/kb_sync.py --ack-remind` | 清除未同步计数 | — |

**`--verify` 通过（断链 0）才算知识库合格。**

## 6. 维护规则

| 场景 | 动作 |
|---|---|
| 改了函数/类型名、增删符号 | 必须跑 `--update`，并复核受影响的 L2 章节 |
| 新增文件 | 补 INDEX 条目 + `--update` |
| 删除文件 | 删 INDEX 条目 + `--update` + `--verify` |
| 只改实现不改符号 | 跑 `--check`，若描述仍准确可只 `--update` |

## 6.1 文档与代码的关联机制

关联分两层，**自动推导优先，手写声明兜底**：

| 层 | 载体 | 生成方式 |
|---|---|---|
| 依赖关系 | `.kb-manifest.json` 的 `kbMap` | `--update` 从**正文实际出现的源文件路径**自动推导 |
| 头部声明 | 每份文档的 `<!-- kb-sources: ... -->` | `--update` 自动回写，与 `kbMap` 保持一致 |

关键设计：**声明由脚本生成，不是手写**。

- 早期版本要求人工维护 `kb-sources` 注释，结果 INDEX 只声明 15 个文件、正文却引用了上百个，GLOSSARY 与 KB_DESIGN 完全没有声明。
- 后果是 `--check` 报告"受影响文档"时严重漏报：改了 `config.go` 只提示 1 份文档，实际 3 份文档的描述需要复核。
- 现在改为从正文推导，改任何源文件都能准确列出所有需要复核的文档。

使用要点：

- 想让某份文档被纳入关联，**在正文里写出源文件路径**即可（如 `go/internal/config/config.go`），无需手写注释。
- 注释只用于「正文不出现路径但确实相关」的补充声明。
- 生成物 `SYMBOLS.md` 不参与依赖推导，避免全部源文件都挂到它名下产生噪声。

## 7. 扫描范围

脚本扫描目录：`go/cmd`、`go/internal`、`go/pow-solver`、`python/note_ai`、`python/tests`、`scripts`、`tools`、`docs`；另按单文件补充 `release.sh`、`go/build.sh`、`go/pow-solver/build.sh`、`go/internal/web/assets/js/*.js`、`go/internal/web/assets/css/*.css`、`python/scripts/gen_parity_fixtures.py`（这些文件位于被 `assets` 跳过的目录内，需在 `SCAN_FILES` 中显式列出）。

文档关联范围：`knowledge/*.md` 与 `docs/` 下的 Markdown 与原型文件，当前共 128 个源文件、10 份被检查文档。

跳过：`__pycache__`、`.venv`、`node_modules`、`dist`、`build`、`testdata`、`assets` 等。

## 8. 已知边界

- 脚本只按行首模式提取符号，跨行定义的复杂签名可能漏识别。
- 语义描述（"为什么这样设计"）仍需人工维护，`--check` 只能提示受影响章节，不能自动改写。
- 依赖推导依赖正文中的**完整路径字符串**；写简称（如 `config.go`）不会被识别。
- `SYMBOLS.md` 与 `.kb-manifest.json` 是生成物，**不要手工编辑**。