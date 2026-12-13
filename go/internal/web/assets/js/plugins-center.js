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
      ].join("|")
    )
    .join(";");
}

function panelCenterCard(plugin) {
  // 卡片的「打开」按钮只列宿主当前真正可用的入口：panel 视图开右侧页签，
  // side-nav 视图切到宿主对应页面，权限不足或已停用的插件不出现按钮。
  const panelEntries = pluginViewsForPanel().filter((item) => item.pluginId === plugin.id);
  const navEntries = pluginViewsForNav().filter((view) => view.pluginId === plugin.id);
  const tags = [
    plugin.enabled
      ? '<span class="tag tag-ok">已启用</span>'
      : '<span class="tag tag-muted">已停用</span>',
  ];
  if (plugin.running) tags.push('<span class="tag tag-accent">运行中</span>');
  if (plugin.trust === "unverified") tags.push('<span class="tag tag-warn">来源未验证</span>');
  const buttons = [];
  for (const entry of panelEntries) {
    buttons.push(
      `<button class="btn btn-primary" type="button"
        data-center-open="${escapeHtml(plugin.id)}"
        data-center-view="${escapeHtml(entry.view.id)}">打开 ${escapeHtml(entry.view.title || entry.view.id)}</button>`
    );
  }
  for (const view of navEntries) {
    buttons.push(
      `<button class="btn${panelEntries.length ? "" : " btn-primary"}" type="button"
        data-center-open="${escapeHtml(plugin.id)}"
        data-center-view="${escapeHtml(view.id)}">打开 ${escapeHtml(view.title || view.id)}</button>`
    );
  }
  const actions = buttons.length
    ? buttons.join("")
    : plugin.enabled
      ? '<span class="tag tag-muted">缺少权限，无可用入口</span>'
      : '<span class="tag tag-muted">启用后可打开</span>';
  const manage = [
    { action: "detail", label: "详情" },
    { action: "toggle", label: plugin.enabled ? "停用" : "启用" },
    { action: "run", label: plugin.running ? "停止" : "启动" },
    { action: "uninstall", label: "卸载" },
  ]
    .map(
      (item) => `<button class="btn btn-ghost" type="button"
        data-center-action="${item.action}"
        data-center-plugin="${escapeHtml(plugin.id)}">${item.label}</button>`
    )
    .join("");
  return `
    <article class="card" data-center-plugin-id="${escapeHtml(plugin.id)}">
      <div class="card-top">
        <strong>${escapeHtml(plugin.name || plugin.id)}</strong>
        <span class="ver">v${escapeHtml(plugin.version || "0.0.0")}</span>
      </div>
      <div class="tags">${tags.join("")}</div>
      <p>${escapeHtml(plugin.summary || "暂无简介")}</p>
      <div class="card-actions">${actions}</div>
      <div class="card-manage">${manage}</div>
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
:root{--accent:${PANEL_ACCENT};--text:#1f2229;--muted:#8a9099;--line:#e6e8eb;--soft:#f7f8fa}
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
.btn:disabled{opacity:.5;cursor:not-allowed}
.btn-ghost{color:var(--muted)}
main{padding:16px 18px 24px;display:grid;gap:10px}
.block-head{display:flex;align-items:center;gap:8px;margin-bottom:2px}
.block-head h3{margin:0;font-size:12.5px;font-weight:600}
.block-head .count{font-size:11px;color:var(--muted)}
.card{border:1px solid var(--line);border-radius:10px;padding:11px 13px;background:#fff;display:grid;gap:7px}
.card-top{display:flex;align-items:center;gap:8px}
.card-top strong{font-size:12.5px;font-weight:500;flex:1;min-width:0}
.card-top .ver{font-size:10.5px;color:var(--muted)}
.tags{display:flex;flex-wrap:wrap;gap:6px}
.card p{margin:0;font-size:11.5px;color:var(--muted);line-height:1.7}
.card-actions{display:flex;flex-wrap:wrap;gap:8px}
.card-manage{display:flex;flex-wrap:wrap;gap:8px;padding-top:7px;border-top:1px solid var(--soft)}
.tag{font-size:10.5px;padding:1px 7px;border-radius:999px;white-space:nowrap;border:1px solid transparent}
.tag-ok{color:#0f7b4f;background:#e9f7ef;border-color:rgba(15,123,79,.2)}
.tag-warn{color:#b7791f;background:#fff7e6;border-color:rgba(183,121,31,.22)}
.tag-accent{color:var(--accent);background:#f2f4ff;border-color:rgba(77,107,254,.2)}
.tag-muted{color:var(--muted);background:var(--soft);border-color:var(--line)}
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