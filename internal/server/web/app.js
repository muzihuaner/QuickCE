/* QuickCE 前端逻辑 —— ITDOG 风格多节点拨测工具箱 */
const $ = (id) => document.getElementById(id);
const API = '/api/v1';

// 各工具定义：标题、说明、目标占位符、示例、高级字段、表头
const TOOLS = {
  ping: {
    title: 'Ping 测试', desc: '从多个节点发起 ICMP 探测，对比各线路的延迟与丢包情况',
    ph: '输入域名或 IP，如 example.com', sample: 'www.baidu.com', runLabel: '开始 Ping',
    adv: [['count','发包次数','number',4], ['timeout_ms','单次超时(ms)','number',2000]],
    cols: ['检测节点','响应IP','丢包率','发包','最新','最快','最慢','平均','质量','详情']
  },
  tcp: {
    title: 'TCP 端口检测', desc: '测试 TCP 端口连通性与握手耗时，禁 Ping 的站点也能检测',
    ph: '输入域名或 IP:端口，如 example.com:443', sample: 'www.baidu.com:443', runLabel: '开始检测',
    adv: [['port','默认端口','number',80], ['timeout_ms','超时(ms)','number',3000]],
    cols: ['检测节点','目标地址','端口','连通性','握手耗时','本地地址','详情']
  },
  http: {
    title: 'HTTP 网站测速', desc: '多节点发起 HTTP 请求，分析解析、连接、状态码与响应头',
    ph: '输入网址，如 https://example.com', sample: 'https://www.baidu.com', runLabel: '开始测速',
    adv: [['method','请求方法','select:GET,HEAD,POST,PUT'], ['timeout_ms','超时(ms)','number',5000]],
    cols: ['检测节点','状态码','首字节','总耗时','Server','内容类型','详情']
  },
  traceroute: {
    title: '路由追踪', desc: '追踪从各节点到目标的路径，定位网络瓶颈与异常跳点',
    ph: '输入域名或 IP，如 1.1.1.1', sample: '1.1.1.1', runLabel: '开始追踪',
    adv: [['max_hops','最大跳数','number',30], ['timeout_ms','每跳超时(ms)','number',2000]],
    cols: ['检测节点','目标IP','跳数','是否到达','路径（每跳 IP）','详情']
  },
  dns: {
    title: 'DNS 记录查询', desc: '从多个节点查询 DNS 记录，验证解析一致性与生效情况',
    ph: '输入域名，如 example.com', sample: 'www.baidu.com', runLabel: '开始查询',
    adv: [['dns_type','记录类型','select:A,AAAA,MX,CNAME,TXT,NS'], ['timeout_ms','超时(ms)','number',3000]],
    cols: ['检测节点','域名','记录类型','记录数','解析结果','详情']
  },
  ip: {
    title: 'IP 查询', desc: '查询各节点的出口 IP 与归属地信息（基于 IP.sb）',
    ph: '留空查询各节点出口 IP，或输入 IP 查询归属', sample: '', runLabel: '开始查询',
    adv: [['timeout_ms','超时(ms)','number',8000]],
    cols: ['检测节点','出口IP','国家','地区','城市','运营商','详情']
  },
  batch: {
    title: '批量测试', desc: '同时对多个目标发起探测，一次性对比所有目标的检测结果',
    ph: '每行一个目标，如 www.baidu.com\n1.1.1.1\nhttps://example.com', sample: '', runLabel: '开始批量测试',
    adv: [['type','探测类型','select:ping,tcp,http,dns'], ['timeout_ms','超时(ms)','number',3000]],
    cols: ['序号','目标','成功节点','失败节点','平均耗时','操作']
  }
};

let state = {
  tool: 'ping',
  agents: [],
  isp: '',
  currentBatch: null,
  pollTimers: {}, // batchID -> 轮询定时器，每个批次独立，避免多目标互相覆盖
  batchResults: {}, // batchID -> batch 数据，用于批量页
  localnet: {info: null, candidates: []} // 本地网络页最近一次检测结果
};

function toast(msg, err) {
  const t = $('toast');
  t.textContent = msg;
  t.className = 'toast show' + (err ? ' err' : '');
  clearTimeout(t._t);
  t._t = setTimeout(() => t.classList.remove('show'), 3000);
}

async function api(path, opts) {
  const r = await fetch(API + path, opts);
  const j = await r.json();
  if (!r.ok) throw new Error(j.error || ('HTTP ' + r.status));
  return j;
}

function esc(s) {
  if (s === undefined || s === null) return '';
  return String(s).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
}

function fmtTime(ts) {
  if (!ts) return '-';
  const d = new Date(ts);
  return d.toLocaleString('zh-CN', {hour12: false});
}

// 初始化
function init() {
  document.querySelectorAll('#nav a').forEach(a => {
    a.addEventListener('click', () => switchTool(a.dataset.tool));
  });
  $('clearTarget').addEventListener('click', () => { $('target').value = ''; $('target').focus(); });
  $('btnRandom').addEventListener('click', () => {
    const t = TOOLS[state.tool];
    if (t.sample) { $('target').value = t.sample; toast('已填入示例目标'); }
    else toast('该工具无需示例，留空即可', true);
  });
  $('btnRun').addEventListener('click', runProbe);
  $('advToggle').addEventListener('click', () => {
    const box = $('advFields');
    const open = box.style.display === 'none';
    box.style.display = open ? 'flex' : 'none';
    $('advToggle').textContent = open ? '⚙ 高级选项 ▾' : '⚙ 高级选项 ▸';
  });
  $('drawerClose').addEventListener('click', closeDrawer);
  $('drawerMask').addEventListener('click', closeDrawer);
  $('lnRefresh').addEventListener('click', loadLocalNet);

  loadAgents();
  loadVersion();
  setInterval(loadAgents, 15000);
  switchTool('ping');
}

