function switchView(view) {
  state.view = view;
  elements.workspace.hidden = view !== "talk";
  elements.worksView.hidden = view !== "works";
  elements.articleView.hidden = view !== "article";
  for (const item of elements.sideNav.querySelectorAll(".side-nav-item")) {
    const target = item.dataset.view;
    item.classList.toggle("active", target === view || (view === "article" && target === "works"));
  }
  renderSessions();
}

async function refreshArticles() {
  if (state.articlesLoading) return;
  state.articlesLoading = true;
  try {
    const response = await apiFetch("/api/articles");
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "读取稿件失败");
    state.articles = payload.articles || [];
    if (state.view === "talk") renderSessions();
    if (state.view === "works") renderWorks();
  } catch (error) {
    toast(error.message || "读取稿件失败");
  } finally {
    state.articlesLoading = false;
  }
}

function currentArticle() {
  return state.articles.find((article) => article.id === state.currentArticleId) || null;
}

function statusChip(article) {
  if (article.status === "published") return '<span class="chip chip-published">已发布</span>';
  if (article.status === "planned") return '<span class="chip chip-planned">已排期</span>';
  return '<span class="chip chip-promo">草稿</span>';
}

function articleMarkdown(article) {
  const parts = [`# ${article.title}`];
  for (const segment of article.segments || []) {
    if (segment.md && segment.md.trim()) parts.push(segment.md.trim());
  }
  return `${parts.join("\n\n")}\n`;
}

function segmentOrigin(segment) {
  if (segment.origin === "gap") return "gap";
  return `from-${segment.origin}`;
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

async function generateArticle() {
  const sessionId = state.currentSessionId;
  if (!sessionId) {
    toast("先选一个会话");
    return;
  }
  elements.generateArticleButton.disabled = true;
  try {
    const response = await apiFetch("/api/articles", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ session_id: sessionId, mode: "generate" }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "生成文章失败");
    const article = payload.article;
    state.articles.unshift(article);
    openArticle(article.id);
    toast("已生成文章：正文在上，归纳目录在右栏");
  } catch (error) {
    toast(error.message || "生成文章失败");
  } finally {
    elements.generateArticleButton.disabled = false;
  }
}

async function splitArticle() {
  const article = currentArticle();
  const sessionId = (article && article.source_session_id) || state.currentSessionId;
  if (!sessionId) {
    toast("先选一个会话");
    return;
  }
  try {
    const response = await apiFetch("/api/articles", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        session_id: sessionId,
        mode: "split",
        title: article ? article.title : "",
      }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "拆分失败");
    state.articles.unshift(payload.article);
    openArticle(payload.article.id);
    toast("已从同一会话拆出另一篇稿件，两篇各自独立");
  } catch (error) {
    toast(error.message || "拆分失败");
  }
}

function openArticle(articleId) {
  const article = state.articles.find((item) => item.id === articleId);
  if (!article) return;
  state.currentArticleId = articleId;
  state.editing = false;
  state.selSeg = null;
  state.editSeg = null;
  elements.scopeAll.checked = false;
  switchView("article");
  elements.articleTitle.textContent = article.title;
  elements.articleSourceChip.textContent = `${article.source_label} · ${article.segments.length} 段`;
  elements.subChat.hidden = true;
  elements.articleEdit.textContent = "编辑";
  elements.articleToPlan.textContent = article.plan ? "已在计划中" : "加入计划";
  renderArticleBody();
  renderSubChat();
  renderScopeHint();
  renderArticleRail();
}

