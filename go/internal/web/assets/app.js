const state = {
  currentSessionId: null,
  sessions: [],
  currentSessionTitle: "",
  user: null,
  authMode: "login",
  singleUser: false,
  autoSyncStarted: false,
  accountLoading: false,
  accountStatus: null,
  chatNavActive: -1,
  topicCollapsed: false,
  sessionHasMore: false,
  sessionNextBefore: 0,
  sessionTotalMessages: 0,
  sessionLoadingMore: false,
};

const elements = {
  authShell: document.getElementById("auth-shell"),
  appShell: document.getElementById("app-shell"),
  authForm: document.getElementById("auth-form"),
  authUsername: document.getElementById("auth-username"),
  authPassword: document.getElementById("auth-password"),
  authPasswordConfirm: document.getElementById("auth-password-confirm"),
  authConfirmField: document.getElementById("auth-confirm-field"),
  authPasswordToggle: document.getElementById("auth-password-toggle"),
  authPasswordConfirmToggle: document.getElementById("auth-password-confirm-toggle"),
  authError: document.getElementById("auth-error"),
  authSubmit: document.getElementById("auth-submit"),
  authTabLogin: document.getElementById("auth-tab-login"),
  authTabRegister: document.getElementById("auth-tab-register"),
  headerLogoutButton: document.getElementById("header-logout-btn"),
  updatePill: document.getElementById("update-pill"),
  sessionList: document.getElementById("session-list"),
  sessionTitle: document.getElementById("session-title"),
  workspace: document.getElementById("workspace"),
  topicPanel: document.getElementById("topic-panel"),
  topicCollapseButton: document.getElementById("topic-collapse-btn"),
  topicExpandButton: document.getElementById("topic-expand-btn"),
  chatStream: document.getElementById("chat-stream"),
  chatNav: document.getElementById("chat-nav"),
  chatNavRail: document.getElementById("chat-nav-rail"),
  chatNavList: document.getElementById("chat-nav-list"),
  composerForm: document.getElementById("composer-form"),
  messageInput: document.getElementById("message-input"),
  statusText: document.getElementById("status-text"),
  sendButton: document.getElementById("send-button"),
  topicTitle: document.getElementById("topic-title"),
  topicOverview: document.getElementById("topic-overview"),
  topicOutline: document.getElementById("topic-outline"),
  keyPoints: document.getElementById("key-points"),
  discussedPoints: document.getElementById("discussed-points"),
  openQuestions: document.getElementById("open-questions"),
  nextSteps: document.getElementById("next-steps"),
  newSessionButton: document.getElementById("new-session-btn"),
  sessionMenu: document.getElementById("session-menu"),
  accountButton: document.getElementById("account-btn"),
  accountAvatar: document.getElementById("account-avatar"),
  accountName: document.getElementById("account-name"),
  accountSub: document.getElementById("account-sub"),
  accountMenu: document.getElementById("account-menu"),
  accountMenuList: document.getElementById("account-menu-list"),
  deepseekModal: document.getElementById("deepseek-modal"),
  deepseekClose: document.getElementById("deepseek-close"),
  deepseekStatus: document.getElementById("deepseek-status"),
  deepseekCookie: document.getElementById("deepseek-cookie"),
  deepseekBearer: document.getElementById("deepseek-bearer"),
  deepseekError: document.getElementById("deepseek-error"),
  deepseekBrowserLogin: document.getElementById("deepseek-browser-login"),
  deepseekVerify: document.getElementById("deepseek-verify"),
  deepseekClear: document.getElementById("deepseek-clear"),
  deepseekSave: document.getElementById("deepseek-save"),
  deepseekSync: document.getElementById("deepseek-sync"),
  deepseekSyncStatus: document.getElementById("deepseek-sync-status"),
  sessionItemTemplate: document.getElementById("session-item-template"),
  messageTemplate: document.getElementById("message-template"),
  guideTemplate: document.getElementById("guide-template"),
};

boot();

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
  refreshAccountMenu();
  autoSyncDeepseekHistory();
  checkForUpdates();
  syncTopicToggleVisibility();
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
    setBusy(false, payload.topic_degraded ? "回答完成（本轮归纳失败，已保留上一版文档）" : "文档已更新");
    refreshSessions().catch(() => {});
  } catch (error) {
    setBusy(false, error.message || "生成失败");
  }
}

async function refreshSessions() {
  const response = await apiFetch("/api/sessions");
  const payload = await response.json();
  state.sessions = payload.sessions || [];
  renderSessions();
}

