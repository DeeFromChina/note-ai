async function boot() {
  initPluginSystem();
  bindEvents();
  loadChatToggles();
  loadSidebarCollapse();
  enterApp();
}

const CHAT_TOGGLE_KEYS = {
  thinking: "note-ai.chat.thinking",
  search: "note-ai.chat.search",
};

const UI_TOGGLE_KEYS = {
  sidebar: "note-ai.ui.sidebar-collapsed",
  panel: "note-ai.ui.panel-collapsed",
};

function readStoredFlag(key) {
  try {
    return window.localStorage.getItem(key) === "1";
  } catch (error) {
    return false;
  }
}

function writeStoredFlag(key, value) {
  try {
    window.localStorage.setItem(key, value ? "1" : "0");
  } catch (error) {
    // storage may be unavailable in private mode; toggles still work per session
  }
}

function applyChatToggle(kind) {
  const enabled = kind === "thinking" ? state.thinkingEnabled : state.searchEnabled;
  const button = kind === "thinking" ? elements.toggleThinking : elements.toggleSearch;
  if (!button) return;
  button.setAttribute("aria-pressed", enabled ? "true" : "false");
}

function setChatToggle(kind, enabled) {
  if (kind === "thinking") {
    state.thinkingEnabled = enabled;
    writeStoredFlag(CHAT_TOGGLE_KEYS.thinking, enabled);
  } else {
    state.searchEnabled = enabled;
    writeStoredFlag(CHAT_TOGGLE_KEYS.search, enabled);
  }
  applyChatToggle(kind);
}

function loadChatToggles() {
  state.thinkingEnabled = readStoredFlag(CHAT_TOGGLE_KEYS.thinking);
  state.searchEnabled = readStoredFlag(CHAT_TOGGLE_KEYS.search);
  applyChatToggle("thinking");
  applyChatToggle("search");
}

function setSidebarCollapsed(collapsed) {
  state.sidebarCollapsed = Boolean(collapsed);
  writeStoredFlag(UI_TOGGLE_KEYS.sidebar, state.sidebarCollapsed);
  if (elements.appShell) {
    elements.appShell.classList.toggle("sidebar-collapsed", state.sidebarCollapsed);
  }
  if (elements.sidebarToggleButton) {
    const expanded = state.sidebarCollapsed ? "false" : "true";
    const label = state.sidebarCollapsed ? "展开左侧栏" : "收起左侧栏";
    elements.sidebarToggleButton.setAttribute("aria-expanded", expanded);
    elements.sidebarToggleButton.setAttribute("aria-label", label);
    elements.sidebarToggleButton.setAttribute("title", label);
    elements.sidebarToggleButton.textContent = state.sidebarCollapsed ? "›" : "‹";
  }
}

function loadSidebarCollapse() {
  setSidebarCollapsed(readStoredFlag(UI_TOGGLE_KEYS.sidebar));
}

function switchView(view) {
  state.view = view;
  elements.workspace.hidden = view !== "talk";
  // 插件视图挂在 .main-stack 里与 .main-column 同级，进入插件视图时
  // 必须把整列一起收起，否则残留的对话列会与插件视图横向挤占宽度。
  const mainColumn = document.querySelector(".main-column");
  if (mainColumn) mainColumn.hidden = view !== "talk";
  renderSessions();
}

function enterApp() {
  elements.appShell.hidden = false;
  createFreshSession();
  refreshSessions();
  refreshAccountMenu();
  autoSyncDeepseekHistory();
  checkForUpdates();
  switchView("talk");
  refreshPlugins();
  startComposerPolling();
}

const UPDATE_RELEASE_URL = "https://github.com/DeeFromChina/note-ai/releases/latest";

async function fetchUpdateStatus() {
  const response = await fetch("/api/version");
  if (!response.ok) return null;
  return await response.json();
}

async function checkForUpdates() {
  try {
    const payload = await fetchUpdateStatus();
    if (!payload) return;
    state.updateStatus = payload;
    renderUpdatePill();
  } catch (error) {
    // update check is best-effort and must never block the app
  }
}

