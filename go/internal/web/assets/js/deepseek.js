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
    await rebindAccount();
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

function promptDeepseekRebind(message) {
  const text = message || "DeepSeek 授权已过期，请重新绑定账号后再试";
  setStatus(text);
  openConfirmModal("需要重新绑定 DeepSeek 账号", `${text}。现在打开浏览器重新登录吗？`, () => {
    rebindAccount();
  });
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
  if (action === "llm-config") {
    closeAccountMenu();
    await openLLMConfigModal();
    return;
  }
  if (action === "check-update") {
    await checkUpdateNow();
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
    createFreshSession();
    await refreshSessions();
    setBusy(false, "已切换账号，正在重新导入历史...");
    state.autoSyncStarted = false;
    await autoSyncDeepseekHistory();
    setBusy(false, "账号切换完成");
  } catch (error) {
    setBusy(false, error.message || "切换账号失败");
  }
}

async function openLLMConfigModal() {
  elements.llmConfigModal.hidden = false;
  elements.llmConfigError.textContent = "";
  elements.llmConfigStatus.textContent = "正在读取配置...";
  elements.llmConfigModelHint.textContent = "";
  try {
    const response = await apiFetch("/api/llm/config");
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "读取配置失败");
    renderLLMConfig(payload);
    if (payload.configured) {
      fetchLLMModels({ silent: true });
    }
  } catch (error) {
    elements.llmConfigStatus.textContent = error.message || "读取配置失败";
  }
}

function closeLLMConfigModal() {
  elements.llmConfigModal.hidden = true;
}

function renderLLMConfig(payload) {
  elements.llmConfigKey.value = payload.api_key || "";
  elements.llmConfigBase.value = payload.base_url || "";
  elements.llmConfigTimeout.value = payload.timeout_seconds || "";
  elements.llmConfigMaxTokens.value = payload.max_tokens || "";
  setModelOptions([], payload.model || "");
  elements.llmConfigTip.textContent = payload.configured
    ? "当前配置来自本地文件，保存后立即生效。"
    : "尚未配置 API Key，模型能力目前使用本地演示内容。";
  elements.llmConfigStatus.textContent = payload.configured
    ? `已配置模型：${payload.model || "(默认)"}`
    : "未配置 API Key";
}

function setModelOptions(models, selected) {
  const select = elements.llmConfigModel;
  const current = (selected || "").trim();
  select.innerHTML = "";
  if (models.length === 0) {
    const placeholder = document.createElement("option");
    placeholder.value = current;
    placeholder.textContent = current || "请先填写 Base URL，然后点击右侧「获取模型」";
    select.appendChild(placeholder);
    return;
  }
  for (const id of models) {
    const option = document.createElement("option");
    option.value = id;
    option.textContent = id;
    select.appendChild(option);
  }
  if (current && !models.includes(current)) {
    const option = document.createElement("option");
    option.value = current;
    option.textContent = `${current}（当前配置，服务端未返回）`;
    select.appendChild(option);
  }
  select.value = current || models[0];
}

async function fetchLLMModels(options = {}) {
  const silent = options.silent === true;
  const apiKey = elements.llmConfigKey.value.trim();
  const baseURL = elements.llmConfigBase.value.trim();
  if (!baseURL) {
    if (!silent) elements.llmConfigModelHint.textContent = "请先填写 Base URL";
    return;
  }
  elements.llmConfigFetchModels.disabled = true;
  if (!silent) elements.llmConfigModelHint.textContent = "正在获取模型列表...";
  try {
    const response = await apiFetch("/api/llm/models", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ api_key: apiKey, base_url: baseURL }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "获取模型列表失败");
    const models = payload.models || [];
    if (models.length === 0) {
      elements.llmConfigModelHint.textContent = payload.error || "该地址未返回任何模型";
      return;
    }
    setModelOptions(models, elements.llmConfigModel.value);
    elements.llmConfigModelHint.textContent = `共 ${models.length} 个可用模型，请选择`;
  } catch (error) {
    if (!silent) elements.llmConfigModelHint.textContent = error.message || "获取模型列表失败";
  } finally {
    elements.llmConfigFetchModels.disabled = false;
  }
}

