(() => {
  'use strict';

  const $ = (id) => document.getElementById(id);

  const MODE_INFO = {
    readonly: { label: '只读诊断', desc: '仅允许读取系统信息和只读命令，不会修改系统；禁止写文件与修改类命令。', cls: 'mode-readonly' },
    ask: { label: '询问模式', desc: '读取类工具自动执行；执行 shell 命令、写入文件前都会弹窗请你确认。', cls: 'mode-ask' },
    auto: { label: '自主模式', desc: '只读操作与只读命令自动执行；修改类命令、写入文件前弹窗确认。', cls: 'mode-auto' },
    full: { label: '完全访问', desc: '所有操作自动执行（仍强制拦截格式化磁盘、rm -rf / 等灾难命令），并全程记录审计日志。', cls: 'mode-full' },
  };

  const TOOL_INFO = {
    get_system_info: { label: '系统信息', icon: 'SYS' },
    run_shell: { label: '执行命令', icon: '>_' },
    read_file: { label: '读取文件', icon: 'READ' },
    write_file: { label: '写入文件', icon: 'WRITE' },
    list_dir: { label: '列出目录', icon: 'LS' },
    search_files: { label: '搜索文件', icon: 'FIND' },
    get_processes: { label: '进程列表', icon: 'PS' },
    get_network_info: { label: '网络信息', icon: 'NET' },
    get_services: { label: '服务状态', icon: 'SVC' },
    get_logs: { label: '读取日志', icon: 'LOG' },
    write_report: { label: '保存报告', icon: 'RPT' },
  };

  const state = {
    cfg: null,
    meta: null,
    providers: [],
    sessions: [],
    attachments: [],
    sessionId: null,
    sessionTitle: '',
    messages: [],
    running: false,
    abort: null,
    live: null,
    pendingConfirm: null,
    hasNewContent: false,
    drafts: new Map(),
    sessionQuery: '',
    runs: new Map(),
    draftRun: null,
    currentRun: null,
    viewToken: 0,
    fetchedModels: [],
    renderTimer: null,
    settingsAutoOpened: false,
    settingsModels: [],
    settingsEditingId: null,
    activeModelId: null,
    settingsSnapshot: '',
    settingsDirty: false,
    actionConfirmHandler: null,
  };

  const DEFAULT_MODEL_LIMITS = { contextWindow: 128000, maxOutputTokens: 8192 };
  const MAX_ATTACHMENTS = 5;
  const MAX_ATTACHMENT_IMAGE_BYTES = 8 * 1024 * 1024;
  const MAX_ATTACHMENT_TEXT_BYTES = 1024 * 1024;
  const MAX_ATTACHMENT_TOTAL_BYTES = 20 * 1024 * 1024;
  const SCROLL_BOTTOM_THRESHOLD = 80;
  const ATTACHMENT_MIME_BY_EXT = {
    png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', webp: 'image/webp',
    txt: 'text/plain', md: 'text/markdown', markdown: 'text/markdown', log: 'text/plain',
    json: 'application/json', yaml: 'application/yaml', yml: 'application/yaml', xml: 'application/xml',
    csv: 'text/csv', tsv: 'text/tab-separated-values', ini: 'text/plain', conf: 'text/plain', cfg: 'text/plain',
    sh: 'text/x-shellscript', bash: 'text/x-shellscript', zsh: 'text/x-shellscript',
    py: 'text/x-python', js: 'text/javascript', ts: 'text/typescript', tsx: 'text/typescript', jsx: 'text/javascript',
    go: 'text/x-go', java: 'text/x-java-source', c: 'text/x-c', h: 'text/x-c', cpp: 'text/x-c++', hpp: 'text/x-c++',
    cs: 'text/x-csharp', php: 'text/x-php', rb: 'text/x-ruby', rs: 'text/x-rust', sql: 'application/sql',
    html: 'text/html', htm: 'text/html', css: 'text/css', toml: 'application/toml',
    properties: 'text/plain', env: 'text/plain', service: 'text/plain', desktop: 'text/plain',
  };

  function normalizeEffort(effort) {
    return (effort === 'low' || effort === 'medium' || effort === 'high' || effort === 'max') ? effort : 'default';
  }

  function normalizeReasoningMode(mode) {
    return mode === 'expanded' || mode === 'hidden' ? mode : 'collapsed';
  }

  function reasoningMode() {
    return normalizeReasoningMode(state.cfg && state.cfg.reasoningMode);
  }

  // ---------------------------------------------------------------------------
  // 基础工具
  // ---------------------------------------------------------------------------

  function esc(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  async function api(url, opts = {}) {
    const res = await fetch(url, {
      headers: { 'Content-Type': 'application/json' },
      ...opts,
    });
    const text = await res.text();
    let data = null;
    if (text) {
      try { data = JSON.parse(text); } catch (_) { data = null; }
    }
    if (!res.ok) {
      const msg = (data && (data.error || data.message)) || `请求失败（HTTP ${res.status}）`;
      throw new Error(msg);
    }
    return data;
  }

  function toast(message, type) {
    const box = $('toastContainer');
    const el = document.createElement('div');
    el.className = 'toast' + (type === 'error' ? ' error' : '');
    el.textContent = message;
    box.appendChild(el);
    setTimeout(() => {
      el.classList.add('out');
      setTimeout(() => el.remove(), 300);
    }, type === 'error' ? 5200 : 3200);
  }

  function fmtDuration(ms) {
    if (!ms && ms !== 0) return '';
    if (ms < 1000) return `${ms}ms`;
    return `${(ms / 1000).toFixed(1)}s`;
  }

  function formatSessionTime(ms) {
    if (!ms) return '';
    const d = new Date(ms);
    const now = new Date();
    const sameDay = d.toDateString() === now.toDateString();
    const pad = (n) => (n < 10 ? '0' : '') + n;
    if (sameDay) return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
    if (d.getFullYear() === now.getFullYear()) return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  }

  function formatFileSize(bytes) {
    const n = Number(bytes) || 0;
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
    return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  }

  function classifyLocalFile(file) {
    const name = file.name || '附件';
    const ext = (name.includes('.') ? name.split('.').pop() : '').toLowerCase();
    const extMime = ATTACHMENT_MIME_BY_EXT[ext] || '';
    let mime = String(file.type || '').toLowerCase().split(';')[0];
    if (extMime && (!mime || mime === 'application/octet-stream' || mime.split('/')[0] !== extMime.split('/')[0])) {
      mime = extMime;
    }
    if (!mime) mime = extMime;
    if (mime === 'image/jpg') mime = 'image/jpeg';
    if (mime && mime.startsWith('image/')) {
      if (mime !== 'image/png' && mime !== 'image/jpeg' && mime !== 'image/gif' && mime !== 'image/webp') {
        throw new Error(`暂不支持图片「${name}」的格式（支持 PNG/JPG/GIF/WEBP）`);
      }
      if (file.size > MAX_ATTACHMENT_IMAGE_BYTES) {
        throw new Error(`图片「${name}」超过 8MB 大小限制`);
      }
      return { mime: mime, kind: 'image' };
    }
    const textLike = (mime && (mime.startsWith('text/') || mime === 'application/json' || mime === 'application/xml' ||
      mime === 'application/yaml' || mime === 'application/x-yaml' || mime === 'application/toml' ||
      mime === 'application/sql' || mime === 'application/javascript' || mime === 'application/x-sh'));
    if (!textLike) {
      throw new Error(`暂不支持文件「${name}」（支持常见图片和文本/日志/代码文件）`);
    }
    if (file.size > MAX_ATTACHMENT_TEXT_BYTES) {
      throw new Error(`文本文件「${name}」超过 1MB 大小限制`);
    }
    return { mime: mime, kind: 'text' };
  }

  function readFileAsDataURL(file) {
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result || ''));
      reader.onerror = () => reject(new Error(`读取文件「${file.name || ''}」失败`));
      reader.readAsDataURL(file);
    });
  }

  function extractClipboardFiles(dt) {
    if (!dt) return [];
    const files = [];
    const push = (f) => {
      if (f && typeof f.size === 'number' && f.size > 0 && files.indexOf(f) === -1) files.push(f);
    };
    try {
      if (dt.files && dt.files.length) {
        for (let i = 0; i < dt.files.length; i++) push(dt.files[i]);
      } else if (dt.items) {
        for (let i = 0; i < dt.items.length; i++) {
          const item = dt.items[i];
          if (!item) continue;
          if (item.kind === 'file' || (item.type && String(item.type).indexOf('image/') === 0)) {
            try {
              const f = item.getAsFile && item.getAsFile();
              push(f);
            } catch (_) {}
          }
        }
      }
    } catch (_) {}
    return files;
  }

  function addClipboardEncoded(payload) {
    if (!payload || typeof payload !== 'object') return;
    const files = Array.isArray(payload.files) ? payload.files : [];
    const errors = Array.isArray(payload.errors) ? payload.errors : [];
    for (const err of errors) if (err) toast(String(err), 'error');
    let added = 0;
    let total = state.attachments.reduce((sum, item) => sum + (Number(item.size) || 0), 0);
    for (const item of files) {
      if (!item) continue;
      if (state.attachments.length >= MAX_ATTACHMENTS) {
        toast(`一次最多添加 ${MAX_ATTACHMENTS} 个附件`, 'error');
        break;
      }
      try {
        let dataUrl = String(item.dataUrl || '');
        if (!dataUrl && item.data) {
          const mime = String(item.mime || 'application/octet-stream').toLowerCase();
          dataUrl = 'data:' + mime + ';base64,' + String(item.data);
        }
        if (dataUrl.indexOf('data:') !== 0) throw new Error('剪贴板附件数据无效');
        const comma = dataUrl.indexOf(',');
        if (comma < 5) throw new Error('剪贴板附件数据无效');
        const headerMime = dataUrl.slice(5, comma).split(';')[0].toLowerCase();
        const name = String(item.name || '剪贴板附件');
        let mime = String(item.mime || headerMime || '').toLowerCase().split(';')[0];
        if (!mime) mime = headerMime;
        const data = dataUrl.slice(comma + 1);
        let size = Number(item.size);
        if (!Number.isFinite(size) || size <= 0) {
          size = Math.floor((data.length * 3) / 4) - (data.endsWith('==') ? 2 : (data.endsWith('=') ? 1 : 0));
        }
        size = Math.max(0, size);
        const info = classifyLocalFile({ name: name, type: mime, size: size });
        if (total + size > MAX_ATTACHMENT_TOTAL_BYTES) {
          toast('附件总大小不能超过 20MB', 'error');
          break;
        }
        state.attachments.push({
          localId: 'local_' + Date.now() + '_' + Math.random().toString(36).slice(2, 8),
          name: name,
          mime: info.mime,
          size: size,
          kind: info.kind,
          data: data,
          dataUrl: dataUrl,
        });
        total += size;
        added += 1;
      } catch (e) {
        toast((e && e.message) || '添加剪贴板附件失败', 'error');
      }
    }
    if (added > 0) {
      renderAttachmentBar();
      toast(added === 1 ? '已从剪贴板添加附件' : `已从剪贴板添加 ${added} 个附件`);
    }
  }

  window.__usbAgentAddClipboardFiles = addClipboardEncoded;

  function renderAttachmentBar() {
    const bar = $('attachmentBar');
    if (!bar) return;
    bar.innerHTML = '';
    if (!state.attachments.length) {
      bar.hidden = true;
      return;
    }
    bar.hidden = false;
    state.attachments.forEach((att) => {
      const chip = document.createElement('div');
      chip.className = 'attachment-chip' + (att.kind === 'image' ? ' image' : '');
      if (att.kind === 'image' && att.dataUrl) {
        const img = document.createElement('img');
        img.src = att.dataUrl;
        img.alt = att.name || '图片';
        chip.appendChild(img);
      } else {
        const icon = document.createElement('span');
        icon.className = 'attachment-chip-icon';
        icon.textContent = '📄';
        chip.appendChild(icon);
      }
      const txt = document.createElement('div');
      txt.className = 'attachment-chip-text';
      const nameEl = document.createElement('span');
      nameEl.className = 'attachment-chip-name';
      nameEl.textContent = att.name || '附件';
      nameEl.title = att.name || '';
      const sizeEl = document.createElement('span');
      sizeEl.className = 'attachment-chip-size';
      sizeEl.textContent = formatFileSize(att.size);
      txt.append(nameEl, sizeEl);
      chip.appendChild(txt);
      const rm = document.createElement('button');
      rm.type = 'button';
      rm.className = 'attachment-chip-remove';
      rm.title = '移除附件';
      rm.setAttribute('aria-label', '移除附件');
      rm.textContent = '×';
      rm.addEventListener('click', (e) => {
        e.stopPropagation();
        state.attachments = state.attachments.filter((item) => item.localId !== att.localId);
        renderAttachmentBar();
      });
      chip.appendChild(rm);
      bar.appendChild(chip);
    });
  }

  function resetAttachments() {
    state.attachments = [];
    renderAttachmentBar();
    const input = $('fileInput');
    if (input) input.value = '';
  }

  function draftKey() {
    return state.sessionId ? 's:' + state.sessionId : '__new__';
  }

  function saveCurrentDraft() {
    const input = $('input');
    const text = input ? input.value : '';
    const key = draftKey();
    if (!text && !state.attachments.length) {
      state.drafts.delete(key);
      return;
    }
    state.drafts.set(key, { text: text, attachments: state.attachments.slice() });
  }

  function restoreDraft(key) {
    const draft = state.drafts.get(key);
    const input = $('input');
    if (input) input.value = draft ? draft.text : '';
    state.attachments = draft && Array.isArray(draft.attachments) ? draft.attachments.slice() : [];
    renderAttachmentBar();
    const fileInput = $('fileInput');
    if (fileInput) fileInput.value = '';
    autoResize();
  }

  async function addFiles(fileList) {
    const files = Array.prototype.slice.call(fileList || []);
    if (!files.length) return;
    let total = state.attachments.reduce((sum, item) => sum + (item.size || 0), 0);
    for (const file of files) {
      if (state.attachments.length >= MAX_ATTACHMENTS) {
        toast(`一次最多添加 ${MAX_ATTACHMENTS} 个附件`, 'error');
        break;
      }
      try {
        const info = classifyLocalFile(file);
        if (total + file.size > MAX_ATTACHMENT_TOTAL_BYTES) {
          toast('附件总大小不能超过 20MB', 'error');
          break;
        }
        const dataUrl = await readFileAsDataURL(file);
        let mime = info.mime;
        const comma = dataUrl.indexOf(',');
        if (dataUrl.startsWith('data:') && comma > 5) {
          const headerMime = dataUrl.slice(5, comma).split(';')[0].toLowerCase();
          const usable = headerMime && headerMime !== 'application/octet-stream'
            && !(info.kind === 'image' && !headerMime.startsWith('image/'));
          if (usable) mime = headerMime === 'image/jpg' ? 'image/jpeg' : headerMime;
        }
        const data = comma >= 0 ? dataUrl.slice(comma + 1) : dataUrl;
        state.attachments.push({
          localId: 'local_' + Date.now() + '_' + Math.random().toString(36).slice(2, 8),
          name: file.name || '附件',
          mime: mime,
          size: file.size,
          kind: info.kind,
          data: data,
          dataUrl: dataUrl,
        });
        total += file.size;
      } catch (e) {
        toast(e.message || '添加附件失败', 'error');
      }
    }
    renderAttachmentBar();
  }

  function attachmentRequestList(list) {
    return (list || []).map((att) => {
      if (att.data) return { name: att.name, mime: att.mime, data: att.data };
      return { id: att.id, name: att.name, mime: att.mime };
    });
  }

  function attachmentDisplayList(list) {
    return (list || []).map((att) => ({
      id: att.id || '',
      name: att.name || '附件',
      mime: att.mime || '',
      size: att.size || 0,
      kind: att.kind || 'text',
      dataUrl: att.dataUrl || (att.id ? '/api/attachments/' + encodeURIComponent(att.id) : ''),
    }));
  }

  function buildAttachmentNodes(attachments) {
    if (!attachments || !attachments.length) return null;
    const box = document.createElement('div');
    box.className = 'msg-attachments';
    for (const att of attachments) {
      const imgSrc = att.dataUrl || (att.id ? '/api/attachments/' + encodeURIComponent(att.id) : '');
      if (att.kind === 'image' && imgSrc) {
        const img = document.createElement('img');
        img.className = 'msg-attachment-img';
        img.src = imgSrc;
        img.alt = att.name || '图片';
        img.title = att.name || '';
        box.appendChild(img);
      } else {
        const chip = document.createElement('div');
        chip.className = 'msg-attachment-file';
        chip.textContent = (att.name || '附件') + (att.size ? ` (${formatFileSize(att.size)})` : '');
        chip.title = chip.textContent;
        box.appendChild(chip);
      }
    }
    return box;
  }

  async function copyTextToClipboard(text) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch (_) {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      let copied = false;
      try { copied = document.execCommand('copy'); } catch (_) {}
      ta.remove();
      return copied;
    }
  }

  function closeContextMenu() {
    const menu = $('contextMenu');
    if (!menu) return;
    menu.hidden = true;
    menu.innerHTML = '';
  }

  function showContextMenu(x, y, items) {
    const menu = $('contextMenu');
    if (!menu) return;
    menu.innerHTML = '';
    for (const item of items || []) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'context-menu-item' + (item.danger ? ' danger' : '');
      btn.textContent = item.label;
      btn.addEventListener('click', (e) => {
        e.preventDefault();
        e.stopPropagation();
        closeContextMenu();
        if (typeof item.onClick === 'function') item.onClick();
      });
      menu.appendChild(btn);
    }
    menu.hidden = false;
    const rect = menu.getBoundingClientRect();
    const left = Math.max(4, Math.min(x, window.innerWidth - rect.width - 4));
    const top = Math.max(4, Math.min(y, window.innerHeight - rect.height - 4));
    menu.style.left = left + 'px';
    menu.style.top = top + 'px';
  }

  function openActionConfirm(opts) {
    state.actionConfirmHandler = opts && opts.onConfirm ? opts.onConfirm : null;
    $('actionConfirmTitle').textContent = (opts && opts.title) || '确认操作';
    $('actionConfirmMessage').textContent = (opts && opts.message) || '';
    const okBtn = $('actionConfirmOkBtn');
    okBtn.textContent = (opts && opts.confirmText) || '确定';
    okBtn.className = 'primary-btn' + (opts && opts.danger ? ' danger' : '');
    okBtn.disabled = false;
    $('actionConfirmCancelBtn').disabled = false;
    $('actionConfirmModal').hidden = false;
    setTimeout(() => okBtn.focus(), 30);
  }

  function closeActionConfirm() {
    state.actionConfirmHandler = null;
    $('actionConfirmModal').hidden = true;
  }

  async function runActionConfirm() {
    const fn = state.actionConfirmHandler;
    if (!fn) { closeActionConfirm(); return; }
    $('actionConfirmOkBtn').disabled = true;
    $('actionConfirmCancelBtn').disabled = true;
    try {
      await fn();
    } finally {
      closeActionConfirm();
    }
  }

  // ---------------------------------------------------------------------------
  // Markdown 渲染（无外部依赖，所有内容先转义）
  // ---------------------------------------------------------------------------

  function renderCodeBlock(lang, code) {
    return `<div class="code-block"><div class="code-head"><span class="code-lang">${esc(lang)}</span><button class="copy-btn" type="button">复制</button></div><pre><code>${esc(code)}</code></pre></div>`;
  }

  function renderMarkdown(raw) {
    if (raw == null) return '';
    let text = String(raw).replace(/\r\n?/g, '\n');
    const fences = (text.match(/^```/gm) || []).length;
    if (fences % 2 === 1) text += '\n```';

    const codeBlocks = [];
    text = text.replace(/```([^\n`]*)\n([\s\S]*?)```/g, (m, lang, code) => {
      const idx = codeBlocks.push({ lang: (lang || '').trim() || '代码', code: code.replace(/\n$/, '') }) - 1;
      return `\n\n@@CODEBLOCK_${idx}@@\n\n`;
    });

    const inlineMd = (s) => {
      let t = esc(s);
      const inlineCodes = [];
      t = t.replace(/`([^`]+)`/g, (m, c) => {
        inlineCodes.push(c);
        return `\u0001IC${inlineCodes.length - 1}\u0001`;
      });
      t = t.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
      t = t.replace(/(^|[\s(（])\*([^*\n]+)\*(?=[\s).,!?:;，。！？：；）]|$)/g, '$1<em>$2</em>');
      t = t.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, '<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>');
      t = t.replace(/\u0001IC(\d+)\u0001/g, (m, i) => `<code>${inlineCodes[Number(i)]}</code>`);
      return t;
    };

    const lines = text.split('\n');
    let html = '';
    let listType = null;
    let para = [];

    const closeList = () => {
      if (listType) {
        html += `</${listType}>`;
        listType = null;
      }
    };
    const flushPara = () => {
      if (para.length) {
        html += `<p>${para.map(inlineMd).join('<br>')}</p>`;
        para = [];
      }
    };

    for (const line of lines) {
      const trimmed = line.trim();
      const cb = trimmed.match(/^@@CODEBLOCK_(\d+)@@$/);
      if (cb) {
        flushPara(); closeList();
        const b = codeBlocks[Number(cb[1])];
        html += renderCodeBlock(b.lang, b.code);
        continue;
      }
      if (!trimmed) {
        flushPara(); closeList();
        continue;
      }
      const h = trimmed.match(/^(#{1,4})\s+(.+)$/);
      if (h) {
        flushPara(); closeList();
        const lvl = Math.min(h[1].length + 1, 5);
        html += `<h${lvl}>${inlineMd(h[2])}</h${lvl}>`;
        continue;
      }
      if (/^(-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
        flushPara(); closeList();
        html += '<hr>';
        continue;
      }
      const bq = trimmed.match(/^>\s?(.*)$/);
      if (bq) {
        flushPara(); closeList();
        html += `<blockquote>${inlineMd(bq[1])}</blockquote>`;
        continue;
      }
      const ul = trimmed.match(/^[-*+]\s+(.*)$/);
      if (ul) {
        flushPara();
        if (listType !== 'ul') { closeList(); html += '<ul>'; listType = 'ul'; }
        html += `<li>${inlineMd(ul[1])}</li>`;
        continue;
      }
      const ol = trimmed.match(/^\d+[.)]\s+(.*)$/);
      if (ol) {
        flushPara();
        if (listType !== 'ol') { closeList(); html += '<ol>'; listType = 'ol'; }
        html += `<li>${inlineMd(ol[1])}</li>`;
        continue;
      }
      closeList();
      para.push(line);
    }
    flushPara(); closeList();
    return html;
  }

  // ---------------------------------------------------------------------------
  // 空状态与消息渲染
  // ---------------------------------------------------------------------------

  function buildEmptyState() {
    const wrap = document.createElement('div');
    wrap.className = 'empty-state';
    wrap.innerHTML = `
      <div class="empty-logo" aria-hidden="true">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
          <path d="M12 2.5 4.5 5.4v6.1c0 4.6 3.1 8.6 7.5 10 4.4-1.4 7.5-5.4 7.5-10V5.4L12 2.5Z"/>
          <path d="m8.6 11.6 2.3 2.3 4.5-4.6"/>
        </svg>
      </div>
      <h1>现场 Linux 排查助手</h1>
      <p>接入任意兼容的大模型接口，让 AI 读取系统信息、分析日志并执行诊断命令；会话、报告与审计日志自动保存在 U 盘。</p>
      <div class="suggestion-grid">
        <button class="suggestion-card" type="button" data-prompt="检查一下这台机器的整体健康状况：系统版本、CPU/内存/磁盘使用率、负载、失败的服务，并给出结论。">
          <span class="suggestion-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12h4l2.5-6 4 12 2.5-6h5"/></svg></span>
          <span class="suggestion-body"><span class="suggestion-title">系统健康检查</span><span class="suggestion-desc">版本、负载、内存与磁盘</span></span>
        </button>
        <button class="suggestion-card" type="button" data-prompt="这台机器连不上网了，帮我排查网络：网卡、IP、路由、DNS、代理设置和常见连通性问题。">
          <span class="suggestion-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.5 2.6 3.8 5.6 3.8 9s-1.3 6.4-3.8 9c-2.5-2.6-3.8-5.6-3.8-9S9.5 5.6 12 3Z"/></svg></span>
          <span class="suggestion-body"><span class="suggestion-title">排查网络连接</span><span class="suggestion-desc">网卡、IP、路由、DNS 与代理</span></span>
        </button>
        <button class="suggestion-card" type="button" data-prompt="查看最近的系统错误日志和失败的服务，分析可能的原因。">
          <span class="suggestion-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3 2.8 19h18.4L12 3Z"/><path d="M12 9.5v4.5M12 17h.01"/></svg></span>
          <span class="suggestion-body"><span class="suggestion-title">分析系统错误</span><span class="suggestion-desc">最近错误日志与失败服务</span></span>
        </button>
        <button class="suggestion-card" type="button" data-prompt="分析磁盘空间占用情况，找出占用最大的目录和可能可以清理的内容，并生成报告。">
          <span class="suggestion-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 12h18M7 15.5h.01M10 15.5h.01"/></svg></span>
          <span class="suggestion-body"><span class="suggestion-title">分析磁盘占用</span><span class="suggestion-desc">分区容量与大目录定位</span></span>
        </button>
      </div>`;
    wrap.querySelectorAll('.suggestion-card').forEach((btn) => {
      btn.addEventListener('click', () => {
        const input = $('input');
        input.value = btn.dataset.prompt || '';
        autoResize();
        input.focus();
      });
    });
    return wrap;
  }

  function removeEmptyState() {
    const e = document.querySelector('#messages .empty-state');
    if (e) e.remove();
  }

  function updateScrollBottomBtn() {
    const btn = $('scrollBottomBtn');
    const el = $('messages');
    if (!btn || !el) return;
    const distance = el.scrollHeight - el.scrollTop - el.clientHeight;
    if (distance <= SCROLL_BOTTOM_THRESHOLD) state.hasNewContent = false;
    const show = distance > SCROLL_BOTTOM_THRESHOLD && el.scrollHeight > el.clientHeight + 80;
    btn.hidden = !show;
    const hasNew = show && state.hasNewContent;
    btn.classList.toggle('has-new', hasNew);
    const label = hasNew ? '有新内容，回到底部' : '回到底部';
    btn.title = label + ' (End / Ctrl+End)';
    btn.setAttribute('aria-label', label);
  }

  function setScrollTopInstant(el, top) {
    const prev = el.style.scrollBehavior;
    try {
      el.style.scrollBehavior = 'auto';
      el.scrollTop = top;
    } finally {
      el.style.scrollBehavior = prev;
    }
  }

  function jumpToBottom() {
    const el = $('messages');
    if (!el) return;
    state.hasNewContent = false;
    setScrollTopInstant(el, el.scrollHeight);
    updateScrollBottomBtn();
  }

  function scrollToBottom(force) {
    const el = $('messages');
    if (!el) return;
    const distance = el.scrollHeight - el.scrollTop - el.clientHeight;
    const near = distance <= SCROLL_BOTTOM_THRESHOLD;
    if (force || near) {
      // 自动跟随流式输出时避免 CSS smooth 动画累积造成滚动滞后
      setScrollTopInstant(el, el.scrollHeight);
      state.hasNewContent = false;
    } else if (el.scrollHeight > el.clientHeight + 80) {
      // 用户正在上翻阅读历史，新内容到达时不抢滚动位置，只在箭头上提示
      state.hasNewContent = true;
    }
    updateScrollBottomBtn();
  }

  function appendUserBubble(text, opts) {
    opts = opts || {};
    removeEmptyState();
    const row = document.createElement('div');
    row.className = 'msg user';
    if (typeof opts.index === 'number') row.dataset.index = String(opts.index);
    const wrap = document.createElement('div');
    wrap.className = 'user-msg-wrap';
    const attachmentNodes = buildAttachmentNodes(opts.attachments);
    const bubble = document.createElement('div');
    bubble.className = 'bubble';
    bubble.textContent = text || '';
    if (!text) bubble.hidden = true;
    const actions = document.createElement('div');
    actions.className = 'msg-actions';
    const editBtn = document.createElement('button');
    editBtn.type = 'button';
    editBtn.className = 'msg-action-btn';
    editBtn.textContent = '编辑';
    editBtn.title = '编辑后重新发送';
    const copyBtn = document.createElement('button');
    copyBtn.type = 'button';
    copyBtn.className = 'msg-action-btn';
    copyBtn.textContent = '复制';
    copyBtn.title = '复制这条消息';
    actions.append(editBtn, copyBtn);
    if (attachmentNodes) wrap.appendChild(attachmentNodes);
    wrap.append(bubble, actions);
    row.appendChild(wrap);
    if (typeof opts.index === 'number') {
      const idx = opts.index;
      editBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        startEditUserMessage(idx);
      });
      copyBtn.addEventListener('click', async (e) => {
        e.stopPropagation();
        const ok = await copyTextToClipboard(text);
        if (ok) toast('已复制消息');
      });
      row.addEventListener('contextmenu', (e) => {
        e.preventDefault();
        e.stopPropagation();
        showContextMenu(e.clientX, e.clientY, [
          { label: '编辑并重新发送', onClick: () => startEditUserMessage(idx) },
          { label: '复制消息', onClick: async () => {
            const ok = await copyTextToClipboard(text);
            if (ok) toast('已复制消息');
          } },
        ]);
      });
    }
    $('messages').appendChild(row);
    scrollToBottom(true);
  }

  function startEditUserMessage(index) {
    if (state.running) {
      toast('任务执行中，请先等待完成或点击“停止”');
      return;
    }
    const msg = state.messages[index];
    if (!msg || msg.role !== 'user') return;
    const row = $('messages').querySelector('.msg.user[data-index="' + String(index) + '"]');
    if (!row) return;
    const wrap = row.querySelector('.user-msg-wrap');
    if (!wrap) return;
    const existing = wrap.querySelector('.edit-wrap');
    if (existing) {
      const oldInput = existing.querySelector('.edit-input');
      if (oldInput) oldInput.focus();
      return;
    }
    const bubble = wrap.querySelector('.bubble');
    const actions = wrap.querySelector('.msg-actions');
    const hasText = !!(msg.content || '').trim();
    if (bubble) bubble.hidden = true;
    if (actions) actions.hidden = true;

    const editor = document.createElement('div');
    editor.className = 'edit-wrap';
    const ta = document.createElement('textarea');
    ta.className = 'edit-input';
    ta.value = msg.content || '';
    ta.rows = 2;
    const hint = document.createElement('div');
    hint.className = 'edit-hint';
    const attCount = (msg.attachments || []).length;
    hint.textContent = (attCount ? `保留 ${attCount} 个附件 · ` : '') + 'Ctrl+Enter 发送 · Esc 取消';
    const btnRow = document.createElement('div');
    btnRow.className = 'edit-actions';
    const cancelBtn = document.createElement('button');
    cancelBtn.type = 'button';
    cancelBtn.className = 'ghost-btn small';
    cancelBtn.textContent = '取消';
    const submitBtn = document.createElement('button');
    submitBtn.type = 'button';
    submitBtn.className = 'primary-btn small';
    submitBtn.textContent = '保存并重新发送';
    btnRow.append(cancelBtn, submitBtn);
    editor.append(ta, hint, btnRow);
    wrap.appendChild(editor);

    const resize = () => {
      ta.style.height = 'auto';
      ta.style.height = Math.min(Math.max(ta.scrollHeight, 60), 260) + 'px';
    };
    const cancel = () => {
      editor.remove();
      if (bubble) bubble.hidden = !hasText;
      if (actions) actions.hidden = false;
    };
    const submit = () => {
      const text = ta.value.trim();
      if (!text && !(msg.attachments || []).length) {
        toast('消息不能为空', 'error');
        ta.focus();
        return;
      }
      if (state.running) return;
      sendMessage(text, { editIndex: index });
    };
    cancelBtn.addEventListener('click', cancel);
    submitBtn.addEventListener('click', submit);
    ta.addEventListener('input', resize);
    ta.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        cancel();
      } else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
        e.preventDefault();
        submit();
      }
    });
    resize();
    ta.focus();
    try { ta.setSelectionRange(ta.value.length, ta.value.length); } catch (_) {}
  }

  function buildReasoningBlock(text, opts) {
    const mode = reasoningMode();
    if (mode === 'hidden' && !(opts && opts.force)) return null;
    const details = document.createElement('details');
    details.className = 'reasoning';
    if (opts && opts.hidden) details.hidden = true;
    details.open = mode === 'expanded';
    const summary = document.createElement('summary');
    const title = document.createElement('span');
    title.className = 'reasoning-title';
    title.textContent = '思考过程';
    const action = document.createElement('span');
    action.className = 'reasoning-action';
    summary.append(title, action);
    const body = document.createElement('div');
    body.className = 'reasoning-text';
    body.textContent = text || '';
    details.append(summary, body);
    const sync = () => {
      action.textContent = details.open ? '收起' : '展开';
      details.setAttribute('aria-expanded', details.open ? 'true' : 'false');
    };
    details.addEventListener('toggle', sync);
    sync();
    return details;
  }

  function appendErrorBubble(text) {
    removeEmptyState();
    const row = document.createElement('div');
    row.className = 'system-error';
    row.textContent = '出错了：' + text;
    $('messages').appendChild(row);
    scrollToBottom(true);
  }

  // ---------------------------------------------------------------------------
  // 工具卡片
  // ---------------------------------------------------------------------------

  function parseArgs(raw) {
    try {
      const v = JSON.parse(raw || '{}');
      return v && typeof v === 'object' && !Array.isArray(v) ? v : {};
    } catch (_) {
      return {};
    }
  }

  function toolSummary(name, args) {
    if (name === 'run_shell') return String(args.command || '').replace(/\s+/g, ' ').trim();
    if (name === 'read_file' || name === 'write_file' || name === 'list_dir') return args.path || '';
    if (name === 'search_files') return `${args.query || ''} @ ${args.path || ''}`;
    if (name === 'get_logs') {
      if (args.source === 'file') return args.path || '';
      return [args.source || 'journal', args.unit, args.since].filter(Boolean).join(' · ');
    }
    if (name === 'get_processes') return [args.sort_by, args.filter].filter(Boolean).join(' · ');
    if (name === 'get_services') return args.filter || '';
    if (name === 'write_report') return args.title || '';
    return '';
  }

  function toolCommandPreview(name, args) {
    if (name === 'run_shell') return '$ ' + (args.command || '');
    if (name === 'write_file') {
      const content = typeof args.content === 'string' ? args.content : '';
      let out = `文件: ${args.path || ''}\n大小: ${content.length} 字符`;
      if (args.reason) out += `\n原因: ${args.reason}`;
      return out;
    }
    if (name === 'write_report') {
      const content = typeof args.content === 'string' ? args.content : '';
      return `标题: ${args.title || ''}\n正文: ${content.length} 字符`;
    }
    const copy = { ...args };
    delete copy.content;
    if (!Object.keys(copy).length) return '';
    try { return JSON.stringify(copy, null, 2); } catch (_) { return ''; }
  }

  function buildToolCard(tc, result, opts = {}) {
    const info = TOOL_INFO[tc.name] || { label: tc.name, icon: 'TOOL' };
    const args = parseArgs(tc.arguments);

    const card = document.createElement('div');
    card.className = 'tool-card';
    card.dataset.toolId = tc.id;

    const head = document.createElement('div');
    head.className = 'tool-head';
    const icon = document.createElement('span');
    icon.className = 'tool-icon';
    icon.textContent = info.icon;
    const nameEl = document.createElement('span');
    nameEl.className = 'tool-name';
    nameEl.textContent = info.label;
    const sumEl = document.createElement('span');
    sumEl.className = 'tool-summary';
    sumEl.textContent = toolSummary(tc.name, args) || '—';
    sumEl.title = sumEl.textContent;
    const statusEl = document.createElement('span');
    statusEl.className = 'tool-status';
    head.append(icon, nameEl, sumEl, statusEl);

    const body = document.createElement('div');
    body.className = 'tool-body';
    const preview = toolCommandPreview(tc.name, args);
    if (preview) {
      const pre = document.createElement('pre');
      pre.className = 'tool-cmd';
      pre.textContent = preview;
      body.appendChild(pre);
    }
    const details = document.createElement('details');
    details.className = 'tool-output';
    details.hidden = true;
    const summary = document.createElement('summary');
    summary.textContent = '查看输出';
    const outPre = document.createElement('pre');
    outPre.className = 'tool-out';
    details.append(summary, outPre);
    body.appendChild(details);

    card.append(head, body);

    const handle = {
      card,
      statusEl,
      details,
      outPre,
      summary,
      done: false,
      setStatus(kind, text) {
        statusEl.className = 'tool-status status-' + kind;
        statusEl.textContent = text;
      },
      setOutput(text, open) {
        const t = text || '';
        outPre.textContent = t;
        details.hidden = !t;
        if (t) {
          summary.textContent = `查看输出（${t.length.toLocaleString()} 字符）`;
          if (open) details.open = true;
        }
      },
    };

    if (result) {
      applyToolResult(handle, result);
      handle.done = true;
    } else if (!opts.live) {
      handle.setStatus('ok', '完成');
    } else {
      handle.setStatus('running', '执行中…');
    }
    return handle;
  }

  function applyToolResult(handle, result) {
    const output = result.output || '';
    const denied = !!result.denied;
    if (denied) {
      const blocked = output.includes('已强制拦截');
      handle.setStatus('denied', blocked ? '已拦截' : '已拒绝');
      handle.setOutput(output, true);
      handle.done = true;
      return;
    }
    if (result.ok) {
      const suffix = result.durationMs ? ` · ${fmtDuration(result.durationMs)}` : '';
      handle.setStatus('ok', '完成' + suffix);
      const open = result.isLive && output.length <= 1200;
      handle.setOutput(output, open);
    } else {
      handle.setStatus('error', '失败');
      handle.setOutput(output, true);
    }
    handle.done = true;
  }

  function toolResultFromMessage(msg) {
    const content = msg.content || '';
    const denied = content.startsWith('权限拒绝：') || content.startsWith('用户拒绝了此操作');
    const failed = denied
      || content.startsWith('工具执行出错:')
      || content.startsWith('错误:')
      || content.includes('工具参数解析失败')
      || content.startsWith('未知工具');
    return { ok: !failed, denied, output: content, durationMs: 0 };
  }

  function regenerateLastReply(userIndex) {
    if (state.running) {
      toast('任务执行中，请先等待完成或点击“停止”');
      return;
    }
    const msg = state.messages[userIndex];
    if (!msg || msg.role !== 'user') return;
    if (!String(msg.content || '').trim() && !(msg.attachments && msg.attachments.length)) return;
    openActionConfirm({
      title: '重新生成回复',
      message: '将丢弃当前回复及本轮之后的对话，并重新发送上一条提问；若本轮调用过工具，模型可能再次执行相关操作。',
      confirmText: '重新生成',
      onConfirm: () => {
        sendMessage(msg.content || '', { editIndex: userIndex });
      },
    });
  }

  function appendAssistantFromMessage(m, toolResults, opts) {
    opts = opts || {};
    const row = document.createElement('div');
    row.className = 'msg assistant';
    const avatar = document.createElement('div');
    avatar.className = 'avatar';
    avatar.textContent = 'AI';
    const main = document.createElement('div');
    main.className = 'assistant-main';

    if (m.reasoning) {
      const rb = buildReasoningBlock(m.reasoning);
      if (rb) main.appendChild(rb);
    }
    if (m.content) {
      const md = document.createElement('div');
      md.className = 'md';
      md.innerHTML = renderMarkdown(m.content);
      main.appendChild(md);
    }
    if (m.tool_calls && m.tool_calls.length) {
      const tools = document.createElement('div');
      tools.className = 'tool-list';
      for (const tc of m.tool_calls) {
        const resMsg = toolResults[tc.id];
        const handle = buildToolCard(tc, resMsg ? toolResultFromMessage(resMsg) : null, { live: false });
        if (!resMsg) handle.setStatus('pending', '无结果');
        tools.appendChild(handle.card);
      }
      main.appendChild(tools);
    }
    const actions = document.createElement('div');
    actions.className = 'msg-actions assistant-actions';
    if (m.content) {
      const copyBtn = document.createElement('button');
      copyBtn.type = 'button';
      copyBtn.className = 'msg-action-btn';
      copyBtn.textContent = '复制';
      copyBtn.title = '复制这条回复';
      copyBtn.addEventListener('click', async (e) => {
        e.stopPropagation();
        const ok = await copyTextToClipboard(m.content);
        if (ok) toast('已复制回复');
      });
      actions.appendChild(copyBtn);
    }
    if (opts.onRegenerate) {
      const regenBtn = document.createElement('button');
      regenBtn.type = 'button';
      regenBtn.className = 'msg-action-btn';
      regenBtn.textContent = '重新生成';
      regenBtn.title = '重新发送上一条提问并生成新回复';
      regenBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        opts.onRegenerate();
      });
      actions.appendChild(regenBtn);
    }
    if (actions.children.length) main.appendChild(actions);
    if (m.content || opts.onRegenerate) {
      row.addEventListener('contextmenu', (e) => {
        e.preventDefault();
        e.stopPropagation();
        const items = [];
        if (m.content) {
          items.push({ label: '复制回复', onClick: async () => {
            const ok = await copyTextToClipboard(m.content);
            if (ok) toast('已复制回复');
          } });
        }
        if (opts.onRegenerate) items.push({ label: '重新生成回复', onClick: opts.onRegenerate });
        showContextMenu(e.clientX, e.clientY, items);
      });
    }
    row.append(avatar, main);
    $('messages').appendChild(row);
    scrollToBottom();
    return row;
  }

  function renderMessages() {
    const container = $('messages');
    container.innerHTML = '';
    if (!state.messages.length) {
      state.hasNewContent = false;
      container.appendChild(buildEmptyState());
      updateScrollBottomBtn();
      return;
    }
    const toolResults = {};
    for (const m of state.messages) {
      if (m.role === 'tool') toolResults[m.tool_call_id] = m;
    }
    let lastUserIndex = -1;
    for (let i = state.messages.length - 1; i >= 0; i--) {
      if (state.messages[i].role === 'user') {
        lastUserIndex = i;
        break;
      }
    }
    let regenerateIndex = -1;
    if (lastUserIndex >= 0) {
      for (let i = lastUserIndex + 1; i < state.messages.length; i++) {
        if (state.messages[i].role === 'assistant') regenerateIndex = i;
      }
    }
    for (let mi = 0; mi < state.messages.length; mi++) {
      const m = state.messages[mi];
      if (m.role === 'user') appendUserBubble(m.content, { index: mi, attachments: attachmentDisplayList(m.attachments || []) });
      else if (m.role === 'assistant') {
        appendAssistantFromMessage(m, toolResults, mi === regenerateIndex && lastUserIndex >= 0
          ? { onRegenerate: () => regenerateLastReply(lastUserIndex) }
          : null);
      }
    }
    scrollToBottom(true);
  }

  // ---------------------------------------------------------------------------
  // 流式输出
  // ---------------------------------------------------------------------------

  function ensureLive() {
    if (state.live) return state.live;
    removeEmptyState();
    const row = document.createElement('div');
    row.className = 'msg assistant streaming';
    const avatar = document.createElement('div');
    avatar.className = 'avatar';
    avatar.textContent = 'AI';
    const main = document.createElement('div');
    main.className = 'assistant-main';

    const reasoning = buildReasoningBlock('', { force: true, hidden: true });
    const rText = reasoning.querySelector('.reasoning-text');

    const content = document.createElement('div');
    content.className = 'md';
    const tools = document.createElement('div');
    tools.className = 'tool-list';
    tools.hidden = true;
    const status = document.createElement('div');
    status.className = 'live-status';
    const spinner = document.createElement('span');
    spinner.className = 'spinner';
    const statusText = document.createElement('span');
    statusText.className = 'live-status-text';
    statusText.textContent = '正在分析…';
    status.append(spinner, statusText);

    main.append(reasoning, content, tools, status);
    row.append(avatar, main);
    const container = $('messages');
    const queuedBox = document.getElementById('queuedMessages');
    if (queuedBox && queuedBox.parentNode === container) container.insertBefore(row, queuedBox);
    else container.appendChild(row);

    const live = {
      row, reasoning, rText, content, tools, status, statusText,
      rawContent: '', rawReasoning: '', toolsMap: new Map(), finalized: false,
    };
    state.live = live;
    scrollToBottom(true);
    return live;
  }

  function scheduleLiveRender(live) {
    if (state.renderTimer) return;
    state.renderTimer = setTimeout(() => {
      state.renderTimer = null;
      const lv = state.live;
      if (!lv) return;
      lv.reasoning.hidden = reasoningMode() === 'hidden';
      if (lv.rawReasoning) {
        if (reasoningMode() !== 'hidden') lv.reasoning.hidden = false;
        lv.rText.textContent = lv.rawReasoning;
      }
      lv.content.innerHTML = renderMarkdown(lv.rawContent);
      scrollToBottom();
    }, 50);
  }

  function liveAssistantDone(msg) {
    const live = ensureLive();
    live.finalized = true;
    live.status.hidden = true;
    if (msg.reasoning) {
      live.rText.textContent = msg.reasoning;
      live.reasoning.hidden = reasoningMode() === 'hidden';
    } else {
      live.reasoning.hidden = true;
    }
    live.rawContent = msg.content || '';
    if (msg.content) {
      live.content.innerHTML = renderMarkdown(msg.content);
    } else {
      live.content.innerHTML = '';
    }
    const calls = msg.tool_calls || [];
    if (calls.length) {
      live.tools.hidden = false;
      for (const tc of calls) {
        const h = buildToolCard(tc, null, { live: true });
        live.toolsMap.set(tc.id, h);
        live.tools.appendChild(h.card);
      }
      live.status.hidden = false;
      live.statusText.textContent = '正在执行工具…';
    } else if (!msg.content) {
      live.content.innerHTML = '<p class="muted">（模型返回了空内容）</p>';
    }
    scrollToBottom();
  }

  function applyToolItemToHandle(handle, item) {
    if (!handle || !item) return;
    if (item.hasResult) {
      applyToolResult(handle, {
        ok: !!item.ok,
        denied: !!item.denied,
        output: item.output || '',
        durationMs: item.durationMs || 0,
        isLive: true,
      });
    } else if (item.statusKind) {
      handle.setStatus(item.statusKind, item.statusText || '');
    }
  }

  function restoreLiveView(run) {
    if (!run || !run.live) return;
    const st = run.live;
    const hasAny = st.rawContent || st.rawReasoning || st.toolCards.length || st.statusVisible || st.finalized;
    if (!hasAny) return;
    const live = ensureLive();
    live.rawContent = st.rawContent || '';
    live.rawReasoning = st.rawReasoning || '';
    if (live.rawReasoning && reasoningMode() !== 'hidden') {
      live.reasoning.hidden = false;
      live.rText.textContent = live.rawReasoning;
    } else {
      live.reasoning.hidden = true;
    }
    if (live.rawContent) live.content.innerHTML = renderMarkdown(live.rawContent);
    if (st.finalized) {
      live.finalized = true;
      live.tools.hidden = !st.toolCards.length;
      for (const item of st.toolCards) {
        const h = buildToolCard(item.tc, null, { live: true });
        applyToolItemToHandle(h, item);
        h.done = !!item.hasResult;
        live.toolsMap.set(item.tc.id, h);
        live.tools.appendChild(h.card);
      }
      live.status.hidden = !st.toolCards.length;
      if (st.toolCards.length) {
        live.status.hidden = false;
        live.statusText.textContent = st.statusText || '正在执行工具…';
      } else if (!st.rawContent) {
        live.content.innerHTML = '<p class="muted">（模型返回了空内容）</p>';
      }
    } else {
      live.finalized = false;
      live.status.hidden = !st.statusVisible;
      live.statusText.textContent = st.statusText || '正在分析…';
    }
    scrollToBottom();
  }

  function handleRunEvent(run, ev) {
    const st = run.live;
    const viewing = isViewingRun(run);
    switch (ev.type) {
      case 'session': {
        const oldId = run.sessionId;
        if (ev.sessionId) run.sessionId = ev.sessionId;
        if (ev.title) run.title = ev.title;
        if (run.sessionId) {
          if (oldId && oldId !== run.sessionId && state.runs.get(oldId) === run) state.runs.delete(oldId);
          if (oldId !== run.sessionId || state.runs.get(run.sessionId) !== run) state.runs.set(run.sessionId, run);
          if (state.draftRun === run) state.draftRun = null;
          if (viewing && state.currentRun === run) {
            if (!state.sessionId || state.sessionId === run.sessionId) {
              const wasNewDraft = !state.sessionId;
              state.sessionId = run.sessionId;
              if (wasNewDraft && state.drafts.has('__new__')) {
                state.drafts.set('s:' + run.sessionId, state.drafts.get('__new__'));
                state.drafts.delete('__new__');
              }
              if (ev.title) state.sessionTitle = ev.title;
              $('chatTitle').textContent = state.sessionTitle || '新对话';
            }
          }
        }
        refreshSessions();
        renderSessions();
        break;
      }
      case 'status': {
        // 新一轮开始：把已完成的一轮加入本地消息快照，重置 live 状态，
        // 并隐藏页面上已完成气泡的状态行，新建当前轮的气泡。
        if (st.finalized) {
          if (st.assistantMsg) run.messages.push(st.assistantMsg);
          if (st.toolMsgs && st.toolMsgs.length) {
            for (const tm of st.toolMsgs) run.messages.push(tm);
          }
          if (viewing && state.live) {
            state.live.status.hidden = true;
            state.live = null;
          }
          st.rawContent = '';
          st.rawReasoning = '';
          st.toolCards = [];
          st.toolsMap = new Map();
          st.assistantMsg = null;
          st.toolMsgs = [];
          st.finalized = false;
        }
        st.statusText = ev.text || '处理中…';
        st.statusVisible = true;
        if (viewing) {
          const live = ensureLive();
          live.status.hidden = false;
          live.statusText.textContent = st.statusText;
        }
        break;
      }
      case 'delta': {
        st.rawContent += ev.text || '';
        if (viewing) {
          const live = ensureLive();
          live.rawContent = st.rawContent;
          live.rawReasoning = st.rawReasoning;
          scheduleLiveRender(live);
        }
        break;
      }
      case 'reasoning': {
        st.rawReasoning += ev.text || '';
        if (viewing) {
          const live = ensureLive();
          live.rawContent = st.rawContent;
          live.rawReasoning = st.rawReasoning;
          if (reasoningMode() !== 'hidden') live.reasoning.hidden = false;
          scheduleLiveRender(live);
        }
        break;
      }
      case 'assistant_done': {
        const msg = ev.message || {};
        st.rawContent = msg.content || '';
        st.rawReasoning = msg.reasoning || '';
        st.finalized = true;
        const calls = msg.tool_calls || [];
        st.toolCards = [];
        st.toolsMap = new Map();
        for (const tc of calls) {
          const item = {
            tc,
            statusKind: 'running',
            statusText: '执行中…',
            hasResult: false,
            ok: false,
            denied: false,
            output: '',
            durationMs: 0,
          };
          st.toolCards.push(item);
          st.toolsMap.set(tc.id, item);
        }
        st.assistantMsg = msg;
        st.toolMsgs = [];
        st.statusText = calls.length ? '正在执行工具…' : '';
        st.statusVisible = calls.length > 0;
        if (viewing) {
          liveAssistantDone(msg);
          if (calls.length && state.live) {
            for (const item of st.toolCards) {
              const h = state.live.toolsMap.get(item.tc.id);
              if (h) applyToolItemToHandle(h, item);
            }
          }
        }
        break;
      }
      case 'tool_start': {
        const item = st.toolsMap.get(ev.toolCallId);
        if (item) {
          item.statusKind = 'running';
          item.statusText = '执行中…';
        }
        st.statusText = '正在执行工具…';
        st.statusVisible = true;
        if (viewing && state.live) {
          const h = state.live.toolsMap.get(ev.toolCallId);
          if (h && !h.done) h.setStatus('running', '执行中…');
          state.live.status.hidden = false;
          state.live.statusText.textContent = st.statusText;
        }
        break;
      }
      case 'confirm_request': {
        run.pendingConfirm = ev;
        st.statusText = '等待确认操作…';
        st.statusVisible = true;
        const item = st.toolsMap.get(ev.toolCallId);
        if (item) {
          item.statusKind = 'pending';
          item.statusText = '等待确认';
        }
        if (viewing) {
          openConfirm(ev);
        } else {
          toast(`会话「${run.title || '后台会话'}」需要确认操作，请切换到该会话处理`);
        }
        renderSessions();
        break;
      }
      case 'confirm_resolved': {
        if (run.pendingConfirm && run.pendingConfirm.confirmId === ev.confirmId) {
          run.pendingConfirm = null;
        }
        if (viewing && state.pendingConfirm && state.pendingConfirm.confirmId === ev.confirmId) {
          closeConfirm();
        }
        const item = st.toolsMap.get(ev.toolCallId);
        if (item) {
          if (ev.approved) {
            item.statusKind = 'running';
            item.statusText = '执行中…';
          } else {
            item.statusKind = 'denied';
            item.statusText = '已拒绝';
          }
        }
        if (viewing && state.live) {
          const h = state.live.toolsMap.get(ev.toolCallId);
          if (h && !h.done) {
            if (ev.approved) h.setStatus('running', '执行中…');
            else h.setStatus('denied', '已拒绝');
          }
        }
        renderSessions();
        break;
      }
      case 'tool_result': {
        const item = st.toolsMap.get(ev.toolCallId);
        if (item) {
          item.hasResult = true;
          item.ok = !!ev.ok;
          item.denied = !!ev.denied;
          item.output = ev.output || '';
          item.durationMs = ev.durationMs || 0;
          item.statusKind = '';
          item.statusText = '';
        }
        st.toolMsgs.push({
          role: 'tool',
          tool_call_id: ev.toolCallId,
          name: ev.tool || '',
          content: ev.output || '',
          ts: Date.now(),
        });
        st.statusText = '等待模型继续分析…';
        st.statusVisible = true;
        if (viewing && state.live) {
          const live = state.live;
          const h = live.toolsMap.get(ev.toolCallId);
          if (h) {
            applyToolResult(h, {
              ok: !!ev.ok,
              denied: !!ev.denied,
              output: ev.output || '',
              durationMs: ev.durationMs || 0,
              isLive: true,
            });
            h.done = true;
          }
          live.status.hidden = false;
          live.statusText.textContent = st.statusText;
        }
        if (ev.tool === 'write_report' && ev.ok) toast('诊断报告已保存到 U 盘');
        if (viewing) scrollToBottom();
        break;
      }
      case 'error':
        run.error = ev.error || '未知错误';
        break;
      default:
        break;
    }
  }

  function emitSSEBlock(raw, onEvent) {
    let evName = 'message';
    const dataLines = [];
    for (const line of raw.split('\n')) {
      if (line.startsWith('event:')) evName = line.slice(6).trim();
      else if (line.startsWith('data:')) dataLines.push(line.slice(5).replace(/^\s+/, ''));
    }
    if (!dataLines.length) return;
    let payload;
    try { payload = JSON.parse(dataLines.join('\n')); } catch (_) { return; }
    if (!payload.type) payload.type = evName;
    onEvent(payload);
  }

  async function readSSE(body, onEvent) {
    const reader = body.getReader();
    const decoder = new TextDecoder('utf-8');
    let buf = '';
    try {
      while (true) {
        const { value, done } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        let sep;
        while ((sep = buf.indexOf('\n\n')) !== -1) {
          const raw = buf.slice(0, sep);
          buf = buf.slice(sep + 2);
          emitSSEBlock(raw, onEvent);
        }
      }
    } finally {
      try { reader.releaseLock(); } catch (_) {}
    }
  }

  // WebKit 2.28（WebKit2GTK 2.28 / 4.0）等旧内核没有 Fetch 流或 AbortController 时的回退
  function readSSEByXHR(payload, onEvent, run) {
    return new Promise((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      const handle = { abort: () => { try { xhr.abort(); } catch (_) {} } };
      if (run) run.abort = handle;
      else state.abort = handle;
      let offset = 0;
      let buf = '';
      const consume = () => {
        const text = xhr.responseText || '';
        if (text.length <= offset) return;
        buf += text.slice(offset);
        offset = text.length;
        let sep;
        while ((sep = buf.indexOf('\n\n')) !== -1) {
          const raw = buf.slice(0, sep);
          buf = buf.slice(sep + 2);
          emitSSEBlock(raw, onEvent);
        }
      };
      xhr.open('POST', '/api/chat', true);
      xhr.setRequestHeader('Content-Type', 'application/json');
      xhr.onprogress = consume;
      xhr.onload = () => {
        try {
          consume();
          if (xhr.status >= 200 && xhr.status < 300) { resolve(); return; }
          let msg = `请求失败（HTTP ${xhr.status}）`;
          try {
            const data = JSON.parse(xhr.responseText);
            if (data && data.error) msg = data.error;
          } catch (_) {}
          reject(new Error(msg));
        } catch (e) { reject(e); }
      };
      xhr.onerror = () => reject(new Error('网络请求失败'));
      xhr.onabort = () => {
        const e = new Error('已停止');
        e.name = 'AbortError';
        reject(e);
      };
      xhr.send(JSON.stringify(payload));
    });
  }

  // ---------------------------------------------------------------------------
  // 会话管理
  // ---------------------------------------------------------------------------

  function sessionRun(id) {
    return id ? (state.runs.get(id) || null) : null;
  }

  function isSessionRunning(id) {
    const run = sessionRun(id);
    return !!(run && run.running);
  }

  function isViewingRun(run) {
    return !!run && state.currentRun === run;
  }

  function resetLiveView() {
    if (state.renderTimer) {
      clearTimeout(state.renderTimer);
      state.renderTimer = null;
    }
    state.live = null;
  }

  function renderSessions() {
    const list = $('sessionList');
    list.innerHTML = '';
    const allSessions = state.sessions.slice();
    // 对话刚创建/刚开始发送时，服务端列表刷新可能尚未返回，先显示当前会话占位项
    if (state.sessionId && !allSessions.some((s) => s.id === state.sessionId)) {
      allSessions.unshift({
        id: state.sessionId,
        title: state.sessionTitle || '当前对话',
        updatedAt: Date.now(),
        messageCount: state.messages.length,
      });
    }
    if (!allSessions.length) {
      const empty = document.createElement('div');
      empty.className = 'session-empty';
      empty.textContent = '还没有历史会话。发出第一条排查指令后，对话会自动保存到 U 盘。';
      list.appendChild(empty);
      return;
    }
    const keyword = String(state.sessionQuery || '').trim().toLowerCase();
    const sessions = keyword
      ? allSessions.filter((s) => String(s.title || '历史对话').toLowerCase().indexOf(keyword) >= 0)
      : allSessions;
    if (!sessions.length) {
      const empty = document.createElement('div');
      empty.className = 'session-empty';
      empty.textContent = `没有找到包含“${state.sessionQuery.trim()}”的历史会话。`;
      list.appendChild(empty);
      return;
    }
    for (const s of sessions) {
      const run = sessionRun(s.id);
      const running = !!(run && run.running);
      const waitingConfirm = !!(run && run.pendingConfirm);
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'session-item'
        + (s.id === state.sessionId ? ' active' : '')
        + (running ? ' running' : '')
        + (waitingConfirm ? ' waiting-confirm' : '');
      btn.dataset.id = s.id;
      btn.title = (s.title || '') + (running ? '\n任务执行中' : '') + '\n右键可重命名或删除';
      btn.innerHTML = `
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a8.5 8.5 0 0 1-8.5 8.5c-1.5 0-2.9-.4-4.1-1L3 21l1.5-5.2A8.5 8.5 0 1 1 21 12Z"/></svg>
        <span class="session-item-text">
          <span class="session-item-title"></span>
          <span class="session-item-time"></span>
        </span>`;
      btn.querySelector('.session-item-title').textContent = s.title || '历史对话';
      const metaText = `${formatSessionTime(s.updatedAt || s.createdAt)} · ${s.messageCount || 0} 条`;
      btn.querySelector('.session-item-time').textContent = waitingConfirm
        ? metaText + ' · 待确认'
        : (running ? metaText + ' · 运行中' : metaText);
      btn.addEventListener('click', () => openSession(s.id));
      btn.addEventListener('contextmenu', (e) => {
        e.preventDefault();
        e.stopPropagation();
        showContextMenu(e.clientX, e.clientY, [
          { label: '重命名', onClick: () => startRenameSession(s.id) },
          { label: '删除会话', danger: true, onClick: () => confirmDeleteSession(s) },
        ]);
      });
      list.appendChild(btn);
    }
  }

  function startRenameSession(id) {
    if (isSessionRunning(id)) {
      toast('该会话正在执行任务，请先等待完成或切换到该会话停止');
      return;
    }
    const s = state.sessions.find((item) => item.id === id);
    if (!s) return;
    const btn = Array.prototype.slice.call(document.querySelectorAll('.session-item')).find((el) => el.dataset.id === id);
    if (!btn) return;
    const titleEl = btn.querySelector('.session-item-title');
    if (!titleEl) return;
    const input = document.createElement('input');
    input.type = 'text';
    input.className = 'session-rename-input';
    input.value = s.title || '';
    input.maxLength = 80;
    titleEl.replaceWith(input);
    let done = false;
    const finish = async (save) => {
      if (done) return;
      done = true;
      const val = input.value.trim();
      if (!save || !val || val === (s.title || '')) {
        renderSessions();
        return;
      }
      try {
        await api('/api/sessions/' + encodeURIComponent(id), {
          method: 'PATCH',
          body: JSON.stringify({ title: val }),
        });
        if (state.sessionId === id) {
          state.sessionTitle = val;
          $('chatTitle').textContent = val;
        }
        await refreshSessions();
        toast('会话已重命名');
      } catch (e) {
        toast('重命名失败：' + e.message, 'error');
        renderSessions();
      }
    };
    input.addEventListener('click', (e) => e.stopPropagation());
    input.addEventListener('keydown', (e) => {
      e.stopPropagation();
      if (e.key === 'Enter') {
        e.preventDefault();
        finish(true);
      } else if (e.key === 'Escape') {
        e.preventDefault();
        finish(false);
      }
    });
    input.addEventListener('blur', () => finish(true));
    input.focus();
    input.select();
  }

  function confirmDeleteSession(s) {
    if (isSessionRunning(s.id)) {
      toast('该会话正在执行任务，请先等待完成或切换到该会话停止');
      return;
    }
    openActionConfirm({
      title: '删除会话',
      message: `确定删除会话「${s.title || '历史对话'}」吗？该会话文件会从 U 盘 data/sessions/ 中删除，删除后无法恢复。`,
      confirmText: '删除',
      danger: true,
      onConfirm: async () => {
        try {
          await api('/api/sessions/' + encodeURIComponent(s.id), { method: 'DELETE' });
          state.drafts.delete('s:' + s.id);
          if (state.sessionId === s.id) {
            state.viewToken++;
            state.sessionId = null;
            state.sessionTitle = '';
            state.messages = [];
            state.currentRun = null;
            state.running = false;
            resetLiveView();
            restoreDraft(draftKey());
            setRunningUI(false);
            $('chatTitle').textContent = '新对话';
            renderMessages();
          }
          await refreshSessions();
          toast('会话已删除');
        } catch (e) {
          toast('删除失败：' + e.message, 'error');
        }
      },
    });
  }

  function openDataDirInFileManager(target) {
    api('/api/open-path', { method: 'POST', body: JSON.stringify({ target: target || 'data' }) })
      .then(() => toast('已在文件管理器中打开'))
      .catch((e) => toast('打开文件管理器失败：' + e.message, 'error'));
  }

  async function refreshSessions() {
    try {
      const data = await api('/api/sessions');
      state.sessions = data.sessions || [];
      renderSessions();
    } catch (_) {}
  }

  function applySessionView(s, run) {
    saveCurrentDraft();
    closeConfirm();
    resetLiveView();
    state.sessionId = s.id;
    state.sessionTitle = s.title || '';
    state.messages = s.messages || [];
    state.currentRun = run || null;
    state.running = !!(run && run.running);
    restoreDraft(draftKey());
    $('chatTitle').textContent = state.sessionTitle || '历史对话';
    renderMessages();
    if (run && run.running) {
      restoreLiveView(run);
      if (run.pendingConfirm) openConfirm(run.pendingConfirm);
    }
    renderQueueBubbles(run && run.running ? run : null);
    setRunningUI(state.running);
    renderSessions();
    closeSidebarMobile();
  }

  async function openSession(id) {
    const token = ++state.viewToken;
    const activeRun = sessionRun(id);
    // 正在运行的会话使用内存中的完整消息快照 + 实时状态恢复，避免读到半写入文件或重复显示
    if (activeRun && activeRun.running && activeRun.messages) {
      const known = state.sessions.find((item) => item.id === id);
      applySessionView({
        id: id,
        title: activeRun.title || (known && known.title) || '当前对话',
        messages: activeRun.messages.slice(),
      }, activeRun);
      return;
    }
    try {
      const data = await api('/api/sessions/' + encodeURIComponent(id));
      if (token !== state.viewToken) return;
      const s = data.session;
      applySessionView(s, sessionRun(s.id));
    } catch (e) {
      if (token !== state.viewToken) return;
      toast('加载会话失败：' + e.message, 'error');
    }
  }

  async function reloadCurrentSession() {
    if (!state.sessionId) return;
    try {
      const data = await api('/api/sessions/' + encodeURIComponent(state.sessionId));
      const s = data.session;
      const run = sessionRun(s.id);
      if (s.id !== state.sessionId) return;
      state.sessionTitle = s.title || state.sessionTitle;
      state.messages = s.messages || [];
      state.currentRun = run || null;
      state.running = !!(run && run.running);
      $('chatTitle').textContent = state.sessionTitle || '历史对话';
      renderMessages();
      if (run && run.running) restoreLiveView(run);
      renderQueueBubbles(run && run.running ? run : null);
      setRunningUI(state.running);
    } catch (_) {}
  }

  function newChat() {
    saveCurrentDraft();
    state.viewToken++;
    closeConfirm();
    resetLiveView();
    state.sessionId = null;
    state.sessionTitle = '';
    state.messages = [];
    state.currentRun = null;
    state.draftRun = null;
    state.running = false;
    restoreDraft(draftKey());
    setRunningUI(false);
    $('chatTitle').textContent = '新对话';
    renderMessages();
    renderQueueBubbles(null);
    renderSessions();
    closeSidebarMobile();
    $('input').focus();
  }

  // ---------------------------------------------------------------------------
  // 发送与停止
  // ---------------------------------------------------------------------------

  function newLiveState(statusText) {
    return {
      rawContent: '',
      rawReasoning: '',
      statusText: statusText || '正在请求模型…',
      statusVisible: true,
      finalized: false,
      toolCards: [],
      toolsMap: new Map(),
      assistantMsg: null,
      toolMsgs: [],
    };
  }

  function abortError() {
    const err = new Error('已停止');
    err.name = 'AbortError';
    return err;
  }

  function waitWithAbort(ms, ctrl) {
    return new Promise((resolve, reject) => {
      let done = false;
      let timer = null;
      const onAbort = () => {
        if (done) return;
        done = true;
        cleanup();
        reject(abortError());
      };
      const cleanup = () => {
        if (timer) clearTimeout(timer);
        if (ctrl && ctrl.signal) ctrl.signal.removeEventListener('abort', onAbort);
      };
      timer = setTimeout(() => {
        if (done) return;
        done = true;
        cleanup();
        resolve();
      }, ms);
      if (ctrl && ctrl.signal) {
        if (ctrl.signal.aborted) onAbort();
        else ctrl.signal.addEventListener('abort', onAbort, { once: true });
      }
    });
  }

  async function streamChatRequest(payload, run) {
    const canFetchStream = typeof fetch === 'function'
      && typeof ReadableStream === 'function'
      && typeof TextDecoder === 'function';
    const onEvent = (ev) => handleRunEvent(run, ev);
    if (!canFetchStream) {
      await readSSEByXHR(payload, onEvent, run);
      return;
    }
    const ctrl = (typeof AbortController !== 'undefined') ? new AbortController() : null;
    if (ctrl) run.abort = ctrl;
    const fetchOpts = {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    };
    if (ctrl) fetchOpts.signal = ctrl.signal;
    let res = null;
    for (let attempt = 0; attempt < 12; attempt++) {
      if (ctrl && ctrl.signal.aborted) throw abortError();
      res = await fetch('/api/chat', fetchOpts);
      if (res.status !== 409) break;
      try { await res.text(); } catch (_) {}
      if (attempt === 11) break;
      // 同一会话旧任务刚被中断或结束时，服务端可能尚未完成收尾，稍等后重试
      await waitWithAbort(150, ctrl);
    }
    if (!res.ok) {
      let msg = `请求失败（HTTP ${res.status}）`;
      try {
        const data = await res.json();
        if (data && data.error) msg = data.error;
      } catch (_) {}
      throw new Error(msg);
    }
    if (res.body && typeof res.body.getReader === 'function') {
      await readSSE(res.body, onEvent);
    } else {
      const all = await res.text();
      let rest = all;
      let sep;
      while ((sep = rest.indexOf('\n\n')) !== -1) {
        const raw = rest.slice(0, sep);
        rest = rest.slice(sep + 2);
        emitSSEBlock(raw, onEvent);
      }
    }
  }

  function renderQueueBubbles(run) {
    const container = $('messages');
    if (!container) return;
    let box = document.getElementById('queuedMessages');
    const items = (run && run.queue) ? run.queue : [];
    if (!items.length) {
      if (box) box.remove();
      return;
    }
    if (!box) {
      box = document.createElement('div');
      box.id = 'queuedMessages';
      box.className = 'queued-messages';
    }
    container.appendChild(box);
    box.innerHTML = '';
    items.forEach((item, idx) => {
      const row = document.createElement('div');
      row.className = 'msg user queued' + (item.mode === 'steer' ? ' steering' : '');
      row.dataset.queueId = item.id;
      const wrap = document.createElement('div');
      wrap.className = 'user-msg-wrap';
      const attachmentNodes = buildAttachmentNodes(item.displayAttachments || []);
      if (attachmentNodes) wrap.appendChild(attachmentNodes);
      const bubble = document.createElement('div');
      bubble.className = 'bubble';
      bubble.textContent = item.text || '';
      if (!item.text) bubble.hidden = true;
      const meta = document.createElement('div');
      meta.className = 'queued-meta';
      const badge = document.createElement('span');
      badge.className = 'queued-badge';
      badge.textContent = item.mode === 'steer'
        ? '立即引导…'
        : ('排队中' + (items.length > 1 ? ` · 第 ${idx + 1} 条` : ''));
      meta.appendChild(badge);
      if (item.mode !== 'steer') {
        const cancelBtn = document.createElement('button');
        cancelBtn.type = 'button';
        cancelBtn.className = 'queued-cancel';
        cancelBtn.textContent = '取消';
        cancelBtn.title = '取消这条排队消息';
        cancelBtn.addEventListener('click', (e) => {
          e.preventDefault();
          e.stopPropagation();
          removeQueuedItem(run, item.id);
        });
        meta.appendChild(cancelBtn);
      }
      wrap.append(bubble, meta);
      row.appendChild(wrap);
      box.appendChild(row);
    });
    scrollToBottom(true);
  }

  function removeQueuedItem(run, id) {
    if (!run || !run.queue) return;
    const before = run.queue.length;
    run.queue = run.queue.filter((item) => item.id !== id);
    if (run.queue.length !== before) {
      if (isViewingRun(run)) renderQueueBubbles(run);
      toast('已取消排队消息');
    }
  }

  function interruptRun(run) {
    if (!run) return;
    const sid = run.sessionId || '';
    if (sid) {
      api('/api/stop', {
        method: 'POST',
        body: JSON.stringify({ sessionId: sid }),
      }).catch(() => {});
    }
    if (run.abort) {
      try { run.abort.abort(); } catch (_) {}
    }
  }

  function queueFollowup(immediate) {
    const input = $('input');
    const text = String(input.value || '').trim();
    if (!text && !state.attachments.length) return;
    const run = state.currentRun;
    if (!run || !run.running) {
      sendMessage(text);
      return;
    }
    if (!state.cfg || !state.meta || state.meta.needsSetup) {
      openSettings(true);
      toast('请先填写 API 地址和 API Key');
      return;
    }
    const pendingAtts = state.attachments.slice();
    const localAtts = attachmentDisplayList(pendingAtts);
    const item = {
      id: 'q_' + Date.now() + '_' + Math.random().toString(36).slice(2, 8),
      text,
      rawAttachments: pendingAtts,
      displayAttachments: localAtts,
      mode: immediate ? 'steer' : 'queue',
      ts: Date.now(),
    };
    if (!Array.isArray(run.queue)) run.queue = [];
    if (immediate) run.queue.unshift(item);
    else run.queue.push(item);
    resetAttachments();
    input.value = '';
    state.drafts.delete(draftKey());
    autoResize();
    renderQueueBubbles(run);
    scrollToBottom(true);
    if (immediate) {
      run.abortReason = 'steer';
      interruptRun(run);
      toast('正在中断当前回答并立即发送引导…');
    } else {
      toast('已加入排队，当前回答结束后自动按顺序发送');
    }
  }

  function handleComposerSend(immediate) {
    if (state.running && state.currentRun && state.currentRun.running) {
      queueFollowup(!!immediate);
    } else {
      sendMessage($('input').value);
    }
  }

  function drainPendingQueue(oldRun, pending) {
    if (!pending || !pending.length) return;
    const item = pending.shift();
    const sessionId = oldRun && oldRun.sessionId ? oldRun.sessionId : '';
    if (!sessionId) {
      if (!state.running && !state.currentRun && state.sessionId === null) {
        sendMessage(item.text, { fromQueue: true, attachments: item.rawAttachments || [], queue: pending });
      } else {
        toast('会话尚未保存，排队消息无法继续发送', 'error');
      }
      return;
    }
    if (state.sessionId === sessionId && !state.running && !state.currentRun) {
      sendMessage(item.text, { fromQueue: true, attachments: item.rawAttachments || [], queue: pending });
      return;
    }
    const active = sessionRun(sessionId);
    if (active && active.running) {
      active.queue = [item].concat(pending);
      if (isViewingRun(active)) renderQueueBubbles(active);
      return;
    }
    sendBackgroundQueuedMessage(sessionId, oldRun.title || '', item, pending);
  }

  async function sendBackgroundQueuedMessage(sessionId, title, item, pending) {
    let messages = [];
    let actualTitle = title || '';
    try {
      const data = await api('/api/sessions/' + encodeURIComponent(sessionId));
      if (data && data.session) {
        messages = data.session.messages || [];
        actualTitle = data.session.title || actualTitle;
      }
    } catch (_) {}
    // 等待会话快照期间用户可能已切换到该会话，此时改用前景路径
    if (state.sessionId === sessionId && !state.running && !state.currentRun) {
      state.messages = messages.slice();
      if (actualTitle) {
        state.sessionTitle = actualTitle;
        $('chatTitle').textContent = actualTitle;
      }
      renderMessages();
      sendMessage(item.text, { fromQueue: true, attachments: item.rawAttachments || [], queue: pending });
      return;
    }
    if (isSessionRunning(sessionId)) {
      const active = sessionRun(sessionId);
      active.queue = [item].concat(pending);
      if (isViewingRun(active)) renderQueueBubbles(active);
      return;
    }
    const run = {
      sessionId,
      title: actualTitle,
      abort: null,
      abortReason: '',
      running: true,
      error: null,
      pendingConfirm: null,
      queue: (pending || []).slice(),
      messages: messages.slice(),
      live: newLiveState('正在请求模型…'),
    };
    run.messages.push({
      role: 'user',
      content: item.text,
      attachments: item.displayAttachments || [],
      ts: Date.now(),
    });
    state.runs.set(sessionId, run);
    const payload = { sessionId, message: item.text };
    if (item.rawAttachments && item.rawAttachments.length) {
      payload.attachments = attachmentRequestList(item.rawAttachments);
    }
    try {
      await streamChatRequest(payload, run);
    } catch (e) {
      if (e && e.name === 'AbortError') {
        // 已停止或引导中断，无需作为错误提示
      } else {
        run.error = (e && e.message) ? e.message : String(e);
      }
    } finally {
      run.running = false;
      run.abort = null;
      const nextPending = (run.queue || []).slice();
      run.queue = [];
      if (state.runs.get(sessionId) === run) state.runs.delete(sessionId);
      const viewing = state.currentRun === run;
      if (viewing) {
        if (state.renderTimer) {
          clearTimeout(state.renderTimer);
          state.renderTimer = null;
        }
        state.currentRun = null;
        state.running = false;
        state.live = null;
        setRunningUI(false);
        if (state.pendingConfirm) closeConfirm();
        if (run.sessionId && state.sessionId !== run.sessionId) state.sessionId = run.sessionId;
        if (state.sessionId) await reloadCurrentSession();
        renderQueueBubbles(null);
        if (run.error) appendErrorBubble(run.error);
        const cur = state.sessions.find((s) => s.id === state.sessionId);
        if (cur && cur.title && cur.title !== state.sessionTitle) {
          state.sessionTitle = cur.title;
          $('chatTitle').textContent = cur.title;
        }
      } else if (run.error) {
        toast(`会话「${run.title || '后台对话'}」执行出错：${run.error}`, 'error');
      }
      await refreshSessions();
      renderSessions();
      if (nextPending.length) drainPendingQueue(run, nextPending);
    }
  }

  async function sendMessage(rawText, opts) {
    opts = opts || {};
    const text = String(rawText || '').trim();
    const fromQueue = !!opts.fromQueue;
    if (state.running && !fromQueue) return;
    const editIndex = (typeof opts.editIndex === 'number') ? opts.editIndex : null;
    if (!text && editIndex === null && !fromQueue && !state.attachments.length) return;
    if (!state.cfg || !state.meta || state.meta.needsSetup) {
      openSettings(true);
      toast('请先填写 API 地址和 API Key');
      return;
    }
    let pendingAtts = [];
    if (editIndex !== null) {
      if (!state.sessionId) {
        toast('新对话尚未保存，无法编辑消息', 'error');
        return;
      }
      const target = state.messages[editIndex];
      if (!target || target.role !== 'user') {
        toast('只能编辑用户消息', 'error');
        return;
      }
      pendingAtts = (target.attachments || []).slice();
      if (!text && !pendingAtts.length) return;
      state.messages = state.messages.slice(0, editIndex);
      renderMessages();
    } else if (fromQueue) {
      pendingAtts = (opts.attachments || []).slice();
      if (!text && !pendingAtts.length) return;
    } else {
      pendingAtts = state.attachments.slice();
      if (!text && !pendingAtts.length) return;
    }
    const localAtts = attachmentDisplayList(pendingAtts);
    removeEmptyState();
    const run = {
      sessionId: state.sessionId || null,
      title: state.sessionTitle || '',
      abort: null,
      abortReason: '',
      running: true,
      error: null,
      pendingConfirm: null,
      queue: fromQueue && Array.isArray(opts.queue) ? opts.queue.slice() : [],
      messages: [],
      live: newLiveState('正在请求模型…'),
    };
    state.currentRun = run;
    state.running = true;
    resetLiveView();
    if (run.sessionId) state.runs.set(run.sessionId, run);
    else state.draftRun = run;
    setRunningUI(true);

    const userIndex = editIndex !== null ? editIndex : state.messages.length;
    appendUserBubble(text, { index: userIndex, attachments: localAtts });
    state.messages.push({ role: 'user', content: text, attachments: localAtts, ts: Date.now() });
    run.messages = state.messages.slice();
    if (!fromQueue && editIndex === null) {
      resetAttachments();
      $('input').value = '';
      state.drafts.delete(draftKey());
      autoResize();
    }
    renderQueueBubbles(run);
    scrollToBottom(true);
    const live = ensureLive();
    live.status.hidden = false;
    live.statusText.textContent = run.live.statusText;
    renderSessions();

    const payload = { sessionId: state.sessionId, message: text };
    if (editIndex !== null) payload.editIndex = editIndex;
    if (pendingAtts.length) payload.attachments = attachmentRequestList(pendingAtts);
    let pendingNext = [];
    try {
      await streamChatRequest(payload, run);
    } catch (e) {
      if (e && e.name === 'AbortError') {
        if (run.abortReason !== 'steer') toast('已停止当前任务');
      } else {
        run.error = (e && e.message) ? e.message : String(e);
        toast('请求出错：' + run.error, 'error');
      }
    } finally {
      run.running = false;
      run.abort = null;
      pendingNext = (run.queue || []).slice();
      run.queue = [];
      if (run.sessionId && state.runs.get(run.sessionId) === run) state.runs.delete(run.sessionId);
      if (state.draftRun === run) state.draftRun = null;
      const viewing = state.currentRun === run;
      if (viewing) {
        if (state.renderTimer) {
          clearTimeout(state.renderTimer);
          state.renderTimer = null;
        }
        state.currentRun = null;
        state.running = false;
        state.live = null;
        setRunningUI(false);
        if (state.pendingConfirm) closeConfirm();
        const err = run.error;
        if (run.sessionId && state.sessionId !== run.sessionId) {
          state.sessionId = run.sessionId;
        }
        if (state.sessionId) {
          await reloadCurrentSession();
        }
        renderQueueBubbles(null);
        if (err && err !== '已停止当前任务') appendErrorBubble(err);
        const cur = state.sessions.find((s) => s.id === state.sessionId);
        if (cur && cur.title && cur.title !== state.sessionTitle) {
          state.sessionTitle = cur.title;
          $('chatTitle').textContent = cur.title;
        }
      } else if (run.error && run.error !== '已停止当前任务') {
        toast(`会话「${run.title || '后台对话'}」执行出错：${run.error}`, 'error');
      }
      await refreshSessions();
      renderSessions();
    }
    if (pendingNext.length) drainPendingQueue(run, pendingNext);
  }

  function stopRun() {
    const run = state.currentRun;
    if (!run) return;
    if (run.queue && run.queue.length) {
      run.queue = [];
      renderQueueBubbles(run);
    }
    run.abortReason = 'stop';
    interruptRun(run);
  }

  function setRunningUI(running) {
    const sendBtn = $('sendBtn');
    const sendLabel = sendBtn.querySelector('span');
    sendBtn.hidden = false;
    sendBtn.title = running ? '排队发送，当前回答结束后自动发送 (Enter)' : '发送 (Enter)';
    if (sendLabel) sendLabel.textContent = running ? '排队' : '发送';
    $('steerBtn').hidden = !running;
    $('stopBtn').hidden = !running;
    $('modeSelect').disabled = running;
    $('newChatBtn').disabled = false;
    $('sidebar').classList.toggle('is-running', running);
    const input = $('input');
    input.placeholder = running
      ? '回答中… Enter 排队发送 · Ctrl+Enter 立即引导 · 可点“新对话”让当前任务后台继续'
      : '描述你遇到的问题，例如：这台机器连不上网了，帮我排查一下…';
  }

  function autoResize() {
    const ta = $('input');
    ta.style.height = 'auto';
    const h = Math.min(ta.scrollHeight, 200);
    ta.style.height = h + 'px';
  }

  // ---------------------------------------------------------------------------
  // 设置
  // ---------------------------------------------------------------------------

  function providerById(id) {
    return state.providers.find((p) => p.id === id) || null;
  }

  function providerModels(id) {
    const p = providerById(id);
    return p && p.models ? p.models.slice() : [];
  }

  function normalizeModelLimits(d) {
    const cw = Number(d && d.contextWindow);
    const mo = Number(d && d.maxOutputTokens);
    return {
      contextWindow: Number.isFinite(cw) && cw > 0 ? Math.round(cw) : DEFAULT_MODEL_LIMITS.contextWindow,
      maxOutputTokens: Number.isFinite(mo) && mo > 0 ? Math.round(mo) : DEFAULT_MODEL_LIMITS.maxOutputTokens,
    };
  }

  function matchModelDefaultsInMap(map, model) {
    const lower = String(model || '').trim().toLowerCase();
    if (!lower || !map) return null;
    let bestKey = '';
    for (const key of Object.keys(map)) {
      const lk = String(key || '').trim().toLowerCase();
      if (!lk) continue;
      if (lower === lk || lower.indexOf(lk) === 0) {
        if (lk.length > bestKey.length) bestKey = key;
      }
    }
    return bestKey ? normalizeModelLimits(map[bestKey]) : null;
  }

  function lookupModelDefaults(providerId, model) {
    const p = providerById(providerId);
    if (p) {
      const hit = matchModelDefaultsInMap(p.modelDefaults, model);
      if (hit) return { known: true, defaults: hit };
    }
    // 自定义接口填写常见模型名时，也按内置模型默认值匹配
    for (const prov of state.providers) {
      const hit = matchModelDefaultsInMap(prov.modelDefaults, model);
      if (hit) return { known: true, defaults: hit };
    }
    if (p && p.defaults) return { known: false, defaults: normalizeModelLimits(p.defaults) };
    return { known: false, defaults: { ...DEFAULT_MODEL_LIMITS } };
  }

  function modelDefaultsFor(providerId, model) {
    return lookupModelDefaults(providerId, model).defaults;
  }

  function updateModelDefaultsHint() {
    const model = $('modelInput').value.trim();
    const res = lookupModelDefaults($('providerSelect').value, model);
    const d = res.defaults;
    const hint = $('modelDefaultsHint');
    if (!hint) return;
    const lead = res.known
      ? `模型 ${model} 默认`
      : (model ? '未在内置模型目录中，按服务商默认' : '未填写模型，按服务商默认');
    hint.textContent = `${lead}：上下文窗口 ${d.contextWindow.toLocaleString()} tokens · 最大输出 ${d.maxOutputTokens.toLocaleString()} tokens；切换服务商/模型自动填入，可手动修改。`;
  }

  function applyModelDefaults(force) {
    const d = modelDefaultsFor($('providerSelect').value, $('modelInput').value.trim());
    if (force) {
      if ($('contextWindowInput')) $('contextWindowInput').value = d.contextWindow;
      if ($('maxTokensInput')) $('maxTokensInput').value = d.maxOutputTokens;
    }
    updateModelDefaultsHint();
  }

  function populateProviderSelect() {
    const sel = $('providerSelect');
    sel.innerHTML = '';
    for (const p of state.providers) {
      const opt = document.createElement('option');
      opt.value = p.id;
      opt.textContent = p.name;
      sel.appendChild(opt);
    }
  }

  function setModelList(models) {
    const dl = $('modelList');
    dl.innerHTML = '';
    const seen = new Set();
    for (const m of models || []) {
      if (!m || seen.has(m)) continue;
      seen.add(m);
      const opt = document.createElement('option');
      opt.value = m;
      dl.appendChild(opt);
    }
  }

  function isLocalBaseUrl(baseUrl) {
    try {
      const host = new URL(String(baseUrl || '').trim()).hostname.toLowerCase();
      return host === 'localhost' || host === '127.0.0.1' || host === '::1' || host === '[::1]' || host === '0.0.0.0';
    } catch (_) {
      return false;
    }
  }

  function updateFetchModelsButton() {
    const btn = $('fetchModelsBtn');
    if (!btn) return;
    const count = (state.fetchedModels || []).length;
    btn.textContent = count ? `模型列表 (${count})` : '拉取模型';
    btn.title = count ? '展开或收起已拉取的模型列表' : '从当前接口拉取可用模型列表';
  }

  function closeModelPicker() {
    const picker = $('modelPicker');
    if (picker) picker.hidden = true;
    const input = $('modelInput');
    if (input) input.setAttribute('aria-expanded', 'false');
  }

  function resetFetchedModels() {
    state.fetchedModels = [];
    closeModelPicker();
    updateFetchModelsButton();
    if ($('providerSelect')) setModelList(providerModels($('providerSelect').value));
  }

  function renderModelPicker(query) {
    const list = $('modelPickerList');
    const empty = $('modelPickerEmpty');
    const summary = $('modelPickerSummary');
    if (!list || !empty || !summary) return;
    const all = state.fetchedModels || [];
    const q = String(query || '').trim().toLowerCase();
    const filtered = q ? all.filter((m) => m.toLowerCase().indexOf(q) >= 0) : all;
    summary.textContent = q
      ? `已拉取 ${all.length} 个模型 · 匹配 ${filtered.length} 个`
      : `已拉取 ${all.length} 个模型 · 点击选择`;
    list.innerHTML = '';
    const current = $('modelInput').value.trim();
    for (const model of filtered) {
      const item = document.createElement('button');
      item.type = 'button';
      item.className = 'model-picker-item' + (model === current ? ' active' : '');
      item.setAttribute('role', 'option');
      item.setAttribute('aria-selected', model === current ? 'true' : 'false');
      item.title = model;
      const name = document.createElement('span');
      name.className = 'model-picker-item-name';
      name.textContent = model;
      item.appendChild(name);
      if (model === current) {
        const check = document.createElement('span');
        check.className = 'model-picker-item-check';
        check.textContent = '✓';
        item.appendChild(check);
      }
      item.addEventListener('click', () => {
        $('modelInput').value = model;
        applyModelDefaults(true);
        setTestResult('', '');
        syncEditingModelCard();
        closeModelPicker();
        $('modelInput').focus();
      });
      list.appendChild(item);
    }
    empty.hidden = filtered.length > 0;
    list.hidden = filtered.length === 0;
  }

  function openModelPicker() {
    if (!state.fetchedModels || !state.fetchedModels.length) return;
    const picker = $('modelPicker');
    if (!picker) return;
    picker.hidden = false;
    const input = $('modelInput');
    if (input) input.setAttribute('aria-expanded', 'true');
    const filter = $('modelFilterInput');
    if (filter) filter.value = '';
    renderModelPicker('');
    setTimeout(() => {
      if (filter && !picker.hidden) filter.focus();
    }, 20);
  }

  function updateProviderNote(providerId, selected) {
    const note = $('providerNote');
    note.innerHTML = '';
    const p = providerById(providerId);
    const text = p ? (p.note || '') : '可自由填写任意 OpenAI 兼容或 Anthropic 格式的接口地址与模型名称。';
    if (text) {
      const span = document.createElement('span');
      span.textContent = text + ' ';
      note.appendChild(span);
    }
    if (p && p.keyUrl) {
      const a = document.createElement('a');
      a.href = p.keyUrl;
      a.target = '_blank';
      a.rel = 'noopener noreferrer';
      a.textContent = '获取 API Key ↗';
      note.appendChild(a);
    }
    if (selected) note.appendChild(document.createTextNode('（已清空上方的 Key，请填写该服务商的 Key）'));
  }

  function normalizeTheme(theme) {
    return theme === 'light' ? 'light' : 'dark';
  }

  function applyTheme(theme) {
    const t = normalizeTheme(theme);
    document.documentElement.dataset.theme = t;
    try { localStorage.setItem('usb-ai-agent-theme', t); } catch (_) {}
    const btn = $('themeToggleBtn');
    if (btn) {
      btn.title = t === 'light' ? '切换到深色主题' : '切换到浅色主题';
      btn.setAttribute('aria-label', btn.title);
    }
    const sel = $('themeSelect');
    if (sel) sel.value = t;
    const meta = document.querySelector('meta[name="color-scheme"]');
    if (meta) meta.setAttribute('content', t === 'light' ? 'light' : 'dark');
  }

  function cloneModelProfile(m) {
    m = m || {};
    return {
      id: m.id || '',
      name: m.name || '',
      provider: m.provider || 'custom',
      apiFormat: m.apiFormat || 'openai',
      baseUrl: m.baseUrl || '',
      model: m.model || '',
      apiKey: m.apiKey || '',
      contextWindow: Number(m.contextWindow) || 0,
      maxTokens: Number(m.maxTokens) || 0,
    };
  }

  function generateModelId() {
    let id;
    do {
      id = 'm_' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6);
    } while ((state.settingsModels || []).some((m) => m.id === id) || (state.cfg && (state.cfg.models || []).some((m) => m.id === id)));
    return id;
  }

  function modelProfilesFromConfig(cfg) {
    if (cfg && cfg.models && cfg.models.length) return cfg.models.map(cloneModelProfile);
    if (!cfg) return [];
    return [cloneModelProfile({
      id: cfg.activeModelId || 'default',
      provider: cfg.provider,
      apiFormat: cfg.apiFormat,
      baseUrl: cfg.baseUrl,
      model: cfg.model,
      apiKey: cfg.apiKey,
      contextWindow: cfg.contextWindow,
      maxTokens: cfg.maxTokens,
    })];
  }

  function profileDisplayName(mp) {
    if (!mp) return '未配置模型';
    if (mp.name) return mp.name;
    const p = providerById(mp.provider);
    const pn = p ? p.name : (mp.provider || '自定义');
    return `${pn} · ${mp.model || '未填写模型'}`;
  }

  function profileSubLabel(mp) {
    if (!mp) return '';
    const p = providerById(mp.provider);
    const pn = p ? p.name : (mp.provider || '自定义');
    const parts = [];
    if (mp.name) parts.push(`${pn} · ${mp.model || '未填写模型'}`);
    else if (mp.baseUrl) parts.push(mp.baseUrl);
    return parts.join(' · ');
  }

  function activeModelProfile() {
    const cfg = state.cfg || {};
    const models = modelProfilesFromConfig(cfg);
    if (!models.length) return null;
    const id = state.activeModelId || cfg.activeModelId;
    return models.find((m) => m.id === id) || models[0];
  }

  function settingsModelById(id) {
    return (state.settingsModels || []).find((m) => m.id === id) || null;
  }

  function loadSettingsModelToForm(id) {
    const m = settingsModelById(id);
    if (!m) return;
    state.settingsEditingId = m.id;
    if (!$('providerSelect').options.length) populateProviderSelect();
    const providerId = state.providers.some((p) => p.id === m.provider) ? m.provider : 'custom';
    $('providerSelect').value = providerId;
    $('apiFormatSelect').value = m.apiFormat || 'openai';
    $('baseUrlInput').value = m.baseUrl || '';
    $('apiKeyInput').value = m.apiKey || '';
    $('apiKeyInput').type = 'password';
    $('toggleKeyBtn').textContent = '显示';
    $('modelInput').value = m.model || '';
    $('profileNameInput').value = m.name || '';
    const defaults = modelDefaultsFor(providerId, m.model || '');
    $('contextWindowInput').value = (m.contextWindow > 0) ? m.contextWindow : defaults.contextWindow;
    $('maxTokensInput').value = (m.maxTokens > 0) ? m.maxTokens : defaults.maxOutputTokens;
    resetFetchedModels();
    updateProviderNote(providerId, false);
    updateModelDefaultsHint();
    setTestResult('', '');
  }

  function commitSettingsFormToModel() {
    const m = settingsModelById(state.settingsEditingId);
    if (!m) return;
    m.name = $('profileNameInput').value.trim();
    m.provider = $('providerSelect').value;
    m.apiFormat = $('apiFormatSelect').value;
    m.baseUrl = $('baseUrlInput').value.trim();
    m.model = $('modelInput').value.trim();
    m.apiKey = $('apiKeyInput').value.trim();
    const defaults = modelDefaultsFor(m.provider, m.model);
    m.contextWindow = numVal('contextWindowInput', defaults.contextWindow);
    m.maxTokens = numVal('maxTokensInput', defaults.maxOutputTokens);
  }

  function switchToSettingsModel(id) {
    if (!settingsModelById(id)) return;
    if (state.settingsEditingId === id) return;
    commitSettingsFormToModel();
    loadSettingsModelToForm(id);
    renderModelCards();
  }

  function syncEditingModelCard() {
    if (!state.settingsEditingId) return;
    commitSettingsFormToModel();
    renderModelCards();
  }

  function updateSettingsDirty() {
    const modal = $('settingsModal');
    const hint = $('settingsDirtyHint');
    if (!modal || modal.hidden || !state.settingsSnapshot) {
      state.settingsDirty = false;
      if (hint) hint.hidden = true;
      return;
    }
    commitSettingsFormToModel();
    const current = JSON.stringify(collectFormConfig(false));
    state.settingsDirty = current !== state.settingsSnapshot;
    if (hint) hint.hidden = !state.settingsDirty;
  }

  function duplicateSettingsModel(id) {
    const src = settingsModelById(id);
    if (!src) return;
    commitSettingsFormToModel();
    const copy = cloneModelProfile(src);
    copy.id = generateModelId();
    const baseName = src.name ? src.name : (src.model || '模型');
    copy.name = baseName + ' 副本';
    const idx = state.settingsModels.findIndex((item) => item.id === id);
    state.settingsModels.splice(idx >= 0 ? idx + 1 : state.settingsModels.length, 0, copy);
    loadSettingsModelToForm(copy.id);
    renderModelCards();
    toast('已复制模型配置，修改后点击“保存设置”生效');
    setTimeout(() => $('profileNameInput').focus(), 30);
  }

  function renderModelCards() {
    const box = $('modelCards');
    if (!box) return;
    box.innerHTML = '';
    for (const m of state.settingsModels) {
      const card = document.createElement('div');
      card.className = 'model-card'
        + (m.id === state.settingsEditingId ? ' editing' : '')
        + (m.id === state.activeModelId ? ' active' : '');
      card.dataset.id = m.id;

      const head = document.createElement('div');
      head.className = 'model-card-head';
      const nameEl = document.createElement('span');
      nameEl.className = 'model-card-name';
      nameEl.textContent = profileDisplayName(m);
      head.appendChild(nameEl);
      const badges = document.createElement('div');
      badges.className = 'model-card-badges';
      if (m.baseUrl && !m.apiKey && !isLocalBaseUrl(m.baseUrl)) {
        const missing = document.createElement('span');
        missing.className = 'model-card-warning';
        missing.textContent = '未填 Key';
        missing.title = '远程接口尚未填写 API Key';
        badges.appendChild(missing);
      }
      if (m.id === state.activeModelId) {
        const badge = document.createElement('span');
        badge.className = 'model-card-active';
        badge.textContent = '使用中';
        badges.appendChild(badge);
      }
      if (badges.children.length) head.appendChild(badges);

      const sub = document.createElement('div');
      sub.className = 'model-card-sub';
      const provider = providerById(m.provider);
      const pname = provider ? provider.name : (m.provider || '自定义');
      sub.textContent = `${pname} · ${m.model || '未填写模型'}`;

      const url = document.createElement('div');
      url.className = 'model-card-url';
      url.textContent = m.baseUrl || '未填写 API 地址';
      url.title = url.textContent;

      const actions = document.createElement('div');
      actions.className = 'model-card-actions';
      const useBtn = document.createElement('button');
      useBtn.type = 'button';
      useBtn.className = 'ghost-btn small';
      useBtn.textContent = m.id === state.activeModelId ? '当前使用中' : '设为当前';
      useBtn.title = m.id === state.activeModelId ? '保存后仍为当前模型' : '保存设置后生效，也可在窗口右上角模型菜单立即切换';
      useBtn.disabled = m.id === state.activeModelId;
      useBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        commitSettingsFormToModel();
        state.activeModelId = m.id;
        renderModelCards();
      });
      const dupBtn = document.createElement('button');
      dupBtn.type = 'button';
      dupBtn.className = 'ghost-btn small';
      dupBtn.textContent = '复制';
      dupBtn.title = '复制此模型配置';
      dupBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        duplicateSettingsModel(m.id);
      });
      const delBtn = document.createElement('button');
      delBtn.type = 'button';
      delBtn.className = 'ghost-btn small danger';
      delBtn.textContent = '删除';
      delBtn.disabled = state.settingsModels.length <= 1;
      delBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        if (state.settingsModels.length <= 1) {
          toast('至少保留一个模型配置', 'error');
          return;
        }
        commitSettingsFormToModel();
        const wasEditing = state.settingsEditingId === m.id;
        state.settingsModels = state.settingsModels.filter((item) => item.id !== m.id);
        if (state.activeModelId === m.id) state.activeModelId = state.settingsModels[0].id;
        if (wasEditing) {
          const nextId = state.activeModelId || state.settingsModels[0].id;
          state.settingsEditingId = null;
          loadSettingsModelToForm(nextId);
        }
        renderModelCards();
      });
      actions.append(useBtn, dupBtn, delBtn);

      card.append(head, sub, url, actions);
      card.addEventListener('click', () => {
        if (m.id === state.settingsEditingId) return;
        switchToSettingsModel(m.id);
      });
      box.appendChild(card);
    }
    if (state.settingsSnapshot && !$('settingsModal').hidden) updateSettingsDirty();
  }

  function addSettingsModel() {
    commitSettingsFormToModel();
    const cur = settingsModelById(state.settingsEditingId);
    const providerId = (cur && cur.provider && state.providers.some((p) => p.id === cur.provider)) ? cur.provider : 'deepseek';
    const preset = providerById(providerId) || state.providers[0] || null;
    const modelName = (preset && preset.models && preset.models.length) ? preset.models[0] : '';
    const defaults = modelDefaultsFor(preset ? preset.id : 'custom', modelName);
    const mp = cloneModelProfile({
      id: generateModelId(),
      name: '',
      provider: preset ? preset.id : 'custom',
      apiFormat: preset ? (preset.apiFormat || 'openai') : 'openai',
      baseUrl: preset ? (preset.baseUrl || '') : '',
      model: modelName,
      apiKey: cur ? (cur.apiKey || '') : '',
      contextWindow: defaults.contextWindow,
      maxTokens: defaults.maxOutputTokens,
    });
    state.settingsModels.push(mp);
    if (!state.activeModelId || !state.settingsModels.some((m) => m.id === state.activeModelId)) {
      state.activeModelId = mp.id;
    }
    loadSettingsModelToForm(mp.id);
    renderModelCards();
    toast('已添加模型配置，填写/选择后点击“保存设置”生效');
    setTimeout(() => $('modelInput').focus(), 30);
  }

  function openSettings(firstRun) {
    closeModelMenu();
    state.settingsSnapshot = '';
    state.settingsDirty = false;
    if ($('settingsDirtyHint')) $('settingsDirtyHint').hidden = true;
    const cfg = state.cfg || {};
    if (!$('providerSelect').options.length) populateProviderSelect();
    state.settingsModels = modelProfilesFromConfig(cfg);
    if (!state.settingsModels.length) {
      state.settingsModels = [cloneModelProfile({
        id: 'default',
        provider: cfg.provider,
        apiFormat: cfg.apiFormat,
        baseUrl: cfg.baseUrl,
        model: cfg.model,
        apiKey: cfg.apiKey,
        contextWindow: cfg.contextWindow,
        maxTokens: cfg.maxTokens,
      })];
    }
    const seen = {};
    for (const m of state.settingsModels) {
      if (!m.id || seen[m.id]) m.id = generateModelId();
      seen[m.id] = true;
    }
    if (cfg.activeModelId && state.settingsModels.some((m) => m.id === cfg.activeModelId)) {
      state.activeModelId = cfg.activeModelId;
    } else if (!state.activeModelId || !state.settingsModels.some((m) => m.id === state.activeModelId)) {
      state.activeModelId = state.settingsModels[0].id;
    }
    $('themeSelect').value = normalizeTheme(cfg.theme);
    $('proxyInput').value = cfg.proxy || '';
    $('skipTlsInput').checked = !!cfg.skipTlsVerify;
    $('requestTimeoutInput').value = cfg.requestTimeoutSec || 180;
    $('shellTimeoutInput').value = cfg.shellTimeoutSec || 60;
    $('maxRoundsInput').value = (cfg.maxToolRounds === undefined || cfg.maxToolRounds === null) ? 0 : cfg.maxToolRounds;
    $('maxOutputInput').value = cfg.maxOutputChars || 16000;
    $('reasoningModeSelect').value = normalizeReasoningMode(cfg.reasoningMode);
    $('settingsEffortSelect').value = normalizeEffort(cfg.reasoningEffort);
    loadSettingsModelToForm(state.activeModelId);
    renderModelCards();
    $('setupHint').hidden = !firstRun;
    $('settingsMeta').textContent = state.meta
      ? `配置保存在 ${state.meta.configPath} · 版本 v${state.meta.version}（${state.meta.platform}）`
      : '';
    $('settingsModal').hidden = false;
    state.settingsSnapshot = JSON.stringify(collectFormConfig(false));
    updateSettingsDirty();
    setTimeout(() => $('modelInput').focus(), 40);
  }

  function closeSettings(force) {
    if (!force && state.settingsDirty) {
      openActionConfirm({
        title: '放弃未保存的修改？',
        message: '当前设置中有尚未保存的修改，关闭后这些修改将丢失。',
        confirmText: '放弃修改',
        danger: true,
        onConfirm: () => closeSettings(true),
      });
      return;
    }
    closeModelPicker();
    $('settingsModal').hidden = true;
    state.settingsSnapshot = '';
    state.settingsDirty = false;
    if ($('settingsDirtyHint')) $('settingsDirtyHint').hidden = true;
    // 关闭弹窗时放弃尚未保存的主题预览
    applyTheme((state.cfg && state.cfg.theme) || 'dark');
  }

  function setTestResult(kind, text) {
    const el = $('testResult');
    el.className = 'test-result' + (kind ? ' ' + kind : '');
    el.textContent = text || '';
  }

  function numVal(id, fallback) {
    const n = parseInt($(id).value, 10);
    return Number.isFinite(n) ? n : fallback;
  }

  function collectFormConfig(singleModel) {
    const settingsOpen = !$('settingsModal').hidden;
    if (settingsOpen) commitSettingsFormToModel();
    const base = state.cfg || {};
    const globals = {
      theme: $('themeSelect').value,
      proxy: $('proxyInput').value.trim(),
      skipTlsVerify: $('skipTlsInput').checked,
      requestTimeoutSec: numVal('requestTimeoutInput', 180),
      shellTimeoutSec: numVal('shellTimeoutInput', 60),
      maxToolRounds: numVal('maxRoundsInput', 0),
      maxOutputChars: numVal('maxOutputInput', 16000),
      reasoningMode: $('reasoningModeSelect').value,
      reasoningEffort: normalizeEffort($('settingsEffortSelect').value),
    };
    if (singleModel) {
      const m = settingsModelById(state.settingsEditingId) || {};
      const cfg = {
        ...base,
        ...globals,
        provider: m.provider || $('providerSelect').value,
        apiFormat: m.apiFormat || $('apiFormatSelect').value,
        baseUrl: m.baseUrl || '',
        model: m.model || '',
        apiKey: m.apiKey || '',
        contextWindow: m.contextWindow || numVal('contextWindowInput', 128000),
        maxTokens: m.maxTokens || numVal('maxTokensInput', 8192),
      };
      delete cfg.models;
      delete cfg.activeModelId;
      return cfg;
    }
    const models = (state.settingsModels || []).map(cloneModelProfile);
    let active = models.find((m) => m.id === state.activeModelId) || models[0] || {};
    if (!active.id && models.length) active = models[0];
    return {
      ...base,
      ...globals,
      provider: active.provider || '',
      apiFormat: active.apiFormat || 'openai',
      baseUrl: active.baseUrl || '',
      model: active.model || '',
      apiKey: active.apiKey || '',
      contextWindow: active.contextWindow || 128000,
      maxTokens: active.maxTokens || 8192,
      models: models,
      activeModelId: active.id || state.activeModelId || '',
    };
  }

  async function saveSettings() {
    commitSettingsFormToModel();
    if (!state.settingsModels.length) {
      toast('请至少配置一个模型', 'error');
      return;
    }
    for (const m of state.settingsModels) {
      if (!m.baseUrl) {
        switchToSettingsModel(m.id);
        toast(`模型「${profileDisplayName(m)}」缺少 API 地址`, 'error');
        $('baseUrlInput').focus();
        return;
      }
      if (!m.model) {
        switchToSettingsModel(m.id);
        toast(`模型「${profileDisplayName(m)}」缺少模型名称`, 'error');
        $('modelInput').focus();
        return;
      }
    }
    if (!state.activeModelId || !state.settingsModels.some((m) => m.id === state.activeModelId)) {
      state.activeModelId = state.settingsModels[0].id;
    }
    const cfg = collectFormConfig(false);
    if (!cfg.baseUrl) { toast('请填写 API 地址', 'error'); $('baseUrlInput').focus(); return; }
    if (!cfg.model) { toast('请填写模型名称', 'error'); $('modelInput').focus(); return; }
    const btn = $('settingsSaveBtn');
    btn.disabled = true;
    try {
      const data = await api('/api/config', { method: 'POST', body: JSON.stringify(cfg) });
      applyConfigResponse(data);
      closeSettings(true);
      if (!state.running) {
        renderMessages();
      }
      toast('设置已保存');
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      btn.disabled = false;
    }
  }

  async function testConnection() {
    const cfg = collectFormConfig(true);
    if (!cfg.baseUrl) { setTestResult('fail', '请先填写 API 地址'); return; }
    if (!cfg.model) { setTestResult('fail', '请先填写模型名称'); return; }
    const btn = $('testBtn');
    btn.disabled = true;
    setTestResult('pending', '正在测试连接，请稍候…');
    try {
      const data = await api('/api/test', { method: 'POST', body: JSON.stringify(cfg) });
      if (data && data.ok) {
        setTestResult('ok', `连接成功（${data.latencyMs} ms）· 模型回复：${data.reply}`);
      } else {
        setTestResult('fail', (data && data.message) || '连接失败');
      }
    } catch (e) {
      setTestResult('fail', e.message);
    } finally {
      btn.disabled = false;
    }
  }

  async function fetchModels() {
    const cfg = collectFormConfig(true);
    if (!cfg.baseUrl) { toast('请先填写 API 地址', 'error'); return; }
    const btn = $('fetchModelsBtn');
    const refreshBtn = $('refreshModelsBtn');
    if (btn) btn.disabled = true;
    if (refreshBtn) refreshBtn.disabled = true;
    if (btn) btn.textContent = '拉取中…';
    if (refreshBtn) refreshBtn.textContent = '拉取中…';
    try {
      const data = await api('/api/models', { method: 'POST', body: JSON.stringify(cfg) });
      if (data && data.ok && data.models && data.models.length) {
        const sorted = data.models.map((m) => String(m)).filter(Boolean).sort((a, b) => {
          const al = a.toLowerCase();
          const bl = b.toLowerCase();
          return al < bl ? -1 : (al > bl ? 1 : 0);
        });
        state.fetchedModels = sorted;
        const providerId = $('providerSelect').value;
        setModelList(providerModels(providerId).concat(state.fetchedModels));
        updateFetchModelsButton();
        openModelPicker();
        toast(`已获取 ${sorted.length} 个模型，可在列表中筛选并选择`);
      } else {
        toast('拉取失败：' + ((data && data.error) || '接口未返回模型'), 'error');
      }
    } catch (e) {
      toast('拉取失败：' + e.message, 'error');
    } finally {
      if (btn) btn.disabled = false;
      if (refreshBtn) refreshBtn.disabled = false;
      if (refreshBtn) refreshBtn.textContent = '重新拉取';
      updateFetchModelsButton();
    }
  }

  function renderModelMenu() {
    const menu = $('modelMenu');
    if (!menu) return;
    menu.innerHTML = '';
    const models = modelProfilesFromConfig(state.cfg);
    const active = activeModelProfile();
    const activeId = active ? active.id : state.activeModelId;
    if (!models.length || !active) {
      const empty = document.createElement('div');
      empty.className = 'model-menu-empty';
      empty.textContent = '尚未配置模型';
      menu.appendChild(empty);
    } else {
      for (const m of models) {
        const item = document.createElement('button');
        item.type = 'button';
        item.className = 'model-menu-item' + (m.id === activeId ? ' active' : '');
        const text = document.createElement('span');
        text.className = 'model-menu-text';
        const name = document.createElement('span');
        name.className = 'model-menu-name';
        name.textContent = profileDisplayName(m);
        const sub = document.createElement('span');
        sub.className = 'model-menu-sub';
        const provider = providerById(m.provider);
        const pname = provider ? provider.name : (m.provider || '自定义');
        sub.textContent = `${pname} · ${m.model || '未填写模型'}`;
        text.append(name, sub);
        const check = document.createElement('span');
        check.className = 'model-menu-check';
        check.textContent = m.id === activeId ? '✓' : '';
        item.append(text, check);
        item.addEventListener('click', (e) => {
          e.stopPropagation();
          closeModelMenu();
          if (m.id !== activeId) switchActiveModel(m.id);
        });
        menu.appendChild(item);
      }
    }
    const sep = document.createElement('div');
    sep.className = 'model-menu-sep';
    menu.appendChild(sep);
    const manage = document.createElement('button');
    manage.type = 'button';
    manage.className = 'model-menu-manage';
    manage.textContent = '管理模型设置…';
    manage.addEventListener('click', (e) => {
      e.stopPropagation();
      closeModelMenu();
      openSettings(false);
    });
    menu.appendChild(manage);
  }

  function openModelMenu() {
    renderModelMenu();
    $('modelMenu').hidden = false;
  }

  function closeModelMenu() {
    const menu = $('modelMenu');
    if (menu) menu.hidden = true;
  }

  async function switchActiveModel(id) {
    try {
      const data = await api('/api/active-model', { method: 'POST', body: JSON.stringify({ id: id }) });
      applyConfigResponse(data);
      const active = activeModelProfile();
      toast('已切换模型：' + profileDisplayName(active));
    } catch (e) {
      toast(e.message, 'error');
    }
  }

  async function switchReasoningEffort(effort) {
    const sel = $('effortSelect');
    const prev = normalizeEffort(state.cfg && state.cfg.reasoningEffort);
    const next = normalizeEffort(effort);
    if (sel) sel.disabled = true;
    try {
      const data = await api('/api/reasoning-effort', { method: 'POST', body: JSON.stringify({ effort: next }) });
      applyConfigResponse(data);
      const labels = { default: '默认', low: '低', medium: '中', high: '高', max: '最高' };
      toast('思考强度已切换为「' + (labels[next] || next) + '」');
    } catch (e) {
      if (sel) sel.value = prev;
      toast(e.message, 'error');
    } finally {
      if (sel) sel.disabled = false;
    }
  }

  function applyConfigResponse(data) {
    if (!data) return;
    state.cfg = data.config;
    state.meta = data.meta;
    const cfg = state.cfg;
    state.activeModelId = cfg.activeModelId || (cfg.models && cfg.models[0] && cfg.models[0].id) || null;
    applyTheme(cfg.theme);
    const active = activeModelProfile();
    const badge = $('modelBadge');
    const badgeText = $('modelBadgeText');
    if (state.meta && state.meta.needsSetup) {
      badge.classList.add('unconfigured');
      badgeText.textContent = '未配置 · 点击设置';
      badge.title = '尚未完成接口配置，点击打开设置';
    } else if (active) {
      badge.classList.remove('unconfigured');
      const provider = providerById(active.provider);
      const pname = provider ? provider.name : (active.provider || '自定义');
      badgeText.textContent = active.name || `${pname} · ${active.model}`;
      badge.title = `当前模型：${pname}${active.model ? ' · ' + active.model : ''}\nAPI 格式：${active.apiFormat} · ${active.baseUrl}\n点击切换或管理模型`;
    }
    if ($('modeSelect')) $('modeSelect').value = cfg.permissionMode;
    const effort = normalizeEffort(cfg.reasoningEffort);
    if ($('effortSelect')) $('effortSelect').value = effort;
    if ($('settingsEffortSelect')) $('settingsEffortSelect').value = effort;
    updateModeBanner();
    const home = state.meta ? state.meta.home : '';
    $('storageInfo').textContent = home ? `数据目录：${home}` : '';
    $('storageInfo').title = state.meta
      ? `配置：${state.meta.configPath}\n数据：${state.meta.dataDir}\n右键可打开文件管理器`
      : '右键可打开文件管理器';
  }

  function updateModeBanner() {
    if (!state.cfg) return;
    const mode = state.cfg.permissionMode;
    const info = MODE_INFO[mode] || MODE_INFO.ask;
    const banner = $('modeBanner');
    banner.className = 'mode-banner ' + info.cls;
    banner.innerHTML = `<span class="mode-dot"></span><strong></strong><span></span>`;
    banner.querySelector('strong').textContent = info.label;
    banner.querySelector('span:last-child').textContent = info.desc;
  }

  // ---------------------------------------------------------------------------
  // 确认弹窗
  // ---------------------------------------------------------------------------

  function openConfirm(ev) {
    state.pendingConfirm = ev;
    const level = ev.level || '需要确认';
    const levelEl = $('confirmLevel');
    levelEl.textContent = level;
    let cls = 'level-info';
    if (level.includes('高风险')) cls = 'level-danger';
    else if (level.includes('修改') || level.includes('写入')) cls = 'level-warn';
    levelEl.className = 'confirm-level ' + cls;

    const toolLabel = (TOOL_INFO[ev.tool] || {}).label || ev.tool || '操作';
    $('confirmSummary').textContent = ev.summary || `执行工具：${toolLabel}`;
    $('confirmDetails').textContent = ev.details || '';
    $('confirmDetails').hidden = !ev.details;
    $('confirmModal').hidden = false;
    $('confirmApproveBtn').disabled = false;
    $('confirmDenyBtn').disabled = false;
    $('confirmApproveBtn').className = 'primary-btn' + (cls === 'level-warn' ? ' warn' : '');

    const live = state.live;
    if (live) {
      const h = live.toolsMap.get(ev.toolCallId);
      if (h && !h.done) h.setStatus('pending', '等待确认');
    }
    setTimeout(() => $('confirmDenyBtn').focus(), 30);
  }

  function closeConfirm() {
    state.pendingConfirm = null;
    $('confirmModal').hidden = true;
  }

  async function answerConfirm(approved) {
    const ev = state.pendingConfirm;
    if (!ev) return;
    $('confirmApproveBtn').disabled = true;
    $('confirmDenyBtn').disabled = true;
    try {
      await api('/api/confirm', { method: 'POST', body: JSON.stringify({ id: ev.confirmId, approved: Boolean(approved) }) });
    } catch (e) {
      toast('确认失败：' + e.message, 'error');
      closeConfirm();
    }
  }

  // ---------------------------------------------------------------------------
  // 侧边栏（移动端）
  // ---------------------------------------------------------------------------

  function openSidebarMobile() {
    $('sidebar').classList.add('open');
    $('sidebarOverlay').classList.add('show');
  }
  function closeSidebarMobile() {
    $('sidebar').classList.remove('open');
    $('sidebarOverlay').classList.remove('show');
  }

  // ---------------------------------------------------------------------------
  // 事件绑定
  // ---------------------------------------------------------------------------

  function bindEvents() {
    $('newChatBtn').addEventListener('click', newChat);
    $('settingsBtn').addEventListener('click', () => openSettings(false));
    $('modelBadge').addEventListener('click', (e) => {
      e.stopPropagation();
      const menu = $('modelMenu');
      if (menu && menu.hidden) openModelMenu();
      else closeModelMenu();
    });
    $('addModelBtn').addEventListener('click', addSettingsModel);
    $('storageInfo').addEventListener('contextmenu', (e) => {
      e.preventDefault();
      e.stopPropagation();
      showContextMenu(e.clientX, e.clientY, [
        { label: '打开数据目录（文件管理器）', onClick: () => openDataDirInFileManager('data') },
        { label: '打开报告目录', onClick: () => openDataDirInFileManager('reports') },
        { label: '打开 U 盘根目录', onClick: () => openDataDirInFileManager('home') },
      ]);
    });
    $('actionConfirmCancelBtn').addEventListener('click', closeActionConfirm);
    $('actionConfirmOkBtn').addEventListener('click', runActionConfirm);
    $('actionConfirmModal').addEventListener('mousedown', (e) => {
      if (e.target === $('actionConfirmModal')) closeActionConfirm();
    });
    document.addEventListener('click', (e) => {
      closeContextMenu();
      const sw = $('modelSwitcher');
      if (sw && !sw.contains(e.target)) closeModelMenu();
      const picker = $('modelPicker');
      if (picker && !picker.hidden) {
        const target = e.target;
        if (!picker.contains(target) && target !== $('modelInput') && target !== $('fetchModelsBtn')) {
          closeModelPicker();
        }
      }
    });
    $('messages').addEventListener('scroll', () => {
      closeContextMenu();
      updateScrollBottomBtn();
    });
    if ($('scrollBottomBtn')) {
      $('scrollBottomBtn').addEventListener('click', jumpToBottom);
    }
    window.addEventListener('resize', () => {
      closeContextMenu();
      closeModelMenu();
    });
    $('themeToggleBtn').addEventListener('click', async () => {
      const prev = normalizeTheme(state.cfg && state.cfg.theme);
      const next = prev === 'light' ? 'dark' : 'light';
      const btn = $('themeToggleBtn');
      applyTheme(next);
      btn.disabled = true;
      try {
        const data = await api('/api/theme', { method: 'POST', body: JSON.stringify({ theme: next }) });
        applyConfigResponse(data);
        toast(next === 'light' ? '已切换为浅色主题' : '已切换为深色主题');
      } catch (e) {
        applyTheme(prev);
        if (state.cfg) state.cfg.theme = prev;
        toast(e.message, 'error');
      } finally {
        btn.disabled = false;
      }
    });
    $('themeSelect').addEventListener('change', () => applyTheme($('themeSelect').value));
    $('menuBtn').addEventListener('click', openSidebarMobile);
    $('sidebarOverlay').addEventListener('click', closeSidebarMobile);

    $('sendBtn').addEventListener('click', () => handleComposerSend(false));
    if ($('steerBtn')) $('steerBtn').addEventListener('click', () => handleComposerSend(true));
    $('stopBtn').addEventListener('click', stopRun);
    if ($('effortSelect')) {
      $('effortSelect').addEventListener('change', () => switchReasoningEffort($('effortSelect').value));
    }

    const input = $('input');
    input.addEventListener('input', autoResize);
    input.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !e.isComposing) {
        if (e.ctrlKey || e.metaKey) {
          e.preventDefault();
          handleComposerSend(true);
        } else if (!e.shiftKey) {
          e.preventDefault();
          handleComposerSend(false);
        }
      }
    });

    // 附件：按钮选择、拖拽到输入区/消息区、粘贴图片或文件
    const fileInput = $('fileInput');
    if ($('attachBtn') && fileInput) {
      $('attachBtn').addEventListener('click', () => fileInput.click());
      fileInput.addEventListener('change', async () => {
        const files = fileInput.files;
        await addFiles(files);
        fileInput.value = '';
      });
    }
    const dropZone = $('composerWrap');
    const bindDropZone = (el) => {
      if (!el) return;
      el.addEventListener('dragover', (e) => {
        if (!e.dataTransfer) return;
        const types = Array.prototype.slice.call(e.dataTransfer.types || []);
        if (types.indexOf('Files') === -1) return;
        e.preventDefault();
        if (dropZone) dropZone.classList.add('drag-over');
      });
      el.addEventListener('dragleave', (e) => {
        if (dropZone && (!e.relatedTarget || !el.contains(e.relatedTarget))) {
          dropZone.classList.remove('drag-over');
        }
      });
      el.addEventListener('drop', (e) => {
        e.preventDefault();
        if (dropZone) dropZone.classList.remove('drag-over');
        const files = e.dataTransfer && e.dataTransfer.files;
        if (files && files.length) addFiles(files);
      });
    };
    bindDropZone(dropZone);
    bindDropZone($('messages'));
    document.addEventListener('dragend', () => { if (dropZone) dropZone.classList.remove('drag-over'); });
    document.addEventListener('paste', (e) => {
      try {
        const settingsModal = $('settingsModal');
        if (settingsModal && !settingsModal.hidden) return;
        const files = extractClipboardFiles(e.clipboardData);
        if (files.length) {
          e.preventDefault();
          addFiles(files);
        }
      } catch (_) {}
    });

    if ($('sessionSearch')) {
      $('sessionSearch').addEventListener('input', () => {
        state.sessionQuery = $('sessionSearch').value || '';
        renderSessions();
      });
      $('sessionSearch').addEventListener('keydown', (e) => {
        if (e.key === 'Escape' && e.target.value) {
          e.preventDefault();
          e.stopPropagation();
          e.target.value = '';
          state.sessionQuery = '';
          renderSessions();
        }
      });
    }

    $('modeSelect').addEventListener('change', async () => {
      const prev = state.cfg ? state.cfg.permissionMode : 'ask';
      const mode = $('modeSelect').value;
      $('modeSelect').disabled = true;
      try {
        const data = await api('/api/mode', { method: 'POST', body: JSON.stringify({ mode }) });
        applyConfigResponse(data);
        toast(`权限模式已切换为「${(MODE_INFO[mode] || {}).label || mode}」`);
      } catch (e) {
        $('modeSelect').value = prev;
        toast(e.message, 'error');
      } finally {
        $('modeSelect').disabled = state.running;
      }
    });

    // 设置弹窗
    $('settingsCloseBtn').addEventListener('click', () => closeSettings());
    $('settingsCancelBtn').addEventListener('click', () => closeSettings());
    $('settingsSaveBtn').addEventListener('click', saveSettings);
    $('testBtn').addEventListener('click', testConnection);
    $('fetchModelsBtn').addEventListener('click', () => {
      const picker = $('modelPicker');
      if (state.fetchedModels.length && picker) {
        if (picker.hidden) openModelPicker();
        else closeModelPicker();
        return;
      }
      fetchModels();
    });
    $('refreshModelsBtn').addEventListener('click', fetchModels);
    $('modelPickerCloseBtn').addEventListener('click', () => {
      closeModelPicker();
      $('modelInput').focus();
    });
    $('modelFilterInput').addEventListener('input', () => renderModelPicker($('modelFilterInput').value));
    $('modelFilterInput').addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        const first = $('modelPickerList').querySelector('.model-picker-item');
        if (first) first.click();
      } else if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        closeModelPicker();
        $('modelInput').focus();
      }
    });
    $('settingsModal').addEventListener('mousedown', (e) => {
      if (e.target === $('settingsModal')) closeSettings();
    });
    $('settingsModal').addEventListener('input', (e) => {
      const id = e.target && e.target.id;
      if (id === 'modelFilterInput') return;
      if (id === 'profileNameInput' || id === 'modelInput' || id === 'baseUrlInput' || id === 'apiKeyInput') {
        syncEditingModelCard();
        return;
      }
      updateSettingsDirty();
    });
    $('settingsModal').addEventListener('change', (e) => {
      const id = e.target && e.target.id;
      if (id === 'modelFilterInput') return;
      if (id === 'providerSelect' || id === 'apiFormatSelect') {
        syncEditingModelCard();
        return;
      }
      updateSettingsDirty();
    });
    $('toggleKeyBtn').addEventListener('click', () => {
      const k = $('apiKeyInput');
      const show = k.type === 'password';
      k.type = show ? 'text' : 'password';
      $('toggleKeyBtn').textContent = show ? '隐藏' : '显示';
    });
    ['baseUrlInput', 'apiFormatSelect', 'apiKeyInput'].forEach((id) => {
      const handler = () => {
        resetFetchedModels();
        setTestResult('', '');
      };
      $(id).addEventListener('input', handler);
      $(id).addEventListener('change', handler);
    });
    $('providerSelect').addEventListener('change', () => {
      const p = providerById($('providerSelect').value);
      if (!p) return;
      const hadKey = !!$('apiKeyInput').value.trim();
      $('apiFormatSelect').value = p.apiFormat || 'openai';
      $('baseUrlInput').value = p.baseUrl || '';
      if (p.models && p.models.length) $('modelInput').value = p.models[0];
      else $('modelInput').value = '';
      $('apiKeyInput').value = '';
      resetFetchedModels();
      updateProviderNote(p.id, hadKey);
      applyModelDefaults(true);
      setTestResult('', '');
    });

    $('modelInput').addEventListener('change', () => {
      applyModelDefaults(true);
      setTestResult('', '');
    });
    $('modelInput').addEventListener('input', () => {
      const hit = lookupModelDefaults($('providerSelect').value, $('modelInput').value);
      if (hit.known) {
        applyModelDefaults(true);
      } else {
        updateModelDefaultsHint();
      }
      setTestResult('', '');
      if ($('modelPicker') && !$('modelPicker').hidden) renderModelPicker($('modelFilterInput').value);
    });
    $('resetModelDefaultsBtn').addEventListener('click', () => {
      applyModelDefaults(true);
      updateSettingsDirty();
      toast('已恢复当前模型的默认上下文与输出配置');
    });

    // 确认弹窗
    $('confirmApproveBtn').addEventListener('click', () => answerConfirm(true));
    $('confirmDenyBtn').addEventListener('click', () => answerConfirm(false));
    $('confirmModal').addEventListener('mousedown', (e) => {
      if (e.target === $('confirmModal')) { /* 必须明确选择，不响应背景点击 */ }
    });

    document.addEventListener('keydown', (e) => {
      if (e.key !== 'Escape') return;
      if (!$('contextMenu').hidden) {
        closeContextMenu();
      } else if (!$('modelMenu').hidden) {
        closeModelMenu();
      } else if (!$('actionConfirmModal').hidden) {
        closeActionConfirm();
      } else if (!$('confirmModal').hidden) {
        answerConfirm(false);
      } else if ($('modelPicker') && !$('modelPicker').hidden) {
        closeModelPicker();
      } else if (!$('settingsModal').hidden) {
        closeSettings();
      } else {
        closeSidebarMobile();
      }
    });

    // End / Ctrl+End（焦点不在输入框时）快速回到底部
    document.addEventListener('keydown', (e) => {
      if (e.key !== 'End' || e.altKey) return;
      const target = e.target;
      const tag = target && target.tagName ? String(target.tagName).toLowerCase() : '';
      if (tag === 'input' || tag === 'textarea' || tag === 'select' || (target && target.isContentEditable)) return;
      if ($('settingsModal') && !$('settingsModal').hidden) return;
      if ($('confirmModal') && !$('confirmModal').hidden) return;
      if ($('actionConfirmModal') && !$('actionConfirmModal').hidden) return;
      const el = $('messages');
      if (!el || el.scrollHeight <= el.clientHeight + 80) return;
      e.preventDefault();
      jumpToBottom();
    });

    // 代码块复制（事件委托）
    $('messages').addEventListener('click', async (e) => {
      const btn = e.target.closest('.copy-btn');
      if (!btn) return;
      const block = btn.closest('.code-block');
      const code = block ? block.querySelector('code') : null;
      if (!code) return;
      const text = code.textContent || '';
      let copied = false;
      try {
        await navigator.clipboard.writeText(text);
        copied = true;
      } catch (_) {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        try { copied = document.execCommand('copy'); } catch (_) {}
        ta.remove();
      }
      if (copied) {
        const old = btn.textContent;
        btn.textContent = '已复制';
        setTimeout(() => { btn.textContent = old; }, 1500);
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 初始化
  // ---------------------------------------------------------------------------

  function detectLegacyLayout() {
    try {
      const probe = document.createElement('div');
      probe.style.cssText = 'position:absolute;left:-9999px;top:-9999px;display:flex;flex-direction:column;gap:10px';
      probe.innerHTML = '<div style="height:10px"></div><div style="height:10px"></div>';
      document.body.appendChild(probe);
      const supported = probe.scrollHeight >= 30;
      if (probe.parentNode) probe.parentNode.removeChild(probe);
      if (!supported) document.documentElement.classList.add('no-flex-gap');
    } catch (_) {
      document.documentElement.classList.add('no-flex-gap');
    }
  }

  async function init() {
    applyTheme(document.documentElement.dataset.theme || 'dark');
    detectLegacyLayout();
    bindEvents();
    autoResize();
    try {
      const [cfgData, provData, sessData] = await Promise.all([
        api('/api/config'),
        api('/api/providers'),
        api('/api/sessions'),
      ]);
      state.providers = provData.providers || [];
      applyConfigResponse(cfgData);
      state.sessions = sessData.sessions || [];
      renderSessions();
      if (state.meta.warning) toast('配置警告：' + state.meta.warning, 'error');
      renderMessages();
      if (state.meta.needsSetup) {
        openSettings(true);
      } else if (state.sessions.length) {
        await openSession(state.sessions[0].id);
      }
    } catch (e) {
      toast('初始化失败：' + e.message, 'error');
    }
  }

  document.addEventListener('DOMContentLoaded', init);
})();
