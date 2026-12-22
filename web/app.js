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
  };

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

  function appendUserBubble(text) {
    removeEmptyState();
    const row = document.createElement('div');
    row.className = 'msg user';
    const bubble = document.createElement('div');
    bubble.className = 'bubble';
    bubble.textContent = text;
    row.appendChild(bubble);
    $('messages').appendChild(row);
    scrollToBottom(true);
  }

  function buildReasoningBlock(text) {
    const details = document.createElement('details');
    details.className = 'reasoning';
    const summary = document.createElement('summary');
    summary.textContent = '思考过程';
    const body = document.createElement('div');
    body.className = 'reasoning-text';
    body.textContent = text;
    details.append(summary, body);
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

    if (m.reasoning) main.appendChild(buildReasoningBlock(m.reasoning));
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
    for (const m of state.messages) {
      if (m.role === 'user') appendUserBubble(m.content);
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

    const reasoning = document.createElement('details');
    reasoning.className = 'reasoning';
    reasoning.hidden = true;
    const rSummary = document.createElement('summary');
    rSummary.textContent = '思考过程';
    const rText = document.createElement('div');
    rText.className = 'reasoning-text';
    reasoning.append(rSummary, rText);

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
      if (lv.rawReasoning) {
        lv.reasoning.hidden = false;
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
      live.reasoning.hidden = false;
      live.rText.textContent = msg.reasoning;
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
        live.reasoning.hidden = false;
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
      btn.title = s.title || '';
      btn.innerHTML = `
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a8.5 8.5 0 0 1-8.5 8.5c-1.5 0-2.9-.4-4.1-1L3 21l1.5-5.2A8.5 8.5 0 1 1 21 12Z"/></svg>
        <span class="session-item-text">
          <span class="session-item-title"></span>
          <span class="session-item-time"></span>
        </span>`;
      btn.querySelector('.session-item-title').textContent = s.title || '历史对话';
      btn.querySelector('.session-item-time').textContent = `${formatSessionTime(s.updatedAt || s.createdAt)} · ${s.messageCount || 0} 条`;
      btn.addEventListener('click', () => openSession(s.id));
      list.appendChild(btn);
    }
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

  async function sendMessage(rawText) {
    const text = String(rawText || '').trim();
    if (!text || state.running) return;
    if (!state.cfg || !state.meta || state.meta.needsSetup) {
      openSettings(true);
      toast('请先填写 API 地址和 API Key');
      return;
    }
    removeEmptyState();
    state.running = true;
    state.lastRunError = null;
    state.live = null;
    setRunningUI(true);

    appendUserBubble(text);
    state.messages.push({ role: 'user', content: text, ts: Date.now() });
    $('input').value = '';
    autoResize();
    scrollToBottom(true);

    const payload = { sessionId: state.sessionId, message: text };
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

  function openSettings(firstRun) {
    const cfg = state.cfg || {};
    if (!$('providerSelect').options.length) populateProviderSelect();
    $('themeSelect').value = normalizeTheme(cfg.theme);
    const providerId = state.providers.some((p) => p.id === cfg.provider) ? cfg.provider : 'custom';
    $('providerSelect').value = providerId;
    $('apiFormatSelect').value = cfg.apiFormat || 'openai';
    $('baseUrlInput').value = cfg.baseUrl || '';
    $('apiKeyInput').value = cfg.apiKey || '';
    $('apiKeyInput').type = 'password';
    $('toggleKeyBtn').textContent = '显示';
    $('modelInput').value = cfg.model || '';
    $('proxyInput').value = cfg.proxy || '';
    $('skipTlsInput').checked = !!cfg.skipTlsVerify;
    $('requestTimeoutInput').value = cfg.requestTimeoutSec || 180;
    $('shellTimeoutInput').value = cfg.shellTimeoutSec || 60;
    $('maxRoundsInput').value = cfg.maxToolRounds || 25;
    $('maxOutputInput').value = cfg.maxOutputChars || 16000;
    $('contextBudgetInput').value = cfg.contextCharBudget || 100000;
    $('maxTokensInput').value = cfg.maxTokens || 8192;
    state.fetchedModels = [];
    setModelList(providerModels(providerId));
    updateProviderNote(providerId, false);
    setTestResult('', '');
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

  function collectFormConfig() {
    const base = state.cfg || {};
    return {
      ...base,
      provider: $('providerSelect').value,
      apiFormat: $('apiFormatSelect').value,
      baseUrl: $('baseUrlInput').value.trim(),
      model: $('modelInput').value.trim(),
      apiKey: $('apiKeyInput').value.trim(),
      theme: $('themeSelect').value,
      proxy: $('proxyInput').value.trim(),
      skipTlsVerify: $('skipTlsInput').checked,
      requestTimeoutSec: numVal('requestTimeoutInput', 180),
      shellTimeoutSec: numVal('shellTimeoutInput', 60),
      maxToolRounds: numVal('maxRoundsInput', 25),
      maxOutputChars: numVal('maxOutputInput', 16000),
      contextCharBudget: numVal('contextBudgetInput', 100000),
      maxTokens: numVal('maxTokensInput', 8192),
    };
  }

  async function saveSettings() {
    const cfg = collectFormConfig();
    if (!cfg.baseUrl) { toast('请填写 API 地址', 'error'); $('baseUrlInput').focus(); return; }
    if (!cfg.model) { toast('请填写模型名称', 'error'); $('modelInput').focus(); return; }
    const btn = $('settingsSaveBtn');
    btn.disabled = true;
    try {
      const data = await api('/api/config', { method: 'POST', body: JSON.stringify(cfg) });
      applyConfigResponse(data);
      closeSettings();
      if (!state.sessionId && !state.messages.length) renderMessages();
      toast('设置已保存');
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      btn.disabled = false;
    }
  }

  async function testConnection() {
    const cfg = collectFormConfig();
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
    const cfg = collectFormConfig();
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

  function applyConfigResponse(data) {
    if (!data) return;
    state.cfg = data.config;
    state.meta = data.meta;
    const cfg = state.cfg;
    applyTheme(cfg.theme);
    const provider = providerById(cfg.provider);
    const badge = $('modelBadge');
    const badgeText = $('modelBadgeText');
    if (state.meta && state.meta.needsSetup) {
      badge.classList.add('unconfigured');
      badgeText.textContent = '未配置 · 点击设置';
      badge.title = '尚未完成接口配置，点击打开设置';
    } else {
      badge.classList.remove('unconfigured');
      const pname = provider ? provider.name : (cfg.provider || '自定义');
      badgeText.textContent = `${pname} · ${cfg.model}`;
      badge.title = `API 格式：${cfg.apiFormat} · ${cfg.baseUrl}（点击修改）`;
    }
    if ($('modeSelect')) $('modeSelect').value = cfg.permissionMode;
    updateModeBanner();
    const home = state.meta ? state.meta.home : '';
    $('storageInfo').textContent = home ? `数据目录：${home}` : '';
    $('storageInfo').title = state.meta ? `配置：${state.meta.configPath}\n数据：${state.meta.dataDir}` : '';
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
    $('modelBadge').addEventListener('click', () => openSettings(false));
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
      setTestResult('', '');
    });

    // 确认弹窗
    $('confirmApproveBtn').addEventListener('click', () => answerConfirm(true));
    $('confirmDenyBtn').addEventListener('click', () => answerConfirm(false));
    $('confirmModal').addEventListener('mousedown', (e) => {
      if (e.target === $('confirmModal')) { /* 必须明确选择，不响应背景点击 */ }
    });

    document.addEventListener('keydown', (e) => {
      if (e.key !== 'Escape') return;
      if (!$('confirmModal').hidden) {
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
