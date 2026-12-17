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
    hint: "仅宿主版本与界面语言。",
  },
  "topics.write": {
    label: "写回主题文档（仅官方插件）",
    risk: "high",
    hint: "把归纳结果写回宿主主题文档，会覆盖该会话已有的归纳内容。仅官方插件可申请。",
  },
  "chat.composer": {
    label: "往输入框插入提示词",
    risk: "medium",
    hint: "插件可以把提示词写进输入框，但读不到你已输入的内容；发送与否由你决定。",
  },
};

const pluginRiskLabel = {
  low: "低风险",
  medium: "中风险",
  high: "高风险",
};

// 特权能力清单与宿主 supportedPermissions 中的特权项保持一致：
// 只有官方插件能真正拿到，前端在这里置灰非官方插件的对应勾选框。
const privilegedPluginPermissions = new Set(["topics.write"]);

function pluginPermissionMetaOf(permission) {
  return pluginPermissionMeta[permission] || { label: permission, risk: "medium", hint: "" };
}

function pluginPermissionLabel(permission) {
  return pluginPermissionMetaOf(permission).label;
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
  // 后端只给官方插件返回它被白名单允许的特权清单，前端据此按插件粒度置灰：
  // 不再用「是否官方」这一个布尔值决定全部特权能力的可勾选状态。
  const allowedPrivileged = new Set(plugin.privileged_permissions || []);
  const items = permissions.map((permission) => {
    const meta = pluginPermissionMetaOf(permission);
    // 特权能力只对该插件白名单内列出的项开放，其余在授权页直接置灰，避免「能勾选但不生效」。
    const privileged = privilegedPluginPermissions.has(permission);
    const locked = privileged && !allowedPrivileged.has(permission);
    const checked = !locked && (checkedByDefault || granted.has(permission));
    const hint = meta.hint ? `<span class="plugin-permission-hint">${escapeHtml(meta.hint)}</span>` : "";
    const lockedHint = locked ? '<span class="plugin-permission-hint">该能力仅对该插件白名单开放，当前不可授予。</span>' : "";
    return `
      <label class="plugin-field plugin-field-check">
        <input type="checkbox" data-permission="${escapeHtml(permission)}" ${checked ? "checked" : ""} ${locked ? "disabled" : ""} />
        <span>
          ${escapeHtml(meta.label)}
          <em class="plugin-risk plugin-risk-${escapeHtml(meta.risk)}">${escapeHtml(pluginRiskLabel[meta.risk] || meta.risk)}</em>
          <em>${escapeHtml(permission)}</em>
          ${hint}
          ${lockedHint}
        </span>
      </label>
    `;
  });
  return `<div class="plugin-permissions">${items.join("")}</div>`;
}