async function loadSession(sessionId) {
  setBusy(true, "正在载入主题...");
  const response = await apiFetch(`/api/session/${encodeURIComponent(sessionId)}`);
  const payload = await response.json();
  if (!response.ok) {
    setBusy(false, payload.error || "载入失败");
    return;
  }
  state.currentSessionId = payload.session_id;
  state.sessionHasMore = Boolean(payload.has_more);
  state.sessionNextBefore = payload.next_before || 0;
  state.sessionTotalMessages = payload.total_messages || 0;
  renderSessionTitle(payload.session_title || payload.topic_document?.title || payload.session_id);
  appendMessages(payload.messages || [], { reset: true });
  renderLoadEarlier();
  renderTopic(payload.topic_document);
  renderSessions();
  setBusy(false, "主题已载入");
}

async function loadEarlierMessages() {
  if (!state.currentSessionId || !state.sessionHasMore || state.sessionLoadingMore) return;
  state.sessionLoadingMore = true;
  renderLoadEarlier();
  try {
    const query = `limit=50&before=${state.sessionNextBefore}`;
    const response = await apiFetch(`/api/session/${encodeURIComponent(state.currentSessionId)}?${query}`);
    const payload = await response.json();
    if (!response.ok) {
      setBusy(false, payload.error || "载入更早消息失败");
      return;
    }
    state.sessionHasMore = Boolean(payload.has_more);
    state.sessionNextBefore = payload.next_before || 0;
    prependMessages(payload.messages || []);
    renderLoadEarlier();
    setBusy(false, "已载入更早消息");
  } finally {
    state.sessionLoadingMore = false;
    renderLoadEarlier();
  }
}

function renderLoadEarlier() {
  const existing = document.getElementById("load-earlier-bar");
  if (existing) existing.remove();
  if (!state.sessionHasMore) return;

  const bar = document.createElement("div");
  bar.id = "load-earlier-bar";
  bar.className = "load-earlier-bar";

  const button = document.createElement("button");
  button.type = "button";
  button.className = "load-earlier-btn";
  button.textContent = state.sessionLoadingMore ? "正在载入..." : "载入更早的消息";
  button.disabled = state.sessionLoadingMore;
  button.addEventListener("click", loadEarlierMessages);

  bar.appendChild(button);
  elements.chatStream.insertBefore(bar, elements.chatStream.firstChild);
}

function prependMessages(messages) {
  if (!messages.length) return;
  const bar = document.getElementById("load-earlier-bar");
  const anchor = bar ? bar.nextSibling : elements.chatStream.firstChild;
  const scrollHeightBefore = elements.chatStream.scrollHeight;
  const scrollTopBefore = elements.chatStream.scrollTop;
  const fragment = document.createDocumentFragment();
  for (const message of messages) {
    fragment.appendChild(renderMessage(message));
  }
  elements.chatStream.insertBefore(fragment, anchor);
  elements.chatStream.scrollTop = scrollTopBefore + (elements.chatStream.scrollHeight - scrollHeightBefore);
  refreshChatNav();
}

const SESSION_GROUPS = ["置顶", "今天", "昨天", "7日内", "历史"];

function classifySession(session) {
  if (session.pinned) return "置顶";
  const date = new Date(session.updated_at);
  if (Number.isNaN(date.getTime())) return "历史";
  const now = new Date();
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const startOfYesterday = new Date(startOfToday);
  startOfYesterday.setDate(startOfYesterday.getDate() - 1);
  const startOfWindow = new Date(startOfToday);
  startOfWindow.setDate(startOfWindow.getDate() - 7);
  if (date >= startOfToday) return "今天";
  if (date >= startOfYesterday) return "昨天";
  if (date >= startOfWindow) return "7日内";
  return "历史";
}

function renderSessions() {
  elements.sessionList.innerHTML = "";
  const groups = new Map(SESSION_GROUPS.map((label) => [label, []]));
  for (const session of state.sessions) {
    groups.get(classifySession(session)).push(session);
  }
  for (const label of SESSION_GROUPS) {
    const sessions = groups.get(label);
    if (!sessions.length) continue;
    const heading = document.createElement("p");
    heading.className = "session-group-label";
    heading.textContent = label;
    elements.sessionList.appendChild(heading);
    for (const session of sessions) {
      const node = elements.sessionItemTemplate.content.firstElementChild.cloneNode(true);
      node.dataset.sessionId = session.session_id;
      node.querySelector(".session-item-title").textContent = session.title || session.session_id;
      if (session.session_id === state.currentSessionId) node.classList.add("active");
      node.querySelector(".session-item-main").addEventListener("click", () => loadSession(session.session_id));
      node.querySelector(".session-item-more").addEventListener("click", (event) => {
        event.stopPropagation();
        openSessionMenu(event.currentTarget, session);
      });
      elements.sessionList.appendChild(node);
    }
  }
}

