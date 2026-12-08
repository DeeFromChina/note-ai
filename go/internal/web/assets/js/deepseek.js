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
    : "尚未配置 API Key，右侧归纳与改稿目前使用本地演示内容。";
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
