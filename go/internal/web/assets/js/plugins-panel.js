// ===== 右侧伪浏览器面板：承载 mount 为 panel 的插件视图 =====
// panel 视图的资源与脚本不进宿主文档，全部运行在 sandbox="allow-scripts" 的隔离 iframe 内；
// 宿主能力通过 postMessage RPC 按权限开放，插件读不到宿主 DOM、会话列表与本地凭据。

const PANEL_MIN_WIDTH = 360;
const PANEL_MAX_RATIO = 0.72;
const CHAT_MAIN_MIN_WIDTH = 575;
const PANEL_ACCENT = "#4d6bfe";
// 插件中心（宿主内置固定页签）的常量、页签规则与页面生成在 plugins-center.js。

function pluginViewsForPanel() {
  const enabled = enabledPluginIds();
  const items = [];
  for (const plugin of pluginRuntime.installed) {
    if (!enabled.has(plugin.id)) continue;
    for (const view of plugin.views || []) {
      if ((view.mount || "side-nav") !== "panel") continue;
      const wrapped = Object.assign({ pluginId: plugin.id }, view);
      if (!viewRequirementsMet(wrapped)) continue;
      items.push({ pluginId: plugin.id, plugin, view });
    }
  }
  return items;
}

function panelTabId(pluginId, viewId) {
  return `${pluginId}:${viewId}`;
}

function parsePanelTabId(id) {
  const parts = String(id || "").split(":");
  return { pluginId: parts[0] || "", viewId: parts.slice(1).join(":") };
}

function findPanelTab(id) {
  return state.panelTabs.find((tab) => tab.id === id) || null;
}

function activePanelTab() {
  return findPanelTab(state.panelActiveId);
}

function openPanelTab(pluginId, viewId, options = {}) {
  if (pluginId === PANEL_CENTER_PLUGIN_ID) {
    activatePanelCenter(options);
    return;
  }
  const entry = pluginViewsForPanel().find(
    (item) => item.pluginId === pluginId && (!viewId || item.view.id === viewId)
  );
  if (!entry) return;
  const id = panelTabId(entry.pluginId, entry.view.id);
  if (!findPanelTab(id)) {
    state.panelTabs.push({
      id,
      pluginId: entry.pluginId,
      viewId: entry.view.id,
      title: entry.view.title || entry.view.id,
    });
  }
  state.panelActiveId = id;
  if (options.expand !== false) setPanelCollapsed(false);
  renderPanelTabs();
  renderPanelFrame();
}

function closePanelTab(id) {
  const index = state.panelTabs.findIndex((tab) => tab.id === id);
  if (index < 0) return;
  // 固定页签不可关闭：插件中心是面板的唯一内置入口，关掉就再没有打开的途径。
  if (state.panelTabs[index].pinned) return;
  state.panelTabs.splice(index, 1);
  if (state.panelActiveId === id) {
    const next = state.panelTabs[index] || state.panelTabs[index - 1] || state.panelTabs[0] || null;
    state.panelActiveId = next ? next.id : null;
  }
  renderPanelTabs();
  renderPanelFrame();
}

function renderPanelTabs() {
  const strip = elements.browserTabs;
  if (!strip) return;
  strip.innerHTML = "";
  for (const tab of state.panelTabs) {
    const node = document.createElement("div");
    node.className = "tab" + (tab.id === state.panelActiveId ? " active" : "");
    node.dataset.id = tab.id;
    const dot = document.createElement("span");
    dot.className = "dot";
    const label = document.createElement("span");
    label.className = "label";
    label.textContent = tab.title;
    node.append(dot, label);
    if (tab.pinned) {
      const pin = document.createElement("span");
      pin.className = "pin";
      pin.textContent = "固定";
      node.appendChild(pin);
    } else {
      const close = document.createElement("button");
      close.type = "button";
      close.className = "close";
      close.dataset.close = tab.id;
      close.title = "关闭此页";
      close.textContent = "\u00d7";
      node.appendChild(close);
    }
    strip.appendChild(node);
  }
  renderPanelRailDots();
}

function renderPanelRailDots() {
  const rail = elements.browserRailDots;
  if (!rail) return;
  rail.innerHTML = "";
  for (const tab of state.panelTabs) {
    const dot = document.createElement("button");
    dot.type = "button";
    dot.className = "rail-dot";
    dot.dataset.id = tab.id;
    dot.title = tab.title;
    dot.style.background = PANEL_ACCENT;
    dot.style.opacity = tab.id === state.panelActiveId ? "1" : "0.45";
    rail.appendChild(dot);
  }
}

