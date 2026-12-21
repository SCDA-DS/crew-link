import { CONDITION_LABEL, EVENT_LABEL, ago, ageSec, condition, contractText, quantumText, seatLabel, shipWarnings, whereText, type CrewEvent, type LiveRow, shardLabel } from './model';
import { Heartbeat } from './Heartbeat';

function Bar({ label, pct, tone }: { label: string; pct: number | null | undefined; tone?: string }) {
  if (pct == null) return null;
  const v = Math.max(0, Math.min(100, pct));
  return (
    <div className="cl-bar" aria-label={`${label} ${Math.round(v)}%`}>
      <span>{label}</span>
      <div className="cl-bar-track"><div className={`cl-bar-fill ${tone ?? ''}`} style={{ width: `${v}%` }} /></div>
      <b>{Math.round(v)}%</b>
    </div>
  );
}

const nice = (s?: string) => (s ? s.replace(/_/g, ' ') : '');

const FACES: Record<number, string[]> = { 2: ['F', 'B'], 4: ['F', 'B', 'L', 'R'] };
/** " (F 90 · B 40 · L 10 · R 55)" — shield faces come Front, Back, Left, Right. */
export function faceText(f?: number[]): string {
  const n = f && FACES[f.length];
  return n ? ` (${f!.map((x, i) => `${n[i]} ${Math.round(x)}`).join(' · ')})` : '';
}

