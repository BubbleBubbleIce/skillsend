import assert from 'node:assert/strict';
import test from 'node:test';
import { visibleSkills } from './assets/lib.js';
import { currentRules, libraryBar } from './assets/library.js';

const state = {
  skills: [{ rel: 'paper', enabled: ['0'] }, { rel: 'draft', enabled: [] }],
  targets: [{id:'0'}, {id:'1'}, {id:'2', missing:true}],
};
const library = { items: {paper:{favorite:true, group:'科研', tags:['LiDAR', '<tool>']}, draft:{group:'科研'}}, profiles:[] };

test('favorites, group, tag, status and terms compose without changing the source', () => {
  const ui = {library, favorites:true, group:'科研', tag:'LiDAR', search:'科研 lidar', filter:'linked'};
  assert.deepEqual(visibleSkills(state,ui),[state.skills[0]]);
  assert.deepEqual(visibleSkills(state,{...ui,filter:'unlinked'}),[]);
  assert.equal(visibleSkills(state,{library,group:'科研'}).length,2);
  assert.equal(visibleSkills(state,{ group:null,library:{items:{paper:{group:'写作'}}} })[0].rel,'draft');
  assert.doesNotMatch(libraryBar(state,ui),/<tool>/);
});

test('capturing current links skips absent Targets and preserves off states', () => {
  assert.deepEqual(currentRules(state).map(r => [r.skill,r.target,r.mode]),[
    ['paper','0','on'],['paper','1','off'],['draft','0','off'],['draft','1','off']
  ]);
});
