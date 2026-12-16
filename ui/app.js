// Renders the worker's state. GitHub text only ever goes in through textContent.
const { invoke } = window.__TAURI__.core;
const { listen } = window.__TAURI__.event;
const $ = (id) => document.getElementById(id);

let state = null;
let tab = 'focus';
let showSettings = false;
let openMenu = null;

const send = (cmd, extra = {}) =>
  invoke('send', { line: JSON.stringify({ cmd, ...extra }) }).catch((e) => showError(String(e)));

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function button(text, className, onClick) {
  const b = el('button', className, text);
  b.type = 'button';
  b.addEventListener('click', onClick);
  return b;
}

function showError(text) {
  $('error').textContent = text;
  $('error').hidden = !text;
}

function age(iso) {
  const s = Math.max(0, (Date.now() - new Date(iso)) / 1000);
  if (s < 60) return Math.floor(s) + 's';
  if (s < 3600) return Math.floor(s / 60) + 'm';
  if (s < 86400) return Math.floor(s / 3600) + 'h';
  return Math.floor(s / 86400) + 'd';
}

const filters = {
  focus: (i) => i.local && (i.rank <= 3 || i.pinned),
  local: (i) => i.local,
  uncloned: (i) => !i.local,
};

// One row per task. The other actions stay behind the menu button.
function card(item) {
  const li = el('li');
  const tone = item.failing ? 'failing' : item.rank === 4 ? 'local' : item.rank === 5 ? 'rest' : '';
  const open = button('', 'open', () => send('open', { id: item.id }));
  open.title = item.title + '\nOpen on GitHub';
  const meta = el('span', 'meta');
  meta.append(
    el('span', 'reason ' + tone, (item.pinned ? 'Pinned · ' : '') + item.reason + (item.failing ? ' · failing' : '')),
    el('span', 'repo', item.repo),
    el('span', 'age', age(item.updated)),
  );
  open.append(el('span', 'title', item.title), meta);

  const expanded = openMenu === item.id;
  const more = button('⋯', 'more', () => { openMenu = expanded ? null : item.id; render(); });
  more.setAttribute('aria-label', 'Actions for ' + item.title);
  more.setAttribute('aria-expanded', expanded);
  const row = el('div', 'row');
  row.append(open, more);
  li.append(row);

  if (expanded) {
    const actions = el('div', 'actions');
    actions.append(
      button(item.pinned ? 'Unpin' : 'Pin', '', () => send('pin', { id: item.id })),
      button('Snooze 4h', '', () => send('snooze', { id: item.id })),
      button('Done', '', () => send('done', { id: item.id })),
    );
    li.append(el('p', 'why', item.why), actions);
    if (state.herdr) {
      const go = button('Open in herdr', 'primary', () => send('herdr', { id: item.id }));
      go.title = item.path || 'No local clone found yet';
      li.append(go);
    }
  }
  return li;
}

function renderList() {
  $('tabs').replaceChildren(...[['focus', 'Focus'], ['local', 'Local'], ['uncloned', 'Not cloned']].map(([id, name]) => {
    const b = button(`${name} ${state.items.filter(filters[id]).length}`, '', () => { tab = id; render(); });
    b.setAttribute('aria-pressed', tab === id);
    return b;
  }));
  const shown = state.items.filter(filters[tab]);
  let empty = 'Nothing needs you here.';
  if (!state.lastSync && !state.items.length) empty = 'Syncing with GitHub…';
  else if (!state.folders.length && tab !== 'uncloned') empty = 'Add your project folders in Settings to see tasks here.';
  const scroll = $('items').scrollTop;
  const rows = shown.length ? shown.map(card) : [el('li', 'empty', empty)];
  if (tab === 'uncloned' && shown.length) {
    rows.unshift(el('li', 'hint', 'These repositories are not cloned on this computer, so they are kept out of Focus.'));
  }
  $('items').replaceChildren(...rows);
  $('items').scrollTop = scroll;
}