async function loadVersion() {
  try { const j = await api('/health'); $('version').textContent = 'v' + j.version; } catch (e) {}
}

async function loadAgents() {
  try {
    const j = await api('/agents');
    state.agents = j.agents || [];
    const online = state.agents.filter(a => a.status === 'online').length;
    $('agentCount').textContent = online;
    $('statusDot').className = 'status-dot' + (online ? '' : ' off');
    renderFilters();
    if (state.tool === 'agents') renderAgents();
  } catch (e) {}
}

// 切换工具
function switchTool(tool) {
  state.tool = tool;
  state.currentBatch = null;
  document.querySelectorAll('#nav a').forEach(a => a.classList.toggle('active', a.dataset.tool === tool));
  const isSpecial = (tool === 'history' || tool === 'agents' || tool === 'localnet');

  $('queryPanel').style.display = isSpecial ? 'none' : 'block';
  $('historyPage').style.display = tool === 'history' ? 'block' : 'none';
  $('agentsPage').style.display = tool === 'agents' ? 'block' : 'none';
  $('localnetPage').style.display = tool === 'localnet' ? 'block' : 'none';
  $('resultCard').style.display = 'none';
  $('summaries').style.display = 'none';

  if (isSpecial) {
    const meta = {
      history: ['历史记录', '查看所有批量拨测记录与结果'],
      agents: ['节点管理', '查看探测节点状态、标签与执行情况'],
      localnet: ['本地网络', '查看本机公网 IP、归属地、内网地址与浏览器网络环境'],
    }[tool];
    $('toolTitle').textContent = meta[0];
    $('toolDesc').textContent = meta[1];
    if (tool === 'history') loadHistory();
    else if (tool === 'agents') renderAgents();
    else loadLocalNet();
    return;
  }

  const t = TOOLS[tool];
  $('toolTitle').textContent = t.title;
  $('toolDesc').textContent = t.desc;
  setTargetBox(tool, t.ph);
  $('runLabel').textContent = t.runLabel;
  renderAdv();
  renderFilters();
  // 从其他页面切回批量测试时，恢复已有的批量结果
  if (tool === 'batch' && Object.keys(state.batchResults).length) renderBatchTable();
}

// 批量工具用多行 textarea，其余用单行 input
function setTargetBox(tool, ph) {
  const box = $('targetBox');
  const isBatch = tool === 'batch';
  const cur = $('target');
  const val = cur ? cur.value : '';
  const el = document.createElement(isBatch ? 'textarea' : 'input');
  el.id = 'target';
  if (!isBatch) el.type = 'text';
  el.placeholder = ph;
  el.value = isBatch ? '' : val;
  box.insertBefore(el, $('clearTarget'));
  if (cur) cur.remove();
}

// 渲染高级选项字段
function renderAdv() {
  const fields = (TOOLS[state.tool].adv || []);
  $('advFields').innerHTML = fields.map(([name, label, spec, def]) => {
    let ctrl;
    if (spec.startsWith('select:')) {
      const opts = spec.slice(7).split(',');
      ctrl = `<select data-opt="${name}">${opts.map(o => `<option>${o}</option>`).join('')}</select>`;
    } else {
      ctrl = `<input type="${spec}" data-opt="${name}" value="${def || ''}">`;
    }
    return `<div class="opt"><label>${label}</label>${ctrl}</div>`;
  }).join('');
}

// 渲染节点筛选 chips（按 isp 标签分组）
function renderFilters() {
  const box = $('filters');
  box.innerHTML = '<span class="lbl">检测节点：</span>';
  const isps = {};
  state.agents.filter(a => a.status === 'online').forEach(a => {
    const k = (a.labels && a.labels.isp) || '其他';
    isps[k] = (isps[k] || 0) + 1;
  });
  const mk = (isp, cnt) => {
    const active = state.isp === isp;
    return `<span class="chip ${active ? 'active' : ''}" data-isp="${esc(isp)}">${esc(isp)}<span class="cnt">${cnt}</span></span>`;
  };
  box.insertAdjacentHTML('beforeend', mk('', state.agents.filter(a=>a.status==='online').length));
  Object.keys(isps).forEach(k => box.insertAdjacentHTML('beforeend', mk(k, isps[k])));
  box.querySelectorAll('.chip').forEach(c => c.addEventListener('click', () => {
    state.isp = c.dataset.isp;
    renderFilters();
    if (state.currentBatch) renderBatchResult(state.currentBatch);
  }));
}

// 收集表单 -> BatchRequest
function buildRequest() {
  const tool = state.tool;
  const target = $('target').value.trim();
  const options = {};
  $('advFields').querySelectorAll('[data-opt]').forEach(el => {
    const v = el.value;
    const name = el.dataset.opt;
    if (el.tagName === 'SELECT') options[name] = v;
    else if (v !== '' && !isNaN(Number(v))) options[name] = Number(v);
  });

  if (tool === 'batch') {
    const targets = target.split('\n').map(s => s.trim()).filter(Boolean);
    if (!targets.length) throw new Error('请输入至少一个目标');
    return { targets, type: options.type || 'ping', options, isp: state.isp };
  }
  if (tool !== 'ip' && !target) throw new Error('请输入目标地址');
  return { type: tool, target, options, isp: state.isp, labels: state.isp ? {isp: state.isp} : undefined };
}

