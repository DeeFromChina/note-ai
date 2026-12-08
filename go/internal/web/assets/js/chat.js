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

function goWelcome() {
  state.currentArticleId = null;
  state.selSeg = null;
  state.editSeg = null;
  state.editing = false;
  state.workFilter = "all";
  createFreshSession();
  switchView("talk");
  elements.messageInput.value = "";
  elements.messageInput.focus();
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