// ---- layouts: a one-task island, or the full widget that retracts into it ----
const SIZES = { island: [380, 56], full: [340, 500] };
const tauriWindow = window.__TAURI__.window;
const win = tauriWindow.getCurrentWindow();
let layout = localStorage.getItem('layout') || 'full';
let applied = null;
let resizing = Promise.resolve();
let nowIndex = 0;

// The window keeps its top edge and centre, so it grows and shrinks like an island.
async function place(name) {
  const { LogicalSize, PhysicalPosition } = window.__TAURI__.dpi;
  const [width, height] = SIZES[name];
  const monitor = await tauriWindow.currentMonitor();
  const scale = await win.scaleFactor();
  const w = Math.round(width * scale);
  let x;
  let y;
  const saved = JSON.parse(localStorage.getItem('spot') || 'null');
  if (applied) {
    const pos = await win.outerPosition();
    const size = await win.outerSize();
    x = pos.x + Math.round((size.width - w) / 2);
    y = pos.y;
  } else if (saved) {
    x = saved.center - Math.round(w / 2);
    y = saved.y;
  } else if (monitor) {
    x = monitor.position.x + Math.round((monitor.size.width - w) / 2);
    y = monitor.position.y + Math.round(8 * scale);
  }
  await win.setSize(new LogicalSize(width, height));
  if (x === undefined) return;
  if (monitor) {
    const inside = (v, start, length, need) => Math.min(Math.max(v, start), start + length - need);
    x = inside(x, monitor.position.x, monitor.size.width, w);
    y = inside(y, monitor.position.y, monitor.size.height, Math.round(height * scale));
  }
  await win.setPosition(new PhysicalPosition(x, y));
}

function useLayout(name) {
  if (name === applied) return;
  resizing = resizing.then(async () => {
    if (name === applied) return;
    await place(name);
    applied = name;
  }).catch((e) => showError('Could not change the layout: ' + e));
}

win.onMoved?.(async ({ payload }) => {
  const size = await win.outerSize();
  localStorage.setItem('spot', JSON.stringify({ center: payload.x + Math.round(size.width / 2), y: payload.y }));
});

function choose(name) {
  layout = name;
  localStorage.setItem('layout', name);
  if (name === 'island') showSettings = false;
  render();
}

function renderIsland() {
  const tasks = state.items.filter(filters.focus);
  nowIndex = tasks.length ? nowIndex % tasks.length : 0;
  const item = tasks[nowIndex];
  let title = 'All clear';
  let meta = 'No focus tasks';
  if (item) {
    title = item.title;
    meta = `${item.reason}${item.failing ? ' · failing' : ''} · ${item.repo} · ${age(item.updated)}`;
  } else if (!state.folders.length) {
    title = 'Add your project folders';
    meta = 'Expand, then open Settings';
  } else if (!state.lastSync) {
    title = 'Syncing with GitHub…';
  }
  if (state.notice) meta = state.notice;
  if (state.error) meta = state.error;
  $('nowTitle').textContent = title;
  $('nowMeta').textContent = meta;
  $('nowMeta').className = state.error || item?.failing ? 'failing' : '';
  $('now').title = item ? `${title}\n${meta}\nOpen on GitHub` : meta;
  $('now').dataset.id = item?.id || '';
  $('next').hidden = tasks.length < 2;
  $('next').textContent = `${nowIndex + 1}/${tasks.length}`;
  $('islandHerdr').hidden = !item || !state.herdr;
}

function renderWelcome() {
  $('prereqs').replaceChildren(...state.prereqs.map((p) => {
    const li = el('li', 'need');
    const mark = p.found === null ? '○' : p.found ? '✓' : '✕';
    const status = p.found === null ? 'you need one' : p.found ? 'found' : 'not found';
    li.append(
      el('span', p.found === false && p.required ? 'failing' : p.found ? 'ok' : '', mark),
      el('span', '', `${p.name} (${p.required ? 'required' : 'optional'}, ${status}). ${p.use}.`),
    );
    return li;
  }));
}

