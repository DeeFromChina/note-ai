# 区域契约：右侧插件面板

| 项 | 内容 |
|---|---|
| 归属片段文件 | `go/internal/web/partials/plugin-panel.html`（模板名 `plugin-panel`，由骨架 `index.html` 用 `{{template "plugin-panel" .}}` 引入） |
| 唯一称呼 | 右侧插件面板 |
| 禁用别名 | 右侧栏、右栏、伪浏览器；「插件中心」只是它的第一个固定页签 |
| DOM 锚点 | `#plugin-browser`（`section.browser`） |
| 骨架容器 | 位于 `#app-shell` 内的 `.main-stack` 中，紧接分隔条 `#plugin-resizer` 之后 |

## 包含元素

| 用途 | 选择器 | 说明 |
|---|---|---|
| 收起态圆点导航 | `#browser-rail` | `div.rail-strip` |
| 圆点容器 | `#browser-rail-dots` | 由 `plugins-panel.js` 渲染 |
| 页签条 | `#browser-tabs` | 固定首个页签为插件中心 `note-ai.plugin-center:market` |
| 重载按钮 | `#browser-reload-btn` | 重新加载插件视图 |
| 地址栏 | `#browser-address` | 显示 `plugin://` |
| 视口容器 | `#browser-viewport` | `div.viewport` |
| 隔离 iframe | `#browser-frame` | `sandbox="allow-scripts"`，插件内容全部在此运行 |

## 明确不包含

- 会话列表 `#session-list`、新建主题 `#new-session-btn`、账号区（属左侧栏）。
- 对话输入区 `#composer-form`、消息流 `#chat-stream`、稿件与文章视图（属中间列）。
- 宿主渲染的主题文档面板（本项目已不存在该面板；若未来恢复，不得直接塞进本区域）。
- 插件安装 / 详情模态框 `#plugin-install-modal`、`#plugin-modal`（属全局浮层区）。
- 旧版插件内联视图宿主 `#plugin-view-host`（属全局浮层区，运行时挂到 `.main-stack`）。

## 跨区域交互说明

| 交互 | 涉及区域 | 约束 |
|---|---|---|
| 折叠 / 展开面板 | 中间列标题栏的 `#browser-toggle-btn` | 按钮物理在中间列，行为归属本区域；改动须两处契约同步 |
| 拖拽改宽 | 分隔条 `#plugin-resizer` | 属骨架件，不在本片段内 |
| `mount: "side-nav"` 插件视图 | `#plugin-view-host` | 渲染位置属浮层区；其去留须与左侧栏是否恢复导航一并决策 |

## 验收断言

```bash
# 片段存在且被骨架引入
grep -c '{{template "plugin-panel" .}}' go/internal/web/index.html              # 期望 1
grep -c '{{define "plugin-panel"}}' go/internal/web/partials/plugin-panel.html  # 期望 1

# 包含元素齐备（每个 id 期望 1）
for id in plugin-browser browser-rail browser-rail-dots browser-tabs browser-reload-btn browser-address browser-viewport browser-frame; do
  grep -c "id=\"$id\"" go/internal/web/partials/plugin-panel.html
done

# iframe 沙箱属性不得丢失
grep -c 'sandbox="allow-scripts"' go/internal/web/partials/plugin-panel.html    # 期望 1

# 明确不包含
grep -c 'id="session-list"\|id="chat-stream"\|id="plugin-install-modal"' go/internal/web/partials/plugin-panel.html  # 期望 0
```

## 相关需求

- `FR-UI-08`（区域登记与唯一称呼）
- `FR-NFR-02`（插件隔离，沙箱专项测试）
- `20261211-right-panel-browser.md`（右侧栏改为伪浏览器与固定插件中心）