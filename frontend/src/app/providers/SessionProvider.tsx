import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState, type PropsWithChildren } from 'react';
import { flushSync } from 'react-dom';
import { createSession, SessionScope } from '../../entities/session';
import { setCsrfProvider, setSessionObserver } from '../../shared/api';

export function SessionProvider({ children }: PropsWithChildren) {
  const [queries] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: {
            refetchOnWindowFocus: false,
            refetchOnReconnect: false,
            retryOnMount: false,
            refetchOnMount: (query) => query.state.status !== 'error',
          },
          mutations: { retry: false },
        },
      }),
  );
  const channel = useRef<BroadcastChannel>(null);
  const [session] = useState(() =>
    createSession(queries, () => channel.current?.postMessage('changed')),
  );

  useLayoutEffect(() => {
    setCsrfProvider(session.readCsrf);
    setSessionObserver(session);
    void session.check();

    const broadcast =
      typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel('prism-session');
    channel.current = broadcast;
    if (broadcast)
      broadcast.onmessage = ({ data }) => {
        if (data === 'changed') void session.check({ foreign: true });
      };

    function verify() {
      void session.check({ preserveGuest: true });
    }
    // Скрываем прежние данные до того, как BrowserRouter откроет запись истории.
    function historyChange() {
      flushSync(verify);
    }
    function visibility() {
      if (document.visibilityState === 'visible') verify();
    }
    function restore(event: PageTransitionEvent) {
      if (event.persisted) verify();
    }
    function conceal(event: PageTransitionEvent) {
      if (event.persisted) flushSync(session.suspend);
    }
    window.addEventListener('focus', verify);
    window.addEventListener('popstate', historyChange);
    window.addEventListener('pageshow', restore);
    window.addEventListener('pagehide', conceal);
    document.addEventListener('visibilitychange', visibility);

    return () => {
      document.removeEventListener('visibilitychange', visibility);
      window.removeEventListener('pagehide', conceal);
      window.removeEventListener('pageshow', restore);
      window.removeEventListener('popstate', historyChange);
      window.removeEventListener('focus', verify);
      channel.current = null;
      broadcast?.close();
      session.stop();
      setCsrfProvider(() => null);
      setSessionObserver();
    };
  }, [session]);

  return (
    <QueryClientProvider client={queries}>
      <SessionScope value={session}>{children}</SessionScope>
    </QueryClientProvider>
  );
}
