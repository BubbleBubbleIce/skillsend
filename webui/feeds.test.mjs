import assert from 'node:assert/strict';
import test from 'node:test';
import { renderFeeds } from './assets/feeds.js';

const builtin = { name: 'builtin', enabled: true, count: 8 };
const team = { name: '<script>', url: 'https://example.test/?a="unsafe"', count: 2, enabled: true };

test('disabled sources remain editable, built-in can only be toggled', () => {
  const html = renderFeeds([builtin, { ...team, enabled: false }]);
  assert.match(html, /内置精选/);
  assert.match(html, /已停用/);
  assert.doesNotMatch(html, /data-feed="refresh"/);
  for (const action of ['edit', 'remove']) {
    assert.equal(html.split(`data-feed="${action}"`).length, 2);
  }
  assert.equal(html.split('data-feed="toggle"').length, 3);
});

test('refresh failures show a retry button and correctly escaped details', () => {
  const html = renderFeeds([builtin, { ...team, lastError: '<img src=x>', fetchedAt: '2026-01-01' }]);
  assert.match(html, /保留上次缓存/);
  assert.match(html, /重试/);
  assert.match(html, /&lt;script&gt;/);
  assert.match(html, /&quot;unsafe&quot;/);
  assert.doesNotMatch(html, /<img|<script/);
});
