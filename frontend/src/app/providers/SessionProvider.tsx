import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState, type PropsWithChildren } from 'react';
import type { createBrowserRouter } from 'react-router';
import { flushSync } from 'react-dom';
import { routePattern } from '../../shared/routes';
import { createSession, SessionScope } from '../../entities/session';
import { setCsrfProvider, setSessionObserver } from '../../shared/api';

export function SessionProvider({
  children,
  router,
}: PropsWithChildren<{ router?: ReturnType<typeof createBrowserRouter> }>) {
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
  const [logoutEpoch, setLogoutEpoch] = useState(0);
  const channel = useRef<BroadcastChannel>(null);
  const [session] = useState(() =>
    createSession(queries, (event) => channel.current?.postMessage(event ?? 'changed')),
  );

  useLayoutEffect(() => {
    if (!router) return;
    setCsrfProvider(session.readCsrf);
    setSessionObserver(session);
    void session.check();

    const broadcast =
      typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel('prism-session');
    channel.current = broadcast;
    if (broadcast)
      broadcast.onmessage = ({ data }) => {
        if (data === 'ended') setLogoutEpoch((n) => n + 1);
        if (data === 'changed' || data === 'ended') void session.check({ foreign: true });
      };

    function verify() {
      void session.check({ preserveGuest: true });
    }
    // Маршрутизатор обрабатывает историю раньше слушателей popstate в компонентах.
    let key = router.state.location.key;
    const unsubscribe = router.subscribe(({ historyAction, location }) => {
      if (key === location.key) return;
      key = location.key;
      const path = routePattern(location.pathname);
      if (
        historyAction === 'POP' ||
        (historyAction === 'PUSH' && (path === '/reports/:id/edit' || path === '/reports/new'))
      )
        flushSync(verify);
    });
    // Переход внутрь отчёта сохраняет фокус вкладки.
    let insideFrame = false;
    function blur() {
      insideFrame = document.hasFocus() && document.activeElement instanceof HTMLIFrameElement;
    }
    function focus() {
      if (!insideFrame) verify();
      insideFrame = false;
    }
    function visibility() {
      insideFrame = false;
      if (document.visibilityState === 'visible') verify();
    }
    function restore(event: PageTransitionEvent) {
      if (event.persisted) verify();
    }
    function conceal(event: PageTransitionEvent) {
      if (event.persisted) flushSync(session.suspend);
    }
    window.addEventListener('blur', blur);
    window.addEventListener('focus', focus);
    window.addEventListener('pageshow', restore);
    window.addEventListener('pagehide', conceal);
    document.addEventListener('visibilitychange', visibility);

    return () => {
      document.removeEventListener('visibilitychange', visibility);
      window.removeEventListener('pagehide', conceal);
      window.removeEventListener('pageshow', restore);
      unsubscribe();
      window.removeEventListener('blur', blur);
      window.removeEventListener('focus', focus);
      channel.current = null;
      broadcast?.close();
      session.stop();
      setCsrfProvider(() => null);
      setSessionObserver();
    };
  }, [session, router]);

  return (
    <QueryClientProvider client={queries}>
      <SessionScope key={logoutEpoch} value={session}>
        {children}
      </SessionScope>
    </QueryClientProvider>
  );
}
