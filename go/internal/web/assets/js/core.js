async function boot() {
  initPluginSystem();
  bindEvents();
  loadChatToggles();
  enterApp();
}

const CHAT_TOGGLE_KEYS = {
  thinking: "note-ai.chat.thinking",
  search: "note-ai.chat.search",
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

async function checkForUpdates() {
  try {
    const response = await fetch("/api/version");
    if (!response.ok) return;
    const payload = await response.json();
    if (!payload.should_notify || !payload.has_update || !payload.latest) return;
    const pill = elements.updatePill;
    pill.textContent = `发现新版本 v${payload.latest}`;
    pill.href = payload.url || "https://github.com/DeeFromChina/note-ai/releases/latest";
    pill.hidden = false;
  } catch (error) {
    // update check is best-effort and must never block the app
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
  elements.accountButton.addEventListener("click", toggleAccountMenu);
  elements.accountMenu.addEventListener("click", onAccountMenuAction);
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