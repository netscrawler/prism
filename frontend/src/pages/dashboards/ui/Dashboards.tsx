import { lazy, useLayoutEffect, useState } from 'react';
import { Link, useLocation } from 'react-router';
import { useBeforeSessionCheck, useListReturn, useSessionState } from '../../../entities/session';
import { listDashboards, pageParams, readError, type DashboardSummary } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { linkTo, usePageError } from '../../../shared/routes';
import { Failure } from '../../../shared/ui/Failure';
import { Paging } from '../../../shared/ui/Paging';
import styles from '../../../shared/ui/Resource.module.css';

const Viewer = lazy(async () => ({ default: (await import('./Viewer')).Viewer }));

const levels = {
  view: 'Просмотр',
  export: 'Экспорт',
  edit: 'Редактирование',
  publish: 'Публикация',
  manage: 'Управление',
};

export function Dashboards({ id, trail }: { id?: string; trail: HTMLSpanElement | null }) {
  if (id) return <Viewer id={id} trail={trail} />;
  return (
    <section className={styles.page}>
      <h2>Дашборды</h2>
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
              <td>{levels[item.level]}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  );
}