function openSessionMenu(anchor, session) {
  const menu = elements.sessionMenu;
  menu.dataset.sessionId = session.session_id;
  menu.querySelector('[data-action="pin"]').textContent = session.pinned ? "取消置顶" : "置顶";
  menu.hidden = false;
  const rect = anchor.getBoundingClientRect();
  const menuWidth = menu.offsetWidth;
  menu.style.top = `${rect.bottom + 6}px`;
  menu.style.left = `${Math.max(8, Math.min(rect.right - menuWidth, window.innerWidth - menuWidth - 8))}px`;
}

function closeSessionMenu() {
  elements.sessionMenu.hidden = true;
  delete elements.sessionMenu.dataset.sessionId;
}

function currentMenuSession() {
  const sessionId = elements.sessionMenu.dataset.sessionId;
  return state.sessions.find((item) => item.session_id === sessionId) || null;
}

async function onSessionMenuAction(event) {
  const action = event.target.dataset.action;
  const session = currentMenuSession();
  closeSessionMenu();
  if (!action || !session) return;
  if (action === "rename") return renameSession(session);
  if (action === "pin") return togglePinSession(session);
  if (action === "delete") return deleteSession(session);
}

function appendMessages(messages, { reset }) {
  if (reset) {
    elements.chatStream.innerHTML = "";
  }
  if (!messages.length) {
    renderGuide();
    refreshChatNav();
    return;
  }

  if (!reset && elements.chatStream.querySelector(".guide-card")) {
    elements.chatStream.innerHTML = "";
  }

  for (const message of messages) {
    elements.chatStream.appendChild(renderMessage(message));
  }
  elements.chatStream.scrollTop = elements.chatStream.scrollHeight;
  refreshChatNav();
}

function refreshChatNav() {
  const nodes = questionNodes();
  const rail = elements.chatNavRail;
  const list = elements.chatNavList;
  rail.innerHTML = "";
  list.innerHTML = "";

  nodes.forEach((node, index) => {
    const bubble = node.querySelector(".message-bubble");
    const text = String(bubble ? bubble.textContent : "").replace(/\s+/g, " ").trim() || `问题 ${index + 1}`;
    const label = text.length > 10 ? `${text.slice(0, 10)}…` : text;

    const line = document.createElement("button");
    line.className = "chat-nav-line";
    line.type = "button";
    line.setAttribute("aria-label", label);
    line.setAttribute("title", label);
    line.addEventListener("click", () => scrollToQuestion(index));
    rail.appendChild(line);

    const item = document.createElement("button");
    item.className = "chat-nav-item";
    item.type = "button";
    item.setAttribute("aria-label", label);
    item.setAttribute("title", text);

    const itemText = document.createElement("span");
    itemText.className = "chat-nav-item-text";
    itemText.textContent = label;

    const mark = document.createElement("span");
    mark.className = "chat-nav-item-mark";

    item.append(itemText, mark);
    item.addEventListener("click", () => scrollToQuestion(index));
    list.appendChild(item);
  });

  elements.chatNav.hidden = nodes.length === 0;
  if (!nodes.length) {
    state.chatNavActive = -1;
    return;
  }
  updateActiveQuestion(true);
}

function questionNodes() {
  return Array.from(elements.chatStream.children).filter(
    (node) => node.classList.contains("message") && node.classList.contains("user")
  );
}

function scrollToQuestion(index) {
  const node = questionNodes()[index];
  if (!node) return;
  node.scrollIntoView({ behavior: "smooth", block: "start" });
}

function updateActiveQuestion(force) {
  const nodes = questionNodes();
  if (!nodes.length) {
    state.chatNavActive = -1;
    return;
  }
  const streamTop = elements.chatStream.getBoundingClientRect().top;
  let active = 0;
  nodes.forEach((node, index) => {
    if (node.getBoundingClientRect().top - streamTop <= 48) active = index;
  });
  if (!force && active === state.chatNavActive) return;
  state.chatNavActive = active;

  const lines = elements.chatNavRail.children;
  const items = elements.chatNavList.children;
  for (let index = 0; index < lines.length; index += 1) {
    lines[index].classList.toggle("active", index === active);
  }
  for (let index = 0; index < items.length; index += 1) {
    const item = items[index];
    const isActive = index === active;
    item.classList.toggle("active", isActive);
    if (isActive) keepNavItemVisible(item, elements.chatNavList);
  }
  keepNavItemVisible(lines[active], elements.chatNavRail);
}

function keepNavItemVisible(item, container) {
  if (!item || !container.clientHeight) return;
  const containerRect = container.getBoundingClientRect();
  const itemRect = item.getBoundingClientRect();
  if (itemRect.top < containerRect.top) {
    container.scrollTop -= containerRect.top - itemRect.top;
  } else if (itemRect.bottom > containerRect.bottom) {
    container.scrollTop += itemRect.bottom - containerRect.bottom;
  }
}

