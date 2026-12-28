import { libraryBar } from './library.js';
import {
  activeLinkCount,
  changeMeta,
  esc,
  filterCounts,
  fmtBytes,
  icon,
  initials,
  itemFor,
  isWebURL,
  kindMeta,
  markTone,
  prettySource,
  shortPath,
  staleNote,
  targetAttention,
  timeAgo,
  upstreamCount,
  visibleSkills,
} from './lib.js';
import { renderDiscover, renderDiscoverPreview } from './discover.js';

const TAB_LABEL = { skills: 'Skills', targets: 'Targets', hub: 'Hub', discover: 'Discover' };

export function renderApp(snapshot, ui, detail) {
  return `<div class="shell">
    ${renderSidebar(snapshot, ui)}
    <main class="stage">
      ${renderTopbar(snapshot, ui)}
      ${renderView(snapshot, ui, detail)}
    </main>
  </div>`;
}

function targetIcon(label, size = 16) {
  if (label === 'Agents') return icon('robot', size);
  if (!['Claude', 'Codex', 'Antigravity'].includes(label)) return icon('target', size);
  return `<img src="/assets/${label.toLowerCase()}-color.svg" width="${size}" height="${size}" alt="">`;
}

function renderSidebar(snapshot, ui) {
  const attention = snapshot.targets.reduce((sum, target) => sum + targetAttention(target), 0);
  const targetItems = snapshot.targets
    .map((target) => {
      const warn = targetAttention(target) > 0 ? '<span class="rail-warn" aria-label="需要检查"></span>' : '';
      return `<button class="rail-target" data-action="nav" data-tab="targets" data-target="${esc(target.id)}" title="${esc(target.path)}">
        <span class="rail-target-icon">${targetIcon(target.label)}</span>
        <span class="rail-target-name">${esc(target.label)}</span>
        <span class="rail-target-count">${target.hubLinks}</span>${warn}
      </button>`;
    })
    .join('');

  return `<aside class="rail">
    <button class="brand" data-action="nav" data-tab="skills" aria-label="Skillberth — 回到 Skills">
      <img class="brand-mark" src="/assets/favicon.svg" alt="">
      <span class="brand-copy">
        <span class="brand-name">skillberth</span>
        <span class="brand-sub">local skill index</span>
      </span>
    </button>

    <nav class="nav" aria-label="主导航">
      ${navItem('skills', 'Skills', 'layers', snapshot.skills.length, ui)}
      ${navItem('targets', 'Targets', 'target', snapshot.targets.length, ui, attention)}
      ${navItem('hub', 'Hub', 'branch', snapshot.changes.length, ui)}
      ${navItem('discover', 'Discover', 'compass', null, ui)}
    </nav>

    <div class="rail-section">
      <p class="rail-eyebrow">Targets</p>
      <div class="rail-targets">${targetItems}</div>
    </div>

    <div class="rail-spacer"></div>

    <div class="rail-foot">
      <div class="rail-hub" title="${esc(snapshot.hub)}">
        <span class="rail-hub-label">Hub</span>
        <code>${esc(shortPath(snapshot.hub, snapshot.home))}</code>
      </div>
      <div class="rail-tools">
        ${ui.desktop ? `<button class="rail-tool" data-action="open-hub" title="在 Finder 中打开 Hub" aria-label="打开 Hub">${icon('folder', 17)}</button>` : ''}
        <button class="rail-tool" data-action="about" title="关于 Skillberth" aria-label="关于 Skillberth">${icon('info', 17)}</button>
        <button class="rail-tool" data-action="toggle-theme" title="切换主题 (t)" aria-label="切换主题">
          ${icon(ui.theme === 'dark' ? 'sun' : 'moon', 17)}
        </button>
        <button class="rail-tool" data-action="show-help" title="快捷键 (?)" aria-label="快捷键">
          ${icon('help', 17)}
        </button>
      </div>
    </div>
  </aside>`;
}

function navItem(tab, label, iconName, count, ui, attention = 0) {
  const active = ui.tab === tab;
  const warn = attention > 0 ? `<span class="nav-warn" title="${attention} 项需要检查"></span>` : '';
  return `<button class="nav-item ${active ? 'is-active' : ''}" data-action="nav" data-tab="${tab}" aria-label="${label}" ${active ? 'aria-current="page"' : ''}>
    ${icon(iconName, 18)}
    <span class="nav-label">${label}</span>
    ${warn}
    ${count === null ? '' : `<span class="nav-count">${count}</span>`}
  </button>`;
}

function renderTopbar(snapshot, ui) {
  return `<header class="topbar">
    <div class="crumbs">
      <span class="crumb-root">${esc(snapshot.hubName || 'Hub')}</span>
      <span class="crumb-slash">/</span>
      <span class="crumb-current">${TAB_LABEL[ui.tab] || 'Skills'}</span>
    </div>
    <div class="topbar-right">
      <span class="local-chip"><span class="local-dot"></span>Local only</span>
      <button class="btn btn-quiet btn-small" data-action="open-plugins" title="Codex 插件" aria-label="Codex 插件">${icon('layers', 15)}<span>Codex 插件</span></button>
      <button class="btn btn-quiet btn-small" data-action="open-backups">${icon('archive', 15)}<span>备份管理</span></button>
      <button class="btn btn-quiet btn-small" data-action="refresh" title="重新扫描 (r)">
        ${icon('refresh', 15)}<span>重新扫描</span>
      </button>
    </div>
  </header>`;
}

function renderView(snapshot, ui, detail) {
  if (ui.tab === 'discover') {
    const heading = renderPageHeading({
      number: '04', eyebrow: 'Catalog', title: 'Discover', titleId: 'discover-title',
      lede: '浏览本地索引，预览上游文件后只导入需要的 Skill。',
      actions: `<button class="btn btn-ghost" data-action="manage-feeds">${icon('layers', 15)}管理索引源</button>
        <button class="btn btn-primary" data-action="browse-repo">${icon('branch', 15)}浏览 Git 仓库</button>`,
    });
    return `<section class="view view-discover" aria-label="Discover">${heading}<div id="discover">${renderDiscover(ui.discover)}</div></section>`;
  }
  if (ui.tab === 'targets') return renderTargetsView(snapshot, ui);
  if (ui.tab === 'hub') return renderHubView(snapshot, ui);
  return renderSkillsView(snapshot, ui, detail);
}

function renderPageHeading({ number, eyebrow, title, titleId, lede, actions = '' }) {
  return `<header class="page-heading">
    <div class="heading-copy">
      <p class="eyebrow"><span class="eyebrow-number">${number}</span><span>${eyebrow}</span></p>
      <h1 id="${titleId}">${title}<span class="title-period">.</span></h1>
      <p class="lede">${lede}</p>
    </div>
    <div class="heading-actions">${actions}</div>
  </header>`;
}

// ---------------------------------------------------------------------------
// Skills
// ---------------------------------------------------------------------------

