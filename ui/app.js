// Renders the worker's state. GitHub text only ever goes in through textContent.
const { invoke } = window.__TAURI__.core;
const { listen } = window.__TAURI__.event;
const $ = (id) => document.getElementById(id);

let state = null;
let tab = 'focus';
let showSettings = false;
let openMenu = null;

// A new task that needs you gets a glow for a few seconds. If the widget was hidden, it is shown as
// an island for the same time, then hidden again, unless the pointer is on it.
const FRESH_MS = 9000;
let fresh = null; // { id, until }
let popup = false;
let popupTimer = 0;
const isFresh = (id) => !!fresh && fresh.id === id && Date.now() < fresh.until;
const freshItem = () => (fresh && Date.now() < fresh.until ? state?.items.find((i) => i.id === fresh.id) : null);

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

// ---- icons: 24px grid, 2px round line, tinted by the tone of the row ----
const ICONS = {
  review: 'M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12zM12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z',
  branch: 'M6 3v12M18 9a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM6 21a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM18 9a9 9 0 0 1-9 9',
  mention: 'M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0zM16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8',
  assigned: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0',
  comment: 'M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z',
  folder: 'M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z',
  bell: 'M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9M10.3 21a1.9 1.9 0 0 0 3.4 0',
  failing: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 8v5M12 16h.01',
  pin: 'M12 17v5M9 3h6l-1 6 3 3H7l3-3z',
  snooze: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 7v5l3 2',
  done: 'M5 12.5l4.5 4.5L19 7',
};

