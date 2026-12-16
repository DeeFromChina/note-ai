// ===== 右侧伪浏览器：插件中心（宿主内置固定页签）=====
// 插件中心不是已安装插件：它的内容由宿主按当前安装态直接生成，
// 页签恒排第一位、不可关闭，保证面板里任何时刻都至少有一个可用的落地页。

const PANEL_CENTER_PLUGIN_ID = "note-ai.plugin-center";
const PANEL_CENTER_VIEW_ID = "market";
const PANEL_CENTER_TITLE = "插件中心";
const PANEL_CENTER_TAB_ID = `${PANEL_CENTER_PLUGIN_ID}:${PANEL_CENTER_VIEW_ID}`;

let panelCenterSignature = "";

function panelCenterTab() {
  return {
    id: PANEL_CENTER_TAB_ID,
    pluginId: PANEL_CENTER_PLUGIN_ID,
    viewId: PANEL_CENTER_VIEW_ID,
    title: PANEL_CENTER_TITLE,
    pinned: true,
  };
}

function ensurePinnedPanelTab() {
  const center = panelCenterTab();
  const index = state.panelTabs.findIndex((tab) => tab.pinned);
  if (index < 0) {
    state.panelTabs.unshift(center);
    return;
  }
  state.panelTabs[index] = center;
  if (index !== 0) {
    state.panelTabs.splice(index, 1);
    state.panelTabs.unshift(center);
  }
}

function activatePanelCenter(options = {}) {
  ensurePinnedPanelTab();
  state.panelActiveId = PANEL_CENTER_TAB_ID;
  if (options.expand !== false) setPanelCollapsed(false);
  renderPanelTabs();
  renderPanelFrame();
}

// panelCenterSignatureOf 把插件中心页需要展示的状态压成一个字符串，
// 用来判断「装了什么、启停状态变没变」，只有变化时才重建 iframe 内容。
function panelCenterSignatureOf() {
  return pluginRuntime.installed
    .map((plugin) =>
      [
        plugin.id,
        plugin.version || "",
        plugin.enabled ? 1 : 0,
        plugin.running ? 1 : 0,
        (plugin.granted_permissions || []).join(","),
        (plugin.views || [])
          .map((view) => `${view.id}:${view.mount || "side-nav"}`)
          .join(","),
        (pluginRuntime.views || [])
          .filter((view) => view.pluginId === plugin.id)
          .map((view) => `${view.id}:${view.mount || "side-nav"}`)
          .join(","),
      ].join("|")
    )
    .join(";");
}

// panelCenterIcons 是插件中心卡片用到的内联 SVG 图标（fill/stroke 均用 currentColor），
// 不引入图标库、不使用 emoji，颜色随 CSS 变量与 .st / .icon-btn 的颜色类变化。
const panelCenterIcons = {
  "dot-filled": '<circle cx="4" cy="4" r="3" fill="currentColor" stroke="none"/>',
  "dot-hollow": '<circle cx="4" cy="4" r="2.6" fill="none" stroke="currentColor" stroke-width="1.5"/>',
  "warn": '<path d="M4 1 7.5 7h-7L4 1Z" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"/><line x1="4" y1="3.4" x2="4" y2="5.2" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/><circle cx="4" cy="6.2" r="0.6" fill="currentColor" stroke="none"/>',
  "info": '<circle cx="6" cy="6" r="4.4" fill="none" stroke="currentColor" stroke-width="1.4"/><path d="M6 6v3M6 3.4v.01" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/>',
  "power": '<path d="M6 1.8v3" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/><path d="M3.4 3.4a3.7 3.7 0 1 0 5.2 0" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/>',
  "play": '<path d="M3.4 2.3 9 6l-5.6 3.7V2.3Z" fill="currentColor" stroke="none"/>',
  "stop": '<rect x="2.7" y="2.7" width="6.6" height="6.6" rx="1.2" fill="currentColor" stroke="none"/>',
  "trash": '<path d="M2.5 3.5h7M4.8 3.5V2.3a1 1 0 0 1 1-1h0.4a1 1 0 0 1 1 1v1.2M3.3 3.5l0.4 6a1 1 0 0 0 1 0.9h2.6a1 1 0 0 0 1-0.9l0.4-6M5.2 5.2v2.8M6.8 5.2v2.8" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/>',
  "key": '<circle cx="4.6" cy="4.6" r="2.2" fill="none" stroke="currentColor" stroke-width="1.4"/><path d="M6.2 6.2 10 10M8.7 8.7l1.1 1.1" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/>',
  "open": '<path d="M5 3H2.8a0.8 0.8 0 0 0-0.8 0.8v5.4a0.8 0.8 0 0 0 0.8 0.8h5.4a0.8 0.8 0 0 0 0.8-0.8V6M7 3h3v3M10 3 5.5 7.5" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/>',
};

const panelCenterIconViewBox = {
  "dot-filled": "0 0 8 8",
  "dot-hollow": "0 0 8 8",
  "warn": "0 0 8 8",
  "info": "0 0 12 12",
  "power": "0 0 12 12",
  "play": "0 0 12 12",
  "stop": "0 0 12 12",
  "trash": "0 0 12 12",
  "key": "0 0 12 12",
  "open": "0 0 12 12",
};