function renderArticleBody() {
  const article = currentArticle();
  if (!article) {
    elements.articleBody.innerHTML = "";
    return;
  }
  const rows = article.segments.map((segment, index) => {
    const empty = !segment.md;
    const editing = state.editSeg === index;
    const selected = state.selSeg === index;
    return `<div class="md-seg ${segmentOrigin(segment)} ${selected ? "sel" : ""}" data-seg="${index}">
      <div class="md-seg-head">
        <span class="md-seg-n">${index + 1}</span>
        <span class="grow"></span>
        ${selected ? '<span class="md-sel-hint">已选中 · 右侧看批注</span>' : ""}
      </div>
      ${editing
        ? `<textarea class="md-editor" data-editor="${index}" placeholder="用 Markdown 写这一段，支持 **加粗**、- 列表、> 引用">${escapeHtml(segment.md || "")}</textarea>
           <div class="md-editor-foot">
             <button class="btn-sm btn-primary" data-save-seg="${index}" type="button">保存这一段</button>
             <button class="btn-sm btn-ghost" data-cancel-seg="${index}" type="button">取消</button>
             <span class="hint">只改这篇稿子，不动原会话</span>
           </div>`
        : empty
          ? `<div class="md-empty">这一段还是空的。${state.editing ? "在下方对话里让 AI 补写，或点「自己写这一段」。" : "点这里看批注，进入编辑后可让 AI 补写。"}</div>
             <div class="md-editor-foot">
               <button class="btn-sm" data-start-seg="${index}" type="button">自己写这一段</button>
             </div>`
          : `<div class="md-content">${renderMarkdown(segment.md)}</div>`}
    </div>`;
  }).join("");

  elements.articleBody.innerHTML = `
    <div class="md-head">
      <h1>${escapeHtml(article.title)}</h1>
      <span class="chip chip-soft">预览</span>
    </div>
    <div class="md-body">${rows}</div>
  `;

  for (const button of elements.articleBody.querySelectorAll("[data-start-seg]")) {
    button.addEventListener("click", () => {
      state.editSeg = Number(button.dataset.startSeg);
      renderArticleBody();
    });
  }
  for (const node of elements.articleBody.querySelectorAll("[data-seg]")) {
    node.addEventListener("click", (event) => {
      if (event.target.closest("[data-editor],[data-save-seg],[data-cancel-seg],[data-start-seg]")) return;
      const index = Number(node.dataset.seg);
      state.selSeg = state.selSeg === index ? null : index;
      if (state.selSeg !== null) elements.scopeAll.checked = false;
      renderArticleBody();
      renderArticleRail();
      renderScopeHint();
    });
  }
  for (const button of elements.articleBody.querySelectorAll("[data-save-seg]")) {
    button.addEventListener("click", () => {
      const index = Number(button.dataset.saveSeg);
      const editor = elements.articleBody.querySelector(`[data-editor="${index}"]`);
      saveSegment(index, editor ? editor.value : "");
    });
  }
  for (const button of elements.articleBody.querySelectorAll("[data-cancel-seg]")) {
    button.addEventListener("click", () => {
      state.editSeg = null;
      renderArticleBody();
    });
  }
}

async function saveSegment(index, md) {
  const article = currentArticle();
  if (!article) return;
  try {
    const response = await apiFetch(`/api/article/${encodeURIComponent(article.id)}/segment`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ index, md }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "保存失败");
    replaceArticle(payload.article);
    state.editSeg = null;
    state.selSeg = index;
    renderArticleBody();
    renderArticleRail();
    renderScopeHint();
    toast("这一段已保存，只改了这篇稿子");
  } catch (error) {
    toast(error.message || "保存失败");
  }
}

function replaceArticle(article) {
  const index = state.articles.findIndex((item) => item.id === article.id);
  if (index >= 0) state.articles[index] = article;
  else state.articles.unshift(article);
  if (state.view === "talk") renderSessions();
}

function renderSubChat() {
  const article = currentArticle();
  if (!article) return;
  const messages = (article.sub_chat || [])
    .map((message) => `<div class="sub-msg ${message.role}">${message.role === "ai" ? "<strong>AI</strong> · " : ""}${escapeHtml(message.text)}</div>`)
    .join("");
  elements.subScroll.innerHTML = `
    <div class="iso-note">
      <span>🔒</span>
      <span>这是「${escapeHtml(article.title)}」的改稿对话，只改这一篇。原会话的消息和归纳不会被动到。</span>
    </div>
    ${messages}
  `;
  elements.subScroll.scrollTop = elements.subScroll.scrollHeight;
}

function renderScopeHint() {
  const article = currentArticle();
  if (!article) return;
  const scopeAll = elements.scopeAll.checked;
  elements.scopeToggle.classList.toggle("on", scopeAll);
  if (scopeAll) {
    elements.scopeHint.textContent = `当前作用范围：全文 ${article.segments.length} 段。AI 会按你的要求整篇调整。`;
    elements.scopeHint.style.color = "var(--accent)";
    return;
  }
  if (state.selSeg === null) {
    elements.scopeHint.textContent = "当前作用范围：未选中段落。勾上「改全文」，或先在正文里点一个段落。";
    elements.scopeHint.style.color = "var(--muted)";
    return;
  }
  elements.scopeHint.textContent = `当前作用范围：第 ${state.selSeg + 1} 段。只会改这一段。`;
  elements.scopeHint.style.color = "var(--accent)";
}