// 发起探测
async function runProbe() {
  let req;
  try { req = buildRequest(); } catch (e) { toast(e.message, true); return; }

  stopAllPolls();
  const btn = $('btnRun');
  btn.disabled = true;
  $('runLabel').innerHTML = '<span class="spin"></span>检测中...';

  try {
    if (state.tool === 'batch') {
      await runBatch(req);
    } else {
      const body = { type: req.type, target: req.target, options: req.options, labels: req.labels };
      const j = await api('/batch', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(body)});
      toast(`已派发到 ${j.batch.node_count} 个节点`);
      pollBatch(j.batch.id);
    }
  } catch (e) {
    toast('提交失败: ' + e.message, true);
    btn.disabled = false;
    $('runLabel').textContent = TOOLS[state.tool].runLabel;
  }
}

// 批量测试：为每个目标创建一个 batch
async function runBatch(req) {
  stopAllPolls();
  state.batchResults = {};
  const total = req.targets.length;
  const jobs = req.targets.map((target, idx) => {
    const body = { type: req.type, target, options: req.options, labels: req.isp ? {isp: req.isp} : undefined };
    return api('/batch', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(body)})
      .then(j => { state.batchResults[j.batch.id] = {target, idx, batch: j.batch}; return j.batch.id; })
      .catch(e => { state.batchResults['err_' + idx] = {target, idx, error: e.message}; return null; });
  });
  const ids = await Promise.all(jobs);
  toast(`已提交 ${total} 个目标的批量测试`);
  renderBatchTable();
  ids.filter(Boolean).forEach(id => pollBatch(id));
  const btn = $('btnRun');
  btn.disabled = false;
  $('runLabel').textContent = TOOLS.batch.runLabel;
}

// 停止某个批次的轮询
function stopPoll(batchId) {
  clearInterval(state.pollTimers[batchId]);
  delete state.pollTimers[batchId];
}

// 停止所有轮询
function stopAllPolls() {
  Object.keys(state.pollTimers).forEach(stopPoll);
}

// 轮询批次结果（每个批次独立定时器，多目标之间互不影响）
function pollBatch(batchId) {
  stopPoll(batchId);
  let ticks = 0;
  const poll = async () => {
    try {
      const j = await api('/batch/' + batchId);
      const batch = j.batch;

      if (state.batchResults[batchId]) {
        // 批量页的目标：实时更新对应条目
        state.batchResults[batchId].batch = batch;
        if (state.tool === 'batch') {
          renderBatchTable();
        } else if (batch.request.type === state.tool) {
          // 从批量页点进某个目标后，继续刷新其单节点结果表
          state.currentBatch = batch;
          renderBatchResult(batch);
        }
      } else if (state.tool !== 'batch' && batch.request.type === state.tool) {
        // 单工具页：仅当批次类型与当前工具一致时才渲染，避免切页后串数据
        state.currentBatch = batch;
        renderBatchResult(batch);
      }

      if (batch.status === 'completed') {
        stopPoll(batchId);
        if (state.tool !== 'batch') {
          $('btnRun').disabled = false;
          $('runLabel').textContent = TOOLS[state.tool] ? TOOLS[state.tool].runLabel : '开始';
        }
        loadAgents();
      } else if (++ticks > 120) {
        stopPoll(batchId);
        if (state.tool !== 'batch') {
          $('btnRun').disabled = false;
          $('runLabel').textContent = TOOLS[state.tool] ? TOOLS[state.tool].runLabel : '开始';
        }
        toast('检测超时，请稍后查看历史记录', true);
      }
    } catch (e) {
      stopPoll(batchId);
      if (state.tool !== 'batch') {
        $('btnRun').disabled = false;
      }
      toast('轮询失败: ' + e.message, true);
    }
  };
  poll();
  state.pollTimers[batchId] = setInterval(poll, 1200);
}

// 渲染单工具的多节点结果表
function renderBatchResult(batch) {
  const tool = state.tool;
  const t = TOOLS[tool];
  const tasks = batch.tasks || [];
  $('resultCard').style.display = 'block';
  $('resultTitle').textContent = t.title + ' · 结果';
  $('resultMeta').textContent = `目标 ${batch.request.target || '本机出口IP'} · ${tasks.length} 个节点 · ${fmtTime(batch.created_at)}`;
  $('resultStatus').innerHTML = batch.status === 'completed'
    ? '<span class="badge completed">已完成</span>'
    : '<span class="badge running"><span class="spin"></span>检测中</span>';

  // 摘要
  const doneTasks = tasks.filter(x => x.result);
  const okCount = doneTasks.filter(x => x.result.success).length;
  let avgMs = 0, lossSum = 0, lossN = 0;
  doneTasks.forEach(x => {
    avgMs += (x.result.duration_ms || 0);
    if (x.result.data && typeof x.result.data.packet_loss === 'number') { lossSum += x.result.data.packet_loss; lossN++; }
  });
  avgMs = doneTasks.length ? Math.round(avgMs / doneTasks.length) : 0;
  const loss = lossN ? (lossSum / lossN * 100).toFixed(1) : '-';

  $('summaries').style.display = 'grid';
  $('summaries').innerHTML = [
    ['检测节点', tasks.length, '', 'brand'],
    ['完成/成功', doneTasks.length + '/' + okCount, '', 'ok'],
    ['平均耗时', avgMs, 'ms', ''],
    ['平均丢包', loss, '%', ''],
  ].map(([k, v, unit, cls]) => `<div class="sum"><div class="k">${k}</div><div class="v ${cls}">${v}<span class="unit">${unit}</span></div></div>`).join('');

  // 表头 + 行
  let html = '<table><thead><tr>' + t.cols.map(c => `<th>${c}</th>`).join('') + '</tr></thead><tbody>';
  tasks.forEach(task => {
    html += renderTaskRow(tool, task);
  });
  html += '</tbody></table>';
  $('resultBody').innerHTML = html;
}