function panelCenterIcon(name, size = 12) {
  return `<svg viewBox="${panelCenterIconViewBox[name]}" width="${size}" height="${size}" aria-hidden="true">${panelCenterIcons[name]}</svg>`;
}

// panelCenterStatus 把状态压成「图标 + 颜色」元素，每种状态带 title 与 aria-label，
// 颜色不作为唯一识别手段。绿=已启用、灰=已停用、蓝=运行中、橙=来源未验证。
function panelCenterStatus(plugin) {
  const items = [];
  if (plugin.enabled) {
    items.push(`<span class="st st-enabled" title="已启用" aria-label="已启用" role="img">${panelCenterIcon("dot-filled", 8)}</span>`);
  } else {
    items.push(`<span class="st st-disabled" title="已停用" aria-label="已停用" role="img">${panelCenterIcon("dot-hollow", 8)}</span>`);
  }
  if (plugin.running) {
    items.push(`<span class="st st-running" title="运行中" aria-label="运行中" role="img">${panelCenterIcon("dot-filled", 8)}</span>`);
  }
  if (plugin.trust === "unverified") {
    items.push(`<span class="st st-unverified" title="来源未验证" aria-label="来源未验证" role="img">${panelCenterIcon("warn", 12)}</span>`);
  }
  return items.join("");
}

// panelCenterManageButton 生成纯图标管理按钮，label 仅作为 title/aria-label，不进可见文字。
function panelCenterManageButton(action, label, iconName, colorCls, plugin) {
  return `<button class="icon-btn ${colorCls}" type="button"
    data-center-action="${action}"
    data-center-plugin="${escapeHtml(plugin.id)}"
    title="${label}" aria-label="${label}">${panelCenterIcon(iconName)}</button>`;
}

function panelCenterCard(plugin) {
  // 卡片的「打开」按钮只列右侧伪浏览器真正能承载的视图：只要有 entry 且权限满足就出现。
  // 「打开」不再区分 mount，统一开右侧页签，所以这里只需一份清单，不会出现重复按钮。
  const openableEntries = pluginViewsOpenableInPanel().filter((item) => item.pluginId === plugin.id);
  const status = panelCenterStatus(plugin);
  const buttons = [];
  for (const entry of openableEntries) {
    buttons.push(
      `<button class="btn btn-primary" type="button"
        data-center-open="${escapeHtml(plugin.id)}"
        data-center-view="${escapeHtml(entry.view.id)}">${panelCenterIcon("open")} 打开</button>`
    );
  }
  const actions = buttons.length
    ? buttons.join("")
    : plugin.enabled
      ? `<button class="btn" type="button"
        data-center-action="grant"
        data-center-plugin="${escapeHtml(plugin.id)}">${panelCenterIcon("key")} 去授权</button>`
      : '<span class="hint">启用后可打开</span>';
  const manage = [
    { action: "detail", label: "详情", icon: "info", cls: "" },
    { action: "toggle", label: plugin.enabled ? "停用" : "启用", icon: "power", cls: plugin.enabled ? "warm" : "ok" },
    { action: "run", label: plugin.running ? "停止" : "启动", icon: plugin.running ? "stop" : "play", cls: plugin.running ? "warm" : "ok" },
    { action: "uninstall", label: "卸载", icon: "trash", cls: "danger" },
  ]
    .map((item) => panelCenterManageButton(item.action, item.label, item.icon, item.cls, plugin))
    .join("");
  return `
    <article class="card" data-center-plugin-id="${escapeHtml(plugin.id)}">
      <div class="card-top">
        <strong>${escapeHtml(plugin.name || plugin.id)}</strong>
        <span class="st-row">${status}</span>
        <span class="ver">v${escapeHtml(plugin.version || "0.0.0")}</span>
      </div>
      <p>${escapeHtml(plugin.summary || "暂无简介")}</p>
      <div class="card-actions">
        <span class="action-main">${actions}</span>
        <span class="grow"></span>
        ${manage}
      </div>
    </article>`;
}