function setPanelCollapsed(collapsed) {
  state.panelCollapsed = Boolean(collapsed);
  if (elements.pluginBrowser) {
    elements.pluginBrowser.classList.toggle("collapsed", state.panelCollapsed);
  }
  if (elements.pluginResizer) {
    elements.pluginResizer.classList.toggle("collapsed", state.panelCollapsed);
  }
  if (elements.browserToggleButton) {
    const expanded = state.panelCollapsed ? "false" : "true";
    const label = state.panelCollapsed ? "展开插件面板" : "收起插件面板";
    elements.browserToggleButton.setAttribute("aria-expanded", expanded);
    elements.browserToggleButton.setAttribute("aria-label", label);
    elements.browserToggleButton.setAttribute("title", label);
    elements.browserToggleButton.textContent = state.panelCollapsed ? "‹" : "›";
  }
}

// iframe 内的桥脚本：把宿主能力包成 NoteAI.host，插件只能通过 RPC 取数据。
function panelBridgeScript(plugin, view) {
  const pluginIdJson = JSON.stringify(plugin.id).replaceAll("<", "\\u003c");
  const viewIdJson = JSON.stringify(view.id).replaceAll("<", "\\u003c");
  const settingsJson = JSON.stringify(plugin.values || {}).replaceAll("<", "\\u003c");
  const sessionJson = JSON.stringify(currentPersistedSessionId()).replaceAll("<", "\\u003c");
  return `<script>
(function () {
  var pending = new Map();
  var seq = 0;
  var pluginId = ${pluginIdJson};
  var viewId = ${viewIdJson};
  var settings = ${settingsJson};
  var sessionId = ${sessionJson};
  function call(method, params) {
    return new Promise(function (resolve, reject) {
      var id = "rpc-" + (++seq);
      pending.set(id, { resolve: resolve, reject: reject });
      parent.postMessage({
        source: "note-ai-plugin", type: "rpc", id: id, pluginId: pluginId,
        method: method, params: params || {}
      }, "*");
    });
  }
  function notify(type, payload) {
    parent.postMessage(Object.assign({ source: "note-ai-plugin", type: type, pluginId: pluginId }, payload || {}), "*");
  }
  window.addEventListener("message", function (event) {
    var data = event.data;
    if (!data || data.source !== "note-ai-host") return;
    if (data.type === "session-changed") {
      sessionId = data.sessionId || "";
      return;
    }
    if (data.type !== "rpc-result") return;
    var entry = pending.get(data.id);
    if (!entry) return;
    pending.delete(data.id);
    if (typeof data.sessionId === "string") sessionId = data.sessionId;
    if (data.ok) entry.resolve(data.result);
    else entry.reject(new Error(data.error || "调用失败"));
  });
  var host = {
    version: "v1",
    pluginId: pluginId,
    viewId: viewId,
    settings: settings,
    locale: "zh-CN",
    api: {
      fetch: function (path, init) {
        return call("fetch", { path: path, init: init || {} }).then(function (res) {
          return {
            ok: Boolean(res.ok),
            status: res.status || 0,
            headers: {
              get: function (name) {
                return (res.headers && res.headers[String(name).toLowerCase()]) || null;
              }
            },
            text: function () { return Promise.resolve(res.body || ""); },
            json: function () {
              return Promise.resolve(res.body || "").then(function (text) { return JSON.parse(text); });
            }
          };
        });
      }
    },
    currentSessionId: function () { return sessionId; },
    composer: {
      // 只写不读：插件能往输入框插提示词，但拿不到用户已经输入的内容。
      insert: function (text, options) {
        var opts = options || {};
        return call("composer.insert", {
          text: String(text || ""),
          mode: opts.mode || "append",
          marker: opts.marker || ""
        });
      }
    },
    toast: function (text) { notify("toast", { text: String(text) }); },
    openSession: function (id) { notify("open-session", { sessionId: String(id || "") }); },
    openView: function (id) { notify("open-view", { viewId: String(id || "") }); },
    register: function (plugin) {
      var root = document.getElementById("note-ai-panel-root");
      if (!root || !plugin) return;
      var views = plugin.views || [];
      var target = null;
      for (var i = 0; i < views.length; i++) {
        if (views[i] && views[i].id === viewId) { target = views[i]; break; }
      }
      if (!target) {
        for (var j = 0; j < views.length; j++) {
          if (views[j] && (views[j].mount === "panel" || !views[j].mount)) { target = views[j]; break; }
        }
      }
      if (!target || typeof target.render !== "function") return;
      try {
        target.render(root, host);
      } catch (error) {
        root.textContent = "插件渲染失败：" + ((error && error.message) || error);
      }
    }
  };
  window.NoteAI = { host: host };
})();
<\/script>`;
}

