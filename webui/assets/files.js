import { request } from './api.js';
import { esc, fmtBytes, icon } from './lib.js';

export function renderFileTree(files) {
  const root = new Map();
  files.forEach(({ path }, index) => {
    const parts = path.split('/');
    const name = parts.pop();
    let dir = root;
    for (const part of parts) {
      if (!dir.has(part)) dir.set(part, new Map());
      dir = dir.get(part);
    }
    dir.set(name, index);
  });
  function branch(dir) {
    return Array.from(dir, ([name, item]) => item instanceof Map
      ? `<details open><summary>${icon('folder', 14)} ${esc(name)}</summary>${branch(item)}</details>`
      : `<button data-file="${item}" title="${esc(files[item].path)}">${icon('file', 14)}<span>${esc(name)}</span></button>`).join('');
  }
  return branch(root);
}

// Highlight common script tokens without interpreting any part as markup.
const tokens = /("(?:[^"\\\n]|\\.)*"?|'(?:[^'\\\n]|\\.)*'?|`(?:[^`\\\n]|\\.)*`?)|((?:#|\/\/)[^\n]*)|\b(\d+(?:\.\d+)?|true|false|null|nil|None|True|False)\b|\b(?:import|package|from|as|export|return|class|const|let|var|func|function|def|for|while|in|break|continue|if|else|elif|then|fi|do|done|try|catch|except|finally|async|await|throw|raise|new|echo|print)\b/g;

export function renderSource(path, text) {
  const source = text.replace(/\r\n?/g, '\n').replace(/\n$/, '');
  const plain = /\.(?:txt|md|markdown)$/i.test(path);
  let code = '';
  let end = 0;
  if (!plain) {
    let count = 0;
    for (const match of source.matchAll(tokens)) {
      // Dense generated files can produce half a million spans in 1 MiB.
      // Keep the entire source visible, switching to plain text in that case.
      if (++count > 10000) {
        code = '';
        end = 0;
        break;
      }
      const kind = match[1] ? 'string' : match[2] ? 'comment' : match[3] ? 'literal' : 'keyword';
      code += esc(source.slice(end, match.index)) + `<span class="file-${kind}">${esc(match[0])}</span>`;
      end = match.index + match[0].length;
    }
  }
  code += esc(source.slice(end));
  const numbers = source.split('\n').map((_, i) => i + 1).join('\n');
  return `<pre class="file-source"><span aria-hidden="true">${numbers}</span><code>${code}</code></pre>`;
}

