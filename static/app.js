const api = {
  async request(method, path, body) {
    const res = await fetch(path, {
      method,
      headers: body ? { 'Content-Type': 'application/json' } : {},
      body: body ? JSON.stringify(body) : undefined,
    });
    if (res.status === 401) { showLogin(); return null; }
    if (!res.ok) throw new Error(await res.text());
    if (res.status === 204) return null;
    return res.json();
  },
  get: (path) => api.request('GET', path),
  post: (path, body) => api.request('POST', path, body),
  put: (path, body) => api.request('PUT', path, body),
  delete: (path) => api.request('DELETE', path),
};

let state = { keys: [], accounts: [] };

// ── Boot ──────────────────────────────────────────────────────────────────────

async function boot() {
  const res = await fetch('/api/keys');
  if (res.status === 401) { showLogin(); return; }
  state.keys = await res.json();
  state.accounts = await api.get('/api/accounts');
  showApp();
}

// ── Login / Logout ────────────────────────────────────────────────────────────

function showLogin() {
  document.getElementById('login-screen').style.display = 'flex';
  document.getElementById('app-screen').style.display = 'none';
}

function showApp() {
  document.getElementById('login-screen').style.display = 'none';
  document.getElementById('app-screen').style.display = 'block';
  renderAll();
}

document.getElementById('login-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const password = document.getElementById('password').value;
  const err = document.getElementById('login-error');
  err.style.display = 'none';
  const res = await fetch('/api/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ password }),
  });
  if (!res.ok) { err.style.display = 'block'; return; }
  state.keys = await api.get('/api/keys');
  state.accounts = await api.get('/api/accounts');
  showApp();
});

document.getElementById('logout-btn').addEventListener('click', async () => {
  await fetch('/api/logout', { method: 'POST' });
  showLogin();
});

// ── Tabs ──────────────────────────────────────────────────────────────────────

document.querySelectorAll('.tab-btn').forEach(btn => {
  btn.addEventListener('click', () => {
    document.querySelectorAll('.tab-btn').forEach(b => b.classList.remove('active'));
    document.querySelectorAll('.tab-panel').forEach(p => p.classList.remove('active'));
    btn.classList.add('active');
    document.getElementById('panel-' + btn.dataset.tab).classList.add('active');
  });
});

// ── Render ────────────────────────────────────────────────────────────────────

function renderAll() {
  renderKeys();
  renderAccounts();
}

function renderKeys() {
  const grid = document.getElementById('keys-grid');
  if (!state.keys.length) {
    grid.innerHTML = '<p class="empty">No keys yet. Add one to get started.</p>';
    return;
  }
  grid.innerHTML = state.keys.map(k => `
    <div class="card" data-key-id="${k.id}">
      <div class="card-header">
        <div>
          <div class="card-title">${esc(k.nickname)}</div>
          <div class="card-sub">${esc(k.brand) || '<span style="font-style:italic">No model set</span>'}</div>
        </div>
        <div class="card-actions">
          <button class="btn btn-ghost" onclick="openKeyModal(${k.id})" title="Edit">✏️</button>
          <button class="btn btn-danger" onclick="deleteKey(${k.id})" title="Delete">🗑</button>
        </div>
      </div>
      <div class="tag-list">
        ${k.accounts.map(a => `
          <span class="tag removable" onclick="unlinkAccount(${k.id}, ${a.id})" title="Remove">
            ${esc(a.friendly_name || a.url)} ✕
          </span>
        `).join('')}
        <button class="tag-add" onclick="openLinkModal(${k.id})">+ account</button>
      </div>
    </div>
  `).join('');
}

function renderAccounts() {
  const grid = document.getElementById('accounts-grid');
  if (!state.accounts.length) {
    grid.innerHTML = '<p class="empty">No accounts yet. Add one to get started.</p>';
    return;
  }
  grid.innerHTML = state.accounts.map(a => `
    <div class="card" data-account-id="${a.id}">
      <div class="card-header">
        <div>
          <div class="card-title">${esc(a.friendly_name || a.url)}</div>
          <div class="card-sub"><a href="${esc(a.url)}" target="_blank" rel="noopener">${esc(a.url)}</a></div>
        </div>
        <div class="card-actions">
          <button class="btn btn-ghost" onclick="openAccountModal(${a.id})" title="Edit">✏️</button>
          <button class="btn btn-danger" onclick="deleteAccount(${a.id})" title="Delete">🗑</button>
        </div>
      </div>
      ${a.backup_2fa ? `<div class="backup-2fa"><strong>Backup 2FA:</strong> ${esc(a.backup_2fa)}</div>` : ''}
      <div class="tag-list">
        ${a.keys.map(k => `
          <span class="tag removable" onclick="unlinkKey(${k.id}, ${a.id})" title="Remove">
            ${esc(k.nickname)} ✕
          </span>
        `).join('')}
        <button class="tag-add" onclick="openLinkKeysModal(${a.id})">+ key</button>
      </div>
    </div>
  `).join('');
}

