# 区域契约：全局浮层区

| 项 | 内容 |
|---|---|
| 归属片段文件 | `go/internal/web/partials/overlays.html`（模板名 `overlays`，由骨架 `index.html` 在 `<body>` 顶部用 `{{template "overlays" .}}` 引入） |
| 唯一称呼 | 全局浮层区 |
| 禁用别名 | 弹窗层、遮罩层 |
| DOM 锚点 | `#auth-shell` 与各模态框 / 菜单 / `#toast` / `#plugin-view-host` |
| 骨架位置 | 位于 `#app-shell` **之外**，是 `<body>` 的直接子节点（浮层需覆盖整个页面） |

## 包含元素

### 登录 / 注册

| 用途 | 选择器 |
|---|---|
| 浮层容器 | `#auth-shell` |
| 登录页签 | `#auth-tab-login` |
| 注册页签 | `#auth-tab-register` |
| 表单 | `#auth-form` |
| 用户名 | `#auth-username` |
| 密码 | `#auth-password` |
| 密码显隐 | `#auth-password-toggle` |
| 确认密码容器 | `#auth-confirm-field` |
| 确认密码 | `#auth-password-confirm` |
| 确认密码显隐 | `#auth-password-confirm-toggle` |
| 错误提示 | `#auth-error` |
| 提交按钮 | `#auth-submit` |

### 菜单

| 用途 | 选择器 |
|---|---|
| 会话操作菜单 | `#session-menu` |
| 账号菜单 | `#account-menu` |
| 账号菜单列表 | `#account-menu-list` |

### 模型配置

| 用途 | 选择器 |
|---|---|
| 模态框 | `#llm-config-modal` |
| 关闭 | `#llm-config-close` |
| 状态提示 | `#llm-config-status` |
| API Key | `#llm-config-key` |
| Base URL | `#llm-config-base` |
| 模型下拉 | `#llm-config-model` |
| 获取模型 | `#llm-config-fetch-models` |
| 模型提示 | `#llm-config-model-hint` |
| 超时 | `#llm-config-timeout` |
| 单轮最大 tokens | `#llm-config-max-tokens` |
| 调参提示 | `#llm-config-tuning-hint` |
| 错误提示 | `#llm-config-error` |
| 清除配置 | `#llm-config-clear` |
| 保存配置 | `#llm-config-save` |
| 底部提示 | `#llm-config-tip` |

### 通用确认

| 用途 | 选择器 |
|---|---|
| 模态框 | `#confirm-modal` |
| 标题 | `#confirm-title` |
| 关闭 | `#confirm-close` |
| 正文 | `#confirm-text` |
| 取消 | `#confirm-cancel` |
| 确认 | `#confirm-ok` |

### 插件安装与详情

| 用途 | 选择器 |
|---|---|
| 本地文件选择 | `#plugin-file-input` |
| 安装模态框 | `#plugin-install-modal` |
| 安装标题 | `#plugin-install-title` |
| 安装关闭 | `#plugin-install-close` |
| 中心目录列表 | `#plugin-catalog-list` |
| 中心目录提示 | `#plugin-catalog-hint` |
| 插件地址输入 | `#plugin-url-input` |
| 从地址安装 | `#plugin-url-install` |
| 选择插件包 | `#plugin-file-choose` |
| 详情模态框 | `#plugin-modal` |
| 详情标题 | `#plugin-modal-title` |
| 详情关闭 | `#plugin-modal-close` |
| 详情正文 | `#plugin-modal-body` |

### 轻提示与旧版宿主

| 用途 | 选择器 | 说明 |
|---|---|---|
| 轻提示 | `#toast` | `div.toast` |
| 旧版插件内联视图宿主 | `#plugin-view-host` | 当前片段内**不存在**该节点，由运行时挂到 `.main-stack`；若改为静态声明，必须登记进本契约 |

## 明确不包含

- 三个常驻区与骨架件的结构性元素：`aside.sidebar`、`.main-column`、`#plugin-browser`、`#plugin-resizer`、`#app-shell`。
- 会话列表、消息流、稿件与文章视图的任何内容节点。

## 浮层行为约束

- 浮层只做临时交互，关闭后**不得改变**三个常驻区与骨架件的结构。
- `#plugin-view-host` 是 `mount: "side-nav"` 插件视图的渲染位置，其去留必须与「左侧栏是否恢复导航」一并决策，不得单方面改动。
- 本片段位于 `#app-shell` 之外，因此**不得**依赖 `#app-shell` 内的任何节点作为父容器。

## 验收断言

```bash
# 片段存在且被骨架引入
grep -c '{{template "overlays" .}}' go/internal/web/index.html              # 期望 1
grep -c '{{define "overlays"}}' go/internal/web/partials/overlays.html      # 期望 1

# 骨架中 overlays 必须在 #app-shell 之前（浮层不嵌在页面壳内）
grep -n '{{template "overlays" .}}\|id="app-shell"' go/internal/web/index.html

# 关键浮层齐备（每个 id 期望 1）
for id in auth-shell llm-config-modal confirm-modal plugin-install-modal plugin-modal session-menu account-menu toast; do
  grep -c "id=\"$id\"" go/internal/web/partials/overlays.html
done

# 明确不包含
grep -c 'id="app-shell"\|id="plugin-resizer"\|id="chat-stream"' go/internal/web/partials/overlays.html  # 期望 0
```

## 相关需求

- `FR-UI-08`（区域登记与唯一称呼）
- `20261211-deepseek-login-port.md`（账号绑定相关浮层）