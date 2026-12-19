// Ship controls — shared by the Crew Link page on this PC and the paired-tablet page.
// A game action is sent only when the player presses a button here.
(() => {
const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
async function ctlApi(path, body) {
  const r = await fetch(path, { method: 'POST', headers: { 'X-CrewLink': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(body ?? {}) });
  const j = await r.json().catch(() => null);
  if (!r.ok) throw new Error((j && j.error) || 'Something went wrong');
  return j;
}
// ---------------------------------------------------------------- Ship controls
let C = null, ctlSig = '', allSig = '', ctlMsgTimer = 0;
const nice = (a) => a.replace(/^v_|^pc_|^foip_/, '').replace(/_/g, ' ').replace(/\b(ifcs|vtol|esp|hud|qt|atls|geo|pit|hmd|vr)\b/gi, (w) => w.toUpperCase()).replace(/\b\w/, (c) => c.toUpperCase());
function tileHTML(name, label, holdable, isFav) {
  return `<button class="tile${holdable ? ' hold' : ''}" data-act="${esc(name)}" data-hold="${holdable ? 1 : 0}" title="${esc(name)}">
    <span class="star${isFav ? ' fav' : ''}" data-star="${esc(name)}">${isFav ? '★' : '☆'}</span>
    <span class="lbl">${esc(label)}</span><span class="st"></span></button>`;
}
function ctlNote(text, bad) {
  const el = $('ctlMsg'); el.className = 'small ' + (bad ? 'err' : 'muted'); el.textContent = text;
  clearTimeout(ctlMsgTimer); if (text && bad) ctlMsgTimer = setTimeout(() => ctlNote(baseNote()), 5000);
}
function baseNote() {
  if (!C) return '';
  if (!C.connected) return 'Connect to the game first (see Game above).';
  if (C.error) return C.error;
  return '';
}
function buildControls() {
  const acts = Object.fromEntries((C.actions || []).map((a) => [a.name, a]));
  const favs = C.favourites || [];
  const byAct = Object.fromEntries((C.controls || []).map((c) => [c.action, c]));
  const sig = JSON.stringify([favs, (C.controls || []).map((c) => c.id), Object.keys(acts).length]);
  if (sig !== ctlSig) {
    ctlSig = sig;
    let h = '';
    if (favs.length) {
      h += '<div class="grp">Favourites</div><div class="tiles">' +
        favs.map((n) => tileHTML(n, byAct[n]?.label || nice(n), acts[n]?.holdable, true)).join('') + '</div>';
    }
    const groups = {};
    for (const c of C.controls || []) (groups[c.group] ||= []).push(c);
    for (const [g, list] of Object.entries(groups)) {
      h += `<div class="grp">${esc(g)}</div><div class="tiles">` +
        list.map((c) => tileHTML(c.action, c.label, acts[c.action]?.holdable, favs.includes(c.action))).join('') + '</div>';
    }
    $('ctlGroups').innerHTML = h;
  }
  // live state only — the buttons themselves stay put so a press isn't lost
  for (const el of $('ctlGroups').querySelectorAll('.tile')) {
    const c = byAct[el.dataset.act];
    const st = el.querySelector('.st');
    el.classList.toggle('on', c?.on === true);
    el.classList.toggle('off', c?.on === false);
    st.textContent = c ? (c.on === true ? 'ON' : c.on === false ? 'OFF' : '—') : '';
    el.disabled = !C.connected || !!C.error;
  }
}
function buildAll(force) {
  const list = C?.actions || [];
  $('allCount').textContent = list.length;
  const q = $('actSearch').value.trim().toLowerCase();
  const sig = JSON.stringify([list.length, q, C?.favourites]);
  if (!force && sig === allSig) return;
  allSig = sig;
  const favs = C?.favourites || [];
  const groups = {};
  for (const a of list) {
    if (q && !(a.name.toLowerCase().includes(q) || nice(a.name).toLowerCase().includes(q) || a.category.toLowerCase().includes(q))) continue;
    (groups[a.category || 'Other'] ||= []).push(a);
  }
  $('allActs').innerHTML = Object.entries(groups).map(([g, l]) =>
    `<div class="grp">${esc(g)}</div><div class="tiles">${l.map((a) => tileHTML(a.name, nice(a.name), a.holdable, favs.includes(a.name))).join('')}</div>`
  ).join('') || '<p class="muted small">No actions yet.</p>';
  const byAct = Object.fromEntries((C?.controls || []).map((c) => [c.action, c]));
  for (const el of $('allActs').querySelectorAll('.tile')) {
    el.disabled = !C?.connected || !!C?.error;
    const c = byAct[el.dataset.act];
    if (c) { el.classList.toggle('on', c.on === true); el.querySelector('.st').textContent = c.on === true ? 'ON' : c.on === false ? 'OFF' : ''; }
  }
}
async function refreshControls() {
  let r;
  try { r = await fetch('/api/controls', { cache: 'no-store' }); } catch { return; }
  if (r.status === 401) { location.reload(); return; } // tablet unpaired on the PC
  try { C = await r.json(); } catch { return; }
  buildControls();
  if ($('allDet').open) buildAll(false); else $('allCount').textContent = (C.actions || []).length;
  if (!$('ctlMsg').classList.contains('err') || !ctlMsgTimer) ctlNote(baseNote(), !!(C.error));
}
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
    try { await ctlApi('/api/favourite', { Name: name, On: !(C?.favourites || []).includes(name) }); } catch (err) { ctlNote(err.message, true); }
    ctlSig = ''; allSig = ''; refreshControls();
    return;
  }
  const t = e.target.closest('.tile'); if (!t || t.disabled || !downAt.has(t)) return;
  const held = Math.round(performance.now() - downAt.get(t)); downAt.delete(t);
  const hold = t.dataset.hold === '1' && held > 300 ? Math.min(held, 10000) : 0;
  t.classList.remove('bad'); t.classList.add('sent');
  try { await ctlApi('/api/trigger', { Name: t.dataset.act, HoldMs: hold }); ctlNote(''); }
  catch (err) { t.classList.add('bad'); ctlNote(nice(t.dataset.act) + ': ' + err.message, true); }
  setTimeout(() => t.classList.remove('sent', 'bad'), 600);
});
// Keyboard (Enter / Space on a focused button) sends a plain press.
document.addEventListener('click', async (e) => {
  if (e.detail !== 0) return;
  const t = e.target.closest('.tile'); if (!t || t.disabled) return;
  try { await ctlApi('/api/trigger', { Name: t.dataset.act, HoldMs: 0 }); ctlNote(''); }
  catch (err) { ctlNote(nice(t.dataset.act) + ': ' + err.message, true); }
});
$('allDet')?.addEventListener('toggle', () => buildAll(true));
document.addEventListener('contextmenu', (e) => { if (e.target.closest('.tile')) e.preventDefault(); });
setInterval(() => { if (!document.hidden) refreshControls(); }, 400);
refreshControls();
$('actSearch')?.addEventListener('input', () => buildAll(true));
})();