// ── Key CRUD ──────────────────────────────────────────────────────────────────

document.getElementById('add-key-btn').addEventListener('click', () => openKeyModal(null));

function openKeyModal(id) {
  const key = id ? state.keys.find(k => k.id === id) : null;
  document.getElementById('key-modal-title').textContent = key ? 'Edit Key' : 'Add Key';
  document.getElementById('key-id').value = key ? key.id : '';
  document.getElementById('key-nickname').value = key ? key.nickname : '';
  document.getElementById('key-brand').value = key ? key.brand : '';
  openModal('key-modal-backdrop');
}

document.getElementById('key-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const id = document.getElementById('key-id').value;
  const body = {
    nickname: document.getElementById('key-nickname').value.trim(),
    brand: document.getElementById('key-brand').value.trim(),
  };
  if (id) {
    const updated = await api.put(`/api/keys/${id}`, body);
    if (updated) {
      state.keys = state.keys.map(k => k.id === updated.id ? { ...k, ...updated } : k);
    }
  } else {
    const created = await api.post('/api/keys', body);
    if (created) state.keys.push(created);
  }
  closeModal('key-modal-backdrop');
  renderAll();
});

async function deleteKey(id) {
  if (!confirm('Delete this key? It will be unlinked from all accounts.')) return;
  await api.delete(`/api/keys/${id}`);
  state.keys = state.keys.filter(k => k.id !== id);
  state.accounts = state.accounts.map(a => ({ ...a, keys: a.keys.filter(k => k.id !== id) }));
  renderAll();
}

// ── Account CRUD ──────────────────────────────────────────────────────────────

document.getElementById('add-account-btn').addEventListener('click', () => openAccountModal(null));

function openAccountModal(id) {
  const acc = id ? state.accounts.find(a => a.id === id) : null;
  document.getElementById('account-modal-title').textContent = acc ? 'Edit Account' : 'Add Account';
  document.getElementById('account-id').value = acc ? acc.id : '';
  document.getElementById('account-name').value = acc ? acc.friendly_name : '';
  document.getElementById('account-url').value = acc ? acc.url : '';
  document.getElementById('account-backup').value = acc ? acc.backup_2fa : '';
  openModal('account-modal-backdrop');
}

document.getElementById('account-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const id = document.getElementById('account-id').value;
  const body = {
    friendly_name: document.getElementById('account-name').value.trim(),
    url: document.getElementById('account-url').value.trim(),
    backup_2fa: document.getElementById('account-backup').value.trim(),
  };
  if (id) {
    const updated = await api.put(`/api/accounts/${id}`, body);
    if (updated) {
      state.accounts = state.accounts.map(a => a.id === updated.id ? { ...a, ...updated } : a);
    }
  } else {
    const created = await api.post('/api/accounts', body);
    if (created) state.accounts.push(created);
  }
  closeModal('account-modal-backdrop');
  renderAll();
});

async function deleteAccount(id) {
  if (!confirm('Delete this account? It will be unlinked from all keys.')) return;
  await api.delete(`/api/accounts/${id}`);
  state.accounts = state.accounts.filter(a => a.id !== id);
  state.keys = state.keys.map(k => ({ ...k, accounts: k.accounts.filter(a => a.id !== id) }));
  renderAll();
}

// ── Link: Key → Accounts ──────────────────────────────────────────────────────

let linkingKeyId = null;

function openLinkModal(keyId) {
  linkingKeyId = keyId;
  const key = state.keys.find(k => k.id === keyId);
  document.getElementById('link-modal-title').textContent = `Accounts for "${key.nickname}"`;
  renderLinkList();
  openModal('link-modal-backdrop');
}

function renderLinkList() {
  const key = state.keys.find(k => k.id === linkingKeyId);
  const linkedIds = new Set(key.accounts.map(a => a.id));
  document.getElementById('link-list').innerHTML = state.accounts.map(a => `
    <div class="link-item ${linkedIds.has(a.id) ? 'linked' : ''}" id="link-item-${a.id}">
      <div class="link-item-info">
        <div class="link-item-name">${esc(a.friendly_name || a.url)}</div>
        <div class="link-item-sub">${esc(a.url)}</div>
      </div>
      <button class="btn btn-sm ${linkedIds.has(a.id) ? 'btn-danger' : 'btn-primary'}"
              onclick="toggleLink(${a.id})">
        ${linkedIds.has(a.id) ? 'Remove' : 'Add'}
      </button>
    </div>
  `).join('') || '<p class="empty">No accounts yet.</p>';
}

