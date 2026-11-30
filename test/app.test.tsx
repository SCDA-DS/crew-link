// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, within, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { CrewApi } from '../src/api';
import type { LiveRow, Squad } from '../src/model';
import { CrewLink } from '../src/CrewLink';

const g = globalThis as { __platform?: Record<string, unknown> };
vi.mock('@orgtools/auth', async (orig) => {
  const m = await orig<typeof import('@orgtools/auth')>();
  return { ...m, usePlatform: () => ({ configured: true, loading: false, user: null, memberships: [], currentOrg: null, signIn: () => {}, ...(g.__platform ?? {}) }) };
});

const NOW = new Date('2026-11-28T10:00:00Z').getTime();
const at = (s: number) => new Date(NOW - s * 1000).toISOString();
const ORG = { id: 'org1', name: 'Medical Corp', slug: 'medcorp', sc_tag: 'MED' };
const signedIn = (access = 'officer') => {
  g.__platform = { user: { id: 'me' }, memberships: [{ org: ORG, access }], currentOrg: { org: ORG, access }, signIn: vi.fn() };
};

const LIVE: LiveRow[] = [
  { user_id: 'u1', org_id: 'org1', player_name: 'CMDR_Dad', updated_at: at(1), status: { player_name: 'CMDR_Dad', life: 'alive', vitals: { heart_rate: 72, health_pct: 100, oxygen_pct: 95, body_temp: 36.8 }, ship: { name: 'Cutlass Red', hull_pct: 88, shields_pct: 60, warnings: ['hit:major'], h2_fuel_pct: 18, landed: false, speed: 210 }, crew_role: 'pilot', location: { path: ['Stanton', 'Hurston', 'Lorville'] } } },
  { user_id: 'u2', org_id: 'org1', player_name: 'Medic_Jo', updated_at: at(2), status: { player_name: 'Medic_Jo', life: 'downed', vitals: { heart_rate: 140, health_pct: 12 }, ship: { name: 'Cutlass Red' } } },
  { user_id: 'u3', org_id: 'org1', player_name: 'Gunner_Al', updated_at: at(3), status: { player_name: 'Gunner_Al', life: 'alive', need_medic: true, vitals: { heart_rate: 110, health_pct: 55 } } },
  { user_id: 'u4', org_id: 'org1', player_name: 'Gone', updated_at: at(3600), status: { life: 'alive' } },
];

function fakeApi(over: Partial<CrewApi> = {}): CrewApi & { squadsList: Squad[] } {
  const api = {
    squadsList: [] as Squad[],
    linkInfo: vi.fn(async () => ({ device_name: 'DAVE-PC', expires_at: at(-600), approved: false })),
    approveLink: vi.fn(async () => {}),
    live: vi.fn(async () => LIVE),
    mine: vi.fn(async () => null),
    events: vi.fn(async () => [{ id: 1, user_id: 'u2', kind: 'downed', detail: { location: 'Lorville' }, at: at(30) }]),
    members: vi.fn(async () => [{ user_id: 'u1', name: 'Dave', access: 'owner' }, { user_id: 'u2', name: 'Jo', access: 'member' }, { user_id: 'u3', name: 'Al', access: 'member' }]),
    squads: vi.fn(async () => api.squadsList),
    saveSquad: vi.fn(async (s: Partial<Squad>) => {
      api.squadsList = [...api.squadsList, { id: 's' + api.squadsList.length, org_id: 'org1', name: s.name!, color: s.color ?? '#3fd0c9', members: s.members ?? [], sort: 0 }];
    }),
    deleteSquad: vi.fn(async () => {}),
    devices: vi.fn(async () => [{ id: 'd1', name: 'DAVE-PC', share_org: 'org1', created_at: at(86400), last_seen_at: at(60) }]),
    setDeviceOrg: vi.fn(async () => {}),
    removeDevice: vi.fn(async () => {}),
    subscribe: vi.fn(() => () => {}),
    ...over,
  };
  return api;
}

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  history.replaceState(null, '', '/');
  g.__platform = undefined;
});
afterEach(cleanup);

