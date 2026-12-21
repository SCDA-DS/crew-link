// Shared by the dashboard and the stream overlay.
(() => {
// HUD-style shield display: segmented arcs around a top-down ship (an original design, in the spirit of a ship MFD).
// faces: Front, Back, Left, Right (1, 2 or 4); level: overall 0–1; hull: 0–1.
function shieldHUD(faces, level, hull, size = 240) {
  const n = faces.length;
  const C = 120, R = 96, W = 14;
  const rad = (deg) => ((deg - 90) * Math.PI) / 180; // 0° = up (the ship's nose)
  const pt = (deg, r) => `${(C + r * Math.cos(rad(deg))).toFixed(1)} ${(C + r * Math.sin(rad(deg))).toFixed(1)}`;
  const seg = (a0, a1, r) => `M${pt(a0, r)} A${r} ${r} 0 ${a1 - a0 > 180 ? 1 : 0} 1 ${pt(a1, r)}`;
  // each face covers an arc; it's drawn as lit/unlit segments
  const spans = n === 4 ? [[-42, 42], [138, 222], [228, 312], [48, 132]]   // front, back, left, right
    : n === 2 ? [[-86, 86], [94, 266]] : n === 1 ? [[0, 359.9]] : [];
  const names = n === 4 ? ['F', 'B', 'L', 'R'] : n === 2 ? ['F', 'B'] : [''];
  let arcs = '', labels = '';
  spans.forEach(([a0, a1], i) => {
    const f = Math.max(0, Math.min(1, faces[i] ?? 0));
    const segs = n === 1 ? 36 : n === 2 ? 16 : 9;
    const lit = Math.round(f * segs);
    const col = f >= 0.6 ? 'var(--ok)' : f >= 0.25 ? 'var(--warn)' : 'var(--bad)';
    const gap = 2.2, step = (a1 - a0) / segs;
    for (let k = 0; k < segs; k++) {
      // light from the middle of each face outwards, like a gauge draining from the edges
      const mid = (segs - 1) / 2, order = Math.abs(k - mid);
      const on = order < lit / 2 || (lit === segs);
      arcs += `<path d="${seg(a0 + k * step + gap / 2, a0 + (k + 1) * step - gap / 2, R)}" class="hseg${on ? ' on' : ''}${on && f < 0.25 ? ' low' : ''}"${on ? ` style="stroke:${col}"` : ''}/>`;
    }
    if (names[i]) {
      const am = (a0 + a1) / 2, side = n === 4 && i >= 2;
      const [x, y] = pt(am, side ? R + 14 : R + 24).split(' ');
      const anchor = !side ? 'middle' : i === 2 ? 'end' : 'start';
      labels += `<text x="${x}" y="${y}" class="hlbl" text-anchor="${anchor}"><tspan class="hk">${names[i]}</tspan> <tspan style="fill:${col}">${Math.round(f * 100)}</tspan></text>`;
    }
  });
  const h = hull == null ? null : Math.max(0, Math.min(1, hull));
  const hullCol = h == null ? '#4a6075' : h >= 0.6 ? 'var(--ok)' : h >= 0.25 ? 'var(--warn)' : 'var(--bad)';
  // generic top-down ship outline
  const ship = `<path class="hship" transform="translate(120 104) scale(.72) translate(-120 -115)" d="M120 52 L131 86 L160 118 L162 134 L134 128 L130 160 L142 178 L120 172 L98 178 L110 160 L106 128 L78 134 L80 118 L109 86 Z" style="stroke:${hullCol}"/>`;
  return `<svg class="shud" viewBox="-40 -30 320 300" width="${size}" height="${size}" role="img" aria-label="Shields ${Math.round((level ?? 0) * 100)} percent, hull ${h == null ? 'unknown' : Math.round(h * 100) + ' percent'}">
    <defs><filter id="hglow" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="2.6" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter></defs>
    <circle cx="${C}" cy="${C}" r="${R + W}" class="hring"/><circle cx="${C}" cy="${C}" r="${R - W}" class="hring"/>
    <g filter="url(#hglow)" stroke-width="${W}" fill="none">${arcs}</g>
    ${ship}
    <text x="${C}" y="${C + 50}" class="hval">${level == null ? '—' : Math.round(level * 100) + '%'}</text>
    <text x="${C}" y="${C + 63}" class="hsub">SHIELDS · HULL ${h == null ? '—' : Math.round(h * 100) + '%'}</text>
    ${labels}</svg>`;
}
window.crewShieldHUD = shieldHUD;
})();
