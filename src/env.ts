import type { PlatformEnv } from '@orgtools/auth';

export const env: PlatformEnv = {
  supabaseUrl: import.meta.env.VITE_SUPABASE_URL ?? '',
  supabaseAnonKey: import.meta.env.VITE_SUPABASE_ANON_KEY ?? '',
  cookieDomain: import.meta.env.VITE_COOKIE_DOMAIN || undefined,
  platformDomain: import.meta.env.VITE_PLATFORM_DOMAIN || undefined,
  toolUrlTemplate: import.meta.env.VITE_TOOL_URL_TEMPLATE || undefined,
};
