import { MantineProvider } from '@mantine/core';
import { useMediaQuery, useColorScheme } from '@mantine/hooks';
import {
  CircleAlert,
  Bell,
  CalendarClock,
  MessageSquare,
  Send,
  ChevronRight,
  LockKeyhole,
  Files,
  History,
  LoaderCircle,
  Menu,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Sun,
  TriangleAlert,
  X,
} from 'lucide-react';
import {
  Component,
  Suspense,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { Navigate, NavLink, useLocation, useNavigate } from 'react-router';
import { can, useSessionState } from '../entities/session';
import { useDraft, dirty } from '../entities/report-draft';
import { Confirm } from '../shared/ui/Confirm';
import { DocumentPage } from './DocumentPage';
import { UnsavedResourceContext } from '../shared/routes';
import type { Me } from '../shared/api';
import { AccountMenu, type ThemeMode } from './AccountMenu';
import { RequestId } from '../shared/ui/RequestId';
import {
  Access,
  Catalog,
  Connections,
  Secrets,
  Chats,
  AlertRules,
  Users,
  Groups,
  Mappings,
  Audit,
  System,
  Crons,
  Recipients,
  Scripts,
  Journal,
  Run,
  Report,
  Versions,
  Login,
  navigation,
  permittedPage,
  NotFound,
  Password,
  Profile,
} from './Router';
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

class PageBoundary extends Component<{ children: ReactNode }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }

  render() {
    return this.state.failed ? (
      <p role="alert">Не удалось открыть страницу. Обновите кабинет.</p>
    ) : (
      this.props.children
    );
  }
}