// 单个任务行（按工具类型定制列）
function renderTaskRow(tool, task) {
  const agent = state.agents.find(a => a.id === task.assigned_agent);
  const nm = agent ? agent.name : '未知节点';
  const isp = agent && agent.labels && agent.labels.isp ? agent.labels.isp : '-';
  const region = agent && agent.labels && agent.labels.region ? agent.labels.region : '';
  const d = (task.result && task.result.data) || {};
  const ok = task.result ? task.result.success : false;
  const nodeCell = `<td class="node-cell">${esc(nm)}<span class="isp">${esc(isp)}</span><div class="geo">${esc(region || '')}</div></td>`;
  const detail = `<td><div class="row-actions"><a onclick="openDetail('${task.id}')">详情</a></div></td>`;

  if (!task.result) {
    const cols = TOOLS[tool].cols.length;
    return `<tr>${nodeCell}<td colspan="${cols - 2}" style="color:var(--faint)"><span class="spin"></span>等待节点响应...</td>${detail}</tr>`;
  }

  let cells = '';
  if (tool === 'ping') {
    const loss = typeof d.packet_loss === 'number' ? d.packet_loss * 100 : null;
    const avg = d.avg_rtt_ms;
    cells = `<td>${esc(d.resolved_ip || '-')}</td>
      <td class="${loss === 0 ? 'metric-good' : (loss >= 100 ? 'metric-bad' : 'metric-warn')}">${loss === null ? '-' : loss.toFixed(0) + '%'}</td>
      <td>${d.packets_sent || 0}/${d.packets_received || 0}</td>
      <td>${d.rtt_ms && d.rtt_ms.length ? d.rtt_ms[d.rtt_ms.length-1] : '-'}</td>
      <td class="metric-good">${d.min_rtt_ms ?? '-'}</td>
      <td class="metric-bad">${d.max_rtt_ms ?? '-'}</td>
      <td>${avg ?? '-'}</td>
      <td>${qualityBar(loss)}</td>`;
  } else if (tool === 'tcp') {
    cells = `<td>${esc(d.host || '-')}</td><td>${d.port || '-'}</td>
      <td class="${d.reachable ? 'metric-good' : 'metric-bad'}">${d.reachable ? '可连接' : '不可达'}</td>
      <td>${d.connect_ms ?? '-'} ms</td><td>${esc(d.local_addr || '-')}</td>`;
  } else if (tool === 'http') {
    const sc = d.status_code;
    cells = `<td class="${sc >= 200 && sc < 400 ? 'metric-good' : 'metric-bad'}">${sc || '-'}</td>
      <td>${d.ttfb_ms ?? '-'} ms</td><td>${d.total_ms ?? '-'} ms</td>
      <td>${esc(d.server || '-')}</td><td>${esc((d.content_type || '').split(';')[0] || '-')}</td>`;
  } else if (tool === 'traceroute') {
    const hops = d.hops || [];
    const hopList = hops.length
      ? `<div class="hop-list">${hops.map(h => {
          const ip = h.ip || '*';
          const star = ip === '*';
          const rtt = star || h.rtt_ms === undefined || h.rtt_ms === null ? '' : h.rtt_ms + ' ms';
          return `<div class="hop-row${star ? ' star' : ''}"><span class="hop-ttl">${h.ttl ?? ''}</span><span class="hop-ip">${esc(ip)}</span><span class="hop-rtt">${rtt}</span></div>`;
        }).join('')}</div>`
      : '-';
    cells = `<td>${esc(d.resolved_ip || '-')}</td>
      <td>${hops.length || '-'}</td>
      <td class="${d.reached ? 'metric-good' : 'metric-warn'}">${d.reached ? '是' : '否'}</td>
      <td class="hop-cell">${hopList}</td>`;
  } else if (tool === 'dns') {
    const recs = d.records || [];
    cells = `<td>${esc(d.domain || '-')}</td><td>${esc(d.record_type || '-')}</td>
      <td>${d.record_count || 0}</td>
      <td style="max-width:320px;overflow:hidden;text-overflow:ellipsis" title="${esc(recs.join(', '))}">${esc(recs.slice(0,4).join(', '))}${recs.length>4?' ...':''}</td>`;
  } else if (tool === 'ip') {
    cells = `<td>${esc(d.ip || '-')}</td><td>${esc(d.country || '-')}</td>
      <td>${esc(d.region || '-')}</td><td>${esc(d.city || '-')}</td><td>${esc(d.isp || d.org || '-')}</td>`;
  }
  return `<tr>${nodeCell}${cells}${detail}</tr>`;
}

// 网络质量信号条
function qualityBar(loss) {
  let level = 4, cls = '';
  if (loss === null) level = 0;
  else if (loss === 0) level = 4;
  else if (loss < 10) { level = 3; cls = 'q-mid'; }
  else if (loss < 50) { level = 2; cls = 'q-mid'; }
  else { level = 1; cls = 'q-bad'; }
  let bars = '';
  for (let i = 1; i <= 4; i++) bars += `<i class="${i <= level ? 'on' : ''}" style="height:${3+i*2.5}px"></i>`;
  return `<span class="quality ${cls}" title="丢包 ${loss === null ? '未知' : loss.toFixed(0)+'%'}">${bars}</span>`;
}

