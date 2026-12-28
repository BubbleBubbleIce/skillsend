// Small presentation helpers shared by the browser UI. No framework, no build
// step: every helper is plain ES module code embedded in the Go binary.

const ICONS = {
  book: '<path d="M12 6C9 4 5 4 2 5v14c3-1 7-1 10 1 3-2 7-2 10-1V5c-3-1-7-1-10 1Zm0 0v14"/>',
  star: '<path d="m12 2 3.1 6.5 7 1-5.1 5 1.2 7L12 18l-6.2 3.5 1.2-7-5.1-5 7-1Z"/>',
  layers:
    '<path d="M12 3 3 7.5l9 4.5 9-4.5L12 3Z"/><path d="m3 12 9 4.5 9-4.5"/><path d="m3 16.5 9 4.5 9-4.5"/>',
  robot:
    '<rect x="4" y="7" width="16" height="13" rx="4"/><path d="M12 7V3H9M2 12v4m20-4v4M9 12v3m6-3v3"/>',
  target:
    '<circle cx="12" cy="12" r="8.5"/><circle cx="12" cy="12" r="3.2"/><path d="M12 1.8v3.4M12 18.8v3.4M1.8 12h3.4M18.8 12h3.4"/>',
  branch:
    '<circle cx="6" cy="5" r="2.5"/><circle cx="18" cy="7" r="2.5"/><circle cx="6" cy="19" r="2.5"/><path d="M6 7.5v9M18 9.5c0 4-4 5-7 5H8"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-4.2-4.2"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  refresh:
    '<path d="M20 11a8 8 0 0 0-14.9-4M4 4v5h5"/><path d="M4 13a8 8 0 0 0 14.9 4M20 20v-5h-5"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>',
  moon: '<path d="M20.5 14.5A8.5 8.5 0 0 1 9.5 3.5a8.5 8.5 0 1 0 11 11Z"/>',
  help: '<circle cx="12" cy="12" r="9"/><path d="M9.6 9a2.5 2.5 0 1 1 4 2c-.9.7-1.6 1.2-1.6 2.4"/><path d="M12 17h.01"/>',
  x: '<path d="m6 6 12 12M18 6 6 18"/>',
  chevronRight: '<path d="m9 5 7 7-7 7"/>',
  chevronLeft: '<path d="m15 5-7 7 7 7"/>',
  link:
    '<path d="M10 13.5a5 5 0 0 0 7.1 0l2.1-2.1a5 5 0 0 0-7.1-7.1L11 5.4"/><path d="M14 10.5a5 5 0 0 0-7.1 0l-2.1 2.1a5 5 0 0 0 7.1 7.1l1.1-1.1"/>',
  archive: '<path d="M3 4h18v5H3zM5 9v11h14V9M10 13h4"/>',
  restore: '<path d="M3 11a9 9 0 1 1 2.5 7M3 5v6h6M12 7v5l3 2"/>',
  trash: '<path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7m4-7v7"/>',
  unlink:
    '<path d="M15.5 9.5 20 5M4 20l4.5-4.5M10 13.5a5 5 0 0 0 4.4 1.5"/><path d="M14 10.5a5 5 0 0 0-4.4-1.5"/><path d="m3 3 18 18"/>',
  folder:
    '<path d="M3 7.5A2.5 2.5 0 0 1 5.5 5h4L12 7.5h6.5A2.5 2.5 0 0 1 21 10v7.5a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 17.5Z"/>',
  alert: '<path d="M12 3 2.7 19.5h18.6L12 3Z"/><path d="M12 9v5"/><path d="M12 17h.01"/>',
  check: '<path d="m4.5 12.5 5 5L19.5 7"/>',
  arrowRight: '<path d="M4 12h16M14 6l6 6-6 6"/>',
  arrowUpRight: '<path d="M7 17 17 7M8 7h9v9"/>',
  external:
    '<path d="M14 4h6v6"/><path d="M10 14 20 4"/><path d="M18 13v5a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h5"/>',
  file:
    '<path d="M14 3H6.5A2.5 2.5 0 0 0 4 5.5v13A2.5 2.5 0 0 0 6.5 21h11a2.5 2.5 0 0 0 2.5-2.5V9Z"/><path d="M14 3v6h6"/>',
  terminal: '<path d="m5 17 5-5-5-5"/><path d="M12 19h7"/>',
  lock:
    '<rect x="4" y="10.5" width="16" height="10.5" rx="2.5"/><path d="M8 10.5V7a4 4 0 0 1 8 0v3.5"/>',
  spark:
    '<path d="m12 3 1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9L12 3Z"/><path d="m19 15 .7 1.8 1.8.7-1.8.7L19 20l-.7-1.8-1.8-.7 1.8-.7L19 15Z"/>',
  edit:
    '<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L8 18l-4 1 1-4Z"/>',
  compass:
    '<circle cx="12" cy="12" r="9"/><path d="m15.5 8.5-2 5-5 2 2-5 5-2Z"/>',
  checkCircle: '<circle cx="12" cy="12" r="9"/><path d="m8 12.5 2.7 2.7L16 9.5"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5"/><path d="M12 8h.01"/>',
};

