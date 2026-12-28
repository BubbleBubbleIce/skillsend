import { readLibrary, editLibrary, organize, openProfiles } from './library.js';
import * as api from './api.js';
import { openFeeds } from './feeds.js';
import { openFiles } from './files.js';
import { openRepository } from './repository.js';
import { esc, fmtBytes, icon, itemFor, shortPath, visibleSkills } from './lib.js';
import { renderDiscover, renderDiscoverResults } from './discover.js';
import {
  renderApp,
  renderDiffText,
  renderInspectorInner,
  renderModal,
  renderSkillFilters,
  renderSkillResults,
} from './render.js';

const appEl = document.getElementById('app');
const modalRoot = document.getElementById('modal-root');
const busyRoot = document.getElementById('busy-root');
const toastRoot = document.getElementById('toasts');

const ui = {
  tab: readTab(),
  favorites: false, group: '', tag: '', library: null,
  filter: 'all',
  search: '',
  discover: { search: '', status: '', feed: '', tag: '' },
  selectedRel: null,
  inspectorOpen: false,
  targetFocus: null,
  groupTargets: new Map(),
  selectedChange: null,
  diff: null,
  stale: {},
  theme: document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light',
  modal: null,
  busy: null,
};

let snapshot = null;
let detailCache = new Map();
let lastFocus = null;
let mutationBusy = false;
let booted = false;
let pollingStarted = false;
let stateRequest;

// ---------------------------------------------------------------------------
// State + rendering
// ---------------------------------------------------------------------------

function readTab() {
  const match = /^#(skills|targets|hub|discover)\b/.exec(location.hash);
  return match ? match[1] : 'skills';
}

function resetFilters() {
  Object.assign(ui, { search: '', filter: 'all', favorites: false, group: '', tag: '' });
}

async function rescan() {
  await loadPersonal();
  renderAll();
  await refreshState(true);
}

async function loadPersonal() {
  try {
    ui.library = await readLibrary();
  } catch (error) {
    ui.library = null;
    toastError(error);
  }
}

async function savePersonal(edit) {
  if (mutationBusy) throw new Error('正在保存，请稍候');
  mutationBusy = true;
  try {
    ui.library = await editLibrary(ui.library.revision, edit);
    renderAll();
    return ui.library;
  } catch (error) {
    if (error.status === 409) {
      await loadPersonal();
      renderAll();
    }
    throw error;
  } finally {
    mutationBusy = false;
  }
}

function normalizeSelection() {
  if (!snapshot) return;
  const items = snapshot.skills.map(s => itemFor(ui.library, s.rel));
  if (ui.group && !items.some(i => i.group === ui.group)) ui.group = '';
  if (ui.tag && !items.some(i => i.tags?.includes(ui.tag))) ui.tag = '';
  const visible = visibleSkills(snapshot, ui);
  if (
    !ui.selectedRel ||
    !snapshot.skills.some((skill) => skill.rel === ui.selectedRel) ||
    !visible.some((skill) => skill.rel === ui.selectedRel)
  ) {
    ui.selectedRel = visible[0]?.rel ?? null;
  }
  if (!snapshot.targets.some((target) => target.id === ui.targetFocus)) {
    ui.targetFocus = snapshot.targets[0]?.id ?? null;
  }
  if (!snapshot.changes.some((change) => change.path === ui.selectedChange)) {
    ui.selectedChange = snapshot.changes[0]?.path ?? null;
    ui.diff = null;
  }
  if (!ui.selectedChange) ui.diff = null;
  const currentNames = new Set(snapshot.skills.map((skill) => skill.name));
  for (const name of Object.keys(ui.stale)) {
    if (!currentNames.has(name)) delete ui.stale[name];
  }
}

function currentDetail() {
  return ui.selectedRel ? detailCache.get(ui.selectedRel) || null : null;
}

function renderAll({ preserveScroll = true, preserveDiff = true } = {}) {
  if (!snapshot) return;
  normalizeSelection();
  const listScroll = preserveScroll ? document.querySelector('#skill-list')?.scrollTop : 0;
  const oldInspector = preserveScroll
    ? document.querySelector('#inspector-scroll')?.scrollTop ?? 0
    : 0;
  const oldDiff = preserveScroll && preserveDiff
    ? document.querySelector('.diff-scroll')?.scrollTop ?? 0
    : 0;

  appEl.innerHTML = renderApp(snapshot, ui, currentDetail());

  const list = document.querySelector('#skill-list');
  if (list && listScroll) list.scrollTop = listScroll;
  if (oldInspector) {
    const scroller = document.querySelector('#inspector-scroll');
    if (scroller) scroller.scrollTop = oldInspector;
  }
  if (oldDiff) {
    const scroller = document.querySelector('.diff-scroll');
    if (scroller) scroller.scrollTop = oldDiff;
  }

  renderModalRoot();
  renderBusyOverlay();
  if (location.hash !== `#${ui.tab}`) {
    history.replaceState(null, '', `#${ui.tab}`);
  }
  if (ui.tab === 'skills' && ui.selectedRel) ensureDetail(ui.selectedRel);
  if (ui.tab === 'hub' && ui.selectedChange) ensureDiff(ui.selectedChange);
  if (ui.tab === 'discover' && ui.discover.loadedFor !== snapshot) loadDiscover();
}

function updateInspectorOnly() {
  const inspector = document.querySelector('#inspector-root');
  if (!inspector || !snapshot) return;
  const previousScroll = inspector.querySelector('.inspector-scroll')?.scrollTop ?? 0;
  inspector.innerHTML = renderInspectorInner(snapshot, ui, currentDetail());
  inspector.classList.toggle('is-open', !!ui.inspectorOpen);
  if (previousScroll) {
    const scroller = inspector.querySelector('.inspector-scroll');
    if (scroller) scroller.scrollTop = previousScroll;
  }
}

function updateSkillsResults(preserveScroll = false) {
  if (!snapshot || ui.tab !== 'skills') return;
  const visible = visibleSkills(snapshot, ui);
  if (!ui.selectedRel || !visible.some((skill) => skill.rel === ui.selectedRel)) {
    ui.selectedRel = visible[0]?.rel ?? null;
  }

  const filters = document.querySelector('#skill-filters');
  if (filters) filters.innerHTML = renderSkillFilters(snapshot, ui);
  const scroll = preserveScroll && document.querySelector('#skill-list')?.scrollTop;
  const results = document.querySelector('#skill-results');
  if (results) results.innerHTML = renderSkillResults(snapshot, ui);
  if (scroll) document.querySelector('#skill-list').scrollTop = scroll;
  updateInspectorOnly();

  if (ui.selectedRel) ensureDetail(ui.selectedRel);
}

