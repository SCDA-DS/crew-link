// Ship controls — shared by the Crew Link page on this PC and the paired-tablet page.
// A game action is sent only when the player presses a button here.
//
// Buttons are sorted into tabs (Flight, Power, Doors & Lights, Weapons, Mining…). The game says whether you are seated
// in a ship or on foot, and which operator mode you're in, so only the tabs that make sense are shown and the right
// one opens by itself (mining mode → Mining). "Show all" shows every tab.
(() => {
const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
async function ctlApi(path, body) {
  const r = await fetch(path, { method: 'POST', headers: { 'X-CrewLink': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(body ?? {}) });
  const j = await r.json().catch(() => null);
  if (!r.ok) throw new Error((j && j.error) || 'Something went wrong');
  return j;
}
const nice = (a) => a.replace(/^v_|^pc_|^foip_/, '').replace(/_/g, ' ')
  .replace(/\b(ifcs|vtol|esp|hud|qt|atls|geo|pit|hmd|vr|mfd|esp|ui)\b/gi, (w) => w.toUpperCase()).replace(/\b\w/, (c) => c.toUpperCase());

// ---------------------------------------------------------------- tabs
// [id, label, where it's shown: ship | foot | any]
const TABS = [
  ['fav', '★ Favourites', 'any'],
  ['flight', 'Flight', 'ship'],
  ['power', 'Power', 'ship'],
  ['doors', 'Doors & Lights', 'ship'],
  ['weapons', 'Weapons', 'ship'],
  ['mining', 'Mining', 'ship'],
  ['salvage', 'Salvage', 'ship'],
  ['scanning', 'Scanning', 'ship'],
  ['seat', 'Seat & Views', 'ship'],
  ['player', 'Player', 'foot'],
  ['emotes', 'Emotes', 'foot'],
  ['comms', 'Comms & VR', 'any'],
  ['other', 'Other', 'any'],
];
const GROUP_TAB = { 'Engineering': 'power', 'Doors & lights': 'doors', 'Flight': 'flight', 'Weapon settings': 'weapons' };
// Checked in order against "<category> <action name>"; the game's categories are its keybinding sections.
const RULES = [
  ['emotes', /emote/],
  ['comms', /foip|voip|hmd|\bvr\b|_vr|head_?track|headtrack|theater|recenter|channel|comms|chat/],
  ['mining', /mining|atls|geo_|volatile/],
  ['salvage', /salvage|scraper|fracture|disintegrat|focus_head|beam_spacing/],
  ['scanning', /scan|radar|ping/],
  ['weapons', /weapon|missile|defensive|countermeasure|decoy|noise|target|turret|gimbal|pip|stagger|gunner/],
  ['power', /power|cooler|shield|engineering/],
  ['doors', /light|door|lock/],
  ['flight', /spaceship_movement|movement|ifcs|quantum|landing|vtol|docking|throttle|speed_limiter|cruise|flight|afterburner|boost|brake|decoupl|gsafe|g_safe|esp/],
  ['seat', /seat|view|hud|camera|mfd|eject|exit|look|zoom|mobiglas_vehicle|vehicle_general|spaceship_general/],
  ['player', /^player|prone|eva|incapacitat|helmet|pit|inventory|mobiglas|tractor|stopwatch|crouch|jump|holster|reload|flashlight|interact|medical|heal/],
];
function tabFor(a, ctl) {
  if (ctl && GROUP_TAB[ctl.group]) return GROUP_TAB[ctl.group];
  const key = `${(a.category || '').toLowerCase()} ${a.name.toLowerCase()}`;
  for (const [tab, re] of RULES) if (re.test(key)) return tab;
  return a.name.startsWith('v_') ? 'seat' : 'other';
}
// The tab to open for where you are.
function suggestedTab(ctx) {
  if (!ctx || !ctx.mode) return null;
  if (ctx.mode === 'foot') return 'player';
  if (ctx.mode !== 'ship') return null;
  const op = ctx.operator || '';
  if (op === 'mining') return 'mining';
  if (op === 'salvage') return 'salvage';
  if (op === 'scanning') return 'scanning';
  if (['combat', 'turret', 'missile'].includes(op) || ctx.role === 'gunner') return 'weapons';
  return 'flight';
}
function contextText(ctx) {
  if (!C?.connected) return 'Not connected to the game';
  if (!ctx || !ctx.mode) return 'Waiting for game data';
  if (ctx.mode === 'menu') return 'In a menu';
  if (ctx.mode === 'foot') return ctx.locomotion === 'eva' ? 'On foot · EVA' : 'On foot';
  const bits = ['In ' + (ctx.vehicle || 'a ship')];
  if (ctx.role) bits.push(nice(ctx.role));
  if (ctx.operator && !['inactive', 'flight'].includes(ctx.operator)) bits.push(nice(ctx.operator) + ' mode');
  return bits.join(' · ');
}

// ---------------------------------------------------------------- state
let C = null, active = null, pickedAt = 0, lastCtxKey = '', showAll = false, query = '', domSig = '', msgTimer = 0;
try { showAll = localStorage.getItem('crewlink.showAll') === '1'; } catch {}

function items() {
  const acts = C?.actions || [];
  const byAct = Object.fromEntries((C?.controls || []).map((c) => [c.action, c]));
  const known = new Set(acts.map((a) => a.name));
  const out = [];
  // paired controls first (live state), then everything else the game offers
  for (const c of C?.controls || []) {
    const a = acts.find((x) => x.name === c.action) || { name: c.action, category: '', holdable: false };
    out.push({ name: c.action, label: c.label, holdable: a.holdable, ctl: c, tab: tabFor(a, c) });
  }
  const seen = new Set(out.map((i) => i.name));
  for (const a of acts) if (!byAct[a.name] && !seen.has(a.name) && seen.add(a.name)) out.push({ name: a.name, label: nice(a.name), holdable: a.holdable, tab: tabFor(a) });
  return { list: out, known };
}
function visibleTabs(list, mode) {
  const has = new Set(list.map((i) => i.tab));
  return TABS.filter(([id, , where]) => {
    if (id === 'fav') return (C?.favourites || []).length > 0;
    if (!has.has(id)) return false;
    if (showAll || !mode || mode === 'menu') return true;
    return where === 'any' || where === mode;
  });
}

function tileHTML(it, favs) {
  const fav = favs.includes(it.name);
  return `<button class="tile${it.holdable ? ' hold' : ''}" data-act="${esc(it.name)}" data-hold="${it.holdable ? 1 : 0}" title="${esc(it.name)}">
    <span class="star${fav ? ' fav' : ''}" data-star="${esc(it.name)}">${fav ? '★' : '☆'}</span>
    <span class="lbl">${esc(it.label)}</span><span class="st"></span></button>`;
}
function note(text, bad) {
  const el = $('ctlMsg'); if (!el) return;
  el.className = 'small ' + (bad ? 'err' : 'muted'); el.textContent = text;
  clearTimeout(msgTimer); if (text && bad) msgTimer = setTimeout(() => note(baseNote()), 5000);
}
function baseNote() {
  if (!C) return '';
  if (!C.connected) return 'Connect to the game first.';
  return C.error || '';
}

function render() {
  const ctx = C?.context || {};
  const { list } = items();
  const favs = C?.favourites || [];
  const tabs = visibleTabs(list, ctx.mode);

  // Follow the game: when you change seat or operator mode, open the matching tab (unless you just picked one).
  const ctxKey = `${ctx.mode}|${ctx.operator}|${ctx.role}`;
  if (ctxKey !== lastCtxKey) {
    lastCtxKey = ctxKey;
    const s = suggestedTab(ctx);
    if (s && tabs.some(([id]) => id === s) && Date.now() - pickedAt > 15000) active = s;
  }
  if (!tabs.some(([id]) => id === active)) active = tabs.find(([id]) => id !== 'fav')?.[0] || tabs[0]?.[0] || null;

  const shown = query
    ? list.filter((i) => `${i.name} ${i.label}`.toLowerCase().includes(query))
    : active === 'fav' ? favs.map((n) => list.find((i) => i.name === n) || { name: n, label: nice(n), holdable: false })
    : list.filter((i) => i.tab === active);

  const sig = JSON.stringify([tabs.map((t) => t[0]), active, query, favs, shown.map((i) => i.name), showAll]);
  if (sig !== domSig) {
    domSig = sig;
    const counts = {};
    for (const i of list) counts[i.tab] = (counts[i.tab] || 0) + 1;
    $('ctlTabs').innerHTML = tabs.map(([id, label]) =>
      `<button class="ctab${id === active && !query ? ' active' : ''}" data-tab="${id}">${esc(label)}<span>${id === 'fav' ? favs.length : counts[id] || 0}</span></button>`).join('');
    $('ctlGrid').innerHTML = shown.length ? `<div class="tiles">${shown.map((i) => tileHTML(i, favs)).join('')}</div>`
      : `<p class="muted small">${query ? 'No actions match.' : C?.connected ? 'Nothing here yet.' : ''}</p>`;
  }
  $('ctlCtx').textContent = contextText(ctx);
  $('ctlAll').classList.toggle('on', showAll);
  // live state only — the buttons stay put so a press isn't lost
  const byAct = Object.fromEntries((C?.controls || []).map((c) => [c.action, c]));
  for (const el of $('ctlGrid').querySelectorAll('.tile')) {
    const c = byAct[el.dataset.act];
    el.classList.toggle('on', c?.on === true);
    el.classList.toggle('off', c?.on === false);
    el.querySelector('.st').textContent = c ? (c.on === true ? 'ON' : c.on === false ? 'OFF' : '—') : '';
    el.disabled = !C?.connected || !!C?.error;
  }
}

async function refresh() {
  let r;
  try { r = await fetch('/api/controls', { cache: 'no-store' }); } catch { return; }
  if (r.status === 401) { location.reload(); return; } // tablet was unpaired on the PC
  try { C = await r.json(); } catch { return; }
  render();
  if (!$('ctlMsg').classList.contains('err') || !msgTimer) note(baseNote(), !!C.error);
}

// ---------------------------------------------------------------- input
document.addEventListener('click', (e) => {
  const tab = e.target.closest('[data-tab]');
  if (tab) { active = tab.dataset.tab; pickedAt = Date.now(); query = ''; if ($('ctlSearch')) $('ctlSearch').value = ''; domSig = ''; render(); }
});
$('ctlAll')?.addEventListener('click', () => {
  showAll = !showAll; try { localStorage.setItem('crewlink.showAll', showAll ? '1' : '0'); } catch {}
  domSig = ''; render();
});
$('ctlSearch')?.addEventListener('input', (e) => { query = e.target.value.trim().toLowerCase(); domSig = ''; render(); });

// A press sends one action. Holdable actions are held in game for as long as you held the button (10 s at most).
const downAt = new WeakMap();
document.addEventListener('pointerdown', (e) => {
  const t = e.target.closest('.tile'); if (!t || e.target.closest('[data-star]')) return;
  downAt.set(t, performance.now());
});
document.addEventListener('pointerup', async (e) => {
  const star = e.target.closest('[data-star]');
  if (star) {
    const name = star.dataset.star;
    try { await ctlApi('/api/favourite', { Name: name, On: !(C?.favourites || []).includes(name) }); } catch (err) { note(err.message, true); }
    domSig = ''; refresh();
    return;
  }
  const t = e.target.closest('.tile'); if (!t || t.disabled || !downAt.has(t)) return;
  const held = Math.round(performance.now() - downAt.get(t)); downAt.delete(t);
  const hold = t.dataset.hold === '1' && held > 300 ? Math.min(held, 10000) : 0;
  t.classList.remove('bad'); t.classList.add('sent');
  try { await ctlApi('/api/trigger', { Name: t.dataset.act, HoldMs: hold }); note(''); }
  catch (err) { t.classList.add('bad'); note(nice(t.dataset.act) + ': ' + err.message, true); }
  setTimeout(() => t.classList.remove('sent', 'bad'), 600);
});
// Keyboard (Enter / Space on a focused button) sends a plain press.
document.addEventListener('click', async (e) => {
  if (e.detail !== 0) return;
  const t = e.target.closest('.tile'); if (!t || t.disabled) return;
  try { await ctlApi('/api/trigger', { Name: t.dataset.act, HoldMs: 0 }); note(''); }
  catch (err) { note(nice(t.dataset.act) + ': ' + err.message, true); }
});
document.addEventListener('contextmenu', (e) => { if (e.target.closest('.tile')) e.preventDefault(); });
setInterval(() => { if (!document.hidden) refresh(); }, 400);
refresh();
})();