// 批量测试结果表
function renderBatchTable() {
  const entries = Object.values(state.batchResults).sort((a,b) => a.idx - b.idx);
  $('resultCard').style.display = 'block';
  $('summaries').style.display = 'none';
  $('resultTitle').textContent = '批量测试结果';
  $('resultMeta').textContent = `${entries.length} 个目标`;
  const allDone = entries.every(e => e.error || (e.batch && e.batch.status === 'completed'));
  $('resultStatus').innerHTML = allDone ? '<span class="badge completed">已完成</span>' : '<span class="badge running"><span class="spin"></span>检测中</span>';

  let html = '<table><thead><tr>' + TOOLS.batch.cols.map(c => `<th>${c}</th>`).join('') + '</tr></thead><tbody>';
  entries.forEach(e => {
    const tasks = e.batch ? (e.batch.tasks || []) : [];
    const done = tasks.filter(t => t.result);
    const ok = done.filter(t => t.result.success).length;
    const fail = done.length - ok;
    const avg = done.length ? Math.round(done.reduce((s,t)=>s+(t.result.duration_ms||0),0)/done.length) : '-';
    const btn = e.batch
      ? `<a onclick="showBatchTarget('${e.batch.id}')">查看</a>`
      : `<span style="color:var(--bad)">${esc(e.error)}</span>`;
    html += `<tr><td>${e.idx + 1}</td><td class="node-cell">${esc(e.target)}</td>
      <td class="metric-good">${ok}</td><td class="${fail ? 'metric-bad' : ''}">${fail}</td>
      <td>${avg === '-' ? '-' : avg + ' ms'}</td><td><div class="row-actions">${btn}</div></td></tr>`;
  });
  html += '</tbody></table>';
  $('resultBody').innerHTML = html;
}

// 批量页点击某目标 -> 切换到对应工具展示其节点结果
function showBatchTarget(batchId) {
  const entry = state.batchResults[batchId];
  if (!entry) return;
  const tool = entry.batch.request.type;
  if (!TOOLS[tool]) { toast('暂不支持的结果类型', true); return; }
  switchTool(tool);
  $('target').value = entry.target;
  state.currentBatch = entry.batch;
  renderBatchResult(entry.batch);
}

// 详情抽屉
function openDetail(taskId) {
  const batch = state.currentBatch;
  if (!batch) return;
  const task = (batch.tasks || []).find(t => t.id === taskId);
  if (!task) return;
  const agent = state.agents.find(a => a.id === task.assigned_agent);
  $('drawerTitle').textContent = '节点检测结果 · ' + (agent ? agent.name : '未知节点');

  const r = task.result || {};
  const kv = [
    ['节点名称', agent ? agent.name : '-'],
    ['节点标签', agent && agent.labels ? Object.entries(agent.labels).map(([k,v])=>`${k}=${v}`).join(', ') : '-'],
    ['探测类型', batch.request.type],
    ['目标', batch.request.target || '本机出口IP'],
    ['执行耗时', (r.duration_ms || 0) + ' ms'],
    ['结果', r.success ? '成功' : ('失败' + (r.error ? '：' + r.error : ''))],
  ];
  let html = '<p class="section-t">基本信息</p><div class="kv">';
  kv.forEach(([k,v]) => html += `<div class="k">${k}</div><div class="v">${esc(v)}</div>`);
  html += '</div>';

  // 路由追踪：逐跳展示路径 IP、RTT 与状态
  const hops = (r.data && r.data.hops) || [];
  if (hops.length) {
    html += '<p class="section-t">路由路径（每跳 IP）</p><table class="hop-detail"><thead><tr><th>跳</th><th>IP</th><th>RTT</th><th>状态</th></tr></thead><tbody>';
    html += hops.map(h => {
      const ip = h.ip || '*';
      const star = ip === '*';
      const rtt = star || h.rtt_ms === undefined || h.rtt_ms === null ? '-' : h.rtt_ms + ' ms';
      const st = h.reached ? '已到达' : (star ? '无响应' : '');
      return `<tr><td>${h.ttl ?? ''}</td><td class="${star ? 'muted' : ''}">${esc(ip)}</td><td class="${star ? 'muted' : ''}">${rtt}</td><td>${st}</td></tr>`;
    }).join('');
    html += '</tbody></table>';
  }

  html += `<p class="section-t">原始数据</p><div class="json-box">${esc(JSON.stringify(r.data || r, null, 2))}</div>`;
  $('drawerBody').innerHTML = html;
  $('drawerMask').classList.add('show');
  $('drawer').classList.add('show');
}

function closeDrawer() {
  $('drawerMask').classList.remove('show');
  $('drawer').classList.remove('show');
}

// 历史记录
async function loadHistory() {
  try {
    const j = await api('/batch?limit=100');
    const batches = j.batches || [];
    $('historyBody').innerHTML = batches.length ? batches.map(b => `
      <tr>
        <td class="muted" title="${b.id}">${esc(b.id.slice(0,20))}...</td>
        <td><span class="node-cell">${esc(b.request.type)}</span></td>
        <td>${esc(b.request.target || '本机出口IP')}</td>
        <td>${b.node_count}</td>
        <td><span class="badge ${b.status === 'completed' ? 'completed' : 'running'}">${b.status === 'completed' ? '已完成' : '进行中'}</span></td>
        <td class="muted">${fmtTime(b.created_at)}</td>
        <td><div class="row-actions"><a onclick="viewHistory('${b.id}')">查看</a></div></td>
      </tr>`).join('') : '<tr><td colspan="7" class="empty">暂无记录</td></tr>';
  } catch (e) { toast('加载历史失败', true); }
}

async function viewHistory(id) {
  try {
    const j = await api('/batch/' + id);
    const type = j.batch.request.type;
    if (TOOLS[type]) {
      switchTool(type);
      $('target').value = j.batch.request.target || '';
      state.currentBatch = j.batch;
      renderBatchResult(j.batch);
    } else { toast('未知探测类型', true); }
  } catch (e) { toast('加载失败: ' + e.message, true); }
}

