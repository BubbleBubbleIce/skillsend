import assert from 'node:assert/strict';
import test from 'node:test';
import { renderDiscover, renderDiscoverResults } from './assets/discover.js';
import { renderModal } from './assets/render.js';

const entry = {
  key: 'abc', feed: 'builtin', name: 'audit', status: 'available',
  source: 'https://example.com/repo', path: 'skills/audit', ref: 'main',
  author: 'Example', tags: ['Go'], curatedNote: '审阅代码', description: '<img src="x">',
};
const data = {
  feeds: [{ name: 'builtin' }],
  skills: [entry, { ...entry, key: 'def', feed: 'team', name: 'tests', status: 'installed' }],
};

test('Discover combines local text, feed, tag and status filters', () => {
  const filters = { data, search: 'EXAMPLE  审阅 go', tag: 'Go', feed: 'builtin', status: 'available' };
  assert.match(renderDiscoverResults(filters), /data-key="abc"/);
  assert.doesNotMatch(renderDiscoverResults(filters), /data-key="def"/);
  for (const other of [{ search: 'unknown' }, { tag: 'JS' }, { feed: 'team' }, { status: 'installed' }]) {
    assert.match(renderDiscoverResults({ ...filters, ...other }), /清除筛选/);
  }
});

test('only a configured feed enables refresh, and stale results remain visible alongside errors', () => {
  const ui = { data, search: '' };
  assert.doesNotMatch(renderDiscover(ui), /data-action="refresh-discover"/);
  const feed = { name: 'team', url: 'https://example.com/index.json', fetchedAt: '2026-12-01', lastError: '错误 <script>' };
  const html = renderDiscover({ ...ui, data: { ...data, feeds: [...data.feeds, feed] } });
  assert.match(html, /data-action="refresh-discover"/);
  assert.match(html, /错误 &lt;script&gt;（显示本地缓存）/);
  assert.match(html, /data-key="def"/);
});

test('preview escapes remote content, flags scripts, and only enables import after review', () => {
  const preview = {
    head: '123456789abcdef', body: '<script>alert(1)</script>',
    files: [{ path: 'scripts/<unsafe>.sh', bytes: 10, isScript: true }], totalBytes: 10,
  };
  const render = (props) => renderModal({}, { modal: { type: 'discover', entry, ...props } });
  assert.match(render({}), /data-action="import-discover" disabled/);
  const html = render({ preview });
  assert.match(html, /包含 1 个脚本文件/);
  assert.match(html, /scripts\/&lt;unsafe&gt;\.sh/);
  assert.doesNotMatch(html, /<img|<script|<unsafe>/);
  assert.match(html, /&lt;script&gt;alert/);
  assert.match(html, /data-action="import-discover" >/);
  assert.match(render({ preview, error: '请重新预览' }), /data-action="import-discover" disabled/);
  for (const status of ['installed', 'conflict']) {
    assert.doesNotMatch(render({ entry: { ...entry, status }, preview }), /data-action="import-discover"/);
  }
});
