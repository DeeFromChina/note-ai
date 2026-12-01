---
name: "project-kb"
description: "Locates code via the pre-built index in knowledge/ instead of global scanning, and keeps it in sync with source. Invoke when asked where something is implemented, when starting work in an unfamiliar area, or after renaming/adding/deleting functions or classes."
---

# Project Knowledge Base

本项目在 `knowledge/` 下维护一套**代码定位索引**。本 skill 提供两个动作：`query`（查）与 `sync`（同步）。

核心原则：**先查表，后读码，最后才兜底搜索**。

## When to Use

| 场景 | 动作 |
|---|---|
| 用户问"XX 在哪实现 / 哪个文件负责 XX" | `query` |
| 开始修改不熟悉的模块 | `query` |
| 用户问某接口 / 配置项 / 报错含义 | `query` |
| 改完代码涉及函数或类的新增/删除/重命名 | `sync`（强制） |
| 用户问"知识库是不是过时了" | `sync` |
| 索引查不到，走 Grep 才找到 | 回写索引 |

## 动作一：query

### 第 1 步：查路由表

读 `knowledge/INDEX.md`，按问题性质选表：

| 表 | 适用 |
|---|---|
| 表 A（按任务查） | "我想改 XX 功能"、"XX 在哪实现" |
| 表 B（按模块查） | "某目录是干什么的" |
| 表 C（按符号查） | 已知函数名，找文件 → 查 `SYMBOLS.md` |
| 表 D（按问题类型查） | 接口 / 配置 / 时序 / 术语 |

### 第 2 步：解析锚点

| 锚点 | 做法 |
|---|---|
| `符号:名称` | 在目标文件搜 `func 名称` / `type 名称` / `def 名称`；精确行号查 `knowledge/SYMBOLS.md` |
| `章节:标题` | 在目标文件搜该标题 |
| `文件全文` | 直接读该文件（多用于短文件） |

**只读锚点附近的相关片段**，不要整文件通读，更不要顺手扫描全项目。

### 第 3 步：未命中才兜底

索引未覆盖时，才使用 Grep / SearchCodebase。

### 第 4 步：回写闭环

兜底搜索得到有效结果后，把新条目补进 `knowledge/INDEX.md` 对应子表：

```
| 我想… | 目标文件 | 锚点 |
|---|---|---|
| <用户的问题> | <相对仓库根的路径> | 符号:<真实符号名> |
```

规则：
- 路径相对仓库根、完整（如 `go/internal/deepseek/pow.go`）
- 锚点写**真实符号名**，禁止写行号
- 涉及新文件时同步更新 INDEX 头部 `<!-- kb-sources: ... -->`
- 补完运行 `python3 tools/kb_sync.py --update`

### query 输出格式

1. **结论**：文件路径 + 符号名
2. **位置**：可点击的代码引用（含行号范围）
3. **依据**：命中的是哪张表、哪个条目
4. 走了兜底则明确说明"索引未覆盖，已回写"

## 动作二：sync

| 步骤 | 命令 / 动作 |
|---|---|
| 1. 检测漂移 | `python3 tools/kb_sync.py --check` |
| 2. 有变更则重建 | `python3 tools/kb_sync.py --update` |
| 3. 复核语义章节 | 按 `--check` 提示复核受影响的 L2 文档描述 |
| 4. 校验断链 | `python3 tools/kb_sync.py --verify`（必须 0 断链） |
| 5. 回报摘要 | 说明更新了哪些文档、是否复核 |

### 文档与代码的关联

`--check` 能准确报出"改了这个源文件，哪几份文档需要复核"，靠的是自动推导：

- `--update` 扫描每份知识库文档正文，**把正文中出现的完整源文件路径登记为它的依赖**，写入 `.kb-manifest.json` 的 `kbMap`。
- 同时自动回写文档头部的 `<!-- kb-sources: ... -->`，保证声明与正文永久一致。
- 因此**不需要手工维护 `kb-sources` 注释**：在正文写出完整路径（如 `go/internal/config/config.go`）即可被关联。
- `SYMBOLS.md` 是生成物，不参与推导，避免噪声。
- 注意：写简称（`config.go`）不会被识别，必须是相对仓库根的完整路径。

## 硬规则

1. 涉及代码定位时，**先读 `knowledge/INDEX.md`**，禁止直接全局搜索。
2. INDEX 未命中才用 Grep / SearchCodebase，命中后**必须**回写 INDEX。
3. 修改代码后若涉及符号增删改，**必须**跑 `--update` 与 `--verify`。
4. `SYMBOLS.md` 与 `.kb-manifest.json` 是生成物，**不要手工编辑**。
5. 人工文档与 INDEX **禁止写行号**，只写符号名。