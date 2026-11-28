import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { PlatformProvider } from '@orgtools/auth';
import '@orgtools/ui';
import App from './App';
import { env } from './env';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <PlatformProvider env={env}>
      <App />
    </PlatformProvider>
  </StrictMode>,
);
