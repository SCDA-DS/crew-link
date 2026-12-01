import type { SupabaseClient } from '@supabase/supabase-js';
import type { CrewEvent, Device, LiveRow, Member, Squad } from './model';

export interface LinkInfo { device_name: string | null; expires_at: string; approved: boolean }

export interface CrewApi {
  linkInfo(code: string): Promise<LinkInfo | null>;
  approveLink(code: string, shareOrg: string | null): Promise<void>;
  live(orgId: string): Promise<LiveRow[]>;
  mine(userId: string): Promise<LiveRow | null>;
  events(orgId: string): Promise<CrewEvent[]>;
  members(orgId: string): Promise<Member[]>;
  squads(orgId: string): Promise<Squad[]>;
  saveSquad(s: Partial<Squad> & { org_id: string; name: string }): Promise<void>;
  deleteSquad(id: string): Promise<void>;
  devices(): Promise<Device[]>;
  setDeviceOrg(id: string, org: string | null): Promise<void>;
  removeDevice(id: string): Promise<void>;
  /** Calls back whenever someone's live status or an event changes. Returns an unsubscribe. */
  subscribe(orgId: string, onChange: () => void): () => void;
}

type Res<T> = { data: T | null; error: { message: string } | null };
const ok = <T,>(r: Res<T>): T => {
  if (r.error) throw new Error(r.error.message);
  return r.data as T;
};

export function supabaseCrewApi(sb: SupabaseClient): CrewApi {
  const crew = () => sb.schema('crew');
  return {
    async linkInfo(code) {
      const rows = ok(await crew().rpc('link_info', { p_code: code })) as LinkInfo[];
      return rows?.[0] ?? null;
    },
    async approveLink(code, shareOrg) {
      ok(await crew().rpc('approve_link', { p_code: code, p_share_org: shareOrg }));
    },
    async live(orgId) {
      return (ok(await crew().from('live_status').select('user_id, org_id, player_name, status, updated_at').eq('org_id', orgId)) as LiveRow[]) ?? [];
    },
    async mine(userId) {
      const rows = (ok(await crew().from('live_status').select('user_id, org_id, player_name, status, updated_at').eq('user_id', userId)) as LiveRow[]) ?? [];
      return rows[0] ?? null;
    },
    async events(orgId) {
      return (ok(await crew().from('events').select('id, user_id, kind, detail, at').eq('org_id', orgId).order('at', { ascending: false }).limit(60)) as CrewEvent[]) ?? [];
    },
    async members(orgId) {
      const rows = (ok(await sb.from('org_members').select('user_id, access, profile:profiles(display_name, username)').eq('org_id', orgId)) as unknown as {
        user_id: string; access: string; profile: { display_name: string | null; username: string | null } | null;
      }[]) ?? [];
      return rows.map((r) => ({ user_id: r.user_id, access: r.access, name: r.profile?.display_name || r.profile?.username || 'Member' }));
    },
    async squads(orgId) {
      return (ok(await crew().from('squads').select('id, org_id, name, color, members, sort').eq('org_id', orgId)) as Squad[]) ?? [];
    },
    async saveSquad(s) {
      const row = { org_id: s.org_id, name: s.name, color: s.color ?? '#3fd0c9', members: s.members ?? [], sort: s.sort ?? 0 };
      if (s.id) ok(await crew().from('squads').update(row).eq('id', s.id));
      else ok(await crew().from('squads').insert(row));
    },
    async deleteSquad(id) {
      ok(await crew().from('squads').delete().eq('id', id));
    },
    async devices() {
      return (ok(await crew().from('devices').select('id, name, share_org, created_at, last_seen_at').order('created_at')) as Device[]) ?? [];
    },
    async setDeviceOrg(id, org) {
      ok(await crew().rpc('set_device_org', { p_device: id, p_share_org: org }));
    },
    async removeDevice(id) {
      ok(await crew().from('devices').delete().eq('id', id));
    },
    subscribe(orgId, onChange) {
      const ch = sb
        .channel(`crew-${orgId}-${crypto.randomUUID()}`)
        .on('postgres_changes', { event: '*', schema: 'crew', table: 'live_status', filter: `org_id=eq.${orgId}` }, onChange)
        .on('postgres_changes', { event: 'INSERT', schema: 'crew', table: 'events', filter: `org_id=eq.${orgId}` }, onChange)
        .subscribe();
      return () => {
        void sb.removeChannel(ch);
      };
    },
  };
}