// 节点管理
function renderAgents() {
  const agents = state.agents;
  $('agentsGrid').innerHTML = agents.length ? agents.map(a => {
    const tags = Object.entries(a.labels || {}).map(([k,v]) => `<span>${esc(k)}: ${esc(v)}</span>`).join('');
    return `<div class="agent-card">
      <div class="top"><span class="nm">${esc(a.name)}</span>
        <span class="st ${a.status}">${a.status === 'online' ? '在线' : '离线'}</span></div>
      <div class="meta">
        地址：${esc(a.addr)}<br>
        版本：${esc(a.version || '-')}<br>
        完成任务：${a.tasks_completed || 0}<br>
        最后心跳：${fmtTime(a.last_heartbeat)}
      </div>
      <div class="tags">${tags || '<span>无标签</span>'}</div>
    </div>`;
  }).join('') : '<div class="empty">暂无节点，请启动 Agent</div>';
}

// ===== 本地网络 =====
async function loadLocalNet() {
  const btn = $('lnRefresh');
  btn.disabled = true;
  $('lnIP').textContent = '检测中...';
  $('lnVer').textContent = '';
  $('lnVer').className = 'badge';
  $('lnGeo').textContent = '正在获取归属地...';
  $('lnCmd').innerHTML = '';
  $('localnetGrid').innerHTML = '<div class="empty"><span class="spin"></span>正在读取浏览器网络环境...</div>';
  $('lnProxy').innerHTML = '<span class="spin"></span>正在分析代理特征...';
  $('lnAccess').innerHTML = '<span class="spin"></span>正在检测 Google 等特殊网络连通性...';
  $('lnWebrtc').innerHTML = '<span class="spin"></span>正在探测 WebRTC 内网地址...';

  // 浏览器环境立即渲染；WebRTC、公网 IP、特殊网络连通性并行进行
  renderLocalNetEnv();
  const webrtcPromise = gatherWebRTCCandidates(2500);
  const accessPromise = runAccessChecks();

  let info = null;
  try {
    info = await api('/localnet');
    renderLocalNetIP(info);
  } catch (e) {
    $('lnIP').textContent = '获取失败';
    $('lnGeo').textContent = e.message;
  }

  let candidates = [];
  try {
    candidates = await webrtcPromise;
    renderWebRTCCandidates(candidates);
  } catch (e) {
    $('lnWebrtc').innerHTML = `<div class="ln-empty">WebRTC 探测失败：${esc(e.message)}</div>`;
  }
  state.localnet = {info: info, candidates: candidates};
  renderProxyDetection(info, candidates);

  try {
    renderAccessChecks(await accessPromise);
  } catch (e) {
    $('lnAccess').innerHTML = `<div class="ln-empty">连通性检测失败：${esc(e.message)}</div>`;
  }
  btn.disabled = false;
}

function renderLocalNetIP(info) {
  $('lnIP').textContent = info.ip || '-';
  const ver = $('lnVer');
  if (info.ip_version) {
    ver.textContent = 'IPv' + info.ip_version;
    ver.className = 'badge ' + (info.ip_version === '6' ? 'v6' : 'v4');
  }
  const g = info.geo || {};
  const parts = [g.country, g.region, g.city, g.isp || g.org].filter(Boolean);
  if (parts.length) {
    let text = parts.join(' · ');
    if (g.asn) text += ' · AS' + g.asn;
    $('lnGeo').textContent = text;
  } else {
    $('lnGeo').textContent = info.geo_error
      ? ('归属地获取失败：' + info.geo_error)
      : '本机为内网/回环地址，暂无公网归属地';
  }
  const cmd = `curl ${location.origin}/api/v1/localnet`;
  $('lnCmd').innerHTML = `命令行方式：<code>${esc(cmd)}</code>　（公网 IP 由服务端根据访问来源识别）`;
}

// ===== 网络代理检测 =====
// 综合三类信号：服务端看到的转发头、WebRTC STUN 出口 IP 与 HTTP 出口 IP 是否一致、
// 浏览器时区与 IP 归属地时区是否一致。任一可疑项都会在页面上明确标注。
function renderProxyDetection(info, candidates) {
  const signals = [];
  const proxy = (info && info.proxy) || {};
  const headers = proxy.headers || [];

  if (headers.length) {
    signals.push({
      name: '代理转发头', level: 'warn',
      val: headers.map(h => h.name + ': ' + h.value).join('；'),
      note: '请求经过反向代理或网关转发'
    });
  } else {
    signals.push({name: '代理转发头', level: 'ok', val: '未发现 X-Forwarded-For / Via 等转发头'});
  }

  const httpIP = info && info.ip;
  const publicIPs = Array.from(new Set((candidates || [])
    .filter(c => c.type === 'srflx' || c.type === 'prflx' || c.type === 'relay')
    .map(c => c.ip)));
  if (!publicIPs.length) {
    signals.push({name: 'WebRTC 出口 IP', level: 'unknown', val: '未获取到 STUN 公网候选，可能被网络或浏览器限制'});
  } else if (httpIP && publicIPs.includes(httpIP)) {
    signals.push({name: 'WebRTC 出口 IP', level: 'ok', val: publicIPs.join(', ') + '（与 HTTP 出口一致）'});
  } else if (httpIP) {
    signals.push({
      name: 'WebRTC 出口 IP', level: 'warn',
      val: publicIPs.join(', ') + `，与 HTTP 出口 ${httpIP} 不一致`,
      note: '可能存在代理 / VPN、流量分流或 NAT 差异'
    });
  } else {
    signals.push({name: 'WebRTC 出口 IP', level: 'unknown', val: publicIPs.join(', ')});
  }

  const geoTZ = info && info.geo && info.geo.timezone;
  const localTZ = Intl.DateTimeFormat().resolvedOptions().timeZone;
  if (!geoTZ || !localTZ) {
    signals.push({name: '时区一致性', level: 'unknown', val: '缺少时区信息，无法比对'});
  } else if (geoTZ === localTZ) {
    signals.push({name: '时区一致性', level: 'ok', val: localTZ + '（与 IP 归属地一致）'});
  } else {
    signals.push({
      name: '时区一致性', level: 'warn',
      val: `浏览器 ${localTZ}，IP 归属地 ${geoTZ}`,
      note: '时区不一致常见于代理 / VPN 或异地网络'
    });
  }

  const risky = signals.filter(s => s.level === 'warn' || s.level === 'bad').length;
  const verdict = risky >= 2
    ? {cls: 'bad', text: '检测到明显的代理 / VPN 特征'}
    : risky === 1
      ? {cls: 'warn', text: '存在 1 项可疑代理特征，建议结合实际情况判断'}
      : {cls: 'ok', text: '未发现明显的代理 / VPN 特征'};

  const label = {ok: '正常', warn: '可疑', bad: '异常', unknown: '未知'};
  $('lnProxy').innerHTML = `<div class="ln-verdict ${verdict.cls}"><span class="dot"></span>${verdict.text}</div>
    <div class="ln-signals">${signals.map(s => `
      <div class="ln-signal">
        <span class="name">${esc(s.name)}</span>
        <span class="val">${esc(s.val)}${s.note ? `<span class="ln-note-inline"> · ${esc(s.note)}</span>` : ''}</span>
        <span class="lv ${s.level}">${label[s.level]}</span>
      </div>`).join('')}</div>
    <div class="ln-note">代理检测基于访问请求头、WebRTC 公网反射地址与 IP 归属地时区综合判断，只能提示风险，无法 100% 确认是否使用代理。</div>`;
}

