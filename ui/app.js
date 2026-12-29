// Wails 以结构体所在包的包名为命名空间；App 定义在 internal/app 包，
// 因此应为 window.go.app.App（兼容结构体位于 main 包的构建方式）。
const App = (window.go && (window.go.app?.App || window.go.main?.App)) || null;
// Clients whose config contract holds a list of models; every other writable
// client only receives the default (first selected) model.
const MULTI_MODEL_CLIENTS = new Set(['workbuddy', 'continue']);
let clients = [];
let selected = new Set();
let keyMode = 'shared';
let sharedKey = '';
let sharedModels = [];
let sharedSelected = [];
let clientState = {};
let currentEndpoint = '';
let modalState = null;
let updateInfo = null;
let manualUpdateURL = '';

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
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    if (modalState) closeModelPicker();
    if (!document.getElementById('backupModal').classList.contains('hidden')) closeBackupModal();
    if (!document.getElementById('updateModal').classList.contains('hidden')) closeUpdateModal();
  });
  document.querySelectorAll('input[name="keyMode"]').forEach((el) => {
    el.onchange = () => {
      keyMode = el.value;
      document.getElementById('sharedKey').classList.toggle('hidden', keyMode !== 'shared');
      clientState = {};
      renderClients();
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
    currentEndpoint = (await App.CurrentEndpoint()) || '';
  } catch (err) {
    currentEndpoint = '';
  }
  document.getElementById('baseUrlInput').value = currentEndpoint;
  await scan();
  checkUpdate(true);
});

function errorText(err) {
  return err && err.message ? err.message : String(err);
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
    if (!silent) showUpdateModal({ kind: 'latest', current: info?.current || '', latest: info?.latest || '' });
    return;
  }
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

async function openReleasePage() {
  if (!manualUpdateURL) return;
  if (!App || !App.OpenURL) {
    alert('当前版本不支持打开外部链接，请手动访问：' + manualUpdateURL);
    return;
  }
  try {
    await App.OpenURL(manualUpdateURL);
  } catch (err) {
    alert('打开链接失败：' + errorText(err));
  }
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
    alert('Base URL 无效：' + (err && err.message ? err.message : String(err)));
    return null;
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
        .filter((item) => item.support === 'A' && item.installed && item.status !== 'config_unreadable')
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

function modelSummary(list, placeholder) {
  if (!list.length) return placeholder || '尚未选择模型';
  if (list.length === 1) return list[0];
  return `${list[0]}（默认） +${list.length - 1} 个`;
}

function buildModelPicker(models, selectedList, onPick) {
  const row = document.createElement('div');
  row.className = 'model-picker' + (selectedList.length ? ' has-value' : '');
  const summary = document.createElement('span');
  summary.className = 'model-summary';
  summary.textContent = modelSummary(selectedList);
  summary.title = selectedList.join('、');
  row.appendChild(summary);
  const btn = document.createElement('button');
  btn.type = 'button';
  btn.textContent = '选择模型';
  btn.onclick = (e) => {
    e.stopPropagation();
    openModelPicker({
      title: '选择模型',
      models,
      selected: selectedList,
      onDone: onPick,
    });
  };
  row.appendChild(btn);
  return row;
}

function openModelPicker({ title, models, selected: current, onDone }) {
  modalState = { models, selected: current.slice(), onDone };
  document.getElementById('modalTitle').textContent = title;
  document.getElementById('modalSearch').value = '';
  renderModalList();
  document.getElementById('modelModal').classList.remove('hidden');
  document.getElementById('modalSearch').focus();
}

function closeModelPicker() {
  modalState = null;
  document.getElementById('modelModal').classList.add('hidden');
}

function renderModalList() {
  const box = document.getElementById('modalList');
  const scrollTop = box.scrollTop;
  box.innerHTML = '';
  if (!modalState) return;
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
    const opt = document.createElement('label');
    opt.className = 'modal-option' + (checked ? ' checked' : '');
    const cb = document.createElement('input');
    cb.type = 'checkbox';
    cb.checked = checked;
    cb.onchange = () => {
      const cur = modalState.selected.indexOf(m);
      if (cb.checked) {
        if (cur < 0) modalState.selected.push(m);
      } else if (cur >= 0) {
        modalState.selected.splice(cur, 1);
      }
      renderModalList();
    };
    opt.appendChild(cb);
    const name = document.createElement('span');
    name.className = 'opt-name';
    name.textContent = m;
    name.title = m;
    opt.appendChild(name);
    if (idx === 0) {
      const badge = document.createElement('span');
      badge.className = 'badge-default';
      badge.textContent = '默认';
      opt.appendChild(badge);
    }
    box.appendChild(opt);
  });
  box.scrollTop = scrollTop;
  const count = document.getElementById('modalCount');
  const n = modalState.selected.length;
  count.textContent = n
    ? `已选 ${n} 个，默认：${modalState.selected[0]}`
    : '尚未选择模型';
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
    const writable = item.support === 'A' && item.installed && item.status !== 'config_unreadable';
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
        updatePreview();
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
        updatePreview();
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
    if (item.installed && item.support === 'A') status.classList.add('ok');
    else if (item.installed) status.classList.add('warn');
    else status.classList.add('bad');
    head.appendChild(status);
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
    } else if (item.support !== 'A') {
      mainText = reasons || '需要手动配置';
    } else if (item.status === 'config_unreadable') {
      mainText = reasons || '配置文件无法读取';
    } else {
      if (item.version) parts.push(`v${item.version}`);
      if (item.running) parts.push('运行中');
      if (item.config_dir) parts.push(item.config_dir);
      mainText = parts.join(' · ') || '未检测到配置目录';
      if (item.status === 'config_pending') mainText += ' · Key 尚未验证';
    }
    metaText.textContent = mainText;
    meta.appendChild(metaText);
    meta.title = [mainText, reasons].filter(Boolean).join('\n');
    if (!item.installed && c.exe_names && c.exe_names.length) {
      const locate = document.createElement('button');
      locate.type = 'button';
      locate.className = 'meta-link';
      locate.textContent = '定位程序';
      locate.title = '手动选择该客户端的可执行文件（安装在其他目录时使用）';
      locate.onclick = async (e) => {
        e.stopPropagation();
        let picked;
        try {
          picked = await App.LocateClient(c.id);
        } catch (err) {
          alert('定位失败：' + (err && err.message ? err.message : String(err)));
          return;
        }
        if (picked) await scan();
      };
      meta.appendChild(locate);
    }
    if (c.manual_doc) {
      const a = document.createElement('a');
      a.href = c.manual_doc;
      a.textContent = '说明';
      a.title = '查看官方说明';
      a.target = '_blank';
      a.onclick = (e) => e.stopPropagation();
      meta.appendChild(a);
    }
    card.appendChild(meta);
    if (writable && selected.has(c.id) && keyMode === 'independent') {
      const state = clientStateOf(c.id);
      const field = document.createElement('div');
      field.className = 'field';
      const label = document.createElement('label');
      label.textContent = 'API Key';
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
        if (!state.selected.length && state.models.length) state.selected = [state.models[0]];
        renderClients();
        updatePreview();
      };
      row.appendChild(btn);
      field.appendChild(row);
      card.appendChild(field);
      if (state.models.length) {
        const modelBox = document.createElement('div');
        modelBox.className = 'model-list';
        modelBox.appendChild(buildModelPicker(state.models, state.selected, (picked) => {
          state.selected = picked;
          renderClients();
          updatePreview();
        }));
        card.appendChild(modelBox);
      }
    }
    box.appendChild(card);
  });
}