function SessionPage({
  mode,
  setMode,
  themeButton,
}: {
  mode: ThemeMode;
  setMode: (mode: ThemeMode) => void;
  themeButton: ReactNode;
}) {
  const { pathname, search, key, state: location } = useLocation();
  const path =
    pathname === '/reports' && new URLSearchParams(search).get('archived') === 'true'
      ? '/reports?archived=true'
      : pathname;
  const { state, version, check, logout, replace } = useSessionState();
  const navigate = useNavigate();
  const { draft, dispatch } = useDraft();
  const [resourceDirty] = useContext(UnsavedResourceContext);
  const reportDirty = draft && dirty(draft);
  const [confirmLogout, setConfirmLogout] = useState(false);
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
    void navigate(target ?? (state.status === 'restricted' ? '/reports' : '/profile'), {
      replace: true,
    });
  }

  async function endSession() {
    if (ending.current === version) return;
    ending.current = version;
    setLeaving(version);
    setNotice(undefined);
    try {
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
  const [, , objectId, , outputId, , runId] = pathname.split('/');
  const reportPage =
    page === 'report' || page === 'edit_reports' || page === 'versions' || page === 'report_access';
  const collapsed = menu?.key === key ? menu.collapsed : reportPage;
  const me = state.status === 'authenticated' && page !== 'leaving' ? state.me : undefined;
  const account = state.status === 'restricted' && page !== 'leaving' ? state.me : me;
  const title = me ? permittedPage(path, me)?.label : page === 'password' ? 'Пароль' : undefined;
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
  const trailTitle = page === 'scripts' ? library + ' / Lua' : title;
  const links = (
    <nav className={styles.sidebar} aria-label="Навигация кабинета">
      {me &&
        navigation.map(({ path, label, action }) => {
          if (!can(me, action)) return null;
          const Icon = {
            '/reports': Files,
            '/runs': History,
            '/secrets': LockKeyhole,
            '/scripts': ChevronRight,
            '/chats': MessageSquare,
            '/crons': CalendarClock,
            '/alert-rules': Bell,
            '/recipients': Send,
          }[path];
          const link = (
            <NavLink key={path} to={path} onClick={() => drawer.current?.close()}>
              {path !== '/scripts' && <Icon aria-hidden size={15} />}
              {label}
            </NavLink>
          );
          if (path !== '/scripts') return link;
          return (
            <details key={path} open={page === 'scripts'}>
              <summary>
                <Icon aria-hidden size={15} />
                {library}
              </summary>
              {link}
            </details>
          );
        })}
    </nav>
  );

  return (
    <>
      {confirmLogout && (reportDirty || resourceDirty) && (
        <Confirm
          title="Выйти из кабинета?"
          action="Выйти"
          onCancel={() => setConfirmLogout(false)}
          onConfirm={() => {
            setConfirmLogout(false);
            void endSession();
          }}
        >
          {reportDirty && <p>Несохранённые изменения отчёта будут потеряны.</p>}
          {resourceDirty && <p>Несохранённые изменения {resourceDirty} будут потеряны.</p>}
        </Confirm>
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
        {page !== 'login' && brand}
        {title && (
          <span className={styles.trail} data-library={page === 'scripts' || undefined}>
            {page === 'report' ? <span ref={setTrail} /> : trailTitle}
          </span>
        )}
        {account ? (
          <AccountMenu
            key={version}
            me={account}
            mode={mode}
            setMode={setMode}
            onLogout={() => {
              if (reportDirty || resourceDirty) setConfirmLogout(true);
              else void endSession();
            }}
          />
        ) : (
          themeButton
        )}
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
        data-report={reportPage || undefined}
        className={page === 'login' ? styles.entry : styles.main}
      >
        <Suspense key={version} fallback={<p role="status">Загружаем страницу…</p>}>
          {page === 'not-found' ? <NotFound /> : <h1 className={styles.title}>Кабинет отчётов</h1>}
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
              {notice.requestId && <RequestId requestId={notice.requestId} />}
            </>
          )}
          {page === 'catalog' &&
            me &&
            !can(me, 'administration') &&
            location?.connectionsDenied && (
              <p className={styles.alert} role="alert">
                <CircleAlert aria-hidden size={15} />
                Управлять подключениями может только администратор.
              </p>
            )}
          {title && failure && (
            <>
              <p className={styles.alert} role="alert">
                <CircleAlert aria-hidden size={15} />
                {failure.message}
              </p>
              {failure.requestId && <RequestId requestId={failure.requestId} />}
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
          {page === 'versions' && objectId && (
            <Versions
              key={objectId}
              id={objectId}
              version={outputId}
              node={new URLSearchParams(search).get('node_id') ?? undefined}
            />
          )}
          {page === 'own_runs' &&
            (objectId ? <Run key={key} id={objectId} /> : <Journal key={key} />)}
          {(page === 'connections' ||
            (page === 'checking' && version > 0 && pathname.startsWith('/connections/'))) && (
            <Connections key={key} id={objectId} />
          )}
          {(page === 'secrets' ||
            (page === 'checking' && version > 0 && pathname.startsWith('/secrets/'))) && (
            <Secrets key={key} id={objectId} />
          )}
          {(page === 'recipients' ||
            ((page === 'checking' || page === 'unavailable') &&
              version > 0 &&
              pathname.startsWith('/recipients/'))) && <Recipients key={key} id={objectId} />}
          {(page === 'crons' ||
            ((page === 'checking' || page === 'unavailable') &&
              version > 0 &&
              pathname.startsWith('/crons/'))) && <Crons id={objectId} />}
          {(page === 'alert-rules' ||
            ((page === 'checking' || page === 'unavailable') &&
              version > 0 &&
              pathname.startsWith('/alert-rules/'))) && <AlertRules key={key} id={objectId} />}
          {(page === 'users' ||
            ((page === 'checking' || page === 'unavailable') &&
              version > 0 &&
              pathname.startsWith('/users/'))) && <Users key={key} id={objectId} />}
          {(page === 'groups' ||
            ((page === 'checking' || page === 'unavailable') &&
              version > 0 &&
              pathname.startsWith('/groups/'))) && <Groups key={key} id={objectId} />}
          {(page === 'ldap-mappings' ||
            ((page === 'checking' || page === 'unavailable') &&
              version > 0 &&
              pathname.startsWith('/ldap-mappings/'))) && <Mappings key={key} id={objectId} />}
          {page === 'audit' && <Audit key={key} />}
          {page === 'system' && <System key={key} />}
          {(page === 'chats' ||
            ((page === 'checking' || page === 'unavailable') &&
              version > 0 &&
              pathname.startsWith('/chats/'))) && <Chats key={key} id={objectId} />}
          {(page === 'scripts' ||
            ((page === 'checking' || page === 'unavailable') &&
              version > 0 &&
              pathname.startsWith('/scripts/'))) && <Scripts key={key} id={objectId} />}
          {page === 'catalog' && (
            <Catalog key={key} copyDraft={copyDraft} archived={path === '/reports?archived=true'} />
          )}
          {page === 'report' && objectId && (
            <Report key={key} id={objectId} node={outputId} runId={runId} trail={trail} />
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
          {(page === 'profile' || (pathname === '/profile' && page === 'checking')) && (
            <Profile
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
          {page === 'redirect' && state.status === 'authenticated' && (
            <Navigate
              to={sessionReturnPath(location?.returnTo, state.me) ?? '/reports'}
              state={pathname.startsWith('/connections') ? { connectionsDenied: true } : undefined}
              replace
            />
          )}
        </Suspense>
      </main>
    </>
  );
}

export function Shell() {
  const [mode, setMode] = useState<ThemeMode>('dark');
  const system = useColorScheme();
  const scheme = mode === 'auto' ? system : mode;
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
    <MantineProvider
      theme={theme}
      forceColorScheme={scheme}
      withCssVariables={false}
      withGlobalClasses={false}
    >
      <div className={styles.shell}>
        <PageBoundary>
          <SessionPage
            mode={mode}
            setMode={setMode}
            themeButton={
              <button
                type="button"
                className={styles.theme}
                aria-label={themeLabel}
                title={themeLabel}
                onClick={() => setMode(scheme === 'dark' ? 'light' : 'dark')}
              >
                <ThemeIcon size={15} aria-hidden />
              </button>
            }
          />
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
