import { useQueryClient } from '@tanstack/react-query';
import type { TransferState } from './Transfer';
import { levels } from '../model/levels';
import { lazy, Suspense, useLayoutEffect, useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import { useBeforeSessionCheck, useListReturn, useSessionState } from '../../../entities/session';
import {
  createDashboard,
  listDashboards,
  pageParams,
  readError,
  type DashboardSummary,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { linkTo, usePageError } from '../../../shared/routes';
import { Failure } from '../../../shared/ui/Failure';
import { Paging } from '../../../shared/ui/Paging';
import styles from '../../../shared/ui/Resource.module.css';

const Transfer = lazy(() => import('./Transfer'));
const Editor = lazy(async () => ({ default: (await import('./Editor')).Editor }));
const Viewer = lazy(async () => ({ default: (await import('./Viewer')).Viewer }));

export function Dashboards({ id, trail }: { id?: string; trail: HTMLSpanElement | null }) {
  const location = useLocation();
  const { state } = useSessionState();
  const author = state.status === 'authenticated' && state.me.role !== 'viewer';
  if (id && new URLSearchParams(location.search).get('edit') === '1')
    return author ? <Editor id={id} trail={trail} /> : <p role="alert">Нет доступа к редактору.</p>;
  if (id) return <Viewer id={id} trail={trail} />;
  return (
    <section className={styles.page}>
      <div className={styles.row}>
        <h2>Дашборды</h2>
        {author && <Create />}
      </div>
      <Catalog />
    </section>
  );
}

function Catalog() {
  const { version, state, clearFailure } = useSessionState();
  const path = '/api/v1/dashboards';
  const denied = state.failure?.path === path;
  const location = useLocation();
  const { saved, remember, restore } = useListReturn(
    version,
    false,
    location.state?.dashboardListKey,
  );
  const [page, setPage] = useState(saved?.page ?? 1);
  useBeforeSessionCheck(() => remember(document.activeElement?.id ?? '', null, page));
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const result = useSourceQuery(
    ['dashboards', version, offset],
    !denied,
    async (signal) => {
      const response = await listDashboards({ query: { limit, offset }, signal });
      if (!response.data) throw readError(response);
      const items: DashboardSummary[] = response.data.items;
      return { items, total: response.data.total };
    },
    true,
  );
  usePageError(result.error, denied);
  const data = result.isFetching || result.error || denied ? undefined : result.data;
  useLayoutEffect(() => {
    if (!data) return;
    const last = pageParams({ offset }, data.total).offset;
    if (offset > last) setPage(last / limit + 1);
    else restore();
  }, [data, limit, offset, restore]);

  if (denied) return <button onClick={() => clearFailure(path)}>Повторить загрузку</button>;
  if (result.error) return <Failure error={result.error} retry={() => result.refetch()} />;
  if (!data) return <p role="status">Загружаем дашборды…</p>;
  if (!data.total) return <p role="status">Нет доступных дашбордов.</p>;
  return (
    <>
      <Paging page={page} total={data.total} setPage={setPage} />
      <table className={styles.list}>
        <thead>
          <tr>
            <th>Название</th>
            <th>Описание</th>
            <th>Доступ</th>
          </tr>
        </thead>
        <tbody>
          {data.items.map((item) => (
            <tr key={item.id}>
              <td>
                <Link
                  id={'dashboard-' + item.id}
                  to={linkTo('/dashboards/:id', { id: item.id })}
                  state={{ dashboardListKey: location.key }}
                  onClick={(event) => remember(event.currentTarget.id, null, page)}
                >
                  {item.name}
                </Link>
              </td>
              <td>{item.description || '—'}</td>
              <td>
                {levels[item.level]}{' '}
                {['edit', 'publish', 'manage'].includes(item.level) && (
                  <Link
                    to={editPath(item.id)}
                    state={{ dashboardListKey: location.key }}
                    id={'edit-' + item.id}
                    onClick={(e) => remember(e.currentTarget.id, null, page)}
                  >
                    Редактировать
                  </Link>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  );
}

function editPath(id: string) {
  return linkTo('/dashboards/:id', { id }) + '?edit=1';
}

function Create() {
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const client = useQueryClient();
  const { version } = useSessionState();
  const [transfer, setTransfer] = useState(() =>
    client.getQueryData<TransferState>(['dashboard-transfer', version]),
  );
  useLayoutEffect(() => {
    client.removeQueries({ queryKey: ['dashboard-transfer', version] });
  }, [client, version]);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Error>();
  if (!open)
    return (
      <>
        <button onClick={() => setTransfer({ mode: 'report' })}>Из отчёта</button>
        <button onClick={() => setTransfer({ mode: 'file' })}>Импорт JSON</button>
        {transfer && (
          <Suspense fallback={<span role="status">Загружаем форму…</span>}>
            <Transfer
              initial={transfer}
              close={() => setTransfer(undefined)}
              created={(id) => void navigate(editPath(id))}
            />
          </Suspense>
        )}
        <button className={styles.create} onClick={() => setOpen(true)}>
          Создать дашборд
        </button>
      </>
    );
  return (
    <form
      className={styles.filters}
      onSubmit={async (e) => {
        e.preventDefault();
        const form = e.currentTarget;
        const name = String(new FormData(form).get('name')).trim();
        setPending(true);
        setError(undefined);
        const result = await createDashboard({
          body: { name, definition: { schema_version: 2, panels: [] } },
        });
        if (!form.isConnected) return;
        setPending(false);
        if (result.data) void navigate(editPath(result.data.id));
        else setError(readError(result));
      }}
    >
      <label>
        Название дашборда
        <input name="name" required pattern=".*\S.*" disabled={pending} />
      </label>
      <button disabled={pending} className={styles.create}>
        Создать
      </button>
      <button
        type="button"
        disabled={pending}
        onClick={() => {
          setOpen(false);
          setError(undefined);
        }}
      >
        Отмена
      </button>
      {error && <Failure error={error} />}
    </form>
  );
}
