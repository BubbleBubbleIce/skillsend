import { request } from './api.js';
import { esc, icon, timeAgo } from './lib.js';

export function renderFeeds(feeds) {
  return feeds.map((feed, index) => {
    const name = index ? esc(feed.name || '未命名索引源') : '内置精选';
    const time = feed.fetchedAt ? `${timeAgo(feed.fetchedAt)}刷新` : '尚未刷新';
    return `<section class="feed-row" data-index="${index}" aria-label="${name}">
      <div class="feed-info">
        <strong>${name}</strong>
        <span class="mini-badge ${feed.enabled ? 'tone-ok' : 'tone-muted'}">${feed.enabled ? '已启用' : '已停用'}</span>
        <span class="quiet" title="${esc(feed.fetchedAt)}">${feed.count} 个 Skill · ${index ? esc(time) : '随版本更新'}</span>
        ${feed.url ? `<code title="${esc(feed.url)}">${esc(feed.url)}</code>` : ''}
        ${feed.lastError ? `<p>${esc(feed.lastError)}${feed.fetchedAt ? '（保留上次缓存）' : ''}</p>` : ''}
      </div>
      <div class="feed-actions">
        ${index && feed.enabled && feed.url ? `<button class="btn btn-small btn-ghost" data-feed="refresh">${icon('refresh', 13)}${feed.lastError ? '重试' : '刷新'}</button>` : ''}
        <button class="btn btn-small btn-quiet" data-feed="toggle">${feed.enabled ? '停用' : '启用'}</button>
        ${index ? `<button class="btn btn-small btn-quiet" data-feed="edit">编辑</button>
          <button class="icon-btn" data-feed="remove" title="移除" aria-label="移除 ${name}">${icon('trash', 15)}</button>` : ''}
      </div>
    </section>`;
  }).join('');
}

function renderEditor(feed) {
  return `<form id="feed-editor">
    <label class="field-label" for="feed-name">索引源名称</label>
    <input id="feed-name" type="text" name="name" placeholder="研究工具" value="${esc(feed?.name)}" required>
    <label class="field-label" for="feed-url">静态 JSON 地址</label>
    <input id="feed-url" type="text" name="url" inputmode="url" placeholder="https://example.com/skills.json" value="${esc(feed?.url)}" required>
    <p class="field-help">只添加可信的 HTTP(S) 索引，请勿填写令牌或密码。测试会访问该地址并检查格式。</p>
    <div class="modal-foot">
      <button type="button" class="btn btn-ghost" data-feed="test">测试连接</button>
      <button type="button" class="btn btn-quiet" data-feed="back">取消</button>
      <button type="submit" class="btn btn-primary">保存</button>
    </div>
  </form>`;
}

export function openFeeds(onChanged) {
  const dialog = document.createElement('dialog');
  dialog.className = 'modal modal-wide feed-manager';
  dialog.setAttribute('aria-labelledby', 'feed-title');
  dialog.innerHTML = `<div class="modal-head">
    <div><p class="eyebrow">Discover</p><h2 id="feed-title">管理索引源</h2></div>
    <button class="icon-btn" data-feed="close" aria-label="关闭">${icon('x')}</button>
  </div>
  <div class="modal-body">
    <p class="modal-lede">更改会写入 Hub 的 <code>feeds.toml</code>。保存时不会联网或提交，刷新后即可浏览新索引。</p>
    <div class="feed-content"></div>
  </div>
  <div class="modal-foot">
    <span role="status"></span>
    <button class="btn btn-ghost btn-small" data-feed="reload" hidden>重新读取</button>
    <button class="btn btn-primary btn-small" data-feed="add" hidden>${icon('plus', 14)}添加索引源</button>
  </div>`;
  const content = dialog.querySelector('.feed-content');
  const status = dialog.querySelector('[role="status"]');
  const add = dialog.querySelector('[data-feed="add"]');
  const reload = dialog.querySelector('[data-feed="reload"]');
  const controller = new AbortController();
  let list;
  let index = 0;
  let busy = false;
  let saving = false;

  function message(text, error = false) {
    status.textContent = text;
    status.classList.toggle('feed-error', error);
    reload.hidden = !error;
  }

  function showList() {
    content.innerHTML = renderFeeds(list.feeds);
    add.hidden = false;
  }

  async function run(action, fields) {
    if (busy) return;
    busy = true;
    const { signal } = controller;
    const initial = action === 'reload';
    saving = !initial && action !== 'refresh' && action !== 'test';
    dialog.querySelectorAll('button, input').forEach(el => { el.disabled = saving || el.dataset.feed !== 'close'; });
    message(saving ? '正在保存…' : initial ? '正在读取…' : action === 'test' ? '正在测试连接…' : '正在刷新…');
    try {
      if (action === 'test') {
        const { count } = await request('/api/feeds/test', { method: 'POST', body: { url: fields.url }, signal });
        message(`索引格式有效，共 ${count} 个 Skill。测试未写入缓存。`);
        return;
      }
      if (initial) {
        list = await request('/api/feeds', { signal });
      } else {
        const body = { index, revision: list.revision };
        if (saving) Object.assign(body, { action }, fields);
        list = await request(saving ? '/api/feeds' : '/api/feeds/refresh', { method: 'POST', body, signal });
      }
      showList();
      if (saving) {
        message(['add', 'edit'].includes(action) ? '已保存，点击刷新获取索引。' : '配置已保存。');
      } else if (action === 'refresh') {
        message(list.feeds[index].lastError ? '刷新失败，请查看索引源提示。' : '已刷新索引。');
      } else message('');
      if (!initial) await onChanged();
    } catch (err) {
      if (!signal.aborted) message(err.message, true);
    } finally {
      busy = saving = false;
      dialog.querySelectorAll('button, input').forEach(el => { el.disabled = false; });
    }
  }

  dialog.addEventListener('click', event => {
    const button = event.target.closest('[data-feed]');
    if (!button) return;
    const action = button.dataset.feed;
    if (action === 'close') return dialog.close();
    if (busy) return;
    message('');
    const row = button.closest('[data-index]');
    if (row) index = Number(row.dataset.index);
    if (action === 'back') return showList();
    if (action === 'add' || action === 'edit') {
      if (action === 'add') index = 0;
      add.hidden = true;
      content.innerHTML = renderEditor(index ? list.feeds[index] : null);
      content.querySelector('input').focus();
    } else if (action === 'remove') {
      add.hidden = true;
      content.innerHTML = `<p>移除索引源「<strong>${esc(list.feeds[index].name)}</strong>」？已导入的 Skill 和 Target 链接将保留。</p>
        <div class="modal-foot"><button class="btn btn-ghost" data-feed="back">取消</button>
          <button class="btn btn-danger" data-feed="confirm">确认移除</button></div>`;
      content.querySelector('button').focus();
    } else if (action === 'test') {
      const url = content.querySelector('#feed-url');
      if (url.reportValidity()) run('test', { url: url.value.trim() });
    } else {
      run(action === 'confirm' ? 'remove' : action);
    }
  });
  dialog.addEventListener('input', () => message(''));
  dialog.addEventListener('submit', event => {
    event.preventDefault();
    run(index ? 'edit' : 'add', Object.fromEntries(new FormData(event.target)));
  });
  dialog.addEventListener('cancel', event => { if (saving) event.preventDefault(); });
  dialog.addEventListener('close', () => {
    controller.abort();
    dialog.remove();
  });
  document.body.append(dialog);
  dialog.showModal();
  run('reload');
}
