import { request } from './api.js';
import { openFiles } from './files.js';
import { esc, fmtBytes, icon } from './lib.js';

const labels = { available: '可导入', installed: '已在 Hub', conflict: '同名冲突' };
const tones = { available: 'info', installed: 'ok', conflict: 'warn' };

const pageSize = 100;

export function repositoryRows(skills, search, selected, limit = pageSize) {
  const query = search.trim().toLowerCase();
  let html = '';
  let count = 0;
  for (const [index, { name, path, status }] of skills.entries()) {
    if (!`${name} ${path}`.toLowerCase().includes(query)) continue;
    if (++count > limit) return html + '<button class="btn btn-small btn-quiet" data-more>显示更多</button>';
    html += `<div class="repo-row">
      <input type="checkbox" data-index="${index}" aria-label="选择 ${esc(path || name)}" ${selected.has(index) ? 'checked' : ''} ${status === 'available' ? '' : 'disabled'}>
      <button data-preview="${index}" aria-label="预览 ${esc(path || name)}">
        <span><strong>${esc(name)}</strong><code title="${esc(path)}">${esc(path || '仓库根目录')}</code></span>
        <span class="mini-badge tone-${tones[status]}">${labels[status]}</span>
      </button>
    </div>`;
  }
  return html || '<p class="quiet">没有匹配的 Skill</p>';
}

