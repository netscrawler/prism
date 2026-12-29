import { ArrowLeft, ChevronRight, CircleAlert, LoaderCircle, TriangleAlert } from 'lucide-react';
import { useLayoutEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { Link, Navigate, NavLink, useLocation } from 'react-router';
import { useBeforeSessionCheck, useListReturn, useSessionState } from '../../../entities/session';
import { pageParams, type DatasetLevel } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { linkTo, usePageError } from '../../../shared/routes';
import { ActionBar } from '../../../shared/ui/ActionBar';
import styles from '../../../shared/ui/Resource.module.css';
import { readDataset, readDatasets } from '../api/datasets';
import { Overview, Parameters } from './Overview';
import css from './Datasets.module.css';

const access: Record<DatasetLevel, string> = {
  use: 'Использование',
  view: 'Просмотр',
  edit: 'Редактирование',
  manage: 'Управление',
};

type Props = { id?: string; trail: HTMLSpanElement | null };

export function Datasets({ id, trail }: Props) {
  const { state, clearFailure } = useSessionState();
  const path = id ? '/api/v1/datasets/' + id : '/api/v1/datasets';
  const denied = state.failure?.path === path;
  usePageError(false, denied);
  const { state: origin } = useLocation();
  return (
    <section className={styles.page}>
      {id ? (
        <ActionBar>
          <Link to="/datasets" state={origin}>
            <ArrowLeft size={15} aria-hidden /> К наборам данных
          </Link>
        </ActionBar>
      ) : (
        <h2>Наборы данных</h2>
      )}
      {denied ? (
        <button onClick={() => clearFailure(path)}>Повторить загрузку</button>
      ) : id ? (
        <Card id={id} trail={trail} />
      ) : (
        <Catalog />
      )}
    </section>
  );
}

function Loading({
  error,
  refetch,
  updating,
}: {
  error: Error | null;
  refetch: () => void;
  updating?: boolean;
}) {
  usePageError(error);
  return error ? (
    <div role="alert">
      <CircleAlert size={15} aria-hidden /> {error.message}{' '}
      <button onClick={() => refetch()}>Повторить загрузку</button>
    </div>
  ) : (
    <p role="status">
      <LoaderCircle size={15} aria-hidden />{' '}
      {updating ? 'Обновляем наборы данных…' : 'Загружаем наборы данных…'}
    </p>
  );
}

function Catalog() {
  const { version } = useSessionState();
  const { key, state } = useLocation();
  const { saved, remember, restore } = useListReturn(version, false, state?.datasetListKey);
  const [page, setPage] = useState(saved?.page ?? 1);
  useBeforeSessionCheck(() => remember(document.activeElement?.id ?? '', null, page));
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const result = useSourceQuery(
    ['datasets', version, offset],
    true,
    (signal) => readDatasets(limit, offset, signal),
    true,
  );
  const data = result.isFetching || result.error ? undefined : result.data;
  useLayoutEffect(() => {
    if (!data) return;
    const last = pageParams({ offset }, data.total).offset;
    if (offset > last) setPage(last / limit + 1);
    else restore();
  }, [data, limit, offset, restore]);

  if (!data)
    return (
      <Loading error={result.error} refetch={result.refetch} updating={!!saved || !!result.data} />
    );
  if (!data.total) return <p role="status">Нет доступных наборов данных.</p>;
  const pages = Math.ceil(data.total / limit);
  return (
    <>
      <div className={styles.row}>
        <span role="status">Всего: {data.total}</span>
        {pages > 1 && (
          <>
            <button disabled={page === 1} onClick={() => setPage(page - 1)}>
              Назад
            </button>
            {page} из {pages}
            <button disabled={page === pages} onClick={() => setPage(page + 1)}>
              Далее
            </button>
          </>
        )}
      </div>
      <table className={styles.list + ' ' + css.catalog}>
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
                  id={'dataset-' + item.id}
                  to={linkTo('/datasets/:id', { id: item.id })}
                  state={{ datasetListKey: key }}
                  onClick={(event) => remember(event.currentTarget.id, null, page)}
                >
                  {item.name}
                </Link>
                {item.connection_warning && <Warning />}
              </td>
              <td>{item.description || '—'}</td>
              <td>{access[item.level]}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  );
}

function Warning() {
  return (
    <p className={css.warning}>
      <TriangleAlert size={15} aria-hidden /> Нет доступа к подключению.
    </p>
  );
}

function Card({ id, trail }: Required<Props>) {
  const { version } = useSessionState();
  const { pathname, state } = useLocation();
  const result = useSourceQuery(
    ['dataset', version, id],
    true,
    (signal) => readDataset(id, signal),
    true,
  );
  const item = result.data;
  if (!item || result.error || result.isFetching)
    return <Loading error={result.error} refetch={result.refetch} updating={!!item} />;

  const overview = linkTo('/datasets/:id', { id });
  const parameters = linkTo('/datasets/:id/parameters', { id });
  const canView = item.level !== 'use';
  if (!canView && pathname === parameters) return <Navigate to={overview} replace state={state} />;
  return (
    <>
      {trail &&
        createPortal(
          <>
            <span className={css.parent}>
              Наборы данных <ChevronRight size={13} aria-hidden />{' '}
            </span>
            {item.name}
          </>,
          trail,
        )}
      <h2>{item.name}</h2>
      <nav className={css.tabs} aria-label="Разделы набора данных">
        <NavLink to={overview} end state={state}>
          Обзор
        </NavLink>
        {canView && (
          <NavLink to={parameters} state={state}>
            Параметры
          </NavLink>
        )}
      </nav>
      {item.connection_warning && <Warning />}
      {pathname === parameters ? <Parameters graph={item.graph} /> : <Overview item={item} />}
    </>
  );
}
