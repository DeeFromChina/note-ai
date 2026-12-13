# 区域契约：左侧栏

| 项 | 内容 |
|---|---|
| 归属片段文件 | `go/internal/web/partials/sidebar.html`（模板名 `sidebar`，由骨架 `index.html` 用 `{{template "sidebar" .}}` 引入） |
| 唯一称呼 | 左侧栏 |
| 禁用别名 | 侧边栏、左侧菜单、左栏、左侧导航、导航栏 |
| DOM 锚点 | `aside.sidebar`（无 `id`，靠类名定位） |
| 骨架容器 | 位于 `#app-shell` 内，是 `#app-shell` 的第一个直接子节点 |

## 包含元素

| 用途 | 选择器 | 说明 |
|---|---|---|
| 品牌区 | `#brand-home` | `button.brand.brand-button`，回到欢迎页 |
| 新建主题 | `#new-session-btn` | `button.new-session` |
| 会话列表 | `#session-list` | 会话项由 `#session-item-template` 克隆生成 |
| 会话项模板 | `#session-item-template` | `<template>`，`switchView` 不涉及 |
| 账号区 | `#account-btn` | 外层按钮 |
| 账号头像 | `#account-avatar` | 文字首字母 |
| 账号名称 | `#account-name` | 未绑定时显示「DeepSeek 未绑定」 |
| 账号副标题 | `#account-sub` | 未绑定时显示「点击绑定账号」 |

## 明确不包含

- **视图切换导航 `#side-nav`** 及其按钮（「会话」「稿件与计划」）与计数 `#nav-talk-count` / `#nav-work-count` / `#nav-plugin-count`。**该导航已于 2026-12-13 按 `RQ-20261213-01` 删除**，本片段不得再出现 `side-nav`、`.side-nav-item` 或上述任一计数 `id`。删除依据为 `FR-UI-09` 与用户 2026-12-13 指令「左侧菜单的导航区域去掉」，理由为稿件与计划、稿件均改由插件中心统一提供，会话按钮失去导航后亦多余。
- 稿件列表 `#work-list`、汇总 `#work-summary`、筛选 `#work-filter`。
- 插件入口与右侧插件面板任何元素（`#browser-*`、`#plugin-browser`）。
- 任何模态框、菜单、`#toast`（均属全局浮层区）。
- 分隔条 `#plugin-resizer`。

## 验收断言

```bash
# 片段存在且被骨架引入
grep -c '{{template "sidebar" .}}' go/internal/web/index.html   # 期望 1
grep -c '{{define "sidebar"}}' go/internal/web/partials/sidebar.html  # 期望 1

# 包含元素齐备（每个 id 期望 1）
for id in brand-home new-session-btn session-list account-btn account-avatar account-name account-sub session-item-template; do
  grep -c "id=\"$id\"" go/internal/web/partials/sidebar.html
done

# 明确不包含：本片段不得出现其他区域的根节点
grep -c 'id="chat-stream"\|id="plugin-browser"\|id="work-list"\|id="article-view"' go/internal/web/partials/sidebar.html  # 期望 0

# 已删除的视图切换导航：本片段必须 0 命中
grep -c 'side-nav\|nav-talk-count\|nav-work-count\|nav-plugin-count' go/internal/web/partials/sidebar.html  # 期望 0
```

## 相关需求

- `FR-UI-08`（区域登记与唯一称呼）
- `FR-UI-09`（左侧栏不含 `#side-nav`，已于 2026-12-13 由 `RQ-20261213-01` 实现）