async function saveLLMConfig() {
  const apiKey = elements.llmConfigKey.value.trim();
  const baseURL = elements.llmConfigBase.value.trim();
  const model = elements.llmConfigModel.value.trim();
  const timeoutSeconds = Number(elements.llmConfigTimeout.value) || 0;
  const maxTokens = Number(elements.llmConfigMaxTokens.value) || 0;
  if (!apiKey) {
    elements.llmConfigError.textContent = "API Key 不能为空";
    return;
  }
  elements.llmConfigSave.disabled = true;
  elements.llmConfigError.textContent = "";
  try {
    const response = await apiFetch("/api/llm/config", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        api_key: apiKey,
        base_url: baseURL,
        model,
        timeout_seconds: timeoutSeconds,
        max_tokens: maxTokens,
      }),
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "保存配置失败");
    renderLLMConfig(payload);
    toast("模型配置已保存，立即生效");
    closeLLMConfigModal();
  } catch (error) {
    elements.llmConfigError.textContent = error.message || "保存配置失败";
  } finally {
    elements.llmConfigSave.disabled = false;
  }
}

async function clearLLMConfig() {
  if (!confirm("确定要清除已保存的模型配置吗？")) return;
  elements.llmConfigClear.disabled = true;
  elements.llmConfigError.textContent = "";
  try {
    const response = await apiFetch("/api/llm/config", { method: "DELETE" });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "清除配置失败");
    elements.llmConfigKey.value = "";
    elements.llmConfigBase.value = "";
    elements.llmConfigTimeout.value = "";
    elements.llmConfigMaxTokens.value = "";
    setModelOptions([], "");
    elements.llmConfigModelHint.textContent = "";
    elements.llmConfigStatus.textContent = "未配置 API Key";
    elements.llmConfigTip.textContent = "尚未配置 API Key，右侧归纳与改稿目前使用本地演示内容。";
    toast("已清除模型配置");
  } catch (error) {
    elements.llmConfigError.textContent = error.message || "清除配置失败";
  } finally {
    elements.llmConfigClear.disabled = false;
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
    if (payload.status === "success") {
      return {
        status: "success",
        identity_verified: payload.identity_verified !== false,
        notice: payload.notice || "",
      };
    }
    if (payload.status === "failed") {
      return { status: "failed", error: payload.error || "浏览器登录失败" };
    }
    if (silent) onProgress();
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
    const identityNotice = outcome.identity_verified === false
      ? (outcome.notice || "账号身份暂未验证成功，可稍后重新绑定（不影响当前使用）")
      : "";
    if (sync.status === "success") {
      const result = sync.result || {};
      const total = result.total_web_sessions || 0;
      const imported = result.imported_count || 0;
      const base = total ? `账号已重新绑定，已同步 ${total} 个会话（新增 ${imported} 个）` : "账号已重新绑定，暂无历史会话";
      setStatus(identityNotice ? `${base}；${identityNotice}` : base);
      return;
    }
    setStatus([identityNotice, sync.error].filter(Boolean).join("；") || "账号已重新绑定，但历史会话同步未完成");
  } catch (error) {
    setStatus(error.message || "重新绑定失败");
  } finally {
    setAccountLoading(false);
  }
}

async function clearDeepseekCredentials() {
  try {
    const response = await apiFetch("/api/deepseek/credentials", { method: "DELETE" });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || "清除失败");
    renderAccountStatus({ configured: false });
  } catch (error) {
    setStatus(error.message || "清除凭证失败");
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
  if (!response.ok) throw makeApiError(payload, "同步失败");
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
      if (!response.ok) throw makeApiError(payload, "同步状态读取失败");
    } catch (error) {
      return { status: "failed", error: error.message || "同步状态读取失败", code: error.code || "" };
    }
    if (payload.status === "success") {
      const result = payload.result || {};
      if ((result.imported_count || 0) > 0 || (result.merged_count || 0) > 0) await refreshSessions();
      return { status: "success", result };
    }
    if (payload.status === "failed") {
      return {
        status: "failed",
        error: payload.error || "导入历史会话失败",
        code: payload.code || "",
      };
    }
    if (!silent) setStatus("正在导入网页端历史会话，请稍候...");
  }
  return { status: "timeout", error: "导入超时，请稍后重试" };
}