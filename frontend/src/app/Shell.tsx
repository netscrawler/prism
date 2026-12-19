import { MantineProvider } from '@mantine/core';
import { CircleAlert, KeyRound, LoaderCircle, LogOut, Moon, Sun, TriangleAlert, UserRound } from 'lucide-react';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Navigate, NavLink, useLocation, useNavigate } from 'react-router';
import { useSessionState } from '../entities/session';
import { Login, Password } from '../pages/auth';
import { Avatar, Profile, RequestId } from '../pages/profile';
import type { Me } from '../shared/api';
import prism from './prism.svg?no-inline';
import { sessionPage, sessionReturnPath } from './sessionRoutes';
import { theme } from './theme';
import styles from './Shell.module.css';

const brand = (
  <span className={styles.brand}>
    <img src={prism} alt="" width="24" height="24" />
    Prism
  </span>
);

function SessionPage({ themeButton }: { themeButton: ReactNode }) {
  const { pathname, state: location } = useLocation();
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

  const page = leaving === version ? 'leaving' : sessionPage(pathname, state);
  const settings = page === 'profile' || page === 'password';
  const me = settings && state.status === 'authenticated' ? state.me : undefined;
  const preservedPassword = page !== 'not-found' && 'preservePassword' in state && (
    state.preservePassword === 'mandatory' || (state.preservePassword === 'local' && pathname === '/password')
  );
  const failure = 'me' in state && (page !== 'password' || state.failure?.localVersion !== version) ? state.failure : undefined;

  return (
    <>
      <header className={page === 'login' ? styles.entryHeader : styles.header}>
        {page !== 'login' && brand}
        {settings && <span className={styles.trail}>{page === 'profile' ? 'Профиль' : 'Пароль'}</span>}
        {themeButton}
        {me && (
          <span className={styles.identity}>
            <Avatar me={me} />
            <span>{me.display_name || me.login}</span>
          </span>
        )}
      </header>
      {settings && (
        <nav className={styles.sidebar} aria-label="Навигация кабинета">
          {me && <NavLink to="/profile"><UserRound aria-hidden size={15} />Профиль</NavLink>}
          {me?.source === 'local' && <NavLink to="/password"><KeyRound aria-hidden size={15} />Пароль</NavLink>}
          <button type="button" onClick={() => void endSession()}><LogOut aria-hidden size={15} />Выйти</button>
        </nav>
      )}
      <main className={page === 'login' ? styles.entry : styles.main}>
        {page === 'not-found' ? (
          <>
            <h1>Страница не найдена</h1>
            <p>Проверьте адрес или вернитесь в кабинет.</p>
            <a href="/">В кабинет</a>
          </>
        ) : <h1 className={styles.title}>Кабинет отчётов</h1>}
        {page === 'leaving' && <p role="status"><LoaderCircle aria-hidden size={15} /> Завершаем сессию…</p>}
        {settings && notice?.version === version && 'me' in state && (
          <>
            <p className={styles.alert} role="alert"><CircleAlert aria-hidden size={15} />{notice.message}</p>
            {notice.requestId && <RequestId requestId={notice.requestId} />}
          </>
        )}
        {settings && failure && (
          <>
            <p className={styles.alert} role="alert"><CircleAlert aria-hidden size={15} />{failure.message}</p>
            {failure.requestId && <RequestId requestId={failure.requestId} />}
          </>
        )}
        {page === 'checking' && <p role="status"><LoaderCircle aria-hidden size={15} /> Проверяем сессию…</p>}
        {page === 'unavailable' && (
          <>
            <p className={styles.alert} role="alert"><CircleAlert aria-hidden size={15} />Не удалось проверить сессию.</p>
            <button type="button" onClick={() => void check()}>Повторить проверку</button>
          </>
        )}
        {page === 'login' && <Login brand={brand} />}
        {(page === 'password' || preservedPassword) && (
          <div hidden={page !== 'password'}>
            <Password
              key={version}
              mustChange={state.status === 'restricted' || ('preservePassword' in state && state.preservePassword === 'mandatory')}
              onChanged={passwordChanged}
              onUncertain={async () => { await check({ notifyIfChanged: true }); }}
            />
          </div>
        )}
        {(page === 'profile' || (pathname === '/profile' && page === 'checking')) && (
          <Profile key={version}
            onSessionEnded={sessionEnded}
            onSessionUncertain={(requestId) => {
              setNotice({ version, message: 'Не удалось подтвердить завершение сеанса. Проверьте обновлённый список перед повтором.', requestId });
              void check({ notifyIfChanged: true });
            }}
          />
        )}
        {page === 'redirect' && <Navigate to={sessionReturnPath(location?.returnTo) ?? '/profile'} replace />}
      </main>
    </>
  );
}

export function Shell() {
  const [scheme, setScheme] = useState<'dark' | 'light'>('dark');
  const [updateAvailable, setUpdateAvailable] = useState(false);
  const deferButton = useRef<HTMLButtonElement>(null);
  const returnFocus = useRef<HTMLElement | null>(null);
  const themeLabel = scheme === 'dark' ? 'Светлая тема' : 'Тёмная тема';
  const ThemeIcon = scheme === 'dark' ? Sun : Moon;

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
        <SessionPage themeButton={
          <button type="button" className={styles.theme} aria-label={themeLabel} title={themeLabel}
            onClick={() => setScheme(scheme === 'dark' ? 'light' : 'dark')}>
            <ThemeIcon size={15} aria-hidden />
          </button>
        } />
        {updateAvailable && (
          <section className={styles.notice} aria-labelledby="update-title" onKeyDown={(event) => {
            if (event.key === 'Escape') deferUpdate();
          }}>
            <div role="alert">
              <h2 id="update-title"><TriangleAlert aria-hidden size={15} /> Доступна новая версия кабинета</h2>
              <p>Часть страницы не загрузилась. Сохраните изменения перед обновлением.</p>
            </div>
            <div className={styles.actions}>
              <button type="button" ref={deferButton} onClick={deferUpdate}>Позже</button>
              <button type="button" onClick={() => window.location.reload()}>Обновить страницу</button>
            </div>
          </section>
        )}
      </div>
    </MantineProvider>
  );
}
