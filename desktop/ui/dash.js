// Ship dashboard — shared by the Crew Link page on this PC and the paired-tablet page. Read-only: it shows what the
// game reports about the ship you're seated in (about 5 times a second). Nothing here is sent online.
(() => {
const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
const box = $('dash');
if (!box) return;

const pct = (x) => (x == null ? null : x <= 1.5 ? x * 100 : x); // the game reports most levels as 0–1
const tone = (p) => (p == null ? '' : p >= 60 ? 'ok' : p >= 25 ? 'warn' : 'bad');
const n0 = (x) => (x == null ? '—' : Math.round(x).toLocaleString());
const n1 = (x) => (x == null ? '—' : (Math.round(x * 10) / 10).toLocaleString());
function dist(m) {
  if (m == null) return '—';
  if (m < 1000) return `${Math.round(m)} m`;
  if (m < 1e7) return `${Math.round(m / 1000).toLocaleString()} km`;
  return `${(m / 1e9).toFixed(2)} Gm`;
}
function dur(s) {
  if (s == null) return '—';
  s = Math.max(0, Math.round(s));
  return s < 60 ? `${s}s` : s < 3600 ? `${Math.floor(s / 60)}m ${String(s % 60).padStart(2, '0')}s` : `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
}
const nice = (s) => String(s || '').replace(/_/g, ' ').replace(/\b\w/, (c) => c.toUpperCase());

function bar(label, value, extra = '') {
  const p = pct(value);
  return `<div class="dbar ${tone(p)}"><div class="dbar-h"><span>${label}</span><b>${p == null ? '—' : Math.round(p) + '%'}</b></div>
    <div class="dbar-t"><i style="width:${p == null ? 0 : Math.max(0, Math.min(100, p))}%"></i></div>${extra}</div>`;
}
function chip(label, on, title) {
  const cls = on == null ? '' : on ? 'on' : 'off';
  return `<span class="dchip ${cls}" title="${esc(title || '')}">${esc(label)}</span>`;
}
const LAMPS = [['pwr', 'PWR'], ['wpn', 'WPN'], ['thr', 'THR'], ['shld', 'SHLD'], ['cool', 'COOL'], ['qdrv', 'QDRV'], ['radr', 'RADR'], ['prox', 'PROX'], ['hit', 'HIT'], ['misl', 'MISL']];
function lamp(state) {
  return { nominal: 'nom', off: 'dark', minor_on: 'minor', minor_flashing: 'minor flash', major_on: 'major', major_flashing: 'major flash' }[state] || 'dark';
}
function compass(h) {
  if (h == null) return '';
  const marks = [];
  for (let d = -60; d <= 60; d += 15) {
    const deg = ((Math.round(h / 15) * 15 + d) % 360 + 360) % 360;
    const x = 50 + ((deg - h + 540) % 360 - 180) * (50 / 60);
    const lbl = { 0: 'N', 90: 'E', 180: 'S', 270: 'W' }[deg] ?? (deg % 45 === 0 ? deg : '');
    marks.push(`<line x1="${x}" x2="${x}" y1="${lbl !== '' ? 2 : 6}" y2="12"/>${lbl !== '' ? `<text x="${x}" y="22">${lbl}</text>` : ''}`);
  }
  return `<svg class="dcomp" viewBox="0 0 100 24" preserveAspectRatio="none">${marks.join('')}<path d="M50 0 L47 -3 L53 -3Z"/><line class="mid" x1="50" x2="50" y1="0" y2="13"/></svg>`;
}

// Shield faces arrive Front, Back, Left, Right (SDK 5.0), with 1 (bubble), 2 (front/back) or 4 (quadrant) entries.
const FACE_NAMES = { 1: ['All round'], 2: ['Front', 'Back'], 4: ['Front', 'Back', 'Left', 'Right'] };
const faceColor = (f) => { const p = pct(f); return p == null ? '#3a4b5c' : p >= 60 ? 'var(--ok)' : p >= 25 ? 'var(--warn)' : 'var(--bad)'; };
function shieldDiagram(faces) {
  const n = faces.length;
  if (!FACE_NAMES[n]) return '';
  const op = (f) => (0.25 + 0.75 * Math.min(1, Math.max(0, f))).toFixed(2);
  const arc = (d, f) => `<path d="${d}" fill="none" stroke="${faceColor(f)}" stroke-opacity="${op(f)}" stroke-width="7" stroke-linecap="round"/>`;
  // top-down: the ship points up; arcs sit around it
  const F = 'M28 22 Q50 2 72 22', B = 'M28 98 Q50 118 72 98', L = 'M18 32 Q6 60 18 88', R = 'M82 32 Q94 60 82 88';
  let g = '';
  if (n === 1) g = `<ellipse cx="50" cy="60" rx="38" ry="50" fill="none" stroke="${faceColor(faces[0])}" stroke-opacity="${op(faces[0])}" stroke-width="7"/>`;
  else if (n === 2) g = arc('M14 56 Q14 6 50 6 Q86 6 86 56', faces[0]) + arc('M14 64 Q14 114 50 114 Q86 114 86 64', faces[1]);
  else g = arc(F, faces[0]) + arc(B, faces[1]) + arc(L, faces[2]) + arc(R, faces[3]);
  const ship = '<path d="M50 26 L62 70 L58 92 L42 92 L38 70 Z" fill="#16222f" stroke="#4a6075" stroke-width="1.5"/>';
  const list = FACE_NAMES[n].map((nm, i) => `<div><span>${nm}</span><b style="color:${faceColor(faces[i])}">${Math.round(pct(faces[i]))}%</b></div>`).join('');
  return `<div class="dshield"><svg viewBox="0 0 100 120" role="img" aria-label="Shield faces">${g}${ship}</svg><div class="dshield-l">${list}</div></div>`;
}

const shieldHUD = (...x) => window.crewShieldHUD(...x);

function render(d) {
  if (!d.connected) { box.innerHTML = '<p class="muted small">Connect to the game to see your ship.</p>'; return; }
  const v = d.vehicle;
  if (!v) {
    const m = d.context?.mode;
    box.innerHTML = `<p class="muted small">${m === 'foot' ? 'You are on foot — sit in a ship and its dashboard appears here.' : 'No ship data. Sit in a pilot or crew seat — some seats report more than others.'}</p>`;
    return;
  }
  const fl = v.flight || {}, st = fl.state || {}, set = fl.settings || {}, ins = fl.instruments || {}, sh = v.shields || {};
  const mm = v.master_mode, qt = v.quantum_travel, pw = v.power, an = v.annunciators || {}, w = d.weapons;
  const act = (k) => (set[k] ? set[k].active : null);
  const alt = ins.altitude != null ? ins.altitude : null;
  const vsi = ins.vertical_speed_indicator;
  let h = `<div class="dhead"><div><div class="dname">${esc(v.name || 'Ship')}</div><div class="muted small">${esc([v.manufacturer, nice(v.type)].filter(Boolean).join(' · '))}</div></div><div class="dchips">`;
  if (mm) h += `<span class="dchip mode ${mm.spooled ? 'on' : 'warn'}">${{ navigation: 'NAV', scm: 'SCM', stealth: 'STEALTH' }[mm.mode] || '—'}${mm.spooled ? '' : ' · spooling'}</span>`;
  h += chip(st.is_landed ? 'Landed' : 'Flying', st.is_landed ? null : true);
  if (st.gear) h += chip('Gear ' + nice(st.gear).toLowerCase(), st.gear === 'deployed' ? true : null);
  h += chip('Lights', v.lights_enabled);
  if (v.doors) h += chip('Doors ' + (v.doors.open_state || '—'), v.doors.open_state === 'opened' ? false : null) + chip(v.doors.lock_state === 'locked' ? 'Locked' : 'Unlocked', v.doors.lock_state === 'locked');
  h += '</div></div>';

  h += `<div class="dread">
    <div class="dcard big"><span>Speed</span><b>${n0(ins.speed)}</b><small>m/s</small></div>
    <div class="dcard"><span>${alt != null ? 'Altitude' : 'Radar alt'}</span><b>${alt != null ? n0(alt) : n0(ins.radar_altitude)}</b><small>m${alt != null && ins.radar_altitude ? ` · AGL ${n0(ins.radar_altitude)}` : ''}</small></div>
    <div class="dcard"><span>Vertical</span><b>${vsi == null ? '—' : (vsi > 0.5 ? '▲ ' : vsi < -0.5 ? '▼ ' : '') + n1(Math.abs(vsi))}</b><small>m/s</small></div>
    <div class="dcard"><span>Heading</span><b>${ins.heading == null ? '—' : String(Math.round(ins.heading) % 360).padStart(3, '0') + '°'}</b>${compass(ins.heading)}</div>
    <div class="dcard"><span>G-force</span><b>${ins.g_meter ? n1(ins.g_meter.current) : '—'}</b><small>${ins.g_meter ? `max ${n1(ins.g_meter.max)} g` : 'g'}</small></div>
  </div>`;

  const faces = shieldDiagram(sh.faces || []);
  const boost = ins.boost;
  h += `<div class="dbars">
    ${bar('Hull', v.health)}
    ${bar('Shields', sh.level)}
    ${bar('Hydrogen', ins.hydrogen_fuel)}
    ${ins.quantum_fuel != null ? bar('Quantum fuel', ins.quantum_fuel) : ''}
    ${boost ? bar('Boost' + (boost.engaged ? ' · engaged' : '') + (boost.critical ? ' · critical' : ''), boost.reserves) : ''}
  </div>`;

  h += `<div class="dgrid">
    ${(sh.faces || []).length ? `<div class="dpanel dhud"><h4>Shields</h4>${shieldHUD(sh.faces, sh.level, v.health)}</div>` : ''}
    <div class="dpanel"><h4>Warnings</h4><div class="dlamps">${LAMPS.map(([k, l]) => `<span class="dlamp ${lamp(an[k])}" title="${esc(nice(an[k] || 'no data'))}">${l}</span>`).join('')}</div></div>`;
  if (pw) {
    h += `<div class="dpanel"><h4>Power</h4><div class="dchips">${[['powerplants', 'Power plant'], ['engines', 'Engines'], ['weapons', 'Weapons'], ['shield_generators', 'Shields'], ['coolers', 'Coolers'], ['life_support', 'Life support'], ['sensors', 'Sensors'], ['gravity_generators', 'Gravity'], ['shield_emitters', 'Emitters']]
      .map(([k, l]) => chip(l, pw[k])).join('')}</div></div>`;
  }
  h += `<div class="dpanel"><h4>Flight assists</h4><div class="dchips">${[['ifcs_coupled', 'Coupled'], ['ifcs_cruise_mode', 'Cruise'], ['ifcs_speed_limiter', 'Speed limiter'], ['ifcs_g_safe', 'G-Safe'], ['ifcs_esp', 'ESP'], ['ifcs_proximity_assist', 'Prox assist'], ['ifcs_stability', 'Stability'], ['ifcs_gravity_compensation', 'Grav comp'], ['ifcs_wind_compensation', 'Wind comp']]
    .filter(([k]) => set[k]).map(([k, l]) => chip(l, act(k), set[k].enabled ? '' : 'not available')).join('') || '<span class="muted small">No data</span>'}</div></div>`;
  if (qt && (qt.state && !['off', 'idle'].includes(qt.state) || qt.destination)) {
    h += `<div class="dpanel"><h4>Quantum</h4><div class="dq"><b>${esc(nice(qt.state))}</b>${qt.destination ? ` → ${esc(qt.destination.display_name || qt.destination.id)}` : ''}</div>
      ${qt.state === 'aligning' ? bar('Spool', qt.spool_ratio) + bar('Calibration', qt.calibration_ratio) : ''}
      <div class="muted small">ETA ${dur(qt.eta_seconds)} · ${dist(qt.remaining_distance_m)}</div></div>`;
  }
  if (w && ((w.weapons || []).length || (w.countermeasures || []).length)) {
    h += `<div class="dpanel"><h4>Weapons${w.preset_name ? ` · ${esc(w.preset_name)}` : ''}</h4><div class="dweap">${(w.weapons || []).map((x) =>
      `<div><span class="dot ${x.ready_to_fire ? 'ok' : x.is_powered ? 'warn' : 'bad'}"></span>${esc(x.name || 'Weapon')}<small class="muted">${x.ready_to_fire ? 'ready' : x.is_powered ? 'powered' : 'off'}${x.contained_in_preset ? '' : ' · not in preset'}</small></div>`).join('')}</div>
      ${(w.countermeasures || []).length ? `<div class="dchips" style="margin-top:6px">${w.countermeasures.map((c) => `<span class="dchip">${esc(nice(c.type))}: <b>${n0(c.amount)}</b></span>`).join('')}</div>` : ''}</div>`;
  }
  h += '</div>';
  box.innerHTML = h;
}

let busy = false;
async function tick() {
  if (busy || document.hidden || box.offsetParent === null) return; // only while the dashboard is on screen
  busy = true;
  try {
    const r = await fetch('/api/ship', { cache: 'no-store' });
    if (r.status === 401) { location.reload(); return; }
    render(await r.json());
  } catch { /* the app is closing or restarting */ } finally { busy = false; }
}
setInterval(tick, 200);
tick();
})();