function statusText(item) {
  if (!item.installed) return '未安装';
  if (item.support !== 'A') return '需要手动配置';
  if (item.status === 'config_unreadable') return '配置异常';
  if (item.status === 'config_pending') return '已有配置待验证';
  return '可自动配置';
}

async function loadSharedModels() {
  if (!(await ensureEndpoint())) return;
  const input = document.getElementById('sharedKeyInput');
  sharedKey = input.value.trim();
  if (!sharedKey) return alert('请先输入 API Key');
  let res;
  try {
    res = await App.ListModels(sharedKey);
  } catch (err) {
    return alert('验证失败：' + (err && err.message ? err.message : String(err)));
  }
  sharedModels = res.models || [];
  if (!sharedModels.length) return alert('该 Key 没有可用模型');
  sharedSelected = sharedSelected.filter((m) => sharedModels.includes(m));
  if (!sharedSelected.length) sharedSelected = [sharedModels[0]];
  renderSharedModelPicker();
  updatePreview();
}

function renderSharedModelPicker() {
  const box = document.getElementById('modelList');
  box.innerHTML = '';
  if (!sharedModels.length) return;
  box.appendChild(buildModelPicker(sharedModels, sharedSelected, (picked) => {
    sharedSelected = picked;
    renderSharedModelPicker();
    updatePreview();
  }));
}

function updatePreview() {
  const preview = document.getElementById('preview');
  if (!selected.size) {
    preview.textContent = '请先选择客户端。';
    return;
  }
  const ids = [...selected];
  const names = ids.map(clientName);
  if (keyMode === 'shared') {
    const ms = sharedSelected;
    if (!ms.length) {
      preview.textContent = `将配置：${names.join('、')}。请先选择模型。`;
      return;
    }
    const sentences = [`将配置：${names.join('、')}（${ms.join('、')}）。`];
    if (ms.length > 1) {
      const multi = ids.filter((id) => MULTI_MODEL_CLIENTS.has(id)).map(clientName);
      const single = ids.filter((id) => !MULTI_MODEL_CLIENTS.has(id)).map(clientName);
      if (multi.length) sentences.push(`${multi.join('、')}写入全部模型。`);
      if (single.length) sentences.push(`${single.join('、')}仅写入默认模型 ${ms[0]}。`);
    }
    preview.textContent = sentences.join('');
  } else {
    const missing = ids.filter((id) => !(clientState[id] && clientState[id].selected.length));
    if (missing.length) {
      preview.textContent = `请为 ${missing.map(clientName).join('、')} 输入 Key 并选择模型。`;
      return;
    }
    const details = ids.map((id) => {
      const list = clientState[id].selected;
      const shown = MULTI_MODEL_CLIENTS.has(id) ? list : list.slice(0, 1);
      return `${clientName(id)}（${shown.join('、')}）`;
    });
    const trimmed = ids.some((id) => !MULTI_MODEL_CLIENTS.has(id) && clientState[id].selected.length > 1);
    preview.textContent = `将配置：${details.join('、')}。` + (trimmed ? '单模型客户端仅写入第一个模型。' : '');
  }
}

