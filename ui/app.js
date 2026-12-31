// Wails 以结构体所在包的包名为命名空间；App 定义在 internal/app 包，
// 因此应为 window.go.app.App（兼容结构体位于 main 包的构建方式）。
const App = (window.go && (window.go.app?.App || window.go.main?.App)) || null;
// Clients whose config contract holds a list of models; every other writable
// client saves only the preferred (first selected) model.
const MULTI_MODEL_CLIENTS = new Set(['workbuddy', 'continue', 'claude-desktop', 'qoder', 'qoder-cn']);
let clients = [];
let selected = new Set();
let keyMode = 'shared';
let sharedKey = '';
let sharedModels = [];
let sharedSelected = [];
let sharedSelectionTouched = false;
let clientState = {};
let currentEndpoint = '';
let modalState = null;
let modelSortMode = 'name_asc';
let updateInfo = null;
let manualUpdateURL = '';
let seenUpdateVersion = '';
const UPDATE_CHECK_INTERVAL_MS = 60 * 60 * 1000;
let guideClient = null;
let configuring = false;
let testingModel = false;
const insecureAcknowledged = new Set();
const WORKBUDDY_EFFORTS = ['low', 'medium', 'high', 'xhigh', 'max'];
let workbuddyModelOptions = {};
let workbuddyConfiguredModels = new Set();
let advancedModel = '';

function defaultWorkBuddyOptions() {
  return {
    supportsToolCall: true,
    supportsImages: false,
    supportsReasoning: false,
    onlyReasoning: false,
    canDisableThinking: true,
    useCustomProtocol: false,
    useResponsesApi: false,
    defaultEffort: '',
    supportedEfforts: [],
    maxInputTokens: '128000',
    maxOutputTokens: '8192',
  };
}

document.addEventListener('DOMContentLoaded', async () => {
  if (!App) {
    document.getElementById('clients').textContent =
      '后端绑定未加载（window.go 不可用），请重新启动应用；如仍失败请反馈此问题。';
    return;
  }
  document.getElementById('rescan').onclick = scan;
  document.getElementById('checkUpdate').onclick = () => checkUpdate(false);
  document.getElementById('updateClose').onclick = closeUpdateModal;
  document.getElementById('updateManual').onclick = openReleasePage;
  document.getElementById('updateInstall').onclick = installUpdate;
  document.getElementById('updateModal').onclick = (e) => {
    if (e.target.id === 'updateModal') closeUpdateModal();
  };
  document.getElementById('loadModels').onclick = loadSharedModels;
  document.getElementById('baseUrlInput').addEventListener('input', invalidateSharedModels);
  document.getElementById('sharedKeyInput').addEventListener('input', invalidateSharedModels);
  document.getElementById('configure').onclick = configure;
  document.getElementById('testModel').onclick = testSharedModel;
  document.getElementById('openBackups').onclick = openBackupModal;
  document.getElementById('backupClose').onclick = closeBackupModal;
  document.getElementById('backupRefresh').onclick = loadBackups;
  document.getElementById('backupModal').onclick = (e) => {
    if (e.target.id === 'backupModal') closeBackupModal();
  };
  document.getElementById('modalDone').onclick = confirmModelPicker;
  document.getElementById('modalClear').onclick = () => {
    if (!modalState) return;
    modalState.selected = [];
    renderModalList();
  };
  document.getElementById('modalClose').onclick = closeModelPicker;
  document.getElementById('modalSearch').oninput = renderModalList;
  document.getElementById('modelModal').onclick = (e) => {
    if (e.target.id === 'modelModal') closeModelPicker();
  };
  document.getElementById('guideClose').onclick = closeGuideModal;
  document.getElementById('guideDoc').onclick = () => {
    if (guideClient && guideClient.manual_doc) openExternalURL(guideClient.manual_doc);
  };
  document.getElementById('guideCopyBase').onclick = () => copyGuideValue('guideBaseUrl', 'guideCopyBase');
  document.getElementById('guideCopyModel').onclick = () => copyGuideValue('guideModel', 'guideCopyModel');
  document.getElementById('guideModal').onclick = (e) => {
    if (e.target.id === 'guideModal') closeGuideModal();
  };
  document.getElementById('advancedClose').onclick = closeAdvancedModal;
  document.getElementById('advancedCancel').onclick = closeAdvancedModal;
  document.getElementById('advancedSave').onclick = saveAdvancedModal;
  document.getElementById('advancedReset').onclick = resetAdvancedModal;
  document.getElementById('advancedModal').onclick = (e) => {
    if (e.target.id === 'advancedModal') closeAdvancedModal();
  };
  document.getElementById('advReasoning').onchange = syncAdvancedControls;
  document.getElementById('advancedRecommend').onclick = () => {
    if (advancedModel) fillAdvancedModal(recommendWorkbuddyOptions(advancedModel));
  };
  document.getElementById('modalSelectAll').onclick = () => {
    if (!modalState) return;
    modalState.models.forEach((m) => {
      if (!modalState.selected.includes(m)) modalState.selected.push(m);
    });
    renderModalList();
  };
  document.getElementById('modalRecommend').onclick = applyRecommendedWorkbuddy;
  document.getElementById('modalSort').onchange = (e) => changeModelSort(e.target.value);
  document.querySelectorAll('.adv-presets button').forEach((btn) => {
    btn.onclick = () => {
      const target = document.getElementById(btn.dataset.target);
      if (target) target.value = btn.dataset.value;
    };
  });
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    if (modalState) closeModelPicker();
    if (!document.getElementById('guideModal').classList.contains('hidden')) closeGuideModal();
    if (!document.getElementById('backupModal').classList.contains('hidden')) closeBackupModal();
    if (!document.getElementById('updateModal').classList.contains('hidden')) closeUpdateModal();
    if (!document.getElementById('advancedModal').classList.contains('hidden')) closeAdvancedModal();
  });
  document.querySelectorAll('input[name="keyMode"]').forEach((el) => {
    el.onchange = () => {
      keyMode = el.value;
      document.getElementById('sharedKey').classList.toggle('hidden', keyMode !== 'shared');
      document.getElementById('sharedModelArea').classList.toggle('hidden', keyMode !== 'shared');
      renderClients();
      renderSharedModelPicker();
      updatePreview();
    };
  });
  try {
    const ver = await App.Version();
    if (ver) document.getElementById('appVersion').textContent = `V${ver} · 本机配置`;
  } catch (err) {
    // Older backends without Version keep the default tag.
  }
  try {
    const pendingUpdateError = await App.PendingUpdateError();
    if (pendingUpdateError) {
      showUpdateModal({ kind: 'notice', title: '上次自动更新未完成', sub: '', message: pendingUpdateError });
    }
  } catch (err) {
    // Older backends without this method simply skip the notice.
  }
  try {
    currentEndpoint = (await App.CurrentEndpoint()) || '';
  } catch (err) {
    currentEndpoint = '';
  }
  document.getElementById('baseUrlInput').value = currentEndpoint;
  try {
    modelSortMode = (await App.ModelSortMode()) || 'name_asc';
  } catch (err) {
    modelSortMode = 'name_asc';
  }
  document.getElementById('modalSort').value = modelSortMode;
  await scan();
  checkUpdate(true);
  setInterval(() => checkUpdate(true), UPDATE_CHECK_INTERVAL_MS);
});

function setUpdateDot(visible) {
  document.getElementById('updateDot').classList.toggle('hidden', !visible);
}

function errorText(err) {
  return err && err.message ? err.message : String(err);
}

async function changeModelSort(mode) {
  const select = document.getElementById('modalSort');
  let saved;
  try {
    saved = await App.SetModelSortMode(mode);
  } catch (err) {
    select.value = modelSortMode;
    alert('保存排序设置失败：' + errorText(err));
    return;
  }
  modelSortMode = saved || mode;
  select.value = modelSortMode;
  await resortLoadedModels();
}

async function resortWithPreference(models) {
  if (!models || !models.length) return models;
  try {
    return (await App.ResortModels(models)) || models;
  } catch (err) {
    return models;
  }
}

