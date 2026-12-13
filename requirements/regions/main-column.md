# 区域契约：中间列

| 项 | 内容 |
|---|---|
| 归属片段文件 | `go/internal/web/partials/main-column.html`（模板名 `main-column`），内部只引用一个视图片段：`view-chat.html`（`view-chat`） |
| 唯一称呼 | 中间列 |
| 禁用别名 | 主区、中间区；「对话区」只指其内部的对话视图 |
| DOM 锚点 | `.main-column`（无 `id`，靠类名定位） |
| 骨架容器 | 位于 `#app-shell` 内的 `.main-stack` 中，是 `.main-stack` 的第一个子节点 |

## 视图互斥显示

由 `switchView` 切换，`state.view` 取 `talk` / `plugin:*`。宿主只保留对话视图，其根节点带 `hidden`；`plugin:*` 由插件在右侧面板内渲染，不占用中间列。

## 包含元素

### 对话视图（`#workspace`，`main.workspace`）

| 用途 | 选择器 |
|---|---|
| 标题 | `#session-title` |
| 更新提示 | `#update-pill` |
| 退出登录 | `#header-logout-btn` |
| 模型配置入口 | `#llm-config-btn` |
| 插件面板折叠开关 | `#browser-toggle-btn` |
| 消息流 | `#chat-stream` |
| 问题导航 | `#chat-nav`、`#chat-nav-rail`、`#chat-nav-list` |
| 输入区 | `#composer-form` |
| 输入框 | `#message-input` |
| 状态文案 | `#status-text` |
| 思考开关 | `#toggle-thinking` |
| 联网开关 | `#toggle-search` |
| 发送按钮 | `#send-button` |
| 引导模板 | `#guide-template` |
| 消息模板 | `#message-template` |

## 明确不包含

- 会话列表 `#session-list`、新建主题 `#new-session-btn`、账号区 `#account-*`（属左侧栏）。
- **稿件视图与文章视图**：宿主不内置。`#works-view`、`#work-filter`、`#work-summary`、`#work-list`、`#article-view`、`#article-body`、`#article-rail`、`#sub-chat`、`#scope-all` 等锚点**一律不得出现在本区域**，对应界面由插件 `note-ai.article-workspace` 在右侧插件面板内提供。
- 右侧插件面板任何元素：`#plugin-browser`、`#browser-rail`、`#browser-rail-dots`、`#browser-tabs`、`#browser-reload-btn`、`#browser-address`、`#browser-viewport`、`#browser-frame`。
- 任何模态框、菜单、`#toast`（属全局浮层区）。
- **例外说明**：`#browser-toggle-btn` 物理位于本区域标题栏，但其行为归属右侧插件面板，改其行为须同时改 `plugin-panel.md`。

## 相邻骨架件

分隔条 `#plugin-resizer` 不在本片段内，直接写在 `index.html` 骨架的 `.main-stack` 里，位于本区域与右侧插件面板之间。

- 锚点：`#plugin-resizer`，`role="separator"`、`aria-orientation="vertical"`
- 职责：拖拽调整右侧插件面板宽度
- 不包含：任何内容渲染

## 验收断言

```bash
# 片段齐备
ls go/internal/web/partials/{main-column,view-chat}.html

# 组合关系正确
grep -c '{{template "view-chat" .}}' go/internal/web/partials/main-column.html      # 期望 1
grep -c '{{template "view-works" .}}' go/internal/web/partials/main-column.html      # 期望 0
grep -c '{{template "view-article" .}}' go/internal/web/partials/main-column.html    # 期望 0

# 明确不包含：宿主不再内置稿件与文章视图
ls go/internal/web/partials/view-works.html go/internal/web/partials/view-article.html  # 期望均不存在
grep -c 'id="works-view"\|id="article-view"' go/internal/web/partials/main-column.html  # 期望 0

# 明确不包含：本区域片段不得出现其他区域根节点
grep -c 'id="session-list"\|id="plugin-browser"\|id="auth-shell"' \
  go/internal/web/partials/view-chat.html   # 期望 0
```

## 相关需求

- `FR-UI-08`（区域登记与唯一称呼）
- `FR-NFR-05`（首屏渲染与首字延迟阈值）