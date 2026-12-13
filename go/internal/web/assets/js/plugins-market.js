// 权限元信息集中在这里：文案、风险等级与说明。
// 前端只认识这份清单里的权限，宿主网关也只放行这些权限对应的端点。
const pluginPermissionMeta = {
  "sessions.read": {
    label: "读取会话与归纳文档",
    risk: "medium",
    hint: "可读取你的会话标题与消息内容，用于生成稿件。",
  },
  "llm.complete": {
    label: "代调用模型（消耗你的 API Key）",
    risk: "high",
    hint: "插件把提示词交给宿主代调模型，凭证不出宿主，但会产生调用费用。",
  },
  "llm.models": {
    label: "读取可用模型列表",
    risk: "low",
    hint: "只返回模型名称，不包含接口地址与密钥。",
  },
  "host.info": {
    label: "读取宿主版本与语言",
    risk: "low",
    hint: "仅宿主版本、界面语言与当前插件授权状态。",
  },
};

const pluginRiskLabel = {
  low: "低风险",
  medium: "中风险",
  high: "高风险",
};

function pluginPermissionMetaOf(permission) {
  return pluginPermissionMeta[permission] || { label: permission, risk: "medium", hint: "" };
}

function pluginPermissionLabel(permission) {
  return pluginPermissionMetaOf(permission).label;
}

function pluginLicenseLabel(plugin) {
  if (plugin.activation && plugin.activation.type === "none") return "无需授权";
  if (plugin.pricing && plugin.pricing.model === "free") return "免费授权";
  if (plugin.licensed) {
    const trial = plugin.trial_ends_at && plugin.expires_at === plugin.trial_ends_at;
    if (trial) return `试用中 · 至 ${plugin.expires_at.slice(0, 10)}`;
    return plugin.expires_at ? `已授权 · 至 ${plugin.expires_at.slice(0, 10)}` : "已授权";
  }
  return "未授权";
}

function findPlugin(pluginId) {
  return pluginRuntime.installed.find((item) => item.id === pluginId) || null;
}

async function pluginRequest(pluginId, path, init) {
  const response = await apiFetch(`/api/plugins/${encodeURIComponent(pluginId)}${path}`, init);
  const payload = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(payload.error || "操作失败");
  return payload;
}

function applyPluginUpdate(plugin) {
  if (!plugin) return;
  const index = pluginRuntime.installed.findIndex((item) => item.id === plugin.id);
  if (index >= 0) pluginRuntime.installed[index] = plugin;
  prunePluginRegistrations();
  renderPluginNav();
  renderPanelFrame();
}

async function togglePlugin(pluginId) {
  const plugin = findPlugin(pluginId);
  if (!plugin) return;
  try {
    const payload = await pluginRequest(pluginId, plugin.enabled ? "/disable" : "/enable", {
      method: "POST",
    });
    applyPluginUpdate(payload.plugin);
    toast(plugin.enabled ? "已停用插件" : "已启用插件");
    await refreshPlugins();
  } catch (error) {
    toast(error.message);
  }
}

async function runPlugin(pluginId) {
  const plugin = findPlugin(pluginId);
  if (!plugin) return;
  try {
    const payload = await pluginRequest(pluginId, plugin.running ? "/stop" : "/start", {
      method: "POST",
    });
    applyPluginUpdate(payload.plugin);
    toast(plugin.running ? "已停止插件进程" : "已启动插件进程");
  } catch (error) {
    toast(error.message);
  }
}

function uninstallPlugin(pluginId) {
  const plugin = findPlugin(pluginId);
  if (!plugin) return;
  openConfirmModal(
    "卸载插件",
    `确定卸载「${plugin.name}」？插件数据会保留在本地备份目录，重新安装后可恢复。`,
    async () => {
      try {
        const response = await apiFetch(`/api/plugins/${encodeURIComponent(pluginId)}`, {
          method: "DELETE",
        });
        const payload = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(payload.error || "卸载失败");
        toast("已卸载插件");
        await refreshPlugins();
      } catch (error) {
        toast(error.message);
      }
    }
  );
}

