import { useEffect, useState } from 'react';
import { usePlatform } from '@orgtools/auth';
import { Button, Note } from '@orgtools/ui';
import type { CrewApi } from './api';
import { CrewScreen } from './CrewScreen';
import { Devices } from './Devices';
import { LinkApprove } from './LinkApprove';
import './crew.css';

const LINK_KEY = 'cl.pendingLink';

/** Reads #link=CODE (from the desktop app). Kept in sessionStorage so it survives the Discord sign-in round trip. */
function readLinkCode(): string | null {
  const m = /[#&]link=([A-Za-z0-9]{8})/.exec(location.hash);
  if (m) {
    try {
      sessionStorage.setItem(LINK_KEY, m[1].toUpperCase());
    } catch {
      /* ignore */
    }
    return m[1].toUpperCase();
  }
  try {
    return sessionStorage.getItem(LINK_KEY);
  } catch {
    return null;
  }
}

export function CrewLink({ api, now }: { api: CrewApi | null; now?: number }) {
  const p = usePlatform();
  const [code, setCode] = useState<string | null>(readLinkCode);
  const [tab, setTab] = useState<'crew' | 'app'>(() => (location.hash.includes('app') ? 'app' : 'crew'));
  useEffect(() => {
    const onHash = () => setCode(readLinkCode());
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  if (!api) return <Note>Crew Link needs the platform database. Configure Supabase to use it.</Note>;
  const finishLink = () => {
    try {
      sessionStorage.removeItem(LINK_KEY);
    } catch {
      /* ignore */
    }
    history.replaceState(null, '', location.pathname + location.search);
    setCode(null);
  };
  if (code) return <LinkApprove api={api} code={code} onDone={finishLink} />;

  const org = p.currentOrg;
  const canManage = !!org && ['officer', 'admin', 'owner'].includes(org.access);
  return (
    <div className="cl">
      <div className="cl-head">
        <h1>Crew Link</h1>
        <div className="cl-tabs" role="tablist">
          <button role="tab" type="button" aria-selected={tab === 'crew'} className={tab === 'crew' ? 'on' : ''} onClick={() => setTab('crew')}>Crew</button>
          <button role="tab" type="button" aria-selected={tab === 'app'} className={tab === 'app' ? 'on' : ''} onClick={() => setTab('app')}>App &amp; my PCs</button>
        </div>
      </div>
      {tab === 'app' && <Devices api={api} now={now} />}
      {tab === 'crew' && !p.user && (
        <div className="cl-panel">
          <p>Crew Link shows your org's crew live — health, heart rate, who's downed or dead, ship and location — straight from Star Citizen's own telemetry.</p>
          <div className="cl-row">
            <Button variant="discord" onClick={() => void p.signIn()}>Sign in with Discord</Button>
            <Button onClick={() => setTab('app')}>Get the app</Button>
            <button type="button" className="cl-linkbtn" onClick={() => setTab('app')}>What does it read and share?</button>
          </div>
        </div>
      )}
      {tab === 'crew' && p.user && !org && (
        <Note>Pick your org at the top of the page to see its crew. Not in an org yet? Find or create one in the Hub.</Note>
      )}
      {tab === 'crew' && p.user && org && (
        <p className="muted small cl-foot">Everything here comes from each player's Crew Link app, which shares only what they switch on. <button type="button" className="cl-linkbtn" onClick={() => setTab('app')}>What's shared?</button></p>
      )}
      {tab === 'crew' && p.user && org && <CrewScreen key={org.org.id} api={api} orgId={org.org.id} orgName={org.org.name} canManage={canManage} now={now} meId={p.user.id} />}
    </div>
  );
}
