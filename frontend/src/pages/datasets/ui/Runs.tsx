import { useState } from 'react';
import { Link } from 'react-router';
import { readRuns, runContext, RunStatus } from '../../../entities/run';
import { can, useSession, useSessionState } from '../../../entities/session';
import { pageParams } from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { linkTo } from '../../../shared/routes';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { Paging } from './Navigation';

export function Runs({ id }: { id: string }) {
  const me = useSession();
  const { version } = useSessionState();
  const [page, setPage] = useState(1);
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const result = useSourceQuery(['dataset-runs', version, id, offset], true, (signal) =>
    readRuns({ dataset_id: id, limit, offset }, can(me, 'full_journal'), signal),
  );
  if (result.error) return <Failure error={result.error} retry={() => result.refetch()} />;
  if (!result.data || result.isFetching) return <p role="status">Загружаем запуски…</p>;
  const { items, total } = result.data;
  const last = pageParams({ offset }, total).offset;
  if (last !== offset) setPage(last / limit + 1);
  return (
    <>
      {can(me, 'read_delivery') && <Link to="/alert-rules">Правила оповещений</Link>}
      {!total ? (
        <p role="status">Запусков пока нет.</p>
      ) : (
        <>
          <Paging page={page} total={total} setPage={setPage} />
          <table className={styles.list} aria-label="Запуски набора">
            <thead>
              <tr>
                <th>Создан</th>
                <th>Версия</th>
                <th>Состояние</th>
              </tr>
            </thead>
            <tbody>
              {items.map((run) => (
                <tr key={run.id}>
                  <td>
                    <Link to={linkTo('/runs/:id', { id: run.id })}>
                      <time dateTime={run.created_at}>{runContext(run).created}</time>
                    </Link>
                  </td>
                  <td>{run.dataset_version ?? '—'}</td>
                  <td>
                    <RunStatus state={run.state} />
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
