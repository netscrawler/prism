import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import { readUsers, type readError, type User } from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';
import { addMember, belongs } from '../api/members';
import css from './Members.module.css';

function name(user: User) {
  return user.display_name ? user.display_name + ' (' + user.login + ')' : user.login;
}

function Roster({ title, users }: { title: string; users: User[] }) {
  const [limit, setLimit] = useState(50);
  return (
    <>
      <h4>
        {title} · {users.length}
      </h4>
      {users.length === 0 ? (
        <p>Нет участников.</p>
      ) : (
        <ul>
          {users.slice(0, limit).map((user) => (
            <li key={user.id}>{name(user)}</li>
          ))}
        </ul>
      )}
      {users.length > limit && <button onClick={() => setLimit(limit + 50)}>Показать ещё</button>}
    </>
  );
}

type Outcome = { login: string; message: string; requestId?: string | null };

export function Members({ groupId, disabled }: { groupId: string; disabled: boolean }) {
  const { version, state, refreshProfile, clearFailure } = useSessionState();
  const client = useQueryClient();
  const active = state.status === 'authenticated' && state.me.role === 'admin';
  const denied = state.failure?.path === '/api/v1/users';
  const [search, setSearch] = useState('');
  const [limit, setLimit] = useState(50);
  const [selected, setSelected] = useState<string[]>([]);
  const [results, setResults] = useState<Outcome[]>([]);
  const [busy, setBusy] = useState(false);
  const pending = useRef<AbortController | null>(null);
  useLayoutEffect(() => () => pending.current?.abort(), [active]);
  const {
    data = [],
    error,
    isFetching,
    refetch,
  } = useQuery({
    queryKey: ['group-members', version, groupId],
    queryFn: ({ signal }) => readUsers(signal),
    enabled: active && !denied,
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  });
  const members = data.filter((user) => belongs(user, groupId));
  const term = search.trim().toLowerCase();
  const available = data.filter((user) => user.source === 'local' && !belongs(user, groupId));
  const candidates = available.filter((user) => name(user).toLowerCase().includes(term));
  const picked = available.filter((user) => selected.includes(user.id));

  async function add() {
    if (pending.current || disabled || !active || !picked.length) return;
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true);
    setResults([]);
    const outcomes: Outcome[] = [];
    let deniedAccess = false;
    for (const user of picked) {
      const { login, id } = user;
      if (controller.signal.aborted || deniedAccess) {
        outcomes.push({ login, message: 'Прервано. Проверьте состав.' });
        continue;
      }
      try {
        outcomes.push({ login, ...(await addMember(id, groupId, controller.signal)) });
      } catch (reason) {
        const failure = reason as ReturnType<typeof readError>;
        outcomes.push({
          login,
          message: controller.signal.aborted
            ? 'Прервано. Проверьте состав.'
            : [
                failure.message,
                ...(failure.fields ?? []).map((field) => field.message || field.code),
              ].join(' '),
          requestId: failure.requestId,
        });
        if (failure.status === 401 || failure.status === 403) deniedAccess = true;
      }
    }
    setResults(outcomes);
    setSelected([]);
    for (const key of ['user', 'users']) void client.resetQueries({ queryKey: [key, version] });
    if (!controller.signal.aborted && !deniedAccess) {
      await refetch();
      if (!controller.signal.aborted && picked.some((user) => user.id === state.me.id)) {
        const profile = await refreshProfile(controller.signal, groupId);
        if (!profile.ok)
          setResults([
            ...outcomes,
            {
              login: state.me.login,
              message: 'Не удалось обновить профиль.',
              requestId: profile.requestId,
            },
          ]);
      }
    }
    pending.current = null;
    setBusy(false);
  }
  function filter(value: string) {
    setSearch(value);
    setLimit(50);
  }
  return (
    <section className={css.members} aria-label="Участники">
      <div className={styles.row}>
        <h3>Участники</h3>
        <button
          disabled={busy || isFetching}
          onClick={() => (denied ? clearFailure('/api/v1/users') : void refetch())}
        >
          Обновить состав
        </button>
      </div>
      {isFetching && <p role="status">{data.length ? 'Обновляем состав…' : 'Загружаем состав…'}</p>}
      {results.length > 0 && (
        <ul role="status">
          {results.map(({ login, message, requestId }) => (
            <li key={login + message}>
              {login} — {message}
              {requestId && <RequestId requestId={requestId} />}
            </li>
          ))}
        </ul>
      )}
      {denied || error ? (
        <div role="alert">
          {error?.message ?? 'Нет доступа к составу.'}
          {error && 'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
        </div>
      ) : (
        !isFetching && (
          <>
            <Roster
              title="Локальные учётные записи"
              users={members.filter((user) => user.source === 'local')}
            />
            <Roster title="Из AD" users={members.filter((user) => user.source === 'ldap')} />
            <div className={styles.filters}>
              <label>
                Имя или логин
                <input
                  type="search"
                  value={search}
                  onChange={(event) => filter(event.target.value)}
                />
              </label>
              {search && <button onClick={() => filter('')}>Сбросить поиск</button>}
            </div>
            {!candidates.length && (
              <p>{term ? 'Никого не найдено.' : 'Нет локальных учётных записей для добавления.'}</p>
            )}
            {candidates.slice(0, limit).map((user) => (
              <label key={user.id}>
                <input
                  type="checkbox"
                  disabled={busy}
                  checked={selected.includes(user.id)}
                  onChange={(event) =>
                    setSelected(
                      event.target.checked
                        ? [...selected, user.id]
                        : selected.filter((id) => id !== user.id),
                    )
                  }
                />
                {name(user)}
              </label>
            ))}
            {candidates.length > limit && (
              <button onClick={() => setLimit(limit + 50)}>Показать ещё</button>
            )}
            <button disabled={disabled || busy || !picked.length} onClick={() => void add()}>
              {busy ? 'Добавляем…' : 'Добавить выбранных (' + picked.length + ')'}
            </button>
          </>
        )
      )}
    </section>
  );
}