async function toggleLink(accountId) {
  const key = state.keys.find(k => k.id === linkingKeyId);
  const linked = key.accounts.some(a => a.id === accountId);
  if (linked) {
    await api.delete(`/api/keys/${linkingKeyId}/accounts/${accountId}`);
    key.accounts = key.accounts.filter(a => a.id !== accountId);
    const acc = state.accounts.find(a => a.id === accountId);
    if (acc) acc.keys = acc.keys.filter(k => k.id !== linkingKeyId);
  } else {
    await api.post(`/api/keys/${linkingKeyId}/accounts/${accountId}`);
    const acc = state.accounts.find(a => a.id === accountId);
    if (acc) {
      key.accounts.push({ id: acc.id, url: acc.url, friendly_name: acc.friendly_name, backup_2fa: acc.backup_2fa });
      acc.keys.push({ id: key.id, nickname: key.nickname, brand: key.brand });
    }
  }
  renderLinkList();
  renderKeys();
  renderAccounts();
}

async function unlinkAccount(keyId, accountId) {
  await api.delete(`/api/keys/${keyId}/accounts/${accountId}`);
  const key = state.keys.find(k => k.id === keyId);
  if (key) key.accounts = key.accounts.filter(a => a.id !== accountId);
  const acc = state.accounts.find(a => a.id === accountId);
  if (acc) acc.keys = acc.keys.filter(k => k.id !== keyId);
  renderAll();
}

// ── Link: Account → Keys ──────────────────────────────────────────────────────

let linkingAccountId = null;

function openLinkKeysModal(accountId) {
  linkingAccountId = accountId;
  const acc = state.accounts.find(a => a.id === accountId);
  document.getElementById('link-keys-modal-title').textContent = `Keys for "${acc.friendly_name || acc.url}"`;
  renderLinkKeysList();
  openModal('link-keys-modal-backdrop');
}

function renderLinkKeysList() {
  const acc = state.accounts.find(a => a.id === linkingAccountId);
  const linkedIds = new Set(acc.keys.map(k => k.id));
  document.getElementById('link-keys-list').innerHTML = state.keys.map(k => `
    <div class="link-item ${linkedIds.has(k.id) ? 'linked' : ''}" id="link-key-item-${k.id}">
      <div class="link-item-info">
        <div class="link-item-name">${esc(k.nickname)}</div>
        <div class="link-item-sub">${esc(k.brand)}</div>
      </div>
      <button class="btn btn-sm ${linkedIds.has(k.id) ? 'btn-danger' : 'btn-primary'}"
              onclick="toggleKeyLink(${k.id})">
        ${linkedIds.has(k.id) ? 'Remove' : 'Add'}
      </button>
    </div>
  `).join('') || '<p class="empty">No keys yet.</p>';
}

async function toggleKeyLink(keyId) {
  const acc = state.accounts.find(a => a.id === linkingAccountId);
  const linked = acc.keys.some(k => k.id === keyId);
  if (linked) {
    await api.delete(`/api/keys/${keyId}/accounts/${linkingAccountId}`);
    acc.keys = acc.keys.filter(k => k.id !== keyId);
    const key = state.keys.find(k => k.id === keyId);
    if (key) key.accounts = key.accounts.filter(a => a.id !== linkingAccountId);
  } else {
    await api.post(`/api/keys/${keyId}/accounts/${linkingAccountId}`);
    const key = state.keys.find(k => k.id === keyId);
    if (key) {
      acc.keys.push({ id: key.id, nickname: key.nickname, brand: key.brand });
      key.accounts.push({ id: acc.id, url: acc.url, friendly_name: acc.friendly_name, backup_2fa: acc.backup_2fa });
    }
  }
  renderLinkKeysList();
  renderKeys();
  renderAccounts();
}

async function unlinkKey(keyId, accountId) {
  await api.delete(`/api/keys/${keyId}/accounts/${accountId}`);
  const key = state.keys.find(k => k.id === keyId);
  if (key) key.accounts = key.accounts.filter(a => a.id !== accountId);
  const acc = state.accounts.find(a => a.id === accountId);
  if (acc) acc.keys = acc.keys.filter(k => k.id !== keyId);
  renderAll();
}

// ── Modal helpers ─────────────────────────────────────────────────────────────

function openModal(id) {
  document.getElementById(id).classList.add('open');
}

function closeModal(id) {
  document.getElementById(id).classList.remove('open');
}

['key', 'account', 'link', 'link-keys'].forEach(name => {
  const id = name + '-modal-backdrop';
  const closeId = name + '-modal-close';
  const cancelId = name + '-modal-cancel';
  const doneId = name + '-modal-done';
  document.getElementById(closeId)?.addEventListener('click', () => closeModal(id));
  document.getElementById(cancelId)?.addEventListener('click', () => closeModal(id));
  document.getElementById(doneId)?.addEventListener('click', () => closeModal(id));
  document.getElementById(id)?.addEventListener('click', (e) => {
    if (e.target === document.getElementById(id)) closeModal(id);
  });
});

// ── Util ──────────────────────────────────────────────────────────────────────

function esc(str) {
  if (!str) return '';
  return str.replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
}

// ── Init ──────────────────────────────────────────────────────────────────────
boot();
