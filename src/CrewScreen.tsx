import { useCallback, useEffect, useMemo, useState } from 'react';
import { Note } from '@orgtools/ui';
import type { CrewApi } from './api';
import { condition, displayName, groupByShard, groupByShip, groupBySquad, needsHelp, sortCrew, visibleRows, type CrewEvent, type Group, type LiveRow, type Member, type Squad } from './model';
import { MemberCard } from './MemberCard';
import { SquadManager } from './Squads';

type View = 'all' | 'ship' | 'squad' | 'shard';

export function CrewScreen({ api, orgId, orgName, canManage, now: fixedNow, meId }: { api: CrewApi; orgId: string; orgName: string; canManage: boolean; now?: number; meId?: string }) {
  const [rows, setRows] = useState<LiveRow[] | null>(null);
  const [events, setEvents] = useState<CrewEvent[]>([]);
  const [members, setMembers] = useState<Member[]>([]);
  const [squads, setSquads] = useState<Squad[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [view, setView] = useState<View>(() => (localStorage.getItem('cl.view') as View) || 'all');
  const [helpOnly, setHelpOnly] = useState(false);
  const [showOffline, setShowOffline] = useState(false);
  const [squadFilter, setSquadFilter] = useState<string>('');
  const [open, setOpen] = useState<Set<string>>(new Set());
  const [managing, setManaging] = useState(false);
  const [tick, setTick] = useState(Date.now());
  const now = fixedNow ?? tick;

  const load = useCallback(async () => {
    try {
      const [l, e] = await Promise.all([api.live(orgId), api.events(orgId)]);
      setRows(l);
      setEvents(e);
      setError(null);
    } catch (err) {
      setError((err as Error).message);
    }
  }, [api, orgId]);

  const loadSquads = useCallback(async () => {
    try {
      setSquads(await api.squads(orgId));
    } catch {
      /* optional */
    }
  }, [api, orgId]);

  useEffect(() => {
    setRows(null);
    void load();
    void loadSquads();
    api.members(orgId).then(setMembers, () => setMembers([]));
    const unsub = api.subscribe(orgId, () => void load());
    const poll = setInterval(() => void load(), 5000); // also covers a dropped realtime connection
    return () => {
      unsub();
      clearInterval(poll);
    };
  }, [api, orgId, load, loadSquads]);

  useEffect(() => {
    if (fixedNow) return;
    const t = setInterval(() => setTick(Date.now()), 1000);
    return () => clearInterval(t);
  }, [fixedNow]);

  useEffect(() => {
    try {
      localStorage.setItem('cl.view', view);
    } catch {
      /* ignore */
    }
  }, [view]);

  const byId = useMemo(() => new Map(members.map((m) => [m.user_id, m])), [members]);
  const shown = useMemo(() => {
    let r = visibleRows(rows ?? [], now, showOffline);
    if (helpOnly) r = r.filter((x) => needsHelp(condition(x, now)));
    if (squadFilter) {
      const sq = squads.find((s) => s.id === squadFilter);
      r = r.filter((x) => sq?.members.includes(x.user_id));
    }
    return sortCrew(r, byId, now);
  }, [rows, now, showOffline, helpOnly, squadFilter, squads, byId]);

  const live = visibleRows(rows ?? [], now, false);
  const myShard = live.find((r) => r.user_id === meId)?.status?.shard;
  const groups: Group[] = view === 'ship' ? groupByShip(shown) : view === 'squad' ? groupBySquad(shown, squads) : view === 'shard' ? groupByShard(shown, myShard) : [{ key: 'all', label: '', rows: shown }];
  const help = live.filter((r) => needsHelp(condition(r, now)));
  const squadColor = (uid: string) => squads.find((s) => s.members.includes(uid))?.color;
  const toggle = (uid: string) => setOpen((o) => {
    const n = new Set(o);
    if (n.has(uid)) n.delete(uid);
    else n.add(uid);
    return n;
  });

  if (error && !rows) return <Note>Couldn't load your crew: {error}</Note>;
  if (!rows) return <p className="muted">Loading crew…</p>;

  return (
    <div>
      <div className="cl-summary">
        <div><b>{live.length}</b><span>in game</span></div>
        <div className={help.length ? 'alert' : ''}><b>{help.length}</b><span>need help</span></div>
        <div><b>{live.filter((r) => condition(r, now) === 'dead').length}</b><span>dead</span></div>
        <div><b>{new Set(live.map((r) => r.status?.ship?.name).filter(Boolean)).size}</b><span>ships crewed</span></div>
        {myShard && <div className="same"><b>{live.filter((r) => r.user_id !== meId && r.status?.shard === myShard).length}</b><span>on your shard</span></div>}
      </div>

      <div className="cl-toolbar">
        <div className="cl-seg" role="group" aria-label="Group by">
          {(['all', 'ship', 'squad', 'shard'] as View[]).map((v) => (
            <button key={v} type="button" aria-pressed={view === v} className={view === v ? 'on' : ''} onClick={() => setView(v)}>
              {v === 'all' ? 'Everyone' : v === 'ship' ? 'By ship' : v === 'squad' ? 'By squad' : 'By shard'}
            </button>
          ))}
        </div>
        {squads.length > 0 && (
          <select className="ot-select" aria-label="Show squad" value={squadFilter} onChange={(e) => setSquadFilter(e.target.value)}>
            <option value="">All squads</option>
            {squads.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        )}
        <label className="cl-check"><input type="checkbox" checked={helpOnly} onChange={(e) => setHelpOnly(e.target.checked)} /> Needs help only</label>
        <label className="cl-check"><input type="checkbox" checked={showOffline} onChange={(e) => setShowOffline(e.target.checked)} /> Show offline</label>
        <span className="cl-gap" />
        {canManage && <button type="button" className="ot-btn" onClick={() => setManaging(true)}>Manage squads</button>}
      </div>

      {shown.length === 0 && (
        <Note>
          {live.length === 0
            ? `Nobody in ${orgName} is sharing right now. Players run the Crew Link app on their PC and link it to share with ${orgName}.`
            : 'Nobody matches these filters.'}
        </Note>
      )}

      {groups.map((g) => g.rows.length > 0 || view === 'squad' ? (
        <section key={g.key} className="cl-group" aria-label={g.label || 'Crew'}>
          {g.label && <h2 style={g.color ? { borderLeftColor: g.color } : undefined}>{g.label} <span className="muted">{g.rows.length}</span></h2>}
          {g.rows.length === 0 ? <p className="muted small">Nobody from this squad is in game.</p> : (
            <div className="cl-grid">
              {g.rows.map((r) => (
                <MemberCard key={r.user_id} row={r} name={displayName(r, byId)} now={now} open={open.has(r.user_id)} onToggle={() => toggle(r.user_id)} events={events} squadColor={squadColor(r.user_id)} sameShard={!!myShard && r.user_id !== meId && r.status?.shard === myShard} />
              ))}
            </div>
          )}
        </section>
      ) : null)}

      {managing && <SquadManager api={api} orgId={orgId} squads={squads} members={members} onClose={() => setManaging(false)} onChanged={loadSquads} />}
    </div>
  );
}
