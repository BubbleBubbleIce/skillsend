import assert from 'node:assert/strict';
import test from 'node:test';
import { repositoryRows } from './assets/repository.js';

test('repository rows escape paths and keep the original selection when filtering beyond one page', () => {
  const skills = Array.from({ length: 102 }, (_, i) => ({
    name: 'demo-' + i, path: 'skills/.curated/' + i, status: 'available',
  }));
  skills[101].path = '<script>/folder';
  const selection = new Set([101]);
  const first = repositoryRows(skills, '', selection);
  assert.match(first, /data-more/);
  assert.doesNotMatch(first, /data-index="101"/);
  const match = repositoryRows(skills, 'FOLDER', selection);
  assert.match(match, /data-index="101"[^>]* checked/);
  assert.doesNotMatch(match, /<script>|data-more/);
  assert.match(match, /&lt;script&gt;/);
  assert.match(repositoryRows(skills, '', selection, 200), /data-index="101"/);
});

test('same-repository results allow preview, but block selecting installed and conflicting entries', () => {
  for (const status of ['installed', 'conflict']) {
    const html = repositoryRows([{ name: 'demo', path: '', status }], '', new Set());
    assert.match(html, /input [^>]*disabled/);
    assert.match(html, /button data-preview="0"/);
  }
});