function icon(name, size = 14) {
  const NS = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(NS, 'svg');
  for (const [k, v] of Object.entries({ width: size, height: size, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true' })) svg.setAttribute(k, v);
  const path = document.createElementNS(NS, 'path');
  path.setAttribute('d', ICONS[name]);
  svg.append(path);
  return svg;
}

function mark(size) {
  const NS = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(NS, 'svg');
  for (const [k, v] of Object.entries({ width: size, height: size, viewBox: '0 0 48 48', 'aria-hidden': 'true' })) svg.setAttribute(k, v);
  const brackets = document.createElementNS(NS, 'path');
  for (const [k, v] of Object.entries({ d: 'M19 9H9v10M29 39h10V29', fill: 'none', stroke: 'currentColor', 'stroke-width': 5, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' })) brackets.setAttribute(k, v);
  const dot = document.createElementNS(NS, 'circle');
  for (const [k, v] of Object.entries({ cx: 24, cy: 24, r: 8, fill: '#FFB224' })) dot.setAttribute(k, v);
  svg.append(brackets, dot);
  return svg;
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

const plural = (n, one, many = one + 's') => `${n} ${n === 1 ? one : many}`;

const filters = {
  focus: (i) => i.local && (i.rank <= 3 || i.pinned || i.overlap?.length > 0),
  local: (i) => i.local,
  uncloned: (i) => !i.local,
};

// What each kind of task looks like. Mango needs you, sea is here and fine, muted is the rest.
const KINDS = {
  review: { tone: 'mango', icon: 'review', group: 'Needs your review' },
  branch: { tone: 'sea', icon: 'branch', group: 'On your branches' },
  mention: { tone: 'mango', icon: 'mention', group: 'Mentions and assignments' },
  assigned: { tone: 'mango', icon: 'assigned', group: 'Mentions and assignments' },
  comment: { tone: 'mango', icon: 'comment', group: 'Mentions and assignments' },
  local: { tone: 'sea', icon: 'folder', group: 'Local activity' },
  mine: { tone: 'muted', icon: 'branch', group: 'Everything else' },
  rest: { tone: 'muted', icon: 'bell', group: 'Everything else' },
};
const kindOf = (item) => KINDS[item.kind] || KINDS.rest;
const groupOf = (item) => (item.pinned ? 'Pinned' : kindOf(item).group);

// ---- undo toast: Done, Snooze and Mute can be taken back for a few seconds ----
let toastTimer = 0;
let toastUndo = null;

function showToast(text, undo) {
  clearTimeout(toastTimer);
  toastUndo = undo || null;
  $('toastText').textContent = text;
  $('toastUndo').hidden = !undo;
  $('toast').hidden = false;
  toastTimer = setTimeout(hideToast, 6000);
}

function hideToast() {
  clearTimeout(toastTimer);
  toastUndo = null;
  $('toast').hidden = true;
}

$('toastUndo').addEventListener('click', () => {
  toastUndo?.();
  hideToast();
});

function hoursUntilTomorrow() {
  const t = new Date();
  t.setDate(t.getDate() + 1);
  t.setHours(9, 0, 0, 0);
  return Math.max(1, Math.round((t - Date.now()) / 3.6e6));
}

const SNOOZES = () => [['1 hour', 1, '1 hour'], ['4 hours', 4, '4 hours'], ['Tomorrow', hoursUntilTomorrow(), 'tomorrow morning']];

const finish = (item, cmd, text, undo) => { send(cmd.name, { id: item.id, ...cmd.extra }); openMenu = null; if (text) showToast(text, undo); render(); };
const markDone = (item) => finish(item, { name: 'done' }, 'Marked done', () => send('undo', { id: item.id }));
const snooze = (item, hours, label) => finish(item, { name: 'snooze', extra: { hours } }, 'Snoozed until ' + label, () => send('undo', { id: item.id }));
const mute = (item) => {
  const repo = item.repo;
  send('mute', { repo });
  openMenu = null;
  showToast('Muted ' + repo, () => send('unmute', { repo }));
  render();
};

function quickButton(name, label, className, onClick) {
  const b = el('button', className);
  b.type = 'button';
  b.dataset.act = name;
  b.title = label;
  b.setAttribute('aria-label', label);
  b.append(icon(name, 14));
  b.addEventListener('click', onClick);
  return b;
}

// One row per task. Pin, snooze and done appear on hover or focus; the rest stays behind the menu button.
// Who opened it: your own account reads as "you".
function who(item) {
  return item.author && item.author.toLowerCase() === (state.login || '').toLowerCase() ? 'you' : item.author;
}

// "PR #42 · by mia-santos", so which one it is and who opened it can be read at a glance.
function byline(item) {
  const bits = [];
  if (item.number) bits.push(`${item.type === 'issue' ? 'Issue' : 'PR'} #${item.number}`);
  if (item.author) bits.push('by ' + who(item));
  return bits.join(' · ');
}

function card(item) {
  const k = kindOf(item);
  const li = el('li', 'task tone-' + (item.failing ? 'coral' : k.tone) + (isFresh(item.id) ? ' fresh' : ''));
  li.dataset.id = item.id;

  const badge = el('span', 'badge');
  badge.append(icon(item.failing ? 'failing' : k.icon, 16));

  const open = button('', 'open', () => send('open', { id: item.id }));
  open.title = item.title + '\nOpen on GitHub';
  const meta = el('span', 'meta');
  if (item.pinned) {
    const pinned = icon('pin', 11);
    pinned.classList.add('pinmark');
    meta.append(pinned);
  }
  meta.append(el('span', 'reason tone-' + k.tone, item.reason));
  if (item.failing) meta.append(el('span', 'chip tone-coral', 'CI failing'));
  if (item.commenter && item.kind !== 'comment') {
    const chip = el('span', 'chip tone-mango', 'New comment');
    chip.title = item.commenter + ' commented';
    meta.append(chip);
  }
  if (item.overlap?.length) {
    const chip = el('span', 'chip tone-sea', plural(item.overlap.length, 'file'));
    chip.title = 'Changes files you also changed here';
    meta.append(chip);
  }
  if (item.todos?.length) {
    const chip = el('span', 'chip tone-muted', plural(item.todos.length, 'TODO'));
    chip.title = 'TODO and FIXME notes in lines you added on this branch';
    meta.append(chip);
  }
  meta.append(el('span', 'repo', item.repo), el('span', 'age', age(item.updated)));
  const by = byline(item);
  open.append(el('span', 'title', item.title), ...(by ? [el('span', 'byline', by)] : []), meta);

  const expanded = openMenu === item.id;
  const more = button('⋯', 'more', () => { openMenu = expanded ? null : item.id; render(); });
  more.setAttribute('aria-label', 'More for ' + item.title);
  more.setAttribute('aria-expanded', expanded);

  const quick = el('div', 'quick');
  const pin = quickButton('pin', item.pinned ? 'Unpin' : 'Pin', item.pinned ? 'on' : '', () => send('pin', { id: item.id }));
  pin.setAttribute('aria-pressed', !!item.pinned);
  quick.append(
    pin,
    quickButton('snooze', 'Snooze 4 hours', '', () => snooze(item, 4, '4 hours')),
    quickButton('done', 'Mark done', 'done', () => markDone(item)),
  );

  const row = el('div', 'row');
  row.append(badge, open, more);
  li.append(row, quick);

  if (expanded) {
    const menu = el('div', 'menu');
    menu.append(el('p', 'why', item.why));
    if (item.clone) {
      const line = el('p', 'clone', cloneLine(item.clone));
      line.title = `Your clone at ${item.path}\nAhead and behind are as of your last fetch.`;
      menu.append(line);
    }
    if (item.overlap?.length) {
      const files = el('p', 'files');
      files.append(el('b', '', 'Also changed by you, not pushed yet'), item.overlap.slice(0, 4).join('\n'));
      if (item.overlap.length > 4) files.append(`\n+${item.overlap.length - 4} more`);
      files.style.whiteSpace = 'pre-wrap';
      menu.append(files);
    }
    if (item.todos?.length) {
      const notes = el('p', 'files todos');
      notes.append(el('b', '', 'Notes you left on this branch'));
      for (const t of item.todos.slice(0, 5)) {
        const line = el('span', 'note');
        line.append(el('span', 'loc', `${t.file}:${t.line}`), ' ' + t.text);
        notes.append(line);
      }
      if (item.todos.length > 5) notes.append(el('span', 'note loc', `+${item.todos.length - 5} more`));
      menu.append(notes);
    }
    const later = el('div', 'snooze');
    later.append(el('span', 'label', 'Snooze'));
    for (const [name, hours, until] of SNOOZES()) later.append(button(name, 'pill', () => snooze(item, hours, until)));
    menu.append(later);
    const actions = el('div', 'actions');
    actions.append(
      button('Copy link', '', () => {
        navigator.clipboard?.writeText(item.url).then(() => showToast('Link copied'), () => showError('Could not copy the link.'));
      }),
      button('Mute repository', '', () => mute(item)),
    );
    actions.lastChild.title = 'Hide everything from ' + item.repo;
    menu.append(actions);
    for (const tool of state.tools) {
      const go = button('Open in ' + tool.name, tool.id === state.tool ? 'primary' : 'outline', () => send('openIn', { id: item.id, tool: tool.id }));
      go.title = item.path || 'No local clone found yet';
      menu.append(go);
    }
    li.append(menu);
  }
  return li;
}

// "feat/login · 2 ahead · 5 behind · 3 uncommitted"
function cloneLine(clone) {
  const parts = [clone.branch || 'detached HEAD'];
  if (clone.ahead) parts.push(`${clone.ahead} ahead`);
  if (clone.behind) parts.push(`${clone.behind} behind`);
  if (clone.uncommitted) parts.push(`${clone.uncommitted} uncommitted`);
  if (clone.branch && !clone.upstream) parts.push('no upstream');
  else if (parts.length === 1 && clone.upstream) parts.push('up to date');
  return parts.join(' · ');
}

function emptyState() {
  const li = el('li', 'empty');
  const hint = el('span', '');
  const title = el('strong', '', 'All clear');
  let action = null;
  const localCount = state.items.filter(filters.local).length;
  if (!state.folders.length && tab !== 'uncloned') {
    title.textContent = 'Add your project folders';
    hint.textContent = 'NotiBai ranks GitHub work by the repositories you have cloned.';
    action = button('Open Settings', 'primary', () => openSettings());
  } else if (tab === 'focus') {
    hint.textContent = 'Nothing needs you right now.';
    if (localCount) action = button(`See Local (${localCount})`, 'outline', () => { tab = 'local'; render(); });
  } else {
    title.textContent = 'Nothing here';
    hint.textContent = 'Nothing needs you in this list.';
  }
  const art = mark(36);
  art.style.color = 'var(--muted)';
  li.append(art, title, hint);
  if (action) li.append(action);
  return li;
}

function summaryText() {
  if (!state.accepted) return 'Welcome';
  if (!state.signedIn) return 'Not signed in';
  if (!state.lastSync && !state.items.length) return state.error ? 'Could not sync' : 'Syncing with GitHub…';
  const need = state.items.filter(filters.focus);
  if (!need.length) return 'All clear';
  const failing = need.filter((i) => i.failing).length;
  return `${plural(need.length, 'task')} ${need.length === 1 ? 'needs' : 'need'} you` + (failing ? ` · ${failing} failing` : '');
}

function renderList() {
  $('tabs').replaceChildren(...[['focus', 'Focus'], ['local', 'Local'], ['uncloned', 'Not cloned']].map(([id, name]) => {
    const b = button(name, '', () => { tab = id; openMenu = null; render(); });
    b.append(el('span', 'n', String(state.items.filter(filters[id]).length)));
    b.setAttribute('role', 'tab');
    b.setAttribute('aria-selected', tab === id);
    return b;
  }));

  // Keep keyboard focus on the same row when the list is redrawn.
  const active = document.activeElement;
  const rows0 = [...$('items').querySelectorAll('li.task')];
  const kept = active?.closest?.('#items li.task');
  const keep = kept ? { id: kept.dataset.id, index: rows0.indexOf(kept), sel: active.dataset.act ? `[data-act="${active.dataset.act}"]` : active.classList.contains('more') ? '.more' : '.open' } : null;

  const shown = state.items.filter(filters[tab]);
  const scroll = $('items').scrollTop;
  let rows;
  if (!shown.length) {
    rows = !state.lastSync && !state.items.length && !state.error
      ? [el('li', 'skeleton'), el('li', 'skeleton'), el('li', 'skeleton')]
      : [emptyState()];
  } else {
    rows = [];
    // With only a few tasks the headings add noise, so they appear from four on.
    const grouped = shown.length >= 4 && tab !== 'uncloned';
    let last = null;
    for (const item of shown) {
      if (grouped && groupOf(item) !== last) {
        last = groupOf(item);
        const count = shown.filter((i) => groupOf(i) === last).length;
        const heading = el('li', 'group');
        heading.setAttribute('role', 'presentation');
        heading.append(el('span', '', last), el('span', '', String(count)));
        rows.push(heading);
      }
      rows.push(card(item));
    }
    if (tab === 'uncloned') rows.unshift(el('li', 'hint', 'These repositories are not cloned on this computer, so they are kept out of Focus.'));
  }
  if (state.limited) rows.push(el('li', 'hint', 'GitHub has more than NotiBai reads at once. Older items are not shown here.'));
  $('items').replaceChildren(...rows);
  $('items').scrollTop = scroll;

  if (keep) {
    const cards = [...$('items').querySelectorAll('li.task')];
    const target = cards.find((c) => c.dataset.id === keep.id) || cards[Math.min(keep.index, cards.length - 1)];
    (target?.querySelector(keep.sel) || target?.querySelector('.open'))?.focus({ preventScroll: true });
  }
}

// ---- keyboard: arrows move between tasks, P pins, S snoozes 4 hours, D marks done ----
document.addEventListener('keydown', (e) => {
  if (!state?.signedIn || showSettings || $('list').hidden || e.ctrlKey || e.altKey || e.metaKey) return;
  if (['INPUT', 'SELECT', 'TEXTAREA'].includes(e.target.tagName)) return;
  const cards = [...$('items').querySelectorAll('li.task')];
  const here = e.target.closest?.('li.task');
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    if (!cards.length) return;
    e.preventDefault();
    const i = cards.indexOf(here);
    const next = e.key === 'ArrowDown' ? (i < 0 ? 0 : Math.min(i + 1, cards.length - 1)) : (i < 0 ? cards.length - 1 : Math.max(i - 1, 0));
    const open = cards[next].querySelector('.open');
    open.focus();
    open.scrollIntoView({ block: 'nearest' });
    return;
  }
  const item = here && state.items.find((i) => i.id === here.dataset.id);
  if (!item) return;
  const key = e.key.toLowerCase();
  if (key === 'p') send('pin', { id: item.id });
  else if (key === 's') snooze(item, 4, '4 hours');
  else if (key === 'd') markDone(item);
  else return;
  e.preventDefault();
  render();
});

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

function keepPopup() {
  if (popup) invoke('popup', { mode: 'keep' });
  stopPopup();
}

function stopPopup() {
  clearTimeout(popupTimer);
  popup = false;
}

function endPopup() {
  if ($('island').matches(':hover')) { popupTimer = setTimeout(endPopup, 2500); return; }
  stopPopup();
  invoke('popup', { mode: 'hide' });
  render();
}

// Opening the widget yourself, by hotkey or tray, ends the pop-up and keeps it open.
win.onFocusChanged?.(({ payload }) => {
  if (payload && popup) { stopPopup(); render(); }
});

listen('alert', ({ payload }) => {
  fresh = { id: payload.id, until: Date.now() + FRESH_MS };
  setTimeout(render, FRESH_MS + 100);
  if (payload.wasHidden && payload.popup) {
    popup = true;
    clearTimeout(popupTimer);
    popupTimer = setTimeout(endPopup, FRESH_MS);
    render();
    resizing.then(() => popup && invoke('popup', { mode: 'show' }));
    return;
  }
  render();
  requestAnimationFrame(() => document.querySelector('#items li.fresh')?.scrollIntoView({ block: 'nearest' }));
});

function choose(name) {
  keepPopup(); // the person is using the widget now, so it stays
  layout = name;
  localStorage.setItem('layout', name);
  if (name === 'island') showSettings = false;
  render();
}

function renderIsland() {
  const tasks = state.items.filter(filters.focus);
  nowIndex = tasks.length ? nowIndex % tasks.length : 0;
  const spot = freshItem();
  const item = spot || tasks[nowIndex];
  $('island').classList.toggle('fresh', !!spot);
  const meta = $('nowMeta');
  let title = 'All clear';
  let note = 'No focus tasks';
  let tone = '';
  const parts = [];
  if (item) {
    const k = kindOf(item);
    tone = item.failing ? 'coral' : k.tone;
    title = item.title;
    parts.push(el('b', '', item.reason));
    // The number and author come before the age and repository, which are what the line cuts off.
    const tail = `${item.number ? ' · #' + item.number : ''}${item.author ? ' · by ' + who(item) : ''} · ${age(item.updated)} · ${item.repo}`;
    parts.push(document.createTextNode(`${item.failing ? ' · CI failing' : ''}${tail}`));
    note = `${item.reason}${item.failing ? ' · CI failing' : ''}${tail}`;
  } else if (!state.folders.length) {
    title = 'Add your project folders';
    note = 'Expand, then open Settings';
  } else if (!state.lastSync) {
    title = 'Syncing with GitHub…';
    note = '';
  }
  if (state.notice) note = state.notice;
  if (state.error) note = state.error;
  if (state.notice || state.error || !item) parts.splice(0, parts.length, document.createTextNode(note));
  $('nowTitle').textContent = title;
  meta.replaceChildren(...parts);
  meta.className = state.error ? 'failing' : tone ? 'tone-' + tone : '';
  $('now').title = item ? `${title}\n${note}\nClick to open on GitHub, double-click for all tasks, drag to move` : note;
  $('now').dataset.id = item?.id || '';
  $('grip').className = tone ? 'tone-' + tone : '';
  $('next').hidden = tasks.length < 2 || !!spot;
  $('next').textContent = `${nowIndex + 1}/${tasks.length}`;
  const chosen = state.tools.find((t) => t.id === state.tool);
  $('islandHerdr').hidden = !item || !chosen;
  if (chosen) {
    $('islandHerdr').title = 'Open in ' + chosen.name;
    $('islandHerdr').setAttribute('aria-label', 'Open in ' + chosen.name);
  }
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

// ---- updates: only when asked, and only to point the person at the releases page ----
let appVersion = '';
window.__TAURI__.app?.getVersion().then((v) => { appVersion = v; if (state) renderUpdate(); }).catch(() => {});

function renderUpdate() {
  const u = state.update || {};
  const busy = u.state === 'checking';
  $('version').textContent = appVersion ? `NotiBai ${appVersion}` : 'NotiBai';
  $('checkUpdate').disabled = busy || !appVersion;
  $('checkUpdate').textContent = busy ? 'Checking…' : 'Check for updates';
  $('viewRelease').hidden = u.state !== 'available';
  $('viewRelease').textContent = u.latest ? `View ${u.latest} on GitHub` : 'View release';
  const status = $('updateStatus');
  status.className = u.state === 'available' ? 'ok' : u.state === 'error' ? 'bad' : 'muted';
  status.textContent = {
    checking: 'Asking GitHub for the latest release…',
    latest: `You have the latest version${u.checked ? ', checked ' + (Date.now() - new Date(u.checked) < 60000 ? 'just now' : age(u.checked) + ' ago') : ''}.`,
    available: `Version ${u.latest} is available. You have ${u.current}. Download the installer from the releases page and run it over this one.`,
    error: u.message,
  }[u.state] || '';
}

function render() {
  if (!state) return;
  // Sign-in, first run and questions need the full widget.
  const shown = !state.accepted || !state.signedIn || state.asking ? 'full' : popup ? 'island' : layout;
  useLayout(shown);
  $('island').hidden = shown !== 'island';
  $('panel').hidden = shown !== 'full';
  if (shown === 'island') return renderIsland();
  $('welcome').hidden = state.accepted;
  for (const id of ['settingsBtn', 'retract']) $(id).hidden = !state.accepted || (id === 'retract' && !state.signedIn);
  document.querySelector('footer').hidden = !state.accepted;
  $('summary').textContent = summaryText();
  $('summary').classList.toggle('alert', state.accepted && state.signedIn && state.items.some(filters.focus));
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

  const repos = state.folders.length ? plural(state.repos, 'repo') : '';
  $('status').textContent = state.scanning ? 'Scanning folders…'
    : state.syncing && !state.lastSync ? 'Syncing…'
    : state.error ? 'Sync problem'
    : state.lastSync ? `Synced ${age(state.lastSync)} ago${repos ? ' · ' + repos : ''}`
    : state.folders.length ? repos : 'Add folders in Settings';
  $('dot').dataset.state = state.error ? 'bad' : state.syncing || state.scanning ? 'busy' : 'ok';
  $('refresh').toggleAttribute('data-busy', !!(state.syncing || state.scanning));
  $('restore').hidden = !state.hidden;
  $('restore').textContent = `Restore ${state.hidden} hidden`;
  $('restore').title = 'Bring back tasks you marked done or snoozed';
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
    const scan = el('label', 'check todo');
    scan.title = 'List TODO and FIXME notes from the lines you add on a feature branch in this folder';
    const box = el('input');
    box.type = 'checkbox';
    box.checked = (state.todoFolders || []).includes(folder);
    box.addEventListener('change', () => send('setTodos', { folder, on: box.checked }));
    scan.append(box, document.createTextNode('TODOs'));
    li.append(name, scan, remove);
    return li;
  }));
  $('repoCount').textContent = `Repositories with a GitHub remote: ${state.repos}`;
  const muted = state.muted || [];
  $('mutedList').replaceChildren(...(muted.length ? muted.map((repo) => {
    const li = el('li', 'folder');
    li.style.background = 'var(--ink)';
    const unmute = button('Unmute', 'link', () => send('unmute', { repo }));
    unmute.setAttribute('aria-label', 'Unmute ' + repo);
    li.append(el('span', 'repo', repo), unmute);
    return li;
  }) : [el('li', 'muted', 'None. Use Mute repository in a task’s ⋯ menu.')]));
  if (document.activeElement !== $('browser')) {
    $('browser').replaceChildren(...(state.browser ? [] : [new Option('Ask me the first time', '')]),
      ...state.browsers.map((b) => new Option(b.name, b.id)));
    $('browser').value = state.browser;
  }
  renderUpdate();
  $('toasts').checked = state.toasts;
  $('sound').checked = state.sound;
  $('popup').checked = state.popup;
  $('newPrs').checked = state.newPrs;
  if (document.activeElement !== $('ping')) {
    $('ping').replaceChildren(...state.pings.map((p) => new Option(p.name, p.id)), new Option('Windows notification sound', 'windows'));
    $('ping').value = state.ping;
  }
  $('agent').value = state.agent;
  if (document.activeElement !== $('tool')) {
    $('tool').replaceChildren(...state.tools.map((t) => new Option(t.name, t.id)));
    $('tool').value = state.tool;
  }
  $('tool').disabled = !state.tools.length;
  $('toolState').textContent = state.tools.length
    ? 'Use ⋯ on a task to open it. VS Code does not start an agent for you.'
    : 'None of herdr, VS Code or Orca was found. For Orca, register its command in Orca under Settings, General, Orca CLI, then restart NotiBai.';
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
$('ping').addEventListener('change', (e) => send('setPing', { ping: e.target.value }));
$('sound').addEventListener('change', (e) => send('setSound', { on: e.target.checked }));
$('newPrs').addEventListener('change', (e) => send('setNewPRs', { on: e.target.checked }));
$('popup').addEventListener('change', (e) => send('setPopup', { on: e.target.checked }));
$('checkUpdate').addEventListener('click', () => send('checkUpdate', { version: appVersion }));
$('viewRelease').addEventListener('click', () => send('openReleases'));
$('testSound').addEventListener('click', (e) => { e.preventDefault(); send('testSound'); });
function openSettings(open = true) {
  if (!state?.accepted) return;
  showSettings = open;
  if (open) { keepPopup(); layout = 'full'; fillSettings(); }
  render();
}
function showSection(name) {
  section = name;
  for (const b of $('sections').children) b.setAttribute('aria-selected', b.dataset.section === name);
  for (const pane of document.querySelectorAll('.pane')) pane.hidden = pane.dataset.pane !== name;
}
showSection(section);
for (const b of $('sections').children) b.addEventListener('click', () => showSection(b.dataset.section));
$('settingsBtn').addEventListener('click', () => openSettings(!showSettings));
$('islandSettings').addEventListener('click', () => openSettings());
$('back').addEventListener('click', () => openSettings(false));
$('layout').addEventListener('change', (e) => { showSettings = false; choose(e.target.value); });
document.addEventListener('keydown', (e) => {
  if (e.key !== 'Escape') return;
  if (openMenu) { openMenu = null; render(); } else if (showSettings) openSettings(false);
});
listen('open-settings', () => openSettings());
$('hideBtn').addEventListener('click', () => window.__TAURI__.window.getCurrentWindow().hide());
$('cancelOpen').addEventListener('click', () => send('cancelOpen'));
$('refresh').addEventListener('click', () => send('refresh'));
$('restore').addEventListener('click', () => send('restore'));
$('retract').addEventListener('click', () => choose('island'));
$('expand').addEventListener('click', () => choose('full'));
$('next').addEventListener('click', () => { nowIndex += 1; render(); });
// The task is the biggest part of the island, so it has to do three things: open on a click, expand on
// a double-click, and move the widget when dragged. A mouse click waits a moment so a double-click
// does not open the task first.
let openTimer = 0;
$('now').addEventListener('click', (e) => {
  clearTimeout(openTimer);
  if (e.detail >= 2) return choose('full');
  const id = $('now').dataset.id;
  if (!id) return choose('full');
  if (e.detail === 0) return send('open', { id }); // keyboard: no need to wait
  openTimer = setTimeout(() => send('open', { id }), 250);
});
let press = null;
let dragged = false;
$('now').addEventListener('pointerdown', (e) => {
  dragged = false;
  press = e.button === 0 ? { x: e.clientX, y: e.clientY } : null;
});
window.addEventListener('pointermove', (e) => {
  if (!press || Math.hypot(e.clientX - press.x, e.clientY - press.y) < 5) return;
  press = null;
  dragged = true;
  clearTimeout(openTimer);
  win.startDragging?.();
});
window.addEventListener('pointerup', () => { press = null; });
$('now').addEventListener('click', (e) => { if (dragged) { dragged = false; e.stopImmediatePropagation(); } }, true);

// Double-click the empty part of the island to open the full widget, or of the header to retract it.
$('island').addEventListener('dblclick', (e) => { if (!e.target.closest('button')) choose('full'); });
document.querySelector('#panel > header').addEventListener('dblclick', (e) => {
  if (!e.target.closest('button') && !$('retract').hidden) choose('island');
});
$('islandHerdr').addEventListener('click', () => send('openIn', { id: $('now').dataset.id }));
$('tool').addEventListener('change', (e) => send('setTool', { tool: e.target.value }));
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

// ---- start with Windows: a Run key set by the app shell ----
invoke('startup').then((on) => { $('startup').checked = on; }).catch(() => { $('startupRow').hidden = true; });
$('startup').addEventListener('change', (e) => {
  const box = e.target;
  invoke('startup', { enable: box.checked }).then((on) => { box.checked = on; }).catch((err) => { box.checked = !box.checked; showError(String(err)); });
});

// ---- uninstall ----
const runUninstaller = () => invoke('uninstall').catch((e) => showError(String(e)));
$('uninstall').addEventListener('click', () => { $('confirmUninstall').hidden = false; $('uninstall').hidden = true; });
$('cancelUninstall').addEventListener('click', () => { $('confirmUninstall').hidden = true; $('uninstall').hidden = false; });
$('doUninstall').addEventListener('click', () => ($('wipe').checked ? send('wipe') : runUninstaller()));
listen('wiped', () => { localStorage.clear(); runUninstaller(); });

setInterval(render, 30000);