export function openRepository({ source = '', ref = '' }, { onImported, onInspect }) {
  const dialog = document.createElement('dialog');
  dialog.className = 'modal repository';
  dialog.setAttribute('aria-label', '从 Git 仓库选取 Skill');
  dialog.innerHTML = `
    <header class="modal-head">
      <h2>从 Git 仓库选取 Skill</h2>
      <button class="icon-btn" aria-label="关闭" data-close>${icon('x')}</button>
    </header>
    <form>
      <input type="text" name="source" aria-label="HTTPS 仓库地址" placeholder="https://github.com/owner/skills" value="${esc(source)}" required autofocus>
      <input type="text" name="ref" aria-label="分支、标签或提交" placeholder="分支、标签或提交" value="${esc(ref)}">
      <button class="btn btn-primary">${icon('search', 15)} 扫描仓库</button>
    </form>
    <p class="quiet repo-status" role="status"></p>
    <div class="repo-layout" hidden>
      <div class="repo-picker">
        <label class="search-box">${icon('search', 15)}<input type="search" aria-label="搜索仓库 Skill" placeholder="搜索名称或路径"></label>
        <div class="repo-list"></div>
      </div>
      <section class="repo-detail" aria-label="预览" tabindex="0"></section>
    </div>
    <section class="repo-report" hidden></section>
    <footer class="modal-foot">
      <span class="quiet" role="status"></span>
      <button class="btn btn-ghost" data-cancel>取消</button>
      <button class="btn btn-primary" data-next hidden></button>
    </footer>`;
  const $ = (selector) => dialog.querySelector(selector);
  const form = $('form');
  const layout = $('.repo-layout');
  const search = $('input[type=search]');
  const list = $('.repo-list');
  const detail = $('.repo-detail');
  const status = $('.repo-status');
  const summary = $('footer span');
  const report = $('.repo-report');
  const cancel = $('[data-cancel]');
  const next = $('[data-next]');
  const selected = new Set();
  const reviewed = new Map();
  const imported = [];
  let controller, head, active, skills = [], limit = pageSize;
  let importing = false;

  document.body.append(dialog);
  dialog.showModal();
  function stop() {
    if (importing) controller.abort();
    else dialog.close();
  }
  cancel.onclick = $('[data-close]').onclick = stop;
  dialog.oncancel = (event) => {
    event.preventDefault();
    stop();
  };
  dialog.onclose = () => {
    controller?.abort();
    dialog.remove();
    if (!report.hidden) onImported(imported);
  };

  function reset() {
    controller?.abort();
    dialog.classList.remove('expanded');
    layout.hidden = next.hidden = true;
    active = head = null;
    selected.clear();
    reviewed.clear();
    skills = [];
    summary.textContent = '仅导入选中目录，不会自动启用或提交。';
    status.textContent = '输入公开 HTTPS 仓库地址。留空使用默认分支，首次扫描会在 Hub 外缓存整个仓库。';
  }
  reset();
  form.oninput = reset;
  form.onsubmit = async (event) => {
    event.preventDefault();
    reset();
    source = form.elements.source.value.trim();
    ref = form.elements.ref.value.trim();
    controller = new AbortController();
    const { signal } = controller;
    form.querySelector('button').disabled = true;
    status.textContent = '正在扫描仓库…';
    try {
      const result = await request('/api/repository/scan', { method: 'POST', body: { source, ref }, signal });
      if (signal.aborted) return;
      if (!result.skills.length) {
        status.textContent = '没有找到可识别的 SKILL.md，请检查仓库地址和分支。';
        return;
      }
      head = result.head;
      skills = result.skills.sort((a, b) => Number(b.status === 'available') - Number(a.status === 'available'));
      const count = skills.filter((item) => item.status === 'available').length;
      status.textContent = `${count} / ${skills.length} 项可导入 · ${ref || '默认分支'} · ${head}`;
      dialog.classList.add('expanded');
      layout.hidden = next.hidden = false;
      search.value = '';
      search.focus();
      detail.innerHTML = `<p class="quiet">${icon('file')} 选择左侧条目，核对文件与 SKILL.md。</p>`;
      resetList();
      update();
    } catch (error) {
      if (!signal.aborted) status.textContent = error.message;
    } finally {
      form.querySelector('button').disabled = false;
    }
  };
  if (source) form.requestSubmit();

  function drawList() {
    list.innerHTML = repositoryRows(skills, search.value, selected, limit);
    list.querySelector(`[data-preview="${active}"]`)?.setAttribute('aria-current', 'true');
  }
  function pending() {
    return [...selected].filter((i) => !reviewed.has(i));
  }
  function update() {
    const remaining = pending().length;
    const names = new Set([...selected].map((i) => skills[i].name));
    const duplicate = names.size !== selected.size;
    summary.textContent = duplicate ? '选中了同名 Skill，请只保留一个目录。'
      : `已选择 ${selected.size} 项 · 已预览 ${selected.size - remaining} 项`;
    next.disabled = duplicate || !selected.size;
    next.textContent = remaining ? `预览下一项 (${remaining})` : '导入到 Hub';
  }
  function resetList() {
    limit = pageSize;
    drawList();
    list.scrollTop = 0;
  }
  search.oninput = resetList;
  list.onchange = ({ target }) => {
    const i = Number(target.dataset.index);
    if (target.checked) selected.add(i);
    else selected.delete(i);
    update();
  };
  list.onclick = (event) => {
    if (event.target.closest('[data-more]')) {
      limit += pageSize;
      drawList();
      return;
    }
    const button = event.target.closest('[data-preview]');
    if (button) preview(Number(button.dataset.preview));
  };
  next.onclick = () => {
    const [i] = pending();
    if (i === undefined) runImport();
    else preview(i);
  };

  async function preview(index) {
    controller.abort();
    controller = new AbortController();
    const { signal } = controller;
    const entry = skills[index];
    const { name, path, rel } = entry;
    active = index;
    list.querySelector('[aria-current]')?.removeAttribute('aria-current');
    list.querySelector(`[data-preview="${index}"]`)?.setAttribute('aria-current', 'true');
    detail.innerHTML = '<p class="quiet" role="status">正在读取预览…</p>';
    try {
      const body = { name, path, source, ref, targetSha: head };
      const p = await request('/api/repository/preview', { method: 'POST', body, signal });
      if (signal.aborted) return;
      reviewed.set(index, p.fileToken);
      const scripts = p.files.filter((f) => f.isScript).length;
      detail.innerHTML = `<div class="repo-actions">
          <strong>${esc(name)}</strong>
          ${rel ? '<button class="btn btn-small btn-ghost" data-inspect>在 Skills 查看</button>' : ''}
          <button class="btn btn-small btn-ghost" data-files>${icon('folder', 15)} 浏览文件</button>
        </div>
        <p class="quiet">${esc(path || '仓库根目录')} · ${p.files.length} 个文件 · ${fmtBytes(p.totalBytes)}</p>
        ${scripts ? `<p class="repo-warning">${icon('alert', 14)} 包含 ${scripts} 个脚本，请先审阅代码。</p>` : ''}
        <pre class="discover-body"><code>${esc(p.body)}</code></pre>`;
      detail.scrollTop = 0;
      $('[data-files]').onclick = () => openFiles({ entry, preview: p });
      if (rel) $('[data-inspect]').onclick = () => { dialog.close(); onInspect(rel); };
      update();
    } catch (error) {
      if (!signal.aborted) detail.innerHTML = `<p class="form-error" role="alert">${esc(name)} · ${esc(error.message)}</p>`;
    }
  }

  async function runImport() {
    importing = true;
    controller.abort();
    controller = new AbortController();
    const { signal } = controller;
    form.hidden = layout.hidden = next.hidden = true;
    report.hidden = false;
    status.textContent = '正在核对上游提交并导入…';
    cancel.textContent = '停止导入';
    const items = [...selected].map((i) => ({ name: skills[i].name, path: skills[i].path, fileToken: reviewed.get(i) }));
    let completed = 0;
    summary.textContent = `0 / ${items.length}`;
    function onProgress({ name, rel, error }) {
      if (rel) imported.push(rel);
      report.insertAdjacentHTML('beforeend', `<p>${icon(error ? 'alert' : 'checkCircle', 16)}
        <strong>${esc(name)}</strong> ${esc(error || '已导入 Hub')}</p>`);
      summary.textContent = `${++completed} / ${items.length}`;
    }
    try {
      await request('/api/repository/import', { method: 'POST', body: { source, ref, head, skills: items }, signal, onProgress });
      status.textContent = `已导入 ${imported.length} 项 · ${completed - imported.length} 项未导入`;
    } catch (error) {
      status.textContent = signal.aborted ? '已停止导入，已完成项会保留。请在 Hub 核对结果。' : error.message;
    } finally {
      importing = false;
      cancel.textContent = imported.length ? '完成并选择 Target' : '关闭';
      cancel.focus();
    }
  }
}
