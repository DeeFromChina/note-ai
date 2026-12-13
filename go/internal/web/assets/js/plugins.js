const pluginRuntime = {
  installed: [],
  registered: [],
  views: [],
  active: new Map(),
  loaded: new Set(),
  panelAssets: new Map(),
  panelBound: false,
  panelInited: false,
  panelRenderedKey: null,
  panelAutoOpened: false,
  panelRenderToken: 0,
  panelSeenIds: [],
};

function pluginApiFetch(pluginId, path, init = {}) {
  const target = `/api/plugins/${encodeURIComponent(pluginId)}/proxy${path}`;
  return apiFetch(target, init);
}

function pluginAssetUrl(pluginId, asset) {
  return `/api/plugins/${encodeURIComponent(pluginId)}/web/${asset}`;
}

function installPluginHost() {
  if (window.NoteAI && window.NoteAI.host) return;
  window.NoteAI = window.NoteAI || {};
  window.NoteAI.host = {
    version: "v1",
    register(plugin) {
      if (!plugin || typeof plugin.id !== "string" || !plugin.id) {
        throw new Error("plugin.id is required");
      }
      if (pluginRuntime.registered.some((item) => item.id === plugin.id)) return;
      pluginRuntime.registered.push(plugin);
      for (const view of plugin.views || []) {
        pluginRuntime.views.push(Object.assign({ pluginId: plugin.id }, view));
      }
      if (pluginRuntime.installed.length) {
        renderPluginNav();
        syncPluginViews();
      }
    },
  };
}

async function refreshPlugins() {
  try {
    const response = await apiFetch("/api/plugins");
    if (!response.ok) return;
    const payload = await response.json();
    pluginRuntime.installed = payload.plugins || [];
    prunePluginRegistrations();
    await loadPluginAssets();
    renderPluginNav();
    syncPluginViews();
    // 插件中心是面板里的固定页签，列表变化后由 syncPluginPanel 触发重绘。
    renderPanelFrame();
  } catch (error) {
    // 插件系统不可用时不影响宿主基础功能
  }
}

// 卸载或停用后，把已注册但不再可用的插件视图清掉，避免残留失效入口。
function prunePluginRegistrations() {
  const installedIds = new Set(pluginRuntime.installed.map((item) => item.id));
  pluginRuntime.registered = pluginRuntime.registered.filter((item) => installedIds.has(item.id));
  pluginRuntime.views = pluginRuntime.views.filter((view) => installedIds.has(view.pluginId));
  // 卸载后要清掉已加载标记，否则重新安装时不会重新拉取脚本与样式。
  for (const key of Array.from(pluginRuntime.loaded)) {
    if (!installedIds.has(key.split(":")[0])) pluginRuntime.loaded.delete(key);
  }
  // 面板视图的样式与入口脚本文本缓存同样要按插件清理，否则重装后仍用旧内容。
  for (const key of Array.from(pluginRuntime.panelAssets.keys())) {
    if (!installedIds.has(key.split(":")[0])) pluginRuntime.panelAssets.delete(key);
  }
  for (const key of Array.from(pluginRuntime.active.keys())) {
    const parts = key.split(":");
    if (!installedIds.has(parts[1])) {
      const cleanup = pluginRuntime.active.get(key);
      try {
        if (typeof cleanup === "function") cleanup();
      } catch (error) {
        // 清理失败不影响后续渲染
      }
      pluginRuntime.active.delete(key);
    }
  }
  if (state.view && state.view.startsWith("plugin:")) {
    const parts = state.view.split(":");
    const stillAvailable = pluginViewsForNav().some(
      (view) => view.pluginId === parts[1] && view.id === parts.slice(2).join(":")
    );
    if (!installedIds.has(parts[1]) || !stillAvailable) {
      switchView("talk");
    }
  }
  syncPluginPanel();
}

async function loadPluginAssets() {
  for (const plugin of pluginRuntime.installed) {
    if (!plugin.enabled) continue;
    for (const view of plugin.views || []) {
      // panel 视图的资源加载在右侧面板的隔离 iframe 内进行，不进宿主文档。
      if ((view.mount || "side-nav") !== "side-nav") continue;
      for (const style of view.styles || []) {
        const key = `${plugin.id}:${style}`;
        if (pluginRuntime.loaded.has(key)) continue;
        const link = document.createElement("link");
        link.rel = "stylesheet";
        link.href = pluginAssetUrl(plugin.id, style);
        document.head.appendChild(link);
        pluginRuntime.loaded.add(key);
      }
    }
    for (const view of plugin.views || []) {
      if (!view.entry) continue;
      // panel 视图的入口脚本只在隔离 iframe 内执行，避免插件代码进入宿主上下文。
      if ((view.mount || "side-nav") !== "side-nav") continue;
      const key = `${plugin.id}:${view.entry}`;
      if (pluginRuntime.loaded.has(key)) continue;
      await loadPluginScript(pluginAssetUrl(plugin.id, view.entry));
      pluginRuntime.loaded.add(key);
    }
  }
}

