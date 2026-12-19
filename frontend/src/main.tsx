import '@fontsource-variable/inter';
import '@mantine/core/styles.css';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { Shell } from './app/Shell';
import { SessionProvider } from './app/providers/SessionProvider';

createRoot(document.getElementById('root')!).render(
  <BrowserRouter>
    <SessionProvider>
      <Shell />
    </SessionProvider>
  </BrowserRouter>,
);