function renderSkillsView(snapshot, ui, detail) {
  const counts = filterCounts(snapshot);
  const actions = `
    <button class="btn btn-ghost" data-action="check-staleness">${icon('refresh', 16)}<span>检查上游</span></button>
    <button class="btn btn-primary" data-action="open-clone">${icon('plus', 16)}<span>从 Git 导入</span></button>`;
  const heading = renderPageHeading({
    number: '01',
    eyebrow: 'Library',
    title: 'Skills',
    titleId: 'skills-title',
    lede: 'Hub 里的全部 Skill。切换 Target 链接，让下一次对话立刻看见它。',
    actions,
  });

  const ledger = `<div class="ledger" aria-label="Skill 概览">
    <div class="ledger-item"><span class="ledger-value">${snapshot.skills.length}</span><span class="ledger-label">Skills</span></div>
    <div class="ledger-item"><span class="ledger-value">${activeLinkCount(snapshot)}</span><span class="ledger-label">活跃链接</span></div>
    <div class="ledger-item ${snapshot.changes.length ? 'is-warm' : ''}"><span class="ledger-value">${snapshot.changes.length}</span><span class="ledger-label">未提交文件</span></div>
    <div class="ledger-item"><span class="ledger-value">${upstreamCount(snapshot)}</span><span class="ledger-label">已记录 Upstream</span></div>
  </div>`;

  if (snapshot.skills.length === 0) {
    return `<section class="view view-skills" aria-labelledby="skills-title">
      ${heading}${ledger}
      <div class="empty-library">
        <span class="empty-illustration">${icon('layers', 34)}</span>
        <p class="eyebrow">Empty Hub</p>
        <h2>Hub 里还没有 Skill</h2>
        <p>把包含 <code>SKILL.md</code> 的文件夹放进 <code>${esc(shortPath(snapshot.hub, snapshot.home))}</code>，或者从 Git 导入一个已知仓库。</p>
        <div class="empty-actions">
          <button class="btn btn-ghost" data-action="nav" data-tab="discover">${icon('compass', 16)}发现 Skill</button>
          <button class="btn btn-primary" data-action="open-clone">${icon('plus', 16)}<span>从 Git 导入</span></button>
          <button class="btn btn-ghost" data-action="refresh">${icon('refresh', 16)}<span>重新扫描</span></button>
        </div>
      </div>
    </section>`;
  }

  return `<section class="view view-skills" aria-labelledby="skills-title">
    ${heading}${ledger}
    <div class="library-layout">
      <section class="library-pane" aria-label="Skill 列表">
        <div class="library-toolbar">
          <label class="search-box">
            ${icon('search', 17)}
            <input id="skill-search" type="search" placeholder="搜索 Skill、来源、分组或标签…" value="${esc(ui.search)}" autocomplete="off" spellcheck="false" aria-label="搜索 Skills">
            <kbd>/</kbd>
          </label>
          <div class="filter-chips" id="skill-filters" role="group" aria-label="筛选 Skills">
            ${renderSkillFilters(snapshot, ui)}
          </div>
        </div>
        ${libraryBar(snapshot, ui)}
        <div id="skill-results">${renderSkillResults(snapshot, ui)}</div>
      </section>
      <aside class="inspector ${ui.inspectorOpen ? 'is-open' : ''}" id="inspector-root" aria-label="Skill 详情">
        ${renderInspectorInner(snapshot, ui, detail)}
      </aside>
    </div>
  </section>`;
}

export function renderSkillFilters(snapshot, ui) {
  const counts = filterCounts(snapshot);
  const defs = [
    ['all', '全部', counts.all],
    ['linked', '已链接', counts.linked],
    ['unlinked', '未链接', counts.unlinked],
    ['dirty', '未提交', counts.dirty],
  ];
  return defs
    .map(
      ([key, label, count]) =>
        `<button class="filter-chip ${ui.filter === key ? 'is-active' : ''}" data-action="filter" data-filter="${key}" aria-pressed="${ui.filter === key}">${label}<span>${count}</span></button>`,
    )
    .join('');
}

export function renderSkillResults(snapshot, ui) {
  if (snapshot.skills.length === 0) return '';
  const visible = visibleSkills(snapshot, ui);
  const hasFilter = ui.favorites || ui.group === null || ui.group || ui.tag || !!ui.search.trim() || ui.filter !== 'all';
  const searchNote = ui.search.trim() ? `<span class="query-note">搜索 “${esc(ui.search.trim())}”</span>` : '';
  const clear = hasFilter
    ? `<button class="text-btn" data-action="clear-filters">清除</button>`
    : '';
  const meta = `<div class="list-meta">
    <span><strong>${visible.length}</strong> 个 Skill${searchNote ? ` · ${searchNote}` : ''}</span>
    ${clear}
  </div>`;

  if (visible.length === 0) {
    return `${meta}<div class="list-empty">
      <span class="list-empty-icon">${icon('search', 24)}</span>
      <h3>没有匹配的 Skill</h3>
      <p>换一个关键词，或者清除筛选再试一次。</p>
      <button class="btn btn-ghost btn-small" data-action="clear-filters">清除搜索与筛选</button>
    </div>`;
  }
  const all = groupBySource(snapshot.skills);
  const rows = [...groupBySource(visible)].map(([source, skills]) => {
    const group = all.get(source);
    const heading = source || all.size > 1 ? renderSkillGroup(snapshot, ui, source, group, skills.length) : '';
    return heading + skills.map((skill) => renderSkillRow(snapshot, ui, skill)).join('');
  }).join('');
  return `${meta}<div class="skill-list" id="skill-list" aria-label="Skills">${rows}</div>`;
}

function groupBySource(items) {
  const groups = new Map();
  for (const item of items) {
    if (!groups.has(item.source)) groups.set(item.source, []);
    groups.get(item.source).push(item);
  }
  return groups;
}