function renderGuide() {
  const node = elements.guideTemplate.content.firstElementChild.cloneNode(true);
  elements.chatStream.appendChild(node);
}

function renderMessage(message) {
  const node = elements.messageTemplate.content.firstElementChild.cloneNode(true);
  node.classList.add(message.role);
  node.querySelector(".message-role").textContent = message.role === "user" ? "You" : "Note AI";
  const bubble = node.querySelector(".message-bubble");
  bubble.classList.add("markdown");
  bubble.innerHTML = renderMarkdown(message.content);

  const rawText = String(message.content || "");
  const copyButton = node.querySelector(".message-copy");
  copyButton.addEventListener("click", () => copyMessage(copyButton, rawText));
  return node;
}

async function copyMessage(button, text) {
  const content = String(text || "");
  if (!content) return;
  let copied = false;
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(content);
      copied = true;
    }
  } catch (error) {
    copied = false;
  }
  if (!copied) {
    const helper = document.createElement("textarea");
    helper.value = content;
    helper.setAttribute("readonly", "");
    helper.style.position = "fixed";
    helper.style.top = "-1000px";
    helper.style.opacity = "0";
    document.body.appendChild(helper);
    helper.select();
    try {
      copied = document.execCommand("copy");
    } catch (error) {
      copied = false;
    }
    document.body.removeChild(helper);
  }
  flashCopyState(button, copied);
}

function flashCopyState(button, copied) {
  const original = button.dataset.label || "复制内容";
  button.dataset.label = original;
  button.classList.toggle("copied", copied);
  button.setAttribute("aria-label", copied ? "已复制" : "复制失败");
  button.setAttribute("title", copied ? "已复制" : "复制失败");
  button.dataset.timer && clearTimeout(Number(button.dataset.timer));
  const timer = window.setTimeout(() => {
    button.classList.remove("copied");
    button.setAttribute("aria-label", original);
    button.setAttribute("title", original);
    delete button.dataset.timer;
  }, 1600);
  button.dataset.timer = String(timer);
}

function formatInline(text) {
  const slots = [];
  let output = text;
  output = output.replace(/`([^`]+)`/g, (_, code) => {
    slots.push(`<code>${code}</code>`);
    return `\u0001${slots.length - 1}\u0001`;
  });
  output = output.replace(
    /\[([^\]]+)\]\(((?:https?:)?\/\/[^\s)]+)\)/g,
    (_, label, url) => `<a href="${url}" target="_blank" rel="noopener noreferrer">${label}</a>`
  );
  output = output.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
  output = output.replace(/(^|[^A-Za-z0-9_*])\*([^*\n]+)\*(?![A-Za-z0-9_*])/g, "$1<em>$2</em>");
  output = output.replace(/\u0001(\d+)\u0001/g, (_, index) => slots[Number(index)] || "");
  return output;
}

function renderMarkdown(text) {
  const lines = escapeHtml(String(text || "")).split("\n");
  const html = [];
  let listTag = null;
  let inCode = false;
  const codeLines = [];

  const closeList = () => {
    if (listTag) {
      html.push(`</${listTag}>`);
      listTag = null;
    }
  };
  const openList = (tag) => {
    if (listTag !== tag) {
      closeList();
      html.push(`<${tag}>`);
      listTag = tag;
    }
  };

  for (const raw of lines) {
    const line = raw.replace(/\s+$/, "");
    if (/^```/.test(line.trim())) {
      if (inCode) {
        html.push(`<pre><code>${codeLines.join("\n")}</code></pre>`);
        codeLines.length = 0;
        inCode = false;
      } else {
        closeList();
        inCode = true;
      }
      continue;
    }
    if (inCode) {
      codeLines.push(raw);
      continue;
    }
    if (!line.trim()) {
      closeList();
      continue;
    }
    const heading = line.match(/^(#{1,6})\s+(.+)$/);
    if (heading) {
      closeList();
      const level = Math.min(heading[1].length + 2, 6);
      html.push(`<h${level}>${formatInline(heading[2])}</h${level}>`);
      continue;
    }
    if (/^(---|\*\*\*|___)$/.test(line.trim())) {
      closeList();
      html.push("<hr />");
      continue;
    }
    const quote = line.match(/^&gt;\s?(.*)$/);
    if (quote) {
      closeList();
      html.push(`<blockquote>${formatInline(quote[1])}</blockquote>`);
      continue;
    }
    const bullet = line.match(/^\s*[-*+]\s+(.+)$/);
    if (bullet) {
      openList("ul");
      html.push(`<li>${formatInline(bullet[1])}</li>`);
      continue;
    }
    const numbered = line.match(/^\s*\d+[.)]\s+(.+)$/);
    if (numbered) {
      openList("ol");
      html.push(`<li>${formatInline(numbered[1])}</li>`);
      continue;
    }
    closeList();
    html.push(`<p>${formatInline(line)}</p>`);
  }
  if (inCode && codeLines.length) {
    html.push(`<pre><code>${codeLines.join("\n")}</code></pre>`);
  }
  closeList();
  return html.join("");
}