// panelCenterShell 生成插件中心页：宿主内置页签，内容由宿主按已安装插件实时生成。
// 与插件视图一样跑在隔离 iframe 内，按钮只通过 postMessage 请求宿主执行动作。
function panelCenterShell() {
  const plugins = pluginRuntime.installed;
  const cards = plugins.map(panelCenterCard).join("");
  const body = plugins.length
    ? cards
    : '<p class="empty">还没有安装插件。点击右上角「安装插件」，可从插件中心、插件地址或本地文件安装。</p>';
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<style>
:root{--accent:${PANEL_ACCENT};--accent-strong:#3d5bf0;--text:#1f2229;--muted:#8a9099;--line:#e6e8eb;--soft:#f7f8fa}
*{box-sizing:border-box}
body{margin:0;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC","Microsoft YaHei",sans-serif;color:var(--text);background:#fff;font-size:13px;-webkit-font-smoothing:antialiased}
header{display:flex;align-items:center;gap:10px;padding:14px 18px;border-bottom:1px solid var(--line)}
.mark{width:26px;height:26px;border-radius:8px;background:var(--accent);color:#fff;display:grid;place-items:center;font-weight:600;font-size:13px}
header h2{margin:0;font-size:14px;font-weight:600}
header .sub{font-size:11.5px;color:var(--muted)}
header .grow{flex:1}
.btn{padding:6px 12px;border-radius:8px;border:1px solid var(--line);background:#fff;cursor:pointer;font-size:12px;color:inherit}
.btn:hover{background:var(--soft)}
.btn-primary{background:var(--accent);border-color:var(--accent);color:#fff}
.btn-primary:hover{background:var(--accent-strong);border-color:var(--accent-strong)}
.btn:disabled{opacity:.5;cursor:not-allowed}
.btn-ghost{color:var(--muted)}
main{padding:16px 18px 24px;display:grid;gap:10px}
.block-head{display:flex;align-items:center;gap:8px;margin-bottom:2px}
.block-head h3{margin:0;font-size:12.5px;font-weight:600}
.block-head .count{font-size:11px;color:var(--muted)}
.card{border:1px solid var(--line);border-radius:10px;padding:10px 13px;background:#fff;display:grid;gap:6px}
.card-top{display:flex;align-items:center;gap:8px}
.card-top strong{font-size:12.5px;font-weight:500;flex:1;min-width:0}
.card-top .ver{font-size:10.5px;color:var(--muted)}
.st-row{display:inline-flex;align-items:center;gap:5px}
.st{display:inline-flex;align-items:center;justify-content:center;line-height:0}
.st-enabled{color:#0f7b4f}
.st-disabled{color:var(--muted)}
.st-running{color:#2f6fed}
.st-unverified{color:#b7791f}
.card p{margin:0;font-size:11.5px;color:var(--muted);line-height:1.7}
.card-actions{display:flex;align-items:center;gap:7px}
.card-actions .action-main{display:inline-flex;flex-wrap:wrap;gap:7px}
.card-actions .grow{flex:1}
.hint{font-size:11px;color:var(--muted)}
.icon-btn{display:inline-flex;align-items:center;justify-content:center;width:26px;height:26px;padding:0;border-radius:7px;border:1px solid var(--line);background:#fff;cursor:pointer;color:var(--muted)}
.icon-btn:hover{background:var(--soft)}
.icon-btn.ok{color:#0f7b4f;border-color:rgba(15,123,79,.25)}
.icon-btn.ok:hover{background:#e9f7ef}
.icon-btn.warm{color:#b7791f;border-color:rgba(183,121,31,.25)}
.icon-btn.warm:hover{background:#fff7e6}
.icon-btn.danger{color:#c0392b;border-color:rgba(192,57,43,.25)}
.icon-btn.danger:hover{background:#fdf2f0}
.empty{margin:8px 0;font-size:12px;color:var(--muted);line-height:1.8}
footer{padding:12px 18px;border-top:1px solid var(--line);font-size:11px;color:var(--muted);line-height:1.8}
</style></head>
<body>
<header>
  <div class="mark">插</div>
  <div>
    <h2>${PANEL_CENTER_TITLE}</h2>
    <div class="sub"></div>
  </div>
  <div class="grow"></div>
  <button class="btn" type="button" data-center-llm-config="1">模型配置</button>
  <button class="btn btn-primary" type="button" data-center-install="1">安装插件</button>
</header>
<main>
  <div class="block-head"><h3>已安装插件</h3><span class="count">${plugins.length}</span></div>
  ${body}
</main>
<footer>
  插件中心的卡片由宿主按已安装插件生成；「打开」「安装插件」通过 postMessage 回传宿主执行，本页面没有宿主同源权限。
</footer>
<script>
document.addEventListener("click", function (event) {
  var open = event.target.closest("[data-center-open]");
  if (open) {
    parent.postMessage({
      source: "note-ai-plugin",
      type: "open-view",
      pluginId: open.dataset.centerOpen,
      viewId: open.dataset.centerView
    }, "*");
    return;
  }
  var action = event.target.closest("[data-center-action]");
  if (action) {
    parent.postMessage({
      source: "note-ai-plugin",
      type: "plugin-action",
      pluginId: "${PANEL_CENTER_PLUGIN_ID}",
      targetId: action.dataset.centerPlugin,
      action: action.dataset.centerAction
    }, "*");
    return;
  }
  if (event.target.closest("[data-center-llm-config]")) {
    parent.postMessage({ source: "note-ai-plugin", type: "open-llm-config", pluginId: "${PANEL_CENTER_PLUGIN_ID}" }, "*");
    return;
  }
  if (event.target.closest("[data-center-install]")) {
    parent.postMessage({ source: "note-ai-plugin", type: "open-install", pluginId: "${PANEL_CENTER_PLUGIN_ID}" }, "*");
  }
});
<\/script>
</body></html>`;
}