import { request } from './api.js';
import { esc, icon, itemFor } from './lib.js';

export const readLibrary = () => request('/api/library');
export const editLibrary = (revision, edit) =>
  request('/api/library', { method: 'POST', body: { revision, ...edit } });

function choices(snapshot, library) {
  const items = snapshot.skills.map(s => itemFor(library, s.rel));
  const unique = values => [...new Set(values.filter(Boolean))].sort((a,b) => a.localeCompare(b));
  return {
    groups: unique(items.map(item => item.group)),
    tags: unique(items.flatMap(item => item.tags || [])),
    stars: items.filter(item => item.favorite).length,
  };
}

export function libraryBar(snapshot, ui) {
  if (!ui.library) return '<button class="text-btn" data-action="refresh">个人设置无法读取 · 重试</button>';
  const { groups, tags, stars } = choices(snapshot, ui.library);
  function select(field, label, options) {
    return `<select aria-label="${label}" data-library-filter="${field}">
      <option value="">全部${label}</option>
      ${field === 'group' ? `<option value=" " data-ungrouped ${ui.group === null ? 'selected' : ''}>未分组</option>` : ''}
      ${options.map(name => `<option value="${esc(name)}" ${ui[field] === name ? 'selected' : ''}>${esc(name)}</option>`).join('')}
    </select>`;
  }
  return `<div class="library-bar">
    <button class="only-stars" data-action="favorites" aria-pressed="${ui.favorites}">${icon('star', 14)} 收藏 ${stars}</button>
    ${select('group', '分组', groups)}${select('tag', '标签', tags)}
    <button class="btn btn-ghost btn-small" data-action="profiles">${icon('layers', 14)}场景 · ${ui.library.profiles.length}</button>
  </div>`;
}

function panel(title, wide = false) {
  const d = document.createElement('dialog');
  d.className = 'modal library-panel' + (wide ? ' modal-wide' : '');
  d.setAttribute('aria-label', title);
  d.innerHTML = `<header class="modal-head"><h2>${esc(title)}</h2>
    <button type="button" class="icon-btn" data-close aria-label="关闭">${icon('x')}</button></header>
    <section class="modal-body"></section><div class="library-error" role="alert" hidden></div>
    <footer class="modal-foot"></footer>`;
  d.querySelector('[data-close]').onclick = () => d.close();
  d.onclose = () => d.remove();
  document.body.append(d);
  return d;
}

function errorMessage(d, message = '') {
  const el = d.querySelector('[role=alert]');
  el.textContent = message;
  el.hidden = !message;
}