// ===== Google 等特殊网络连通性检测 =====
const ACCESS_TARGETS = [
  {name: 'Google', url: 'https://www.google.com/generate_204'},
  {name: 'YouTube', url: 'https://www.youtube.com/generate_204'},
  {name: 'GitHub', url: 'https://github.com/favicon.ico'},
  {name: 'ChatGPT', url: 'https://chatgpt.com/favicon.ico'},
  {name: 'X (Twitter)', url: 'https://x.com/favicon.ico'},
  {name: 'Telegram', url: 'https://telegram.org/favicon.ico'},
  {name: 'Wikipedia', url: 'https://www.wikipedia.org/favicon.ico'}
];

function nowMs() {
  return (window.performance && performance.now) ? performance.now() : Date.now();
}

// 用 no-cors 请求判断浏览器能否直连目标站点；opaque 响应也算可达。
function probeAccess(target) {
  return new Promise((resolve) => {
    const started = nowMs();
    const finish = (status, error) => resolve({
      name: target.name, url: target.url, status: status,
      ms: Math.max(0, Math.round(nowMs() - started)), error: error || ''
    });
    if (typeof fetch !== 'function') { finish('unknown', '浏览器不支持 fetch'); return; }

    const controller = typeof AbortController === 'function' ? new AbortController() : null;
    let timer = null;
    if (controller) {
      timer = setTimeout(() => controller.abort(), 6000);
    }
    const opts = {mode: 'no-cors', cache: 'no-store', redirect: 'follow'};
    if (controller) opts.signal = controller.signal;

    fetch(target.url + (target.url.indexOf('?') >= 0 ? '&' : '?') + '_=' + Date.now(), opts)
      .then(() => { if (timer) clearTimeout(timer); finish('ok'); })
      .catch((e) => {
        if (timer) clearTimeout(timer);
        const msg = e && e.name === 'AbortError' ? '超时（6s）' : (e && e.message) || '网络错误';
        finish('fail', msg);
      });
  });
}

function runAccessChecks() {
  return Promise.all(ACCESS_TARGETS.map(probeAccess));
}

function renderAccessChecks(results) {
  const total = results.length;
  const ok = results.filter(r => r.status === 'ok').length;
  const fail = results.filter(r => r.status === 'fail').length;
  const cls = fail === 0 ? 'ok' : ok === 0 ? 'bad' : 'warn';
  const text = fail === 0
    ? `全部可访问（${ok}/${total}）`
    : ok === 0
      ? `全部不可访问（0/${total}）`
      : `部分可访问（${ok}/${total}）`;
  const rows = results.map(r => {
    const st = r.status === 'ok'
      ? '<span class="lv ok">可访问</span>'
      : r.status === 'fail'
        ? '<span class="lv bad">不可访问</span>'
        : '<span class="lv unknown">未知</span>';
    return `<tr><td>${esc(r.name)}</td><td>${st}</td><td>${r.ms} ms</td><td class="muted">${esc(r.error || '')}</td></tr>`;
  }).join('');
  $('lnAccess').innerHTML = `<div class="ln-verdict ${cls}"><span class="dot"></span>${text}</div>
    <table><thead><tr><th>站点</th><th>结果</th><th>耗时</th><th>说明</th></tr></thead><tbody>${rows}</tbody></table>
    <div class="ln-note">检测由当前浏览器直接发起（no-cors），只反映本机网络能否连通目标站点；结果可能受代理、浏览器扩展、DNS 劫持影响，不能完全代表实际访问质量。</div>`;
}