async function resortLoadedModels() {
  const cache = new Map();
  const resort = async (list) => {
    if (!list || !list.length) return list;
    if (!cache.has(list)) cache.set(list, await resortWithPreference(list));
    return cache.get(list);
  };
  sharedModels = await resort(sharedModels);
  for (const state of Object.values(clientState)) {
    if (state.models && state.models.length) state.models = await resort(state.models);
  }
  if (modalState && modalState.models && modalState.models.length) {
    modalState.models = await resort(modalState.models);
  }
  if (modalState) renderModalList();
  renderSharedModelPicker();
  renderClients();
}

function closeUpdateModal() {
  document.getElementById('updateModal').classList.add('hidden');
  updateInfo = null;
  manualUpdateURL = '';
  const btn = document.getElementById('updateInstall');
  btn.disabled = false;
  btn.textContent = '立即更新';
}

function showUpdateModal(state) {
  const modal = document.getElementById('updateModal');
  const title = document.getElementById('updateTitle');
  const sub = document.getElementById('updateSub');
  const body = document.getElementById('updateBody');
  const status = document.getElementById('updateStatus');
  const installBtn = document.getElementById('updateInstall');
  const manualBtn = document.getElementById('updateManual');
  status.textContent = '';
  body.textContent = '';
  installBtn.classList.add('hidden');
  installBtn.disabled = false;
  installBtn.textContent = '立即更新';
  manualBtn.classList.add('hidden');
  updateInfo = null;
  manualUpdateURL = '';
  if (state.kind === 'checking') {
    title.textContent = '检查更新';
    sub.textContent = '正在连接 Gitee 检查最新版本…';
  } else if (state.kind === 'latest') {
    title.textContent = '检查更新';
    sub.textContent = `当前版本 ${state.current}`;
    body.textContent = `已是最新版本 ${state.latest}。`;
  } else if (state.kind === 'error') {
    title.textContent = '检查更新';
    sub.textContent = '无法完成检查';
    body.textContent = state.message;
  } else if (state.kind === 'notice') {
    title.textContent = state.title || '提示';
    sub.textContent = state.sub || '';
    body.textContent = state.message || '';
  } else if (state.kind === 'available') {
    const info = state.info;
    updateInfo = info;
    title.textContent = `发现新版本 ${info.latest}`;
    sub.textContent = `当前版本 ${info.current} · 更新来自 Gitee 发行版`;
    body.textContent = info.notes || '该版本没有填写更新说明。';
    if (info.release_url) {
      manualUpdateURL = info.release_url;
      manualBtn.classList.remove('hidden');
    }
    if (info.can_auto_update) {
      installBtn.classList.remove('hidden');
    } else {
      status.textContent = '该发行版缺少可校验的安装包，请打开发行页下载。';
    }
  }
  modal.classList.remove('hidden');
}

async function checkUpdate(silent) {
  if (!App || !App.CheckUpdate) {
    if (!silent) alert('当前版本不支持检查更新');
    return;
  }
  const trigger = document.getElementById('checkUpdate');
  if (!silent) {
    trigger.disabled = true;
    showUpdateModal({ kind: 'checking' });
  }
  let info;
  try {
    info = await App.CheckUpdate();
  } catch (err) {
    trigger.disabled = false;
    if (!silent) showUpdateModal({ kind: 'error', message: errorText(err) });
    return;
  }
  trigger.disabled = false;
  if (!info || !info.has_update) {
    setUpdateDot(false);
    if (!silent) showUpdateModal({ kind: 'latest', current: info?.current || '', latest: info?.latest || '' });
    return;
  }
  if (silent) {
    if (info.latest !== seenUpdateVersion) setUpdateDot(true);
    return;
  }
  seenUpdateVersion = info.latest;
  setUpdateDot(false);
  showUpdateModal({ kind: 'available', info });
}

async function installUpdate() {
  if (!updateInfo) return;
  const btn = document.getElementById('updateInstall');
  const status = document.getElementById('updateStatus');
  btn.disabled = true;
  status.textContent = '正在下载并校验更新包…';
  let res;
  try {
    res = await App.InstallUpdate();
  } catch (err) {
    btn.disabled = false;
    status.textContent = '更新失败：' + errorText(err);
    return;
  }
  if (res && res.started) {
    btn.textContent = '更新中…';
    status.textContent = res.message || '程序即将退出并重启完成更新。';
    return;
  }
  btn.disabled = false;
  status.textContent = (res && res.message) || '无法自动更新，请打开发行页下载。';
  if (res && res.manual_url) {
    manualUpdateURL = res.manual_url;
    document.getElementById('updateManual').classList.remove('hidden');
  } else {
    btn.classList.add('hidden');
  }
}

async function openExternalURL(target) {
  if (!target) return;
  if (!App || !App.OpenURL) {
    alert('当前版本不支持打开外部链接，请手动访问：' + target);
    return;
  }
  try {
    await App.OpenURL(target);
  } catch (err) {
    alert('打开链接失败：' + errorText(err));
  }
}

async function openReleasePage() {
  if (!manualUpdateURL) return;
  await openExternalURL(manualUpdateURL);
}

function guideBaseURLValue() {
  const raw = (document.getElementById('baseUrlInput').value || currentEndpoint || '').trim();
  return raw.replace(/\/+$/, '');
}

function guideModelValue() {
  return (sharedSelected && sharedSelected[0]) || '';
}

function guideText(text, base, model) {
  return text
    .replaceAll('{base_url}', base || 'https://你的网关地址/v1')
    .replaceAll('{model_id}', model || '你的模型 ID');
}

function openGuideModal(client) {
  if (!client) return;
  guideClient = client;
  const base = guideBaseURLValue();
  const model = guideModelValue();
  document.getElementById('guideTitle').textContent = client.display_name + ' 配置引导';
  document.getElementById('guideSub').textContent = '按以下步骤在客户端界面中手动添加；当前 Base URL 与模型 ID 会自动带入。';
  const baseEl = document.getElementById('guideBaseUrl');
  baseEl.textContent = base || '（请先在步骤 1 填写 Base URL）';
  baseEl.title = base;
  const baseBtn = document.getElementById('guideCopyBase');
  baseBtn.disabled = !base;
  baseBtn.textContent = '复制';
  const modelEl = document.getElementById('guideModel');
  modelEl.textContent = model || '（请先在步骤 1 验证 Key 并选择模型）';
  modelEl.title = model;
  const modelBtn = document.getElementById('guideCopyModel');
  modelBtn.disabled = !model;
  modelBtn.textContent = '复制';
  const steps = document.getElementById('guideSteps');
  steps.innerHTML = '';
  (client.guide || []).forEach((step) => {
    const li = document.createElement('li');
    li.textContent = guideText(step, base, model);
    steps.appendChild(li);
  });
  const note = document.getElementById('guideNote');
  note.textContent = client.guide_note || '';
  note.classList.toggle('hidden', !client.guide_note);
  const docBtn = document.getElementById('guideDoc');
  if (client.manual_doc) {
    docBtn.classList.remove('hidden');
  } else {
    docBtn.classList.add('hidden');
  }
  document.getElementById('guideModal').classList.remove('hidden');
}

function closeGuideModal() {
  guideClient = null;
  document.getElementById('guideModal').classList.add('hidden');
}

function recommendWorkbuddyOptions(modelId) {
  const id = String(modelId || '').toLowerCase();
  const images = /claude|gpt|gemini|grok|vision|vl|omni|glm-4v|qwen.*vl/.test(id);
  const reasoning = /claude|o1|o3|o4|deepseek-r1|deepseek.*think|qwen3|qwq|thinking|reason|r1|grok|glm-z1/.test(id);
  return {
    supportsToolCall: true,
    supportsImages: images,
    supportsReasoning: reasoning,
    onlyReasoning: false,
    canDisableThinking: true,
    useCustomProtocol: false,
    useResponsesApi: false,
    defaultEffort: reasoning ? 'medium' : '',
    supportedEfforts: reasoning ? ['low', 'medium', 'high'] : [],
    maxInputTokens: '128000',
    maxOutputTokens: '8192',
  };
}

function applyRecommendedWorkbuddy() {
  if (!modalState || !modalState.workbuddyAdvanced) return;
  modalState.selected.forEach((m) => {
    workbuddyModelOptions[m] = recommendWorkbuddyOptions(m);
  });
  renderModalList();
  renderClients();
  updatePreview();
}

