import { MantineProvider } from '@mantine/core';
import { useMediaQuery, useColorScheme } from '@mantine/hooks';
import {
  ArrowLeft,
  CircleAlert,
  LoaderCircle,
  Menu,
  PanelLeftClose,
  PanelLeftOpen,
  TriangleAlert,
  X,
} from 'lucide-react';
import {
  Component,
  Suspense,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { Link, Navigate, NavLink, useLocation, useNavigate } from 'react-router';
import { can, useSessionState } from '../entities/session';
import { useDraft, dirty } from '../entities/report-draft';
import { LeaveConfirm } from '../shared/ui/Confirm';
import { DocumentPage } from './DocumentPage';
import { PageErrorContext, UnsavedResourceContext } from '../shared/routes';
import type { Me } from '../shared/api';
import { AccountMenu, type ThemeMode } from './AccountMenu';
import {
  Access,
  Catalog,
  Dashboards,
  PublicViewer,
  Datasets,
  Exploration,
  DatasetWorkspace,
  Home,
  Connections,
  Secrets,
  Chats,
  AlertRules,
  Users,
  Groups,
  Mappings,
  Audit,
  Integrations,
  System,
  Crons,
  Recipients,
  Scripts,
  Journal,
  Run,
  Report,
  Versions,
  Login,
  accountMenu,
  administration,
  workMenu,
  type MenuItem,
  permittedPage,
  NotFound,
  Password,
  Profile,
} from './Router';
import prism from './prism.svg?no-inline';
import { sessionPage, sessionReturnPath } from './sessionRoutes';
import { theme, themeMode } from './theme';
import styles from './Shell.module.css';

const brand = (
  <span className={styles.brand}>
    <img src={prism} alt="" width="24" height="24" />
    Prism
  </span>
);

class PageBoundary extends Component<{ children: ReactNode }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }

  componentDidCatch() {
    document.title = 'Ошибка страницы — Prism';
  }

  render() {
    return this.state.failed ? (
      <p role="alert">Не удалось открыть страницу. Обновите кабинет.</p>
    ) : (
      this.props.children
    );
  }
}