function renderTopic(topicDocument) {
  if (!topicDocument) {
    elements.topicTitle.textContent = "暂无主题";
    elements.topicOverview.textContent = "先发一条消息，右侧会开始累积整个主题的结构化内容。";
    elements.topicOutline.innerHTML = `<p class="empty">暂无目录</p>`;
    fillList(elements.keyPoints, []);
    fillList(elements.discussedPoints, []);
    fillList(elements.openQuestions, []);
    fillList(elements.nextSteps, []);
    return;
  }

  elements.topicTitle.textContent = topicDocument.title || "未命名主题";
  elements.topicOverview.textContent = topicDocument.overview || "暂无概览";
  elements.topicOutline.innerHTML = "";
  if ((topicDocument.outline || []).length === 0) {
    elements.topicOutline.innerHTML = `<p class="empty">暂无目录</p>`;
  } else {
    for (const node of topicDocument.outline) {
      elements.topicOutline.appendChild(renderOutlineNode(node, 1));
    }
  }
  fillList(elements.keyPoints, topicDocument.key_points || []);
  fillList(elements.discussedPoints, topicDocument.discussed_points || []);
  fillList(elements.openQuestions, topicDocument.open_questions || []);
  fillList(elements.nextSteps, topicDocument.next_steps || []);
}

function renderOutlineNode(node, depth) {
  const article = document.createElement("article");
  article.className = `outline-node depth-${depth}`;
  article.innerHTML = `
    <div class="outline-head">
      <strong>${escapeHtml(node.title || "")}</strong>
      <span class="outline-status">${escapeHtml(node.status || "")}</span>
    </div>
    ${node.summary ? `<p class="outline-summary">${escapeHtml(node.summary)}</p>` : ""}
  `;

  for (const child of node.children || []) {
    article.appendChild(renderOutlineNode(child, Math.min(depth + 1, 3)));
  }
  return article;
}

function fillList(container, items) {
  container.innerHTML = "";
  if (!items.length) {
    container.innerHTML = `<li class="empty">暂无</li>`;
    return;
  }
  for (const item of items) {
    const li = document.createElement("li");
    li.textContent = item;
    container.appendChild(li);
  }
}

function renderSessionTitle(title) {
  state.currentSessionTitle = title || "新的讨论主题";
  elements.sessionTitle.textContent = state.currentSessionTitle;
}

function createFreshSession() {
  state.currentSessionId = `web-${Date.now()}`;
  state.sessionHasMore = false;
  state.sessionNextBefore = 0;
  state.sessionTotalMessages = 0;
  renderSessionTitle("新的讨论主题");
  appendMessages([], { reset: true });
  renderLoadEarlier();
  renderTopic(null);
  setBusy(false, "等待提问");
}

async function renameSession(session) {
  const currentTitle = session.title || session.session_id;
  const nextTitle = window.prompt("请输入会话标题", currentTitle);
  if (nextTitle === null) return;
  const title = nextTitle.trim();
  if (!title) return;

  setBusy(true, "正在重命名会话...");
  try {
    const response = await apiFetch(`/api/session/${encodeURIComponent(session.session_id)}/title`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ title }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "重命名失败");

    if (session.session_id === state.currentSessionId) renderSessionTitle(payload.title || title);
    await refreshSessions();
    setBusy(false, "会话标题已更新");
  } catch (error) {
    setBusy(false, error.message || "重命名失败");
  }
}

async function togglePinSession(session) {
  const pinned = !session.pinned;
  setBusy(true, pinned ? "正在置顶会话..." : "正在取消置顶...");
  try {
    const response = await apiFetch(`/api/session/${encodeURIComponent(session.session_id)}/pin`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ pinned }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "操作失败");
    await refreshSessions();
    setBusy(false, pinned ? "会话已置顶" : "已取消置顶");
  } catch (error) {
    setBusy(false, error.message || "操作失败");
  }
}

