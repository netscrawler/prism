import { useQuery } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, Plus, RefreshCw } from 'lucide-react';
import { useLayoutEffect, useState } from 'react';
import { Link } from 'react-router';
import { can, useListReturn, useSessionState } from '../../../entities/session';
import { pageParams } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';
import { readGroups } from '../api/card';
import { GroupForm } from './GroupForm';

export function Groups({ id }: { id?: string }) {
  const { state } = useSessionState();
  const active = state.status === 'authenticated' && can(state.me, 'administration');
  return (
    <section className={styles.page} hidden={!active}>
      {id ? <GroupForm key={id} id={id} /> : active && <GroupList />}
    </section>
  );
}

function GroupList() {
  const { version, state, clearFailure } = useSessionState();
  const path = '/api/v1/groups';
  const denied = state.failure?.path === path;
  const { saved, remember, restore } = useListReturn<string>(version);
  const [search, setSearch] = useState(saved?.filters ?? '');
  const [requested, setRequested] = useState(saved?.page ?? 1);
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: ['groups', version, 'admin'],
    queryFn: ({ signal }) => readGroups(signal),
    enabled: !denied,
    gcTime: 0,
    retry: false,
  });
  const term = search.trim().toLowerCase();
  const rows = term ? data?.filter((group) => group.name.toLowerCase().includes(term)) : data;
  const { limit } = pageParams();
  const totalPages = Math.max(1, Math.ceil((rows?.length ?? 0) / limit));
  const page = Math.min(requested, totalPages);
  const offset = (page - 1) * limit;
  function change(next: string, nextPage = 1) {
    remember('group-search', next, nextPage);
    setSearch(next);
    setRequested(nextPage);
  }
  useLayoutEffect(() => {
    if (data && !error && !denied) restore('group-search');
  }, [data, error, denied, restore]);

  return (
    <>
      <header className={styles.row}>
        <h2>Группы доступа</h2>
        <Link
          className={styles.create}
          id="create-group"
          state={{ fromGroups: true }}
          to="/groups/new"
          onClick={() => remember('create-group', search, page)}
        >
          <Plus size={15} aria-hidden />
          Создать группу
        </Link>
      </header>
      <div className={styles.filters}>
        <label>
          Поиск
          <input
            id="group-search"
            type="search"
            placeholder="Имя группы"
            value={search}
            onChange={(e) => change(e.target.value)}
          />
        </label>
        {search && <button onClick={() => change('')}>Сбросить</button>}
        <button
          disabled={isFetching}
          onClick={() => (denied ? clearFailure(path) : void refetch())}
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
      ) : !rows ? (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Загружаем группы…
        </p>
      ) : !rows.length ? (
        <p role="status">
          {term ? 'По заданным условиям ничего не найдено.' : 'Групп пока нет.'}
          {isFetching && ' Обновляем…'}
        </p>
      ) : (
        <>
          <div className={styles.row}>
            <span role="status">
              Всего: {rows.length}
              {isFetching && ' · Обновляем…'}
            </span>
            {totalPages > 1 && (
              <>
                <button disabled={page === 1} onClick={() => change(search, page - 1)}>
                  Назад
                </button>
                {page} из {totalPages}
                <button disabled={page === totalPages} onClick={() => change(search, page + 1)}>
                  Далее
                </button>
              </>
            )}
          </div>
          <table className={styles.list}>
            <thead>
              <tr>
                <th>Имя группы</th>
                <th>Создана</th>
                <th>Ревизия</th>
              </tr>
            </thead>
            <tbody>
              {rows.slice(offset, offset + limit).map((group) => (
                <tr key={group.id}>
                  <td>
                    <Link
                      id={'group-' + group.id}
                      state={{ fromGroups: true }}
                      to={linkTo('/groups/:id', { id: group.id })}
                      onClick={(e) => remember(e.currentTarget.id, search, page)}
                    >
                      {group.name}
                    </Link>
                  </td>
                  <td>
                    <time dateTime={group.created_at}>
                      {new Date(group.created_at).toLocaleString('ru-RU', {
                        dateStyle: 'short',
                        timeStyle: 'long',
                      })}
                    </time>
                  </td>
                  <td>{group.revision}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </>
  );
}