function render() {
  if (!state) return;
  // Sign-in, first run and questions need the full widget.
  const shown = !state.accepted || !state.signedIn || state.asking ? 'full' : layout;
  useLayout(shown);
  $('island').hidden = shown !== 'island';
  $('panel').hidden = shown !== 'full';
  if (shown === 'island') return renderIsland();
  $('welcome').hidden = state.accepted;
  for (const id of ['settingsBtn', 'retract']) $(id).hidden = !state.accepted || (id === 'retract' && !state.signedIn);
  document.querySelector('footer').hidden = !state.accepted;
  if (!state.accepted) {
    $('signin').hidden = $('list').hidden = $('settings').hidden = $('chooser').hidden = $('notice').hidden = true;
    return renderWelcome();
  }
  showError(state.error);
  $('notice').textContent = state.notice;
  $('notice').hidden = !state.notice;
  $('signin').hidden = state.signedIn || showSettings;
  $('list').hidden = !state.signedIn || showSettings;
  $('settings').hidden = !showSettings;
  $('settingsBtn').setAttribute('aria-pressed', showSettings);
  $('layout').value = layout;
  $('synced').textContent = state.lastSync ? `Synced ${age(state.lastSync)} ago` : '';
  $('status').textContent = state.scanning ? 'Scanning folders…'
    : state.folders.length ? `${state.repos} local ${state.repos === 1 ? 'repository' : 'repositories'}` : 'Add folders in Settings';
  $('chooser').hidden = !state.asking;
  if (state.signedIn) renderList();
}

// Form fields are only refilled from state, so a sync never overwrites typing.
function fillSettings() {
  const kept = state.viaGh ? 'Using your GitHub CLI sign-in.' : 'Kept in Windows Credential Manager.';
  $('account').textContent = state.signedIn
    ? `Connected${state.login ? ' as ' + state.login : ''}. ${kept}`
    : 'Not connected.';
  $('signOut').hidden = !state.signedIn;
  $('folderList').replaceChildren(...state.folders.map((folder) => {
    const li = el('li', 'folder');
    const remove = button('✕', 'more', () => send('setFolders', { folders: state.folders.filter((f) => f !== folder) }));
    remove.setAttribute('aria-label', 'Remove ' + folder);
    const name = el('span', 'repo', folder);
    name.title = folder;
    li.append(name, remove);
    return li;
  }));
  $('repoCount').textContent = `Repositories with a GitHub remote: ${state.repos}`;
  if (document.activeElement !== $('browser')) {
    $('browser').replaceChildren(...(state.browser ? [] : [new Option('Ask me the first time', '')]),
      ...state.browsers.map((b) => new Option(b.name, b.id)));
    $('browser').value = state.browser;
  }
  $('toasts').checked = state.toasts;
  $('agent').value = state.agent;
  $('herdrState').textContent = state.herdr
    ? 'herdr found. Use ⋯ on a task.'
    : 'herdr not found. Install it to see “Open in herdr”.';
}

let section = 'folders';
let askedFolders = false;

listen('worker', ({ payload }) => {
  const changedAccount = state && state.signedIn !== payload.signedIn;
  state = payload;
  if (changedAccount) showSettings = false;
  if (state.signedIn) $('token').value = '';
  $('device').hidden = !state.code;
  $('methods').hidden = !!state.code;
  $('code').textContent = state.code;
  $('clientRow').hidden = !!state.clientId;
  $('useGh').hidden = !state.gh;
  fillSettings();
  $('choices').replaceChildren(...state.browsers.map((b) => button(b.name, '', () => send('setBrowser', { browser: b.id }))));
  if (state.signedIn && !state.folders.length && !askedFolders) { showSettings = true; askedFolders = true; layout = 'full'; }
  render();
}).then(() => send('init'));

listen('worker-stopped', () => showError('The background worker stopped. Quit NotiBai from the tray and start it again.'));