export function MemberCard({ row, name, now, open, onToggle, events, squadColor, sameShard }: {
  row: LiveRow; name: string; now: number; open: boolean; onToggle: () => void; events: CrewEvent[]; squadColor?: string; sameShard?: boolean;
}) {
  const s = row.status ?? {};
  const c = condition(row, now);
  const v = s.vitals;
  const hp = v?.health_pct;
  const where = whereText(s);
  const seat = seatLabel(s.seat);
  const warn = shipWarnings(s);
  const sh = s.ship;
  const mine = events.filter((e) => e.user_id === row.user_id).slice(0, 8);
  return (
    <article className={`cl-card ${c}${open ? ' open' : ''}`} style={squadColor ? { borderTopColor: squadColor } : undefined} data-testid={`card-${name}`}>
      <button type="button" className="cl-card-head" onClick={onToggle} aria-expanded={open}>
        <span className="cl-name">
          <strong>{name}</strong>
          {s.player_name && s.player_name !== name && <small>{s.player_name}</small>}
          {sameShard && <span className="cl-shard same" title={s.shard}>Same shard</span>}
        </span>
        <span className={`cl-state ${c}`}>{CONDITION_LABEL[c]}</span>
      </button>
      <div className="cl-vitals">
        <div className="cl-hr">
          <Heartbeat bpm={v?.heart_rate} condition={c} />
          <span className="cl-bpm"><b>{v?.heart_rate ? Math.round(v.heart_rate) : '—'}</b> bpm</span>
        </div>
        <Bar label="Health" pct={hp} tone={hp != null && hp < 25 ? 'bad' : hp != null && hp < 60 ? 'warn' : 'good'} />
        {!s.ship?.name && seat?.ship && s.locomotion === 'seated' && (
          <div className="cl-ship"><span>🚀 {seat.ship}{seat.seat ? ` · ${seat.seat}` : ''}</span></div>
        )}
        {s.ship?.name && (
          <div className="cl-ship">
            <span>🚀 {s.ship.name}{s.crew_role ? ` · ${nice(s.crew_role)}` : ''}</span>
            <span className="cl-ship-nums">{s.ship.hull_pct != null && <>Hull {Math.round(s.ship.hull_pct)}%</>}{s.ship.shields_pct != null && <> · Shields {Math.round(s.ship.shields_pct)}%{faceText(s.ship.shield_faces_pct)}</>}</span>
          </div>
        )}
        {warn.length > 0 && (
          <div className="cl-warn" role="status">
            {warn.slice(0, 3).map((w) => <span key={w.key} className={w.major ? 'major' : ''}>⚠ {w.label}</span>)}
          </div>
        )}
        {sh?.h2_fuel_pct != null && sh.h2_fuel_pct < 25 && <Bar label="H₂ fuel" pct={sh.h2_fuel_pct} tone={sh.h2_fuel_pct < 10 ? 'bad' : 'warn'} />}
        <div className="cl-meta">
          <span>{where ? `📍 ${where}` : ' '}</span>
          <span className="cl-age">{ago(ageSec(row, now))}</span>
        </div>
      </div>
      {open && (
        <div className="cl-more">
          <dl>
            {v?.oxygen_pct != null && <div><dt>Oxygen</dt><dd>{Math.round(v.oxygen_pct)}%</dd></div>}
            {v?.body_temp != null && <div><dt>Body temp</dt><dd>{v.body_temp.toFixed(1)}°</dd></div>}
            {v?.hunger_pct != null && <div><dt>Food</dt><dd>{Math.round(v.hunger_pct)}%</dd></div>}
            {v?.thirst_pct != null && <div><dt>Water</dt><dd>{Math.round(v.thirst_pct)}%</dd></div>}
            {v?.health != null && <div><dt>Health</dt><dd>{Math.round(v.health)} / {Math.round(v.health_max ?? 100)}</dd></div>}
            {s.locomotion && <div><dt>On</dt><dd>{nice(s.locomotion)}</dd></div>}
            {s.seat && <div><dt>Seat</dt><dd>{seat ? [seat.ship, seat.seat].filter(Boolean).join(' · ') : s.seat}</dd></div>}
            {s.operator_mode && s.operator_mode !== 'inactive' && <div><dt>Mode</dt><dd>{nice(s.operator_mode)}</dd></div>}
            {sh?.landed != null && <div><dt>Ship</dt><dd>{sh.landed ? 'Landed' : 'Flying'}</dd></div>}
            {sh?.speed != null && !sh.landed && <div><dt>Speed</dt><dd>{Math.round(sh.speed)} m/s</dd></div>}
            {sh?.altitude != null && !sh.landed && sh.altitude > 0 && <div><dt>Altitude</dt><dd>{sh.altitude >= 10000 ? `${(sh.altitude / 1000).toFixed(1)} km` : `${Math.round(sh.altitude)} m`}</dd></div>}
            {sh?.h2_fuel_pct != null && <div><dt>H₂ fuel</dt><dd>{Math.round(sh.h2_fuel_pct)}%</dd></div>}
            {sh?.qt_fuel_pct != null && <div><dt>QT fuel</dt><dd>{Math.round(sh.qt_fuel_pct)}%</dd></div>}
            {s.ship?.quantum?.state && <div><dt>Quantum</dt><dd>{quantumText(s.ship.quantum)}</dd></div>}
            {s.location?.path?.length ? <div className="wide"><dt>Location</dt><dd>{s.location.path.join(' › ')}{s.location.armistice ? ' · armistice' : ''}</dd></div> : null}
            {s.location?.jurisdiction && <div><dt>Jurisdiction</dt><dd>{s.location.jurisdiction}</dd></div>}
            {s.environment && <div className="wide"><dt>Outside</dt><dd>{s.environment.temp != null ? `${Math.round(s.environment.temp)}°` : ''}{s.environment.breathable === false ? ' · not breathable' : ' · breathable'}{s.environment.radiation ? ` · radiation ${s.environment.radiation}` : ''}</dd></div>}
            {s.contract?.title && <div className="wide"><dt>Contract</dt><dd>{contractText(s.contract, Date.now())}</dd></div>}
            {s.crimestat != null && <div><dt>CrimeStat</dt><dd>{s.crimestat}</dd></div>}
            {s.shard && <div><dt>Shard</dt><dd title={s.shard}>{shardLabel(s.shard)}</dd></div>}
          </dl>
          <h4>Recent</h4>
          {mine.length ? (
            <ul className="cl-events">{mine.map((e) => <li key={e.id}><span className="muted">{ago(ageSec({ updated_at: e.at }, now))}</span> {EVENT_LABEL[e.kind] ?? e.kind}{e.detail?.location ? ` · ${e.detail.location}` : ''}</li>)}</ul>
          ) : <p className="muted small">Nothing in the last two days.</p>}
        </div>
      )}
    </article>
  );
}
