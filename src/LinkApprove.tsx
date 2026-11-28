import { useEffect, useState } from 'react';
import { usePlatform } from '@orgtools/auth';
import { Button, Note } from '@orgtools/ui';
import type { CrewApi, LinkInfo } from './api';

/** The page the desktop app opens: confirm the code matches, pick the org to share with, approve. */
export function LinkApprove({ api, code, onDone }: { api: CrewApi; code: string; onDone: () => void }) {
  const p = usePlatform();
  const [info, setInfo] = useState<LinkInfo | null | undefined>(undefined);
  const [org, setOrg] = useState<string>(() => p.currentOrg?.org.id ?? p.memberships[0]?.org.id ?? '');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  useEffect(() => {
    if (!p.user) return;
    api.linkInfo(code).then(setInfo, (e) => setErr((e as Error).message));
  }, [api, code, p.user]);
  useEffect(() => {
    if (!org && p.memberships[0]) setOrg(p.memberships[0].org.id);
  }, [p.memberships, org]);

  const pretty = `${code.slice(0, 4)}-${code.slice(4)}`;
  if (!p.user) {
    return (
      <div className="cl-link">
        <h1>Link Crew Link</h1>
        <p>Your Crew Link app is asking to link with code <span className="cl-code">{pretty}</span>.</p>
        <p>Sign in with Discord to approve it.</p>
        <Button variant="discord" onClick={() => void p.signIn()}>Sign in with Discord</Button>
      </div>
    );
  }
  if (done) {
    return (
      <div className="cl-link">
        <h1>PC linked ✓</h1>
        <p>Crew Link on your PC will start sharing as soon as you're in game. You can close this tab or go to your crew.</p>
        <Button variant="primary" onClick={onDone}>See my crew</Button>
      </div>
    );
  }
  const approve = async () => {
    setBusy(true);
    setErr(null);
    try {
      await api.approveLink(code, org || null);
      setDone(true);
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="cl-link">
      <h1>Link Crew Link</h1>
      {info === undefined && !err && <p className="muted">Checking the code…</p>}
      {info === null && <Note>That code has expired or doesn't exist. Press "Link this PC" in the app again.</Note>}
      {info && (
        <>
          <p>Check this code matches the one in your Crew Link app:</p>
          <p><span className="cl-code">{pretty}</span></p>
          <p>PC: <b>{info.device_name || 'Unnamed PC'}</b></p>
          <label className="cl-field">
            Share my status with
            <select className="ot-select" value={org} onChange={(e) => setOrg(e.target.value)} aria-label="Share with">
              {p.memberships.map((m) => <option key={m.org.id} value={m.org.id}>{m.org.sc_tag ? `[${m.org.sc_tag}] ` : ''}{m.org.name}</option>)}
              <option value="">Nobody yet (just me)</option>
            </select>
          </label>
          <p className="muted small">Members of that org will see what the app shares: by default your name, vitals, status, location and ship — never your aUEC balance. You can switch any of it off on the app's page, pause, or unlink at any time. <a href="/#app" target="_blank" rel="noreferrer">Full details</a></p>
          <div className="cl-row">
            <Button variant="primary" disabled={busy || info.approved} onClick={() => void approve()}>{busy ? 'Linking…' : 'Approve this PC'}</Button>
            <Button onClick={onDone}>Not me — cancel</Button>
          </div>
        </>
      )}
      {err && <p className="cl-err" role="alert">{err}</p>}
    </div>
  );
}
