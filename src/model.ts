// Crew Link data: what the desktop app sends (see desktop/share.go) and helpers for the squad screen.

export interface Vitals {
  heart_rate?: number;
  health?: number;
  health_max?: number;
  health_pct?: number | null;
  oxygen_pct?: number | null;
  body_temp?: number;
  hunger_pct?: number | null;
  thirst_pct?: number | null;
  intoxication?: number;
}

export interface CrewStatus {
  v?: number;
  player_name?: string;
  game_state?: string;
  life?: 'alive' | 'downed' | 'dead';
  life_since?: string;
  need_medic?: boolean;
  menu_open?: boolean;
  locomotion?: string;
  crew_role?: string;
  seat?: string;
  operator_mode?: string;
  vitals?: Vitals;
  location?: { path?: string[]; jurisdiction?: string; armistice?: boolean };
  ship?: {
    name?: string; manufacturer?: string; type?: string; hull_pct?: number; shields_pct?: number;
    /** Per face, in Front, Back, Left, Right order (1, 2 or 4 entries). */
    shield_faces_pct?: number[];
    quantum?: { state?: string; destination?: string; eta_seconds?: number; remaining_km?: number; spool_pct?: number };
    landed?: boolean; speed?: number; altitude?: number; h2_fuel_pct?: number; qt_fuel_pct?: number;
    /** warning lights that are on, e.g. "hit:major", "misl:minor" */
    warnings?: string[];
  };
  environment?: { temp?: number; radiation?: number; breathable?: boolean };
  contract?: { title?: string; giver?: string; objective?: string; done?: number; total?: number; ends_at?: number };
  crimestat?: number;
  /** The server the player is on (needs Game Telemetry Debug Info in game and the Shard switch in Crew Link). */
  shard?: string;
}

export interface LiveRow { user_id: string; org_id: string | null; player_name: string | null; status: CrewStatus; updated_at: string }
export interface CrewEvent { id: number; user_id: string; kind: string; detail: { location?: string } | null; at: string }
export interface Member { user_id: string; name: string; access: string }
export interface Squad { id: string; org_id: string; name: string; color: string; members: string[]; sort: number }
export interface Device { id: string; name: string; share_org: string | null; created_at: string; last_seen_at: string | null }

/** Seconds since the last report. */
export const ageSec = (r: Pick<LiveRow, 'updated_at'>, now: number) => Math.max(0, (now - new Date(r.updated_at).getTime()) / 1000);
/** No report for 20 s: the app or game probably closed. */
export const STALE_S = 20;
/** Older than this and they're hidden unless you ask to see offline crew. */
export const GONE_S = 10 * 60;

export type Condition = 'medic' | 'dead' | 'downed' | 'critical' | 'hurt' | 'ok' | 'stale';

export function condition(r: LiveRow, now: number): Condition {
  if (ageSec(r, now) > STALE_S) return 'stale';
  const s = r.status ?? {};
  if (s.need_medic) return 'medic';
  if (s.life === 'dead') return 'dead';
  if (s.life === 'downed') return 'downed';
  const h = s.vitals?.health_pct;
  if (h != null && h < 25) return 'critical';
  if (h != null && h < 60) return 'hurt';
  return 'ok';
}

const RANK: Record<Condition, number> = { medic: 0, downed: 1, critical: 2, dead: 3, hurt: 4, ok: 5, stale: 6 };
export const needsHelp = (c: Condition) => c === 'medic' || c === 'downed' || c === 'critical' || c === 'dead';

export const CONDITION_LABEL: Record<Condition, string> = {
  medic: 'Needs a medic', dead: 'Dead', downed: 'Downed', critical: 'Critical', hurt: 'Hurt', ok: 'OK', stale: 'No signal',
};

export function displayName(r: LiveRow, members: Map<string, Member>) {
  return members.get(r.user_id)?.name || r.player_name || r.status?.player_name || 'Unknown';
}

/** People who need help first, then by name. */
export function sortCrew(rows: LiveRow[], members: Map<string, Member>, now: number): LiveRow[] {
  return [...rows].sort((a, b) => RANK[condition(a, now)] - RANK[condition(b, now)] || displayName(a, members).localeCompare(displayName(b, members)));
}

export function visibleRows(rows: LiveRow[], now: number, showOffline: boolean) {
  return rows.filter((r) => showOffline || ageSec(r, now) <= GONE_S);
}

export interface Group { key: string; label: string; color?: string; rows: LiveRow[] }

export function groupByShip(rows: LiveRow[]): Group[] {
  const m = new Map<string, LiveRow[]>();
  for (const r of rows) {
    const k = r.status?.ship?.name || '';
    if (!m.has(k)) m.set(k, []);
    m.get(k)!.push(r);
  }
  return [...m.entries()]
    .sort(([a], [b]) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b)))
    .map(([k, rs]) => ({ key: k || '_', label: k || 'Not in a ship', rows: rs }));
}

/** Friendly shard label: "pub_euw1b_9573427_110" -> "EU West · 9573427-110". */
export function shardLabel(shard: string | undefined): string {
  if (!shard) return '';
  const m = /^pub_([a-z]+)(\d)?([a-z])?_(\d+)_(\d+)$/i.exec(shard);
  if (!m) return shard;
  const region: Record<string, string> = { euw: 'EU West', eue: 'EU East', use: 'US East', usw: 'US West', apse: 'Asia Pacific SE', apne: 'Asia Pacific NE', ap: 'Asia Pacific', au: 'Australia' };
  return `${region[m[1].toLowerCase()] ?? m[1].toUpperCase()} · ${m[4]}-${m[5]}`;
}