function parseOptionalPositiveInt(raw) {
  const text = String(raw ?? '').trim();
  if (!text) return { value: null, valid: true };
  const n = Number(text);
  if (!Number.isInteger(n) || n <= 0) return { value: null, valid: false };
  return { value: n, valid: true };
}

function cloneWorkbuddyOptions(opts) {
  const base = defaultWorkBuddyOptions();
  if (!opts) return base;
  return {
    ...base,
    ...opts,
    supportedEfforts: Array.isArray(opts.supportedEfforts) ? opts.supportedEfforts.slice() : [],
  };
}

function fillAdvancedModal(opts) {
  document.getElementById('advToolCall').checked = !!opts.supportsToolCall;
  document.getElementById('advImages').checked = !!opts.supportsImages;
  document.getElementById('advReasoning').checked = !!opts.supportsReasoning;
  document.getElementById('advOnlyReasoning').checked = !!opts.onlyReasoning;
  document.getElementById('advCanDisableThinking').checked = !!opts.canDisableThinking;
  document.getElementById('advCustomProtocol').checked = !!opts.useCustomProtocol;
  document.getElementById('advResponsesApi').checked = !!opts.useResponsesApi;
  document.getElementById('advDefaultEffort').value = WORKBUDDY_EFFORTS.includes(opts.defaultEffort) ? opts.defaultEffort : '';
  const selected = new Set(opts.supportedEfforts || []);
  document.querySelectorAll('.adv-effort').forEach((el) => {
    el.checked = selected.has(el.value);
  });
  document.getElementById('advMaxInput').value = opts.maxInputTokens ?? '';
  document.getElementById('advMaxOutput').value = opts.maxOutputTokens ?? '';
  syncAdvancedControls();
}

function readAdvancedFormRaw() {
  return {
    supportsToolCall: document.getElementById('advToolCall').checked,
    supportsImages: document.getElementById('advImages').checked,
    supportsReasoning: document.getElementById('advReasoning').checked,
    onlyReasoning: document.getElementById('advOnlyReasoning').checked,
    canDisableThinking: document.getElementById('advCanDisableThinking').checked,
    useCustomProtocol: document.getElementById('advCustomProtocol').checked,
    useResponsesApi: document.getElementById('advResponsesApi').checked,
    defaultEffort: document.getElementById('advDefaultEffort').value,
    supportedEfforts: Array.from(document.querySelectorAll('.adv-effort:checked')).map((el) => el.value),
    maxInputTokens: document.getElementById('advMaxInput').value.trim(),
    maxOutputTokens: document.getElementById('advMaxOutput').value.trim(),
  };
}

function validateWorkbuddyOptions(raw) {
  const opts = {
    ...raw,
    supportedEfforts: Array.isArray(raw.supportedEfforts) ? raw.supportedEfforts.slice() : [],
  };
  const input = parseOptionalPositiveInt(opts.maxInputTokens);
  const output = parseOptionalPositiveInt(opts.maxOutputTokens);
  if (!input.valid) return { error: '输入 token 上限需为正整数，或留空使用提供商默认' };
  if (!output.valid) return { error: '输出 token 上限需为正整数，或留空使用提供商默认' };
  if (!opts.supportsReasoning) {
    opts.onlyReasoning = false;
    opts.canDisableThinking = true;
    opts.defaultEffort = '';
    opts.supportedEfforts = [];
  }
  if (opts.defaultEffort && !WORKBUDDY_EFFORTS.includes(opts.defaultEffort)) {
    return { error: '默认思考强度无效' };
  }
  return { options: opts };
}

function syncAdvancedControls() {
  const on = document.getElementById('advReasoning').checked;
  ['advOnlyReasoning', 'advCanDisableThinking', 'advDefaultEffort'].forEach((id) => {
    document.getElementById(id).disabled = !on;
  });
  document.querySelectorAll('.adv-effort').forEach((el) => {
    el.disabled = !on;
  });
}

function openWorkbuddyModelAdvanced(model) {
  advancedModel = model;
  document.getElementById('advancedTitle').textContent = '高级配置 · ' + model;
  fillAdvancedModal(cloneWorkbuddyOptions(workbuddyModelOptions[model]));
  document.getElementById('advancedModal').classList.remove('hidden');
}

function closeAdvancedModal() {
  document.getElementById('advancedModal').classList.add('hidden');
  advancedModel = '';
}

function saveAdvancedModal() {
  if (!advancedModel) return closeAdvancedModal();
  const model = advancedModel;
  const res = validateWorkbuddyOptions(readAdvancedFormRaw());
  if (res.error) return alert(`${model}：${res.error}`);
  workbuddyModelOptions[model] = res.options;
  closeAdvancedModal();
  if (modalState) renderModalList();
  renderClients();
  updatePreview();
}

function resetAdvancedModal() {
  fillAdvancedModal(defaultWorkBuddyOptions());
}

function workbuddyOptionsPayload(opts) {
  const input = parseOptionalPositiveInt(opts.maxInputTokens);
  const output = parseOptionalPositiveInt(opts.maxOutputTokens);
  return {
    supports_tool_call: !!opts.supportsToolCall,
    supports_images: !!opts.supportsImages,
    supports_reasoning: !!opts.supportsReasoning,
    only_reasoning: !!opts.onlyReasoning,
    can_disable_thinking: !!opts.canDisableThinking,
    use_custom_protocol: !!opts.useCustomProtocol,
    use_responses_api: !!opts.useResponsesApi,
    default_effort: opts.defaultEffort || '',
    supported_efforts: (opts.supportedEfforts || []).slice(),
    max_input_tokens: input.value,
    max_output_tokens: output.value,
  };
}

function workbuddyExtraOptions(id, modelIDs) {
  if (id !== 'workbuddy' || !Array.isArray(modelIDs)) return {};
  const out = {};
  modelIDs.forEach((model) => {
    const opts = workbuddyModelOptions[model];
    if (opts) out[model] = workbuddyOptionsPayload(opts);
  });
  if (!Object.keys(out).length) return {};
  return { workbuddy_model_options: out };
}

function normalizeModelIdentity(raw) {
  return String(raw ?? '').trim().replace(/[\s\-_]+/g, '').toLowerCase();
}

function workbuddyOptionsFromPayload(raw) {
  const base = defaultWorkBuddyOptions();
  if (!raw || typeof raw !== 'object') return base;
  return {
    ...base,
    supportsToolCall: !!raw.supports_tool_call,
    supportsImages: !!raw.supports_images,
    supportsReasoning: !!raw.supports_reasoning,
    onlyReasoning: !!raw.only_reasoning,
    canDisableThinking: raw.can_disable_thinking !== false,
    useCustomProtocol: !!raw.use_custom_protocol,
    useResponsesApi: !!raw.use_responses_api,
    defaultEffort: typeof raw.default_effort === 'string' ? raw.default_effort : '',
    supportedEfforts: Array.isArray(raw.supported_efforts) ? raw.supported_efforts.slice() : [],
    maxInputTokens: raw.max_input_tokens == null ? '' : String(raw.max_input_tokens),
    maxOutputTokens: raw.max_output_tokens == null ? '' : String(raw.max_output_tokens),
  };
}

// loadWorkbuddyConfigured restores WorkBuddy models already configured for the
// current endpoint: their advanced options feed the picker and the matched
// gateway model IDs are returned in configured order for pre-selection.
async function loadWorkbuddyConfigured(availableModels) {
  if (!App || !App.WorkBuddyConfiguredModels) {
    workbuddyConfiguredModels = new Set();
    return [];
  }
  let configured = [];
  try {
    configured = (await App.WorkBuddyConfiguredModels()) || [];
  } catch (err) {
    configured = [];
  }
  const exact = new Map();
  const normalized = new Map();
  availableModels.forEach((m) => {
    exact.set(String(m).trim().toLowerCase(), m);
    const key = normalizeModelIdentity(m);
    if (key) normalized.set(key, m);
  });
  const matched = [];
  configured.forEach((item) => {
    const id = String(item.id || '').trim();
    const name = String(item.name || '').trim();
    const model = exact.get(id.toLowerCase())
      || normalized.get(normalizeModelIdentity(id))
      || normalized.get(normalizeModelIdentity(name));
    if (!model) return;
    if (item.options) workbuddyModelOptions[model] = workbuddyOptionsFromPayload(item.options);
    if (!matched.includes(model)) matched.push(model);
  });
  workbuddyConfiguredModels = new Set(matched);
  return matched;
}

