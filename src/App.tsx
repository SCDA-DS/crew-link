import { useMemo } from 'react';
import { usePlatform } from '@orgtools/auth';
import { AppShell } from '@orgtools/ui';
import { supabaseCrewApi } from './api';
import { CrewLink } from './CrewLink';

export default function App() {
  const p = usePlatform();
  const api = useMemo(() => (p.sb ? supabaseCrewApi(p.sb) : null), [p.sb]);
  return (
    <AppShell tool="crew">
      <CrewLink api={api} />
    </AppShell>
  );
}