function pluginSettingsForm(plugin) {
  const settings = plugin.settings || [];
  if (!settings.length) return '<p class="modal-hint">该插件没有可配置项。</p>';
  const values = plugin.values || {};
  const fields = settings.map((setting) => {
    const value = values[setting.key] !== undefined ? values[setting.key] : setting.default;
    const label = escapeHtml(setting.title || setting.key);
    if (setting.type === "boolean") {
      const checked = value ? "checked" : "";
      return `
        <label class="plugin-field plugin-field-check">
          <input type="checkbox" data-setting-key="${escapeHtml(setting.key)}" ${checked} />
          <span>${label}</span>
        </label>
      `;
    }
    if (setting.type === "number") {
      const min = setting.min !== undefined ? `min="${setting.min}"` : "";
      const max = setting.max !== undefined ? `max="${setting.max}"` : "";
      return `
        <label class="plugin-field">
          <span>${label}</span>
          <input class="auth-input" type="number" ${min} ${max} data-setting-key="${escapeHtml(setting.key)}" value="${escapeHtml(String(value ?? ""))}" />
        </label>
      `;
    }
    return `
      <label class="plugin-field">
        <span>${label}</span>
        <input class="auth-input" type="text" data-setting-key="${escapeHtml(setting.key)}" value="${escapeHtml(String(value ?? ""))}" />
      </label>
    `;
  });
  return `<div class="plugin-settings">${fields.join("")}</div>`;
}

function pluginPermissionsForm(plugin, options = {}) {
  const permissions = plugin.permissions || [];
  if (!permissions.length) return '<p class="modal-hint">该插件不申请任何宿主能力。</p>';
  const granted = new Set(plugin.granted_permissions || []);
  const checkedByDefault = Boolean(options.checkedByDefault);
  const items = permissions.map((permission) => {
    const meta = pluginPermissionMetaOf(permission);
    const checked = checkedByDefault || granted.has(permission);
    const hint = meta.hint ? `<span class="plugin-permission-hint">${escapeHtml(meta.hint)}</span>` : "";
    return `
      <label class="plugin-field plugin-field-check">
        <input type="checkbox" data-permission="${escapeHtml(permission)}" ${checked ? "checked" : ""} />
        <span>
          ${escapeHtml(meta.label)}
          <em class="plugin-risk plugin-risk-${escapeHtml(meta.risk)}">${escapeHtml(pluginRiskLabel[meta.risk] || meta.risk)}</em>
          <em>${escapeHtml(permission)}</em>
          ${hint}
        </span>
      </label>
    `;
  });
  return `<div class="plugin-permissions">${items.join("")}</div>`;
}

function pluginLicenseForm(plugin) {
  const activation = plugin.activation || {};
  if (activation.type === "none") {
    return '<p class="modal-hint">该插件无需授权，安装后即可使用。</p>';
  }
  const status = pluginLicenseLabel(plugin);
  const sku = escapeHtml((plugin.pricing && plugin.pricing.sku) || "");
  const skuLine = sku ? `<p class="modal-hint">对应商品：${sku}</p>` : "";
  return `
    <p class="modal-hint">当前状态：${escapeHtml(status)}</p>
    ${skuLine}
    <label class="plugin-field">
      <span>授权码</span>
      <input class="auth-input" id="plugin-license-sku" type="text" placeholder="粘贴购买后获得的授权码" />
    </label>
    <label class="plugin-field">
      <span>有效期（可留空表示长期有效）</span>
      <input class="auth-input" id="plugin-license-expires" type="date" value="${escapeHtml((plugin.expires_at || "").slice(0, 10))}" />
    </label>
    <div class="modal-actions">
      <button class="modal-secondary" id="plugin-license-clear" type="button">清除授权</button>
      <button class="modal-primary" id="plugin-license-save" type="button">保存授权</button>
    </div>
  `;
}

function openPluginModal(pluginId) {
  const plugin = findPlugin(pluginId);
  if (!plugin || !elements.pluginModal) return;
  elements.pluginModalTitle.textContent = plugin.name;
  elements.pluginModalBody.innerHTML = `
    <p class="plugin-modal-summary">${escapeHtml(plugin.summary || "暂无简介")}</p>
    <section class="plugin-modal-section">
      <h4>授权</h4>
      ${pluginLicenseForm(plugin)}
    </section>
    <section class="plugin-modal-section">
      <h4>权限</h4>
      ${pluginPermissionsForm(plugin)}
      <div class="modal-actions">
        <button class="modal-primary" id="plugin-permissions-save" type="button">保存权限</button>
      </div>
    </section>
    <section class="plugin-modal-section">
      <h4>能力使用记录</h4>
      <div id="plugin-audit-body" class="plugin-audit"><p class="modal-hint">正在读取…</p></div>
    </section>
    <section class="plugin-modal-section">
      <h4>设置</h4>
      ${pluginSettingsForm(plugin)}
      <div class="modal-actions">
        <button class="modal-primary" id="plugin-settings-save" type="button">保存设置</button>
      </div>
    </section>
  `;
  elements.pluginModal.hidden = false;
  bindPluginModalActions(pluginId);
  loadPluginAudit(pluginId);
}

