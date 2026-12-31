import type { QueryClient } from '@tanstack/react-query';
import {
  createContext,
  useContext,
  useEffectEvent,
  useLayoutEffect,
  useSyncExternalStore,
} from 'react';
import type { AccessFailure, Me } from '../../../shared/api';
import { requestLogout } from '../api/endSession';
import { readSession, SessionReadError } from '../api/readSession';

type ActiveSession = { status: 'restricted' | 'authenticated'; me: Me };
type SessionFailure = Omit<AccessFailure, 'handledLocally'> & { localVersion?: number };
export type SessionState = (
  | { status: 'checking' | 'unavailable'; preservePassword?: 'mandatory' | 'local' }
  | { status: 'guest'; ended?: true }
  | ActiveSession
) & { failure?: SessionFailure };

const sessionKey = ['session', 'me'] as const;
const initialState: SessionState = { status: 'checking' };

function sameGroups(previous: Me, current: Me): boolean {
  const before = previous.group_details;
  const after = current.group_details;
  if (before && after) {
    return (
      before.length === after.length &&
      before.every((group, index) => {
        const next = after[index];
        return group.id === next?.id && group.name === next.name;
      })
    );
  }
  return (
    !before &&
    !after &&
    previous.groups.length === current.groups.length &&
    previous.groups.every((name) => current.groups.includes(name))
  );
}

function sameAccess(previous: Me, current: Me): boolean {
  return (
    previous.id === current.id &&
    previous.role === current.role &&
    previous.csrf_token === current.csrf_token &&
    previous.must_change_password === current.must_change_password &&
    previous.permissions.length === current.permissions.length &&
    previous.permissions.every((permission) => current.permissions.includes(permission)) &&
    sameGroups(previous, current)
  );
}