async function copyGuideValue(valueId, buttonId) {
  const value = document.getElementById(valueId).textContent.trim();
  const btn = document.getElementById(buttonId);
  if (!value || value.startsWith('（')) return;
  let ok = false;
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(value);
      ok = true;
    }
  } catch (err) {
    ok = false;
  }
  if (!ok) {
    const ta = document.createElement('textarea');
    ta.value = value;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    try {
      ok = document.execCommand('copy');
    } catch (err) {
      ok = false;
    }
    ta.remove();
  }
  btn.textContent = ok ? '已复制' : '复制失败';
  setTimeout(() => { btn.textContent = '复制'; }, 1500);
}

// ensureEndpoint validates the Base URL input through the backend, remembers
// it, and rescans when it changed so statuses reflect the new endpoint.
async function ensureEndpoint() {
  const input = document.getElementById('baseUrlInput');
  const raw = input.value.trim();
  if (!raw) {
    alert('请先填写上游 Base URL');
    return null;
  }
  let normalized;
  try {
    normalized = await App.SetEndpoint(raw);
  } catch (err) {
    alert('Base URL 设置失败：' + (err && err.message ? err.message : String(err)));
    return null;
  }
  const insecure = /^http:\/\//i.test(normalized) && !/^http:\/\/(localhost|127\.0\.0\.1|\[::1\])(:|\/|$)/i.test(normalized);
  if (insecure && !insecureAcknowledged.has(normalized)) {
    if (!confirm('当前上游地址使用 HTTP 明文连接，API Key 会以明文传输，确定继续吗？')) return null;
    insecureAcknowledged.add(normalized);
  }
  input.value = normalized;
  if (normalized !== currentEndpoint) {
    currentEndpoint = normalized;
    await scan({ preserveSelection: true });
  }
  return normalized;
}

async function scan(options = {}) {
  const preserveSelection = Boolean(options.preserveSelection);
  const prevSelected = preserveSelection ? new Set(selected) : new Set();
  const prevClientState = preserveSelection ? clientState : {};
  try {
    clients = await App.Scan();
  } catch (err) {
    document.getElementById('clients').textContent =
      '扫描失败：' + (err && err.message ? err.message : String(err));
    return;
  }
  selected = new Set();
  clientState = {};
  if (preserveSelection) {
    const writableIds = new Set(
      clients
        .filter((item) => autoCapable(item) && item.installed && item.status !== 'config_unreadable')
        .map((item) => item.client.id)
    );
    prevSelected.forEach((id) => {
      if (writableIds.has(id)) selected.add(id);
    });
    Object.keys(prevClientState).forEach((id) => {
      if (writableIds.has(id)) clientState[id] = prevClientState[id];
    });
  }
  renderClients();
  renderSharedModelPicker();
  updatePreview();
  renderResults([]);
}

function clientById(id) {
  return clients.find((c) => c.client.id === id);
}

function clientName(id) {
  return clientById(id)?.client.display_name || id;
}

function clientStateOf(id) {
  if (!clientState[id]) clientState[id] = { key: '', models: [], selected: [] };
  return clientState[id];
}

function autoCapable(item) {
  return item.support === 'A' || Boolean(item.ui_automation_ready);
}

function multiModelHint(ids) {
  const hasClaude = ids.includes('claude-desktop');
  const hasOrderOnly = ids.some((id) => id === 'workbuddy' || id === 'continue' || id === 'qoder' || id === 'qoder-cn');
  if (hasClaude && hasOrderOnly) {
    return '全部写入；Claude Desktop 以首选作为默认模型，其余客户端把首选排在列表首位';
  }
  if (hasClaude) return '全部写入；首选模型会作为 Claude Desktop 的默认模型';
  return '全部写入；首选排在列表首位（若客户端未自动选中，请在客户端内选择一次）';
}

function sharedPickContext() {
  const ids = [...selected].filter((id) => clientById(id));
  const single = ids.filter((id) => !MULTI_MODEL_CLIENTS.has(id));
  const multi = ids.filter((id) => MULTI_MODEL_CLIENTS.has(id));
  if (ids.length && !multi.length) {
    return {
      single: true,
      sub: `${single.map(clientName).join('、')} 一次只保存 1 个模型，请选择要写入的模型。`,
      hint: '',
    };
  }
  if (ids.length && !single.length) {
    return {
      single: false,
      sub: '勾选要使用的模型；为首选模型点击「设为首选」。',
      hint: multiModelHint(multi),
    };
  }
  return {
    single: false,
    sub: '勾选要使用的模型；为首选模型点击「设为首选」。',
    hint: '单模型客户端只写入首选模型；多模型客户端写入全部',
  };
}

function clientPickContext(clientId) {
  if (!MULTI_MODEL_CLIENTS.has(clientId)) {
    return { single: true, sub: '此客户端一次只保存 1 个模型，请选择要写入的模型。', hint: '' };
  }
  return {
    single: false,
    sub: '勾选要使用的模型；为首选模型点击「设为首选」。',
    hint: multiModelHint([clientId]),
  };
}

function modelSummary(list, placeholder) {
  if (!list.length) return placeholder || '尚未选择模型';
  if (list.length === 1) return list[0];
  return `${list[0]}（首选） +${list.length - 1} 个`;
}

function buildModelPicker(models, selectedList, onPick, extra = {}) {
  const single = Boolean(extra.single);
  const shownList = single ? selectedList.slice(0, 1) : selectedList;
  const row = document.createElement('div');
  row.className = 'model-picker' + (shownList.length ? ' has-value' : '');
  if (shownList.length) {
    const box = document.createElement('div');
    box.className = 'model-selected';
    shownList.forEach((name, index) => {
      const preferred = !single && index === 0;
      const chip = document.createElement('span');
      chip.className = 'model-chip' + (preferred ? ' default' : '');
      chip.title = preferred ? `${name}（首选模型）` : name;
      const text = document.createElement('span');
      text.className = 'model-chip-name';
      text.textContent = name;
      chip.appendChild(text);
      if (preferred) {
        const tag = document.createElement('span');
        tag.className = 'model-chip-tag';
        tag.textContent = '首选';
        chip.appendChild(tag);
      }
      box.appendChild(chip);
    });
    row.appendChild(box);
  } else {
    const summary = document.createElement('span');
    summary.className = 'model-summary';
    summary.textContent = modelSummary(shownList);
    summary.title = shownList.join('、');
    row.appendChild(summary);
  }
  const btn = document.createElement('button');
  btn.type = 'button';
  btn.textContent = '选择模型';
  btn.onclick = (e) => {
    e.stopPropagation();
    const workbuddyAdvanced = typeof extra.workbuddyAdvanced === 'function'
      ? Boolean(extra.workbuddyAdvanced())
      : Boolean(extra.workbuddyAdvanced);
    openModelPicker({
      title: '选择模型',
      models,
      selected: selectedList,
      workbuddyAdvanced,
      single,
      sub: extra.sub || '',
      hint: extra.hint || '',
      onDone: onPick,
    });
  };
  row.appendChild(btn);
  return row;
}

function openModelPicker({ title, models, selected: current, workbuddyAdvanced = false, single = false, sub = '', hint = '', onDone }) {
  modalState = {
    models,
    selected: current.slice(),
    workbuddyAdvanced: Boolean(workbuddyAdvanced),
    single: Boolean(single),
    onDone,
  };
  document.getElementById('modalTitle').textContent = title;
  const subEl = document.getElementById('modalSub');
  if (subEl) {
    let text = sub || (modalState.single
      ? '请选择要写入的模型（该客户端一次只保存 1 个模型）。'
      : '勾选要使用的模型；为首选模型点击「设为首选」。');
    if (modalState.workbuddyAdvanced && !modalState.single) {
      text += '可点「高级」或「按推荐设置能力」配置 WorkBuddy。';
    }
    subEl.textContent = text;
  }
  const hintEl = document.getElementById('modalToolbarHint');
  if (hintEl) {
    hintEl.textContent = hint || '';
    hintEl.classList.toggle('hidden', !hint);
  }
  const recommendBtn = document.getElementById('modalRecommend');
  if (recommendBtn) recommendBtn.classList.toggle('hidden', !modalState.workbuddyAdvanced || modalState.single);
  const selectAllBtn = document.getElementById('modalSelectAll');
  if (selectAllBtn) selectAllBtn.classList.toggle('hidden', modalState.single);
  document.getElementById('modalSearch').value = '';
  renderModalList();
  document.getElementById('modelModal').classList.remove('hidden');
  document.getElementById('modalSearch').focus();
}