function renderLocalNetEnv() {
  const nav = navigator;
  const conn = nav.connection || nav.mozConnection || nav.webkitConnection || null;
  const ua = parseUA(nav.userAgent || '');
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || '-';
  const offsetMin = new Date().getTimezoneOffset();
  const utc = 'UTC' + (offsetMin <= 0 ? '+' : '-') + pad2(Math.floor(Math.abs(offsetMin) / 60)) + ':' + pad2(Math.abs(offsetMin) % 60);
  const screenInfo = (window.screen ? window.screen.width + ' × ' + window.screen.height : '-');
  const cards = [
    ['浏览器', ua.browser + (ua.version ? ' ' + ua.version : ''), ''],
    ['操作系统', ua.os, nav.platform || ''],
    ['语言 / 时区', nav.language || '-', `${tz} · ${utc}`],
    ['屏幕 / 像素比', screenInfo, 'DPR ' + (window.devicePixelRatio || 1)],
    ['网络类型', conn ? (conn.effectiveType || '未知') : '浏览器不支持', conn
      ? `${conn.downlink ? '↓ ' + conn.downlink + ' Mbps · ' : ''}RTT ${conn.rtt ?? '-'} ms${conn.saveData ? ' · 省流模式' : ''}`
      : '可通过 Chrome 开发者工具查看'],
    ['Cookie / 在线状态', nav.cookieEnabled ? 'Cookie 已启用' : 'Cookie 已禁用', nav.onLine ? '网络在线' : '网络离线'],
  ];
  $('localnetGrid').innerHTML = cards.map(([k, v, sub]) => `
    <div class="ln-card"><div class="k">${k}</div><div class="v">${esc(v)}</div><div class="sub">${esc(sub)}</div></div>
  `).join('');
}

function parseUA(ua) {
  let browser = '未知', version = '';
  const rules = [
    [/Edg\/([\d.]+)/, 'Edge'],
    [/OPR\/([\d.]+)/, 'Opera'],
    [/Chrome\/([\d.]+)/, 'Chrome'],
    [/Firefox\/([\d.]+)/, 'Firefox'],
    [/Version\/([\d.]+).*Safari/, 'Safari'],
  ];
  for (const [re, name] of rules) {
    const m = ua.match(re);
    if (m) { browser = name; version = m[1]; break; }
  }
  let os = '未知';
  if (/Windows NT 10/.test(ua)) os = 'Windows 10/11';
  else if (/Windows NT/.test(ua)) os = 'Windows';
  else if (/Android/.test(ua)) os = 'Android';
  else if (/iPhone|iPad|iPod/.test(ua)) os = 'iOS';
  else if (/Mac OS X/.test(ua)) os = 'macOS';
  else if (/Linux/.test(ua)) os = 'Linux';
  return {browser, version, os};
}

function pad2(n) { return String(n).padStart(2, '0'); }

// WebRTC 只在本机浏览器内收集候选地址，不会发送到服务端
function gatherWebRTCCandidates(timeoutMs) {
  return new Promise((resolve) => {
    const PC = window.RTCPeerConnection || window.webkitRTCPeerConnection;
    if (!PC) { resolve([]); return; }
    let pc = null;
    let done = false;
    const found = new Map();
    const finish = () => {
      if (done) return;
      done = true;
      try { if (pc) pc.close(); } catch (e) {}
      resolve(Array.from(found.values()));
    };
    try {
      // 使用公共 STUN 获取公网反射地址，用于和 HTTP 出口 IP 对比，辅助代理检测。
      // 候选地址只在本机浏览器内收集，不会上传到 QuickCE 服务端。
      pc = new PC({iceServers: [
        {urls: 'stun:stun.cloudflare.com:3478'},
        {urls: 'stun:stun.miwifi.com:3478'},
        {urls: 'stun:stun.l.google.com:19302'}
      ]});
      pc.createDataChannel('quickce');
      pc.onicecandidate = (e) => {
        const cand = e && e.candidate && e.candidate.candidate;
        if (!cand) return;
        const parts = cand.split(' ');
        const ip = parts[4];
        if (!ip) return;
        const protocol = (parts[2] || '').toUpperCase();
        const typIdx = parts.indexOf('typ');
        const type = typIdx >= 0 ? parts[typIdx + 1] : '';
        const key = ip + '|' + type;
        if (!found.has(key)) found.set(key, {ip, type, protocol});
      };
      pc.createOffer().then(o => pc.setLocalDescription(o)).catch(finish);
      setTimeout(finish, timeoutMs);
    } catch (e) {
      finish();
    }
  });
}

function ipKind(ip) {
  if (/\.local$/i.test(ip)) return 'mDNS 主机名';
  if (/^10\.|^192\.168\.|^172\.(1[6-9]|2\d|3[01])\./.test(ip)) return '内网 IPv4';
  if (/^169\.254\./.test(ip)) return '链路本地';
  if (/^fe80:/i.test(ip)) return '内网 IPv6';
  if (/^127\./.test(ip) || ip === '::1') return '回环';
  return '其他';
}

function candidateKind(c) {
  const t = c.type || '';
  if (t === 'srflx' || t === 'prflx') return '公网出口 (STUN)';
  if (t === 'relay') return '中继 (TURN)';
  return ipKind(c.ip);
}

function renderWebRTCCandidates(items) {
  if (!items || !items.length) {
    $('lnWebrtc').innerHTML = '<div class="ln-empty">未检测到内网 IP。现代浏览器可能使用 mDNS 隐藏本机地址（显示为 *.local），属于正常现象。</div>';
    return;
  }
  const rows = items.map(c => `<tr>
      <td>${esc(c.ip)}</td>
      <td><span class="kind">${esc(candidateKind(c))}</span></td>
      <td>${esc((c.type || '-') === 'host' ? '本机' : (c.type || '-'))}</td>
      <td>${esc(c.protocol || '-')}</td>
    </tr>`).join('');
  $('lnWebrtc').innerHTML = `<table>
    <thead><tr><th>地址</th><th>类型</th><th>候选来源</th><th>协议</th></tr></thead>
    <tbody>${rows}</tbody></table>
    <div class="ln-note">候选地址仅在本机浏览器内收集，不会上传到 QuickCE 服务端。内网地址用于展示本机网络；公网候选为 STUN 反射地址，仅用于代理检测。现代浏览器常用 mDNS（*.local）隐藏真实内网 IP。</div>`;
}

init();
