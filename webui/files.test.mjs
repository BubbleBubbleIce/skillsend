import assert from 'node:assert/strict';
import test from 'node:test';
import { renderFileTree, renderSource } from './assets/files.js';
import { renderInspectorInner, renderSkillResults } from './assets/render.js';

test('the title reads its own SKILL.md while the row and inspector keep their actions', () => {
  const skills = [{ rel: 'first', label: 'First' }, { rel: 'nested/a"b', label: '<demo>' }];
  const state = { skills, targets: [] };
  const ui = { selectedRel: 'first', search: '', filter: 'all' };
  const list = renderSkillResults(state, ui);
  assert.match(list, /data-action="read-skill" data-skill="nested\/a&quot;b"/);
  assert.match(list, /阅读 &lt;demo&gt; 的 SKILL.md/);
  assert.match(list, /data-action="select-skill" data-skill="nested\/a&quot;b"/);
  const detail = renderInspectorInner(state, ui);
  assert.match(detail, /data-action="read-skill" data-skill="first"/);
  assert.match(detail, /data-action="local-files"/);
});

test('file browser groups tree paths and escapes files and folders', () => {
  const html = renderFileTree([
    { path: 'SKILL.md' },
    { path: '<folder>/nested/demo.py' },
    { path: '<folder>/nested/<x>".js' },
  ]);
  assert.equal(html.match(/<details/g).length, 2);
  assert.match(html, /data-file="2"/);
  assert.match(html, /&lt;x&gt;&quot;.js/);
  assert.doesNotMatch(html, /<folder>|<x>/);
});

test('highlighted and plain source keep code inert, with line numbers', () => {
  const code = 'const v = "<script>" // test\r\nconsole.log(2);\n';
  const html = renderSource('demo.js', code);
  assert.match(html, /file-keyword">const/);
  assert.match(html, /file-comment">\/\/ test/);
  assert.match(html, /file-literal">2/);
  assert.match(html, /1\n2<\/span>/);
  for (const output of [html, renderSource('SKILL.md', code)]) {
    assert.doesNotMatch(output, /<script>/);
    assert.match(output, /&lt;script&gt;/);
  }
});

test('dense generated code retains the complete escaped text without flooding the DOM', () => {
  const source = '1,'.repeat(10500);
  const html = renderSource('dense.json', source + '<b>');
  assert.ok(html.includes(source + '&lt;b&gt;'));
  assert.doesNotMatch(html, /file-literal/);
});