function closeModelPicker() {
  modalState = null;
  document.getElementById('modelModal').classList.add('hidden');
}

function selectSingleModel(m) {
  if (!modalState) return;
  modalState.selected = [m];
  renderModalList();
}

function setPreferredModel(m) {
  if (!modalState) return;
  modalState.selected = [m, ...modalState.selected.filter((x) => x !== m)];
  renderModalList();
}

function renderModalList() {
  const box = document.getElementById('modalList');
  const scrollTop = box.scrollTop;
  box.innerHTML = '';
  if (!modalState) return;
  const single = Boolean(modalState.single);
  const q = document.getElementById('modalSearch').value.trim().toLowerCase();
  const filtered = modalState.models.filter((m) => !q || m.toLowerCase().includes(q));
  if (!filtered.length) {
    const empty = document.createElement('div');
    empty.className = 'modal-empty';
    empty.textContent = '没有匹配的模型';
    box.appendChild(empty);
  }
  filtered.forEach((m) => {
    const idx = modalState.selected.indexOf(m);
    const checked = idx >= 0;
    const row = document.createElement('div');
    row.className = 'modal-option' + (checked ? ' checked' : '');
    if (single) {
      row.onclick = (e) => {
        if (e.target.closest('input, button, label')) return;
        selectSingleModel(m);
      };
    }
    const main = document.createElement('label');
    main.className = 'modal-option-main';
    const input = document.createElement('input');
    input.type = single ? 'radio' : 'checkbox';
    if (single) input.name = 'modelSingle';
    input.checked = single ? modalState.selected[0] === m : checked;
    input.onchange = () => {
      if (single) {
        if (input.checked) selectSingleModel(m);
        return;
      }
      const cur = modalState.selected.indexOf(m);
      if (input.checked) {
        if (cur < 0) modalState.selected.push(m);
      } else if (cur >= 0) {
        modalState.selected.splice(cur, 1);
      }
      renderModalList();
    };
    main.appendChild(input);
    const name = document.createElement('span');
    name.className = 'opt-name';
    name.textContent = m;
    name.title = m;
    main.appendChild(name);
    row.appendChild(main);

    if (modalState.workbuddyAdvanced) {
      const eff = workbuddyModelOptions[m] || recommendWorkbuddyOptions(m);
      const chips = document.createElement('span');
      chips.className = 'opt-chips';
      const addChip = (on, text) => {
        if (!on) return;
        const c = document.createElement('span');
        c.className = 'opt-chip';
        c.textContent = text;
        chips.appendChild(c);
      };
      addChip(workbuddyConfiguredModels.has(m), '已配置');
      addChip(eff.supportsToolCall, '工具');
      addChip(eff.supportsImages, '图片');
      addChip(eff.supportsReasoning, '思考');
      row.appendChild(chips);
    }

    if (!single && checked) {
      if (idx === 0) {
        const badge = document.createElement('span');
        badge.className = 'opt-preferred-badge';
        badge.textContent = '首选';
        badge.title = '首选模型';
        row.appendChild(badge);
      } else {
        const pref = document.createElement('button');
        pref.type = 'button';
        pref.className = 'opt-preferred-btn';
        pref.textContent = '设为首选';
        pref.title = '设为已选模型中的首选模型';
        pref.onclick = (e) => {
          e.preventDefault();
          e.stopPropagation();
          setPreferredModel(m);
        };
        row.appendChild(pref);
      }
    }

    if (modalState.workbuddyAdvanced) {
      const adv = document.createElement('button');
      adv.type = 'button';
      adv.className = 'adv-model-btn' + (workbuddyModelOptions[m] ? ' configured' : '');
      adv.textContent = '高级';
      adv.title = workbuddyModelOptions[m]
        ? 'WorkBuddy 模型高级配置（已配置）'
        : 'WorkBuddy 模型高级配置';
      adv.onclick = (e) => {
        e.preventDefault();
        e.stopPropagation();
        openWorkbuddyModelAdvanced(m);
      };
      row.appendChild(adv);
    }
    box.appendChild(row);
  });
  box.scrollTop = scrollTop;
  const count = document.getElementById('modalCount');
  const n = modalState.selected.length;
  if (single) {
    count.textContent = n ? `已选：${modalState.selected[0]}` : '尚未选择模型';
  } else {
    count.textContent = n
      ? `已选 ${n} 个，首选：${modalState.selected[0]}`
      : '尚未选择模型';
  }
}

function confirmModelPicker() {
  if (!modalState) return;
  const picked = modalState.selected.slice();
  const done = modalState.onDone;
  closeModelPicker();
  done(picked);
}

