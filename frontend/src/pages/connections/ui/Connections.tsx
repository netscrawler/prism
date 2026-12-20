import { useDebouncedValue } from '@mantine/hooks';
import { useQuery } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, Plus, RefreshCw } from 'lucide-react';
import { useLayoutEffect, useState } from 'react';
import { Link } from 'react-router';
import { can, useListReturn, useSessionState } from '../../../entities/session';
import { pageParams, type ConnectionKind } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import { readConnections } from '../api/connections';
import { kindNames } from '../model/kinds';
import { ConnectionCard } from './ConnectionCard';
import styles from './Connections.module.css';

type Filters = { q: string; kind: ConnectionKind | '' };
const empty: Filters = { q: '', kind: '' };

export function Connections({ id }: { id?: string }) {
  const { state } = useSessionState();
  const admin = state.status === 'authenticated' && can(state.me, 'manage_resources');
  return (
    <section className={styles.page} hidden={state.status !== 'authenticated'}>
      {id ? <ConnectionCard id={id} admin={admin} /> : <List admin={admin} />}
    </section>
  );
}

function List({ admin }: { admin: boolean }) {
  const { version } = useSessionState();
  const { saved, remember, restore } = useListReturn<Filters>(version);
  const [filters, setFilters] = useState(saved?.filters ?? empty);
  const [page, setPage] = useState(saved?.page ?? 1);
  const [search] = useDebouncedValue(filters.q, 300);
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const query = { q: filters.q || undefined, kind: filters.kind || undefined, limit, offset };
  const ready = search === filters.q;
  const result = useQuery({
    queryKey: ['connections', version, query],
    queryFn: ({ signal }) => readConnections(query, signal),
    enabled: ready,
    gcTime: 0,
    retry: false,
  });
  const { error } = result;
  const data = ready && !error ? result.data : undefined;
  function change(next: Filters, nextPage = 1) {
    remember(document.activeElement?.id || 'connection-search', next, nextPage);
    setFilters(next);
    setPage(nextPage);
  }
  useLayoutEffect(() => {
    if (!data) return;
    const last = pageParams({ offset }, data.total).offset;
    if (offset > last) {
      document.getElementById('connection-search')?.focus();
      change(filters, last / limit + 1);
    } else restore('connection-search');
  }, [data, filters, limit, offset, restore]);

  return (
    <>
      <header className={styles.row}>
        <h2>Подключения</h2>
        {admin && (
          <Link
            className={styles.create}
            id="create-connection"
            state={{ fromConnections: true }}
            to="/connections/new"
            onClick={() => remember('create-connection', filters, page)}
          >
            <Plus size={15} aria-hidden /> Создать подключение
          </Link>
        )}
      </header>
      <div className={styles.filters}>
        <label>
          Поиск
          <input
            id="connection-search"
            type="search"
            placeholder="Имя подключения"
            value={filters.q}
            onChange={(e) => change({ ...filters, q: e.target.value })}
          />
        </label>
        <label>
          Вид
          <select
            aria-label="Вид"
            value={filters.kind}
            onChange={(e) => change({ ...filters, kind: e.target.value as Filters['kind'] })}
          >
            <option value="">Все виды</option>
            {Object.entries(kindNames).map(([kind, name]) => (
              <option key={kind} value={kind}>
                {name}
              </option>
            ))}
          </select>
        </label>
        {(filters.q || filters.kind) && <button onClick={() => change(empty)}>Сбросить</button>}
        <button disabled={!ready || result.isFetching} onClick={() => void result.refetch()}>
          <RefreshCw size={15} aria-hidden />
          Обновить
        </button>
      </div>
      {error ? (
        <div role="alert">
          <CircleAlert size={15} aria-hidden /> {error.message}
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
        </div>
      ) : !data ? (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Загружаем подключения…
        </p>
      ) : !data.items.length ? (
        <p role="status">
          {filters.q || filters.kind
            ? 'По заданным условиям ничего не найдено.'
            : 'Подключений пока нет.'}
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
          <table className={styles.list}>
            <thead>
              <tr>
                <th>Имя</th>
                <th>Вид</th>
                <th>Ревизия</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((row) => (
                <tr key={row.id}>
                  <td>
                    <Link
                      id={'connection-' + row.id}
                      to={linkTo('/connections/:id', { id: row.id })}
                      state={{ fromConnections: true }}
                      onClick={(e) => remember(e.currentTarget.id, filters, page)}
                    >
                      {row.name}
                    </Link>
                  </td>
                  <td>{kindNames[row.kind]}</td>
                  <td>{row.revision ?? '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </>
  );
}
