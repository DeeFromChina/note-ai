async function boot() {
  initPluginSystem();
  bindEvents();
  loadChatToggles();
  await resolveSession();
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

async function resolveSession() {
  try {
    const response = await fetch("/api/auth/me");
    const payload = await response.json();
    state.singleUser = Boolean(payload.single_user);
    if (payload.user) {
      enterApp(payload.user);
      return;
    }
  } catch (error) {
    // network hiccup: fall back to the auth screen
  }
  showAuth();
}

function switchView(view) {
  state.view = view;
  elements.workspace.hidden = view !== "talk";
  renderSessions();
}

function enterApp(user) {
  state.user = user;
  elements.headerLogoutButton.hidden = state.singleUser;
  elements.authShell.hidden = true;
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

function showAuth() {
  state.user = null;
  state.sessions = [];
  state.currentSessionId = null;
  state.autoSyncStarted = false;
  elements.updatePill.hidden = true;
  elements.appShell.hidden = true;
  elements.authShell.hidden = false;
  elements.authPassword.value = "";
  elements.authPasswordConfirm.value = "";
  setAuthMode(state.authMode || "login");
}

function setAuthMode(mode) {
  state.authMode = mode;
  const isLogin = mode === "login";
  elements.authTabLogin.classList.toggle("active", isLogin);
  elements.authTabRegister.classList.toggle("active", !isLogin);
  elements.authSubmit.textContent = isLogin ? "登录" : "注册";
  elements.authPassword.setAttribute("autocomplete", isLogin ? "current-password" : "new-password");
  elements.authConfirmField.hidden = isLogin;
  elements.authPasswordConfirm.value = "";
  setPasswordVisible(elements.authPassword, elements.authPasswordToggle, false);
  setPasswordVisible(elements.authPasswordConfirm, elements.authPasswordConfirmToggle, false);
  elements.authError.textContent = "";
}

function setPasswordVisible(input, button, visible) {
  input.type = visible ? "text" : "password";
  button.textContent = visible ? "隐藏" : "显示";
  button.setAttribute("aria-label", visible ? "隐藏密码" : "显示密码");
  button.setAttribute("title", visible ? "隐藏密码" : "显示密码");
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
  elements.authForm.addEventListener("submit", onAuthSubmit);
  elements.authTabLogin.addEventListener("click", () => setAuthMode("login"));
  elements.authTabRegister.addEventListener("click", () => setAuthMode("register"));
  elements.authPasswordToggle.addEventListener("click", () => {
    setPasswordVisible(elements.authPassword, elements.authPasswordToggle, elements.authPassword.type === "password");
  });
  elements.authPasswordConfirmToggle.addEventListener("click", () => {
    setPasswordVisible(
      elements.authPasswordConfirm,
      elements.authPasswordConfirmToggle,
      elements.authPasswordConfirm.type === "password",
    );
  });
  elements.headerLogoutButton.addEventListener("click", logout);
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
  window.addEventListener("scroll", () => {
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

async function onAuthSubmit(event) {
  event.preventDefault();
  const username = elements.authUsername.value.trim();
  const password = elements.authPassword.value;
  if (!username || !password) {
    elements.authError.textContent = "请填写用户名和密码";
    return;
  }
  if (state.authMode === "register" && password !== elements.authPasswordConfirm.value) {
    elements.authError.textContent = "两次输入的密码不一致";
    return;
  }

  elements.authSubmit.disabled = true;
  elements.authError.textContent = "";
  try {
    const response = await fetch(`/api/auth/${state.authMode}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ username, password }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "操作失败");
    elements.authPassword.value = "";
    elements.authPasswordConfirm.value = "";
    enterApp(payload.user);
  } catch (error) {
    elements.authError.textContent = error.message || "操作失败";
  } finally {
    elements.authSubmit.disabled = false;
  }
}

async function logout() {
  try {
    await fetch("/api/auth/logout", { method: "POST" });
  } catch (error) {
    // clearing local state is enough even if the request fails
  }
  showAuth();
}

async function apiFetch(url, options = {}) {
  const response = await fetch(url, options);
  if (response.status === 401) {
    showAuth();
    throw new Error("登录已过期，请重新登录");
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