export function groupByShard(rows: LiveRow[], myShard?: string): Group[] {
  const m = new Map<string, LiveRow[]>();
  for (const r of rows) {
    const k = r.status?.shard || '';
    if (!m.has(k)) m.set(k, []);
    m.get(k)!.push(r);
  }
  return [...m.entries()]
    .sort(([a, ra], [b, rb]) => (a === myShard ? -1 : b === myShard ? 1 : a === '' ? 1 : b === '' ? -1 : rb.length - ra.length))
    .map(([k, rs]) => ({ key: k || '_', label: k ? `${shardLabel(k)}${k === myShard ? ' — your shard' : ''}` : 'Shard not shared', rows: rs }));
}

export function groupBySquad(rows: LiveRow[], squads: Squad[]): Group[] {
  const placed = new Set<string>();
  const out: Group[] = [...squads].sort((a, b) => a.sort - b.sort || a.name.localeCompare(b.name)).map((s) => {
    const rs = rows.filter((r) => s.members.includes(r.user_id));
    rs.forEach((r) => placed.add(r.user_id));
    return { key: s.id, label: s.name, color: s.color, rows: rs };
  });
  const rest = rows.filter((r) => !placed.has(r.user_id));
  if (rest.length) out.push({ key: '_', label: 'Not in a squad', rows: rest });
  return out;
}

export function whereText(s: CrewStatus) {
  const p = s.location?.path ?? [];
  return p.length ? p.slice(-2).join(' · ') : '';
}

export function ago(sec: number) {
  if (sec < 5) return 'now';
  if (sec < 60) return `${Math.round(sec)}s ago`;
  if (sec < 3600) return `${Math.round(sec / 60)} min ago`;
  return `${Math.round(sec / 3600)} h ago`;
}

export const EVENT_LABEL: Record<string, string> = {
  spawn: 'Spawned', respawn: 'Respawned', downed: 'Downed', dead: 'Died', enter_seat: 'Took a seat', leave_seat: 'Left a seat', need_medic: 'Called for a medic', ok: 'Said they’re OK',
};

/**
 * Seat names come raw from the game, e.g. "RSI_Galaxy_CoPilot_SeatDashboard_932079265829".
 * On 4.10 that's the only hint of which ship someone is in, so make it readable: "RSI Galaxy · Co-pilot".
 */
export function seatLabel(raw?: string): { ship: string; seat: string } | null {
  if (!raw) return null;
  const parts = raw.replace(/_\d{6,}$/, '').split('_').filter((p) => !/^(Seat|SeatDashboard|Dashboard|Seat\d*|Controller)$/i.test(p));
  if (parts.length === 0) return null;
  const roleIdx = parts.findIndex((p) => /^(pilot|copilot|co-pilot|gunner|turret|engineer|crew|passenger|bed|jump)/i.test(p));
  const ship = (roleIdx > 0 ? parts.slice(0, roleIdx) : parts.slice(0, 2)).join(' ');
  const rolePart = roleIdx >= 0 ? parts.slice(roleIdx).join(' ') : parts.slice(2).join(' ');
  const seat = rolePart.replace(/^CoPilot/i, 'Co-pilot').replace(/([a-z])([A-Z])/g, '$1 $2');
  return { ship, seat: seat ? seat[0].toUpperCase() + seat.slice(1).toLowerCase() : '' };
}

const WARNING_LABEL: Record<string, string> = {
  hit: 'Taking hits', misl: 'Missile lock', shld: 'Shields', pwr: 'Power', thr: 'Thrusters', cool: 'Cooling', qdrv: 'Quantum drive', wpn: 'Weapons', radr: 'Radar', prox: 'Proximity',
};

/** Ship warning lights worth showing, most urgent first. */
export function shipWarnings(s: CrewStatus): { key: string; label: string; major: boolean }[] {
  const order = ['hit', 'misl', 'shld', 'pwr', 'thr', 'cool', 'qdrv', 'wpn', 'radr', 'prox'];
  return (s.ship?.warnings ?? [])
    .map((w) => { const [key, sev] = w.split(':'); return { key, label: WARNING_LABEL[key] ?? key, major: sev === 'major' }; })
    .filter((w) => w.key !== 'prox' || w.major)
    .sort((a, b) => order.indexOf(a.key) - order.indexOf(b.key));
}

/** "12s", "4m 05s", "1h 20m" — for quantum ETAs and contract time left. */
export function duration(sec: number): string {
  const s = Math.max(0, Math.round(sec));
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m ${String(s % 60).padStart(2, '0')}s`;
  return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
}

/** Quantum line: "Traveling → Hurston (1m 20s, 1,234,000 km)" or "Aligning 60% → …". */
export function quantumText(q: NonNullable<NonNullable<CrewStatus['ship']>['quantum']>): string {
  const state = (q.state ?? '').replace(/_/g, ' ');
  let t = state.charAt(0).toUpperCase() + state.slice(1);
  if (q.state === 'aligning' && q.spool_pct != null) t += ` ${q.spool_pct}%`;
  if (q.destination) t += ` → ${q.destination}`;
  const extra = [q.eta_seconds ? duration(q.eta_seconds) : '', q.remaining_km ? `${q.remaining_km.toLocaleString()} km` : ''].filter(Boolean);
  return extra.length ? `${t} (${extra.join(', ')})` : t;
}

/** Contract line: "Title — objective (2/5) · Giver · 12m left". */
export function contractText(c: NonNullable<CrewStatus['contract']>, nowMs: number): string {
  let t = c.title ?? '';
  if (c.objective) t += ` — ${c.objective}`;
  if (c.total) t += ` (${c.done ?? 0}/${c.total})`;
  if (c.giver) t += ` · ${c.giver}`;
  if (c.ends_at && c.ends_at > nowMs) t += ` · ${duration((c.ends_at - nowMs) / 1000)} left`;
  return t;
}
