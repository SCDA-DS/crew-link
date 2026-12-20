// Alerts, contract timer, performance panel and session stats — shared by the Crew Link page on this PC and the
// paired tablet. Reads /api/insights (and /api/overlay for the tracked contract). Nothing here is sent online.
(() => {
const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
const n0 = (x) => (x == null || Number.isNaN(x) ? '—' : Math.round(x).toLocaleString());
const n1 = (x) => (x == null || Number.isNaN(x) ? '—' : (Math.round(x * 10) / 10).toLocaleString());
function dur(ms) {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m ${String(s % 60).padStart(2, '0')}s`;
  return `${Math.floor(s / 3600)}h ${String(Math.floor((s % 3600) / 60)).padStart(2, '0')}m`;
}
const when = (ms) => new Date(ms).toLocaleString([], { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });

// ---------------------------------------------------------------- sound (browsers need one tap/click first)
let ctx = null;
function audio() {
  try { ctx ||= new (window.AudioContext || window.webkitAudioContext)(); } catch { return null; }
  return ctx;
}
function beep(level) {
  const a = audio(); if (!a || a.state !== 'running') return;
  const tones = { critical: [880, 660, 880], warn: [660, 660], info: [523, 784] }[level] || [600];
  tones.forEach((f, i) => {
    const o = a.createOscillator(), g = a.createGain();
    o.type = 'sine'; o.frequency.value = f;
    const t = a.currentTime + i * 0.18;
    g.gain.setValueAtTime(0.0001, t); g.gain.exponentialRampToValueAtTime(0.25, t + 0.02); g.gain.exponentialRampToValueAtTime(0.0001, t + 0.15);
    o.connect(g); g.connect(a.destination); o.start(t); o.stop(t + 0.16);
  });
}
document.addEventListener('pointerdown', () => { const a = audio(); if (a && a.state === 'suspended') a.resume(); renderSoundHint(); }, { passive: true });
function renderSoundHint() {
  const h = $('soundHint'); if (!h) return;
  const a = ctx; h.hidden = !(I?.rules?.sound) || (a && a.state === 'running');
}

// ---------------------------------------------------------------- state
let I = null, O = null, heard = new Map();

function renderAlerts() {
  const box = $('alertBar'); if (!box) return;
  const list = I?.alerts || [];
  box.hidden = list.length === 0;
  box.innerHTML = list.map((a) => `<div class="al ${a.level}"><span class="al-k">${{ survival: '⚠', quantum: '◎', contract: '⏱' }[a.kind] || '!'}</span>${esc(a.text)}</div>`).join('');
  // sound once per alert (and again if it gets worse)
  const now = new Set();
  for (const a of list) {
    const key = a.id + ':' + a.level; now.add(key);
    if (!heard.has(key) && I.rules?.sound) beep(a.level);
    heard.set(key, true);
  }
  for (const k of [...heard.keys()]) if (!now.has(k)) heard.delete(k);
}

function renderContract() {
  const box = $('contractBox'); if (!box) return;
  const c = O?.contract;
  if (!c) { box.innerHTML = '<p class="muted small">No tracked contract. Track one in your mobiGlas and it shows here (5.0+).</p>'; return; }
  const left = c.ends_at ? c.ends_at - Date.now() : null;
  const pct = c.total ? Math.round(((c.done || 0) / c.total) * 100) : null;
  box.innerHTML = `<div class="ct-title">${esc(c.title)}</div>
    ${c.objective ? `<div class="ct-obj">${esc(c.objective)}</div>` : ''}
    <div class="ct-row">${pct != null ? `<div class="dbar"><div class="dbar-h"><span>Objectives</span><b>${c.done || 0}/${c.total}</b></div><div class="dbar-t"><i style="width:${pct}%"></i></div></div>` : ''}
    ${left != null ? `<div class="ct-time ${left < 60000 ? 'bad' : left < 300000 ? 'warn' : ''}"><span>Time left</span><b>${left > 0 ? dur(left) : 'expired'}</b></div>` : ''}</div>`;
}

function spark(vals, { min = 0, max, cls = '' } = {}) {
  const v = vals.filter((x) => x != null && !Number.isNaN(x));
  if (v.length < 2) return '<svg class="spark"></svg>';
  const hi = max ?? (Math.max(...v) * 1.1 || 1), lo = min;
  const pts = vals.map((x, i) => `${(i / (vals.length - 1)) * 100},${30 - ((Math.min(x ?? lo, hi) - lo) / (hi - lo || 1)) * 28 - 1}`).join(' ');
  return `<svg class="spark ${cls}" viewBox="0 0 100 30" preserveAspectRatio="none"><polyline points="${pts}"/></svg>`;
}
function renderPerf() {
  const box = $('perfBox'); if (!box) return;
  const p = I?.perf || [];
  const last = p[p.length - 1];
  if (!last || Date.now() - last.t > 5000) {
    box.innerHTML = `<p class="muted small">No performance data. In game, switch on <b>Options → FOIP → Game Telemetry Debug Info</b> (5.0+). It adds about one small update a second.</p>`
      + (p.length ? '<p class="muted small">Showing the last data received.</p>' : '');
    if (!p.length) return;
  }
  const L = p.slice(-300);
  const tone = (x, good, bad, lowBad = false) => (x == null ? '' : lowBad ? (x >= good ? 'ok' : x >= bad ? 'warn' : 'bad') : (x <= good ? 'ok' : x <= bad ? 'warn' : 'bad'));
  const card = (label, val, unit, cls, sp) => `<div class="pcard ${cls}"><span>${label}</span><b>${val}</b><small>${unit}</small>${sp || ''}</div>`;
  const s = last || {};
  // where's the bottleneck?
  let why = '';
  if (s.fps) {
    if (s.server_fps && s.server_fps < 6) why = 'The server is struggling (low server FPS) — not your PC.';
    else if (s.ping_ms > 200 || s.loss_pct > 2) why = 'Your connection is the problem (high ping or packet loss).';
    else if (s.gpu_ms && s.gpu_ms > s.main_ms * 0.9 && s.fps < 45) why = 'Your graphics card is the limit (GPU time ≈ frame time).';
    else if (s.main_ms > (s.gpu_ms || 0) * 1.2 && s.fps < 45) why = 'Your CPU is the limit (main thread slower than the GPU).';
  }
  box.innerHTML = `<div class="pgrid">
    ${card('FPS', n0(s.fps), `${n1(s.frame_ms)} ms`, tone(s.fps, 50, 30, true), spark(L.map((x) => x.fps), { cls: 'fps' }))}
    ${card('Ping', n0(s.ping_ms), `ms · loss ${n1(s.loss_pct)}%`, tone(s.ping_ms, 80, 200), spark(L.map((x) => x.ping_ms), { cls: 'ping' }))}
    ${card('Server FPS', n1(s.server_fps), `${n0(s.server_hitches)} hitches`, tone(s.server_fps, 20, 8, true), spark(L.map((x) => x.server_fps), { cls: 'srv' }))}
    ${card('CPU main', n1(s.main_ms), `ms · render ${n1(s.render_ms)} ms`, '', '')}
    ${card('GPU', s.gpu_ms != null ? n1(s.gpu_ms) : '—', 'ms', '', '')}
    ${card('Video memory', s.vram_used_mb ? n0(s.vram_used_mb) : '—', s.vram_budget_mb ? `of ${n0(s.vram_budget_mb)} MB` : 'MB', s.vram_budget_mb && s.vram_used_mb > s.vram_budget_mb * 0.95 ? 'bad' : '', '')}
    ${card('Bandwidth', n0(s.in_kbps), `kb/s in · ${n0(s.out_kbps)} out`, '', '')}
  </div>
  ${why ? `<p class="pwhy">${esc(why)}</p>` : ''}
  ${s.shard ? `<p class="muted small">Shard <b>${esc(s.shard)}</b></p>` : ''}`;
}

function ships(s) {
  return Object.entries(s.ships || {}).filter(([, v]) => v >= 30).sort((a, b) => b[1] - a[1]).map(([k, v]) => `${esc(k)} ${dur(v * 1000)}`).join(' · ') || '—';
}
function renderSessions() {
  const box = $('sessionBox'); if (!box) return;
  const cur = I?.session, past = I?.sessions || [];
  let h = '';
  if (cur) {
    h += `<div class="scur"><div class="muted small">This session · started ${when(cur.start)} · ${dur(cur.end - cur.start)}</div><div class="sgrid">
      <div><b>${n0(cur.aUEC_earned)}</b><span>aUEC earned</span></div><div><b>${cur.contracts_done}</b><span>contracts</span></div>
      <div><b>${cur.quantum_jumps}</b><span>quantum jumps</span></div><div><b>${cur.deaths}</b><span>deaths</span></div>
      <div><b>${cur.avg_fps ? n0(cur.avg_fps) : '—'}</b><span>avg FPS</span></div><div><b>${cur.avg_ping ? n0(cur.avg_ping) : '—'}</b><span>avg ping</span></div></div>
      <div class="muted small">Ships: ${ships(cur)}</div></div>`;
  } else h += '<p class="muted small">No session running — stats start when you play.</p>';
  if (past.length) {
    h += `<table class="stab"><thead><tr><th>When</th><th>Length</th><th>aUEC</th><th>Contracts</th><th>Jumps</th><th>Deaths</th><th>Avg FPS</th><th>Ships</th></tr></thead><tbody>${past.map((s) =>
      `<tr><td>${when(s.start)}</td><td>${dur(s.end - s.start)}</td><td>${n0(s.aUEC_earned)}</td><td>${s.contracts_done}${s.contracts_failed ? ` <small class="muted">(${s.contracts_failed} failed)</small>` : ''}</td><td>${s.quantum_jumps}</td><td>${s.deaths}</td><td>${s.avg_fps ? n0(s.avg_fps) : '—'}</td><td class="small">${ships(s)}</td></tr>`).join('')}</tbody></table>`;
  }
  box.innerHTML = h;
}

function renderRules() {
  const box = $('alertRules'); if (!box || !I) return;
  if (box.dataset.ready) return; // built once; the checkboxes keep their own state
  box.dataset.ready = '1';
  const r = I.rules;
  box.innerHTML = [['survival', 'Survival — health, oxygen, hunger, thirst, temperature, radiation'], ['quantum', 'Quantum arrival'], ['contract', 'Contract running out of time'], ['sound', 'Play a sound']]
    .map(([k, l]) => `<label class="switch"><input type="checkbox" data-rule="${k}" ${r[k] ? 'checked' : ''}><span>${l}</span></label>`).join('')
    + `<label class="small muted">Warn <input type="number" min="3" max="60" data-rule="quantum_lead" value="${r.quantum_lead}" style="width:60px"> seconds before quantum arrival</label>`;
  box.addEventListener('change', async () => {
    const body = {};
    for (const el of box.querySelectorAll('[data-rule]')) body[el.dataset.rule] = el.type === 'checkbox' ? el.checked : Number(el.value);
    await fetch('/api/alert-rules', { method: 'POST', headers: { 'X-CrewLink': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    I.rules = body; renderSoundHint();
  });
}

let busy = false, n = 0;
async function tick() {
  if (busy || document.hidden) return;
  busy = true;
  try {
    const r = await fetch('/api/insights', { cache: 'no-store' });
    if (r.status === 401) { location.reload(); return; }
    I = await r.json();
    if ($('contractBox') && (n++ % 2 === 0)) { try { O = await (await fetch('/api/overlay', { cache: 'no-store' })).json(); } catch {} }
    renderAlerts(); renderContract(); renderPerf(); renderRules(); renderSoundHint();
    if (n % 10 === 1) renderSessions();
  } catch { /* closing or restarting */ } finally { busy = false; }
}
setInterval(tick, 1000);
tick();
})();
