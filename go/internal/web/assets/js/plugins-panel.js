// ===== 右侧伪浏览器面板：承载 mount 为 panel 的插件视图 =====
// panel 视图的资源与脚本不进宿主文档，全部运行在 sandbox="allow-scripts" 的隔离 iframe 内；
// 宿主能力通过 postMessage RPC 按权限开放，插件读不到宿主 DOM、会话列表与本地凭据。

const PANEL_MIN_WIDTH = 360;
const PANEL_MAX_RATIO = 0.72;
const CHAT_MAIN_MIN_WIDTH = 575;
const PANEL_ACCENT = "#4d6bfe";
const PANEL_ACTIVE_TAB_KEY = "note-ai.ui.panel-active-tab";
const PANEL_WIDTH_KEY = "note-ai.ui.panel-width";
const PANEL_SEEN_IDS_KEY = "note-ai.ui.panel-seen-ids";
// 插件中心（宿主内置固定页签）的常量、页签规则与页面生成在 plugins-center.js。

// pluginViewsForPanel 只列「安装后自动开页签」的视图，即清单声明 mount 为 panel 的那些。
// 它不等于「能开页签」：承载位置由 pluginViewsOpenableInPanel 决定，与 mount 无关。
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

// pluginViewsOpenableInPanel 是「右侧伪浏览器能承载哪些视图」的唯一判定：
// 只要清单里有前端入口 entry 且权限满足，就能开一个页签，与 mount 取值无关。
// 伪浏览器只关心「有没有页面」，不关心页面在清单里被归为哪一类挂载点。
function pluginViewsOpenableInPanel() {
  const enabled = enabledPluginIds();
  const items = [];
  for (const plugin of pluginRuntime.installed) {
    if (!enabled.has(plugin.id)) continue;
    for (const view of plugin.views || []) {
      if (!view.entry) continue;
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

function setPanelActiveTab(id) {
  state.panelActiveId = id;
  try {
    window.localStorage.setItem(PANEL_ACTIVE_TAB_KEY, id || "");
  } catch (error) {
    // storage may be unavailable in private mode; selection still works per session
  }
}

function storedPanelActiveTab() {
  try {
    return window.localStorage.getItem(PANEL_ACTIVE_TAB_KEY) || "";
  } catch (error) {
    return "";
  }
}

function persistPanelWidth(width) {
  try {
    window.localStorage.setItem(PANEL_WIDTH_KEY, String(Math.round(width)));
  } catch (error) {
    // storage may be unavailable in private mode; width still works per session
  }
}

function storedPanelWidth() {
  try {
    const value = Number(window.localStorage.getItem(PANEL_WIDTH_KEY));
    return Number.isFinite(value) && value > 0 ? value : 0;
  } catch (error) {
    return 0;
  }
}

function storedPanelSeenIds() {
  try {
    const raw = window.localStorage.getItem(PANEL_SEEN_IDS_KEY);
    const parsed = raw ? JSON.parse(raw) : [];
    return Array.isArray(parsed) ? parsed.filter((id) => typeof id === "string") : [];
  } catch (error) {
    return [];
  }
}

function persistPanelSeenIds(ids) {
  try {
    window.localStorage.setItem(PANEL_SEEN_IDS_KEY, JSON.stringify(ids));
  } catch (error) {
    // storage may be unavailable in private mode; seen-set still works per session
  }
}

function openPanelTab(pluginId, viewId, options = {}) {
  if (pluginId === PANEL_CENTER_PLUGIN_ID) {
    activatePanelCenter(options);
    return;
  }
  const entry = pluginViewsOpenableInPanel().find(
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
  setPanelActiveTab(id);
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
    setPanelActiveTab(next ? next.id : null);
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
  writeStoredFlag(UI_TOGGLE_KEYS.panel, state.panelCollapsed);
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
      // 插件渲染到内层 stage：@scope 的作用域根自身不被规则命中，
      // 若直接渲染到 #note-ai-panel-root，插件给容器加的 .np-plugin-root 会全部失效。
      var root = document.getElementById("note-ai-plugin-stage") || document.getElementById("note-ai-panel-root");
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

  // 插件脚本可以在运行时往 head 追加 <style> / <link>，插入位置在宿主样式表之后，
  // 同特异度同 !important 时按「后来者胜」反而压住宿主。这里把宿主样式表钉在 head 末尾，
  // 让宿主在级联顺序上始终最后结算；同时用 html:root body 这类更高特异度的选择器兜底，
  // 即使插件在守卫触发前抢先插入，宿主容器的布局与可见性也不会被改写。
  var hostSheet = document.getElementById("note-ai-host-base");
  if (hostSheet) {
    var keepLast = function () {
      var head = document.head;
      if (!head || !hostSheet.parentNode) return;
      if (head.lastElementChild !== hostSheet) head.appendChild(hostSheet);
    };
    keepLast();
    new MutationObserver(keepLast).observe(document.head, { childList: true });
  }
})();
<\/script>`;
}

// panelPageShell 生成隔离 iframe 的完整页面：插件自己的样式与入口脚本在此执行。
// 插件资源由宿主带登录态预取后内联，而不是让 iframe 直接请求：
// sandbox="allow-scripts" 的 iframe 是 opaque origin，SameSite=Lax 的登录 Cookie
// 不会随它的子资源请求发送，直接 <link>/<script src> 会被 requireDeepSeek 拦成 401。
function panelPageShell(plugin, view, bundle) {
  const styles = (bundle.styles || [])
    .join("\n")
    .replace(/<\/style/gi, "<\\/style")
    .replace(/@charset[^;]*;/gi, "");
  const entry = (bundle.entry || "").replace(/<\/script/gi, "<\\/script");
  // 插件样式优先限制在插件自己的根容器内：@scope 生效时，插件写 body / html / * / :root
  // 都不会命中宿主容器（:root 不在作用域子树内，html / body 也不是 #note-ai-panel-root 的后代）。
  // 不支持 @scope 的浏览器退化为普通样式表，此时由宿主样式表的 html:root body 兜底。
  const scopedStyles =
    typeof CSSScopeRule !== "undefined"
      ? `@scope (#note-ai-panel-root) {\n${styles}\n}`
      : styles;
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<style>
*{box-sizing:border-box}
html,body{height:100%}
#note-ai-panel-root{height:100%;display:flex;flex-direction:column;min-height:0;margin:0;padding:0}
#note-ai-plugin-stage{flex:1;min-height:0;display:flex;flex-direction:column;margin:0;padding:0}
</style>
<style>${scopedStyles}</style>
<style id="note-ai-host-base">
:root{--accent:${PANEL_ACCENT}!important;--text:#1f2229!important;--muted:#8a9099!important;--line:#e6e8eb!important;--soft:#f7f8fa!important}
html:root{display:block!important;visibility:visible!important;margin:0!important;padding:0!important}
html:root body{display:block!important;visibility:visible!important;margin:0!important;padding:0!important;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC","Microsoft YaHei",sans-serif!important;color:var(--text)!important;background:#fff!important;font-size:13px!important;-webkit-font-smoothing:antialiased!important}
html:root #note-ai-panel-root{display:flex!important;visibility:visible!important;flex-direction:column!important;height:100%!important;min-height:0!important;margin:0!important;padding:0!important}
html:root #note-ai-plugin-stage{display:flex!important;visibility:visible!important;flex-direction:column!important;flex:1 1 auto!important;min-height:0!important;margin:0!important;padding:0!important}
</style>
</head>
<body>
<main id="note-ai-panel-root"><div id="note-ai-plugin-stage"></div></main>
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

// setPanelFrameContent 是 iframe 内容的唯一写入点。
// 直接连续给同一个 iframe 赋两次 srcdoc 时，浏览器可能在前一份文档还没开始加载前
// 就丢弃后一次赋值，结果是「srcdoc 属性已是新内容，画面却停在上一次」。
// 因此这里只排队，等上一份文档 load 之后再写最新的一份。
function setPanelFrameContent(html) {
  const frame = elements.browserFrame;
  if (!frame) return;
  // 内容与上一份已写入（或正在写入）的一致时直接跳过，避免无意义的重复赋值；
  // 同时丢弃排队中的旧内容，防止「A 正在写、B 已排队、又请求 A」时 B 覆盖 A。
  if (html === pluginRuntime.panelFrameHtml) {
    pluginRuntime.panelPendingSrcdoc = null;
    return;
  }
  pluginRuntime.panelPendingSrcdoc = html;
  flushPanelFrameContent();
}

function flushPanelFrameContent() {
  const frame = elements.browserFrame;
  if (!frame || pluginRuntime.panelFrameWriting) return;
  if (pluginRuntime.panelPendingSrcdoc == null) return;
  const html = pluginRuntime.panelPendingSrcdoc;
  pluginRuntime.panelPendingSrcdoc = null;
  pluginRuntime.panelFrameWriting = true;
  pluginRuntime.panelFrameHtml = html;
  frame.srcdoc = html;
  // 兜底：load 事件在个别情况下不触发（例如内容被立即替换），超时后解除占用继续补写。
  clearTimeout(pluginRuntime.panelFrameTimer);
  pluginRuntime.panelFrameTimer = setTimeout(() => {
    pluginRuntime.panelFrameWriting = false;
    flushPanelFrameContent();
  }, 400);
}

function onPanelFrameLoaded() {
  clearTimeout(pluginRuntime.panelFrameTimer);
  pluginRuntime.panelFrameWriting = false;
  flushPanelFrameContent();
}

function clearPanelFrameContent() {
  const frame = elements.browserFrame;
  pluginRuntime.panelPendingSrcdoc = null;
  pluginRuntime.panelFrameHtml = null;
  clearTimeout(pluginRuntime.panelFrameTimer);
  pluginRuntime.panelFrameWriting = false;
  if (frame && frame.hasAttribute("srcdoc")) frame.removeAttribute("srcdoc");
}

// panelCenterLoadingShell 在插件列表尚未取回时先占位，
// 避免用户看到「已安装插件 0」这种与事实不符的空态。
function panelCenterLoadingShell() {
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<style>
body{margin:0;padding:28px 22px;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;color:#1f2229;font-size:13px;line-height:1.7}
h2{margin:0 0 8px;font-size:14px}
p{margin:0;color:#8a9099}
</style></head>
<body><h2>插件中心</h2><p>正在加载已安装插件…</p></body></html>`;
}

function renderPanelFrame(force = false) {
  const frame = elements.browserFrame;
  if (!frame) return;
  const tab = activePanelTab();
  if (!tab) {
    pluginRuntime.panelRenderedKey = null;
    clearPanelFrameContent();
    if (elements.browserAddress) elements.browserAddress.textContent = "plugin://";
    return;
  }
  // 插件中心是宿主内置页：不走插件资源加载流程，内容由宿主直接生成。
  if (tab.pluginId === PANEL_CENTER_PLUGIN_ID) {
    // 插件列表还没取回时先给占位页：此时算出的签名是空态，
    // 若照常渲染会先画一次「已安装插件 0」，再画一次真实内容。
    if (!pluginRuntime.pluginsLoaded) {
      pluginRuntime.panelRenderedKey = null;
      if (elements.browserAddress) {
        elements.browserAddress.textContent = `plugin://${PANEL_CENTER_PLUGIN_ID}/${PANEL_CENTER_VIEW_ID}`;
      }
      setPanelFrameContent(panelCenterLoadingShell());
      return;
    }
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
    setPanelFrameContent(panelCenterShell());
    return;
  }
  if (!force && pluginRuntime.panelRenderedKey === tab.id) return;
  const plugin = findPlugin(tab.pluginId);
  const view = plugin && (plugin.views || []).find((item) => item.id === tab.viewId);
  if (!plugin || !view) {
    pluginRuntime.panelRenderedKey = null;
    clearPanelFrameContent();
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
      setPanelFrameContent(panelPageShell(plugin, view, bundle));
    })
    .catch((error) => {
      if (token !== pluginRuntime.panelRenderToken) return;
      setPanelFrameContent(panelErrorShell(plugin, view, (error && error.message) || ""));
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
  // 面板宽度须等 appShell 显示（enterApp 后）再恢复，否则隐藏状态下量宽为 0 会把宽度 clamp 到最小值。
  if (pluginRuntime.pluginsLoaded && !pluginRuntime.panelWidthRestored) {
    pluginRuntime.panelWidthRestored = true;
    restorePanelWidth();
  }
  // 从本地恢复「已见过的 panel 页签」，避免刷新后把已装插件误判为「新安装」而强开页签。
  if (!pluginRuntime.panelSeenIds.length && pluginRuntime.pluginsLoaded) {
    pluginRuntime.panelSeenIds = storedPanelSeenIds();
  }
  ensurePinnedPanelTab();
  const available = pluginViewsForPanel();
  const validIds = new Set(
    pluginViewsOpenableInPanel().map((item) => panelTabId(item.pluginId, item.view.id))
  );
  state.panelTabs = state.panelTabs.filter((tab) => tab.pinned || validIds.has(tab.id));
  ensurePinnedPanelTab();
  // 刷新后恢复上次选中的页签：若持久化的 id 仍可打开，重建并激活它。
  const storedId = storedPanelActiveTab();
  if (storedId && !findPanelTab(storedId) && validIds.has(storedId)) {
    const parts = parsePanelTabId(storedId);
    const entry = pluginViewsOpenableInPanel().find(
      (item) => item.pluginId === parts.pluginId && item.view.id === parts.viewId
    );
    if (entry) {
      state.panelTabs.push({
        id: storedId,
        pluginId: entry.pluginId,
        viewId: entry.view.id,
        title: entry.view.title || entry.view.id,
      });
      setPanelActiveTab(storedId);
      pluginRuntime.panelSeenIds = Array.from(validIds);
      persistPanelSeenIds(pluginRuntime.panelSeenIds);
      renderPanelTabs();
      renderPanelFrame();
      return;
    }
  }
  // 新出现的 panel 视图自动开一次页签：面板除插件中心外没有其他入口，
  // 否则用户装完插件后没有任何办法打开它。仅在插件列表加载完成后判断，
  // 且「已见过」集合持久化到本地，刷新后不会把已装插件误判成「新安装」。
  if (pluginRuntime.pluginsLoaded) {
    const fresh = available.filter(
      (item) => !pluginRuntime.panelSeenIds.includes(panelTabId(item.pluginId, item.view.id))
    );
    pluginRuntime.panelSeenIds = Array.from(validIds);
    persistPanelSeenIds(pluginRuntime.panelSeenIds);
    if (fresh.length) {
      const first = fresh[0];
      openPanelTab(first.pluginId, first.view.id, { expand: false });
      return;
    }
  }
  if (!activePanelTab()) {
    // 持久化的页签可能只是「插件列表尚未加载完」而暂未恢复；此时不覆盖持久化值，
    // 等 refreshPlugins 再次 syncPluginPanel 时恢复它；无持久化或本就是插件中心时才写回。
    const pending = storedPanelActiveTab();
    if (!pending || pending === PANEL_CENTER_TAB_ID) {
      setPanelActiveTab(PANEL_CENTER_TAB_ID);
    } else {
      state.panelActiveId = PANEL_CENTER_TAB_ID;
    }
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
      // 「打开」只进右侧伪浏览器页签，与视图声明的 mount 无关：
      // 有 entry 的视图一律由 openPanelTab 承载，不再切换到宿主中间区。
      // 非中心页只允许打开自己的视图，避免插件互相拉起。
      // 注意：中心页发这条消息时 pluginId 带的是「目标插件 id」而非中心页 id，
      // 所以不能沿用上面的 isCenter，要看宿主自己渲染的是不是中心页。
      const fromCenter = activePanelTab() && activePanelTab().pluginId === PANEL_CENTER_PLUGIN_ID;
      if (!fromCenter && !pluginViewsOpenableInPanel().some((item) => item.pluginId === pluginId)) break;
      const panelEntry = pluginViewsOpenableInPanel().find(
        (item) => item.pluginId === pluginId && (!data.viewId || item.view.id === data.viewId)
      );
      if (panelEntry) openPanelTab(panelEntry.pluginId, panelEntry.view.id);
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
        case "grant":
          if (!openPluginConsent(targetId)) openPluginModal(targetId);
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
    persistPanelWidth(browser.getBoundingClientRect().width);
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
      setPanelActiveTab(target.id);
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
      clearPanelFrameContent();
      const token = ++pluginRuntime.panelRenderToken;
      setTimeout(() => {
        if (token === pluginRuntime.panelRenderToken) renderPanelFrame(true);
      }, 60);
    });
  }

  // 上一份文档加载完成后再补写排队中的最新内容，
  // 保证连续两次渲染时后一次一定生效。
  if (elements.browserFrame) {
    elements.browserFrame.addEventListener("load", onPanelFrameLoaded);
  }

  window.addEventListener("message", handlePanelMessage);
}

function restorePanelWidth() {
  const saved = storedPanelWidth();
  if (!saved) return;
  const browser = elements.pluginBrowser;
  if (!browser) return;
  const stack = browser.parentElement;
  const stackWidth = stack ? stack.getBoundingClientRect().width : window.innerWidth;
  const resizer = elements.pluginResizer;
  const room = stackWidth - CHAT_MAIN_MIN_WIDTH - (resizer ? resizer.offsetWidth : 0);
  const max = Math.min(window.innerWidth * PANEL_MAX_RATIO, Math.max(room, 0));
  const min = Math.min(PANEL_MIN_WIDTH, max);
  const width = Math.max(min, Math.min(max, saved));
  document.documentElement.style.setProperty("--browser-width", `${width}px`);
}

function initPluginPanel() {
  if (pluginRuntime.panelInited) {
    syncPluginPanel();
    return;
  }
  pluginRuntime.panelInited = true;
  bindPluginPanel();
  setPanelCollapsed(readStoredFlag(UI_TOGGLE_KEYS.panel));
  syncPluginPanel();
}