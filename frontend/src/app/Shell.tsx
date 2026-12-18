import { MantineProvider } from '@mantine/core';
import { useEffect, useRef, useState } from 'react';
import { Navigate, useLocation, useNavigate } from 'react-router';
import { useSessionState } from '../entities/session';
import { Login, Password } from '../pages/auth';
import { Profile, RequestId } from '../pages/profile';
import type { Me } from '../shared/api';
import prism from './prism.svg?no-inline';
import { isShellPath, sessionPage, sessionReturnPath } from './sessionRoutes';
import { theme } from './theme';
import styles from './Shell.module.css';

function SessionPage({ pathname, returnTo }: { pathname: string; returnTo: unknown }) {
  const { state, version, check, logout, replace } = useSessionState();
  const navigate = useNavigate();
  const ending = useRef<number | null>(null);
  const [leaving, setLeaving] = useState<number | null>(null);
  const [notice, setNotice] = useState<{ version: number; message: string; requestId?: string | null }>();

  function sessionEnded() {
    if (!replace(null, version)) return;
    showLogin();
  }

  function showLogin() {
    setNotice(undefined);
    void navigate('/login', { replace: true });
  }

  function passwordChanged(me: Me) {
    if (!replace(me, version)) return;
    setNotice(undefined);
    void navigate('/profile', { replace: true });
  }

  async function endSession() {
    if (ending.current === version) return;
    ending.current = version;
    setLeaving(version);
    setNotice(undefined);
    try {
      const result = await logout(version);
      if (result.status === 'ended') showLogin();
      if (result.status === 'unconfirmed') {
        setNotice({
          version, message: 'Не удалось подтвердить выход. Повторите выход после проверки, если сессия ещё действует.',
          requestId: result.requestId,
        });
        await check({ notifyIfChanged: true });
      }
    } finally {
      if (ending.current === version) {
        ending.current = null;
        setLeaving(null);
      }
    }
  }

  if (leaving === version) return <p role="status">Завершаем сессию…</p>;
  const page = sessionPage(pathname, state);
  const preservedPassword = 'preservePassword' in state && (
    state.preservePassword === 'mandatory' || (state.preservePassword === 'local' && pathname === '/password')
  );
  const failure = 'me' in state && (page !== 'password' || state.failure?.localVersion !== version) ? state.failure : undefined;

  return (
    <>
      {notice?.version === version && 'me' in state && (
        <>
          <p role="alert">{notice.message}</p>
          {notice.requestId && <RequestId requestId={notice.requestId} />}
        </>
      )}
      {failure && (
        <>
          <p role="alert">{failure.message}</p>
          {failure.requestId && <RequestId requestId={failure.requestId} />}
        </>
      )}
      {page === 'checking' && <p role="status">Проверяем сессию…</p>}
      {page === 'unavailable' && (
        <>
          <p role="alert">Не удалось проверить сессию.</p>
          <button type="button" onClick={() => void check()}>Повторить проверку</button>
        </>
      )}
      {page === 'login' && <Login />}
      {(page === 'password' || preservedPassword) && (
        <div hidden={page !== 'password'}>
          <Password
            key={version}
            mustChange={state.status === 'restricted' || ('preservePassword' in state && state.preservePassword === 'mandatory')}
            onChanged={passwordChanged}
            onUncertain={async () => { await check({ notifyIfChanged: true }); }}
          />
          <button className={styles.sessionExit} type="button" onClick={() => void endSession()}>Выйти</button>
        </div>
      )}
      {page === 'profile' && (
        <Profile
          onLogout={() => void endSession()}
          onSessionEnded={sessionEnded}
          onSessionUncertain={(requestId) => {
            setNotice({ version, message: 'Не удалось подтвердить завершение сеанса. Проверьте обновлённый список перед повтором.', requestId });
            void check({ notifyIfChanged: true });
          }}
        />
      )}
      {page === 'redirect' && <Navigate to={sessionReturnPath(returnTo) ?? '/profile'} replace />}
    </>
  );
}

export function Shell() {
  const [scheme, setScheme] = useState<'dark' | 'light'>('dark');
  const [updateAvailable, setUpdateAvailable] = useState(false);
  const deferButton = useRef<HTMLButtonElement>(null);
  const returnFocus = useRef<HTMLElement | null>(null);
  const { pathname, state } = useLocation();

  useEffect(() => {
    function showUpdate(event: Event) {
      event.preventDefault();
      if (document.activeElement instanceof HTMLElement) {
        returnFocus.current = document.activeElement;
      }
      setUpdateAvailable(true);
    }

    window.addEventListener('vite:preloadError', showUpdate);
    return () => window.removeEventListener('vite:preloadError', showUpdate);
  }, []);

  useEffect(() => {
    if (updateAvailable) deferButton.current?.focus();
  }, [updateAvailable]);

  function deferUpdate() {
    setUpdateAvailable(false);
    returnFocus.current?.focus();
  }

  return (
    <MantineProvider theme={theme} forceColorScheme={scheme} withCssVariables={false} withGlobalClasses={false}>
      <div className={styles.shell}>
        <header className={styles.header}>
          <span className={styles.brand}>
            <img src={prism} alt="" width="24" height="24" />
            Prism
          </span>
          <button type="button" onClick={() => setScheme(scheme === 'dark' ? 'light' : 'dark')}>
            {scheme === 'dark' ? 'Светлая тема' : 'Тёмная тема'}
          </button>
        </header>
        <main className={styles.main}>
          {isShellPath(pathname) ? (
            <>
              <h1>Кабинет отчётов</h1>
              <SessionPage pathname={pathname} returnTo={state?.returnTo} />
            </>
          ) : (
            <>
              <h1>Страница не найдена</h1>
              <p>Проверьте адрес или вернитесь в кабинет.</p>
              <a href="/">В кабинет</a>
            </>
          )}
          {updateAvailable && (
            <section className={styles.notice} aria-labelledby="update-title" onKeyDown={(event) => {
              if (event.key === 'Escape') deferUpdate();
            }}>
              <div role="alert">
                <h2 id="update-title">Доступна новая версия кабинета</h2>
                <p>Часть страницы не загрузилась. Сохраните изменения перед обновлением.</p>
              </div>
              <div className={styles.actions}>
                <button type="button" ref={deferButton} onClick={deferUpdate}>Позже</button>
                <button type="button" onClick={() => window.location.reload()}>Обновить страницу</button>
              </div>
            </section>
          )}
        </main>
      </div>
    </MantineProvider>
  );
}