function renderClients() {
  const box = document.getElementById('clients');
  box.innerHTML = '';
  clients.forEach((item) => {
    const c = item.client;
    const writable = autoCapable(item) && item.installed && item.status !== 'config_unreadable';
    const card = document.createElement('div');
    card.className = 'client';
    if (writable) {
      card.classList.add('writable');
      if (selected.has(c.id)) card.classList.add('selected');
      card.onclick = (e) => {
        if (e.target.closest('a, button, input, select, label')) return;
        if (selected.has(c.id)) selected.delete(c.id);
        else selected.add(c.id);
        renderClients();
        renderSharedModelPicker();
        updatePreview();
        syncWorkbuddySelection();
      };
    }
    const head = document.createElement('div');
    head.className = 'client-head';
    if (writable) {
      const cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.checked = selected.has(c.id);
      cb.onchange = () => {
        if (cb.checked) selected.add(c.id); else selected.delete(c.id);
        renderClients();
        renderSharedModelPicker();
        updatePreview();
        syncWorkbuddySelection();
      };
      head.appendChild(cb);
    }
    const name = document.createElement('div');
    name.className = 'client-name';
    name.textContent = c.display_name;
    head.appendChild(name);
    const status = document.createElement('div');
    status.className = 'status';
    status.textContent = statusText(item);
    if (item.installed && autoCapable(item)) status.classList.add('ok');
    else if (item.installed) status.classList.add('warn');
    else status.classList.add('bad');
    head.appendChild(status);
    if (item.installed && item.version && item.version_match === 'different') {
      const warn = document.createElement('span');
      warn.className = 'version-warn';
      warn.textContent = '版本未验证';
      const versions = ((c.verified_versions && c.verified_versions.length) ? c.verified_versions : (c.verified_version ? [c.verified_version] : []))
        .map((v) => `v${v}`);
      const verifiedText = versions.length ? versions.join(' / ') : '未知';
      warn.title = `已验证版本 ${verifiedText}，当前版本 v${item.version}；版本不一致时配置结果可能不同，如遇异常请反馈`;
      head.appendChild(warn);
    }
    card.appendChild(head);

    const meta = document.createElement('div');
    meta.className = 'client-meta';
    const metaText = document.createElement('span');
    metaText.className = 'meta-text';
    const parts = [];
    const reasons = (item.reasons || []).join('；');
    let mainText;
    if (!item.installed) {
      mainText = '未检测到安装';
    } else if (item.support !== 'A' && !item.ui_automation_ready) {
      mainText = reasons || '需要手动配置';
    } else if (item.status === 'config_unreadable') {
      mainText = reasons || '配置文件无法读取';
    } else {
      if (item.version) parts.push(`v${item.version}`);
      if (item.running) parts.push('运行中');
      if (item.ui_automation_ready) parts.push('页面自动化');
      if (item.config_dir) parts.push(item.config_dir);
      mainText = parts.join(' · ') || '未检测到配置目录';
      if (item.status === 'config_pending') mainText += ' · Key 尚未验证';
    }
    metaText.textContent = mainText;
    meta.appendChild(metaText);
    meta.title = [mainText, reasons].filter(Boolean).join('\n');
    if (c.exe_names && c.exe_names.length) {
      const locate = document.createElement('button');
      locate.type = 'button';
      locate.className = 'meta-link';
      locate.textContent = item.installed ? '切换程序' : '定位程序';
      locate.title = item.installed
        ? '重新选择该客户端的可执行文件（多版本并存或安装在其他目录时使用）'
        : '手动选择该客户端的可执行文件（安装在其他目录时使用）';
      locate.onclick = async (e) => {
        e.stopPropagation();
        let picked;
        try {
          picked = await App.LocateClient(c.id);
        } catch (err) {
          alert('定位失败：' + (err && err.message ? err.message : String(err)));
          return;
        }
        if (picked) await scan({ preserveSelection: true });
      };
      meta.appendChild(locate);
    }
    if (item.installed && item.support !== 'A' && (c.guide || []).length) {
      const guide = document.createElement('button');
      guide.type = 'button';
      guide.className = 'meta-link guide-link';
      guide.textContent = '配置引导';
      guide.title = '查看该客户端的手动配置步骤';
      guide.onclick = (e) => {
        e.stopPropagation();
        openGuideModal(c);
      };
      meta.appendChild(guide);
    }
    if (c.manual_doc) {
      const doc = document.createElement('button');
      doc.type = 'button';
      doc.className = 'meta-link';
      doc.textContent = '说明';
      doc.title = '打开官方说明';
      doc.onclick = (e) => {
        e.stopPropagation();
        openExternalURL(c.manual_doc);
      };
      meta.appendChild(doc);
    }
    card.appendChild(meta);
    if (writable && selected.has(c.id) && keyMode === 'independent') {
      const state = clientStateOf(c.id);
      const field = document.createElement('div');
      field.className = 'field';
      const label = document.createElement('label');
      label.textContent = '密钥（API Key）';
      field.appendChild(label);
      const row = document.createElement('div');
      row.className = 'key-row';
      const input = document.createElement('input');
      input.type = 'password';
      input.placeholder = 'sk-...';
      input.value = state.key;
      input.autocomplete = 'off';
      input.oninput = () => { state.key = input.value.trim(); updatePreview(); };
      row.appendChild(input);
      const btn = document.createElement('button');
      btn.textContent = '验证 Key';
      btn.onclick = async () => {
        if (!state.key) return alert('请输入 Key');
        if (!(await ensureEndpoint())) return;
        let res;
        try {
          res = await App.ListModels(state.key);
        } catch (err) {
          return alert('验证失败：' + (err && err.message ? err.message : String(err)));
        }
        state.models = res.models || [];
        state.selected = state.selected.filter((m) => state.models.includes(m));
        if (c.id === 'workbuddy') {
          const configured = await loadWorkbuddyConfigured(state.models);
          if (!state.selected.length) state.selected = configured;
        }
        if (!state.selected.length && state.models.length) state.selected = [state.models[0]];
        renderClients();
        updatePreview();
      };
      row.appendChild(btn);
      field.appendChild(row);
      card.appendChild(field);
      if (state.models.length) {
        const pickCtx = clientPickContext(c.id);
        const modelBox = document.createElement('div');
        modelBox.className = 'model-list';
        modelBox.appendChild(buildModelPicker(state.models, state.selected, (picked) => {
          state.selected = picked;
          renderClients();
          updatePreview();
        }, {
          workbuddyAdvanced: c.id === 'workbuddy',
          single: pickCtx.single,
          sub: pickCtx.sub,
          hint: pickCtx.hint,
        }));
        card.appendChild(modelBox);
      }
    }
    box.appendChild(card);
  });
}

function statusText(item) {
  if (!item.installed) return '未安装';
  if (item.ui_automation_ready) return '可页面自动化';
  if (item.support !== 'A') return '需要手动配置';
  if (item.status === 'config_unreadable') return '配置异常';
  if (item.status === 'config_pending') return '已有配置待验证';
  return '可自动配置';
}

function setModelStatus(text, kind = '') {
  const el = document.getElementById('modelStatus');
  el.textContent = text || '';
  el.className = 'model-status' + (kind ? ' ' + kind : '') + (text ? '' : ' hidden');
}

function resetSharedModels() {
  sharedKey = '';
  sharedModels = [];
  sharedSelected = [];
  sharedSelectionTouched = false;
  renderSharedModelPicker();
}

function invalidateSharedModels() {
  if (!sharedKey && !sharedModels.length && !sharedSelected.length) return;
  resetSharedModels();
  setModelStatus('地址或 Key 已变更，请重新点击「验证并获取模型」。', 'hint');
  updatePreview();
}

async function loadSharedModels() {
  if (!(await ensureEndpoint())) return;
  const btn = document.getElementById('loadModels');
  const input = document.getElementById('sharedKeyInput');
  const key = input.value.trim();
  if (!key) return alert('请先输入 API Key');
  btn.disabled = true;
  btn.textContent = '验证中…';
  let res;
  try {
    res = await App.ListModels(key);
  } catch (err) {
    resetSharedModels();
    setModelStatus('验证失败：' + errorText(err), 'error');
    updatePreview();
    return;
  } finally {
    btn.disabled = false;
    btn.textContent = '验证并获取模型';
  }
  const models = res.models || [];
  if (!models.length) {
    resetSharedModels();
    setModelStatus('该 Key 没有可用模型。', 'error');
    updatePreview();
    return;
  }
  sharedKey = key;
  sharedModels = models;
  sharedSelected = sharedSelected.filter((m) => sharedModels.includes(m));
  if (selected.has('workbuddy')) {
    const configured = await loadWorkbuddyConfigured(sharedModels);
    if (!sharedSelected.length) sharedSelected = configured;
  }
  if (!sharedSelected.length) sharedSelected = [sharedModels[0]];
  renderSharedModelPicker();
  setModelStatus(`验证成功，获取到 ${sharedModels.length} 个模型。`, 'ok');
  updatePreview();
  const initialSelected = sharedSelected.slice();
  const pHint = sharedPickContext();
  openModelPicker({
    title: '选择模型',
    models: sharedModels,
    selected: sharedSelected,
    workbuddyAdvanced: selected.has('workbuddy'),
    single: pHint.single,
    sub: pHint.sub,
    hint: pHint.hint,
    onDone: (picked) => {
      if (!sameSelection(picked, initialSelected)) sharedSelectionTouched = true;
      sharedSelected = picked;
      renderSharedModelPicker();
      updatePreview();
    },
  });
}

function sameSelection(a, b) {
  return a.length === b.length && a.every((item, index) => item === b[index]);
}

function renderSharedModelPicker() {
  const box = document.getElementById('modelList');
  box.innerHTML = '';
  if (!sharedModels.length) return;
  const ctx = sharedPickContext();
  box.appendChild(buildModelPicker(sharedModels, sharedSelected, (picked) => {
    if (!sameSelection(picked, sharedSelected)) sharedSelectionTouched = true;
    sharedSelected = picked;
    renderSharedModelPicker();
    updatePreview();
  }, {
    workbuddyAdvanced: () => selected.has('workbuddy'),
    single: ctx.single,
    sub: ctx.sub,
    hint: ctx.hint,
  }));
}

async function syncWorkbuddySelection() {
  if (keyMode !== 'shared' || !sharedKey || !sharedModels.length) return;
  if (!selected.has('workbuddy')) return;
  const configured = await loadWorkbuddyConfigured(sharedModels);
  if (!sharedSelectionTouched && configured.length) sharedSelected = configured.slice();
  renderSharedModelPicker();
  updatePreview();
}

function updateIndependentHint() {
  const el = document.getElementById('independentHint');
  if (!el) return;
  el.classList.toggle('hidden', keyMode !== 'independent');
  if (keyMode !== 'independent') return;
  el.textContent = selected.size
    ? `选完客户端后，在「选择客户端」的卡片内分别填写 Key 并验证（已勾选 ${selected.size} 个客户端，请在对应卡片内填写 Key）。`
    : '选完客户端后，在「选择客户端」的卡片内分别填写 Key 并验证（还没有勾选客户端，请先点击下方要配置的客户端，卡片内会出现 Key 输入框）。';
}