function renderUpdatePill() {
  const payload = state.updateStatus;
  if (!payload) return;
  const pill = elements.updatePill;
  if (payload.outdated) {
    pill.textContent = "版本过旧，需手动安装";
    pill.hidden = false;
    return;
  }
  if (!payload.should_notify || !payload.has_update || !payload.latest) return;
  pill.textContent = `发现新版本 v${payload.latest}`;
  pill.hidden = false;
}

function onUpdatePillClick(event) {
  event.preventDefault();
  const payload = state.updateStatus;
  if (!payload) return;
  if (payload.outdated) {
    window.open(payload.url || UPDATE_RELEASE_URL, "_blank", "noopener");
    return;
  }
  promptUpdateDownload(payload);
}

function promptUpdateDownload(payload) {
  openConfirmModal(
    "发现新版本",
    `检测到新版本 v${payload.latest}，是否下载并安装更新？安装完成后应用会自动重启。`,
    () => installUpdate(),
  );
}

async function installUpdate() {
  setBusy(true, "正在下载更新...");
  try {
    const response = await apiFetch("/api/update/install", { method: "POST" });
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) throw makeApiError(payload, "更新失败");
    setBusy(true, "更新已下载，应用即将重启...");
  } catch (error) {
    setBusy(false, error.message || "更新失败");
  }
}

async function checkUpdateNow() {
  closeAccountMenu();
  setBusy(true, "正在检查更新...");
  try {
    const payload = await fetchUpdateStatus();
    state.updateStatus = payload;
    renderUpdatePill();
    if (!payload) {
      setBusy(false, "检查更新失败");
      return;
    }
    if (payload.outdated) {
      setBusy(false, "版本过旧，需手动安装");
      openConfirmModal("版本过旧", "当前版本过旧，无法自动更新。是否前往下载页面手动安装？", () => {
        window.open(payload.url || UPDATE_RELEASE_URL, "_blank", "noopener");
      });
      return;
    }
    if (!payload.has_update) {
      setBusy(false, "已是最新版本");
      openConfirmModal("已是最新版本", `当前已是最新版本 v${payload.current}。`, () => {});
      return;
    }
    setBusy(false, `发现新版本 v${payload.latest}`);
    promptUpdateDownload(payload);
  } catch (error) {
    setBusy(false, error.message || "检查更新失败");
  }
}

function toast(text) {
  if (!elements.toast) return;
  elements.toast.textContent = text;
  elements.toast.classList.add("show");
  clearTimeout(toast._timer);
  toast._timer = setTimeout(() => elements.toast.classList.remove("show"), 2200);
}

function openConfirmModal(title, text, onConfirm) {
  elements.confirmTitle.textContent = title;
  elements.confirmText.textContent = text;
  elements.confirmModal.hidden = false;
  elements.confirmOk.onclick = () => {
    closeConfirmModal();
    onConfirm();
  };
}

function closeConfirmModal() {
  elements.confirmModal.hidden = true;
  elements.confirmOk.onclick = null;
}

function bindEvents() {
  elements.composerForm.addEventListener("submit", onSubmit);
  elements.composerSources.addEventListener("click", composerHandleClick);
  elements.messageInput.addEventListener("keydown", onMessageKeydown);
  elements.toggleThinking.addEventListener("click", () => setChatToggle("thinking", !state.thinkingEnabled));
  elements.toggleSearch.addEventListener("click", () => setChatToggle("search", !state.searchEnabled));
  elements.chatStream.addEventListener("scroll", () => updateActiveQuestion(false), { passive: true });
  elements.newSessionButton.addEventListener("click", () => {
    createFreshSession();
    renderSessions();
  });
  elements.brandHome.addEventListener("click", goWelcome);
  elements.sidebarToggleButton.addEventListener("click", () =>
    setSidebarCollapsed(!state.sidebarCollapsed)
  );
  elements.accountButton.addEventListener("click", toggleAccountMenu);
  elements.accountMenu.addEventListener("click", onAccountMenuAction);
  elements.updatePill.addEventListener("click", onUpdatePillClick);
  elements.sessionMenu.addEventListener("click", onSessionMenuAction);
  document.addEventListener("click", (event) => {
    if (!elements.sessionMenu.hidden) {
      if (!elements.sessionMenu.contains(event.target)) closeSessionMenu();
    }
    if (!elements.accountMenu.hidden) {
      if (!elements.accountMenu.contains(event.target) && !elements.accountButton.contains(event.target)) {
        closeAccountMenu();
      }
    }
  });
  window.addEventListener("scroll", (event) => {
    // 菜单锚点位于左侧栏 session-list 内，只有侧栏滚动才会让菜单错位；
    // 中间聊天区在流式输出时会持续自动滚动，不应触发关闭菜单。
    if (!(event.target instanceof Element) || !elements.sessionList.contains(event.target)) return;
    closeSessionMenu();
    closeAccountMenu();
  }, true);
  window.addEventListener("resize", () => {
    closeSessionMenu();
    closeAccountMenu();
  });
  elements.llmConfigClose.addEventListener("click", closeLLMConfigModal);
  elements.llmConfigModal.addEventListener("click", (event) => {
    if (event.target === elements.llmConfigModal) closeLLMConfigModal();
  });
  elements.llmConfigSave.addEventListener("click", saveLLMConfig);
  elements.llmConfigClear.addEventListener("click", clearLLMConfig);
  elements.llmConfigFetchModels.addEventListener("click", fetchLLMModels);

  elements.confirmCancel.addEventListener("click", closeConfirmModal);
  elements.confirmClose.addEventListener("click", closeConfirmModal);
  elements.confirmModal.addEventListener("click", (event) => {
    if (event.target === elements.confirmModal) closeConfirmModal();
  });
}

