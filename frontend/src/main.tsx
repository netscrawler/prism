import '@fontsource-variable/inter';
import '@mantine/core/styles.css';
import { createRoot } from 'react-dom/client';
import { DraftProvider } from './app/providers/DraftProvider';
import { createBrowserRouter, RouterProvider } from 'react-router';
import { Shell } from './app/Shell';
import { SessionProvider } from './app/providers/SessionProvider';

function App() {
  return (
    <SessionProvider router={router}>
      <DraftProvider>
        <Shell />
      </DraftProvider>
    </SessionProvider>
  );
}
const router = createBrowserRouter([{ path: '*', Component: App }]);
createRoot(document.getElementById('root')!).render(<RouterProvider router={router} />);
