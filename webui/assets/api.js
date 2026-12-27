export async function request(path, { method = 'GET', body, signal, onProgress } = {}) {
  const headers = { Accept: 'application/json' };
  const init = { method, headers, signal, cache: 'no-store' };
  if (method !== 'GET') {
    headers['Content-Type'] = 'application/json';
    headers['X-Skillberth-Request'] = '1';
    init.body = JSON.stringify(body ?? {});
  }

  let response;
  try {
    response = await fetch(path, init);
  } catch (error) {
    if (signal?.aborted) throw error;
    throw new Error('无法连接到本地 Skillberth 引擎。请确认桌面应用或 `skillsend ui` 仍在运行。');
  }

  if (response.ok && onProgress) return readUpdateStream(response, onProgress);
  const text = await response.text();
  let data = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = null;
    }
  }
  if (!response.ok) {
    const error = new Error(data?.error || `请求失败（${response.status}）`);
    error.status = response.status;
    error.payload = data;
    throw error;
  }
  return data;
}

export const getState = (afterUpdate = false) => request(afterUpdate ? '/api/state?afterUpdate=1' : '/api/state');

export const discover = () => request('/api/discover');
export const refreshDiscover = ({ signal }) =>
  request('/api/discover/refresh', { method: 'POST', body: {}, signal });
export const previewDiscover = (key, signal) =>
  request('/api/discover/preview', { method: 'POST', body: { key }, signal });
export const importDiscover = (key, head, signal) =>
  request('/api/discover/import', { method: 'POST', body: { key, head }, signal });

export const getSkill = (rel) =>
  request(`/api/skill?rel=${encodeURIComponent(rel)}`);

export const getDiff = (path) =>
  request(`/api/hub/diff?path=${encodeURIComponent(path)}`);

export const getScope = () => request('/api/hub/scope');

export const setLink = (skill, target, enabled, source, group) =>
  request('/api/link', { method: 'POST', body: { skill, target, enabled, source, group } });

export const adopt = ({ targetId, entry, source, entries }) =>
  request('/api/targets/adopt', { method: 'POST', body: { target: targetId, entry, source, entries } });

export const removeLink = (target, entry) =>
  request('/api/targets/remove-link', { method: 'POST', body: { target, entry } });

export const pull = () => request('/api/hub/pull', { method: 'POST' });
export const push = () => request('/api/hub/push', { method: 'POST' });

export const commit = (message, scope) =>
  request('/api/hub/commit', { method: 'POST', body: { message, scope } });

export const updateAllStream = ({ onProgress, signal }) =>
  request('/api/hub/update-stream', { method: 'POST', signal, onProgress });

async function readUpdateStream(response, onProgress) {
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let pending = '';
  try {
    for (;;) {
      const { done, value } = await reader.read();
      pending += decoder.decode(value, { stream: !done });
      const lines = pending.split('\n');
      pending = done ? '' : lines.pop();
      for (const line of lines) {
        if (!line.trim()) continue;
        const event = JSON.parse(line);
        if (event.type === 'error') throw new Error(event.error);
        if (event.type === 'done') return event;
        if (event.type === 'progress') onProgress(event);
      }
      if (done) throw new Error('连接中断，未收到结果。');
    }
  } finally {
    reader.releaseLock();
  }
}

export const staleness = ({ signal }) => request('/api/hub/staleness', { method: 'POST', signal });

export const clone = (url) =>
  request('/api/hub/clone', { method: 'POST', body: { url } });

export const setUpstream = (skill, source, ref, path) =>
  request('/api/upstream', { method: 'POST', body: { skill, source, ref, path } });

export const setup = (hub) =>
  request('/api/setup', { method: 'POST', body: { hub } });

export const preview = (rel, signal) => request(`/api/skill/upstream-preview?rel=${encodeURIComponent(rel)}`, { signal });
export const upstreamDiff = (rel, targetSha, path, signal) =>
  request(`/api/skill/upstream-diff?${new URLSearchParams({ rel, targetSha, path })}`, { signal });
export const deletePlan = (rel) => request(`/api/skill/delete-plan?rel=${encodeURIComponent(rel)}`);
export const updateSkill = (skill, force, targetSha, signal) =>
  request('/api/skill/update', { method: 'POST', signal, body: { skill, force, targetSha } });
export const deleteSkill = (skill, allowDirty) =>
  request('/api/skill/delete', { method: 'POST', body: { skill, allowDirty } });
export const prune = () => request('/api/hub/prune-manifest', { method: 'POST' });

export const codexPlugins = () => request('/api/codex/plugins');
export const setCodexPlugin = (id, enabled) =>
  request('/api/codex/plugins', { method: 'POST', body: { id, enabled } });

export const backups = () => request('/api/backups');
export const backupFiles = (id) => request(`/api/backups/files?id=${encodeURIComponent(id)}`);
export const restoreBackup = (id) =>
  request('/api/backups/restore', { method: 'POST', body: { id } });
export const deleteBackup = (id) =>
  request('/api/backups/delete', { method: 'POST', body: { id } });