function writtenModelIDs(clientId, list) {
  return MULTI_MODEL_CLIENTS.has(clientId) ? list : list.slice(0, 1);
}

function updatePreview() {
  updateIndependentHint();
  const preview = document.getElementById('preview');
  if (!selected.size) {
    preview.textContent = keyMode === 'independent'
      ? '请先在「选择客户端」中勾选要配置的客户端（点击客户端卡片后会显示 Key 输入框，再分别填写 Key）。'
      : '请先在「选择客户端」中勾选要配置的客户端。';
    return;
  }
  const ids = [...selected];
  const names = ids.map(clientName);
  if (keyMode === 'shared') {
    const ms = sharedSelected;
    if (!ms.length) {
      preview.textContent = `将配置：${names.join('、')}。请先在「接入地址与 Key」中验证 Key 并选择模型。`;
      return;
    }
    const first = ms[0];
    const single = ids.filter((id) => !MULTI_MODEL_CLIENTS.has(id)).map(clientName);
    const multi = ids.filter((id) => MULTI_MODEL_CLIENTS.has(id)).map(clientName);
    if (single.length && !multi.length) {
      preview.textContent = `将配置：${names.join('、')}（${first}）。`;
      return;
    }
    if (single.length && multi.length) {
      preview.textContent = `将配置：${names.join('、')}。${multi.join('、')}写入全部所选模型（${ms.join('、')}）；${single.join('、')}仅写入首选模型 ${first}。`;
      return;
    }
    preview.textContent = `将配置：${names.join('、')}（${ms.join('、')}）。`
      + (ms.length > 1 ? `${multi.join('、')}写入全部模型。` : '');
    return;
  }
  const missing = ids.filter((id) => !(clientState[id] && clientState[id].selected.length));
  if (missing.length) {
    preview.textContent = `请为 ${missing.map(clientName).join('、')} 输入 Key 并选择模型。`;
    return;
  }
  const details = ids.map((id) => {
    const list = clientState[id].selected;
    const shown = writtenModelIDs(id, list);
    return `${clientName(id)}（${shown.join('、')}）`;
  });
  const trimmed = ids.some((id) => {
    const list = clientState[id].selected;
    return !MULTI_MODEL_CLIENTS.has(id) && list.length > 1;
  });
  preview.textContent = `将配置：${details.join('、')}。` + (trimmed ? '单模型客户端仅写入首选模型。' : '');
}

async function configure() {
  if (configuring) return;
  if (!selected.size) return alert('请选择要配置的客户端');
  const btn = document.getElementById('configure');
  const testBtn = document.getElementById('testModel');
  configuring = true;
  btn.disabled = true;
  btn.textContent = '正在配置…';
  if (testBtn) testBtn.disabled = true;
  let results = [];
  let attempted = false;
  try {
    if (!(await ensureEndpoint())) return;
    const requests = [];
    if (keyMode === 'shared') {
      if (!sharedKey || !sharedSelected.length) return alert('请先点击「验证并获取模型」并选择模型');
      [...selected].forEach((id) => {
        const modelIDs = writtenModelIDs(id, sharedSelected);
        requests.push({
          client_id: id,
          model_id: modelIDs[0],
          model_ids: modelIDs,
          api_key: sharedKey,
          ...workbuddyExtraOptions(id, modelIDs),
        });
      });
    } else {
      for (const id of selected) {
        const state = clientState[id] || {};
        if (!state.key) return alert(`请为 ${clientName(id)} 输入 Key`);
        if (!state.selected || !state.selected.length) return alert(`请为 ${clientName(id)} 选择模型`);
        const modelIDs = writtenModelIDs(id, state.selected);
        requests.push({
          client_id: id,
          model_id: modelIDs[0],
          model_ids: modelIDs,
          api_key: state.key,
          ...workbuddyExtraOptions(id, modelIDs),
        });
      }
    }
    attempted = true;
    try {
      const res = await App.Configure(requests);
      results = res.results || [];
    } catch (err) {
      results = [{ display_name: '配置', status: 'failed', reason: errorText(err) }];
    }
  } finally {
    if (attempted) {
      try {
        await scan({ preserveSelection: true });
      } catch (err) {
        // Keep the configure results even if the follow-up scan fails.
      }
      renderResults(results);
    }
    configuring = false;
    btn.disabled = false;
    btn.textContent = '开始配置';
    if (testBtn) testBtn.disabled = false;
  }
}

async function testSharedModel() {
  if (testingModel) return;
  if (keyMode !== 'shared') return alert('独立 Key 模式下请在对应客户端卡片点击「验证 Key」完成校验');
  if (!sharedKey || !sharedSelected.length) return alert('请先验证 Key 并选择模型');
  const btn = document.getElementById('testModel');
  testingModel = true;
  btn.disabled = true;
  const failed = [];
  const ctx = sharedPickContext();
  const toTest = ctx.single ? sharedSelected.slice(0, 1) : sharedSelected;
  try {
    if (!(await ensureEndpoint())) return;
    for (const m of toTest) {
      try {
        await App.TestModel(sharedKey, m);
      } catch (err) {
        failed.push(`${m}：${err && err.message ? err.message : String(err)}`);
      }
    }
  } finally {
    testingModel = false;
    btn.disabled = false;
  }
  if (failed.length) return alert('部分模型测试失败：\n' + failed.join('\n'));
  alert(`测试通过（${toTest.length} 个模型）`);
}

function renderResults(results) {
  const box = document.getElementById('results');
  box.innerHTML = '';
  if (!results.length) {
    const empty = document.createElement('div');
    empty.className = 'results-empty';
    empty.textContent = '暂无结果';
    box.appendChild(empty);
    return;
  }
  results.forEach((r) => {
    const div = document.createElement('div');
    div.className = 'result ' + (r.status === 'configured' ? 'ok' : r.status === 'failed' ? 'bad' : 'warn');
    const title = document.createElement('div');
    title.className = 'title';
    title.textContent = `${r.display_name}：${resultText(r.status)}`;
    div.appendChild(title);
    if (r.reason) {
      div.title = r.reason;
      const reason = document.createElement('div');
      reason.className = 'reason';
      reason.textContent = r.reason;
      div.appendChild(reason);
    }
    box.appendChild(div);
  });
}

function resultText(status) {
  if (status === 'configured') return '成功';
  if (status === 'skipped') return '跳过';
  if (status === 'pending') return '待确认';
  return '失败';
}

let backupGroups = [];
let backupBusy = false;
let backupConfirm = null;
let backupUndo = null;
let backupAutoBackups = {};

function openBackupModal() {
  document.getElementById('backupModal').classList.remove('hidden');
  backupGroups = [];
  backupBusy = false;
  backupConfirm = null;
  backupUndo = null;
  backupAutoBackups = {};
  setBackupStatus('', '');
  renderBackupUndo();
  loadBackups();
}

function closeBackupModal() {
  document.getElementById('backupModal').classList.add('hidden');
}

function setBackupStatus(text, kind) {
  const status = document.getElementById('backupStatus');
  status.textContent = text;
  status.title = '';
  status.className = 'update-status' + (kind ? ' ' + kind : '');
}

function renderBackupUndo() {
  const box = document.getElementById('backupUndo');
  box.innerHTML = '';
  if (!backupUndo) {
    box.classList.add('hidden');
    return;
  }
  box.classList.remove('hidden');
  const text = document.createElement('span');
  text.className = 'backup-undo-text';
  text.textContent = `已恢复 ${backupUndo.displayName} 在 ${backupUndo.time} 的备份，当前配置已自动备份`;
  box.appendChild(text);
  const btn = document.createElement('button');
  btn.type = 'button';
  btn.className = 'backup-undo-btn';
  btn.textContent = backupBusy ? '正在撤销…' : '撤销本次恢复';
  btn.disabled = backupBusy;
  btn.onclick = undoBackupRestore;
  box.appendChild(btn);
}

