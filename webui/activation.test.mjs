import test from 'node:test';
import assert from 'node:assert/strict';
import { renderModal } from './assets/render.js';

test('activation is optional and retries keep successful links', () => {
  const state = {
    targets: [{ id: '0', label: 'Agents' }, { id: '1', label: 'Codex' }, { id: '2', label: 'Claude', missing: true }],
    skills: [{ rel: 'a<b', enabled: [] }, { rel: 'c', enabled: [] }],
  };
  const modal = { type: 'activate', rels: state.skills.map((s) => s.rel) };
  const first = renderModal(state, { modal });
  assert.match(first, /a&lt;b、c/);
  assert.doesNotMatch(first, /checked/);
  assert.match(first, /type="submit" disabled/);
  assert.match(first, /value="2" disabled/);
  state.skills[0].enabled = ['0', '1'];
  state.skills[1].enabled = ['0'];
  modal.errors = ['c · Codex <occupied>'];
  modal.selected = ['0', '1'];
  const retry = renderModal(state, { modal });
  assert.match(retry, /value="0" disabled/);
  assert.match(retry, /value="1"\s+checked/);
  assert.match(retry, /&lt;occupied&gt;/);
});