// loadPluginAudit 读取该插件的授权变更与调用记录。
// 审计是旁路信息，读取失败只提示，不影响授权与设置操作。
async function loadPluginAudit(pluginId) {
  const container = document.getElementById("plugin-audit-body");
  if (!container) return;
  try {
    const payload = await pluginRequest(pluginId, "/audit");
    container.innerHTML = pluginAuditView(payload);
  } catch (error) {
    container.innerHTML = `<p class="modal-hint">读取失败：${escapeHtml(error.message)}</p>`;
  }
}

function pluginAuditView(payload) {
  const entries = (payload && payload.entries) || [];
  const calls = (payload && payload.calls) || {};
  const callLines = Object.keys(calls)
    .filter((permission) => calls[permission] > 0)
    .map(
      (permission) =>
        `<li>${escapeHtml(pluginPermissionLabel(permission))}<em>${calls[permission]} 次</em></li>`
    );
  const callBlock = callLines.length
    ? `<ul class="plugin-audit-calls">${callLines.join("")}</ul>`
    : '<p class="modal-hint">该插件尚未调用任何宿主能力。</p>';
  if (!entries.length) {
    return `${callBlock}<p class="modal-hint">暂无授权变更记录。</p>`;
  }
  const actionLabel = { grant: "授予", revoke: "撤销", call: "调用" };
  const rows = entries.map((entry) => {
    const action = actionLabel[entry.action] || entry.action;
    const permission = entry.permission ? pluginPermissionLabel(entry.permission) : "";
    const at = escapeHtml((entry.at || "").replace("T", " ").slice(0, 19));
    return `<li><span>${at}</span><span>${escapeHtml(action)}${permission ? ` · ${escapeHtml(permission)}` : ""}</span></li>`;
  });
  return `${callBlock}<ul class="plugin-audit-list">${rows.join("")}</ul>`;
}

function closePluginModal() {
  if (!elements.pluginModal) return;
  elements.pluginModal.hidden = true;
  elements.pluginModalBody.innerHTML = "";
}

// 安装完成后先让用户确认插件申请的能力，取消勾选即不授予对应权限。
function openPluginConsent(pluginId) {
  const plugin = findPlugin(pluginId);
  if (!plugin || !elements.pluginModal) return false;
  const permissions = plugin.permissions || [];
  if (!permissions.length) return false;
  elements.pluginModalTitle.textContent = `授权确认 · ${plugin.name}`;
  elements.pluginModalBody.innerHTML = `
    <p class="modal-hint">「${escapeHtml(plugin.name)}」申请以下宿主能力。默认全部不授权，请按需勾选；未授予的能力调用会被宿主拒绝。</p>
    ${pluginPermissionsForm(plugin)}
    <div class="modal-actions">
      <button class="modal-secondary" id="plugin-consent-later" type="button">稍后设置</button>
      <button class="modal-primary" id="plugin-consent-save" type="button">确认授权</button>
    </div>
  `;
  elements.pluginModal.hidden = false;

  document.getElementById("plugin-consent-later").addEventListener("click", closePluginModal);
  document.getElementById("plugin-consent-save").addEventListener("click", async () => {
    const permissions = Array.from(
      elements.pluginModalBody.querySelectorAll("[data-permission]")
    )
      .filter((input) => input.checked)
      .map((input) => input.dataset.permission);
    try {
      const payload = await pluginRequest(pluginId, "/permissions", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ permissions }),
      });
      applyPluginUpdate(payload.plugin);
      toast(permissions.length ? "已授予所选权限" : "已拒绝全部权限");
      closePluginModal();
      await refreshPlugins();
    } catch (error) {
      toast(error.message);
    }
  });
  return true;
}

