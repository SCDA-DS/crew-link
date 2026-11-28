import { useState } from 'react';
import { Button } from '@orgtools/ui';
import type { CrewApi } from './api';
import type { Member, Squad } from './model';

const COLORS = ['#3fd0c9', '#ff6b8a', '#e8c35a', '#8ab8ff', '#4ade80', '#c084fc', '#f5b041'];

/** Officers: create squads (sub-teams) and pick who's in them. */
export function SquadManager({ api, orgId, squads, members, onClose, onChanged }: {
  api: CrewApi; orgId: string; squads: Squad[]; members: Member[]; onClose: () => void; onChanged: () => Promise<void> | void;
}) {
  const [editing, setEditing] = useState<Partial<Squad> | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const sorted = [...members].sort((a, b) => a.name.localeCompare(b.name));
  const save = async () => {
    if (!editing?.name?.trim()) return;
    setErr(null);
    try {
      await api.saveSquad({ ...editing, org_id: orgId, name: editing.name.trim() });
      setEditing(null);
      await onChanged();
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  const remove = async (id: string) => {
    setErr(null);
    try {
      await api.deleteSquad(id);
      await onChanged();
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  return (
    <div className="cl-overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="cl-sheet" role="dialog" aria-modal="true" aria-label="Squads">
        <div className="cl-sheet-head"><h2>Squads</h2><button type="button" className="cl-x" aria-label="Close" onClick={onClose}>×</button></div>
        <p className="muted small">Group your crew into sub-teams — medics, gunners, ground team — to watch them together.</p>
        {!editing && (
          <>
            <ul className="cl-squads">
              {squads.map((s) => (
                <li key={s.id}>
                  <span className="cl-swatch" style={{ background: s.color }} />
                  <b>{s.name}</b>
                  <span className="muted small">{s.members.length} member{s.members.length === 1 ? '' : 's'}</span>
                  <span className="cl-gap" />
                  <Button onClick={() => setEditing(s)}>Edit</Button>
                  <Button variant="danger" onClick={() => void remove(s.id)} aria-label={`Delete ${s.name}`}>Delete</Button>
                </li>
              ))}
            </ul>
            <Button variant="primary" onClick={() => setEditing({ name: '', color: COLORS[squads.length % COLORS.length], members: [], sort: squads.length })}>+ New squad</Button>
          </>
        )}
        {editing && (
          <div className="cl-squad-form">
            <label>Name <input className="ot-input" value={editing.name ?? ''} maxLength={40} onChange={(e) => setEditing({ ...editing, name: e.target.value })} placeholder="e.g. Medic Team" /></label>
            <div className="cl-colors" role="group" aria-label="Colour">
              {COLORS.map((c) => (
                <button key={c} type="button" aria-label={`Colour ${c}`} aria-pressed={editing.color === c} className={editing.color === c ? 'on' : ''} style={{ background: c }} onClick={() => setEditing({ ...editing, color: c })} />
              ))}
            </div>
            <fieldset className="cl-members">
              <legend>Members</legend>
              {sorted.map((m) => (
                <label key={m.user_id} className="cl-check">
                  <input type="checkbox" checked={!!editing.members?.includes(m.user_id)}
                    onChange={(e) => setEditing({ ...editing, members: e.target.checked ? [...(editing.members ?? []), m.user_id] : (editing.members ?? []).filter((x) => x !== m.user_id) })} />
                  {m.name}
                </label>
              ))}
            </fieldset>
            <div className="cl-row">
              <Button variant="primary" disabled={!editing.name?.trim()} onClick={() => void save()}>Save squad</Button>
              <Button onClick={() => setEditing(null)}>Cancel</Button>
            </div>
          </div>
        )}
        {err && <p className="cl-err" role="alert">{err}</p>}
      </div>
    </div>
  );
}