function SessionPage({ mode, setMode }: { mode: ThemeMode; setMode: (mode: ThemeMode) => void }) {
  const { pathname, search, key, state: location } = useLocation();
  const path =
    pathname === '/reports' && new URLSearchParams(search).get('archived') === 'true'
      ? '/reports?archived=true'
      : pathname;
  const { state, version, check, logout, replace } = useSessionState();
  const navigate = useNavigate();
  const { draft, dispatch, discardConnections } = useDraft();
  const [resourceDirty] = useContext(UnsavedResourceContext);
  const reportDirty = draft && dirty(draft);
  const unsaved = !!(reportDirty || resourceDirty);
  const [confirmLogout, setConfirmLogout] = useState<number>();
  useEffect(() => {
    if (confirmLogout !== version) return;
    if (!unsaved && state.status === 'authenticated') {
      setConfirmLogout(undefined);
      return;
    }
    // При переходе по истории решение об уходе принимает DraftProvider.
    const cancelLogout = () => setConfirmLogout(undefined);
    window.addEventListener('popstate', cancelLogout);
    return () => window.removeEventListener('popstate', cancelLogout);
  }, [confirmLogout, version, unsaved, state.status]);
  const compact = useMediaQuery('(max-width: 960px)');
  const copyDraft = useRef<{ owner: string; id: string; name: string; comment: string } | null>(
    null,
  );
  useEffect(() => {
    if (state.status === 'checking') return;
    if (
      pathname !== '/reports' ||
      state.status !== 'authenticated' ||
      !can(state.me, 'edit_reports') ||
      state.me.id !== copyDraft.current?.owner
    )
      copyDraft.current = null;
  }, [state, pathname]);
  const drawer = useRef<HTMLDialogElement>(null);
  const [trail, setTrail] = useState<HTMLSpanElement | null>(null);
  const [menu, setMenu] = useState<{ key: string; collapsed: boolean }>();
  const ending = useRef<number | null>(null);
  const [leaving, setLeaving] = useState<number | null>(null);
  const [notice, setNotice] = useState<{
    version: number;
    message: string;
    requestId?: string | null;
  }>();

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
    const bookmark = pathname === '/password' ? undefined : path;
    const target =
      state.status === 'restricted'
        ? sessionReturnPath(location?.returnTo ?? bookmark, me)
        : undefined;
    void navigate(target ?? (state.status === 'restricted' ? '/' : '/profile'), {
      replace: true,
    });
  }

  async function endSession() {
    if (ending.current === version) return;
    ending.current = version;
    setLeaving(version);
    setNotice(undefined);
    try {
      if (draft?.connectionDraft) {
        await discardConnections();
        dispatch({ type: 'clear' });
      }
      const result = await logout(version);
      if (result.status === 'ended') {
        dispatch({ type: 'clear' });
        showLogin();
      }
      if (result.status === 'unconfirmed') {
        setNotice({
          version,
          message:
            'Не удалось подтвердить выход. Повторите выход после проверки, если сессия ещё действует.',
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

  const page = leaving === version ? 'leaving' : sessionPage(path, state);
  const [loginEntry, setLoginEntry] = useState<string>();
  useLayoutEffect(() => {
    if (page === 'login') setLoginEntry(key);
    else if (page !== 'redirect') setLoginEntry(undefined);
  }, [page, key]);
  const afterLogin = path === '/login' || loginEntry === key || location?.returnTo !== undefined;
  // Перепроверка сессии при фокусе размонтирует просмотр, но не открывает его заново.
  const visited = useRef(false);
  useLayoutEffect(() => {
    visited.current = false;
  }, [key]);
  const preserveForm = (page === 'checking' || page === 'unavailable') && version > 0;
  const [, , objectId, , outputId, , runId] = pathname.split('/');
  const reportPage =
    page === 'report' || page === 'edit_reports' || page === 'versions' || page === 'report_access';
  const dashboardCard = page === 'dashboards' && !!objectId;
  const datasetCard = page === 'datasets' && !!objectId;
  const collapsed =
    menu?.key === key
      ? menu.collapsed
      : reportPage || dashboardCard || datasetCard || page === 'exploration';
  const me = state.status === 'authenticated' && page !== 'leaving' ? state.me : undefined;
  const account = state.status === 'restricted' && page !== 'leaving' ? state.me : me;
  const route = me ? permittedPage(path, me) : undefined;
  const title = page === 'password' ? 'Пароль' : route?.label;
  const inAccount = route?.action === 'administration' || page === 'profile' || page === 'password';
  const [pageError, setPageError] = useState<string>();
  useLayoutEffect(() => {
    let label = me ? (pageError ?? title) : title;
    if (page === 'login') label = 'Вход';
    if (page === 'not-found') label = 'Страница не найдена';
    if (page === 'unavailable') label = 'Ошибка проверки сессии';
    document.title = label ? label + ' — Prism' : 'Prism';
  }, [me, page, title, pageError]);
  const preservedPassword =
    page !== 'not-found' &&
    'preservePassword' in state &&
    (state.preservePassword === 'mandatory' ||
      (state.preservePassword === 'local' && pathname === '/password'));
  const failure =
    'me' in state && (page !== 'password' || state.failure?.localVersion !== version)
      ? state.failure
      : undefined;

  const library = 'Библиотека элементов';
  const trailTitle =
    page === 'scripts' ? library + ' / Lua' : page === 'secrets' ? 'Подключения / ' + title : title;
  function closeDrawer() {
    drawer.current?.close();
  }

  function link({ path, label, icon: Icon }: MenuItem) {
    if (path === '/connections' && page === 'secrets')
      return (
        <Link key={path} to={path} onClick={closeDrawer} aria-current="location">
          <Icon aria-hidden size={15} />
          {label}
        </Link>
      );
    const item = (
      <NavLink key={path} to={path} onClick={closeDrawer}>
        {path !== '/scripts' && <Icon aria-hidden size={15} />}
        {label}
      </NavLink>
    );
    if (path !== '/scripts') return item;
    return (
      <details key={path} open={page === 'scripts'}>
        <summary>
          <Icon aria-hidden size={15} />
          {library}
        </summary>
        {item}
      </details>
    );
  }

  const links = me && (
    <nav className={styles.sidebar} aria-label="Навигация кабинета">
      {inAccount && (
        <NavLink to="/reports" onClick={closeDrawer}>
          <ArrowLeft size={15} aria-hidden />В рабочую область
        </NavLink>
      )}
      {(inAccount ? accountMenu : workMenu).map(({ label, items }) => {
        if (items === administration && !can(me, 'administration')) return null;
        const visible = items.filter((item) => can(me, item.action));
        if (!visible.length) return null;
        return (
          <div key={label}>
            <h2>{label}</h2>
            {visible.map(link)}
          </div>
        );
      })}
    </nav>
  );

  return (
    <PageErrorContext value={setPageError}>
      {confirmLogout === version && unsaved && (
        <LeaveConfirm
          resourceWithReport={reportDirty ? resourceDirty : undefined}
          onCancel={() => setConfirmLogout(undefined)}
          onConfirm={() => {
            setConfirmLogout(undefined);
            void endSession();
          }}
        />
      )}
      {me && (
        <a
          className={styles.skip}
          href="#content"
          onClick={(event) => {
            event.preventDefault();
            document.getElementById('content')?.focus();
          }}
        >
          К содержимому
        </a>
      )}
      <header className={page === 'login' ? styles.entryHeader : styles.header}>
        {title &&
          me &&
          (compact ? (
            <button
              type="button"
              className={styles.toggle}
              aria-label="Открыть меню"
              aria-haspopup="dialog"
              onClick={() => drawer.current?.showModal()}
            >
              <Menu size={17} aria-hidden />
            </button>
          ) : (
            <button
              type="button"
              className={styles.toggle}
              aria-label={collapsed ? 'Развернуть меню' : 'Свернуть меню'}
              aria-expanded={!collapsed}
              onClick={() => setMenu({ key, collapsed: !collapsed })}
            >
              {collapsed ? (
                <PanelLeftOpen size={17} aria-hidden />
              ) : (
                <PanelLeftClose size={17} aria-hidden />
              )}
            </button>
          ))}
        {me ? (
          <Link className={styles.homeLink} to="/">
            {brand}
          </Link>
        ) : (
          page !== 'login' && brand
        )}
        {title && (
          <span className={styles.trail} data-library={page === 'scripts' || undefined}>
            {page === 'report' || dashboardCard || datasetCard ? (
              <span ref={setTrail} />
            ) : (
              trailTitle
            )}
          </span>
        )}
        <AccountMenu
          key={account ? version : 'guest'}
          me={account}
          mode={mode}
          setMode={setMode}
          onLogout={() => {
            if (unsaved) setConfirmLogout(version);
            else void endSession();
          }}
        />
      </header>
      {title && me && !compact && !collapsed && links}
      {title && me && compact && (
        <dialog ref={drawer} className={styles.drawer} aria-label="Меню кабинета">
          {links}
          <button type="button" aria-label="Закрыть меню" onClick={() => drawer.current?.close()}>
            <X size={17} aria-hidden />
          </button>
        </dialog>
      )}
      <main
        id="content"
        tabIndex={-1}
        data-wide={
          reportPage ||
          page === 'exploration' ||
          dashboardCard ||
          (datasetCard && (objectId === 'new' || pathname.endsWith('/edit'))) ||
          undefined
        }
        className={page === 'login' ? styles.entry : styles.main}
      >
        <Suspense key={version} fallback={<p role="status">Загружаем страницу…</p>}>
          {page === 'not-found' && <NotFound />}
          {page !== 'not-found' && page !== 'home' && (
            <h1 className={styles.title}>Кабинет отчётов</h1>
          )}
          {page === 'leaving' && (
            <p role="status">
              <LoaderCircle aria-hidden size={15} /> Завершаем сессию…
            </p>
          )}
          {account && notice?.version === version && (
            <>
              <p className={styles.alert} role="alert">
                <CircleAlert aria-hidden size={15} />
                {notice.message}
              </p>
            </>
          )}
          {page === 'catalog' &&
            me &&
            !can(me, 'read_resources') &&
            location?.connectionsDenied && (
              <p className={styles.alert} role="alert">
                <CircleAlert aria-hidden size={15} />
                Подключения доступны редакторам и администраторам.
              </p>
            )}
          {title && failure && (
            <>
              <p className={styles.alert} role="alert">
                <CircleAlert aria-hidden size={15} />
                {failure.message}
              </p>
            </>
          )}
          {page === 'checking' && (
            <p role="status">
              <LoaderCircle aria-hidden size={15} /> Проверяем сессию…
            </p>
          )}
          {page === 'unavailable' && (
            <>
              <p className={styles.alert} role="alert">
                <CircleAlert aria-hidden size={15} />
                Не удалось проверить сессию.
              </p>
              <button type="button" onClick={() => void check()}>
                Повторить проверку
              </button>
            </>
          )}
          {page === 'edit_reports' && (
            <DocumentPage key={key} id={objectId === 'new' ? undefined : objectId} />
          )}
          {page === 'report_access' && objectId && (
            <Access key={key} id={objectId} links={pathname.endsWith('/links')} />
          )}
          {(page === 'versions' ||
            (preserveForm && /^\/reports\/[^/]+\/versions(?:\/|$)/.test(pathname))) &&
            objectId && (
              <Versions
                key={version + ':' + objectId}
                id={objectId}
                version={outputId}
                node={new URLSearchParams(search).get('node_id') ?? undefined}
              />
            )}
          {page === 'own_runs' &&
            (objectId ? <Run key={key} id={objectId} /> : <Journal key={key} />)}
          {(page === 'connections' || (preserveForm && pathname.startsWith('/connections/'))) && (
            <Connections key={key} id={objectId} />
          )}
          {(page === 'secrets' || (preserveForm && pathname.startsWith('/secrets/'))) && (
            <Secrets key={key} id={objectId} />
          )}
          {(page === 'recipients' || (preserveForm && pathname.startsWith('/recipients/'))) && (
            <Recipients key={key} id={objectId} />
          )}
          {(page === 'crons' || (preserveForm && pathname.startsWith('/crons/'))) && (
            <Crons id={objectId} />
          )}
          {(page === 'alert-rules' || (preserveForm && pathname.startsWith('/alert-rules/'))) && (
            <AlertRules key={key} id={objectId} />
          )}
          {(page === 'users' || (preserveForm && pathname.startsWith('/users/'))) && (
            <Users key={key} id={objectId} />
          )}
          {(page === 'groups' || (preserveForm && pathname.startsWith('/groups/'))) && (
            <Groups key={key} id={objectId} />
          )}
          {(page === 'ldap-mappings' ||
            (preserveForm && pathname.startsWith('/ldap-mappings/'))) && (
            <Mappings key={key} id={objectId} />
          )}
          {(page === 'integrations' || (preserveForm && pathname === '/integrations')) && (
            <Integrations key={key} />
          )}
          {page === 'audit' && <Audit key={key} />}
          {page === 'system' && <System key={key} />}
          {(page === 'chats' || (preserveForm && pathname.startsWith('/chats/'))) && (
            <Chats key={key} id={objectId} />
          )}
          {(page === 'scripts' || (preserveForm && pathname.startsWith('/scripts/'))) && (
            <Scripts key={key} id={objectId} />
          )}
          {page === 'home' && <Home key={key} />}
          {page === 'dashboards' && <Dashboards key={objectId} id={objectId} trail={trail} />}
          {(page === 'exploration' || (preserveForm && pathname === '/exploration')) && (
            <Exploration />
          )}
          {page === 'datasets' && (
            <Datasets key={objectId} id={objectId} trail={trail} Workspace={DatasetWorkspace} />
          )}
          {page === 'catalog' && (
            <Catalog key={key} copyDraft={copyDraft} archived={path === '/reports?archived=true'} />
          )}
          {page === 'report' && objectId && (
            <Report
              visited={visited}
              key={key}
              id={objectId}
              node={outputId}
              runId={runId}
              trail={trail}
            />
          )}
          {page === 'login' && <Login brand={brand} />}
          {(page === 'password' || preservedPassword) && (
            <div hidden={page !== 'password'}>
              {account?.source === 'ldap' ? (
                <>
                  <h2>Пароль</h2>
                  <p>Смените пароль в корпоративной системе Active Directory.</p>
                </>
              ) : (
                <Password
                  mustChange={
                    state.status === 'restricted' ||
                    ('preservePassword' in state && state.preservePassword === 'mandatory')
                  }
                  onChanged={passwordChanged}
                  onUncertain={async () => {
                    await check({ notifyIfChanged: true });
                  }}
                />
              )}
            </div>
          )}
          {(page === 'profile' ||
            ((pathname === '/profile' || pathname === '/profile/tokens') &&
              page === 'checking')) && (
            <Profile
              key={pathname}
              tokens={pathname === '/profile/tokens'}
              onSessionEnded={sessionEnded}
              onSessionUncertain={(requestId) => {
                setNotice({
                  version,
                  message:
                    'Не удалось подтвердить завершение сеанса. Проверьте обновлённый список перед повтором.',
                  requestId,
                });
                void check({ notifyIfChanged: true });
              }}
            />
          )}
          {page === 'redirect' && !resourceDirty && state.status === 'authenticated' && (
            <Navigate
              to={
                sessionReturnPath(location?.returnTo, state.me) ?? (afterLogin ? '/' : '/reports')
              }
              state={
                pathname.startsWith('/connections') || pathname.startsWith('/secrets')
                  ? { connectionsDenied: true }
                  : undefined
              }
              replace
            />
          )}
        </Suspense>
      </main>
    </PageErrorContext>
  );
}

export function Shell({ token }: { token?: string }) {
  const [mode, setMode] = useState(() => themeMode.get('dark'));
  const system = useColorScheme(undefined, { getInitialValueInEffect: false });
  const scheme = mode === 'auto' ? system : mode;
  const [updateAvailable, setUpdateAvailable] = useState(false);
  const deferButton = useRef<HTMLButtonElement>(null);
  const returnFocus = useRef<HTMLElement | null>(null);

  useEffect(() => {
    themeMode.subscribe(() => setMode(themeMode.get('dark')));
    return themeMode.unsubscribe;
  }, []);

  function chooseMode(value: ThemeMode) {
    setMode(value);
    themeMode.set(value);
  }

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
    <MantineProvider
      theme={theme}
      defaultColorScheme={scheme}
      forceColorScheme={scheme}
      withCssVariables={false}
      withGlobalClasses={false}
    >
      <div className={styles.shell}>
        <PageBoundary>
          {token ? (
            <>
              <header className={styles.header}>
                {brand}
                <AccountMenu me={undefined} mode={mode} setMode={chooseMode} onLogout={() => {}} />
              </header>
              <main className={styles.main} data-wide>
                <Suspense fallback={<p role="status">Загружаем дашборд…</p>}>
                  <PublicViewer key={token} token={token} />
                </Suspense>
              </main>
            </>
          ) : (
            <SessionPage mode={mode} setMode={chooseMode} />
          )}
        </PageBoundary>
        {updateAvailable && (
          <section
            className={styles.notice}
            aria-labelledby="update-title"
            onKeyDown={(event) => {
              if (event.key === 'Escape') deferUpdate();
            }}
          >
            <div role="alert">
              <h2 id="update-title">
                <TriangleAlert aria-hidden size={15} /> Доступна новая версия кабинета
              </h2>
              <p>Часть страницы не загрузилась. Сохраните изменения перед обновлением.</p>
            </div>
            <div className={styles.actions}>
              <button type="button" ref={deferButton} onClick={deferUpdate}>
                Позже
              </button>
              <button type="button" onClick={() => window.location.reload()}>
                Обновить страницу
              </button>
            </div>
          </section>
        )}
      </div>
    </MantineProvider>
  );
}
