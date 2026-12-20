import { useDebouncedValue } from '@mantine/hooks';
import { useQuery } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, Plus, RefreshCw } from 'lucide-react';
import { useLayoutEffect, useState } from 'react';
import { Link } from 'react-router';
import { can, useListReturn, useSessionState } from '../../../entities/session';
import {
  listUsers,
  pageParams,
  readError,
  type User,
  type ListUsersData,
} from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';
import { UserForm } from './UserForm';
import { Access, Status, LastLogin, roles } from './UserInfo';
import local from './Users.module.css';

type Filters = Omit<NonNullable<ListUsersData['query']>, 'limit' | 'offset'>;

export function Users({ id }: { id?: string }) {
  const { state } = useSessionState();
  const active = state.status === 'authenticated' && can(state.me, 'administration');
  return (
    <section className={styles.page} hidden={!active}>
      {id ? <UserForm key={id} id={id} /> : active && <UserList />}
    </section>
  );
}

function UserList() {
  const { version, state, clearFailure } = useSessionState();
  const path = '/api/v1/users';
  const denied = state.failure?.path === path;
  const { saved, remember, restore } = useListReturn<Filters>(version);
  const [filters, setFilters] = useState<Filters>(saved?.filters ?? {});
  const [page, setPage] = useState(saved?.page ?? 1);
  const [search] = useDebouncedValue(filters.q, 300);
  const ready = search === filters.q;
  const filtered = Object.values(filters).some((v) => v !== undefined);
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const query = { ...filters, limit, offset };
  const result = useQuery({
    queryKey: ['users', version, query],
    queryFn: async ({ signal }): Promise<{ items: User[]; total: number }> => {
      const response = await listUsers({ query, signal });
      if (!response.data?.items) throw readError(response);
      return { items: response.data.items, total: response.data.total };
    },
    enabled: ready && !denied,
    gcTime: 0,
    retry: false,
  });
  const { error } = result;
  const data = ready && !error && !denied ? result.data : undefined;
  function change(next: Filters, nextPage = 1) {
    remember('user-search', next, nextPage);
    setFilters(next);
    setPage(nextPage);
  }
  useLayoutEffect(() => {
    if (!data) return;
    const last = pageParams({ offset }, data.total).offset;
    if (offset > last) {
      change(filters, last / limit + 1);
      document.getElementById('user-search')?.focus();
    } else restore('user-search');
  }, [data, filters, limit, offset, restore]);
  return (
    <>
      <header className={styles.row}>
        <h2>Учётные записи</h2>
        <Link
          className={styles.create}
          id="create-user"
          state={{ fromUsers: true }}
          to="/users/new"
          onClick={() => remember('create-user', filters, page)}
        >
          <Plus size={15} aria-hidden />
          Создать учётную запись
        </Link>
      </header>
      <div className={styles.filters}>
        <label>
          Поиск
          <input
            id="user-search"
            type="search"
            placeholder="Логин, имя или почта"
            value={filters.q ?? ''}
            onChange={(e) => change({ ...filters, q: e.target.value || undefined })}
          />
        </label>
        <label>
          Источник
          <select
            aria-label="Источник"
            value={filters.source ?? ''}
            onChange={(e) =>
              change({ ...filters, source: (e.target.value as Filters['source']) || undefined })
            }
          >
            <option value="">Все источники</option>
            <option value="local">Локальная</option>
            <option value="ldap">LDAP</option>
          </select>
        </label>
        <label>
          Роль
          <select
            aria-label="Роль"
            value={filters.role ?? ''}
            onChange={(e) =>
              change({ ...filters, role: (e.target.value as Filters['role']) || undefined })
            }
          >
            <option value="">Все роли</option>
            <option value="admin">{roles.admin}</option>
            <option value="editor">{roles.editor}</option>
            <option value="viewer">{roles.viewer}</option>
          </select>
        </label>
        <label>
          Состояние
          <select
            aria-label="Состояние"
            value={String(filters.disabled ?? '')}
            onChange={(e) =>
              change({
                ...filters,
                disabled: e.target.value === '' ? undefined : e.target.value === 'true',
              })
            }
          >
            <option value="">Все записи</option>
            <option value="false">Включённые</option>
            <option value="true">Отключённые</option>
          </select>
        </label>
        {filtered && <button onClick={() => change({})}>Сбросить</button>}
        <button
          disabled={!ready || result.isFetching}
          onClick={() => (denied ? clearFailure(path) : void result.refetch())}
        >
          <RefreshCw size={15} aria-hidden />
          Обновить
        </button>
      </div>
      {denied ? null : error ? (
        <div role="alert">
          <CircleAlert size={15} aria-hidden /> {error.message}
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
        </div>
      ) : !data ? (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Загружаем учётные записи…
        </p>
      ) : !data.items.length ? (
        <p role="status">
          {filtered ? 'По заданным условиям ничего не найдено.' : 'Учётных записей пока нет.'}
        </p>
      ) : (
        <>
          <div className={styles.row}>
            <span role="status">
              Всего: {data.total}
              {result.isFetching && ' · Обновляем…'}
            </span>
            {data.total > limit && (
              <>
                <button disabled={page === 1} onClick={() => change(filters, page - 1)}>
                  Назад
                </button>
                {page} из {Math.ceil(data.total / limit)}
                <button
                  disabled={offset + limit >= data.total}
                  onClick={() => change(filters, page + 1)}
                >
                  Далее
                </button>
              </>
            )}
          </div>
          <table className={styles.list + ' ' + local.accounts}>
            <thead>
              <tr>
                <th>Учётная запись</th>
                <th>Доступ</th>
                <th>Состояние</th>
                <th>Последний вход</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((user) => (
                <tr key={user.id}>
                  <td>
                    <Link
                      id={'user-' + user.id}
                      state={{ fromUsers: true }}
                      to={linkTo('/users/:id', { id: user.id })}
                      onClick={(e) => remember(e.currentTarget.id, filters, page)}
                    >
                      {user.login}
                    </Link>{' '}
                    · {user.source === 'local' ? 'Локальная' : 'LDAP'}
                    <br />
                    {user.display_name || '—'}
                    <br />
                    {user.email || '—'}
                  </td>
                  <td>
                    <Access user={user} />
                  </td>
                  <td>
                    <Status user={user} />
                  </td>
                  <td>
                    <LastLogin user={user} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </>
  );
}
