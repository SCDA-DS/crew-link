import { describe, expect, it } from 'vitest';
import { condition, contractText, groupByShard, groupByShip, quantumText, shardLabel, groupBySquad, seatLabel, shipWarnings, sortCrew, visibleRows, type LiveRow } from '../src/model';

const NOW = new Date('2026-11-28T10:00:00Z').getTime();
const at = (secAgo: number) => new Date(NOW - secAgo * 1000).toISOString();
export const row = (user_id: string, status: LiveRow['status'], secAgo = 1): LiveRow => ({ user_id, org_id: 'o', player_name: status.player_name ?? null, status, updated_at: at(secAgo) });

describe('condition', () => {
  it('ranks medic calls, downed and critical above the rest; no signal after 20s', () => {
    expect(condition(row('a', { need_medic: true, life: 'alive' }), NOW)).toBe('medic');
    expect(condition(row('a', { life: 'downed' }), NOW)).toBe('downed');
    expect(condition(row('a', { life: 'dead' }), NOW)).toBe('dead');
    expect(condition(row('a', { life: 'alive', vitals: { health_pct: 18 } }), NOW)).toBe('critical');
    expect(condition(row('a', { life: 'alive', vitals: { health_pct: 45 } }), NOW)).toBe('hurt');
    expect(condition(row('a', { life: 'alive', vitals: { health_pct: 100 } }), NOW)).toBe('ok');
    expect(condition(row('a', { life: 'downed' }, 25), NOW)).toBe('stale');
  });

  it('sorts people who need help first and hides long-gone players', () => {
    const rows = [row('a', { player_name: 'Alpha' }), row('b', { player_name: 'Bravo', life: 'downed' }), row('c', { player_name: 'Charlie', need_medic: true }), row('d', { player_name: 'Delta' }, 700)];
    expect(sortCrew(visibleRows(rows, NOW, false), new Map(), NOW).map((r) => r.user_id)).toEqual(['c', 'b', 'a']);
    expect(visibleRows(rows, NOW, true)).toHaveLength(4);
  });

  it('groups by ship and by squad', () => {
    const rows = [row('a', { ship: { name: 'Cutlass Red' } }), row('b', { ship: { name: 'Cutlass Red' } }), row('c', {})];
    expect(groupByShip(rows).map((g) => [g.label, g.rows.length])).toEqual([['Cutlass Red', 2], ['Not in a ship', 1]]);
    const squads = [{ id: 's1', org_id: 'o', name: 'Medics', color: '#ff6b8a', members: ['b'], sort: 0 }];
    expect(groupBySquad(rows, squads).map((g) => [g.label, g.rows.map((r) => r.user_id)])).toEqual([['Medics', ['b']], ['Not in a squad', ['a', 'c']]]);
  });
});

describe('seat names', () => {
  it('turns raw seat names into ship and seat', () => {
    expect(seatLabel('RSI_Galaxy_CoPilot_SeatDashboard_932079265829')).toEqual({ ship: 'RSI Galaxy', seat: 'Co-pilot' });
    expect(seatLabel('DRAK_Cutlass_Black_Pilot_Seat_12345678')).toEqual({ ship: 'DRAK Cutlass Black', seat: 'Pilot' });
    expect(seatLabel(undefined)).toBeNull();
  });
});

describe('ship warnings', () => {
  it('lists the urgent lights first and skips minor proximity', () => {
    expect(shipWarnings({ ship: { warnings: ['prox:minor', 'shld:minor', 'hit:major'] } })).toEqual([
      { key: 'hit', label: 'Taking hits', major: true }, { key: 'shld', label: 'Shields', major: false },
    ]);
    expect(shipWarnings({})).toEqual([]);
  });
});

describe('5.0 quantum and contract lines', () => {
  it('formats quantum travel', () => {
    expect(quantumText({ state: 'traveling', destination: 'Hurston', eta_seconds: 80, remaining_km: 1234000 })).toBe('Traveling → Hurston (1m 20s, 1,234,000 km)');
    expect(quantumText({ state: 'aligning', spool_pct: 60, destination: 'ARC-L1' })).toBe('Aligning 60% → ARC-L1');
  });
  it('formats the tracked contract with progress, giver and time left', () => {
    const now = 1_000_000;
    expect(contractText({ title: 'Data Heist', objective: 'Reach the bunker', done: 2, total: 5, giver: 'Wikelo', ends_at: now + 725_000 }, now))
      .toBe('Data Heist — Reach the bunker (2/5) · Wikelo · 12m 05s left');
    expect(contractText({ title: 'Delivery', ends_at: now - 1 }, now)).toBe('Delivery');
  });
});

describe('shards', () => {
  it('labels shards and groups the crew with yours first', () => {
    expect(shardLabel('pub_euw1b_9573427_110')).toBe('EU West · 9573427-110');
    expect(shardLabel('something-else')).toBe('something-else');
    const row = (id: string, shard?: string) => ({ user_id: id, status: shard ? { shard } : {} }) as never;
    const g = groupByShard([row('a', 'pub_use1a_1_2'), row('me', 'pub_euw1b_9573427_110'), row('b', 'pub_euw1b_9573427_110'), row('c')], 'pub_euw1b_9573427_110');
    expect(g.map((x) => [x.label, x.rows.length])).toEqual([['EU West · 9573427-110 — your shard', 2], ['US East · 1-2', 1], ['Shard not shared', 1]]);
  });
});