async function deleteSession(session) {
  if (!window.confirm(`确定删除会话「${session.title || session.session_id}」吗？该操作不可撤销。`)) return;
  setBusy(true, "正在删除会话...");
  try {
    const response = await apiFetch(`/api/session/${encodeURIComponent(session.session_id)}`, {
      method: "DELETE",
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "删除失败");
    if (session.session_id === state.currentSessionId) createFreshSession();
    await refreshSessions();
    setBusy(false, "会话已删除");
  } catch (error) {
    setBusy(false, error.message || "删除失败");
  }
}

function setStatus(text) {
  elements.statusText.textContent = text;
}

function setBusy(isBusy, text) {
  elements.statusText.textContent = text;
  elements.sendButton.disabled = isBusy;
  elements.messageInput.disabled = isBusy;
}

function escapeHtml(text) {
  return text
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

async function openDeepseekModal() {
  elements.deepseekModal.hidden = false;
  elements.deepseekError.textContent = "";
  await refreshDeepseekStatus();
}

function accountDisplayName(status) {
  const active = status.accounts?.find((item) => item.active);
  return (active && active.label) || status.label || "";
}

function renderAccountStatus(status) {
  state.accountStatus = status;
  const accounts = status.accounts || [];
  const name = accountDisplayName(status);
  if (!status.configured) {
    elements.accountAvatar.textContent = "D";
    elements.accountName.textContent = "DeepSeek 未绑定";
    if (!state.accountLoading) elements.accountSub.textContent = "点击绑定账号";
    return;
  }
  const display = name || "已绑定的账号";
  elements.accountAvatar.textContent = display.trim().charAt(0).toUpperCase() || "D";
  elements.accountName.textContent = display;
  if (!state.accountLoading) {
    elements.accountSub.textContent = accounts.length > 1 ? `${accounts.length} 个账号可切换` : "已连接 DeepSeek";
  }
}

function setAccountLoading(active, text) {
  state.accountLoading = active;
  elements.accountSub.classList.toggle("loading", active);
  elements.accountButton.classList.toggle("loading", active);
  if (active) {
    if (text) elements.accountSub.textContent = text;
    return;
  }
  if (state.accountStatus) {
    renderAccountStatus(state.accountStatus);
    return;
  }
  elements.accountSub.textContent = elements.accountName.textContent.startsWith("DeepSeek 未绑定")
    ? "点击绑定账号"
    : "已连接 DeepSeek";
}

function renderAccountMenu(status) {
  const accounts = status.accounts || [];
  elements.accountMenuList.innerHTML = "";
  if (accounts.length) {
    const heading = document.createElement("p");
    heading.className = "account-menu-heading";
    heading.textContent = "切换账号";
    elements.accountMenuList.appendChild(heading);
  }
  for (const account of accounts) {
    const item = document.createElement("button");
    item.className = "session-menu-item account-menu-item";
    item.type = "button";
    item.dataset.accountAction = "switch";
    item.dataset.account = account.account;
    item.textContent = account.label || account.account;
    if (account.active) {
      item.classList.add("active");
      item.textContent = `${item.textContent}（当前）`;
    }
    elements.accountMenuList.appendChild(item);
  }
}

async function toggleAccountMenu() {
  if (!elements.accountMenu.hidden) {
    closeAccountMenu();
    return;
  }
  await refreshAccountMenu();
  if (!state.accountStatus?.configured) {
    await openDeepseekModal();
    return;
  }
  const menu = elements.accountMenu;
  menu.hidden = false;
  const rect = elements.accountButton.getBoundingClientRect();
  const menuWidth = menu.offsetWidth;
  const menuHeight = menu.offsetHeight;
  const left = Math.max(8, Math.min(rect.left, window.innerWidth - menuWidth - 8));
  const top = Math.max(8, rect.top - menuHeight - 6);
  menu.style.left = `${left}px`;
  menu.style.top = `${top}px`;
}

function closeAccountMenu() {
  elements.accountMenu.hidden = true;
}

async function refreshAccountMenu() {
  try {
    const response = await apiFetch("/api/deepseek/credentials");
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "读取账号失败");
    renderAccountStatus(payload);
    renderAccountMenu(payload);
  } catch (error) {
    elements.accountMenuList.innerHTML = "";
  }
}

async function onAccountMenuAction(event) {
  const button = event.target.closest("[data-account-action]");
  if (!button) return;
  const action = button.dataset.accountAction;
  const account = button.dataset.account || "";
  if (action === "rebind") {
    await rebindAccount();
    return;
  }
  if (action === "clear") {
    closeAccountMenu();
    if (!window.confirm("确定退出当前 DeepSeek 账号吗？")) return;
    await clearDeepseekCredentials();
    await refreshAccountMenu();
    return;
  }
  if (action === "switch") {
    closeAccountMenu();
    await switchDeepseekAccount(account);
  }
}

async function switchDeepseekAccount(account) {
  setBusy(true, "正在切换 DeepSeek 账号...");
  try {
    const response = await apiFetch("/api/deepseek/accounts", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ account }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "切换失败");
    renderAccountStatus(payload);
    renderAccountMenu(payload);
    setBusy(false, "已切换账号，正在重新导入历史...");
    state.autoSyncStarted = false;
    await autoSyncDeepseekHistory();
    setBusy(false, "账号切换完成");
  } catch (error) {
    setBusy(false, error.message || "切换账号失败");
  }
}