function bindPluginModalActions(pluginId) {
  const saveLicense = document.getElementById("plugin-license-save");
  if (saveLicense) {
    saveLicense.addEventListener("click", async () => {
      const sku = document.getElementById("plugin-license-sku").value.trim();
      const expires = document.getElementById("plugin-license-expires").value.trim();
      if (!sku) {
        toast("请先填写授权码");
        return;
      }
      const expiresAt = expires ? `${expires}T00:00:00Z` : "";
      try {
        const payload = await pluginRequest(pluginId, "/license", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ valid: true, sku, expires_at: expiresAt }),
        });
        applyPluginUpdate(payload.plugin);
        toast("授权已保存");
        closePluginModal();
        await refreshPlugins();
      } catch (error) {
        toast(error.message);
      }
    });
  }
  const clearLicense = document.getElementById("plugin-license-clear");
  if (clearLicense) {
    clearLicense.addEventListener("click", async () => {
      try {
        const payload = await pluginRequest(pluginId, "/license", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ valid: false, sku: "", expires_at: "" }),
        });
        applyPluginUpdate(payload.plugin);
        toast("已清除授权");
        closePluginModal();
        await refreshPlugins();
      } catch (error) {
        toast(error.message);
      }
    });
  }
  const savePermissions = document.getElementById("plugin-permissions-save");
  if (savePermissions) {
    savePermissions.addEventListener("click", async () => {
      const permissions = Array.from(
        elements.pluginModalBody.querySelectorAll("[data-permission]")
      )
        .filter((input) => input.checked)
        .map((input) => input.dataset.permission);
      try {
        const payload = await pluginRequest(pluginId, "/permissions", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ permissions }),
        });
        applyPluginUpdate(payload.plugin);
        toast("权限已保存");
      } catch (error) {
        toast(error.message);
      }
    });
  }
  const saveSettings = document.getElementById("plugin-settings-save");
  if (saveSettings) {
    saveSettings.addEventListener("click", async () => {
      const values = {};
      for (const input of elements.pluginModalBody.querySelectorAll("[data-setting-key]")) {
        const key = input.dataset.settingKey;
        if (input.type === "checkbox") {
          values[key] = input.checked;
        } else if (input.type === "number") {
          const parsed = Number(input.value);
          values[key] = Number.isNaN(parsed) ? input.value : parsed;
        } else {
          values[key] = input.value;
        }
      }
      try {
        const payload = await pluginRequest(pluginId, "/settings", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ values }),
        });
        applyPluginUpdate(payload.plugin);
        toast("设置已保存");
      } catch (error) {
        toast(error.message);
      }
    });
  }
}

function startPluginInstall() {
  openPluginInstallModal();
}

function closePluginInstallModal() {
  if (elements.pluginInstallModal) elements.pluginInstallModal.hidden = true;
}

function openPluginInstallModal() {
  if (!elements.pluginInstallModal) {
    if (elements.pluginFileInput) elements.pluginFileInput.click();
    return;
  }
  elements.pluginInstallModal.hidden = false;
  switchPluginInstallMode("center");
}

function switchPluginInstallMode(mode) {
  if (!elements.pluginInstallModal) return;
  for (const tab of elements.pluginInstallModal.querySelectorAll("[data-install-mode]")) {
    tab.classList.toggle("is-active", tab.dataset.installMode === mode);
  }
  for (const pane of elements.pluginInstallModal.querySelectorAll("[data-install-pane]")) {
    pane.hidden = pane.dataset.installPane !== mode;
  }
  if (mode === "center") loadPluginCatalog();
}

async function loadPluginCatalog() {
  if (!elements.pluginCatalogList) return;
  elements.pluginCatalogList.innerHTML = '<p class="modal-hint">正在读取插件中心目录…</p>';
  try {
    const response = await apiFetch("/api/plugin-center/catalog");
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(payload.error || "无法读取插件中心");
    const plugins = payload.plugins || [];
    if (!plugins.length) {
      elements.pluginCatalogList.innerHTML = '<p class="modal-hint">插件中心暂无可用插件。</p>';
      return;
    }
    elements.pluginCatalogList.innerHTML = plugins.map(renderCatalogEntry).join("");
  } catch (error) {
    elements.pluginCatalogList.innerHTML = `<p class="modal-hint">${escapeHtml(error.message)}</p>`;
  }
}