async function ensureDetail(rel) {
  if (!rel) return;
  const cached = detailCache.get(rel);
  if (cached && ['loading', 'ready', 'error'].includes(cached.status)) return;
  detailCache.set(rel, { status: 'loading' });
  if (ui.tab === 'skills' && ui.selectedRel === rel) updateInspectorOnly();
  try {
    const data = await api.getSkill(rel);
    detailCache.set(rel, { status: 'ready', data });
  } catch (error) {
    detailCache.set(rel, { status: 'error', error: error.message });
  }
  if (ui.tab === 'skills' && ui.selectedRel === rel) updateInspectorOnly();
}

async function ensureDiff(path) {
  if (!path) return;
  const cached = ui.diff;
  if (cached && cached.path === path) {
    if (cached.status === 'loading' || cached.status === 'ready' || cached.status === 'error') return;
  }
  ui.diff = { path, status: 'loading' };
  try {
    const data = await api.getDiff(path);
    if (ui.selectedChange !== path) return;
    ui.diff = { path, status: 'ready', text: data.diff || '' };
  } catch (error) {
    if (ui.selectedChange !== path) return;
    ui.diff = { path, status: 'error', error: error.message };
  }
  if (ui.tab === 'hub' && ui.selectedChange === path) {
    renderAll({ preserveScroll: true, preserveDiff: false });
  }
}

function applySnapshot(next, { invalidateDetails = false } = {}) {
  if (!next) return;
  snapshot = next;
  if (invalidateDetails) detailCache.clear();
  ui.diff = null;
  normalizeSelection();
  renderAll();
}

async function refreshState(manual = false) {
  if (mutationBusy || ui.busy) return;
  const previous = snapshot;
  const active = document.activeElement;
  const request = api.getState();
  stateRequest = request;
  try {
    const fresh = await request;
    if (stateRequest !== request || snapshot !== previous || ui.busy || mutationBusy || ui.modal) return;
    if (!manual && document.activeElement !== active) return;
    const changed = JSON.stringify(fresh) !== JSON.stringify(snapshot);
    if (changed) {
      applySnapshot(fresh, { invalidateDetails: true });
      if (manual) toast('已重新扫描', 'success');
    } else if (manual) {
      if (ui.tab === 'discover') return loadDiscover();
      toast('一切已是最新', 'info');
    }
  } catch (error) {
    if (manual && stateRequest === request) toast(error.message, 'error');
  }
}

// ---------------------------------------------------------------------------
// Small UI helpers
// ---------------------------------------------------------------------------

function toast(message, tone = 'success') {
  if (!message) return;
  while (toastRoot.children.length >= 3) toastRoot.firstElementChild?.remove();
  const item = document.createElement('div');
  item.className = `toast tone-${tone}`;
  const iconName = tone === 'error' ? 'alert' : tone === 'info' ? 'info' : 'checkCircle';
  item.innerHTML = `${icon(iconName, 16)}<span>${esc(message)}</span>`;
  toastRoot.appendChild(item);
  requestAnimationFrame(() => item.classList.add('is-visible'));
  setTimeout(() => {
    item.classList.remove('is-visible');
    setTimeout(() => item.remove(), 240);
  }, tone === 'error' ? 5600 : 3200);
}

function toastError(error) {
  if (error?.name === 'AbortError') return toast('已取消操作', 'info');
  toast(error?.message || String(error), 'error');
}

function setModalError(message) {
  if (!ui.modal) return;
  ui.modal.error = message;
  renderModalRoot();
  requestAnimationFrame(() => {
    const field = modalRoot.querySelector('[data-autofocus]');
    if (field instanceof HTMLElement) {
      field.focus();
      if (field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement) {
        const end = field.value.length;
        try {
          field.setSelectionRange(end, end);
        } catch {
          // Some input types do not support selection.
        }
      }
    }
  });
}

function openModal(modal) {
  if (ui.busy) return;
  lastFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  ui.modal = modal;
  renderModalRoot();
  requestAnimationFrame(focusModal);
}

function closeModal() {
  if (!ui.modal || ui.busy) return;
  ui.modal.controller?.abort();
  ui.modal = null;
  renderModalRoot();
  const previous = lastFocus;
  lastFocus = null;
  if (previous && previous.isConnected) previous.focus({ preventScroll: true });
}

function focusModal() {
  const modal = modalRoot.querySelector('.modal');
  if (!modal) return;
  const preferred =
    modal.querySelector('[data-autofocus]') ||
    modal.querySelector('.modal-foot .btn-primary') ||
    modal.querySelector('button');
  if (!(preferred instanceof HTMLElement)) return;
  preferred.focus();
  if (preferred instanceof HTMLInputElement && preferred.type !== 'checkbox') {
    const end = preferred.value.length;
    try {
      preferred.setSelectionRange(end, end);
    } catch {
      // no-op
    }
  }
}

function renderModalRoot() {
  if (!snapshot) {
    modalRoot.innerHTML = '';
    return;
  }
  modalRoot.innerHTML = renderModal(snapshot, ui);
}

function renderBusyOverlay() {
  if (!ui.busy) {
    busyRoot.innerHTML = '';
    return;
  }
  const { label, detail, controller, progress } = ui.busy;
  if (!busyRoot.firstChild) {
    busyRoot.innerHTML = `<div class="busy-backdrop" role="status" aria-live="polite">
      <div class="busy-card">
        <span class="spinner" aria-hidden="true"></span>
        <div class="busy-copy">
          <strong>${esc(label)}</strong><span></span><progress hidden></progress>
        </div>
        ${controller ? '<button class="btn btn-ghost" data-action="cancel-operation">取消</button>' : ''}
      </div>
    </div>`;
  }
  busyRoot.querySelector('.busy-copy span').textContent = detail || '';
  const bar = busyRoot.querySelector('progress');
  bar.hidden = !progress?.total;
  if (!bar.hidden) {
    bar.max = progress.total;
    bar.value = progress.index;
  }
}