function closeDeepseekModal() {
  elements.deepseekModal.hidden = true;
}

async function refreshDeepseekStatus() {
  elements.deepseekStatus.textContent = "正在读取凭证状态...";
  try {
    const response = await apiFetch("/api/deepseek/credentials");
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "读取失败");
    renderDeepseekStatus(payload);
  } catch (error) {
    elements.deepseekStatus.textContent = error.message || "读取凭证状态失败";
  }
}

function renderDeepseekStatus(status) {
  renderAccountStatus(status);
  if (!status.configured) {
    elements.deepseekStatus.textContent =
      "尚未配置凭证。点击「打开浏览器登录」，在弹出的浏览器中完成 DeepSeek 登录，凭证会自动写入。";
    return;
  }
  const parts = [];
  parts.push(status.has_bearer ? "Bearer 已配置" : "Bearer 缺失");
  parts.push(status.has_cookie ? "Cookie 已配置" : "Cookie 缺失");
  elements.deepseekStatus.textContent = `凭证已配置（${parts.join("，")}）。网页端强制切分会话时，本地会话会自动重建，对当前对话无影响。`;
}

async function saveDeepseekCredentials() {
  const cookie = elements.deepseekCookie.value.trim();
  const bearer = elements.deepseekBearer.value.trim();
  if (!cookie && !bearer) {
    elements.deepseekError.textContent = "Cookie 与 Bearer 至少填写一项";
    return;
  }
  elements.deepseekSave.disabled = true;
  elements.deepseekError.textContent = "";
  try {
    const response = await apiFetch("/api/deepseek/credentials", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ cookie, bearer }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "保存失败");
    elements.deepseekCookie.value = "";
    elements.deepseekBearer.value = "";
    renderDeepseekStatus(payload);
  } catch (error) {
    elements.deepseekError.textContent = error.message || "保存凭证失败";
  } finally {
    elements.deepseekSave.disabled = false;
  }
}

async function requestBrowserLogin() {
  const response = await apiFetch("/api/deepseek/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
  const payload = await response.json();
  if (!response.ok) throw new Error(payload.error || "浏览器登录失败");
  return payload.job_id;
}

async function startBrowserLogin() {
  elements.deepseekBrowserLogin.disabled = true;
  elements.deepseekError.textContent = "";
  elements.deepseekStatus.textContent = "正在启动浏览器，请在打开的窗口中完成 DeepSeek 登录...";
  try {
    const jobId = await requestBrowserLogin();
    const outcome = await pollBrowserLogin(jobId);
    if (outcome.status === "success") {
      await refreshDeepseekStatus();
      return;
    }
    elements.deepseekStatus.textContent = "浏览器登录未完成";
    if (outcome.error) elements.deepseekError.textContent = outcome.error;
  } catch (error) {
    elements.deepseekStatus.textContent = "浏览器登录未完成";
    elements.deepseekError.textContent = error.message || "浏览器登录失败";
  } finally {
    elements.deepseekBrowserLogin.disabled = false;
  }
}

async function pollBrowserLogin(jobId, options = {}) {
  const silent = Boolean(options.silent);
  const onProgress = options.onProgress || (() => {});
  const deadline = Date.now() + 200 * 1000;
  while (Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 2000));
    let payload;
    try {
      const response = await apiFetch(`/api/deepseek/login/${encodeURIComponent(jobId)}`);
      payload = await response.json();
      if (!response.ok) throw new Error(payload.error || "登录状态读取失败");
    } catch (error) {
      return { status: "failed", error: error.message || "登录状态读取失败" };
    }
    if (payload.status === "success") return { status: "success" };
    if (payload.status === "failed") {
      return { status: "failed", error: payload.error || "浏览器登录失败" };
    }
    if (silent) onProgress();
    else elements.deepseekStatus.textContent = "等待浏览器中的 DeepSeek 登录完成...";
  }
  return { status: "timeout", error: "浏览器登录超时，请重试" };
}

async function rebindAccount() {
  closeAccountMenu();
  setAccountLoading(true, "正在打开浏览器登录...");
  try {
    const jobId = await requestBrowserLogin();
    const outcome = await pollBrowserLogin(jobId, {
      silent: true,
      onProgress: () => setAccountLoading(true, "等待浏览器中完成登录..."),
    });
    if (outcome.status === "timeout") {
      setStatus("浏览器登录超时，请重试");
      return;
    }
    if (outcome.status === "failed") {
      setStatus(outcome.error || "浏览器登录未完成");
      return;
    }
    setAccountLoading(true, "正在同步历史会话...");
    const sync = await runHistorySync({ silent: true });
    await refreshAccountMenu();
    if (sync.status === "success") {
      const result = sync.result || {};
      const total = result.total_web_sessions || 0;
      const imported = result.imported_count || 0;
      setStatus(total ? `账号已重新绑定，已同步 ${total} 个会话（新增 ${imported} 个）` : "账号已重新绑定，暂无历史会话");
      return;
    }
    setStatus(sync.error || "账号已重新绑定，但历史会话同步未完成");
  } catch (error) {
    setStatus(error.message || "重新绑定失败");
  } finally {
    setAccountLoading(false);
  }
}

