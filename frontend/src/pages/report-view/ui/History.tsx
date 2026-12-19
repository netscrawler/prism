import { useQuery } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useLayoutEffect } from 'react';
import { Link, useLocation } from 'react-router';
import { readPrecise, readReport } from '../../../entities/report';
import { runDate } from '../../../entities/run';
import { can, useSession, useSessionState } from '../../../entities/session';
import {
  getDashboardVersion,
  listDashboardVersions,
  readError,
  type DashboardVersionMetadata,
} from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import { Frame, versionPath } from './Frame';
import styles from './Report.module.css';

type Props = {
  id: string;
  node: string;
  title: string;
  runId?: string;
  onUnavailable: (error: Error) => void;
};

function Caption({ item }: { item: DashboardVersionMetadata }) {
  const { created_at, period, params } = item;
  return (
    <>
      <time dateTime={created_at}>{runDate(created_at)}</time>
      <span>{period ? `[${period.from}, ${period.to}) · ${period.timezone}` : 'Без периода'}</span>
      {Object.entries(params).map(([name, value]) => (
        <span key={name}>
          {name} = {String(value)}
        </span>
      ))}
    </>
  );
}

export function History({ id, node, title, runId, onUnavailable }: Props) {
  const { key } = useLocation();
  const { version } = useSessionState();
  const full = can(useSession(), 'edit_reports');
  const listQuery = useQuery({
    queryKey: ['dashboard-history', version, id, node, runId, key],
    gcTime: 0,
    retry: false,
    queryFn: async ({ signal }) => {
      const path = { id, node_id: node };
      const list = await listDashboardVersions({ path, signal, parseAs: 'stream' });
      if (!list.response?.ok) throw readError(list);
      const items = await readPrecise(list.response).catch(() => null);
      if (!Array.isArray(items)) throw new Error('Не удалось прочитать историю.');
      return items.map((item: DashboardVersionMetadata) => {
        if (
          typeof item?.run_id !== 'string' ||
          !item.params ||
          typeof item.params !== 'object' ||
          typeof item.created_at !== 'string'
        )
          throw new Error('Не удалось прочитать историю.');
        return {
          item,
          href: linkTo('/reports/:id/dashboards/:node/versions/:runId', {
            id,
            node,
            runId: item.run_id,
          }),
        };
      });
    },
  });
  const rows =
    listQuery.isFetchedAfterMount && !listQuery.isFetching && !listQuery.error
      ? listQuery.data
      : undefined;
  const selected = runId
    ? rows?.find(({ item }) => item.run_id.toLowerCase() === runId.toLowerCase())
    : rows?.[0];
  const run_id = selected?.item.run_id;
  // У sandbox нет доступа к статусу документа. Подтверждаем доступ после его загрузки.
  const check = useQuery({
    queryKey: ['dashboard-version', version, id, node, run_id, key, listQuery.dataUpdatedAt],
    gcTime: 0,
    retry: false,
    enabled: false,
    queryFn: async ({ signal }) => {
      if (!run_id) return false;
      const result = await getDashboardVersion({
        path: { id, node_id: node, run_id },
        signal,
        parseAs: 'stream',
      });
      const { response } = result;
      if (response?.status === 404) {
        await readReport(id, full, signal);
        return false;
      }
      if (!response?.ok) throw readError(result);
      await response.body?.cancel();
      if (response.headers.get('Content-Type')?.split(';')[0] !== 'text/html')
        throw new Error('Не удалось открыть HTML версии.');
      versionPath(response.url, location.origin, id, node, run_id);
      return true;
    },
  });
  const error = listQuery.isFetching ? null : (listQuery.error ?? check.error);
  useLayoutEffect(() => {
    if (error && 'status' in error && (error.status === 404 || error.status === 403))
      onUnavailable(error);
  }, [error, onUnavailable]);
  const pending = !rows || (selected && (check.isFetching || !check.isFetchedAfterMount));
  const missing = rows && (!selected || check.data === false) && (runId || rows.length > 0);
  return (
    <section className={styles.history} aria-label="Версии отчёта">
      <button
        type="button"
        disabled={listQuery.isFetching}
        onClick={() => void listQuery.refetch()}
      >
        <RefreshCw size={15} aria-hidden />
        Обновить
      </button>
      {error && (
        <p role="alert">
          <CircleAlert size={15} aria-hidden /> {error.message}
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
        </p>
      )}
      {!error && pending && (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Загружаем версии…
        </p>
      )}
      {!error && !pending && rows && (
        <>
          {rows.length > 0 && (
            <details>
              <summary>История</summary>
              {rows.map(({ item, href }) => (
                <Link
                  className={styles.caption}
                  key={href}
                  to={href}
                  aria-current={selected?.href === href && !missing ? 'true' : undefined}
                >
                  <Caption item={item} />
                </Link>
              ))}
            </details>
          )}
          {missing ? (
            <p role="alert">
              Версия недоступна.{' '}
              <Link to={linkTo('/reports/:id/dashboards/:node', { id, node })}>
                Открыть текущий результат
              </Link>
            </p>
          ) : selected ? (
            <div className={styles.caption}>
              <strong>{runId ? 'Сохранённая версия' : 'Последняя версия'}</strong>
              <Caption item={selected.item} />
            </div>
          ) : (
            <p role="status">
              Нет сохранённых версий. Они появятся после успешного создания HTML вручную или по
              расписанию.
            </p>
          )}
        </>
      )}
      {!error && selected && !missing && (
        <Frame
          key={selected.href + ':' + listQuery.dataUpdatedAt}
          src={'/api/v1' + selected.href}
          title={title + ' · ' + runDate(selected.item.created_at)}
          visible={!pending}
          onLoad={() => void check.refetch()}
        />
      )}
    </section>
  );
}
