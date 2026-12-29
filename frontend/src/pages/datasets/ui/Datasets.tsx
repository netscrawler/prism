import { ChevronRight, CircleAlert, LoaderCircle, TriangleAlert } from 'lucide-react';
import { type ComponentType, useLayoutEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { Link, Navigate, useLocation } from 'react-router';
import {
  can,
  useBeforeSessionCheck,
  useListReturn,
  useSessionState,
} from '../../../entities/session';
import { pageParams, type DatasetLevel } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { datasetDraftId, linkTo, usePageError } from '../../../shared/routes';
import { Actions, Tabs } from './Navigation';
import styles from '../../../shared/ui/Resource.module.css';
import { readDataset, readDatasets } from '../api/datasets';
import { Data } from './Data';
import { DraftEditor } from './DraftEditor';
import { Overview, Parameters, ReadonlyGraph, ReadonlyRefresh } from './Overview';
import css from './Datasets.module.css';

const access: Record<DatasetLevel, string> = {
  use: 'Использование',
  view: 'Просмотр',
  edit: 'Редактирование',
  manage: 'Управление',
};

export type WorkspaceProps = {
  text: string;
  parameters: boolean;
  onCommit: (text: string) => void;
};
type Props = {
  id?: string;
  trail: HTMLSpanElement | null;
  Workspace: ComponentType<WorkspaceProps>;
};

export function Datasets({ id, trail, Workspace }: Props) {
  const { state, clearFailure } = useSessionState();
  const path = id ? '/api/v1/datasets/' + id : '/api/v1/datasets';
  const denied = state.failure?.path === path;
  usePageError(false, denied);
  const { pathname } = useLocation();
  const author = state.status === 'authenticated' && can(state.me, 'edit_reports');
  if (id === 'new')
    return (
      <section className={styles.page}>
        {trail && createPortal('Новый набор данных', trail)}
        <DraftEditor Workspace={Workspace} />
      </section>
    );
  const draft = datasetDraftId(pathname);
  return (
    <section className={styles.page}>
      {denied && id && <Actions />}
      {!id && (
        <div className={styles.row}>
          <h2>Наборы данных</h2>
          {author && (
            <Link className={styles.create} to="/datasets/new">
              Создать набор
            </Link>
          )}
        </div>
      )}
      {denied ? (
        <button onClick={() => clearFailure(path)}>Повторить загрузку</button>
      ) : id ? (
        <Card
          key={draft ? 'draft' : pathname}
          id={id}
          trail={trail}
          Workspace={Workspace}
          author={author}
        />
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

function Card({ id, trail, Workspace, author }: Required<Props> & { author: boolean }) {
  const { version } = useSessionState();
  const { pathname, state } = useLocation();
  const result = useSourceQuery(['dataset', version, id], true, (signal) =>
    readDataset(id, signal),
  );
  const item = result.data;
  if (!item || result.error || result.isFetching)
    return (
      <>
        <Actions />
        <Loading error={result.error} refetch={result.refetch} updating={!!item} />
      </>
    );

  const overview = linkTo('/datasets/:id', { id });
  const data = pathname === linkTo('/datasets/:id/data', { id });
  const refresh = pathname === linkTo('/datasets/:id/refresh', { id });
  const parameters = linkTo('/datasets/:id/parameters', { id });
  const canView = item.level !== 'use';
  const editor = linkTo('/datasets/:id/edit', { id });
  const editing =
    datasetDraftId(pathname) && author && (item.level === 'edit' || item.level === 'manage');
  if (!canView && !data && pathname !== overview)
    return <Navigate to={overview} replace state={state} />;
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
      {item.connection_warning && <Warning />}
      {editing ? (
        <DraftEditor
          id={id}
          Workspace={Workspace}
          publishedMaterialized={item.published_materialized}
        />
      ) : (
        <>
          <Actions />
          <h2>{item.name}</h2>
          <Tabs id={id} canView={canView} />
          {data &&
            (item.published ? <Data id={id} /> : <p role="status">Набор ещё не опубликован.</p>)}
          {refresh && <ReadonlyRefresh item={item} />}
          {pathname === parameters && <Parameters graph={item.graph} />}
          {pathname === editor && <ReadonlyGraph graph={item.graph} />}
          {pathname === overview && <Overview item={item} />}
        </>
      )}
    </>
  );
}