export function organize(snapshot, library, rel, save) {
  const d = panel('分组与标签');
  const item = itemFor(library, rel);
  const { groups, tags } = choices(snapshot, library);
  d.querySelector('section').innerHTML = `<p class="modal-lede">${esc(rel)} · 仅保存在本机</p>
    <form id="organize">
      <label class="field-label" for="custom-group">分组</label>
      <input type="text" id="custom-group" list="known-groups" placeholder="输入或选择分组，留空移出分组" maxlength="64" value="${esc(item.group)}" autofocus>
      <datalist id="known-groups">${groups.map(g => `<option value="${esc(g)}"></option>`).join('')}</datalist>
      <label class="field-label" for="custom-tags">标签 · 用逗号分隔</label>
      <input type="text" id="custom-tags" placeholder="例如 写作，实验" value="${esc((item.tags || []).join('，'))}">
      <div class="suggest-tags">${tags.map(t => `<button type="button" class="text-btn" data-tag="${esc(t)}">#${esc(t)}</button>`).join('')}</div>
    </form>`;
  d.querySelector('footer').innerHTML = '<button class="btn btn-primary" form="organize">保存</button>';
  const input = d.querySelector('#custom-tags');
  const values = () => input.value.split(/[,，]/).map(t => t.trim()).filter(Boolean);
  d.querySelector('.suggest-tags').onclick = e => {
    const tag = e.target.dataset.tag;
    if (!tag) return;
    const current = values();
    input.value = (current.includes(tag) ? current.filter(t => t !== tag) : current.concat(tag)).join('，');
  };
  d.onsubmit = async event => {
    event.preventDefault();
    try {
      await save({ action: 'organize', skill: rel, item: { ...item, group: d.querySelector('#custom-group').value, tags: values() } });
      d.close();
    } catch (err) { errorMessage(d, err.message); }
  };
  d.showModal();
}

// Capture only currently present Targets and Skills. Future additions stay untouched.
export function currentRules(snapshot) {
  return snapshot.skills.flatMap(s => snapshot.targets.filter(t => !t.missing).map(t => ({
    skill: s.rel, target: t.id, mode: s.enabled.includes(t.id) ? 'on' : 'off',
  })));
}

function matrix(snapshot, profile) {
  const modes = new Map(profile.rules.map(r => [r.target + '/' + r.skill, r.mode]));
  const rows = new Set([...snapshot.skills.map(s => s.rel), ...profile.rules.map(r => r.skill)]);
  const live = new Map(snapshot.skills.map(s => [s.rel, s]));
  return `<table class="rule-grid"><thead><tr><th scope="col">Skill</th>
    ${snapshot.targets.map(t => `<th scope="col" title="${esc(t.path)}">${esc(t.label)}</th>`).join('')}
    </tr></thead><tbody>${[...rows].map(rel => {
      const sk = live.get(rel);
      return `<tr><th scope="row">${esc(rel)}${sk ? '' : '（缺失）'}</th>${snapshot.targets.map(t => {
        const mode = modes.get(t.id + '/' + rel) || '';
        const missing = !sk || t.missing;
        return `<td><select aria-label="${esc(rel)} · ${esc(t.label)}" data-rel="${esc(rel)}" data-target="${t.id}" data-mode="${mode}" ${missing && !mode ? 'disabled' : ''}>
          <option value="">${missing ? '不可用' : '保持'}</option>
          <option value="on" ${mode === 'on' ? 'selected' : ''}>启用</option>
          <option value="off" ${mode === 'off' ? 'selected' : ''}>停用</option>
        </select></td>`;
      }).join('')}</tr>`;
    }).join('')}</tbody></table>`;
}

export function openProfiles(snapshot, library, save, applied) {
  const d = panel('场景', true);
  const body = d.querySelector('section');
  const footer = d.querySelector('footer');
  let selected, review, busy = false;
  const op = (id, label, primary = false) =>
    `<button class="btn btn-small ${primary ? 'btn-primary' : 'btn-ghost'}" data-op="${id}">${label}</button>`;

  function list() {
    body.innerHTML = `<p class="modal-lede">保存一组 Target 开关，切换前先预览。未指定的链接保持原状。</p>
      ${library.profiles.map((p, i) => `<div class="scene-row" data-index="${i}">
        <strong>${esc(p.name)}</strong><span class="quiet">${p.rules.length} 条规则</span>
        ${op('remove','删除')}${op('edit','编辑')}${op('preview','预览并切换',true)}
      </div>`).join('') || '<p class="scene-empty">还没有场景。可从当前开关创建「论文科研」或「软件开发」等场景。</p>'}`;
    footer.innerHTML = op('capture','从当前开关创建') + op('new','新建场景',true);
  }

  function editor(profile) {
    body.innerHTML = `<div class="scene-fields">
        <input type="text" maxlength="64" placeholder="场景名称" aria-label="场景名称" value="${esc(profile.name)}">
        <input type="search" placeholder="搜索 Skill" aria-label="搜索场景中的 Skill">
      </div>
      <div class="scene-scroll">${matrix(snapshot, profile)}</div>
      <p class="quiet">保持 = 不操作。保存只更新本机场景，预览并确认后才会更改链接。</p>`;
    footer.innerHTML = op('back','返回') + op('save','保存场景',true);
    body.querySelector('input').focus();
    body.querySelector('input[type=search]').oninput = event => {
      const query = event.target.value.trim().toLowerCase();
      for (const row of body.querySelectorAll('tbody tr')) row.hidden = !row.cells[0].textContent.toLowerCase().includes(query);
    };
    body.onchange = e => { if (e.target.matches('select')) e.target.dataset.mode = e.target.value; };
  }

  const send = (action, extra) => request('/api/profiles/' + action, {
    method: 'POST', body: { name: selected.name, revision: library.revision, ...extra },
  });

  async function preview() {
    const plan = await send('preview');
    review = plan.review;
    body.innerHTML = `<h3>${esc(selected.name)}</h3>
      <p class="modal-lede">${plan.changes.length} 项变更 · ${plan.unchanged} 项已符合 · ${plan.blocked.length} 项冲突</p>
      ${plan.blocked.map(text => `<p class="form-error">${esc(text)}</p>`).join('')}
      ${plan.changes.map(c => `<div class="scene-row">
        <span class="mini-badge ${c.mode === 'on' ? 'tone-ok' : 'tone-warn'}">${c.mode === 'on' ? '启用' : '停用'}</span>
        <strong>${esc(c.skill)} · ${esc(snapshot.targets[c.target].label)}</strong><code>${esc(c.path)}</code></div>`).join('')}
      <p class="quiet">Codex 和 Antigravity 也会读取 Agents。切换只修改直链，不会删除 Skill。</p>`;
    footer.innerHTML = op('back','返回') + op('edit','编辑') +
      (plan.blocked.length || !plan.changes.length ? '' : op('apply','确认切换',true));
  }

  d.oncancel = e => { if (busy) e.preventDefault(); };
  d.addEventListener('click', async e => {
    const button = e.target.closest('[data-op]');
    if (!button || busy) return;
    const row = button.closest('[data-index]');
    if (row) selected = library.profiles[Number(row.dataset.index)];
    errorMessage(d);
    busy = true;
    d.querySelector('[data-close]').disabled = true;
    try {
      switch (button.dataset.op) {
        case 'back': return list();
        case 'new':
        case 'capture':
          selected = null;
          return editor({ name: '', rules: button.dataset.op === 'capture' ? currentRules(snapshot) : [] });
        case 'edit': return editor(selected);
        case 'remove':
          body.innerHTML = `<p>删除场景「${esc(selected.name)}」？已启用的链接会保留。</p>`;
          footer.innerHTML = op('back','取消') + op('delete','确认删除',true);
          return;
        case 'delete':
          library = await save({ action: 'delete', original: selected.name });
          return list();
        case 'save': {
          const rules = [...body.querySelectorAll('select')].filter(el => el.value).map(el => ({
            skill: el.dataset.rel, target: el.dataset.target, mode: el.value,
          }));
          const profile = { name: body.querySelector('input').value, rules };
          library = await save({ action: 'save', original: selected?.name, profile });
          return list();
        }
        case 'preview': return await preview();
        case 'apply': {
          const result = await send('apply', { review });
          d.close();
          return await applied(result.count);
        }
      }
    } catch (err) {
      if (button.dataset.op === 'apply') footer.innerHTML = op('back','返回') + op('preview','重新预览',true);
      errorMessage(d, err.message);
    } finally {
      busy = false;
      d.querySelector('[data-close]').disabled = false;
    }
  });
  list();
  d.showModal();
}