async function withBusy(label, detail, task, { cancellable = false } = {}) {
  if (ui.busy || mutationBusy) {
    return { ok: false, error: new Error('另一个操作还在进行中，请稍候。') };
  }
  mutationBusy = true;
  const controller = cancellable ? new AbortController() : null;
  ui.busy = { label, detail, controller };
  const setDetail = (message, progress) => {
    ui.busy.detail = message;
    ui.busy.progress = progress;
    renderBusyOverlay();
  };
  renderBusyOverlay();
  try {
    const value = await task({ setDetail, signal: controller?.signal });
    return { ok: true, value };
  } catch (error) {
    return { ok: false, error };
  } finally {
    mutationBusy = false;
    ui.busy = null;
    renderBusyOverlay();
  }
}

function selectSkill(rel, { focusRow = false } = {}) {
  if (!snapshot || !snapshot.skills.some((skill) => skill.rel === rel)) return;
  ui.selectedRel = rel;
  ui.inspectorOpen = true;
  updateSkillsResults(true);
  if (focusRow) {
    requestAnimationFrame(() => {
      const row = document.querySelector(`.skill-row[data-skill="${cssEscape(rel)}"]`);
      if (row) {
        row.focus({ preventScroll: true });
        row.scrollIntoView({ block: 'nearest' });
      }
    });
  }
}