async function configure() {
  if (!selected.size) return alert('请选择要配置的客户端');
  if (!(await ensureEndpoint())) return;
  const requests = [];
  if (keyMode === 'shared') {
    if (!sharedKey) return alert('请输入 API Key');
    if (!sharedSelected.length) return alert('请先获取模型并选择模型');
    [...selected].forEach((id) =>
      requests.push({
        client_id: id,
        model_id: sharedSelected[0],
        model_ids: sharedSelected,
        api_key: sharedKey,
      })
    );
  } else {
    for (const id of selected) {
      const state = clientState[id] || {};
      if (!state.key) return alert(`请为 ${clientName(id)} 输入 Key`);
      if (!state.selected || !state.selected.length) return alert(`请为 ${clientName(id)} 选择模型`);
      requests.push({
        client_id: id,
        model_id: state.selected[0],
        model_ids: state.selected,
        api_key: state.key,
      });
    }
  }
  const res = await App.Configure(requests);
  renderResults(res.results || []);
}

async function testSharedModel() {
  if (!sharedKey || !sharedSelected.length) return alert('请先验证 Key 并选择模型');
  if (!(await ensureEndpoint())) return;
  const failed = [];
  for (const m of sharedSelected) {
    try {
      await App.TestModel(sharedKey, m);
    } catch (err) {
      failed.push(`${m}：${err && err.message ? err.message : String(err)}`);
    }
  }
  if (failed.length) return alert('部分模型测试失败：\n' + failed.join('\n'));
  alert(`测试通过（${sharedSelected.length} 个模型）`);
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
    if (r.reason) div.title = r.reason;
    box.appendChild(div);
  });
}

function resultText(status) {
  if (status === 'configured') return '成功';
  if (status === 'skipped') return '跳过';
  if (status === 'pending') return '待确认';
  return '失败';
}

function openBackupModal() {
  document.getElementById('backupModal').classList.remove('hidden');
  const status = document.getElementById('backupStatus');
  status.textContent = '';
  status.title = '';
  status.className = 'update-status';
  loadBackups();
}

function closeBackupModal() {
  document.getElementById('backupModal').classList.add('hidden');
}

async function loadBackups() {
  const body = document.getElementById('backupBody');
  body.innerHTML = '';
  if (!App || !App.ListBackups) {
    const empty = document.createElement('div');
    empty.className = 'backup-empty';
    empty.textContent = '当前版本不支持备份回滚';
    body.appendChild(empty);
    return;
  }
  let groups;
  try {
    groups = await App.ListBackups();
  } catch (err) {
    const empty = document.createElement('div');
    empty.className = 'backup-empty';
    empty.textContent = '加载失败';
    empty.title = errorText(err);
    body.appendChild(empty);
    return;
  }
  if (!groups || !groups.length) {
    const empty = document.createElement('div');
    empty.className = 'backup-empty';
    empty.textContent = '暂无备份';
    body.appendChild(empty);
    return;
  }
  groups.forEach((group) => {
    const section = document.createElement('div');
    section.className = 'backup-group';
    const head = document.createElement('div');
    head.className = 'backup-client';
    head.textContent = group.display_name;
    section.appendChild(head);
    (group.backups || []).forEach((item) => {
      const row = document.createElement('div');
      row.className = 'backup-row';
      const time = document.createElement('span');
      time.className = 'backup-time';
      time.textContent = item.time;
      time.title = item.name;
      row.appendChild(time);
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.textContent = '恢复';
      btn.onclick = async () => {
        btn.disabled = true;
        const status = document.getElementById('backupStatus');
        status.textContent = '';
        status.title = '';
        status.className = 'update-status';
        try {
          await App.RestoreBackup(group.client_id, item.name);
          status.textContent = '成功';
          status.title = '请重新打开对应客户端';
          status.className = 'update-status ok';
          await loadBackups();
        } catch (err) {
          status.textContent = '失败';
          status.title = errorText(err);
          status.className = 'update-status bad';
          btn.disabled = false;
        }
      };
      row.appendChild(btn);
      section.appendChild(row);
    });
    body.appendChild(section);
  });
}
