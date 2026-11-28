import { useCallback, useEffect, useState } from 'react';
import { usePlatform } from '@orgtools/auth';
import { Button, Note } from '@orgtools/ui';
import type { CrewApi } from './api';
import { ago, type Device } from './model';
import { Transparency } from './Transparency';

export const DOWNLOAD_URL = '/download/CrewLink.exe';

/** Getting the app, and the PCs you've linked. */
export function Devices({ api, now = Date.now() }: { api: CrewApi; now?: number }) {
  const p = usePlatform();
  const [devices, setDevices] = useState<Device[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const load = useCallback(() => api.devices().then(setDevices, (e) => setErr((e as Error).message)), [api]);
  useEffect(() => {
    if (p.user) void load();
  }, [p.user, load]);
  const act = async (fn: () => Promise<void>) => {
    setErr(null);
    try {
      await fn();
      await load();
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  return (
    <div className="cl-devices">
      <section className="cl-panel">
        <h2>Get the Crew Link app</h2>
        <p>A small Windows app that reads Star Citizen's own telemetry feed — no memory reading, no injection — and shares only what you switch on.</p>
        <ol className="cl-steps">
          <li><a className="ot-btn cl-dl" href={DOWNLOAD_URL} download>⬇ Download CrewLink.exe</a> <span className="muted small">Windows, ~7 MB, nothing to install. Windows may warn it's unrecognised: More info → Run anyway.</span></li>
          <li>Run it. Its page opens in your browser; press <b>Turn on telemetry</b> once, then restart the RSI Launcher and the game.</li>
          <li>Press <b>Link this PC</b> and approve the code here.</li>
          <li>Spawn in — your crew sees you on this screen.</li>
        </ol>
        <p className="muted small">The app shows exactly what it sends, with a switch for each kind of data. See below for everything it reads and shares.</p>
      </section>
      <Transparency />
      <section className="cl-panel">
        <h2>Your linked PCs</h2>
        {!p.user && <p className="muted">Sign in to see your PCs.</p>}
        {p.user && devices?.length === 0 && <p className="muted">No PCs linked yet.</p>}
        {devices && devices.length > 0 && (
          <ul className="cl-devlist">
            {devices.map((d) => (
              <li key={d.id}>
                <div>
                  <b>{d.name}</b>
                  <div className="muted small">Linked {ago((now - new Date(d.created_at).getTime()) / 1000)} · {d.last_seen_at ? `last shared ${ago((now - new Date(d.last_seen_at).getTime()) / 1000)}` : 'not used yet'}</div>
                </div>
                <select className="ot-select" aria-label={`${d.name} shares with`} value={d.share_org ?? ''} onChange={(e) => void act(() => api.setDeviceOrg(d.id, e.target.value || null))}>
                  {p.memberships.map((m) => <option key={m.org.id} value={m.org.id}>{m.org.name}</option>)}
                  <option value="">Nobody (just me)</option>
                </select>
                <Button variant="danger" onClick={() => void act(() => api.removeDevice(d.id))} aria-label={`Unlink ${d.name}`}>Unlink</Button>
              </li>
            ))}
          </ul>
        )}
        {err && <Note>{err}</Note>}
      </section>
    </div>
  );
}
