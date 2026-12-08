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

const SESSION_GROUPS = ["置顶", "今天", "昨天", "最近 7 天", "最近 30 天", "更早", "时间未知"];

function classifySession(session) {
  if (session.pinned) return "置顶";
  const date = new Date(session.updated_at);
  if (Number.isNaN(date.getTime())) return "时间未知";
  const now = new Date();
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const startOfYesterday = new Date(startOfToday);
  startOfYesterday.setDate(startOfYesterday.getDate() - 1);
  const startOfWeek = new Date(startOfToday);
  startOfWeek.setDate(startOfWeek.getDate() - 7);
  const startOfMonth = new Date(startOfToday);
  startOfMonth.setDate(startOfMonth.getDate() - 30);
  if (date >= startOfToday) return "今天";
  if (date >= startOfYesterday) return "昨天";
  if (date >= startOfWeek) return "最近 7 天";
  if (date >= startOfMonth) return "最近 30 天";
  return "更早";
}

function articlesOfSession(sessionId) {
  return state.articles.filter((article) => article.source_session_id === sessionId);
}

function bookmarkOf(session) {
  const mine = articlesOfSession(session.session_id);
  if (!mine.length) return null;
  const top = mine.some((item) => item.status === "published")
    ? "published"
    : mine.some((item) => item.status === "planned")
      ? "planned"
      : "draft";
  const label = top === "published" ? "已发布" : top === "planned" ? "已排期" : "草稿";
  return { cls: `bm-${top}`, title: `${label} · ${mine.length} 篇稿件` };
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
      const mark = bookmarkOf(session);
      if (mark) {
        const bar = document.createElement("span");
        bar.className = `bookmark-bar ${mark.cls}`;
        bar.title = mark.title;
        node.querySelector(".session-item-main").insertBefore(bar, node.querySelector(".session-item-title"));
      }
      if (session.session_id === state.currentSessionId && state.view === "talk") node.classList.add("active");
      node.querySelector(".session-item-main").addEventListener("click", () => {
        switchView("talk");
        loadSession(session.session_id);
      });
      node.querySelector(".session-item-more").addEventListener("click", (event) => {
        event.stopPropagation();
        openSessionMenu(event.currentTarget, session);
      });
      elements.sessionList.appendChild(node);
    }
  }
  elements.navTalkCount.textContent = String(state.sessions.length);
  elements.navWorkCount.textContent = String(state.articles.length);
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