export function createSession(
  queries: QueryClient,
  notifyChange: (event?: 'ended') => void = () => {},
) {
  queries.setQueryDefaults(['list-return'], { gcTime: Infinity });
  queries.setQueryDefaults(['run-pause'], { gcTime: Infinity });
  queries.setQueryDefaults(['unconfirmed-run'], { gcTime: Infinity });
  queries.setQueryDefaults(['draft-test'], { gcTime: Infinity });
  queries.setQueryDefaults(sessionKey, { gcTime: Infinity });
  const beforeCheck = new Set<() => void>();
  let pending:
    { request: AbortController; result: Promise<SessionState['status'] | undefined> } | undefined;
  let previous: ActiveSession | undefined;
  let hadSession = false;
  try {
    hadSession = sessionStorage.getItem('prism.hadSession') === '1';
  } catch {
    // Без хранилища вкладки отличаем завершение только до перезагрузки.
  }
  let version = 0;
  let failure: SessionFailure | undefined;

  const getState = () => queries.getQueryData<SessionState>(sessionKey) ?? initialState;
  const subscribe = (listener: () => void) => queries.getQueryCache().subscribe(listener);

  function getMe(): Me | undefined {
    const state = getState();
    return 'me' in state ? state.me : undefined;
  }

  function setState(next: SessionState) {
    queries.setQueryData(sessionKey, failure ? { ...next, failure } : next);
  }

  function stop() {
    pending?.request.abort();
    pending = undefined;
  }

  function rememberSession(active: boolean) {
    if (active === hadSession) return;
    hadSession = active;
    try {
      if (active) sessionStorage.setItem('prism.hadSession', '1');
      else sessionStorage.removeItem('prism.hadSession');
    } catch {
      // Проверка доступа не зависит от доступности хранилища.
    }
  }

  function guest(): SessionState {
    return hadSession ? { status: 'guest', ended: true } : { status: 'guest' };
  }

  function apply(me: Me | null) {
    if (me) rememberSession(true);
    setState(
      me ? { status: me.must_change_password ? 'restricted' : 'authenticated', me } : guest(),
    );
  }

  function concealed(status: 'checking' | 'unavailable'): SessionState {
    const preservePassword =
      previous?.status === 'restricted'
        ? 'mandatory'
        : previous?.me.source === 'local'
          ? 'local'
          : undefined;
    return preservePassword ? { status, preservePassword } : { status };
  }

  function suspend() {
    stop();
    const state = getState();
    if ('me' in state) {
      previous = state;
      for (const remember of beforeCheck) remember();
    }
    void queries.cancelQueries();
    setState(concealed('checking'));
  }

  async function read(request: AbortController, keepGuest: boolean) {
    try {
      const current = await readSession(request.signal);
      if (pending?.request !== request) return;
      const sameGuest = keepGuest && !current;
      if (!sameGuest && (!current || !previous || !sameAccess(previous.me, current))) {
        version += 1;
        if (previous?.me.id !== current?.id) failure = undefined;
        queries.clear();
      }
      previous = undefined;
      apply(current);
      return getState().status;
    } catch {
      if (pending?.request !== request) return;
      queries.clear();
      setState(keepGuest ? guest() : concealed('unavailable'));
      return 'unavailable';
    } finally {
      if (pending?.request === request) pending = undefined;
    }
  }

  async function check({ preserveGuest = false, notifyIfChanged = false, restart = false } = {}) {
    const checkedVersion = version;
    const result = pending && !restart ? pending.result : startCheck(preserveGuest);
    const status = await result;
    if (notifyIfChanged && status && status !== 'unavailable' && version !== checkedVersion)
      notifyChange();
    return status;
  }

  function startCheck(preserveGuest: boolean, foreign?: 'changed' | 'ended') {
    const keepGuest = preserveGuest && getState().status === 'guest';
    if (foreign) {
      if (foreign === 'ended') rememberSession(false);
      stop();
      version += 1;
      previous = undefined;
      failure = undefined;
      queries.clear();
      setState(initialState);
    } else if (!keepGuest) {
      suspend();
    }

    const request = new AbortController();
    const result = read(request, keepGuest);
    pending = { request, result };
    return result;
  }

  function replace(me: Me | null, expected = version, expired = false) {
    if (expected !== version) {
      notifyChange();
      void startCheck(false, 'changed');
      return false;
    }
    stop();
    version += 1;
    previous = undefined;
    failure = undefined;
    queries.clear();
    if (!me && !expired) rememberSession(false);
    apply(me);
    notifyChange(me || expired ? undefined : 'ended');
    return true;
  }

  async function refreshProfile(
    signal = new AbortController().signal,
    changedGroup?: string | { name: string },
  ): Promise<{ ok: boolean; requestId?: string | null }> {
    const current = getMe();
    if (!current) return { ok: false };
    try {
      const next = await readSession(signal);
      if (signal.aborted || current !== getMe()) return { ok: false };
      // При сверке своей группы сохраняем форму, только если остальной доступ не изменился.
      const changed = !next || !sameAccess(current, next);
      if (changed) {
        const changedGroupId =
          typeof changedGroup === 'string'
            ? changedGroup
            : next?.group_details?.find((group) => group.name === changedGroup?.name)?.id;
        const withoutGroup = (me: Me) => ({
          ...me,
          group_details: me.group_details?.filter((group) => group.id !== changedGroupId),
        });
        if (
          !next ||
          !changedGroupId ||
          current.role !== 'admin' ||
          !sameAccess(withoutGroup(current), withoutGroup(next))
        ) {
          replace(next, version, !next);
          return { ok: false };
        }
      }
      apply(next);
      if (changed) notifyChange();
      return { ok: true };
    } catch (error) {
      return {
        ok: false,
        requestId: error instanceof SessionReadError ? error.requestId : undefined,
      };
    }
  }

  function readCsrf() {
    return getMe()?.csrf_token ?? null;
  }

  async function logout(expected: number) {
    if (expected !== version) return { status: 'stale' } as const;
    const result = await requestLogout();
    if (result.confirmed) return { status: replace(null, expected) ? 'ended' : 'stale' } as const;
    if (expected !== version) return { status: 'stale' } as const;
    return { status: 'unconfirmed', requestId: result.requestId } as const;
  }

  function reject(expected: number, status: number, detail: AccessFailure) {
    if (expected !== version) return;
    if (status === 403)
      failure = {
        path: detail.path,
        method: detail.method,
        code: detail.code,
        message: detail.message,
        requestId: detail.requestId,
        localVersion: detail.handledLocally ? expected : undefined,
      };
    void check();
  }

  function clearFailure(path: string) {
    if (failure?.path !== path) return;
    failure = undefined;
    const state = { ...getState() };
    delete state.failure;
    setState(state);
  }

  return {
    telegramUnlinked() {
      const me = getMe();
      if (me?.telegram_linked)
        apply({
          ...me,
          telegram_linked: false,
          personal_delivery: { ...me.personal_delivery, telegram: null },
        });
    },
    beforeCheck,
    foreignChange(event: 'changed' | 'ended') {
      return startCheck(false, event);
    },
    recheckAfterLogin() {
      // Cookie уже изменилась во всех вкладках, даже если проверка профиля не ответит.
      notifyChange();
      return check({ restart: true });
    },
    check,
    clearFailure,
    getState,
    getVersion: () => version,
    logout,
    readCsrf,
    refreshProfile,
    reject,
    replace,
    stop,
    subscribe,
    suspend,
  };
}

const SessionContext = createContext<ReturnType<typeof createSession> | null>(null);
export const SessionScope = SessionContext.Provider;

export function useSessionState() {
  const session = useContext(SessionContext);
  if (!session) throw new Error('Хранилище сессии не подключено');
  const state = useSyncExternalStore(session.subscribe, session.getState, session.getState);
  return {
    state,
    version: session.getVersion(),
    getVersion: session.getVersion,
    check: session.check,
    recheckAfterLogin: session.recheckAfterLogin,
    clearFailure: session.clearFailure,
    refreshProfile: session.refreshProfile,
    telegramUnlinked: session.telegramUnlinked,
    logout: session.logout,
    replace: session.replace,
  };
}

export function useSession(): Me {
  const { state } = useSessionState();
  if (state.status !== 'authenticated') throw new Error('Для этой страницы нужна полная сессия');
  return state.me;
}

// Запоминаем положение до того, как проверка сессии уберёт список со страницы.
export function useBeforeSessionCheck(save: () => void) {
  const session = useContext(SessionContext);
  const remember = useEffectEvent(save);
  useLayoutEffect(() => {
    const listener = () => remember();
    session?.beforeCheck.add(listener);
    return () => {
      session?.beforeCheck.delete(listener);
    };
  }, [session]);
}