function relativeBackupTime(ts) {
  if (!ts) return '';
  const diff = Date.now() - ts;
  if (diff < 0) return '刚刚';
  if (diff < 60000) return '刚刚';
  const minutes = Math.floor(diff / 60000);
  if (minutes < 60) return `${minutes} 分钟前`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} 小时前`;
  const days = Math.floor(hours / 24);
  if (days < 30) return `${days} 天前`;
  return '';
}

function formatBackupSize(bytes) {
  if (bytes === undefined || bytes === null) return '';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

function backupPlaceholder(text) {
  const empty = document.createElement('div');
  empty.className = 'backup-empty';
  empty.textContent = text;
  return empty;
}

async function loadBackups() {
  const body = document.getElementById('backupBody');
  body.innerHTML = '';
  body.appendChild(backupPlaceholder('正在读取备份…'));
  if (!App || !App.ListBackups) {
    body.innerHTML = '';
    body.appendChild(backupPlaceholder('当前版本不支持备份回滚'));
    return;
  }
  let groups;
  try {
    groups = await App.ListBackups();
  } catch (err) {
    body.innerHTML = '';
    body.appendChild(backupPlaceholder('加载失败：' + errorText(err)));
    return;
  }
  backupGroups = groups || [];
  renderBackupGroups();
}

function renderBackupGroups() {
  const body = document.getElementById('backupBody');
  const scrollTop = body.scrollTop;
  body.innerHTML = '';
  if (!backupGroups.length) {
    const empty = document.createElement('div');
    empty.className = 'backup-empty';
    const line1 = document.createElement('div');
    line1.textContent = '暂无可用备份';
    const line2 = document.createElement('div');
    line2.className = 'backup-empty-sub';
    line2.textContent = '配置客户端或恢复备份前会自动创建备份';
    empty.appendChild(line1);
    empty.appendChild(line2);
    body.appendChild(empty);
    return;
  }
  backupGroups.forEach((group) => {
    const section = document.createElement('div');
    section.className = 'backup-group';

    const head = document.createElement('div');
    head.className = 'backup-client';
    const info = document.createElement('div');
    info.className = 'backup-client-info';
    const nameRow = document.createElement('div');
    nameRow.className = 'backup-client-name-row';
    const name = document.createElement('span');
    name.className = 'backup-client-name';
    name.textContent = group.display_name;
    nameRow.appendChild(name);
    if (group.running && group.requires_close) {
      const running = document.createElement('span');
      running.className = 'backup-tag warn';
      running.textContent = '运行中，关闭后可恢复';
      nameRow.appendChild(running);
    }
    info.appendChild(nameRow);
    if (group.config_path) {
      const path = document.createElement('div');
      path.className = 'backup-path';
      path.textContent = group.config_path;
      path.title = group.config_path;
      info.appendChild(path);
    }
    head.appendChild(info);
    section.appendChild(head);

    (group.backups || []).forEach((item, index) => {
      const section2 = document.createElement('div');
      section2.className = 'backup-item';
      if (backupConfirm && backupConfirm.clientId === group.client_id && backupConfirm.name === item.name) {
        section2.appendChild(renderBackupConfirm(group, item));
      } else {
        section2.appendChild(renderBackupRow(group, item, index === 0));
      }
      section.appendChild(section2);
    });
    body.appendChild(section);
  });
  body.scrollTop = scrollTop;
}

function renderBackupRow(group, item, isLatest) {
  const row = document.createElement('div');
  row.className = 'backup-row';

  const main = document.createElement('div');
  main.className = 'backup-row-main';

  const timeLine = document.createElement('div');
  timeLine.className = 'backup-time-line';
  const time = document.createElement('span');
  time.className = 'backup-time';
  time.textContent = item.time;
  time.title = item.name;
  timeLine.appendChild(time);
  const rel = relativeBackupTime(item.timestamp);
  if (rel) {
    const relEl = document.createElement('span');
    relEl.className = 'backup-rel';
    relEl.textContent = rel;
    timeLine.appendChild(relEl);
  }
  main.appendChild(timeLine);

  const meta = document.createElement('div');
  meta.className = 'backup-meta';
  if (isLatest) {
    const latest = document.createElement('span');
    latest.className = 'backup-tag latest';
    latest.textContent = '最新';
    meta.appendChild(latest);
  }
  if (backupAutoBackups[group.client_id] === item.name) {
    const auto = document.createElement('span');
    auto.className = 'backup-tag';
    auto.textContent = '回滚前自动备份';
    meta.appendChild(auto);
  }
  const size = formatBackupSize(item.size);
  if (size) {
    const sizeEl = document.createElement('span');
    sizeEl.className = 'backup-size';
    sizeEl.textContent = size;
    meta.appendChild(sizeEl);
  }
  if (meta.childNodes.length) main.appendChild(meta);
  row.appendChild(main);

  const actions = document.createElement('div');
  actions.className = 'backup-actions';
  const btn = document.createElement('button');
  btn.type = 'button';
  btn.textContent = '恢复';
  const blocked = isBackupRestoreBlocked(group);
  btn.disabled = backupBusy || blocked;
  if (blocked) btn.title = '客户端正在运行，请先关闭后恢复';
  btn.onclick = () => {
    backupConfirm = { clientId: group.client_id, name: item.name };
    renderBackupGroups();
  };
  actions.appendChild(btn);
  row.appendChild(actions);
  return row;
}

function renderBackupConfirm(group, item) {
  const confirm = document.createElement('div');
  confirm.className = 'backup-confirm';
  const text = document.createElement('div');
  text.className = 'backup-confirm-text';
  text.textContent = `将当前配置覆盖为 ${item.time} 的备份；覆盖前会先自动备份当前配置，可撤销。`;
  confirm.appendChild(text);
  const actions = document.createElement('div');
  actions.className = 'backup-confirm-actions';
  const cancel = document.createElement('button');
  cancel.type = 'button';
  cancel.className = 'ghost';
  cancel.textContent = '取消';
  cancel.disabled = backupBusy;
  cancel.onclick = () => {
    backupConfirm = null;
    renderBackupGroups();
  };
  const ok = document.createElement('button');
  ok.type = 'button';
  ok.className = 'primary';
  ok.textContent = backupBusy ? '正在恢复…' : '确认恢复';
  ok.disabled = backupBusy || isBackupRestoreBlocked(group);
  ok.onclick = () => restoreBackup(group, item);
  actions.appendChild(cancel);
  actions.appendChild(ok);
  confirm.appendChild(actions);
  return confirm;
}

function isBackupRestoreBlocked(group) {
  return !!(group.running && group.requires_close);
}

async function restoreBackup(group, item) {
  if (backupBusy) return;
  backupBusy = true;
  backupConfirm = { clientId: group.client_id, name: item.name };
  renderBackupGroups();
  setBackupStatus('正在恢复备份…', '');
  try {
    const res = await App.RestoreBackup(group.client_id, item.name);
    if (res && res.current_backup) {
      backupAutoBackups[group.client_id] = res.current_backup;
      backupUndo = {
        clientId: group.client_id,
        displayName: group.display_name,
        time: item.time,
        currentBackup: res.current_backup,
      };
    } else {
      backupUndo = null;
    }
    backupConfirm = null;
    backupBusy = false;
    setBackupStatus(`已恢复 ${group.display_name} 在 ${item.time} 的备份；请重新打开客户端后生效`, 'ok');
    renderBackupUndo();
    await loadBackups();
  } catch (err) {
    backupBusy = false;
    backupConfirm = null;
    setBackupStatus('恢复失败：' + errorText(err), 'bad');
    renderBackupGroups();
  }
}

async function undoBackupRestore() {
  if (backupBusy || !backupUndo) return;
  const target = backupUndo;
  backupBusy = true;
  renderBackupUndo();
  setBackupStatus('正在撤销恢复…', '');
  try {
    const res = await App.RestoreBackup(target.clientId, target.currentBackup);
    if (res && res.current_backup) {
      backupAutoBackups[target.clientId] = res.current_backup;
    }
    backupUndo = null;
    backupBusy = false;
    setBackupStatus(`已撤销恢复，${target.displayName} 的配置已回到恢复前状态`, 'ok');
    renderBackupUndo();
    await loadBackups();
  } catch (err) {
    backupBusy = false;
    setBackupStatus('撤销失败：' + errorText(err), 'bad');
    renderBackupUndo();
    renderBackupGroups();
  }
}