describe('crew screen', () => {
  it('shows who needs help first, with vitals, ship and location', async () => {
    signedIn();
    render(<CrewLink api={fakeApi()} now={NOW} />);
    const cards = await screen.findAllByRole('article');
    expect(cards.map((c) => within(c).getByRole('button', { expanded: false }).querySelector('strong')!.textContent)).toEqual(['Al', 'Jo', 'Dave']);
    expect(screen.getByText('Needs a medic')).toBeInTheDocument();
    expect(within(screen.getByTestId('card-Jo')).getByText('Downed')).toBeInTheDocument();
    const dave = screen.getByTestId('card-Dave');
    expect(within(dave).getByRole('img', { name: 'Heart rate 72 beats per minute' })).toBeInTheDocument();
    expect(within(dave).getByText(/Cutlass Red · pilot/)).toBeInTheDocument();
    expect(within(dave).getByText(/Hurston · Lorville/)).toBeInTheDocument();
    expect(within(dave).getByText('⚠ Taking hits')).toBeInTheDocument();
    expect(within(dave).getByLabelText('H₂ fuel 18%')).toBeInTheDocument();
    expect(screen.queryByTestId('card-Gone')).toBeNull(); // offline for an hour
    const summary = screen.getByText('need help').parentElement!;
    expect(summary).toHaveTextContent('2');
  });

  it('expands a card for details and recent events; filters and groups', async () => {
    const u = userEvent.setup();
    signedIn();
    render(<CrewLink api={fakeApi()} now={NOW} />);
    await screen.findAllByRole('article');
    await u.click(within(screen.getByTestId('card-Jo')).getByRole('button', { name: /Jo/ }));
    expect(within(screen.getByTestId('card-Jo')).getByText(/Downed · Lorville/)).toBeInTheDocument();
    await u.click(screen.getByRole('checkbox', { name: 'Needs help only' }));
    expect(screen.queryByTestId('card-Dave')).toBeNull();
    await u.click(screen.getByRole('checkbox', { name: 'Needs help only' }));
    await u.click(screen.getByRole('button', { name: 'By ship' }));
    expect(screen.getByRole('region', { name: 'Cutlass Red' })).toHaveTextContent('Dave');
    expect(screen.getByRole('region', { name: 'Not in a ship' })).toHaveTextContent('Al');
    await u.click(screen.getByRole('checkbox', { name: 'Show offline' }));
    expect(screen.getByText('No signal')).toBeInTheDocument();
  });

  it('officers make squads and view by squad', async () => {
    const u = userEvent.setup();
    signedIn('officer');
    const api = fakeApi();
    render(<CrewLink api={api} now={NOW} />);
    await screen.findAllByRole('article');
    await u.click(screen.getByRole('button', { name: 'Manage squads' }));
    const d = screen.getByRole('dialog', { name: 'Squads' });
    await u.click(within(d).getByRole('button', { name: '+ New squad' }));
    await u.type(within(d).getByPlaceholderText('e.g. Medic Team'), 'Medic Team');
    await u.click(within(d).getByRole('checkbox', { name: 'Jo' }));
    await u.click(within(d).getByRole('button', { name: 'Save squad' }));
    expect(api.saveSquad).toHaveBeenCalledWith(expect.objectContaining({ org_id: 'org1', name: 'Medic Team', members: ['u2'] }));
    await u.click(within(d).getByRole('button', { name: 'Close' }));
    await u.click(screen.getByRole('button', { name: 'By squad' }));
    expect(await screen.findByRole('region', { name: 'Medic Team' })).toHaveTextContent('Jo');
  });

  it('members can’t manage squads; personal mode asks for an org', async () => {
    signedIn('member');
    const { unmount } = render(<CrewLink api={fakeApi()} now={NOW} />);
    await screen.findAllByRole('article');
    expect(screen.queryByRole('button', { name: 'Manage squads' })).toBeNull();
    unmount();
    g.__platform = { user: { id: 'me' }, memberships: [{ org: ORG, access: 'member' }], currentOrg: null };
    render(<CrewLink api={fakeApi()} now={NOW} />);
    expect(screen.getByText(/Pick your org/)).toBeInTheDocument();
  });

  it('explains when nobody is sharing', async () => {
    signedIn();
    render(<CrewLink api={fakeApi({ live: vi.fn(async () => []) })} now={NOW} />);
    expect(await screen.findByText(/Nobody in Medical Corp is sharing right now/)).toBeInTheDocument();
  });
});