function cssEscape(value) {
  if (window.CSS && typeof window.CSS.escape === 'function') return window.CSS.escape(value);
  return String(value).replace(/["\\]/g, '\\$&');
}

function goTab(tab, targetId = null) {
  if (!['skills', 'targets', 'hub', 'discover'].includes(tab)) return;
  const sameTab = ui.tab === tab;
  const sameTarget = !targetId || targetId === ui.targetFocus;
  if (sameTab && sameTarget) return;
  ui.tab = tab;
  if (tab === 'discover') {
    if (ui.discover.loadedFor !== snapshot) ui.discover.data = null;
    ui.discover.loadedFor = null;
    ui.discover.imported = null;
  }
  if (targetId && snapshot?.targets.some((target) => target.id === targetId)) {
    ui.targetFocus = targetId;
  }
  ui.inspectorOpen = false;
  renderAll({ preserveScroll: false });
  window.scrollTo(0, 0);
}

function toggleTheme() {
  const next = ui.theme === 'dark' ? 'light' : 'dark';
  ui.theme = next;
  document.documentElement.dataset.theme = next;
  try {
    localStorage.setItem('skillsend-theme', next);
  } catch {
    // Storage can be unavailable in locked-down webviews.
  }
  if (snapshot && !ui.modal) renderAll();
}

// ---------------------------------------------------------------------------
// Actions
// ---------------------------------------------------------------------------

async function loadDiscover(refresh = false) {
  const catalog = ui.discover;
  catalog.loadedFor = snapshot;
  const pending = refresh
    ? withBusy('正在刷新索引', '只更新订阅源的本地缓存', api.refreshDiscover, { cancellable: true })
    : api.discover().then((value) => ({ ok: true, value }), (error) => ({ ok: false, error }));
  catalog.pending = pending;
  const result = await pending;
  if (catalog.pending !== pending || ui.tab !== 'discover') return;
  if (!result.ok && refresh) {
    toastError(result.error);
    return loadDiscover();
  }
  catalog.error = result.error?.message;
  catalog.data = result.value;
  if (catalog.data) {
    if (!catalog.data.feeds.some((f) => f.name === catalog.feed)) catalog.feed = '';
    if (!catalog.data.skills.some((s) => s.tags?.includes(catalog.tag))) catalog.tag = '';
  }
  const pane = document.getElementById('discover');
  const active = document.activeElement;
  const expanded = pane.querySelector('.discover-feeds')?.open;
  pane.innerHTML = renderDiscover(catalog);
  if (expanded && catalog.data) pane.querySelector('.discover-feeds').open = true;
  if (refresh && !catalog.data.feeds.some((feed) => feed.lastError)) toast('索引已刷新');
  if (active.id === 'discover-search') {
    const input = document.getElementById('discover-search');
    input?.focus({ preventScroll: true });
    input?.setSelectionRange(active.selectionStart, active.selectionEnd);
  }
}

async function previewDiscover(entry) {
  const modal = { type: 'discover', entry, controller: new AbortController() };
  openModal(modal);
  try {
    modal.preview = await api.previewDiscover(entry.key, modal.controller.signal);
  } catch (error) {
    modal.error = error.message;
  }
  if (ui.modal !== modal) return;
  renderModalRoot();
  focusModal();
}

async function importDiscover() {
  const { entry, preview } = ui.modal;
  const result = await withBusy('正在导入到 Hub', entry.name,
    ({ signal }) => api.importDiscover(entry.key, preview.head, signal), { cancellable: true });
  if (!result.ok) {
    if (result.error.name !== 'AbortError') {
      if (result.error.status === 409) loadDiscover();
      return setModalError(result.error.message);
    }
    closeModal();
    toastError(result.error);
    const latest = await withBusy('正在确认导入结果', entry.name, () => api.getState(true));
    if (!latest.ok) return toastError(latest.error);
    ui.discover.data = null;
    applySnapshot(latest.value, { invalidateDetails: true });
    return;
  }
  closeModal();
  // Update the imported card before rendering the new snapshot and re-reading the local catalog.
  const current = ui.discover.data?.skills.find((s) => s.key === entry.key);
  if (current) Object.assign(current, { status: 'installed', rel: result.value.rel });
  ui.discover.imported = result.value.rel;
  applySnapshot(result.value.state, { invalidateDetails: true });
  window.scrollTo(0, 0);
  openModal({ type: 'activate', rels: [result.value.rel] });
}

function desktop(action, rel) {
  return api.request('/api/desktop', { method: 'POST', body: { action, rel } });
}

async function inspectSkill(rel) {
  closeModal();
  if (!snapshot.skills.some((s) => s.rel === rel)) await refreshState();
  if (!snapshot.skills.some((s) => s.rel === rel)) return toast('Hub 中找不到这个 Skill', 'error');
  resetFilters();
  Object.assign(ui, { tab: 'skills', selectedRel: rel, inspectorOpen: true });
  renderAll({ preserveScroll: false });
  window.scrollTo(0, 0);
}

function browseRepository(origin) {
  closeModal();
  return openRepository(origin, {
    onInspect: inspectSkill,
    async onImported(rels) {
      const fresh = await withBusy('正在确认导入结果', '', () => api.getState(true));
      if (!fresh.ok) return toastError(fresh.error);
      applySnapshot(fresh.value, { invalidateDetails: true });
      if (rels.length) openModal({ type: 'activate', rels });
    },
  });
}

async function activateImported(form) {
  const modal = ui.modal;
  modal.selected = new FormData(form).getAll('targets');
  if (!modal.selected.length) return;
  const result = await withBusy('正在启用 Skill', '', async ({ setDetail }) => {
    const errors = [];
    let state = snapshot;
    for (const id of modal.selected) {
      const target = state.targets.find((t) => t.id === id);
      for (const rel of modal.rels) {
        if (state.skills.find((s) => s.rel === rel)?.enabled.includes(id)) continue;
        const label = rel + ' · ' + target.label;
        setDetail(label);
        try {
          state = (await api.setLink(rel, id, true)).state;
        } catch (error) {
          errors.push(label + ' — ' + error.message);
        }
      }
    }
    return { state, errors };
  });
  if (!result.ok) return toastError(result.error);
  modal.errors = result.value.errors;
  if (!modal.errors.length) {
    closeModal();
    toast('已在所选 Target 启用');
  }
  applySnapshot(result.value.state);
  if (modal.errors.length) focusModal();
}

async function toggleLink(el) {
  if (mutationBusy) return;
  const rel = el.dataset.skill;
  const source = el.dataset.source;
  const group = source ? snapshot.skills.filter((s) => s.source === source).map((s) => s.rel) : undefined;
  const target = el.dataset.target;
  const enabled = el.dataset.next === '1';
  mutationBusy = true;
  try {
    const data = await api.setLink(rel, target, enabled, source, group);
    applySnapshot(data.state);
    toast(data.message || (enabled ? '已启用' : '已停用'), 'success');
  } catch (error) {
    toastError(error);
    if (group) {
      mutationBusy = false;
      await refreshState();
    }
  } finally {
    mutationBusy = false;
  }
}

async function openCommitModal() {
  if (!snapshot || snapshot.changes.length === 0) {
    toast('没有可提交的变更', 'info');
    return;
  }
  if (mutationBusy || ui.busy) return;
  mutationBusy = true;
  try {
    const data = await api.getScope();
    openModal({ type: 'commit', scope: data.scope || [], message: '', error: '' });
  } catch (error) {
    toastError(error);
  } finally {
    mutationBusy = false;
  }
}

function selectChange(path) {
  if (ui.selectedChange === path) return;
  ui.selectedChange = path;
  ui.diff = null;
  renderAll({ preserveScroll: true, preserveDiff: false });
}

async function checkStaleness() {
  const result = await withBusy(
    '检查上游更新',
    '每个 Upstream 来源只拉取一次，不会修改本地内容',
    api.staleness, { cancellable: true },
  );
  if (!result.ok) {
    toastError(result.error);
    return;
  }
  const data = result.value;
  ui.stale = Object.fromEntries((data.staleness || []).map((entry) => [entry.name, entry]));
  applySnapshot(data.state);
  toast(data.message || '检查完成', 'success');
}

async function updateAll() {
  const result = await withBusy(
    '更新全部 Upstream',
    '只做 fast-forward；本地有改动的 Skill 会被跳过',
    ({ signal, setDetail }) => api.updateAllStream({
      signal,
      onProgress: (event) => setDetail(event.stage === 'updating'
        ? `已完成 ${event.index}/${event.total} · 正在更新 ${event.name}`
        : event.stage === 'saving' ? '正在保存同步记录…' : event.message, event),
    }),
    { cancellable: true },
  );
  if (!result.ok) {
    if (result.error.name === 'AbortError') {
      toast('已取消更新，已完成的更改将保留。', 'info');
      ui.stale = {};
      applySnapshot(await api.getState(true), { invalidateDetails: true });
      return;
    }
    toastError(result.error);
    return;
  }
  const data = result.value;
  ui.stale = {};
  applySnapshot(data.state, { invalidateDetails: true });
  if (data.report) {
    openModal({ type: 'report', report: data.report });
  } else {
    toast(data.message || '更新完成', 'success');
  }
}

async function syncHub(kind) {
  const isPull = kind === 'pull';
  const result = await withBusy(
    isPull ? '拉取 Hub' : '推送 Hub',
    isPull ? 'git pull --ff-only' : 'git push',
    () => (isPull ? api.pull() : api.push()),
  );
  if (!result.ok) {
    toastError(result.error);
    return;
  }
  applySnapshot(result.value.state, { invalidateDetails: true });
  toast(result.value.message || (isPull ? 'Hub 已更新' : 'Hub 已推送'), 'success');
}

async function handleAction(el) {
  const action = el.dataset.action;
  switch (action) {
    case 'nav':
      goTab(el.dataset.tab, el.dataset.target || null);
      break;
    case 'star': {
      const rel = el.dataset.skill;
      const item = itemFor(ui.library, rel);
      await savePersonal({ action: 'organize', skill: rel, item: { ...item, favorite: !item.favorite } });
      const star = document.querySelector(`.star[data-skill="${cssEscape(rel)}"]`);
      star?.focus({ preventScroll: true });
      return;
    }
    case 'favorites':
      ui.favorites = !ui.favorites;
      return renderAll();
    case 'organize':
      return organize(snapshot, ui.library, ui.selectedRel, savePersonal);
    case 'profiles': {
      const fresh = await withBusy('读取场景', '', () => Promise.all([api.getState(), readLibrary()]));
      if (!fresh.ok) return toastError(fresh.error);
      [snapshot, ui.library] = fresh.value;
      renderAll();
      return openProfiles(snapshot, ui.library, savePersonal, async count => {
        try {
          applySnapshot(await api.getState());
          toast(`场景已应用，已更改 ${count} 条链接`);
        } catch (error) { toastError(error); }
      });
    }
    case 'manage-feeds':
      return openFeeds(async () => {
        applySnapshot(await api.getState());
        await ui.discover.pending;
      });
    case 'browse-repo':
      return browseRepository(ui.modal?.entry || (ui.tab === 'skills'
        ? snapshot.skills.find((sk) => sk.rel === ui.selectedRel).upstream : {}));
    case 'remote-files':
      return openFiles({ entry: ui.modal.entry, preview: ui.modal.preview });
    case 'read-skill':
      return openFiles({ rel: el.dataset.skill, documentOnly: true });
    case 'local-files': {
      const rel = ui.selectedRel;
      return openFiles({ rel, onReveal: ui.desktop ? () => desktop('reveal', rel) : undefined });
    }
    case 'choose-hub': {
      el.disabled = true;
      try {
        const { path } = await desktop('choose');
        if (path) document.querySelector('#setup-hub').value = path;
      } finally {
        el.disabled = false;
      }
      break;
    }
    case 'open-hub':
      return desktop('hub');
    case 'reveal-skill':
      return desktop('reveal', ui.selectedRel);
    case 'open-document':
      return desktop('document', ui.selectedRel);
    case 'copy-path': {
      const path = ui.modal?.type === 'about' ? snapshot.hub : snapshot.hub.replace(/\/$/, '') + '/' + ui.selectedRel;
      await navigator.clipboard.writeText(path);
      toast('已复制路径');
      break;
    }
    case 'about':
      openModal({ type: 'about' });
      break;
    case 'read-discover':
      return loadDiscover();
    case 'refresh-discover':
      return loadDiscover(true);
    case 'clear-discover':
      Object.assign(ui.discover, { search: '', status: '', feed: '', tag: '' });
      document.getElementById('discover').innerHTML = renderDiscover(ui.discover);
      focusSearch();
      break;
    case 'preview-discover':
      return previewDiscover(ui.discover.data.skills.find((s) => s.key === el.dataset.key));
    case 'import-discover':
      return importDiscover();
    case 'focus-target':
      if (el.dataset.target && el.dataset.target !== ui.targetFocus) {
        ui.targetFocus = el.dataset.target;
        renderAll();
      }
      break;
    case 'toggle-link':
      await toggleLink(el);
      break;
    case 'select-skill':
      selectSkill(el.dataset.skill);
      break;
    case 'filter':
      if (ui.filter !== el.dataset.filter) {
        ui.filter = el.dataset.filter;
        updateSkillsResults();
      }
      break;
    case 'clear-filters':
      resetFilters();
      renderAll({ preserveScroll: false });
      break;
    case 'close-inspector':
      ui.inspectorOpen = false;
      document.querySelector('#inspector-root')?.classList.remove('is-open');
      break;
    case 'retry-detail':
      if (ui.selectedRel) {
        detailCache.delete(ui.selectedRel);
        ensureDetail(ui.selectedRel);
      }
      break;
    case 'preview':
    case 'delete-plan': {
      const skill = snapshot.skills.find((item) => item.rel === el.dataset.skill);
      const deleting = action === 'delete-plan';
      const result = await withBusy(deleting ? '检查删除范围' : '预览上游差异', skill.rel,
        ({ signal }) => deleting ? api.deletePlan(skill.rel) : api.preview(skill.rel, signal), { cancellable: !deleting });
      if (!result.ok) return toastError(result.error);
      openModal({ type: action, skill, plan: result.value, diffs: new Map(), controller: new AbortController() });
      break;
    }
    case 'update-skill':
      await applySkillAction(({ signal }) => api.updateSkill(el.dataset.skill, false, undefined, signal), el.dataset.skill, true);
      break;
    case 'confirm-force':
      ui.modal.force = true;
      renderModalRoot();
      focusModal();
      break;
    case 'open-plugins': {
      const result = await withBusy('读取 Codex 插件', '本地配置与插件清单', api.codexPlugins);
      if (!result.ok) return toastError(result.error);
      openModal({ type: 'plugins', plugins: result.value });
      break;
    }
    case 'toggle-plugin': {
      const plugin = ui.modal.plugins.find((p) => p.id === el.dataset.id);
      const enabled = !plugin.enabled;
      const result = await withBusy('保存插件设置', plugin.id, () => api.setCodexPlugin(plugin.id, enabled));
      if (!result.ok) return toastError(result.error);
      plugin.enabled = enabled;
      el.setAttribute('aria-checked', String(enabled));
      el.classList.toggle('is-on', enabled);
      el.closest('.switch-row').classList.toggle('is-on', enabled);
      el.focus();
      toast(result.value.message, 'success');
      break;
    }
    case 'open-backups': {
      const result = await withBusy('读取备份', snapshot.hub, api.backups);
      if (!result.ok) return toastError(result.error);
      openModal({ type: 'backups', backups: result.value });
      break;
    }
    case 'delete-backup':
    case 'cancel-backup-delete':
      ui.modal.deleting = ui.modal.backups.find((b) => b.id === el.dataset.id);
      ui.modal.error = '';
      renderModalRoot();
      focusModal();
      break;
    case 'confirm-backup-delete': {
      const backup = ui.modal.deleting;
      const result = await withBusy('删除备份', backup.skillRel, () => api.deleteBackup(backup.id));
      if (!result.ok) return setModalError(result.error.message);
      ui.modal.backups = ui.modal.backups.filter((b) => b.id !== backup.id);
      ui.modal.deleting = null;
      ui.modal.error = '';
      renderModalRoot();
      focusModal();
      toast(result.value.message, 'success');
      break;
    }
    case 'restore-backup': {
      const backup = ui.modal.backups.find((b) => b.id === el.dataset.id);
      const result = await withBusy('恢复备份', backup.skillRel, () => api.restoreBackup(backup.id));
      if (!result.ok) return setModalError(result.error.message);
      for (const item of ui.modal.backups) {
        if (item.skillRel === backup.skillRel) item.blocked = item.id === backup.id ? '已恢复' : '原路径已占用';
      }
      ui.modal.error = '';
      ui.stale = {};
      applySnapshot(result.value.state, { invalidateDetails: true });
      focusModal();
      toast(result.value.message, 'success');
      break;
    }
    case 'prune':
      openModal({ type: 'prune' });
      break;
    case 'edit-upstream': {
      const skill = snapshot?.skills.find((candidate) => candidate.rel === el.dataset.skill);
      if (skill) {
        openModal({
          type: 'upstream',
          rel: skill.rel,
          source: skill.upstream?.source || '',
          ref: skill.upstream?.ref || '',
          path: skill.upstream?.path || '',
          error: '',
        });
      }
      break;
    }
    case 'adopt-group': {
      const { target, source } = el.dataset;
      const entries = snapshot.targets.find((t) => t.id === target).entries
        .filter((entry) => entry.source === source && entry.kind === 'foreign-dir' && !entry.conflict).map((entry) => entry.name);
      openModal({ type: 'adopt', targetId: target, source, entries });
      break;
    }
    case 'open-adopt':
      openModal({ type: 'adopt', targetId: el.dataset.target, entry: el.dataset.entry });
      break;
    case 'open-remove':
      openModal({ type: 'remove-link', targetId: el.dataset.target, entry: el.dataset.entry });
      break;
    case 'clone-all':
      return cloneAll(document.querySelector('#clone-url').value.trim());
    case 'open-clone':
      openModal({ type: 'clone', url: '', error: '' });
      break;
    case 'open-commit':
      await openCommitModal();
      break;
    case 'select-change':
      selectChange(el.dataset.path);
      break;
    case 'check-staleness':
      await checkStaleness();
      break;
    case 'update-all':
      await updateAll();
      break;
    case 'hub-pull':
      await syncHub('pull');
      break;
    case 'hub-push':
      await syncHub('push');
      break;
    case 'inspect-skill':
      return inspectSkill(el.dataset.skill);
    case 'toggle-theme':
      toggleTheme();
      break;
    case 'show-help':
      openModal({ type: 'help' });
      break;
    case 'refresh':
      return rescan();
    case 'close-modal':
      closeModal();
      break;
    default:
      break;
  }
}

// ---------------------------------------------------------------------------
// Forms
// ---------------------------------------------------------------------------

async function applySkillAction(task, rel, cancellable = false) {
  const result = await withBusy('正在应用更改', rel, task, { cancellable });
  if (!result.ok) {
    if (result.error.name === 'AbortError') {
      closeModal();
      toastError(result.error);
      applySnapshot(await api.getState(true), { invalidateDetails: true });
      return;
    }
    if (rel && !ui.modal && result.error.status === 409) {
      toastError(result.error);
      return handleAction({ dataset: { action: 'preview', skill: rel } });
    }
    return ui.modal ? setModalError(result.error.message) : toastError(result.error);
  }
  ui.modal = null;
  lastFocus = null;
  ui.stale = {};
  applySnapshot(result.value.state, { invalidateDetails: true });
  toast(result.value.message, 'success');
}

async function handleSubmit(form) {
  const type = form.dataset.form;
  if (!type || !ui.modal) return;
  if (ui.busy) return;

  if (type === 'skill-action') {
    const { type: action, skill, plan, force } = ui.modal;
    if (action === 'prune') return applySkillAction(api.prune);
    if (action === 'delete-plan') {
      const dirty = plan.dirtyFiles.length > 0;
      if (dirty && new FormData(form).get('name') !== skill.name) return setModalError('名称不匹配，请重新输入。');
      return applySkillAction(() => api.deleteSkill(skill.rel, dirty), skill.rel);
    }
    return applySkillAction(({ signal }) => api.updateSkill(skill.rel, !!force, plan.targetSha, signal), skill.rel, true);
  }

  if (type === 'adopt') {
    const modal = ui.modal;
    const result = await withBusy(
      '正在收编真实目录',
      '移入 Hub，并在 Target 原位置建立直链',
      () => api.adopt(modal),
    );
    if (!result.ok) {
      if (modal.entries) {
        closeModal();
        await refreshState();
      }
      toastError(result.error);
      return;
    }
    ui.modal = null;
    lastFocus = null;
    applySnapshot(result.value.state, { invalidateDetails: true });
    toast(result.value.message || '已收编', 'success');
    return;
  }

  if (type === 'remove-link') {
    const modal = ui.modal;
    const result = await withBusy(
      '正在移除链接',
      '只删除链接，不删除它指向的内容',
      () => api.removeLink(modal.targetId, modal.entry),
    );
    if (!result.ok) {
      toastError(result.error);
      return;
    }
    ui.modal = null;
    lastFocus = null;
    applySnapshot(result.value.state, { invalidateDetails: true });
    toast(result.value.message || '链接已移除', 'success');
    return;
  }

  if (type === 'commit') {
    const modal = ui.modal;
    const data = new FormData(form);
    const message = String(data.get('message') || '');
    modal.message = message;
    if (!message.trim()) {
      setModalError('请输入提交说明');
      return;
    }
    const result = await withBusy(
      '正在提交 Hub 变更',
      'git add -A，然后提交刚才确认的完整范围',
      () => api.commit(message, modal.scope || []),
    );
    if (!result.ok) {
      if (result.error.payload?.scope) {
        modal.scope = result.error.payload.scope;
      }
      setModalError(result.error.message);
      return;
    }
    ui.modal = null;
    lastFocus = null;
    applySnapshot(result.value.state, { invalidateDetails: true });
    toast(result.value.message || '已提交', 'success');
    return;
  }

  if (type === 'upstream') {
    const modal = ui.modal;
    const source = String(new FormData(form).get('source') || '').trim();
    modal.source = source;
    modal.ref = form.elements.ref.value.trim();
    modal.path = form.elements.path.value.trim();
    const result = await withBusy(
      '正在保存 Upstream',
      '更新 Hub 里的 skillsend.toml',
      () => api.setUpstream(modal.rel, source, modal.ref, modal.path),
    );
    if (!result.ok) {
      setModalError(result.error.message);
      return;
    }
    ui.modal = null;
    lastFocus = null;
    ui.stale = {};
    applySnapshot(result.value.state);
    toast(result.value.message || 'Upstream 已保存', 'success');
    return;
  }

  if (type === 'activate') return activateImported(form);
  if (type === 'clone') {
    const source = form.elements.url.value.trim();
    if (!source) return setModalError('请输入 Git URL');
    if (!source.startsWith('https://')) return setModalError('请选择公开 HTTPS 仓库，其他 Git 地址可使用整仓导入。');
    return browseRepository({ source });
  }
}

async function cloneAll(url) {
  if (!url) return setModalError('请输入 Git URL');
  const result = await withBusy('正在克隆并导入 Skill', '整仓克隆后导入 Hub', () => api.clone(url));
  if (!result.ok) return setModalError(result.error.message);
  closeModal();
  applySnapshot(result.value.state, { invalidateDetails: true });
  openModal({ type: 'activate', rels: result.value.imported });
}

// ---------------------------------------------------------------------------
// Events
// ---------------------------------------------------------------------------

document.addEventListener('click', (event) => {
  if (event.target.closest?.('dialog') || document.querySelector('dialog[open]')) return;
  const target = event.target;
  if (!(target instanceof Element)) return;

  if (target.matches('[data-backdrop="modal"]')) {
    closeModal();
    return;
  }

  const actionEl = target.closest('[data-action]');
  if (!actionEl) return;
  if (actionEl.dataset.action === 'cancel-operation') {
    actionEl.disabled = true;
    ui.busy.detail = '正在取消…';
    renderBusyOverlay();
    ui.busy.controller.abort();
    return;
  }
  if (ui.busy) return;
  event.preventDefault();
  handleAction(actionEl).catch((error) => toastError(error));
});

modalRoot.addEventListener('toggle', async (event) => {
  const row = event.target;
  if (!row.open) return;
  if (row.matches('details[data-backup]')) {
    const panel = row.querySelector('.backup-files');
    try {
      const { files, bytes } = await api.backupFiles(row.dataset.backup);
      panel.textContent = [files.length + ' 个文件 · ' + fmtBytes(bytes), ...files].join('\n');
    } catch (error) {
      panel.textContent = error.message;
    }
    return;
  }
  if (!row.matches('details[data-diff-index]')) return;
  const modal = ui.modal;
  const path = modal.plan.changedFiles[row.dataset.diffIndex].path;
  const panel = row.querySelector('.preview-diff');
  if (!modal.diffs.has(path)) {
    modal.diffs.set(path, api.upstreamDiff(modal.skill.rel, modal.plan.targetSha, path, modal.controller.signal));
  }
  try {
    const { diff } = await modal.diffs.get(path);
    panel.innerHTML = renderDiffText(diff);
  } catch (error) {
    modal.diffs.delete(path);
    panel.textContent = error.message;
  }
}, true);

document.addEventListener('submit', (event) => {
  if (event.target.closest?.('dialog') || document.querySelector('dialog[open]')) return;
  const form = event.target;
  if (!(form instanceof HTMLFormElement) || !form.dataset.form) return;
  event.preventDefault();
  if (form.dataset.form === 'setup') {
    handleSetup(form).catch((error) => showSetupError(form, error.message));
    return;
  }
  handleSubmit(form).catch((error) => toastError(error));
});

document.addEventListener('change', (event) => {
  if (event.target.closest?.('dialog') || document.querySelector('dialog[open]')) return;
  const radio = event.target;
  if (radio.dataset.libraryFilter) {
    ui[radio.dataset.libraryFilter] = radio.selectedOptions[0].hasAttribute('data-ungrouped') ? null : radio.value;
    return renderAll();
  }
  if (radio.matches('[name="targets"]')) {
    radio.form.querySelector('[type="submit"]').disabled = !radio.form.querySelector(':checked');
    return;
  }
  if (!radio.matches('.group-targets input')) return;
  ui.groupTargets.set(radio.dataset.source, radio.value);
  updateSkillsResults(true);
  const next = document.querySelector('#skill-list');
  next.querySelector(`input[data-source="${cssEscape(radio.dataset.source)}"]:checked`)?.focus({ preventScroll: true });
});

document.addEventListener('input', (event) => {
  if (event.target.closest?.('dialog') || document.querySelector('dialog[open]')) return;
  const target = event.target;
  if (!(target instanceof HTMLElement)) return;
  if (target.id === 'discover-search' || target.dataset.discoverFilter) {
    ui.discover[target.dataset.discoverFilter || 'search'] = target.value;
    document.getElementById('discover-results').innerHTML = renderDiscoverResults(ui.discover);
    return;
  }
  if (target.id === 'skill-search') {
    ui.search = target.value;
    updateSkillsResults();
    return;
  }
  if (!ui.modal) return;
  if (target.id === 'commit-message' && ui.modal.type === 'commit') {
    ui.modal.message = target.value;
  } else if (target.id === 'upstream-source' && ui.modal.type === 'upstream') {
    ui.modal.source = target.value;
  } else if (target.id === 'clone-url' && ui.modal.type === 'clone') {
    ui.modal.url = target.value;
  }
});

document.addEventListener('keydown', (event) => {
  if (event.target.closest?.('dialog') || document.querySelector('dialog[open]')) return;
  if (ui.busy) return;
  const target = event.target;
  const typing =
    target instanceof HTMLElement &&
    (target.matches('input, textarea, select') || target.isContentEditable);

  if (ui.modal) {
    if (event.key === 'Escape') {
      event.preventDefault();
      closeModal();
      return;
    }
    if (event.key === 'Tab') trapModalFocus(event);
    return;
  }

  if (typing) {
    if (event.key === 'Escape' && (target.id === 'skill-search' || target.id === 'discover-search')) {
      if (target.value) {
        event.preventDefault();
        target.value = '';
        target.dispatchEvent(new Event('input', { bubbles: true }));
      } else {
        target.blur();
      }
    }
    return;
  }
  if (event.metaKey || event.ctrlKey || event.altKey) return;

  const row = target instanceof Element ? target.closest('.skill-row[data-action="select-skill"]') : null;
  if (row && target === row && (event.key === 'Enter' || event.key === ' ')) {
    event.preventDefault();
    selectSkill(row.dataset.skill, { focusRow: true });
    return;
  }

  if (/^[1-4]$/.test(event.key)) {
    const map = { '1': 'skills', '2': 'targets', '3': 'hub', '4': 'discover' };
    event.preventDefault();
    goTab(map[event.key]);
    return;
  }
  if (event.key === '/') {
    event.preventDefault();
    if (ui.tab !== 'skills' && ui.tab !== 'discover') {
      goTab('skills');
      requestAnimationFrame(() => focusSearch());
    } else {
      focusSearch();
    }
    return;
  }
  if (event.key === 'j' || event.key === 'k') {
    if (ui.tab !== 'skills') return;
    const visible = visibleSkills(snapshot, ui);
    if (!visible.length) return;
    event.preventDefault();
    let index = visible.findIndex((skill) => skill.rel === ui.selectedRel);
    if (index < 0) index = 0;
    index += event.key === 'j' ? 1 : -1;
    index = Math.max(0, Math.min(visible.length - 1, index));
    selectSkill(visible[index].rel, { focusRow: true });
    return;
  }
  if (event.key === 't') {
    toggleTheme();
    return;
  }
  if (event.key === 'r') {
    event.preventDefault();
    if (booted) rescan().catch(toastError);
    return;
  }
  if (event.key === '?') {
    event.preventDefault();
    openModal({ type: 'help' });
    return;
  }
  if (event.key === 'Escape' && ui.tab === 'skills' && ui.inspectorOpen && window.innerWidth < 1180) {
    ui.inspectorOpen = false;
    document.querySelector('#inspector-root')?.classList.remove('is-open');
  }
});

function focusSearch() {
  const input = document.querySelector('#skill-search, #discover-search');
  if (input instanceof HTMLInputElement) {
    input.focus();
    input.select();
  }
}

function trapModalFocus(event) {
  const modal = modalRoot.querySelector('.modal');
  if (!modal) return;
  const focusable = [...modal.querySelectorAll(
    'a[href], summary, button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])',
  )].filter((element) => element instanceof HTMLElement && element.offsetParent !== null);
  if (!focusable.length) return;
  const first = focusable[0];
  const last = focusable[focusable.length - 1];
  const active = document.activeElement;
  if (event.shiftKey) {
    if (active === first || !modal.contains(active)) {
      event.preventDefault();
      last.focus();
    }
  } else if (active === last || !modal.contains(active)) {
    event.preventDefault();
    first.focus();
  }
}

window.addEventListener('hashchange', () => {
  const tab = readTab();
  if (tab !== ui.tab) {
    goTab(tab);
  }
});

// ---------------------------------------------------------------------------
// Boot
// ---------------------------------------------------------------------------

async function boot() {
  try {
    const info = await api.request('/api/app');
    ui.desktop = info.desktop;
    ui.version = info.version;
    snapshot = await api.getState();
    normalizeSelection();
    await loadPersonal();
    booted = true;
    renderAll({ preserveScroll: false });
    window.scrollTo(0, 0);
    startPolling();
  } catch (error) {
    if (error.payload?.needsSetup) {
      renderSetup(error.payload);
      return;
    }
    renderFatal(error);
  }
}

function renderSetup(payload) {
  const suggested = payload.suggestedHub || '';
  const reason = payload.setupReason
    ? `<div class="callout tone-warn">${icon('info', 16)}<p>${esc(payload.setupReason)}</p></div>`
    : '';
  const targets = (payload.targetPaths || [])
    .map(
      (target) =>
        `<span class="setup-target"><span class="setup-target-dot"></span><code>${esc(target)}</code></span>`,
    )
    .join('');
  appEl.innerHTML = `<div class="setup-screen">
    <div class="setup-panel">
      <div class="setup-intro">
        <div class="setup-brand">
          <img class="brand-mark" src="/assets/favicon.svg" alt="">
          <span class="setup-wordmark">skillberth</span>
        </div>
        <p class="eyebrow"><span class="eyebrow-number">00</span><span>Welcome</span></p>
        <h1>Your skills,<br><span>in one place</span><span class="title-period">.</span></h1>
        <p class="lede">Hub 是唯一存放 Skill 实体的本地 git 仓库。Skill 仍通过 per-skill 直链交给 Target，内容和控制权都留在你手里。</p>
        <div class="setup-targets">
          <p class="rail-eyebrow">Targets</p>
          ${targets || '<span class="quiet">没有配置 Target</span>'}
        </div>
      </div>
      <div class="setup-form-card">
        <p class="eyebrow">First run</p>
        <h2>先选择你的 Hub</h2>
        <p class="setup-copy">选一个已经存在的文件夹。它可以是一个 git 仓库，也可以是空文件夹——之后可以从 Skills 页导入，也可以把它交给 git 管理。</p>
        ${reason}
        <form data-form="setup" class="setup-form">
          <label class="field-label" for="setup-hub">Hub directory</label>
          <div class="setup-path">
            <input id="setup-hub" name="hub" type="text" value="${esc(suggested)}" placeholder="/Users/you/my_dev/skills" autocomplete="off" spellcheck="false" autofocus>
            ${ui.desktop ? '<button class="btn btn-ghost" type="button" data-action="choose-hub">选择文件夹</button>' : ''}
          </div>
          <p class="field-help">路径会保存到 <code>~/.config/skillsend/config.toml</code>。Skillberth 不会复制 Skill，也不会自动创建 Target 目录。</p>
          <p class="form-error" id="setup-error" hidden></p>
          <button class="btn btn-primary setup-submit" type="submit">${icon('arrowRight', 16)}<span>打开这个 Hub</span></button>
        </form>
      </div>
    </div>
  </div>`;
  requestAnimationFrame(() => {
    const input = document.querySelector('#setup-hub');
    if (input instanceof HTMLInputElement) {
      input.focus();
      const end = input.value.length;
      try {
        input.setSelectionRange(end, end);
      } catch {
        // no-op
      }
    }
  });
}

function showSetupError(form, message) {
  const error = form.querySelector('#setup-error');
  if (error instanceof HTMLElement) {
    error.hidden = false;
    error.innerHTML = `${icon('alert', 14)} <span>${esc(message)}</span>`;
  }
  const submit = form.querySelector('button[type="submit"]');
  if (submit instanceof HTMLButtonElement) submit.disabled = false;
}

async function handleSetup(form) {
  const input = form.querySelector('#setup-hub');
  const hub = input instanceof HTMLInputElement ? input.value.trim() : '';
  const error = form.querySelector('#setup-error');
  if (error instanceof HTMLElement) {
    error.hidden = true;
    error.textContent = '';
  }
  if (!hub) {
    showSetupError(form, '请输入 Hub 目录的路径');
    return;
  }
  const submit = form.querySelector('button[type="submit"]');
  if (submit instanceof HTMLButtonElement) submit.disabled = true;
  try {
    const data = await api.setup(hub);
    snapshot = data.state;
    detailCache.clear();
    await loadPersonal();
    booted = true;
    normalizeSelection();
    renderAll({ preserveScroll: false });
    window.scrollTo(0, 0);
    startPolling();
    toast(data.message || 'Hub 已设置', 'success');
  } catch (submitError) {
    showSetupError(form, submitError.message);
  }
}

function renderFatal(error) {
  appEl.innerHTML = `<div class="fatal">
    <div class="fatal-card">
      <img class="brand-mark" src="/assets/favicon.svg" alt="">
      <p class="eyebrow">Connection</p>
      <h1>打不开 Skillberth</h1>
      <p>${esc(error?.message || String(error))}</p>
      <button class="btn btn-primary" id="retry-boot">${icon('refresh', 16)}<span>重试连接</span></button>
    </div>
  </div>`;
  document.getElementById('retry-boot')?.addEventListener('click', () => location.reload());
}

function startPolling() {
  if (pollingStarted) return;
  pollingStarted = true;
  window.setInterval(() => {
    if (!booted || !snapshot || ui.busy || mutationBusy || ui.modal || document.hidden || document.querySelector('dialog[open]')) return;
    const active = document.activeElement;
    if (active && active !== document.body && active !== document.documentElement) return;
    refreshState();
  }, 6000);
}

boot();
