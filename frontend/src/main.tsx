import '@fontsource-variable/inter';
import '@mantine/core/styles.css';
import { createRoot } from 'react-dom/client';
import { DraftProvider } from './app/providers/DraftProvider';
import { createBrowserRouter, RouterProvider, matchPath } from 'react-router';
import { Shell } from './app/Shell';
import { SessionProvider } from './app/providers/SessionProvider';

// Разрешённые родители iframe заданы заголовком документа. Сменить ссылку или войти можно лишь с полной загрузкой.
const token = matchPath('/shared/dashboards/:token', location.pathname)?.params.token;

function App() {
  return (
    <SessionProvider router={token ? undefined : router}>
      <DraftProvider>
        <Shell token={token} />
      </DraftProvider>
    </SessionProvider>
  );
}
const router = createBrowserRouter([{ path: '*', Component: App }]);
createRoot(document.getElementById('root')!).render(<RouterProvider router={router} />);