function renderSkillGroup(snapshot, ui, source, group, visibleCount) {
  const name = source ? prettySource(source).replace(/^github\.com\//, '') : '未标注来源';
  const count = visibleCount === group.length ? group.length : `显示 ${visibleCount} / 共 ${group.length}`;
  const title = `<strong title="${esc(name)}">${esc(name)} · ${count}</strong>`;
  const target = snapshot.targets.find((t) => t.id === ui.groupTargets.get(source)) || snapshot.targets.find((t) => !t.missing);
  if (!source || group.length < 2 || !target) return `<div class="audit-group">${title}</div>`;
  const enabled = group.filter((s) => s.enabled.includes(target.id)).length;
  const options = snapshot.targets.map((t) => `
    <label title="${esc(t.label)}${t.missing ? ' · 目录不存在' : ''}">
      <input type="radio" name="group-${esc(source)}" data-source="${esc(source)}" value="${esc(t.id)}"
        aria-label="${esc(t.label)}" ${t.id === target.id ? 'checked' : ''} ${t.missing ? 'disabled' : ''}>
      ${targetIcon(t.label)}
    </label>`).join('');
  const action = (on, label) => `<button class="btn btn-ghost btn-small" data-action="toggle-link"
    data-source="${esc(source)}" data-target="${esc(target.id)}" data-next="${on ? '1' : '0'}"
    aria-label="${label} ${esc(name)} · ${esc(target.label)} · ${group.length} 项"
    ${target.missing || (on ? enabled === group.length : enabled === 0) ? 'disabled' : ''}>${label}</button>`;
  return `<div class="audit-group skill-group">${title}
    <div class="group-actions">
      <div class="group-targets" role="radiogroup" aria-label="${esc(name)} 的 Target">${options}</div>
      <span>${enabled}/${group.length} 已启用</span>
      ${action(true, '启用整组')}${action(false, '停用整组')}
    </div>
  </div>`;
}

function renderSkillRow(snapshot, ui, skill) {
  const item = itemFor(ui.library, skill.rel);
  const selected = ui.selectedRel === skill.rel;
  const pills = snapshot.targets
    .map((target) => {
      const on = (skill.enabled || []).includes(target.id);
      const unavailable = target.missing && !on;
      const title = unavailable ? `${target.label} · 目录不存在` : target.label;
      return `<button type="button" class="target-pill ${on ? 'is-on' : ''} ${unavailable ? 'is-unavailable' : ''}"
        data-action="toggle-link" data-skill="${esc(skill.rel)}" data-target="${esc(target.id)}" data-next="${on ? '0' : '1'}"
        aria-pressed="${on}" aria-label="${esc(skill.label)} · ${esc(target.label)}" title="${esc(title)}" ${unavailable ? 'disabled' : ''}>
        ${targetIcon(target.label)}
      </button>`;
    })
    .join('');

  const badges = [];
  const dirty = (skill.dirty || []).length;
  if (dirty) {
    badges.push(`<span class="mini-badge tone-warn" title="${dirty} 个未提交文件">${icon('edit', 11)} ${dirty}</span>`);
  }
  const note = staleNote(ui.stale?.[skill.name]);
  if (note && ['info', 'warn', 'danger'].includes(note.tone)) {
    badges.push(`<span class="mini-badge tone-${note.tone}" title="${esc(note.detail)}">${esc(note.label)}</span>`);
  }

  return `<div class="skill-row ${selected ? 'is-selected' : ''}" role="group" aria-current="${selected}" tabindex="0" data-action="select-skill" data-skill="${esc(skill.rel)}">
    <span class="skill-mark ${markTone(skill.rel)}">${esc(initials(skill.label))}</span>
    <div class="skill-main">
      <div class="skill-title-row">
        <button class="read-skill" data-action="read-skill" data-skill="${esc(skill.rel)}" aria-haspopup="dialog"
          aria-label="阅读 ${esc(skill.label)} 的 SKILL.md" title="阅读 SKILL.md">
          <span class="skill-title">${esc(skill.label)}</span>${icon('book', 14)}
        </button>
        ${item.group ? `<span class="mini-badge tone-info org-label">${esc(item.group)}</span>` : ''}
        ${badges.join('')}
      </div>
      <p class="skill-desc">${esc(skill.description || 'SKILL.md 里没有写 description')}</p>
    </div>
    <div class="skill-targets">${pills}</div>
    <button class="star" data-action="star" data-skill="${esc(skill.rel)}" aria-label="收藏 ${esc(skill.label)}"
      title="${item.favorite ? '取消收藏' : '收藏'}" aria-pressed="${!!item.favorite}" ${ui.library ? '' : 'disabled'}>${icon('star', 15)}</button>
  </div>`;
}

export function renderInspectorInner(snapshot, ui, detail) {
  const skill = snapshot.skills.find((candidate) => candidate.rel === ui.selectedRel);
  const close = `<button class="icon-btn inspector-close" data-action="close-inspector" aria-label="关闭详情">${icon('x', 18)}</button>`;
  if (!skill) {
    return `<div class="inspector-head"><span class="eyebrow">Inspector</span>${close}</div>
      <div class="inspector-empty">
        <span class="empty-illustration">${icon('compass', 28)}</span>
        <h3>挑一个 Skill 看看</h3>
        <p>从左侧选择一个 Skill，查看它的 SKILL.md、Target 链接与 Upstream。</p>
      </div>`;
  }

  const enabled = new Set(skill.enabled || []);
  const dirty = (skill.dirty || []).length;
  const note = staleNote(ui.stale?.[skill.name]);

  const statusBits = [];
  if (dirty) {
    statusBits.push(`<button class="status-badge tone-warn" data-action="nav" data-tab="hub" title="${dirty} 个未提交文件">${icon('file', 13)}<span>${dirty} 个未提交文件</span></button>`);
  }
  if (note) {
    statusBits.push(`<span class="status-badge tone-${note.tone}" title="${esc(note.detail)}">${esc(note.label)}</span>`);
  }

  const switches = snapshot.targets
    .map((target) => {
      const on = enabled.has(target.id);
      const unavailable = target.missing && !on;
      const disabled = unavailable ? 'disabled' : '';
      return `<div class="switch-row ${on ? 'is-on' : ''}">
        <span class="switch-icon">${targetIcon(target.label)}</span>
        <div class="switch-copy">
          <span class="switch-title">${esc(target.label)}</span>
          <span class="switch-path" title="${esc(target.path)}">${esc(shortPath(target.path, snapshot.home))}</span>
        </div>
        <button class="switch ${on ? 'is-on' : ''}" type="button" role="switch" aria-checked="${on}" aria-label="${on ? '停用' : '启用'} ${esc(skill.label)} 在 ${esc(target.label)}"
          data-action="toggle-link" data-skill="${esc(skill.rel)}" data-target="${esc(target.id)}" data-next="${on ? '0' : '1'}" ${disabled} title="${unavailable ? 'Target 目录不存在' : ''}">
          <span class="switch-thumb"></span>
        </button>
      </div>`;
    })
    .join('');

  const missingTargets = snapshot.targets.filter((target) => target.missing);
  const missingNote = missingTargets.length
    ? `<p class="inline-note tone-warn">${icon('alert', 14)}<span>Target 目录不存在，Skillberth 不会自动创建它${missingTargets.length === 1 ? `：<code>${esc(missingTargets[0].path)}</code>` : '。'}</span></p>`
    : '';

  const personal = itemFor(ui.library, skill.rel);
  const upstream = skill.upstream || {};
  const source = upstream.source || '';
  const sourceMarkup = source
    ? `<div class="upstream-row">
        ${isWebURL(source)
          ? `<a class="upstream-link" href="${esc(source)}" target="_blank" rel="noreferrer">${icon('external', 14)}<span>${esc(prettySource(source))}</span></a>`
          : `<code class="upstream-link">${esc(prettySource(source))}</code>`}
        <button class="text-btn" data-action="edit-upstream" data-skill="${esc(skill.rel)}">${icon('edit', 13)}编辑</button>
      </div>
      <div class="sha-row"><span class="sha-chip">${esc(upstream.syncedShort || '未同步')}</span>${upstream.ref ? `<span class="ref-chip">${esc(upstream.ref)}</span>` : ''}<span class="sha-note">${esc(source)}</span></div>`
    : `<div class="upstream-row"><span class="quiet">本地 Skill，没有记录 Upstream。</span><button class="text-btn" data-action="edit-upstream" data-skill="${esc(skill.rel)}">${icon('plus', 13)}添加</button></div>`;
  const staleBlock = note
    ? `<p class="inline-note tone-${note.tone}">${icon(note.tone === 'danger' ? 'alert' : 'info', 14)}<span>${esc(note.detail)}</span></p>`
    : '';

  let doc = '';
  if (!detail || detail.status === 'loading') {
    doc = `<div class="doc-loading" aria-label="正在读取 SKILL.md">
      <span class="skeleton-line w-60"></span><span class="skeleton-line w-95"></span><span class="skeleton-line w-84"></span><span class="skeleton-line w-72"></span>
      <span class="skeleton-line w-90"></span><span class="skeleton-line w-55"></span>
    </div>`;
  } else if (detail.status === 'error') {
    doc = `<div class="doc-error">${icon('alert', 18)}<p>${esc(detail.error || '读取 SKILL.md 失败')}</p><button class="text-btn" data-action="retry-detail">重试</button></div>`;
  } else if (detail.status === 'ready') {
    doc = detail.data.html
      ? `<article class="prose">${detail.data.html}</article>`
      : `<p class="quiet">${esc(detail.data.unavailable || '这个 SKILL.md 是空的。')}</p>`;
  }

  const docMeta = detail && detail.status === 'ready'
    ? `<span>${fmtBytes(detail.data.bytes)}${detail.data.updatedAt ? ` · ${timeAgo(detail.data.updatedAt)}` : ''}</span>`
    : '';

  return `<div class="inspector-head">
      <span class="eyebrow">Inspector</span>
      <button class="text-btn" data-action="read-skill" data-skill="${esc(skill.rel)}" aria-haspopup="dialog">${icon('book', 14)}阅读 SKILL.md</button>
      ${close}
    </div>
    <div class="inspector-scroll" id="inspector-scroll">
      <div class="identity">
        <span class="skill-mark skill-mark-large ${markTone(skill.rel)}">${esc(initials(skill.label))}</span>
        <div class="identity-copy">
          <h2>${esc(skill.label)}</h2>
          <div class="identity-path">${esc(skill.rel)}</div>
        </div>
      </div>
      <div class="skill-file-tools">
        <button class="text-btn" data-action="local-files">${icon('folder', 14)}浏览文件</button>
        ${ui.library ? '<button class="text-btn" data-action="organize">分组与标签</button>' : ''}
        <button class="text-btn" data-action="copy-path">复制路径</button>
        ${ui.desktop ? '<button class="text-btn" data-action="reveal-skill">在 Finder 中显示</button>' : ''}
      </div>
      ${personal.group || personal.tags?.length ? `<div class="org-details">${esc([personal.group, ...(personal.tags || []).map(t => '#' + t)].filter(Boolean).join(' · '))}</div>` : ''}
      <p class="detail-description">${esc(skill.description || 'SKILL.md 里没有写 description。')}</p>
      ${statusBits.length ? `<div class="status-row">${statusBits.join('')}</div>` : ''}

      <section class="detail-section">
        <div class="section-heading"><h3>Target links</h3><span class="section-meta">${enabled.size}/${snapshot.targets.length}</span></div>
        <div class="switch-list">${switches}</div>
        ${snapshot.targets.some((t) => t.label === 'Agents' && enabled.has(t.id)) && snapshot.targets.some((t) => ['Codex', 'Antigravity'].includes(t.label) && !t.missing)
          ? `<p class="inline-note tone-warn">${icon('alert', 14)}<span>Codex 和 Antigravity 也会读取 Agents。两处同时启用可能重复加载，停用专属链接后仍可从 Agents 使用。</span></p>` : ''}
        ${missingNote}
      </section>

      <section class="detail-section">
        <div class="section-heading"><h3>Upstream</h3><span class="section-meta">${source ? 'tracked' : 'local'}</span></div>
        ${sourceMarkup}
        ${upstream.path ? `<code class="quiet">${esc(upstream.path)}</code>` : ''}
        ${staleBlock}
        ${source.startsWith('https://') ? `<button class="text-btn same-repo" data-action="browse-repo">${icon('branch', 14)}浏览同仓 Skill</button>` : ''}
        ${source ? skillButtons(skill) : ''}
      </section>

      <section class="detail-section detail-doc">
        <div class="section-heading"><h3>SKILL.md</h3>${ui.desktop ? `<button class="text-btn" data-action="open-document">${icon('external', 13)}默认应用打开</button>` : docMeta}</div>
        ${doc}
      </section>
      <section class="detail-section">
        <div class="section-heading"><h3>危险操作</h3>
          <button class="btn btn-danger-outline btn-small" data-action="delete-plan" data-skill="${esc(skill.rel)}">${icon('trash', 15)}删除 Skill</button>
        </div>
      </section>
    </div>`;
}

// ---------------------------------------------------------------------------
// Targets
// ---------------------------------------------------------------------------

function renderTargetsView(snapshot, ui) {
  const focus = snapshot.targets.find((target) => target.id === ui.targetFocus) || snapshot.targets[0];
  const heading = renderPageHeading({
    number: '02',
    eyebrow: 'Audit',
    title: 'Targets',
    titleId: 'targets-title',
    lede: '反向检查 agent 实际看到的每一个条目。外部内容只显示、不擅自改动，全部由你显式确认。',
    actions: `<button class="btn btn-ghost" data-action="refresh">${icon('refresh', 16)}<span>重新扫描</span></button>`,
  });
  if (!focus) {
    return `<section class="view view-targets" aria-labelledby="targets-title">${heading}
      <div class="empty-library"><h2>没有配置 Target</h2></div></section>`;
  }

  const cards = snapshot.targets
    .map((target) => {
      const active = target.id === focus.id;
      const total = target.entries.length;
      const pct = total ? Math.round((target.hubLinks / total) * 100) : 0;
      const attention = targetAttention(target);
      const external = target.foreignLinks + target.foreignDirs;
      return `<button class="target-card ${active ? 'is-active' : ''}" data-action="focus-target" data-target="${esc(target.id)}" aria-pressed="${active}">
        <div class="target-card-top">
          <span class="target-emblem">${targetIcon(target.label, 20)}</span>
          <span class="target-card-copy">
            <span class="target-card-name">${esc(target.label)}</span>
            <span class="target-card-path">${esc(shortPath(target.path, snapshot.home))}</span>
          </span>
          ${target.missing ? `<span class="kind-badge tone-danger">目录缺失</span>` : ''}
        </div>
        <div class="target-meter" aria-hidden="true"><span style="width:${pct}%"></span></div>
        <div class="target-card-stats">
          <span><strong>${target.hubLinks}</strong> Hub 链接</span>
          <span>${external} 外部</span>
          <span>${total} 条目</span>
        </div>
        ${attention ? `<div class="target-card-alert">${icon('alert', 13)}${attention} 项需要检查</div>` : ''}
      </button>`;
    })
    .join('');

  const missing = focus.missing
    ? `<div class="audit-empty">
        <span class="audit-empty-icon">${icon('folder', 30)}</span>
        <h3>这个 Target 目录还不存在</h3>
        <p>Skillberth 不会自动创建目录。先在终端创建它，再回来启用 Skill：</p>
        <code class="code-block">mkdir -p ${esc(focus.path)}</code>
      </div>`
    : focus.entries.length === 0
      ? `<div class="audit-empty">
          <span class="audit-empty-icon tone-ok">${icon('checkCircle', 30)}</span>
          <h3>这里还是空的</h3>
          <p>到 Skills 里启用一个 Skill，它的链接就会出现在这里。</p>
          <button class="btn btn-ghost btn-small" data-action="nav" data-tab="skills">去看看 Skills</button>
        </div>`
      : `<div class="audit-list">${renderAuditGroups(snapshot, focus)}</div>`;

  const summary = [
    `<span class="count-pill tone-ok">${icon('link', 12)}${focus.hubLinks} Hub 链接</span>`,
    focus.foreignLinks ? `<span class="count-pill tone-warn">${icon('unlink', 12)}${focus.foreignLinks} 外部链接</span>` : '',
    focus.foreignDirs ? `<span class="count-pill tone-warn">${icon('folder', 12)}${focus.foreignDirs} 外部目录</span>` : '',
    focus.broken ? `<span class="count-pill tone-danger">${icon('alert', 12)}${focus.broken} 断链</span>` : '',
    focus.conflicts ? `<span class="count-pill tone-danger">${icon('alert', 12)}${focus.conflicts} 冲突</span>` : '',
  ].join('');

  return `<section class="view view-targets" aria-labelledby="targets-title">
    ${heading}
    <div class="target-layout">
      <div class="target-stack" role="group" aria-label="选择 Target">${cards}</div>
      <section class="audit-panel" aria-label="${esc(focus.label)} 条目审计">
        <header class="audit-head">
          <div>
            <p class="eyebrow">Target directory</p>
            <h2>${esc(focus.label)}</h2>
            <p class="target-path" title="${esc(focus.path)}">${esc(shortPath(focus.path, snapshot.home))}</p>
          </div>
          <div class="audit-summary">${summary}</div>
        </header>
        ${missing}
        <p class="audit-note">${icon('lock', 14)}<span>Skillberth 只会增删自己管理的那一条链接；外部条目和真实目录永远只读，除非你显式收编。</span></p>
      </section>
    </div>
  </section>`;
}

function renderAuditGroups(snapshot, target) {
  const groups = groupBySource(target.entries);
  return [...groups].map(([source, entries]) => {
    const count = entries.filter((entry) => entry.kind === 'foreign-dir' && !entry.conflict).length;
    const heading = groups.size > 1 || source ? `<div class="audit-group">
      <strong>${source ? esc(prettySource(source)) : '其他条目'} · ${entries.length}</strong>
      ${source && count > 1 ? `<button class="btn btn-ghost btn-small" data-action="adopt-group" data-target="${esc(target.id)}" data-source="${esc(source)}">批量收编 (${count})</button>` : ''}
    </div>` : '';
    return heading + entries.map((entry) => renderAuditRow(snapshot, target, entry)).join('');
  }).join('');
}

function renderAuditRow(snapshot, target, entry) {
  const meta = kindMeta(entry.kind);
  const targetPath = `${target.path}/${entry.name}`;
  const skill = snapshot.skills.find((candidate) => candidate.rel === entry.hubSkill);
  const label = skill ? skill.label : entry.name;
  let detail = '';
  if (entry.kind === 'hub-link') detail = `→ ${shortPath(entry.resolved, snapshot.home)}`;
  else if (entry.kind === 'foreign-link') detail = `→ ${shortPath(entry.resolved, snapshot.home)}`;
  else if (entry.kind === 'broken') detail = `${shortPath(entry.linkPath || targetPath, snapshot.home)} · 目标不存在`;
  else if (entry.kind === 'foreign-dir') detail = `实体目录 · ${shortPath(targetPath, snapshot.home)}`;

  let actions = '';
  if (entry.kind === 'hub-link') {
    actions = `<button class="switch is-on" type="button" role="switch" aria-checked="true" aria-label="停用 ${esc(label)} 在 ${esc(target.label)}"
      data-action="toggle-link" data-skill="${esc(entry.hubSkill)}" data-target="${esc(target.id)}" data-next="0" title="停用这个链接"><span class="switch-thumb"></span></button>`;
  } else if (entry.kind === 'foreign-dir') {
    actions = `<button class="btn btn-ghost btn-small ${entry.conflict ? 'is-disabled' : ''}" data-action="open-adopt" data-target="${esc(target.id)}" data-entry="${esc(entry.name)}" ${entry.conflict ? 'disabled' : ''} title="${entry.conflict ? 'Hub 中已有同名 Skill，先处理冲突' : '把目录移入 Hub 并建立直链'}">${icon('arrowUpRight', 14)}<span>收编</span></button>`;
  } else if (entry.kind === 'foreign-link' || entry.kind === 'broken') {
    actions = `<button class="btn btn-small btn-quiet" data-action="open-remove" data-target="${esc(target.id)}" data-entry="${esc(entry.name)}">${icon('unlink', 14)}<span>移除链接</span></button>`;
  }

  return `<div class="audit-row">
    <span class="audit-icon tone-${meta.tone}">${icon(meta.icon, 18)}</span>
    <div class="audit-main">
      <div class="audit-name-line">
        <span class="audit-name">${esc(entry.kind === 'hub-link' && skill ? label : entry.name)}</span>
        <span class="kind-badge tone-${meta.tone}">${meta.label}</span>
        ${entry.conflict ? `<span class="kind-badge tone-danger">名称冲突</span>` : ''}
      </div>
      <code class="audit-path" title="${esc(entry.resolved || entry.linkPath || targetPath)}">${esc(detail)}</code>
    </div>
    <div class="audit-actions">${actions}</div>
  </div>`;
}

// ---------------------------------------------------------------------------
// Hub
// ---------------------------------------------------------------------------

function renderHubView(snapshot, ui) {
  const actions = `
    <button class="btn btn-ghost" data-action="hub-pull" ${snapshot.repoOk ? '' : 'disabled'}>${icon('refresh', 16)}<span>拉取</span></button>
    <button class="btn btn-ghost" data-action="hub-push" ${snapshot.repoOk ? '' : 'disabled'}>${icon('arrowUpRight', 16)}<span>推送</span></button>
    <button class="btn btn-ghost" data-action="check-staleness">${icon('refresh', 16)}<span>检查上游</span></button>
    <button class="btn btn-ghost" data-action="prune">${icon('trash', 16)}清理失效记录</button>
    <button class="btn btn-ghost" data-action="update-all">${icon('arrowRight', 16)}<span>更新全部</span></button>
    <button class="btn btn-primary" data-action="open-commit" ${snapshot.changes.length ? '' : 'disabled'}>${icon('check', 16)}<span>审阅并提交</span></button>`;
  const heading = renderPageHeading({
    number: '03',
    eyebrow: 'Source of truth',
    title: 'Hub',
    titleId: 'hub-title',
    lede: 'Skill 实体只住在这个 git 仓库里。先审阅，再提交；需要同步时，拉取和推送都由你决定。',
    actions,
  });

  if (!snapshot.repoOk) {
    return `<section class="view view-hub" aria-labelledby="hub-title">${heading}
      <div class="empty-library">
        <span class="empty-illustration">${icon('branch', 32)}</span>
        <h2>Hub 还不是一个可用的 git 仓库</h2>
        <p>在 ${esc(shortPath(snapshot.hub, snapshot.home))} 里初始化 git 之后，变更、提交和同步能力会出现在这里。</p>
        <code class="code-block">git -C ${esc(snapshot.hub)} init</code>
      </div>
    </section>`;
  }

  const repoMeta = `<div class="hub-meta-row">
    <span class="repo-chip">${icon('branch', 14)}<span>${snapshot.headShort ? `HEAD ${esc(snapshot.headShort)}` : '还没有提交'}</span></span>
    <span class="hub-path" title="${esc(snapshot.hub)}">${esc(shortPath(snapshot.hub, snapshot.home))}</span>
    <span class="hub-meta-note">所有未提交文件会进入同一次提交（git add -A）</span>
  </div>`;

  const selected = snapshot.changes.find((change) => change.path === ui.selectedChange) || null;
  const diff = ui.diff && ui.diff.path === ui.selectedChange ? ui.diff : null;

  return `<section class="view view-hub" aria-labelledby="hub-title">
    ${heading}
    ${repoMeta}
    <div class="hub-layout">
      <section class="changes-pane" aria-label="未提交变更">
        <header class="panel-head"><div><p class="eyebrow">Working tree</p><h2>未提交变更</h2></div><span class="panel-count">${snapshot.changes.length}</span></header>
        ${renderChanges(snapshot, selected)}
      </section>
      ${renderDiffPane(snapshot, selected, diff)}
    </div>
    ${renderUpstreamBoard(snapshot, ui)}
  </section>`;
}

function renderChanges(snapshot, selected) {
  if (snapshot.changes.length === 0) {
    return `<div class="clean-tree">
      <span class="clean-icon">${icon('checkCircle', 28)}</span>
      <h3>Working tree clean</h3>
      <p>Hub 里没有未提交的改动。</p>
    </div>`;
  }
  return `<div class="change-list" role="listbox" aria-label="未提交文件">
    ${snapshot.changes
      .map((change) => {
        const meta = changeMeta(change.status);
        const isSelected = !!selected && selected.path === change.path;
        const pathLabel = change.oldPath ? `${change.oldPath} → ${change.path}` : change.path;
        return `<button class="change-row ${isSelected ? 'is-selected' : ''}" data-action="select-change" data-path="${esc(change.path)}" role="option" aria-selected="${isSelected}" title="${esc(pathLabel)}">
          <span class="change-code tone-${meta.tone}" title="${meta.label}">${meta.code}</span>
          <span class="change-path">${esc(pathLabel)}</span>
          <span class="change-chevron">${icon('chevronRight', 14)}</span>
        </button>`;
      })
      .join('')}
  </div>`;
}

function renderDiffPane(snapshot, selected, diff) {
  if (!selected) {
    return `<section class="diff-pane" id="diff-pane" aria-label="Diff 预览">
      <div class="diff-empty">${icon('file', 28)}<h3>选择一个文件</h3><p>在这里阅读它从 HEAD 到工作区的完整 diff。</p></div>
    </section>`;
  }
  const meta = changeMeta(selected.status);
  const title = selected.oldPath ? `${selected.oldPath} → ${selected.path}` : selected.path;
  let body = '';
  if (!diff || diff.status === 'loading') {
    body = `<div class="diff-loading"><span class="skeleton-line w-80"></span><span class="skeleton-line w-98"></span><span class="skeleton-line w-72"></span><span class="skeleton-line w-90"></span><span class="skeleton-line w-50"></span></div>`;
  } else if (diff.status === 'error') {
    body = `<div class="doc-error">${icon('alert', 18)}<p>${esc(diff.error || '读取 diff 失败')}</p></div>`;
  } else {
    body = renderDiffText(diff.text || '');
  }
  return `<section class="diff-pane" id="diff-pane" aria-label="Diff 预览">
    <header class="diff-head">
      <span class="change-code tone-${meta.tone}">${meta.code}</span>
      <div class="diff-title" title="${esc(title)}">${esc(title)}</div>
      <span class="diff-kind">${meta.label}</span>
    </header>
    ${body}
  </section>`;
}

export function renderDiffText(text) {
  const lines = text.split('\n');
  return `<div class="diff-scroll" tabindex="0" aria-label="Diff 内容"><div class="diff-code">${lines
    .map((line) => {
      let cls = '';
      if (line.startsWith('+++') || line.startsWith('---') || line.startsWith('diff --git') || line.startsWith('index ')) cls = 'is-meta';
      else if (line.startsWith('@@')) cls = 'is-hunk';
      else if (line.startsWith('+')) cls = 'is-add';
      else if (line.startsWith('-')) cls = 'is-del';
      return `<div class="diff-line ${cls}">${line ? esc(line) : ' '}</div>`;
    })
    .join('')}</div></div>`;
}

function renderUpstreamBoard(snapshot, ui) {
  const tracked = snapshot.skills.filter((skill) => skill.upstream?.source);
  if (!tracked.length) return '';
  return `<section class="upstream-board" aria-label="Upstream 追踪">
    <header class="panel-head">
      <div><p class="eyebrow">Upstream watch</p><h2>来源追踪</h2></div>
      <span class="panel-note">只做 fast-forward；本地有改动会自动跳过</span>
    </header>
    <div class="upstream-grid">
      ${tracked
        .map((skill) => {
          const note = staleNote(ui.stale?.[skill.name]);
          return `<div class="upstream-card"><button class="upstream-item" data-action="inspect-skill" data-skill="${esc(skill.rel)}">
            <span class="skill-mark skill-mark-small ${markTone(skill.rel)}">${esc(initials(skill.label))}</span>
            <span class="upstream-copy">
              <span class="upstream-name">${esc(skill.label)}</span>
              <span class="upstream-source" title="${esc(skill.upstream.source)}">${esc(prettySource(skill.upstream.source))}</span>
            </span>
            ${note ? `<span class="mini-badge tone-${note.tone}" title="${esc(note.detail)}">${esc(note.label)}</span>` : `<span class="mini-badge tone-muted">未检查</span>`}
          </button>${skillButtons(skill)}</div>`;
        })
        .join('')}
    </div>
  </section>`;
}

// ---------------------------------------------------------------------------
// Modals
// ---------------------------------------------------------------------------

function modalShell(inner, { wide = false, label = '' } = {}) {
  return `<div class="modal-backdrop" data-backdrop="modal">
    <div class="modal ${wide ? 'modal-wide' : ''}" role="dialog" aria-modal="true" aria-label="${esc(label)}">
      ${inner}
    </div>
  </div>`;
}

function modalHead(eyebrow, title) {
  return `<div class="modal-head">
    <div><p class="eyebrow">${esc(eyebrow)}</p><h2 id="modal-title">${esc(title)}</h2></div>
    <button class="icon-btn" data-action="close-modal" aria-label="关闭">${icon('x', 18)}</button>
  </div>`;
}

export function renderModal(snapshot, ui) {
  const modal = ui.modal;
  if (!modal) return '';
  if (modal.type === 'discover') {
    const title = modal.entry.name;
    return modalShell(modalHead('Discover · 上游预览', title) + renderDiscoverPreview(modal), { label: title, wide: true });
  }
  if (modal.type === 'activate') return renderActivation(snapshot, modal);
  if (modal.type === 'about') {
    return modalShell(`${modalHead('About', 'Skillberth')}
      <div class="modal-body">
        <div class="path-pair"><img width="44" height="44" src="/assets/favicon.svg" alt="">
          <div><strong>${ui.desktop ? 'macOS 桌面版' : '浏览器版'} · ${esc(ui.version)}</strong>
          <div class="quiet">本地 Agent Skills 管理工具</div></div>
        </div>
        <p class="quiet">Hub · ${esc(snapshot.hub)}</p>
        <button class="text-btn" data-action="copy-path">复制 Hub 路径</button>
      </div>`, { label: '关于 Skillberth' });
  }
  if (modal.type === 'plugins') return renderPlugins(modal.plugins);
  if (modal.type === 'backups') return renderBackups(snapshot, modal);
  if (modal.type === 'adopt') return renderAdoptModal(snapshot, modal);
  if (modal.type === 'remove-link') return renderRemoveModal(snapshot, modal);
  if (modal.type === 'commit') return renderCommitModal(snapshot, modal);
  if (['preview', 'delete-plan', 'prune'].includes(modal.type)) return renderSkillAction(modal);
  if (modal.type === 'upstream') return renderUpstreamModal(snapshot, modal);
  if (modal.type === 'clone') return renderCloneModal(modal);
  if (modal.type === 'report') return renderReportModal(modal);
  if (modal.type === 'help') return renderHelpModal();
  return '';
}

function renderActivation(snapshot, modal) {
  const { rels, errors = [] } = modal;
  const options = snapshot.targets.map((t) => {
    const done = rels.every((rel) => snapshot.skills.some((sk) => sk.rel === rel && sk.enabled.includes(t.id)));
    return `<label class="activation-option">
      <input type="checkbox" name="targets" value="${esc(t.id)}" ${t.missing || done ? 'disabled' : ''}
        ${!done && modal.selected?.includes(t.id) ? 'checked' : ''}>
      ${targetIcon(t.label)}${esc(t.label)}
      ${t.missing || done ? `<span class="quiet">${done ? '已启用' : '目录不存在'}</span>` : ''}
    </label>`;
  }).join('');
  return modalShell(`${modalHead('Import', '已导入 Hub')}
    <div class="modal-body">
      <div class="activation-names">${rels.map(esc).join('、')}</div>
      <p class="modal-lede">为${rels.length > 1 ? `这 ${rels.length} 个 Skill` : '该 Skill'}选择启用的 Target，也可以稍后在 Skills 中设置。</p>
      <form data-form="activate">
        <div class="activation-options">${options}</div>
        <p class="quiet">Codex 和 Antigravity 也会读取 Agents，重复启用可能重复加载。</p>
        ${errors.length ? `<p role="alert" class="form-error">已保留导入的 Skill。以下链接启用失败，可重试。</p>
          <div class="activation-names">${errors.map(esc).join('<br>')}</div>` : ''}
        <div class="modal-foot">
          <button class="btn btn-ghost" type="button" data-action="close-modal" data-autofocus>稍后设置</button>
          <button class="btn btn-primary" type="submit" ${errors.length ? '' : 'disabled'}>${errors.length ? '重试启用' : '确认启用'}</button>
        </div>
      </form>
    </div>`, { label: '为新导入的 Skill 启用 Target' });
}

function renderPlugins(plugins) {
  const rows = plugins.map(({ id, enabled, version, skills, warning }) => {
    const [name, market] = id.split('@');
    const state = enabled ? 'is-on' : '';
    return `<div class="switch-row ${state}">
      <div class="switch-copy">
        <span class="switch-title">${esc(name)}</span>
        <span class="switch-path">${esc(market)}${version ? ' · ' + esc(version) : ''}</span>
        <span class="plugin-skills">${esc(warning || (skills?.length ? 'Skills · ' + skills.join('、') : '无附带 Skill'))}</span>
      </div>
      ${enabled === null ? '<span class="plugin-skills">无本地开关 · 只读</span>' :
        `<button class="switch ${state}" role="switch" aria-checked="${enabled}" aria-label="${esc(id)}"
          data-action="toggle-plugin" data-id="${esc(id)}"><span class="switch-thumb"></span></button>`}
    </div>`;
  }).join('');
  return modalShell(`${modalHead('本地配置与缓存 · ' + plugins.length + ' 个插件', 'Codex 插件')}
    <div class="modal-body">
      <p class="modal-lede">开关会修改 Codex 用户配置，影响整个插件及其 Skills、Hooks 和 MCP 服务。保存后请重启 Codex。</p>
      <div class="switch-list">${rows || '未发现 Codex 插件。'}</div>
    </div>
    <div class="modal-foot"><button class="btn btn-ghost" data-action="close-modal">关闭</button></div>`,
    { label: 'Codex 插件', wide: true });
}

function renderBackups(snapshot, { backups, deleting, error }) {
  const alert = error ? `<p class="form-error" role="alert">${esc(error)}</p>` : '';
  if (deleting) {
    return modalShell(`${modalHead('备份管理', '永久删除这份备份？')}
      <div class="modal-body backup-body">
        <p><strong>${esc(deleting.skillRel)}</strong> · ${esc(deleting.createdAt)}</p>
        <code>${esc(deleting.backupDir)}</code>
        <p class="callout tone-warn">删除后无法撤销。当前 Hub 的文件、链接和其他备份均不受影响。</p>
        ${alert}
      </div>
      <div class="modal-foot">
        <button class="btn btn-ghost" data-action="cancel-backup-delete" data-autofocus>取消</button>
        <button class="btn btn-danger" data-action="confirm-backup-delete">${icon('trash', 15)}永久删除</button>
      </div>`, { label: '确认删除备份' });
  }

  const rows = backups.map((b) => {
    const links = b.linkedTargets.map(({ target, name }) =>
      `<code>${esc(shortPath(target, snapshot.home))}/${esc(name)}</code>`).join('');
    return `<article class="backup-row">
      <div class="backup-summary">
        <span class="skill-mark ${markTone(b.skillRel)}">${esc(initials(b.skillRel.split('/').pop()))}</span>
        <div class="backup-copy">
          <strong>${esc(b.skillRel)}</strong>
          <div>${esc(b.createdAt)} · ${b.linkedTargets.length} 个链接${b.hasManifestEntry ? ' · 含 Upstream' : ''}</div>
          ${b.blocked ? `<span class="backup-status">${esc(b.blocked)}</span>` : ''}
        </div>
        <div class="backup-actions">
          <button class="btn btn-small btn-primary" data-action="restore-backup" data-id="${esc(b.id)}" ${b.blocked ? 'disabled' : ''}>${icon('restore', 15)}一键恢复</button>
          <button class="btn btn-small btn-danger-outline" data-action="delete-backup" data-id="${esc(b.id)}">${icon('trash', 14)}删除</button>
        </div>
      </div>
      <details data-backup="${esc(b.id)}">
        <summary>查看详情</summary>
        <dl>
          <dt>恢复到</dt><dd><code>${esc(b.absPath)}</code></dd>
          <dt>备份目录</dt><dd><code>${esc(b.backupDir)}</code></dd>
          ${links ? `<dt>Target 链接</dt><dd>${links}</dd>` : ''}
          <dt>文件清单</dt><dd class="backup-files">正在读取…</dd>
        </dl>
      </details>
    </article>`;
  }).join('');
  return modalShell(`${modalHead('Hub · ' + backups.length + ' 份备份', '备份管理')}
    <div class="modal-body backup-body">
      ${alert}
      ${rows ? `<p class="modal-lede">恢复到当前 Hub 的原位置，同时恢复原有的 Upstream 和链接。保留备份，不覆盖现有内容。</p>${rows}`
        : `<div class="clean-tree">${icon('archive', 30)}<h3>当前 Hub 暂无备份</h3><p>删除 Skill 时会自动备份，之后可在这里恢复。</p></div>`}
    </div>
    <div class="modal-foot"><button class="btn btn-ghost" data-action="close-modal">关闭</button></div>`,
    { label: '备份管理', wide: true });
}

function renderAdoptModal(snapshot, modal) {
  const target = snapshot.targets.find((candidate) => candidate.id === modal.targetId);
  const entry = target && target.entries.find((candidate) => candidate.name === modal.entry);
  if (!target || (!entry && !modal.entries)) {
    return modalShell(`${modalHead('Targets', '条目已不存在')}<div class="modal-body"><p>这个条目已经不在 Target 里，请关闭后重新扫描。</p></div><div class="modal-foot"><button class="btn btn-ghost" data-action="close-modal">关闭</button></div>`, { label: '条目已不存在' });
  }
  const names = modal.entries || [entry.name];
  const source = modal.source || entry.source;
  const suffix = modal.entries ? '' : '/' + entry.name;
  return modalShell(
    `${modalHead('Adopt', modal.entries ? `批量收编 ${names.length} 个 Skill` : '把外部目录收编进 Hub')}
    <div class="modal-body">
      <p class="modal-lede">所列目录将逐个移入 Hub，原位置会建立直链。${modal.entries ? '同名冲突已排除。遇错停止，保留已完成项。' : ''}</p>
      ${source ? `<p>来源 <code>${esc(prettySource(source))}</code></p>` : ''}
      ${modal.entries ? `<ul>${names.map((name) => `<li><code>${esc(name)}</code></li>`).join('')}</ul>` : ''}
      <div class="path-pair">
        <div><span class="path-label">现在</span><code>${esc(shortPath(target.path + suffix, snapshot.home))}</code></div>
        <span class="path-arrow">${icon('arrowRight', 16)}</span>
        <div><span class="path-label">收编后</span><code>${esc(shortPath(snapshot.hub + suffix, snapshot.home))}</code></div>
      </div>
      <div class="callout tone-warn">${icon('alert', 16)}<p>优先记录 Git 来源，否则使用可识别的安装记录。嵌套的 <code>.git</code> 会被移除。不会有任何自动更新发生。</p></div>
    </div>
    <div class="modal-foot">
      <button class="btn btn-ghost" data-action="close-modal">取消</button>
      <button class="btn btn-primary" form="adopt-form" type="submit">${icon('arrowUpRight', 15)}<span>收编并建立直链</span></button>
    </div>
    <form id="adopt-form" data-form="adopt" hidden></form>`,
    { label: '收编到 Hub' },
  );
}

function renderRemoveModal(snapshot, modal) {
  const target = snapshot.targets.find((candidate) => candidate.id === modal.targetId);
  const entry = target && target.entries.find((candidate) => candidate.name === modal.entry);
  if (!target || !entry) {
    return modalShell(`${modalHead('Targets', '条目已不存在')}<div class="modal-body"><p>这个条目已经不在 Target 里，请关闭后重新扫描。</p></div><div class="modal-foot"><button class="btn btn-ghost" data-action="close-modal">关闭</button></div>`, { label: '条目已不存在' });
  }
  const meta = kindMeta(entry.kind);
  return modalShell(
    `${modalHead('Remove link', '移除这个链接')}
    <div class="modal-body">
      <p class="modal-lede">只会删除链接本身，不会删除它指向的内容。这个动作不能通过 Skillberth 撤销。</p>
      <div class="path-pair path-pair-single">
        <div><span class="path-label">${meta.label}</span><code>${esc(shortPath(`${target.path}/${entry.name}`, snapshot.home))}</code></div>
      </div>
      ${entry.resolved ? `<p class="quiet">指向：<code>${esc(shortPath(entry.resolved, snapshot.home))}</code></p>` : ''}
    </div>
    <div class="modal-foot">
      <button class="btn btn-ghost" data-action="close-modal">取消</button>
      <button class="btn btn-danger" form="remove-form" type="submit">${icon('unlink', 15)}<span>移除链接</span></button>
    </div>
    <form id="remove-form" data-form="remove-link" hidden></form>`,
    { label: '移除链接' },
  );
}

function renderCommitModal(snapshot, modal) {
  const scope = modal.scope || [];
  const list = scope.length
    ? `<div class="scope-list">${scope
        .map((change) => {
          const meta = changeMeta(change.status);
          return `<div class="scope-row"><span class="change-code tone-${meta.tone}">${meta.code}</span><span class="scope-path">${esc(change.path)}</span></div>`;
        })
        .join('')}</div>`
    : `<div class="callout tone-ok">${icon('checkCircle', 16)}<p>没有可提交的变更。关闭后刷新再试。</p></div>`;
  return modalShell(
    `${modalHead('Hub', '审阅并提交')}
    <div class="modal-body">
      <p class="modal-lede">提交前请确认完整范围。提交会执行 <code>git add -A</code>，并包含下面全部 ${scope.length} 个文件。</p>
      ${list}
      <form data-form="commit" id="commit-form">
        <label class="field-label" for="commit-message">提交说明</label>
        <textarea id="commit-message" name="message" rows="3" placeholder="例如：update upstream skill content" data-autofocus>${esc(modal.message || '')}</textarea>
        ${modal.error ? `<p class="form-error">${icon('alert', 14)} ${esc(modal.error)}</p>` : ''}
        <div class="modal-foot">
          <button class="btn btn-ghost" type="button" data-action="close-modal">取消</button>
          <button class="btn btn-primary" type="submit" ${scope.length ? '' : 'disabled'}>${icon('check', 15)}<span>提交全部</span></button>
        </div>
      </form>
    </div>`,
    { wide: true, label: '审阅并提交' },
  );
}

function renderUpstreamModal(snapshot, modal) {
  const skill = snapshot.skills.find((candidate) => candidate.rel === modal.rel);
  return modalShell(
    `${modalHead('Upstream', '编辑 Upstream 来源')}
    <div class="modal-body">
      <p class="modal-lede">${skill ? `为 <strong>${esc(skill.label)}</strong> 记录来源 Git URL。` : '记录来源 Git URL。'}更改任一字段会重置同步基线，下次更新时重新核对内容。</p>
      <form data-form="upstream" id="upstream-form">
        <label class="field-label" for="upstream-source">Git URL</label>
        <input id="upstream-source" name="source" type="text" value="${esc(modal.source ?? '')}" placeholder="https://github.com/user/skills.git" data-autofocus autocomplete="off" spellcheck="false">
        <label class="field-label" for="upstream-ref">Ref</label>
        <input id="upstream-ref" name="ref" value="${esc(modal.ref)}" placeholder="分支、标签或提交 SHA，默认 HEAD">
        <label class="field-label" for="upstream-path">Path</label>
        <input id="upstream-path" name="path" value="${esc(modal.path)}" placeholder="合集中的相对目录，默认仓库根目录">
        <p class="field-help">Git URL 留空并保存即可清除 Upstream。Skillberth 不会自动搜索 registry。</p>
        ${modal.error ? `<p class="form-error">${icon('alert', 14)} ${esc(modal.error)}</p>` : ''}
        <div class="modal-foot">
          <button class="btn btn-ghost" type="button" data-action="close-modal">取消</button>
          <button class="btn btn-primary" type="submit">${icon('check', 15)}<span>保存 Upstream</span></button>
        </div>
      </form>
    </div>`,
    { label: '编辑 Upstream 来源' },
  );
}

function renderCloneModal(modal) {
  return modalShell(
    `${modalHead('Import', '从 Git 导入 Skill')}
    <div class="modal-body">
      <p class="modal-lede">浏览公开 HTTPS 仓库，再选择需要的 Skill。整仓导入仅识别根目录或一级子目录里的 SKILL.md。</p>
      <form data-form="clone" id="clone-form">
        <label class="field-label" for="clone-url">Git URL</label>
        <input id="clone-url" name="url" type="text" inputmode="url" value="${esc(modal.url ?? '')}" placeholder="https://github.com/user/my-skills.git" data-autofocus autocomplete="off" spellcheck="false">
        <p class="field-help">不会做 registry 搜索或版本解析；同名冲突会拒绝导入，不会覆盖现有内容。</p>
        ${modal.error ? `<p class="form-error">${icon('alert', 14)} ${esc(modal.error)}</p>` : ''}
        <div class="modal-foot">
          <button class="btn btn-ghost" type="button" data-action="close-modal">取消</button>
          <button class="btn btn-ghost" type="button" data-action="clone-all">整仓 Clone 导入</button>
          <button class="btn btn-primary" type="submit">${icon('branch', 15)}浏览并选择</button>
        </div>
      </form>
    </div>`,
    { label: '从 Git 导入 Skill' },
  );
}

function renderReportModal(modal) {
  const report = modal.report;
  const counts = report.counts || {};
  const lines = report.lines || [];
  const statusLabel = { updated: '已更新', current: '已是最新', skipped: '已跳过', failed: '失败', pulled: '已拉取', info: '信息' };
  const statusTone = { updated: 'ok', current: 'ok', skipped: 'warn', failed: 'danger', pulled: 'ok', info: 'info' };
  return modalShell(
    `${modalHead('Upstream', '更新结果')}
    <div class="modal-body">
      <div class="report-summary">
        ${reportCount('已更新', counts.updated, 'ok')}
        ${reportCount('已是最新', counts.current, 'ok')}
        ${reportCount('已跳过', counts.skipped, 'warn')}
        ${reportCount('失败', counts.failed, 'danger')}
      </div>
      <div class="report-list">
        ${lines
          .map((line) => {
            const tone = statusTone[line.status] || 'info';
            return `<div class="report-row tooltip-row" title="${esc(line.message || '')}">
              <span class="report-name">${esc(line.name || 'Hub')}</span>
              <span class="mini-badge tone-${tone}">${esc(statusLabel[line.status] || line.status)}</span>
              <span class="report-message">${esc(line.message || '')}</span>
            </div>`;
          })
          .join('') || '<p class="quiet">没有报告内容。</p>'}
      </div>
    </div>
    <div class="modal-foot"><button class="btn btn-primary" data-action="close-modal">完成</button></div>`,
    { wide: true, label: '更新结果' },
  );
}

function reportCount(label, value, tone) {
  return `<div class="report-count tone-${tone}"><span class="report-count-value">${Number(value) || 0}</span><span>${label}</span></div>`;
}

function renderHelpModal() {
  const rows = [
    ['1 / 2 / 3 / 4', '切换 Skills、Targets、Hub、Discover'],
    ['/', '聚焦 Skills 或 Discover 搜索'],
    ['j / k', '选择上一个 / 下一个 Skill'],
    ['t', '切换浅色 / 深色主题'],
    ['r', '重新扫描 Hub 和 Targets'],
    ['?', '打开这份快捷键说明'],
    ['Esc', '关闭弹层或详情'],
  ];
  return modalShell(
    `${modalHead('Help', '快捷键与操作')}
    <div class="modal-body">
      <div class="help-grid">${rows.map(([key, text]) => `<div class="help-row"><kbd>${key}</kbd><span>${text}</span></div>`).join('')}</div>
      <p class="help-foot">网页版与 Tauri 桌面版共用同一个本地 Go 引擎；页面数据只在本机回环地址上传输。</p>
    </div>
    <div class="modal-foot"><button class="btn btn-primary" data-action="close-modal">知道了</button></div>`,
    { label: '快捷键与操作' },
  );
}

function skillButtons(skill) {
  return `<div class="skill-actions">
    <button class="btn btn-ghost btn-small" data-action="preview" data-skill="${esc(skill.rel)}">${icon('file', 14)}预览上游差异</button>
    <button class="btn btn-ghost btn-small" data-action="update-skill" data-skill="${esc(skill.rel)}">${icon('refresh', 14)}更新此 Skill</button>
  </div>`;
}

function renderSkillAction({ type, skill, plan, error, force }) {
  let title = '清理失效记录';
  let body = '从 skillsend.toml 移除 Hub 中已找不到的 Skill 记录。';
  let action = '确认清理';
  let danger = true;
  let confirmForce = false;
  const lines = (items) => items.map((item) => `<div><code>${esc(item)}</code></div>`).join('');
  if (type === 'delete-plan') {
    title = `删除 ${skill.name}`;
    action = '备份并删除';
    body = `<div class="callout tone-info"><p>删除前自动备份文件、链接清单及已有的 Upstream 记录。备份失败会停止删除。<br><code>${esc(plan.backupDir)}</code></p></div>
      <p>删除 Hub 目录</p>${lines([plan.absPath])}
      ${plan.willRemoveEmptyParent ? '<p>同时清理空的合集目录。</p>' : ''}
      ${plan.hasManifestEntry ? `<p>移除 Upstream 记录 · ${esc(skill.name)}</p>` : ''}
      <p>移除 Target 链接 · ${plan.linkedTargets.length}</p>
      ${lines(plan.linkedTargets.map((link) => link.target + '/' + link.name))}
      ${plan.dirtyFiles.length ? `<p class="form-error">以下本地改动将随目录移除，文件会保留在备份中。</p>
        ${lines(plan.dirtyFiles)}
        <label class="field-label" for="delete-name">输入 ${esc(skill.name)} 确认删除</label>
        <input id="delete-name" type="text" form="skill-action" name="name" autocomplete="off" data-autofocus>` : ''}`;
  } else if (type === 'preview') {
    title = `上游差异 · ${skill.name}`;
    danger = !!plan.blocked;
    confirmForce = danger && !force;
    action = force ? '确认覆盖本地目录' : danger ? '强制同步到上游' : '更新此 Skill';
    body = `<p>${esc(plan.currentSha.slice(0, 8) || '未同步')} → ${esc(plan.targetSha.slice(0, 8))} · ${plan.behind < 0 || !plan.currentSha ? '无可比较基线' : '落后 ' + plan.behind + ' 个提交'}</p>
      ${danger ? `<p class="form-error">${esc(plan.blocked)}</p>` : ''}
      ${force ? '<p class="callout tone-warn">将用上游快照替换整个 Skill 目录。本地改动和未跟踪文件可能永久丢失。</p>' : ''}
      <p>文件变化 · ${plan.changedFiles.length}</p>
      ${plan.changedFiles.map((file, index) => `<details data-diff-index="${index}">
        <summary><code>${esc(file.status)}  ${esc(file.path)}</code></summary>
        <div class="preview-diff">正在读取差异…</div>
      </details>`).join('')}
      <p>最近提交 · ${plan.commits.length}</p>
      ${lines(plan.commits.map((commit) => commit.sha.slice(0, 8) + '  ' + commit.subject))}`;
  }
  return modalShell(`${modalHead('Hub', title)}
    <div class="modal-body skill-review">${body}${error ? `<p class="form-error">${esc(error)}</p>` : ''}</div>
    <div class="modal-foot">
      <button class="btn btn-ghost" data-action="close-modal">取消</button>
      <button class="btn ${danger ? 'btn-danger' : 'btn-primary'}" ${confirmForce ? 'data-action="confirm-force"' : 'form="skill-action" type="submit"'}>${action}</button>
    </div>
    <form id="skill-action" data-form="skill-action" hidden></form>`, { label: title, wide: type === 'preview' });
}
