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
    sessionId: null,
    sessionTitle: '',
    messages: [],
    running: false,
    abort: null,
    live: null,
    pendingConfirm: null,
    fetchedModels: [],
    renderTimer: null,
    lastRunError: null,
    settingsAutoOpened: false,
    settingsModels: [],
    settingsEditingId: null,
    activeModelId: null,
    actionConfirmHandler: null,
  };

  const DEFAULT_MODEL_LIMITS = { contextWindow: 128000, maxOutputTokens: 8192 };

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

  function scrollToBottom(force) {
    const el = $('messages');
    if (!el) return;
    const near = el.scrollHeight - el.scrollTop - el.clientHeight < 160;
    if (force || near) el.scrollTop = el.scrollHeight;
  }

  function appendUserBubble(text, opts) {
    opts = opts || {};
    removeEmptyState();
    const row = document.createElement('div');
    row.className = 'msg user';
    if (typeof opts.index === 'number') row.dataset.index = String(opts.index);
    const wrap = document.createElement('div');
    wrap.className = 'user-msg-wrap';
    const bubble = document.createElement('div');
    bubble.className = 'bubble';
    bubble.textContent = text;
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
    hint.textContent = 'Ctrl+Enter 发送 · Esc 取消';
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
      if (bubble) bubble.hidden = false;
      if (actions) actions.hidden = false;
    };
    const submit = () => {
      const text = ta.value.trim();
      if (!text) {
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

  function appendAssistantFromMessage(m, toolResults) {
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
    row.append(avatar, main);
    $('messages').appendChild(row);
    scrollToBottom();
    return row;
  }

  function renderMessages() {
    const container = $('messages');
    container.innerHTML = '';
    if (!state.messages.length) {
      container.appendChild(buildEmptyState());
      return;
    }
    const toolResults = {};
    for (const m of state.messages) {
      if (m.role === 'tool') toolResults[m.tool_call_id] = m;
    }
    for (let mi = 0; mi < state.messages.length; mi++) {
      const m = state.messages[mi];
      if (m.role === 'user') appendUserBubble(m.content, { index: mi });
      else if (m.role === 'assistant') appendAssistantFromMessage(m, toolResults);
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
    $('messages').appendChild(row);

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

  function handleEvent(ev) {
    switch (ev.type) {
      case 'session':
        state.sessionId = ev.sessionId;
        if (ev.title) state.sessionTitle = ev.title;
        $('chatTitle').textContent = state.sessionTitle || '新对话';
        break;
      case 'status': {
        // 新一轮开始：如果上一个气泡已完成（finalized），隐藏其状态行并新建一个气泡；旧气泡保留在页面上
        if (state.live && state.live.finalized) {
          state.live.status.hidden = true;
          state.live = null;
        }
        const live = ensureLive();
        live.status.hidden = false;
        live.statusText.textContent = ev.text || '处理中…';
        break;
      }
      case 'delta': {
        const live = ensureLive();
        live.rawContent += ev.text || '';
        scheduleLiveRender(live);
        break;
      }
      case 'reasoning': {
        const live = ensureLive();
        live.rawReasoning += ev.text || '';
        if (reasoningMode() !== 'hidden') live.reasoning.hidden = false;
        scheduleLiveRender(live);
        break;
      }
      case 'assistant_done':
        liveAssistantDone(ev.message || {});
        break;
      case 'tool_start': {
        const live = state.live;
        if (!live) break;
        const h = live.toolsMap.get(ev.toolCallId);
        if (h && !h.done) h.setStatus('running', '执行中…');
        live.status.hidden = false;
        live.statusText.textContent = '正在执行工具…';
        break;
      }
      case 'confirm_request':
        openConfirm(ev);
        break;
      case 'confirm_resolved': {
        if (state.pendingConfirm && state.pendingConfirm.confirmId === ev.confirmId) closeConfirm();
        const live = state.live;
        if (live) {
          const h = live.toolsMap.get(ev.toolCallId);
          if (h && !h.done) {
            if (ev.approved) h.setStatus('running', '执行中…');
            else h.setStatus('denied', '已拒绝');
          }
        }
        break;
      }
      case 'tool_result': {
        const live = state.live;
        if (live) {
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
          live.statusText.textContent = '等待模型继续分析…';
        }
        if (ev.tool === 'write_report' && ev.ok) toast('诊断报告已保存到 U 盘');
        scrollToBottom();
        break;
      }
      case 'error':
        state.lastRunError = ev.error || '未知错误';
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
  function readSSEByXHR(payload, onEvent) {
    return new Promise((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      state.abort = { abort: () => { try { xhr.abort(); } catch (_) {} } };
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

  function renderSessions() {
    const list = $('sessionList');
    list.innerHTML = '';
    if (!state.sessions.length) {
      const empty = document.createElement('div');
      empty.className = 'session-empty';
      empty.textContent = '还没有历史会话。发出第一条排查指令后，对话会自动保存到 U 盘。';
      list.appendChild(empty);
      return;
    }
    for (const s of state.sessions) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'session-item' + (s.id === state.sessionId ? ' active' : '');
      btn.dataset.id = s.id;
      btn.title = (s.title || '') + '\n右键可重命名或删除';
      btn.innerHTML = `
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a8.5 8.5 0 0 1-8.5 8.5c-1.5 0-2.9-.4-4.1-1L3 21l1.5-5.2A8.5 8.5 0 1 1 21 12Z"/></svg>
        <span class="session-item-text">
          <span class="session-item-title"></span>
          <span class="session-item-time"></span>
        </span>`;
      btn.querySelector('.session-item-title').textContent = s.title || '历史对话';
      btn.querySelector('.session-item-time').textContent = `${formatSessionTime(s.updatedAt || s.createdAt)} · ${s.messageCount || 0} 条`;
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
    if (state.running) {
      toast('任务执行中，请先等待完成或点击“停止”');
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
          if (state.sessionId === s.id) {
            state.sessionId = null;
            state.sessionTitle = '';
            state.messages = [];
            state.live = null;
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

  async function openSession(id) {
    if (state.running) {
      toast('任务执行中，请先等待完成或点击“停止”');
      return;
    }
    try {
      const data = await api('/api/sessions/' + encodeURIComponent(id));
      const s = data.session;
      state.sessionId = s.id;
      state.sessionTitle = s.title || '';
      state.messages = s.messages || [];
      $('chatTitle').textContent = state.sessionTitle || '历史对话';
      renderMessages();
      renderSessions();
      closeSidebarMobile();
    } catch (e) {
      toast('加载会话失败：' + e.message, 'error');
    }
  }

  async function reloadCurrentSession() {
    if (!state.sessionId) return;
    try {
      const data = await api('/api/sessions/' + encodeURIComponent(state.sessionId));
      const s = data.session;
      state.sessionTitle = s.title || state.sessionTitle;
      state.messages = s.messages || [];
      $('chatTitle').textContent = state.sessionTitle || '历史对话';
      renderMessages();
    } catch (_) {}
  }

  function newChat() {
    if (state.running) {
      toast('任务执行中，请先等待完成或点击“停止”');
      return;
    }
    state.sessionId = null;
    state.sessionTitle = '';
    state.messages = [];
    state.live = null;
    $('chatTitle').textContent = '新对话';
    renderMessages();
    renderSessions();
    closeSidebarMobile();
    $('input').focus();
  }

  // ---------------------------------------------------------------------------
  // 发送与停止
  // ---------------------------------------------------------------------------

  async function sendMessage(rawText, opts) {
    opts = opts || {};
    const text = String(rawText || '').trim();
    if (!text || state.running) return;
    if (!state.cfg || !state.meta || state.meta.needsSetup) {
      openSettings(true);
      toast('请先填写 API 地址和 API Key');
      return;
    }
    const editIndex = (typeof opts.editIndex === 'number') ? opts.editIndex : null;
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
      state.messages = state.messages.slice(0, editIndex);
      renderMessages();
    }
    removeEmptyState();
    state.running = true;
    state.lastRunError = null;
    state.live = null;
    setRunningUI(true);

    const userIndex = editIndex !== null ? editIndex : state.messages.length;
    appendUserBubble(text, { index: userIndex });
    state.messages.push({ role: 'user', content: text, ts: Date.now() });
    $('input').value = '';
    autoResize();
    scrollToBottom(true);

    const payload = { sessionId: state.sessionId, message: text };
    if (editIndex !== null) payload.editIndex = editIndex;
    const canFetchStream = typeof fetch === 'function'
      && typeof ReadableStream === 'function'
      && typeof TextDecoder === 'function';
    const ctrl = (typeof AbortController !== 'undefined') ? new AbortController() : null;
    state.abort = ctrl;

    try {
      if (!canFetchStream) {
        await readSSEByXHR(payload, handleEvent);
      } else {
        const opts = {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload),
        };
        if (ctrl) opts.signal = ctrl.signal;
        const res = await fetch('/api/chat', opts);
        if (!res.ok) {
          let msg = `请求失败（HTTP ${res.status}）`;
          try {
            const data = await res.json();
            if (data && data.error) msg = data.error;
          } catch (_) {}
          throw new Error(msg);
        }
        if (res.body && typeof res.body.getReader === 'function') {
          await readSSE(res.body, handleEvent);
        } else {
          const all = await res.text();
          let rest = all;
          let sep;
          while ((sep = rest.indexOf('\n\n')) !== -1) {
            const raw = rest.slice(0, sep);
            rest = rest.slice(sep + 2);
            emitSSEBlock(raw, handleEvent);
          }
        }
      }
    } catch (e) {
      if (e && e.name === 'AbortError') {
        toast('已停止当前任务');
      } else {
        state.lastRunError = (e && e.message) ? e.message : String(e);
        toast('请求出错：' + state.lastRunError, 'error');
      }
    } finally {
      if (state.renderTimer) {
        clearTimeout(state.renderTimer);
        state.renderTimer = null;
      }
      state.running = false;
      state.abort = null;
      state.live = null;
      setRunningUI(false);
      if (state.pendingConfirm) closeConfirm();
      const err = state.lastRunError;
      state.lastRunError = null;
      if (state.sessionId) {
        await reloadCurrentSession();
      }
      if (err) appendErrorBubble(err);
      await refreshSessions();
      const cur = state.sessions.find((s) => s.id === state.sessionId);
      if (cur && cur.title && cur.title !== state.sessionTitle) {
        state.sessionTitle = cur.title;
        $('chatTitle').textContent = cur.title;
      }
      renderSessions();
    }
  }

  function stopRun() {
    api('/api/stop', { method: 'POST', body: '{}' }).catch(() => {});
    if (state.abort) {
      try { state.abort.abort(); } catch (_) {}
    }
  }

  function setRunningUI(running) {
    $('sendBtn').hidden = running;
    $('stopBtn').hidden = !running;
    $('modeSelect').disabled = running;
    $('newChatBtn').disabled = running;
    $('sidebar').classList.toggle('is-running', running);
    const input = $('input');
    input.placeholder = running
      ? '任务执行中… 可点击“停止”中止'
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
      if (selected) note.appendChild(document.createTextNode('（已清空上方的 Key，请填写该服务商的 Key）'));
    }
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
    state.fetchedModels = [];
    setModelList(providerModels(providerId));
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
      if (m.id === state.activeModelId) {
        const badge = document.createElement('span');
        badge.className = 'model-card-active';
        badge.textContent = '使用中';
        head.appendChild(badge);
      }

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
      useBtn.disabled = m.id === state.activeModelId;
      useBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        commitSettingsFormToModel();
        state.activeModelId = m.id;
        renderModelCards();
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
      actions.append(useBtn, delBtn);

      card.append(head, sub, url, actions);
      card.addEventListener('click', () => {
        if (m.id === state.settingsEditingId) return;
        switchToSettingsModel(m.id);
      });
      box.appendChild(card);
    }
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
    loadSettingsModelToForm(state.activeModelId);
    renderModelCards();
    $('setupHint').hidden = !firstRun;
    $('settingsMeta').textContent = state.meta
      ? `配置保存在 ${state.meta.configPath} · 版本 v${state.meta.version}（${state.meta.platform}）`
      : '';
    $('settingsModal').hidden = false;
    setTimeout(() => $('modelInput').focus(), 40);
  }

  function closeSettings() {
    $('settingsModal').hidden = true;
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
      closeSettings();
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
    btn.disabled = true;
    const old = btn.textContent;
    btn.textContent = '拉取中…';
    try {
      const data = await api('/api/models', { method: 'POST', body: JSON.stringify(cfg) });
      if (data && data.ok && data.models && data.models.length) {
        state.fetchedModels = data.models;
        const providerId = $('providerSelect').value;
        setModelList(providerModels(providerId).concat(state.fetchedModels));
        toast(`已获取 ${data.models.length} 个模型，可在“模型名称”中输入筛选`);
      } else {
        toast('拉取失败：' + ((data && data.error) || '接口未返回模型'), 'error');
      }
    } catch (e) {
      toast('拉取失败：' + e.message, 'error');
    } finally {
      btn.disabled = false;
      btn.textContent = old;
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
    if (state.running) {
      toast('任务执行中，请先等待完成或点击“停止”后再切换模型');
      return;
    }
    try {
      const data = await api('/api/active-model', { method: 'POST', body: JSON.stringify({ id: id }) });
      applyConfigResponse(data);
      const active = activeModelProfile();
      toast('已切换模型：' + profileDisplayName(active));
    } catch (e) {
      toast(e.message, 'error');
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
    });
    $('messages').addEventListener('scroll', closeContextMenu);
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

    $('sendBtn').addEventListener('click', () => sendMessage($('input').value));
    $('stopBtn').addEventListener('click', stopRun);

    const input = $('input');
    input.addEventListener('input', autoResize);
    input.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        sendMessage(input.value);
      }
    });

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
    $('settingsCloseBtn').addEventListener('click', closeSettings);
    $('settingsCancelBtn').addEventListener('click', closeSettings);
    $('settingsSaveBtn').addEventListener('click', saveSettings);
    $('testBtn').addEventListener('click', testConnection);
    $('fetchModelsBtn').addEventListener('click', fetchModels);
    $('settingsModal').addEventListener('mousedown', (e) => {
      if (e.target === $('settingsModal')) closeSettings();
    });
    $('toggleKeyBtn').addEventListener('click', () => {
      const k = $('apiKeyInput');
      const show = k.type === 'password';
      k.type = show ? 'text' : 'password';
      $('toggleKeyBtn').textContent = show ? '隐藏' : '显示';
    });
    $('providerSelect').addEventListener('change', () => {
      const p = providerById($('providerSelect').value);
      if (!p) return;
      $('apiFormatSelect').value = p.apiFormat || 'openai';
      $('baseUrlInput').value = p.baseUrl || '';
      const models = p.models || [];
      if (models.length) $('modelInput').value = models[0];
      else $('modelInput').value = '';
      $('apiKeyInput').value = '';
      state.fetchedModels = [];
      setModelList(models);
      updateProviderNote(p.id, p.id !== 'custom');
      applyModelDefaults(true);
      setTestResult('', '');
    });

    $('modelInput').addEventListener('change', () => applyModelDefaults(true));
    $('modelInput').addEventListener('input', () => {
      const hit = lookupModelDefaults($('providerSelect').value, $('modelInput').value);
      if (hit.known) {
        applyModelDefaults(true);
      } else {
        updateModelDefaultsHint();
      }
    });
    $('resetModelDefaultsBtn').addEventListener('click', () => {
      applyModelDefaults(true);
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
      } else if (!$('settingsModal').hidden) {
        closeSettings();
      } else {
        closeSidebarMobile();
      }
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