function loadPluginScript(url) {
  return new Promise((resolve) => {
    const script = document.createElement("script");
    script.src = url;
    script.async = false;
    script.onload = () => resolve();
    script.onerror = () => resolve();
    document.body.appendChild(script);
  });
}

function enabledPluginIds() {
  return new Set(pluginRuntime.installed.filter((item) => item.enabled).map((item) => item.id));
}

function pluginViewsForNav() {
  const enabled = enabledPluginIds();
  return pluginRuntime.views.filter(
    (view) =>
      enabled.has(view.pluginId) &&
      (view.mount || "side-nav") === "side-nav" &&
      viewRequirementsMet(view)
  );
}

// 视图声明了 requires 时，只有宿主已授予这些权限才把入口暴露出来，
// 避免用户撤销权限后仍能点进一个必定报 403 的页面。
// 插件前端注册时可能省略 requires，此时回落到清单里的声明（清单才是权威来源）。
function viewRequirements(view) {
  if (Array.isArray(view.requires) && view.requires.length) return view.requires;
  const plugin = pluginRuntime.installed.find((item) => item.id === view.pluginId);
  if (!plugin) return [];
  const declared = (plugin.views || []).find((item) => item.id === view.id);
  return (declared && declared.requires) || [];
}

function viewRequirementsMet(view) {
  const required = viewRequirements(view);
  if (!required.length) return true;
  const plugin = pluginRuntime.installed.find((item) => item.id === view.pluginId);
  if (!plugin) return false;
  const granted = new Set(plugin.granted_permissions || []);
  return required.every((permission) => granted.has(permission));
}

function renderPluginNav() {
}

function pluginSettings(pluginId) {
  const plugin = pluginRuntime.installed.find((item) => item.id === pluginId);
  return (plugin && plugin.values) || {};
}

function currentPersistedSessionId() {
  const sessionId = state.currentSessionId;
  if (!sessionId) return "";
  return state.sessions.some((session) => session.session_id === sessionId) ? sessionId : "";
}

function pluginContext(view) {
  return {
    pluginId: view.pluginId,
    api: {
      fetch: (path, init) => pluginApiFetch(view.pluginId, path, init),
    },
    currentSessionId: () => currentPersistedSessionId(),
    openSession: (sessionId) => {
      if (!sessionId) return;
      switchView("talk");
      loadSession(sessionId);
    },
    toast: (text) => toast(text),
    settings: pluginSettings(view.pluginId),
    locale: "zh-CN",
  };
}

function pluginViewHost() {
  let host = document.getElementById("plugin-view-host");
  if (host) return host;
  host = document.createElement("section");
  host.id = "plugin-view-host";
  host.className = "plugin-view-host";
  host.hidden = true;
  const stack = document.querySelector(".main-stack");
  if (stack) stack.appendChild(host);
  return host;
}

function teardownPluginViews() {
  for (const [key, cleanup] of pluginRuntime.active) {
    try {
      if (typeof cleanup === "function") cleanup();
    } catch (error) {
      // 插件清理失败不应阻塞宿主视图切换
    }
    pluginRuntime.active.delete(key);
  }
  const host = document.getElementById("plugin-view-host");
  if (host) {
    host.hidden = true;
    host.innerHTML = "";
  }
}

function syncPluginViews() {
  const host = pluginViewHost();
  if (!host) return;
  const key = state.view && state.view.startsWith("plugin:") ? state.view : null;
  if (!key) {
    teardownPluginViews();
    return;
  }
  if (pluginRuntime.active.has(key)) return;

  const parts = key.split(":");
  const pluginId = parts[1];
  const viewId = parts.slice(2).join(":");
  const view = pluginRuntime.views.find(
    (item) => item.pluginId === pluginId && item.id === viewId
  );
  if (!view || typeof view.render !== "function" || !viewRequirementsMet(view)) {
    teardownPluginViews();
    return;
  }

  teardownPluginViews();
  host.hidden = false;
  const container = document.createElement("div");
  container.className = "plugin-view-container";
  host.appendChild(container);
  try {
    const cleanup = view.render(container, pluginContext(view));
    pluginRuntime.active.set(key, typeof cleanup === "function" ? cleanup : null);
  } catch (error) {
    container.textContent = `插件加载失败：${error.message}`;
    pluginRuntime.active.set(key, null);
  }
}
function initPluginSystem() {
  installPluginHost();
  bindPluginMarketEvents();
  initPluginPanel();
  const originalSwitchView = window.switchView;
  if (typeof originalSwitchView === "function" && !originalSwitchView.__pluginAware) {
    window.switchView = function patchedSwitchView(view) {
      if (!view || !view.startsWith("plugin:")) teardownPluginViews();
      originalSwitchView(view);
      if (view && view.startsWith("plugin:")) syncPluginViews();
    };
    window.switchView.__pluginAware = true;
  }
}