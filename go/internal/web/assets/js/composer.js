// composer.js 负责把插件投递的提示词写入输入框，并在输入框上方展示来源。
// 插件只能插入文本，读不到输入框内容；用户可编辑、可删除、可不发送。
const composerSources = [];

function composerApplyInsert(insert) {
  const text = String((insert && insert.text) || "");
  if (!text) return;
  const pluginId = String((insert && insert.plugin_id) || "");
  const mode = String((insert && insert.mode) || "append");
  const marker = String((insert && insert.marker) || "");
  const input = elements.messageInput;
  if (!input) return;

  const current = input.value;
  if (mode === "replace_if_empty" && current.trim() !== "") return;

  // 有 marker 时按插件约定的标记包裹，用户与插件都能据此定位这段注入内容。
  const block = marker ? `${marker}\n${text}\n${composerMarkerClose(marker)}` : text;
  if (mode === "prepend") {
    input.value = current ? `${block}\n${current}` : block;
  } else {
    input.value = current ? `${current}\n${block}` : block;
  }

  composerSources.push({ id: composerSources.length + 1, pluginId, block });
  composerRenderNotices();
}

// composerMarkerClose 由开启标记推出关闭标记：`<!--plugin:x-->` → `<!--/plugin:x-->`。
// 插件读取历史时会用同样规则剔除注入段，所以这里必须保持一致。
function composerMarkerClose(marker) {
  const matched = marker.match(/^<!--\s*plugin:(.*?)\s*-->$/);
  if (!matched) return "";
  return `<!--/plugin:${matched[1]}-->`;
}

function composerRenderNotices() {
  const root = elements.composerSources;
  if (!root) return;
  if (!composerSources.length) {
    root.hidden = true;
    root.textContent = "";
    return;
  }
  root.hidden = false;
  root.textContent = "";
  for (const item of composerSources) {
    const pill = document.createElement("span");
    pill.className = "composer-source";

    const label = document.createElement("span");
    label.className = "composer-source-label";
    label.textContent = `${item.pluginId || "插件"} 已插入提示词`;

    const remove = document.createElement("button");
    remove.className = "composer-source-remove";
    remove.type = "button";
    remove.textContent = "移除";
    remove.title = "移除这段插件提示词";
    remove.dataset.sourceId = String(item.id);

    pill.appendChild(label);
    pill.appendChild(remove);
    root.appendChild(pill);
  }
}

function composerRemoveSource(sourceId) {
  const index = composerSources.findIndex((item) => String(item.id) === String(sourceId));
  if (index < 0) return;
  const entry = composerSources[index];
  const input = elements.messageInput;
  if (input) {
    input.value = input.value.replace(entry.block, "").replace(/\n{3,}/g, "\n\n").trim();
  }
  composerSources.splice(index, 1);
  composerRenderNotices();
}

function composerHandleClick(event) {
  const button = event.target.closest(".composer-source-remove");
  if (!button) return;
  event.preventDefault();
  composerRemoveSource(button.dataset.sourceId);
}

// composerResetSources 在消息发出后清空来源记录：文本已随消息一起提交，
// 再保留来源行会让用户以为输入框里还有没发出去的内容。
function composerResetSources() {
  composerSources.length = 0;
  composerRenderNotices();
}

// composerPoll 取走宿主侧队列里的插件注入文本与会话刷新标记。
// 队列在面板关闭时同样生效，因此插件不需要保持面板打开。
async function composerPoll() {
  if (!state.user) return;
  try {
    const response = await apiFetch("/api/composer/pending");
    if (!response.ok) return;
    const payload = await response.json();
    for (const insert of payload.inserts || []) composerApplyInsert(insert);
    if (payload.sessions_dirty) refreshSessions().catch(() => {});
  } catch (error) {
    // 轮询失败不打断用户输入，下一轮继续
  }
}

function startComposerPolling() {
  composerPoll();
  clearInterval(startComposerPolling._timer);
  startComposerPolling._timer = setInterval(composerPoll, 3000);
}