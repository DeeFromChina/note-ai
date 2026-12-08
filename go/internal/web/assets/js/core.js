async function boot() {
  bindEvents();
  await resolveSession();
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

function enterApp(user) {
  state.user = user;
  elements.headerLogoutButton.hidden = state.singleUser;
  elements.authShell.hidden = true;
  elements.appShell.hidden = false;
  createFreshSession();
  refreshSessions();
  refreshArticles();
  refreshAccountMenu();
  autoSyncDeepseekHistory();
  checkForUpdates();
  syncTopicToggleVisibility();
  switchView("talk");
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

function setTopicCollapsed(collapsed) {
  state.topicCollapsed = collapsed;
  elements.workspace.classList.toggle("topic-collapsed", collapsed);
  syncTopicToggleVisibility();
}

function syncTopicToggleVisibility() {
  const isWide = window.matchMedia("(min-width: 1081px)").matches;
  elements.topicCollapseButton.hidden = !isWide;
  elements.topicExpandButton.hidden = !isWide || !state.topicCollapsed;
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
  elements.topicCollapseButton.addEventListener("click", () => setTopicCollapsed(true));
  elements.topicExpandButton.addEventListener("click", () => setTopicCollapsed(false));
  elements.composerForm.addEventListener("submit", onSubmit);
  elements.messageInput.addEventListener("keydown", onMessageKeydown);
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
    syncTopicToggleVisibility();
  });
  elements.deepseekClose.addEventListener("click", closeDeepseekModal);
  elements.deepseekModal.addEventListener("click", (event) => {
    if (event.target === elements.deepseekModal) closeDeepseekModal();
  });
  elements.deepseekSave.addEventListener("click", saveDeepseekCredentials);
  elements.deepseekBrowserLogin.addEventListener("click", startBrowserLogin);
  elements.deepseekVerify.addEventListener("click", verifyDeepseekCredentials);
  elements.deepseekClear.addEventListener("click", clearDeepseekCredentials);
  elements.deepseekSync.addEventListener("click", syncDeepseekHistory);
  elements.llmConfigButton.addEventListener("click", openLLMConfigModal);
  elements.llmConfigClose.addEventListener("click", closeLLMConfigModal);
  elements.llmConfigModal.addEventListener("click", (event) => {
    if (event.target === elements.llmConfigModal) closeLLMConfigModal();
  });
  elements.llmConfigSave.addEventListener("click", saveLLMConfig);
  elements.llmConfigClear.addEventListener("click", clearLLMConfig);
  elements.llmConfigFetchModels.addEventListener("click", fetchLLMModels);

  elements.sideNav.addEventListener("click", (event) => {
    const button = event.target.closest(".side-nav-item");
    if (!button) return;
    switchView(button.dataset.view);
  });
  elements.generateArticleButton.addEventListener("click", generateArticle);
  elements.workFilter.addEventListener("click", (event) => {
    const button = event.target.closest(".seg-btn");
    if (!button) return;
    state.workFilter = button.dataset.filter;
    for (const item of elements.workFilter.querySelectorAll(".seg-btn")) {
      item.classList.toggle("active", item === button);
    }
    renderWorks();
  });
  elements.articleBack.addEventListener("click", () => {
    const article = currentArticle();
    const sessionId = (article && article.source_session_id) || state.currentSessionId;
    if (sessionId) {
      switchView("talk");
      loadSession(sessionId);
      return;
    }
    switchView("talk");
  });
  elements.articleCopy.addEventListener("click", copyArticleMarkdown);
  elements.articleToPlan.addEventListener("click", addArticleToPlan);
  elements.articleEdit.addEventListener("click", toggleArticleEditing);
  elements.subSend.addEventListener("click", sendSubChat);
  elements.subInput.addEventListener("keydown", (event) => {
    if (event.key === "Enter" && !event.isComposing) {
      event.preventDefault();
      sendSubChat();
    }
  });
  elements.scopeAll.addEventListener("change", renderScopeHint);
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
  setBusy(true, "正在生成回答并更新主题文档...");

  try {
    const response = await apiFetch("/api/chat", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        session_id: state.currentSessionId,
        message,
      }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "请求失败");

    state.currentSessionId = payload.session_id;
    renderSessionTitle(payload.session_title || payload.topic_document?.title || payload.session_id);
    appendMessages([{ role: "assistant", content: payload.answer }], { reset: false });
    renderTopic(payload.topic_document);
    setBusy(false, payload.topic_degraded ? "回答完成（本轮归纳未完全成功，已保存已完成的部分）" : "文档已更新");
    refreshSessions().catch(() => {});
  } catch (error) {
    setBusy(false, error.message || "生成失败");
  }
}