describe('linking a PC', () => {
  it('approves the code from the app and shares with the chosen org', async () => {
    const u = userEvent.setup();
    signedIn();
    history.replaceState(null, '', '/#link=abcd2345');
    const api = fakeApi();
    render(<CrewLink api={api} now={NOW} />);
    expect(await screen.findByText('ABCD-2345')).toBeInTheDocument();
    expect(screen.getByText('DAVE-PC')).toBeInTheDocument();
    await u.click(screen.getByRole('button', { name: 'Approve this PC' }));
    expect(api.approveLink).toHaveBeenCalledWith('ABCD2345', 'org1');
    expect(await screen.findByText('PC linked ✓')).toBeInTheDocument();
    await u.click(screen.getByRole('button', { name: 'See my crew' }));
    expect(await screen.findAllByRole('article')).toHaveLength(3);
    expect(sessionStorage.getItem('cl.pendingLink')).toBeNull();
  });

  it('remembers the code across Discord sign-in', async () => {
    g.__platform = { user: null, memberships: [], currentOrg: null, signIn: vi.fn() };
    history.replaceState(null, '', '/#link=WXYZ7890');
    const { unmount } = render(<CrewLink api={fakeApi()} now={NOW} />);
    expect(screen.getByText('WXYZ-7890')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Sign in with Discord' })).toBeInTheDocument();
    unmount();
    history.replaceState(null, '', '/?code=oauth');
    signedIn();
    render(<CrewLink api={fakeApi()} now={NOW} />);
    expect(await screen.findByRole('button', { name: 'Approve this PC' })).toBeInTheDocument();
  });

  it('says when a code has expired', async () => {
    signedIn();
    history.replaceState(null, '', '/#link=ABCD2345');
    render(<CrewLink api={fakeApi({ linkInfo: vi.fn(async () => null) })} now={NOW} />);
    expect(await screen.findByText(/expired or doesn't exist/)).toBeInTheDocument();
  });
});

describe('app & my PCs', () => {
  it('offers the download and manages linked PCs', async () => {
    const u = userEvent.setup();
    signedIn();
    const api = fakeApi();
    render(<CrewLink api={api} now={NOW} />);
    await u.click(screen.getByRole('tab', { name: 'App & my PCs' }));
    expect(screen.getByRole('link', { name: /Download CrewLink.exe/ })).toHaveAttribute('href', '/download/CrewLink.exe');
    const trust = screen.getByRole('region', { name: 'What Crew Link reads and shares' });
    expect(within(trust).getByRole('row', { name: /aUEC balance/ })).toHaveTextContent('Never sent');
    expect(within(trust).getByRole('row', { name: /CrimeStat/ })).toHaveTextContent('Off — only if you switch it on');
    expect(within(trust).getByRole('link', { name: 'github.com/SCDA-DS/crew-link' })).toHaveAttribute('href', 'https://github.com/SCDA-DS/crew-link');
    expect(await screen.findByText('DAVE-PC')).toBeInTheDocument();
    await u.selectOptions(screen.getByRole('combobox', { name: 'DAVE-PC shares with' }), '');
    expect(api.setDeviceOrg).toHaveBeenCalledWith('d1', null);
    await u.click(screen.getByRole('button', { name: 'Unlink DAVE-PC' }));
    await waitFor(() => expect(api.removeDevice).toHaveBeenCalledWith('d1'));
  });
});