function renderCatalogEntry(entry) {
  const permissions = (entry.permissions || []).join("、") || "无";
  const installed = pluginRuntime.installed.some((item) => item.id === entry.id);
  return `
    <article class="plugin-catalog-card" data-catalog-id="${escapeHtml(entry.id)}">
      <div class="plugin-catalog-main">
        <h4>${escapeHtml(entry.name)} <span class="plugin-version">v${escapeHtml(entry.version || "0.0.0")}</span></h4>
        <p class="plugin-summary">${escapeHtml(entry.summary || "暂无简介")}</p>
        <p class="plugin-meta">申请能力：${escapeHtml(permissions)}</p>
      </div>
      <button class="pill pill-button" type="button" data-catalog-install="${escapeHtml(entry.id)}" ${installed ? "disabled" : ""}>
        ${installed ? "已安装" : "安装"}
      </button>
    </article>
  `;
}

async function installPluginFromCenter(pluginId) {
  toast("正在从插件中心安装...");
  try {
    const response = await apiFetch(
      `/api/plugins?center=1&id=${encodeURIComponent(pluginId)}`,
      { method: "POST" }
    );
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(payload.error || "安装失败");
    await afterPluginInstall(payload.plugin);
  } catch (error) {
    toast(error.message);
  }
}

async function installPluginFromURL(target) {
  const url = (target || "").trim();
  if (!url) {
    toast("请先填写插件地址");
    return;
  }
  toast("正在下载并安装插件...");
  try {
    const response = await apiFetch(`/api/plugins?url=${encodeURIComponent(url)}`, {
      method: "POST",
    });
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(payload.error || "安装失败");
    await afterPluginInstall(payload.plugin);
  } catch (error) {
    toast(error.message);
  }
}

async function afterPluginInstall(plugin) {
  closePluginInstallModal();
  toast(`已安装「${plugin.name}」`);
  await refreshPlugins();
  // 安装完成后回到插件中心页签：宿主不再有独立的插件市场视图。
  activatePanelCenter();
  openPluginConsent(plugin.id);
}

async function installPluginFromFile(file) {
  if (!file) return;
  const form = new FormData();
  form.append("package", file);
  toast("正在安装插件...");
  try {
    const response = await apiFetch("/api/plugins", { method: "POST", body: form });
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(payload.error || "安装失败");
    await afterPluginInstall(payload.plugin);
  } catch (error) {
    toast(error.message);
  }
}

function bindPluginMarketEvents() {
  if (elements.pluginInstallButton) {
    elements.pluginInstallButton.addEventListener("click", startPluginInstall);
  }
  if (elements.pluginRefreshButton) {
    elements.pluginRefreshButton.addEventListener("click", refreshPlugins);
  }
  if (elements.pluginInstallClose) {
    elements.pluginInstallClose.addEventListener("click", closePluginInstallModal);
  }
  if (elements.pluginInstallModal) {
    for (const tab of elements.pluginInstallModal.querySelectorAll("[data-install-mode]")) {
      tab.addEventListener("click", () => switchPluginInstallMode(tab.dataset.installMode));
    }
    elements.pluginInstallModal.addEventListener("click", (event) => {
      const button = event.target.closest("[data-catalog-install]");
      if (!button) return;
      installPluginFromCenter(button.dataset.catalogInstall);
    });
  }
  if (elements.pluginFileChoose) {
    elements.pluginFileChoose.addEventListener("click", () => {
      if (elements.pluginFileInput) elements.pluginFileInput.click();
    });
  }
  if (elements.pluginUrlInstall) {
    elements.pluginUrlInstall.addEventListener("click", () => {
      installPluginFromURL(elements.pluginUrlInput ? elements.pluginUrlInput.value : "");
    });
  }
  if (elements.pluginFileInput) {
    elements.pluginFileInput.addEventListener("change", (event) => {
      const file = event.target.files && event.target.files[0];
      event.target.value = "";
      installPluginFromFile(file);
    });
  }
  if (elements.pluginList) {
    elements.pluginList.addEventListener("click", (event) => {
      const button = event.target.closest("[data-plugin-action]");
      if (!button) return;
      const card = button.closest("[data-plugin-id]");
      if (!card) return;
      const pluginId = card.dataset.pluginId;
      switch (button.dataset.pluginAction) {
        case "toggle":
          togglePlugin(pluginId);
          break;
        case "run":
          runPlugin(pluginId);
          break;
        case "detail":
          openPluginModal(pluginId);
          break;
        case "uninstall":
          uninstallPlugin(pluginId);
          break;
      }
    });
  }
  if (elements.pluginModalClose) {
    elements.pluginModalClose.addEventListener("click", closePluginModal);
  }
  if (elements.pluginModal) {
    elements.pluginModal.addEventListener("click", (event) => {
      if (event.target === elements.pluginModal) closePluginModal();
    });
  }
}