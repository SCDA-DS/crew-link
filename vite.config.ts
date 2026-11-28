import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { fileURLToPath } from 'node:url';

// Shared packages are linked from ../shared-kit — let Vite serve them and keep ONE copy of React/Supabase.
export default defineConfig({
  plugins: [react()],
  resolve: { dedupe: ['react', 'react-dom', '@supabase/supabase-js', '@supabase/ssr'] },
  server: { port: 5177, strictPort: true, fs: { allow: [fileURLToPath(new URL('..', import.meta.url))] } },
  preview: { port: 5177 },
});
