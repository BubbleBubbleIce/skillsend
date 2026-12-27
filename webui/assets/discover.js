import { esc, fmtBytes, icon, initials, isWebURL, markTone, prettySource, timeAgo } from './lib.js';

const statuses = { available: '可导入', installed: '已在 Hub', conflict: '同名冲突' };

function feedName(name) {
  return name === 'builtin' ? '内置精选' : name;
}

function select(field, label, options, value) {
  return `<select data-discover-filter="${field}" aria-label="${label}">
    <option value="">全部${label}</option>
    ${options.map(([key, text]) => `<option value="${esc(key)}" ${value === key ? 'selected' : ''}>${esc(text)}</option>`).join('')}
  </select>`;
}

export function renderDiscover(filters) {
  const { data, error, imported } = filters;
  if (error) return `<div role="alert" class="callout tone-warn">${esc(error)} <button class="text-btn" data-action="read-discover">重新读取</button></div>`;
  if (!data) return '<p class="quiet" role="status">正在读取本地索引…</p>';
  const { feeds, skills } = data;
  const tags = [...new Set(skills.flatMap((entry) => entry.tags || []))].sort();
  const remote = feeds.filter((feed) => feed.url);
  const sourceSummary = remote.length
    ? remote.map((f) => esc(f.name) + ' · ' + (f.fetchedAt ? timeAgo(f.fetchedAt) + '刷新' : '尚未刷新')).join('　')
    : feeds.some((f) => f.name === 'builtin') ? '内置精选随版本更新' : '暂无启用的索引源';
  const errors = feeds.filter((feed) => feed.lastError);
  return `<div class="discover-toolbar">
    <label class="search-box">${icon('search', 16)}
      <input id="discover-search" type="search" placeholder="搜索 Skill、作者或标签…" value="${esc(filters.search)}" autocomplete="off" spellcheck="false" aria-label="搜索 Discover">
      <kbd>/</kbd>
    </label>
    ${select('feed', '来源', feeds.map((f) => [f.name, feedName(f.name)]), filters.feed)}
    ${select('tag', '标签', tags.map((tag) => [tag, tag]), filters.tag)}
    ${select('status', '状态', Object.entries(statuses), filters.status)}
    ${remote.length ? `<button class="btn btn-ghost btn-small" data-action="refresh-discover">${icon('refresh', 14)}刷新索引</button>` : ''}
  </div>
  <details class="discover-feeds quiet">
    <summary>${sourceSummary}</summary>
    ${remote.map((f) => `<p>${esc(f.name)} · <code>${esc(f.url)}</code></p>`).join('')}
    <button class="text-btn" data-action="manage-feeds">管理订阅</button> · 配置保存在 Hub 的 <code>feeds.toml</code>
  </details>
  ${errors.map((f) => `<div role="alert" class="callout tone-warn">${icon('alert', 14)}<span>${esc(feedName(f.name))} · ${esc(f.lastError)}${f.fetchedAt ? '（显示本地缓存）' : ''}</span></div>`).join('')}
  ${imported ? `<div class="discover-success callout tone-ok">
    <span>已将 <strong>${esc(imported)}</strong> 导入 Hub。</span>
    <button class="text-btn" data-action="inspect-skill" data-skill="${esc(imported)}">在 Skills 中查看</button>
    <button class="text-btn" data-action="nav" data-tab="hub">去 Hub 审阅</button>
  </div>` : ''}
  <div id="discover-results">${renderDiscoverResults(filters)}</div>`;
}

export function renderDiscoverResults({ data, search, feed, tag, status }) {
  const words = search.trim().toLowerCase().split(/\s+/);
  const matches = data.skills.filter((s) => {
    if ((feed && s.feed !== feed) || (status && s.status !== status) || (tag && !s.tags?.includes(tag))) return false;
    const text = [s.name, s.description, s.curatedNote, s.author, s.source, ...(s.tags || [])].join(' ').toLowerCase();
    return words.every((word) => text.includes(word));
  });
  if (!matches.length) {
    return data.skills.length ? '<div class="empty-library"><p>没有匹配的 Skill</p><button class="text-btn" data-action="clear-discover">清除筛选</button></div>'
      : '<div class="empty-library"><p>本地还没有索引条目。请检查订阅配置或刷新索引。</p></div>';
  }
  return `<div class="list-meta"><span role="status"><strong>${matches.length}</strong> 个 Skill</span><span>预览会联网，首次预览将缓存上游仓库</span></div>
    <div class="discover-grid">${matches.map((s) => {
      const tone = s.status === 'installed' ? 'ok' : s.status === 'conflict' ? 'warn' : 'info';
      const metadata = [feedName(s.feed), s.updatedAt?.slice(0, 10), s.tags?.join(' / ')].filter(Boolean).join(' · ');
      return `<button class="discover-card" data-action="preview-discover" data-key="${esc(s.key)}" aria-haspopup="dialog">
        <span class="skill-title-row">
          <span class="skill-mark skill-mark-small ${markTone(s.name)}">${esc(initials(s.name))}</span>
          <span class="upstream-copy">
            <span class="skill-title">${esc(s.name)}</span>
            <span class="upstream-source" title="${esc(s.source)}">${esc(prettySource(s.source))}</span>
          </span>
          <span class="mini-badge tone-${tone}">${statuses[s.status]}</span>
        </span>
        <span class="discover-summary">${esc(s.curatedNote || s.description)}</span>
        <span class="discover-meta quiet">
          <span title="${esc(metadata)}">${esc(metadata)}</span>
          <span>预览 ${icon('arrowRight', 13)}</span>
        </span>
      </button>`;
    }).join('')}</div>`;
}