export async function openFiles({ rel, entry, preview, onReveal, documentOnly = false }) {
  const title = rel || entry.name;
  const origin = rel ? 'Hub' : `上游 · ${preview.head.slice(0, 10)}`;
  const dialog = document.createElement('dialog');
  dialog.className = documentOnly ? 'file-reader skill-reader' : 'file-reader';
  dialog.setAttribute('aria-label', title + (documentOnly ? ' 的 SKILL.md' : ' 文件'));
  const controls = `
    <button class="btn btn-quiet btn-small" data-mode hidden></button>
    <button class="btn btn-ghost btn-small" data-copy hidden>复制原文</button>`;
  const contentPane = `<div class="file-page" tabindex="0" role="region" aria-label="文件内容" ${documentOnly ? 'autofocus' : ''}></div>`;
  dialog.innerHTML = `
    <header>
      ${icon(documentOnly ? 'book' : 'folder', 17)}
      <strong title="${esc(title)}">${esc(title)}</strong>
      <span class="quiet">${documentOnly ? 'SKILL.md' : esc(origin)} · 只读</span>
      <div class="file-actions">
        ${documentOnly ? controls : ''}
        ${onReveal ? `<button class="btn btn-small btn-quiet" data-reveal>${icon('external', 14)} 在 Finder 中显示</button>` : ''}
        <button class="icon-btn" data-close aria-label="关闭文件浏览" title="关闭 (Esc)" ${documentOnly ? '' : 'autofocus'}>${icon('x')}</button>
      </div>
    </header>
    <div class="file-notice" role="alert" hidden></div>
    ${documentOnly ? contentPane : `
    <div class="file-layout">
      <nav aria-label="文件列表"></nav>
      <section>
        <div class="file-toolbar">
          <strong></strong><span class="quiet" data-size></span>
          <div class="file-actions">${controls}</div>
        </div>
        ${contentPane}
      </section>
    </div>`}`;
  const find = (selector) => dialog.querySelector(selector);
  const nav = find('nav');
  const pathLabel = find('.file-toolbar strong');
  const page = find('.file-page');
  const mode = find('[data-mode]');
  const copy = find('[data-copy]');
  let controller = new AbortController();
  const load = (body) => request('/api/skill/files', { method: 'POST', body, signal: controller.signal });
  find('[data-close]').onclick = () => dialog.close();
  if (onReveal) find('[data-reveal]').onclick = async () => {
    const notice = find('.file-notice');
    notice.hidden = true;
    try {
      await onReveal();
    } catch (error) {
      notice.textContent = error.message;
      notice.hidden = false;
    }
  };
  dialog.onclose = () => {
    controller.abort();
    dialog.remove();
  };
  document.body.append(dialog);
  dialog.showModal();
  function message(text, role = 'status') {
    page.innerHTML = `<p class="quiet" role="${role}">${esc(text)}</p>`;
  }

  async function select(file, button) {
    controller.abort();
    controller = new AbortController();
    const { signal } = controller;
    if (button) {
      nav.querySelector('[aria-current]')?.removeAttribute('aria-current');
      button.setAttribute('aria-current', 'true');
      pathLabel.title = pathLabel.textContent = file.path;
      find('[data-size]').textContent = fmtBytes(file.bytes);
    }
    mode.hidden = copy.hidden = true;
    message('正在读取…');
    if (file.bytes > 1024 * 1024) {
      message('超过 1 MiB，仅显示文件信息');
      return;
    }
    try {
      const body = { file: file.path, rel };
      if (preview) {
        const { name, source, ref, path } = entry;
        body.entry = { name, source, ref, path, targetSha: preview.head };
        body.fileToken = preview.fileToken;
      }
      const { content = '', html, unavailable } = await load(body);
      if (signal.aborted) return;
      if (unavailable) {
        message(unavailable);
        return;
      }
      if (!content) {
        message('这个文件是空的。');
        return;
      }
      const positions = { reading: 0, source: 0 };
      function display(reading) {
        const view = reading ? 'reading' : 'source';
        mode.hidden = !html;
        mode.textContent = reading ? '查看原文' : '阅读视图';
        mode.onclick = () => {
          positions[view] = page.scrollTop;
          display(!reading);
        };
        page.innerHTML = reading
          ? `<article class="prose">${html}</article>`
          : renderSource(file.path, content);
        page.scrollLeft = 0;
        page.scrollTop = positions[view];
      }
      display(Boolean(html));
      copy.hidden = false;
      copy.textContent = '复制原文';
      copy.onclick = async () => {
        try {
          await navigator.clipboard.writeText(content);
          if (!signal.aborted) copy.textContent = '已复制';
        } catch {
          if (!signal.aborted) copy.textContent = '复制失败，请手动复制';
        }
      };
    } catch (error) {
      if (!signal.aborted) message(error.message, 'alert');
    }
  }

  if (documentOnly) return select({ path: 'SKILL.md' });
  message('正在读取文件列表…');
  try {
    const files = preview ? preview.files : await load({ rel });
    if (controller.signal.aborted) return;
    nav.innerHTML = renderFileTree(files);
    nav.onclick = (event) => {
      const button = event.target.closest('button[data-file]');
      if (button) select(files[button.dataset.file], button);
    };
    const start = files.findIndex((f) => f.path === 'SKILL.md');
    if (start < 0) throw new Error('没有找到 SKILL.md，请重新扫描');
    await select(files[start], find(`[data-file="${start}"]`));
  } catch (error) {
    if (!controller.signal.aborted) message(error.message, 'alert');
  }
}