export function icon(name, size = 18, strokeWidth = 1.8) {
  const body = ICONS[name] || ICONS.info;
  return `<svg class="icon" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="${strokeWidth}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
}

export function esc(value) {
  return String(value ?? '').replace(/[&<>"']/g, (ch) => {
    switch (ch) {
      case '&':
        return '&amp;';
      case '<':
        return '&lt;';
      case '>':
        return '&gt;';
      case '"':
        return '&quot;';
      default:
        return '&#39;';
    }
  });
}

export function initials(label) {
  const cleaned = String(label || '').trim();
  if (!cleaned) return '·';
  const words = cleaned.split(/[\s_\-/]+/).filter(Boolean);
  if (words.length > 1) {
    return (Array.from(words[0])[0] + Array.from(words[1])[0]).toUpperCase();
  }
  return Array.from(cleaned).slice(0, 2).join('').toUpperCase();
}

export function markTone(key) {
  let hash = 0;
  for (const ch of String(key || '')) {
    hash = (hash * 31 + ch.codePointAt(0)) >>> 0;
  }
  return `mark-${hash % 6}`;
}

export function shortPath(path, home = '') {
  if (!path) return '';
  let out = String(path);
  if (home && out.startsWith(home)) {
    out = `~${out.slice(home.length)}`;
  }
  return out;
}

export function fmtBytes(bytes) {
  const n = Number(bytes) || 0;
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

export function timeAgo(iso) {
  if (!iso) return '';
  const then = new Date(iso).getTime();
  if (!Number.isFinite(then)) return '';
  const secs = Math.max(0, (Date.now() - then) / 1000);
  if (secs < 60) return '刚刚';
  if (secs < 3600) return `${Math.floor(secs / 60)} 分钟前`;
  if (secs < 86400) return `${Math.floor(secs / 3600)} 小时前`;
  if (secs < 86400 * 30) return `${Math.floor(secs / 86400)} 天前`;
  return new Date(then).toLocaleDateString('zh-CN', { month: 'short', day: 'numeric' });
}

export function prettySource(source) {
  const text = String(source || '');
  if (!text) return '';
  if (/^https?:\/\//i.test(text)) {
    try {
      const url = new URL(text);
      return `${url.host}${url.pathname.replace(/\.git$/i, '').replace(/\/$/, '')}`;
    } catch {
      return text;
    }
  }
  return text;
}

export function isWebURL(value) {
  return /^https?:\/\//i.test(String(value || ''));
}

export function changeMeta(status) {
  const raw = String(status || '');
  if (raw === '??') return { code: 'U', tone: 'add', label: '未跟踪' };
  const compact = raw.replace(/\s+/g, '');
  const code = compact.slice(0, 1) || '?';
  const table = {
    A: ['A', 'add', '新增'],
    M: ['M', 'mod', '修改'],
    D: ['D', 'del', '删除'],
    R: ['R', 'mod', '重命名'],
    C: ['C', 'mod', '复制'],
    U: ['U', 'mod', '未合并'],
  };
  const hit = table[code] || [code, 'mod', '变更'];
  return { code: hit[0], tone: hit[1], label: hit[2] };
}

export function kindMeta(kind) {
  switch (kind) {
    case 'hub-link':
      return { label: 'Hub 链接', tone: 'ok', icon: 'link' };
    case 'foreign-link':
      return { label: '外部链接', tone: 'warn', icon: 'unlink' };
    case 'foreign-dir':
      return { label: '外部目录', tone: 'warn', icon: 'folder' };
    case 'broken':
      return { label: '断链', tone: 'danger', icon: 'alert' };
    default:
      return { label: '未知条目', tone: 'muted', icon: 'info' };
  }
}

export function staleNote(stale) {
  if (!stale) return null;
  if (stale.error) return { tone: 'danger', label: '检查失败', detail: stale.error };
  if (stale.diverged) {
    return { tone: 'warn', label: '本地有改动', detail: '有本地改动，更新会自动跳过以保护内容' };
  }
  if (stale.behind > 0) {
    return { tone: 'info', label: `滞后 ${stale.behind}`, detail: `Upstream 领先 ${stale.behind} 个提交` };
  }
  if (stale.upToDate) return { tone: 'ok', label: '已是最新', detail: 'Upstream 没有新提交' };
  return { tone: 'muted', label: '未知', detail: '暂时无法判断' };
}

export function skillMatches(skill, query, item) {
  const q = String(query || '').trim().toLowerCase();
  if (!q) return true;
  const haystack = [
    skill.label,
    skill.name,
    skill.rel,
    skill.description,
    item?.group, ...(item?.tags || []),
    skill.source || skill.upstream?.source || '',
  ]
    .join('\n')
    .toLowerCase();
  return q.split(/\s+/).every((term) => haystack.includes(term));
}

export function matchesFilter(skill, filter) {
  switch (filter) {
    case 'linked':
      return (skill.enabled || []).length > 0;
    case 'unlinked':
      return (skill.enabled || []).length === 0;
    case 'dirty':
      return (skill.dirty || []).length > 0;
    default:
      return true;
  }
}

export function itemFor(library, rel) {
  return library && Object.hasOwn(library.items, rel) ? library.items[rel] : {};
}

export function visibleSkills(snapshot, ui) {
  return snapshot.skills.filter(skill => {
    const item = itemFor(ui.library, skill.rel);
    return (!ui.favorites || item.favorite) && (ui.group === null ? !item.group : !ui.group || ui.group === item.group)
      && (!ui.tag || item?.tags?.includes(ui.tag))
      && matchesFilter(skill, ui.filter) && skillMatches(skill, ui.search, item);
  });
}

export function filterCounts(snapshot) {
  const counts = { all: snapshot.skills.length, linked: 0, unlinked: 0, dirty: 0 };
  for (const skill of snapshot.skills) {
    if ((skill.enabled || []).length) counts.linked += 1;
    else counts.unlinked += 1;
    if ((skill.dirty || []).length) counts.dirty += 1;
  }
  return counts;
}

export function activeLinkCount(snapshot) {
  return snapshot.skills.reduce((sum, skill) => sum + (skill.enabled || []).length, 0);
}

export function upstreamCount(snapshot) {
  return snapshot.skills.filter((skill) => !!skill.upstream?.source).length;
}

export function targetAttention(target) {
  return (target.broken || 0) + (target.conflicts || 0);
}