async function verifyDeepseekCredentials() {
  elements.deepseekVerify.disabled = true;
  elements.deepseekError.textContent = "";
  try {
    const response = await apiFetch("/api/deepseek/verify", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({}),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "凭证验证失败");
    const name = payload.profile?.name || payload.profile?.email || "未知账号";
    elements.deepseekStatus.textContent = `凭证有效，当前账号：${name}`;
  } catch (error) {
    elements.deepseekError.textContent = error.message || "凭证验证失败";
  } finally {
    elements.deepseekVerify.disabled = false;
  }
}

async function clearDeepseekCredentials() {
  elements.deepseekClear.disabled = true;
  elements.deepseekError.textContent = "";
  try {
    const response = await apiFetch("/api/deepseek/credentials", { method: "DELETE" });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "清除失败");
    renderDeepseekStatus({ configured: false });
  } catch (error) {
    elements.deepseekError.textContent = error.message || "清除凭证失败";
  } finally {
    elements.deepseekClear.disabled = false;
  }
}

async function syncDeepseekHistory() {
  elements.deepseekSync.disabled = true;
  elements.deepseekError.textContent = "";
  elements.deepseekSyncStatus.hidden = false;
  elements.deepseekSyncStatus.textContent = "正在读取 DeepSeek 网页端会话列表...";
  try {
    await runHistorySync();
  } catch (error) {
    elements.deepseekSyncStatus.textContent = "导入失败";
    elements.deepseekError.textContent = error.message || "导入历史会话失败";
  } finally {
    elements.deepseekSync.disabled = false;
  }
}

async function runHistorySync(options = {}) {
  const silent = Boolean(options.silent);
  const response = await apiFetch("/api/deepseek/sync", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
  const payload = await response.json();
  if (!response.ok) throw new Error(payload.error || "同步失败");
  return pollHistorySync(payload.job_id, { silent });
}

async function autoSyncDeepseekHistory() {
  if (state.autoSyncStarted) return;
  state.autoSyncStarted = true;
  try {
    const statusResponse = await apiFetch("/api/deepseek/credentials");
    if (statusResponse.ok) {
      const status = await statusResponse.json();
      if (!status.configured) {
        state.autoSyncStarted = false;
        return;
      }
    }
    setAccountLoading(true, "正在同步历史会话...");
    await runHistorySync({ silent: true });
  } catch (error) {
    state.autoSyncStarted = false;
  } finally {
    setAccountLoading(false);
  }
}

async function pollHistorySync(jobId, options = {}) {
  const silent = Boolean(options.silent);
  const deadline = Date.now() + 300 * 1000;
  while (Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 2000));
    let payload;
    try {
      const response = await apiFetch(`/api/deepseek/sync/${encodeURIComponent(jobId)}`);
      payload = await response.json();
      if (!response.ok) throw new Error(payload.error || "同步状态读取失败");
    } catch (error) {
      if (!silent) elements.deepseekError.textContent = error.message || "同步状态读取失败";
      return { status: "failed", error: error.message || "同步状态读取失败" };
    }
    if (payload.status === "success") {
      const result = payload.result || {};
      if (silent) {
        if ((result.imported_count || 0) > 0 || (result.merged_count || 0) > 0) await refreshSessions();
        return { status: "success", result };
      }
      const summary = `导入完成：共 ${result.total_web_sessions || 0} 个网页会话，新增 ${result.imported_count || 0} 个，合并 ${result.merged_count || 0} 个，跳过 ${result.skipped_count || 0} 个，失败 ${result.failed_count || 0} 个。`;
      elements.deepseekSyncStatus.textContent = summary;
      const failures = result.failed || [];
      elements.deepseekError.textContent = failures.length
        ? failures.map((item) => `${item.title}：${item.error}`).join("；")
        : "";
      await refreshSessions();
      return { status: "success", result };
    }
    if (payload.status === "failed") {
      if (!silent) {
        elements.deepseekSyncStatus.textContent = "导入失败";
        elements.deepseekError.textContent = payload.error || "导入历史会话失败";
      }
      return { status: "failed", error: payload.error || "导入历史会话失败" };
    }
    if (!silent) elements.deepseekSyncStatus.textContent = "正在导入网页端历史会话，请稍候...";
  }
  if (!silent) elements.deepseekSyncStatus.textContent = "导入超时，请稍后重试";
  return { status: "timeout", error: "导入超时，请稍后重试" };
}