function toggleArticleEditing() {
  state.editing = !state.editing;
  state.editSeg = null;
  elements.subChat.hidden = !state.editing;
  elements.articleEdit.textContent = state.editing ? "退出编辑" : "编辑";
  renderArticleBody();
  renderArticleRail();
  renderScopeHint();
  if (state.editing) {
    elements.subInput.focus();
    toast("进入编辑：点段落看批注，在下方对话里改");
  } else {
    toast("已退出编辑");
  }
}

async function sendSubChat() {
  const article = currentArticle();
  if (!article) return;
  const instruction = elements.subInput.value.trim();
  if (!instruction) return;
  if (!state.editing) {
    state.editing = true;
    elements.subChat.hidden = false;
    elements.articleEdit.textContent = "退出编辑";
  }
  const scopeAll = elements.scopeAll.checked;
  if (!scopeAll && state.selSeg === null) {
    toast("先在正文里点一个段落，或勾上「改全文」");
    return;
  }
  const scope = scopeAll ? "all" : "segment";
  const index = scopeAll ? -1 : state.selSeg;
  elements.subSend.disabled = true;
  try {
    const response = await apiFetch(`/api/article/${encodeURIComponent(article.id)}/revise`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ scope, index, instruction }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "改稿失败");
    replaceArticle(payload.article);
    elements.subInput.value = "";
    state.editSeg = null;
    renderArticleBody();
    renderSubChat();
    renderArticleRail();
    renderScopeHint();
    toast(scopeAll ? "已按全文修改，只动了这篇稿子" : `只改了第 ${index + 1} 段`);
  } catch (error) {
    toast(error.message || "改稿失败");
  } finally {
    elements.subSend.disabled = false;
  }
}

async function copyArticleMarkdown() {
  const article = currentArticle();
  if (!article) return;
  const content = articleMarkdown(article);
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(content);
    } else {
      const area = document.createElement("textarea");
      area.value = content;
      area.style.position = "fixed";
      area.style.opacity = "0";
      document.body.appendChild(area);
      area.select();
      document.execCommand("copy");
      area.remove();
    }
    toast("已复制 Markdown，可直接粘到编辑器");
  } catch (error) {
    toast("复制失败，请手动选择正文");
  }
}

async function addArticleToPlan() {
  const article = currentArticle();
  if (!article) return;
  if (article.plan) {
    switchView("works");
    renderWorks();
    return;
  }
  try {
    const response = await apiFetch(`/api/article/${encodeURIComponent(article.id)}/plan`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ channel: "", at: "", status: "scheduled", article_status: "planned" }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "加入计划失败");
    replaceArticle(payload.article);
    elements.articleToPlan.textContent = "已在计划中";
    switchView("works");
    renderWorks();
    toast("已加入计划：在这里选渠道和时间");
  } catch (error) {
    toast(error.message || "加入计划失败");
  }
}

async function regenerateArticle() {
  const article = currentArticle();
  if (!article) return;
  try {
    const response = await apiFetch(`/api/article/${encodeURIComponent(article.id)}/regenerate`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({}),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "重新生成失败");
    replaceArticle(payload.article);
    state.editSeg = null;
    renderArticleBody();
    renderArticleRail();
    renderScopeHint();
    toast("已按最新归纳重新生成正文");
  } catch (error) {
    toast(error.message || "重新生成失败");
  }
}

