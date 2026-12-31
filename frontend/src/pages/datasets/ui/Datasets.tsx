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
import { isTemporaryReadError, pageParams } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { datasetDraftId, linkTo, usePageError } from '../../../shared/routes';
import { Dependencies } from './Dependencies';
import { levels } from '../model/levels';
import { Runs } from './Runs';
import { Access } from './Access';
import { History } from './History';
import { Actions, Paging, Tabs } from './Navigation';
import styles from '../../../shared/ui/Resource.module.css';
import { readDataset, readDatasets } from '../api/datasets';
import { Data } from './Data';
import { DraftEditor } from './DraftEditor';
import { Overview, Parameters, ReadonlyGraph, ReadonlyRefresh } from './Overview';
import css from './Datasets.module.css';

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
        state.failure?.code === 'csrf_failed' && (
          <button onClick={() => clearFailure(path)}>Повторить загрузку</button>
        )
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
      {isTemporaryReadError(error) && <button onClick={() => refetch()}>Повторить загрузку</button>}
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
  return (
    <>
      <Paging page={page} total={data.total} setPage={setPage} />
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
              <td>{levels[item.level]}</td>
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
  const [updatingWarning, setUpdatingWarning] = useState(false);
  const item = result.data;
  if (!item || result.error || (result.isFetching && !updatingWarning))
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
  const canEdit = author && (item.level === 'edit' || item.level === 'manage');
  const access = pathname === linkTo('/datasets/:id/access', { id });
  if ((!canView && !data && pathname !== overview) || (access && !author))
    return (
      <Navigate
        to={overview}
        replace
        state={{ ...state, restrictedTab: access ? 'access' : 'details' }}
      />
    );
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
      {datasetDraftId(pathname) && canEdit ? (
        <DraftEditor
          id={id}
          Workspace={Workspace}
          publishedMaterialized={item.published_materialized}
        />
      ) : (
        <>
          <Actions />
          <h2>{item.name}</h2>
          <Tabs id={id} canView={canView} author={author} />
          {pathname === overview && state?.restrictedTab === 'access' && (!author || !canView) && (
            <p role="status">Открыли обзор. У вас нет права менять доступ к набору.</p>
          )}
          {pathname === overview && state?.restrictedTab === 'details' && !canView && (
            <p role="status">Открыли обзор. Этот раздел набора недоступен.</p>
          )}
          {pathname === editor && !canEdit && (
            <p role="status">Открыли в режиме просмотра. Редактирование недоступно.</p>
          )}
          {data &&
            (item.published ? <Data id={id} /> : <p role="status">Набор ещё не опубликован.</p>)}
          {pathname === linkTo('/datasets/:id/dependencies', { id }) && <Dependencies id={id} />}
          {pathname === linkTo('/datasets/:id/history', { id }) && (
            <History id={id} canEdit={canEdit} etag={item.etag} reload={result.refetch} />
          )}
          {pathname === linkTo('/datasets/:id/runs', { id }) && <Runs id={id} />}
          {access && (
            <Access
              item={item}
              reload={result.refetch}
              updateWarning={async () => {
                setUpdatingWarning(true);
                await result.refetch();
                setUpdatingWarning(false);
              }}
            />
          )}
          {refresh && <ReadonlyRefresh item={item} />}
          {pathname === parameters && <Parameters graph={item.graph} />}
          {pathname === editor && <ReadonlyGraph graph={item.graph} />}
          {pathname === overview && <Overview item={item} />}
        </>
      )}
    </>
  );
}