// panelPageShell 生成隔离 iframe 的完整页面：插件自己的样式与入口脚本在此执行。
// 插件资源由宿主带登录态预取后内联，而不是让 iframe 直接请求：
// sandbox="allow-scripts" 的 iframe 是 opaque origin，SameSite=Lax 的登录 Cookie
// 不会随它的子资源请求发送，直接 <link>/<script src> 会被 requireLogin 拦成 401。
function panelPageShell(plugin, view, bundle) {
  const name = escapeHtml(plugin.name || plugin.id);
  const idText = escapeHtml(plugin.id);
  const viewTitle = escapeHtml(view.title || view.id);
  const mark = escapeHtml(String(plugin.name || plugin.id).slice(0, 1));
  const granted = (plugin.granted_permissions || [])
    .map((permission) => `<span class="tag tag-accent">${escapeHtml(permission)}</span>`)
    .join("");
  const styles = (bundle.styles || [])
    .join("\n")
    .replace(/<\/style/gi, "<\\/style");
  const entry = (bundle.entry || "").replace(/<\/script/gi, "<\\/script");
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
.tag{font-size:10.5px;padding:1px 7px;border-radius:999px;white-space:nowrap;border:1px solid rgba(77,107,254,.2);color:var(--accent);background:#f2f4ff}
main{padding:16px 18px 24px;display:grid;gap:18px}
footer{padding:12px 18px;border-top:1px solid var(--line);font-size:11px;color:var(--muted);line-height:1.8}
</style>
<style>${styles}</style>
</head>
<body>
<header>
  <div class="mark">${mark}</div>
  <div>
    <h2>${viewTitle}</h2>
    <div class="sub">${name} · ${idText} · 独立 iframe 运行</div>
  </div>
  <div class="grow"></div>
  ${granted}
</header>
<main id="note-ai-panel-root"></main>
<footer>
  本页面运行在 <code>sandbox="allow-scripts"</code> 的隔离 iframe 中：可以渲染与执行自身脚本，但没有宿主同源权限，读不到左侧会话列表、宿主 DOM 与本地凭据。数据只能通过 <code>NoteAI.host.api.fetch</code> 按权限获取。
</footer>
${panelBridgeScript(plugin, view)}
<script>${entry}</script>
</body></html>`;
}

// loadPanelBundle 在宿主上下文里用带登录态的 apiFetch 取插件样式与入口脚本，
// 结果按 插件:视图 缓存，卸载插件时由 prunePluginRegistrations 清理。
async function loadPanelBundle(plugin, view, force = false) {
  const key = panelTabId(plugin.id, view.id);
  if (!force && pluginRuntime.panelAssets.has(key)) return pluginRuntime.panelAssets.get(key);
  const styles = [];
  for (const style of view.styles || []) {
    const response = await apiFetch(pluginAssetUrl(plugin.id, style));
    if (!response.ok) throw new Error(`插件样式加载失败：${style}`);
    styles.push(await response.text());
  }
  const entryResponse = await apiFetch(pluginAssetUrl(plugin.id, view.entry));
  if (!entryResponse.ok) throw new Error(`插件入口脚本加载失败：${view.entry}`);
  const bundle = { styles, entry: await entryResponse.text() };
  pluginRuntime.panelAssets.set(key, bundle);
  return bundle;
}

function panelErrorShell(plugin, view, message) {
  const title = escapeHtml(view.title || view.id);
  const text = escapeHtml(message || "插件视图加载失败");
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<style>
body{margin:0;padding:28px 22px;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;color:#1f2229;font-size:13px;line-height:1.7}
h2{margin:0 0 8px;font-size:14px}
p{margin:0;color:#8a9099}
</style></head>
<body><h2>${title} 无法加载</h2><p>${text}</p></body></html>`;
}

function renderPanelFrame(force = false) {
  const frame = elements.browserFrame;
  if (!frame) return;
  const tab = activePanelTab();
  if (!tab) {
    pluginRuntime.panelRenderedKey = null;
    if (frame.hasAttribute("srcdoc")) frame.removeAttribute("srcdoc");
    if (elements.browserAddress) elements.browserAddress.textContent = "plugin://";
    return;
  }
  // 插件中心是宿主内置页：不走插件资源加载流程，内容由宿主直接生成。
  if (tab.pluginId === PANEL_CENTER_PLUGIN_ID) {
    const signature = panelCenterSignatureOf();
    if (!force && pluginRuntime.panelRenderedKey === tab.id && panelCenterSignature === signature) {
      return;
    }
    pluginRuntime.panelRenderedKey = tab.id;
    panelCenterSignature = signature;
    ++pluginRuntime.panelRenderToken;
    if (elements.browserAddress) {
      elements.browserAddress.textContent = `plugin://${PANEL_CENTER_PLUGIN_ID}/${PANEL_CENTER_VIEW_ID}`;
    }
    frame.srcdoc = panelCenterShell();
    return;
  }
  if (!force && pluginRuntime.panelRenderedKey === tab.id) return;
  const plugin = findPlugin(tab.pluginId);
  const view = plugin && (plugin.views || []).find((item) => item.id === tab.viewId);
  if (!plugin || !view) {
    pluginRuntime.panelRenderedKey = null;
    if (frame.hasAttribute("srcdoc")) frame.removeAttribute("srcdoc");
    if (elements.browserAddress) elements.browserAddress.textContent = "plugin://";
    return;
  }
  pluginRuntime.panelRenderedKey = tab.id;
  const token = ++pluginRuntime.panelRenderToken;
  if (elements.browserAddress) {
    elements.browserAddress.textContent = `plugin://${tab.pluginId}/${tab.viewId}`;
  }
  loadPanelBundle(plugin, view, force)
    .then((bundle) => {
      if (token !== pluginRuntime.panelRenderToken) return;
      frame.srcdoc = panelPageShell(plugin, view, bundle);
    })
    .catch((error) => {
      if (token !== pluginRuntime.panelRenderToken) return;
      frame.srcdoc = panelErrorShell(plugin, view, (error && error.message) || "");
    });
}

// syncPluginPanel 是面板的唯一同步入口：按已启用插件与权限算出可用视图，
// 清理失效标签，并把固定的插件中心页签保持在第一位。
// 伪浏览器外壳本身常驻显示（不依赖是否装了 panel 插件），
// 这样插件中心在任何时候都有入口，用户不会看到一块「消失的右栏」。
function syncPluginPanel() {
  const resizer = elements.pluginResizer;
  const browser = elements.pluginBrowser;
  if (!resizer || !browser) return;
  resizer.hidden = false;
  browser.hidden = false;
  ensurePinnedPanelTab();
  const available = pluginViewsForPanel();
  const validIds = new Set(available.map((item) => panelTabId(item.pluginId, item.view.id)));
  state.panelTabs = state.panelTabs.filter((tab) => tab.pinned || validIds.has(tab.id));
  ensurePinnedPanelTab();
  // 新出现的 panel 视图自动开一次页签：面板除插件中心外没有其他入口，
  // 否则用户装完插件后没有任何办法打开它。
  const fresh = available.filter(
    (item) => !pluginRuntime.panelSeenIds.includes(panelTabId(item.pluginId, item.view.id))
  );
  pluginRuntime.panelSeenIds = Array.from(validIds);
  if (fresh.length) {
    const first = fresh[0];
    openPanelTab(first.pluginId, first.view.id, { expand: false });
    return;
  }
  if (!activePanelTab()) {
    state.panelActiveId = PANEL_CENTER_TAB_ID;
  }
  renderPanelTabs();
  renderPanelFrame();
}

// broadcastPanelSession 把当前会话 ID 推给面板 iframe，
// 否则插件在会话切换后会一直用 srcdoc 生成时的旧 ID。
function broadcastPanelSession() {
  const frame = elements.browserFrame;
  if (!frame || !frame.contentWindow) return;
  frame.contentWindow.postMessage(
    { source: "note-ai-host", type: "session-changed", sessionId: currentPersistedSessionId() },
    "*"
  );
}

function handlePanelRpc(pluginId, method, params) {
  if (method === "fetch") {
    const path = String((params && params.path) || "");
    if (!path.startsWith("/")) return Promise.reject(new Error("path must start with /"));
    const init = (params && params.init) || {};
    const safeInit = { method: init.method || "GET" };
    if (init.body !== undefined) safeInit.body = init.body;
    if (init.headers) safeInit.headers = init.headers;
    return pluginApiFetch(pluginId, path, safeInit).then(async (response) => {
      const body = await response.text();
      const headers = {};
      response.headers.forEach((value, key) => {
        headers[key.toLowerCase()] = value;
      });
      return { ok: response.ok, status: response.status, body, headers };
    });
  }
  if (method === "composer.insert") {
    // 面板内的插件同样只能往输入框插文本，不能读回内容。
    // 队列由宿主统一维护，与面板关闭时走的 bridge 端点共用。
    const text = String((params && params.text) || "");
    if (!text.trim()) return Promise.reject(new Error("text is required"));
    const mode = String((params && params.mode) || "append");
    if (!["append", "prepend", "replace_if_empty"].includes(mode)) {
      return Promise.reject(new Error("invalid mode"));
    }
    composerApplyInsert({
      plugin_id: pluginId,
      text,
      mode,
      marker: String((params && params.marker) || ""),
    });
    return Promise.resolve({ queued: true });
  }
  return Promise.reject(new Error("unknown method"));
}

// handlePanelMessage 只接受来自当前面板 iframe 的消息，
// 且要求消息里的 pluginId 确实有可用的 panel 视图，避免伪造来源越权。
function handlePanelMessage(event) {
  const frame = elements.browserFrame;
  if (!frame || event.source !== frame.contentWindow) return;
  const data = event.data;
  if (!data || data.source !== "note-ai-plugin") return;
  const pluginId = typeof data.pluginId === "string" ? data.pluginId : "";
  if (!pluginId) return;
  // 插件中心页与插件视图共用同一套消息通道：中心页允许以内置 id 发言，
  // 卡片上的管理动作则带目标插件 id，两者都要求 id 确实存在（内置或已安装）。
  const isCenter = pluginId === PANEL_CENTER_PLUGIN_ID;
  if (!isCenter && !findPlugin(pluginId)) return;

  switch (data.type) {
    case "rpc": {
      // 插件中心页不申请任何宿主能力，拒绝它发起的 RPC，避免以内置 id 越权取数。
      if (isCenter) break;
      const respond = (payload) => {
        if (!frame.contentWindow) return;
        frame.contentWindow.postMessage(
          Object.assign(
            {
              source: "note-ai-host",
              type: "rpc-result",
              id: data.id,
              sessionId: currentPersistedSessionId(),
            },
            payload
          ),
          "*"
        );
      };
      Promise.resolve()
        .then(() => handlePanelRpc(pluginId, data.method, data.params))
        .then((result) => respond({ ok: true, result }))
        .catch((error) => respond({ ok: false, error: (error && error.message) || "调用失败" }));
      break;
    }
    case "open-view": {
      // 插件中心里点「打开」时，视图可能是 panel 也可能挂在 side-nav，
      // 这里两种都接：panel 开右侧页签，side-nav 切宿主视图。
      // 非中心页只允许打开自己的视图，避免插件互相拉起。
      if (!isCenter && !pluginViewsForPanel().some((item) => item.pluginId === pluginId)) break;
      const panelEntry = pluginViewsForPanel().find(
        (item) => item.pluginId === pluginId && (!data.viewId || item.view.id === data.viewId)
      );
      if (panelEntry) {
        openPanelTab(panelEntry.pluginId, panelEntry.view.id);
        break;
      }
      const navEntry = pluginViewsForNav().find(
        (view) => view.pluginId === pluginId && (!data.viewId || view.id === data.viewId)
      );
      if (navEntry) switchView(`plugin:${navEntry.pluginId}:${navEntry.id}`);
      break;
    }
    case "plugin-action": {
      // 管理动作只对插件中心开放，插件自身视图无权启停、卸载其他插件。
      if (!isCenter) break;
      const targetId = typeof data.targetId === "string" ? data.targetId : "";
      if (!findPlugin(targetId)) break;
      switch (String(data.action || "")) {
        case "detail":
          openPluginModal(targetId);
          break;
        case "toggle":
          togglePlugin(targetId);
          break;
        case "run":
          runPlugin(targetId);
          break;
        case "uninstall":
          uninstallPlugin(targetId);
          break;
      }
      break;
    }
    case "open-install":
      openPluginInstallModal();
      break;
    case "open-llm-config":
      if (isCenter) openLLMConfigModal();
      break;
    case "toast":
      toast(String(data.text || ""));
      break;
    case "open-session": {
      const sessionId = String(data.sessionId || "");
      if (!sessionId) break;
      switchView("talk");
      loadSession(sessionId);
      break;
    }
  }
}

function bindPluginResizer() {
  const resizer = elements.pluginResizer;
  const browser = elements.pluginBrowser;
  if (!resizer || !browser) return;
  let dragging = false;
  let startX = 0;
  let startWidth = 0;
  const clampWidth = (width) => {
    const stack = browser.parentElement;
    const stackWidth = stack ? stack.getBoundingClientRect().width : window.innerWidth;
    const room = stackWidth - CHAT_MAIN_MIN_WIDTH - (resizer.offsetWidth || 0);
    const max = Math.min(window.innerWidth * PANEL_MAX_RATIO, Math.max(room, 0));
    const min = Math.min(PANEL_MIN_WIDTH, max);
    return Math.max(min, Math.min(max, width));
  };
  const endDrag = (event) => {
    if (!dragging) return;
    dragging = false;
    if (event && resizer.hasPointerCapture && resizer.hasPointerCapture(event.pointerId)) {
      resizer.releasePointerCapture(event.pointerId);
    }
    resizer.classList.remove("dragging");
    browser.style.transition = "";
    document.body.classList.remove("resizing");
  };
  resizer.addEventListener("pointerdown", (event) => {
    if (state.panelCollapsed) return;
    event.preventDefault();
    dragging = true;
    startX = event.clientX;
    startWidth = browser.getBoundingClientRect().width;
    if (resizer.setPointerCapture) resizer.setPointerCapture(event.pointerId);
    resizer.classList.add("dragging");
    browser.style.transition = "none";
    document.body.classList.add("resizing");
  });
  resizer.addEventListener("pointermove", (event) => {
    if (!dragging) return;
    const delta = startX - event.clientX;
    document.documentElement.style.setProperty(
      "--browser-width",
      `${clampWidth(startWidth + delta)}px`
    );
  });
  resizer.addEventListener("pointerup", endDrag);
  resizer.addEventListener("pointercancel", endDrag);
  window.addEventListener("blur", () => endDrag(null));
}

function bindPluginPanel() {
  if (pluginRuntime.panelBound) return;
  pluginRuntime.panelBound = true;
  bindPluginResizer();

  if (elements.browserTabs) {
    elements.browserTabs.addEventListener("click", (event) => {
      const close = event.target.closest("[data-close]");
      if (close) {
        closePanelTab(close.dataset.close);
        return;
      }
      const tab = event.target.closest(".tab");
      if (!tab) return;
      const parts = parsePanelTabId(tab.dataset.id);
      if (parts.pluginId) openPanelTab(parts.pluginId, parts.viewId);
    });
  }

  if (elements.browserRailDots) {
    elements.browserRailDots.addEventListener("click", (event) => {
      const dot = event.target.closest(".rail-dot");
      if (!dot) return;
      const target = findPanelTab(dot.dataset.id);
      if (!target) return;
      state.panelActiveId = target.id;
      setPanelCollapsed(false);
      renderPanelTabs();
      renderPanelFrame();
    });
  }

  if (elements.browserToggleButton) {
    elements.browserToggleButton.addEventListener("click", () =>
      setPanelCollapsed(!state.panelCollapsed)
    );
  }

  if (elements.browserReloadButton) {
    elements.browserReloadButton.addEventListener("click", () => {
      const frame = elements.browserFrame;
      if (!frame || !activePanelTab()) return;
      pluginRuntime.panelRenderedKey = null;
      if (frame.hasAttribute("srcdoc")) frame.removeAttribute("srcdoc");
      const token = ++pluginRuntime.panelRenderToken;
      setTimeout(() => {
        if (token === pluginRuntime.panelRenderToken) renderPanelFrame(true);
      }, 60);
    });
  }

  window.addEventListener("message", handlePanelMessage);
}

function initPluginPanel() {
  if (pluginRuntime.panelInited) {
    syncPluginPanel();
    return;
  }
  pluginRuntime.panelInited = true;
  bindPluginPanel();
  setPanelCollapsed(state.panelCollapsed);
  syncPluginPanel();
}