function renderArticleRail() {
  const article = currentArticle();
  if (!article) return;
  const selected = state.selSeg;
  const userCount = article.segments.filter((segment) => segment.origin === "user").length;
  const aiCount = article.segments.filter((segment) => segment.origin === "ai").length;
  const gaps = article.segments.filter((segment) => segment.origin === "gap").length;
  const siblings = state.articles.filter(
    (item) => item.source_session_id === article.source_session_id && item.id !== article.id,
  );

  if (selected !== null) {
    const segment = article.segments[selected];
    const tagText =
      segment.origin === "user" ? "来自你采纳的改写" : segment.origin === "ai" ? "AI 补全 · 请重点审" : "待补";
    elements.articleRailTitle.textContent = `第 ${selected + 1} 段批注`;
    elements.articleRail.innerHTML = `
      <div class="anno">
        <div class="anno-seg">${segment.md ? `<div class="md-content">${renderMarkdown(segment.md)}</div>` : "<em>这一段目前是空的</em>"}</div>
        <div class="anno-block anno-intent">
          <span class="anno-k">立意 · 这一段想干什么</span>
          <span class="anno-v">${escapeHtml(segment.intent || "（暂无立意说明）")}</span>
        </div>
        <div class="anno-block anno-comment">
          <span class="anno-k">点评 · 写得怎么样</span>
          <span class="anno-v">${escapeHtml(segment.comment || "（暂无点评）")}</span>
        </div>
        <div class="anno-block anno-advice">
          <span class="anno-k">补充建议 · 下一步怎么改</span>
          <span class="anno-v">${escapeHtml(segment.advice || "（暂无建议）")}</span>
        </div>
        <div class="anno-actions">
          <button class="btn-sm btn-primary" data-anno-edit="${selected}" type="button">改这一段</button>
          <button class="btn-sm" data-anno-ask="${selected}" type="button">让 AI 改这段</button>
          <button class="btn-sm btn-ghost" data-anno-clear="1" type="button">取消选中</button>
        </div>
        <div class="rail-label"><span>这段的标签</span><span class="grow"></span><span>${tagText}</span></div>
      </div>
    `;
    for (const button of elements.articleRail.querySelectorAll("[data-anno-edit]")) {
      button.addEventListener("click", () => {
        state.editSeg = Number(button.dataset.annoEdit);
        renderArticleBody();
      });
    }
    for (const button of elements.articleRail.querySelectorAll("[data-anno-ask]")) {
      button.addEventListener("click", () => {
        state.selSeg = Number(button.dataset.annoAsk);
        state.editing = true;
        elements.subChat.hidden = false;
        elements.articleEdit.textContent = "退出编辑";
        elements.scopeAll.checked = false;
        renderArticleBody();
        renderArticleRail();
        renderScopeHint();
        elements.subInput.focus();
        toast(`已锁定第 ${state.selSeg + 1} 段，在下方说想怎么改`);
      });
    }
    for (const button of elements.articleRail.querySelectorAll("[data-anno-clear]")) {
      button.addEventListener("click", () => {
        state.selSeg = null;
        renderArticleBody();
        renderArticleRail();
        renderScopeHint();
      });
    }
    return;
  }

  elements.articleRailTitle.textContent = "段落批注";
  elements.articleRail.innerHTML = `
    <div class="rail-group">
      <div class="rail-label"><span>怎么用批注</span></div>
      <div class="rail-note">在左边正文里点任意一段，右侧会给出这一段的立意、点评和补充建议。再点一次取消选中。</div>
    </div>
    <div class="rail-group">
      <div class="rail-label"><span>全文概览</span><span class="grow"></span><span>${article.segments.length} 段</span></div>
      <div class="node"><p class="node-sum" style="margin:0">${userCount} 段你定的，${aiCount} 段 AI 补的。蓝色那几段发布前重点读一遍。</p></div>
    </div>
    <div class="rail-group">
      <div class="rail-label"><span>逐段跳转</span><span class="grow"></span><span>${gaps ? `${gaps} 处待补` : "无缺口"}</span></div>
      ${article.segments
        .map((segment, index) => {
          const preview = segment.md ? escapeHtml(segment.md.replace(/[*`#>\-]/g, "").slice(0, 26)) : "（这一段还是空的）";
          return `<div class="toc-item ${segment.origin === "gap" ? "out" : ""}" data-rail-jump="${index}">
            <span class="n">${index + 1}</span>
            <span class="t">${preview}${segment.md && segment.md.length > 26 ? "…" : ""}</span>
          </div>`;
        })
        .join("")}
    </div>
    <div class="rail-group">
      <div class="rail-label"><span>稿件操作</span></div>
      <div class="suggest-row"><span class="idx">md</span><div class="body"><strong>复制 Markdown</strong><p>正文按 Markdown 组织，复制出来可直接粘到编辑器。</p></div><button class="btn-sm" data-rail-copy="1" type="button">复制</button></div>
      <div class="suggest-row"><span class="idx">＋</span><div class="body"><strong>拆成新一篇</strong><p>同一个会话可以有多篇稿件，各自独立归档与改稿。</p></div><button class="btn-sm" data-rail-split="1" type="button">拆分</button></div>
      <div class="suggest-row"><span class="idx">↻</span><div class="body"><strong>重新生成</strong><p>按最新归纳重写正文，已手改的段落会被覆盖。</p></div><button class="btn-sm" data-rail-regen="1" type="button">重生成</button></div>
    </div>
    ${siblings.length
      ? `<div class="rail-group">
      <div class="rail-label"><span>同一会话的其他稿件</span><span class="grow"></span><span>${siblings.length} 篇</span></div>
      ${siblings
        .map((item) => `<div class="suggest-row"><span class="idx">·</span><div class="body"><strong>${escapeHtml(item.title)}</strong><p>${item.status === "published" ? "已发布" : item.status === "planned" ? "已排期" : "草稿"}</p></div><button class="btn-sm" data-open-doc="${item.id}" type="button">打开</button></div>`)
        .join("")}
    </div>`
      : ""}
    <div class="rail-group">
      <div class="rail-label"><span>来源会话</span></div>
      <div class="node"><p class="node-sum" style="margin:0">${escapeHtml(article.source_label)} · 稿件已独立归档，会话删除不影响它。</p></div>
      ${article.source_session_id ? `<div style="margin-top:6px"><button class="btn-sm" data-back-session="${article.source_session_id}" type="button">回到原会话</button></div>` : ""}
    </div>
  `;

  for (const node of elements.articleRail.querySelectorAll("[data-rail-jump]")) {
    node.addEventListener("click", () => {
      state.selSeg = Number(node.dataset.railJump);
      renderArticleBody();
      renderArticleRail();
      renderScopeHint();
      const target = elements.articleBody.querySelector(`[data-seg="${state.selSeg}"]`);
      if (target) target.scrollIntoView({ block: "center", behavior: "smooth" });
    });
  }
  for (const button of elements.articleRail.querySelectorAll("[data-rail-copy]")) {
    button.addEventListener("click", copyArticleMarkdown);
  }
  for (const button of elements.articleRail.querySelectorAll("[data-rail-split]")) {
    button.addEventListener("click", splitArticle);
  }
  for (const button of elements.articleRail.querySelectorAll("[data-rail-regen]")) {
    button.addEventListener("click", regenerateArticle);
  }
  for (const button of elements.articleRail.querySelectorAll("[data-open-doc]")) {
    button.addEventListener("click", () => openArticle(button.dataset.openDoc));
  }
  for (const button of elements.articleRail.querySelectorAll("[data-back-session]")) {
    button.addEventListener("click", () => {
      switchView("talk");
      loadSession(button.dataset.backSession);
    });
  }
}

function renderWorks() {
  const planned = state.articles.filter((article) => article.plan && article.plan.status !== "published");
  const published = state.articles.filter((article) => article.plan && article.plan.status === "published");
  const drafts = state.articles.filter((article) => !article.plan);

  elements.workSummary.innerHTML = `
    <div class="metric"><div class="k">待发布</div><div class="v">${planned.length}</div></div>
    <div class="metric"><div class="k">已发布</div><div class="v">${published.length}</div></div>
    <div class="metric"><div class="k">草稿未排期</div><div class="v">${drafts.length}</div></div>
    <div class="metric"><div class="k">渠道</div><div class="v" style="font-size:15px">小红书 · 知乎</div></div>
  `;

  const filter = state.workFilter;
  const list = state.articles.filter((article) => {
    if (filter === "all") return true;
    if (filter === "draft") return !article.plan;
    if (filter === "planned") return article.plan && article.plan.status !== "published";
    if (filter === "published") return article.plan && article.plan.status === "published";
    return true;
  });

  elements.workList.innerHTML = list.length
    ? list
        .map((article) => {
          const channel = article.plan ? article.plan.channel : "";
          const at = article.plan && article.plan.at ? article.plan.at : "";
          const locked = article.plan && article.plan.status === "published";
          const markCls =
            article.status === "published" ? "bm-published" : article.status === "planned" ? "bm-planned" : "bm-draft";
          return `<div class="work-card">
            <div class="work-main">
              <span class="work-mark ${markCls}"></span>
              <div class="work-body">
                <div class="work-title">${escapeHtml(article.title)}</div>
                <div class="work-sub">
                  ${statusChip(article)}
                  ${channel ? `<span class="chip chip-soft">${escapeHtml(channel)}</span>` : '<span class="chip chip-soft">未选渠道</span>'}
                  ${at ? `<span>${escapeHtml(at.replace("T", " "))}</span>` : ""}
                  <span>${escapeHtml(article.source_label)}</span>
                </div>
              </div>
              <div class="work-actions">
                <button class="btn-sm" data-open-article="${article.id}" type="button">看稿件</button>
              </div>
            </div>
            ${
              locked
                ? `<div class="work-empty">已发布于 ${escapeHtml(channel)}${at ? ` · ${escapeHtml(at.replace("T", " "))}` : ""}，排期已锁定。</div>`
                : `<div class="work-plan">
                <div class="work-plan-grid">
                  <div class="field">
                    <label>渠道</label>
                    <select data-ch="${article.id}">
                      <option value="">未选择</option>
                      <option value="小红书" ${channel === "小红书" ? "selected" : ""}>小红书</option>
                      <option value="知乎" ${channel === "知乎" ? "selected" : ""}>知乎</option>
                    </select>
                  </div>
                  <div class="field">
                    <label>发布时间</label>
                    <input type="datetime-local" data-at="${article.id}" value="${at}" />
                  </div>
                </div>
                <div class="work-plan-foot">
                  <button class="btn-sm btn-primary" data-publish="${article.id}" type="button">发布</button>
                  <span class="chip chip-soft">${escapeHtml(channel || "未选渠道")}</span>
                  <span class="grow"></span>
                  <span style="font-size:11px;color:var(--muted)">稿件归档与排期同页</span>
                </div>
                <div class="work-note">定时发布依赖本机浏览器登录态，电脑必须开着且 note-ai 在运行。关掉电脑不会发出去。</div>
              </div>`
            }
          </div>`;
        })
        .join("")
    : '<div class="rail-note">这个筛选下还没有稿件。回到会话点「生成文章」试试。</div>';

  for (const select of elements.workList.querySelectorAll("[data-ch]")) {
    select.addEventListener("change", () => {
      const article = state.articles.find((item) => item.id === select.dataset.ch);
      if (!article) return;
      updatePlan(article, { channel: select.value, at: article.plan ? article.plan.at : "" });
    });
  }
  for (const input of elements.workList.querySelectorAll("[data-at]")) {
    input.addEventListener("change", () => {
      const article = state.articles.find((item) => item.id === input.dataset.at);
      if (!article) return;
      updatePlan(article, { channel: article.plan ? article.plan.channel : "", at: input.value });
    });
  }
  for (const button of elements.workList.querySelectorAll("[data-open-article]")) {
    button.addEventListener("click", () => openArticle(button.dataset.openArticle));
  }
  for (const button of elements.workList.querySelectorAll("[data-publish]")) {
    button.addEventListener("click", () => {
      const article = state.articles.find((item) => item.id === button.dataset.publish);
      if (!article) return;
      if (!article.plan || !article.plan.channel) {
        toast("先选渠道再发布");
        return;
      }
      openConfirmModal(
        `确认发布到${article.plan.channel}？`,
        "发布后不可撤销。当前稿件将被直接发送到你的账号，请确认标题与正文无误。",
        () => publishArticle(article),
      );
    });
  }
}

async function updatePlan(article, { channel, at }) {
  try {
    const response = await apiFetch(`/api/article/${encodeURIComponent(article.id)}/plan`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        channel,
        at,
        status: article.plan ? article.plan.status : "scheduled",
        article_status: article.status === "published" ? "" : "planned",
      }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "保存排期失败");
    replaceArticle(payload.article);
    renderWorks();
    toast(channel ? `已设置渠道：${channel}` : "已更新发布时间");
  } catch (error) {
    toast(error.message || "保存排期失败");
  }
}

async function publishArticle(article) {
  try {
    const response = await apiFetch(`/api/article/${encodeURIComponent(article.id)}/publish`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({}),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "发布失败");
    replaceArticle(payload.article);
    renderWorks();
    toast(`已发布到${article.plan ? article.plan.channel : "目标渠道"}`);
  } catch (error) {
    toast(error.message || "发布失败");
  }
}