async function apiFetch(url, options = {}) {
  const response = await fetch(url, options);
  if (response.status === 401) {
    promptDeepseekRebind("请先绑定 DeepSeek 账号");
    throw new Error("请先绑定 DeepSeek 账号");
  }
  return response;
}

function makeApiError(payload, fallback) {
  const error = new Error((payload && payload.error) || fallback);
  if (payload && payload.code) error.code = payload.code;
  return error;
}

function onMessageKeydown(event) {
  if (event.key !== "Enter") return;
  if (event.shiftKey) return;
  if (event.isComposing) return;
  event.preventDefault();
  if (!elements.sendButton.disabled) {
    elements.composerForm.requestSubmit();
  }
}

async function onSubmit(event) {
  event.preventDefault();
  const message = elements.messageInput.value.trim();
  if (!message) return;

  const pendingMessage = { role: "user", content: message };
  appendMessages([pendingMessage], { reset: false });
  elements.messageInput.value = "";
  composerResetSources();
  setBusy(true, "正在生成回答...");

  const stream = startStreamingMessage();
  let answer = "";
  let settled = false;

  try {
    const response = await apiFetch("/api/chat", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        session_id: state.currentSessionId,
        message,
        stream: true,
        thinking: state.thinkingEnabled,
        search: state.searchEnabled,
      }),
    });
    if (!response.ok) {
      const payload = await response.json().catch(() => ({}));
      throw makeApiError(payload, "请求失败");
    }

    await readEventStream(response, (name, data) => {
      if (name === "session") {
        if (data && data.session_id) state.currentSessionId = data.session_id;
        return;
      }
      if (name === "thinking") {
        const text = String((data && data.text) || "");
        stream.appendThinking(text);
        return;
      }
      if (name === "delta") {
        const text = String((data && data.text) || "");
        answer += text;
        stream.append(text);
        return;
      }
      if (name === "answer") {
        answer = String((data && data.answer) || answer);
        if (data && data.session_id) state.currentSessionId = data.session_id;
        stream.finish(answer);
        setBusy(true, "正在保存会话...");
        return;
      }
      if (name === "error") {
        throw makeApiError(data || {}, "生成失败");
      }
      if (name === "done") {
        settled = true;
        const payload = data || {};
        state.currentSessionId = payload.session_id || state.currentSessionId;
        renderSessionTitle(payload.session_title || payload.session_id);
        stream.finish(payload.answer || answer);
        setBusy(false, "回答完成");
        refreshSessions().catch(() => {});
      }
    });

    if (!settled) {
      throw new Error("连接已中断，请重试");
    }
  } catch (error) {
    if ((stream.hasContent() || stream.hasThinking()) && !settled) {
      stream.finish();
    } else if (!settled) {
      stream.remove();
    }
    if (error.code === "deepseek_auth_required") {
      setBusy(false, "DeepSeek 授权已过期");
      promptDeepseekRebind(error.message);
      return;
    }
    setBusy(false, error.message || "生成失败");
  }
}