export function renderDiscoverPreview({ entry, preview, error }) {
  const source = isWebURL(entry.source)
    ? `<a href="${esc(entry.source)}" target="_blank" rel="noreferrer">${esc(entry.source)} ${icon('external', 13)}</a>`
    : esc(entry.source);
  const available = entry.status === 'available';
  const blocked = entry.status === 'installed' ? '此 Skill 已在 Hub 中。' : 'Hub 中已存在同名条目，无法导入。';
  const extraFiles = preview?.files.filter((f) => !/\.md$/i.test(f.path) || f.isScript) || [];
  const scripts = extraFiles.filter((f) => f.isScript).length;
  return `<div class="modal-body skill-review">
    <p class="modal-lede">${esc(entry.description || entry.curatedNote)}</p>
    <div class="path-pair"><div>
      <span>${source}</span>
      <code>${esc(entry.ref || '默认分支')} · ${esc(entry.path || '仓库根目录')}${preview ? ' · ' + esc(preview.head.slice(0, 10)) : ''}</code>
      <span class="quiet">${esc([feedName(entry.feed), entry.author, entry.license].filter(Boolean).join(' · '))}</span>
    </div></div>
    ${error ? `<p class="form-error" role="alert">${esc(error)}</p>` : ''}
    ${!available ? `<p class="callout tone-${entry.status === 'installed' ? 'ok' : 'warn'}">${blocked}</p>` : ''}
    ${preview ? `
      ${extraFiles.length ? `<div class="callout tone-warn">${icon('alert', 15)}<p>包含 ${scripts ? scripts + ' 个脚本文件' : '非 Markdown 文件'}。请先核对文件清单与来源。</p></div>` : ''}
      <details ${extraFiles.length ? 'open' : ''}>
        <summary>文件清单 · ${preview.files.length} 个文件 · ${fmtBytes(preview.totalBytes)}</summary>
        <div class="discover-files">${preview.files.map((file) => `<div>
          <code>${esc(file.path)}</code>
          ${file.isScript ? '<span class="mini-badge tone-warn">脚本</span>' : !/\.md$/i.test(file.path) ? '<span class="mini-badge tone-muted">非 Markdown</span>' : ''}
          <span class="quiet">${fmtBytes(file.bytes)}</span>
        </div>`).join('')}</div>
      </details>
      <div class="skill-file-tools">
        <button class="text-btn" data-action="remote-files">${icon('folder', 14)}浏览文件</button>
        ${entry.source.startsWith('https://') ? `<button class="text-btn" data-action="browse-repo">${icon('branch', 14)}浏览同仓 Skill</button>` : ''}
      </div>
      <h3 class="quiet">SKILL.md 原文</h3>
      <pre class="discover-body"><code>${esc(preview.body)}</code></pre>` : error ? '' : '<p role="status">正在联网读取上游…</p>'}
  </div>
  <div class="modal-foot discover-foot">
    ${available ? '<span class="quiet">仅导入此 Skill，不会自动启用或提交。</span>' : ''}
    <button class="btn btn-ghost" data-action="close-modal" data-autofocus>${!preview && !error ? '取消预览' : '关闭'}</button>
    ${entry.rel ? `<button class="btn btn-primary" data-action="inspect-skill" data-skill="${esc(entry.rel)}">在 Skills 中查看</button>` : ''}
    ${available ? `<button class="btn btn-primary" data-action="import-discover" ${!preview || error ? 'disabled' : ''}>导入到 Hub</button>` : ''}
  </div>`;
}