$('tokenForm').addEventListener('submit', (e) => {
  e.preventDefault();
  send('setToken', { token: $('token').value });
});
$('oauth').addEventListener('submit', (e) => {
  e.preventDefault();
  send('login', { clientId: $('clientId').value });
});
$('useGh').addEventListener('click', () => send('useGh'));
$('openLogin').addEventListener('click', () => send('openLogin'));
$('cancelLogin').addEventListener('click', () => send('cancelLogin'));
$('signOut').addEventListener('click', () => send('signOut'));
$('addFolder').addEventListener('click', async () => {
  try {
    const picked = await window.__TAURI__.dialog.open({ directory: true, multiple: true, title: 'Folders that hold your projects' });
    if (picked) send('setFolders', { folders: [...new Set([...state.folders, ...[].concat(picked)])] });
  } catch (e) {
    showError('Could not open the folder picker: ' + e);
  }
});
$('browser').addEventListener('change', (e) => send('setBrowser', { browser: e.target.value }));
$('agent').addEventListener('change', (e) => send('setAgent', { agent: e.target.value }));
$('notice').addEventListener('click', () => send('dismissNotice'));
$('toasts').addEventListener('change', (e) => send('setToasts', { on: e.target.checked }));
function openSettings(open = true) {
  if (!state?.accepted) return;
  showSettings = open;
  if (open) { layout = 'full'; fillSettings(); }
  render();
}
function showSection(name) {
  section = name;
  for (const b of $('sections').children) b.setAttribute('aria-pressed', b.dataset.section === name);
  for (const pane of document.querySelectorAll('.pane')) pane.hidden = pane.dataset.pane !== name;
}
showSection(section);
for (const b of $('sections').children) b.addEventListener('click', () => showSection(b.dataset.section));
$('settingsBtn').addEventListener('click', () => openSettings(!showSettings));
$('islandSettings').addEventListener('click', () => openSettings());
$('back').addEventListener('click', () => openSettings(false));
$('layout').addEventListener('change', (e) => { showSettings = false; choose(e.target.value); });
document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && showSettings) openSettings(false); });
listen('open-settings', () => openSettings());
$('hideBtn').addEventListener('click', () => window.__TAURI__.window.getCurrentWindow().hide());
$('cancelOpen').addEventListener('click', () => send('cancelOpen'));
$('refresh').addEventListener('click', () => send('refresh'));
$('restore').addEventListener('click', () => send('restore'));
$('retract').addEventListener('click', () => choose('island'));
$('expand').addEventListener('click', () => choose('full'));
$('next').addEventListener('click', () => { nowIndex += 1; render(); });
$('now').addEventListener('click', () => ($('now').dataset.id ? send('open', { id: $('now').dataset.id }) : choose('full')));
$('islandHerdr').addEventListener('click', () => send('herdr', { id: $('now').dataset.id }));
$('agree').addEventListener('change', (e) => { $('accept').disabled = !e.target.checked; });
$('accept').addEventListener('click', () => send('accept'));
$('recheck').addEventListener('click', () => send('recheck'));
// ---- display ----
const lightQuery = window.matchMedia('(prefers-color-scheme: light)');
function applyTheme() {
  const theme = localStorage.getItem('theme') || 'dark';
  const light = theme === 'light' || (theme === 'system' && lightQuery.matches);
  document.documentElement.dataset.theme = light ? 'light' : 'dark';
  $('theme').value = theme;
}
applyTheme();
lightQuery.addEventListener('change', applyTheme);
$('theme').addEventListener('change', (e) => { localStorage.setItem('theme', e.target.value); applyTheme(); });

// ---- uninstall ----
const runUninstaller = () => invoke('uninstall').catch((e) => showError(String(e)));
$('uninstall').addEventListener('click', () => { $('confirmUninstall').hidden = false; $('uninstall').hidden = true; });
$('cancelUninstall').addEventListener('click', () => { $('confirmUninstall').hidden = true; $('uninstall').hidden = false; });
$('doUninstall').addEventListener('click', () => ($('wipe').checked ? send('wipe') : runUninstaller()));
listen('wiped', () => { localStorage.clear(); runUninstaller(); });

setInterval(render, 30000);