function openPluginModal(pluginId) {
  const plugin = findPlugin(pluginId);
  if (!plugin || !elements.pluginModal) return;
  elements.pluginModalTitle.textContent = plugin.name;
  elements.pluginModalBody.innerHTML = `
    <p class="plugin-modal-summary">${escapeHtml(plugin.summary || "暂无简介")}</p>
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

// loadPluginAudit 读取该插件的权限变更与调用记录。
// 审计是旁路信息，读取失败只提示，不影响权限与设置操作。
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
    return `${callBlock}<p class="modal-hint">暂无权限变更记录。</p>`;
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

// 安装完成后先让用户确认插件申请的能力，默认不授予，勾选即授予对应权限。
function openPluginConsent(pluginId) {
  const plugin = findPlugin(pluginId);
  if (!plugin || !elements.pluginModal) return false;
  const permissions = plugin.permissions || [];
  if (!permissions.length) return false;
  elements.pluginModalTitle.textContent = `授权确认 · ${plugin.name}`;
  elements.pluginModalBody.innerHTML = `
    <p class="modal-hint">「${escapeHtml(plugin.name)}」申请以下宿主能力。默认不授予，请勾选需要的权限；未授予的能力调用会被宿主拒绝。</p>
    ${pluginPermissionsForm(plugin, { checkedByDefault: false })}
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

function compareVersions(a, b) {
  const pa = String(a || "0").split(".").map((n) => parseInt(n, 10) || 0);
  const pb = String(b || "0").split(".").map((n) => parseInt(n, 10) || 0);
  const len = Math.max(pa.length, pb.length);
  for (let i = 0; i < len; i++) {
    const x = pa[i] || 0;
    const y = pb[i] || 0;
    if (x > y) return 1;
    if (x < y) return -1;
  }
  return 0;
}

function renderCatalogEntry(entry) {
  const permissions = (entry.permissions || []).join("、") || "无";
  const catalogVersion = entry.version || "0.0.0";
  const installedPlugin = pluginRuntime.installed.find((item) => item.id === entry.id);

  let label = "安装";
  let disabled = false;
  if (installedPlugin) {
    if (compareVersions(catalogVersion, installedPlugin.version || "0.0.0") > 0) {
      label = "更新";
    } else {
      label = "已安装";
      disabled = true;
    }
  }

  return `
    <article class="plugin-catalog-card" data-catalog-id="${escapeHtml(entry.id)}">
      <div class="plugin-catalog-main">
        <h4>${escapeHtml(entry.name)} <span class="plugin-version">v${escapeHtml(catalogVersion)}</span></h4>
        <p class="plugin-summary">${escapeHtml(entry.summary || "暂无简介")}</p>
        <p class="plugin-meta">申请能力：${escapeHtml(permissions)}</p>
      </div>
      <button class="pill pill-button" type="button" data-catalog-install="${escapeHtml(entry.id)}" ${disabled ? "disabled" : ""}>
        ${label}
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

function pluginUploadField(key) {
  const el = elements[key];
  return ((el && el.value) || "").trim();
}

// 选包后从插件包解析出的清单摘要；为 null 表示尚未解析成功。
let parsedUploadManifest = null;

async function submitPluginToCenter() {
  const name = pluginUploadField("pluginUploadName");
  const id = pluginUploadField("pluginUploadId");
  const version = pluginUploadField("pluginUploadVersion");
  const file = elements.pluginUploadPackage && elements.pluginUploadPackage.files && elements.pluginUploadPackage.files[0];
  if (!name || !id || !version || !file) {
    toast("请填写插件 ID、名称、版本并选择安装包");
    return;
  }
  if (file.size > 50 * 1024 * 1024) {
    toast("安装包超过 50MB 上限");
    return;
  }
  const form = new FormData();
  form.append("plugin_id", id);
  form.append("name", name);
  form.append("version", version);
  form.append("package", file);
  form.append("source", "hosted");
  const optionalFields = {
    description: "pluginUploadDescription",
    author: "pluginUploadAuthor",
    author_url: "pluginUploadAuthorUrl",
    min_host_version: "pluginUploadMinHostVersion",
    price: "pluginUploadPrice",
  };
  for (const [field, key] of Object.entries(optionalFields)) {
    const value = pluginUploadField(key);
    if (value) form.append(field, value);
  }
  const pricing = pluginUploadField("pluginUploadPricing");
  if (pricing) form.append("pricing", pricing);
  const deviceLimit = pluginUploadField("pluginUploadDeviceLimit");
  if (deviceLimit) form.append("device_limit", deviceLimit);
  const permissions = (parsedUploadManifest && parsedUploadManifest.permissions) || [];
  if (permissions.length) form.append("permissions", permissions.join(","));
  toast("正在提交插件...");
  try {
    const response = await apiFetch("/api/plugin-center/upload", { method: "POST", body: form });
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(payload.error || "提交失败");
    toast(`已提交「${name}」，等待中心审批通过后进入目录`);
    resetPluginUploadForm();
    switchPluginInstallMode("center");
  } catch (error) {
    toast(error.message);
  }
}

function resetPluginUploadForm() {
  parsedUploadManifest = null;
  const textFields = [
    "pluginUploadName",
    "pluginUploadId",
    "pluginUploadVersion",
    "pluginUploadDescription",
    "pluginUploadAuthor",
    "pluginUploadAuthorUrl",
    "pluginUploadPrice",
    "pluginUploadMinHostVersion",
  ];
  for (const key of textFields) {
    const input = elements[key];
    if (input) {
      input.value = "";
      input.readOnly = false;
    }
  }
  if (elements.pluginUploadPricing) elements.pluginUploadPricing.value = "free";
  if (elements.pluginUploadDeviceLimit) elements.pluginUploadDeviceLimit.value = "1";
  if (elements.pluginUploadPackage) elements.pluginUploadPackage.value = "";
  if (elements.pluginUploadPackageName) elements.pluginUploadPackageName.textContent = "未选择文件";
  const permissions = elements.pluginUploadPermissions;
  if (permissions) {
    permissions.querySelectorAll('input[name="plugin-permission"]').forEach((input) => {
      input.checked = false;
      input.disabled = false;
    });
  }
}

function renderUploadPermissionOptions() {
  const container = elements.pluginUploadPermissions;
  if (!container) return;
  // 通过本功能上传的都是非官方插件：特权项 topics.write 声明了也拿不到，
  // 安装时还会被 verifyPrivilegedDeclarations 直接拒绝，所以从可选项里去掉。
  const items = Object.keys(pluginPermissionMeta)
    .filter((permission) => !privilegedPluginPermissions.has(permission))
    .map((permission) => {
    const meta = pluginPermissionMetaOf(permission);
    return `
      <label class="plugin-field plugin-field-check">
        <input type="checkbox" name="plugin-permission" value="${escapeHtml(permission)}" />
        <span>
          ${escapeHtml(meta.label)}
          <em class="plugin-risk plugin-risk-${escapeHtml(meta.risk)}">${escapeHtml(pluginRiskLabel[meta.risk] || meta.risk)}</em>
          <em>${escapeHtml(permission)}</em>
          ${meta.hint ? `<span class="plugin-permission-hint">${escapeHtml(meta.hint)}</span>` : ""}
        </span>
      </label>
    `;
  });
  container.innerHTML = items.join("");
}

function setUploadManifestField(key, value) {
  const el = elements[key];
  if (!el) return;
  el.value = value || "";
  el.readOnly = true;
}

function applyUploadPermissions(permissions) {
  const container = elements.pluginUploadPermissions;
  if (!container) return;
  const declared = new Set(permissions || []);
  container.querySelectorAll('input[name="plugin-permission"]').forEach((input) => {
    input.checked = declared.has(input.value);
    input.disabled = true;
  });
}

// 把包内清单回填到表单：8 项只读，权限勾选并禁用，用户只需补商业字段。
function applyUploadManifest(manifest) {
  setUploadManifestField("pluginUploadId", manifest.id);
  setUploadManifestField("pluginUploadName", manifest.name);
  setUploadManifestField("pluginUploadVersion", manifest.version);
  setUploadManifestField("pluginUploadDescription", manifest.summary);
  setUploadManifestField("pluginUploadAuthor", manifest.author_name);
  setUploadManifestField("pluginUploadAuthorUrl", manifest.author_url);
  setUploadManifestField("pluginUploadMinHostVersion", manifest.min_host_version);
  applyUploadPermissions(manifest.permissions);
}

async function previewUploadPackage(file) {
  if (!file) return;
  const form = new FormData();
  form.append("package", file);
  toast("正在读取插件包清单...");
  try {
    const response = await apiFetch("/api/plugin-center/preview", { method: "POST", body: form });
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(payload.error || "解析失败");
    parsedUploadManifest = payload;
    applyUploadManifest(payload);
  } catch (error) {
    parsedUploadManifest = null;
    toast(error.message);
  }
}

function bindPluginMarketEvents() {
  renderUploadPermissionOptions();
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
  if (elements.pluginUploadChoosePackage) {
    elements.pluginUploadChoosePackage.addEventListener("click", () => {
      if (elements.pluginUploadPackage) elements.pluginUploadPackage.click();
    });
  }
  if (elements.pluginUploadPackage) {
    elements.pluginUploadPackage.addEventListener("change", (event) => {
      const file = event.target.files && event.target.files[0];
      if (elements.pluginUploadPackageName) {
        elements.pluginUploadPackageName.textContent = file ? file.name : "未选择文件";
      }
      if (file) previewUploadPackage(file);
    });
  }
  if (elements.pluginUploadSubmit) {
    elements.pluginUploadSubmit.addEventListener("click", submitPluginToCenter);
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