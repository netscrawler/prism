import { useQuery } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useLayoutEffect, type ComponentProps } from 'react';
import { Link, useLocation } from 'react-router';
import { runDate } from '../../../entities/run';
import { can, useSession, useSessionState } from '../../../entities/session';
import type { DashboardVersionMetadata } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { readVersions, type ShowAction } from '../model/filters';
import { historyPeriod } from '../model/period';
import { Frame, checkFrame } from './Frame';
import { Receive } from './Receive';
import { useVersionFile } from './useVersionFile';
import styles from './Report.module.css';

type Props = {
  id: string;
  node: string;
  title: string;
  runId?: string;
  receive?: ComponentProps<typeof Receive>;
  onSelectRun: (id?: string) => void;
  showAction: ShowAction;
  onUnavailable: (error: Error) => void;
};

function Caption({ item }: { item: DashboardVersionMetadata }) {
  const { created_at, period, params } = item;
  return (
    <>
      <time dateTime={created_at}>{runDate(created_at, period?.timezone)}</time>
      <span>{historyPeriod(period)}</span>
      {Object.entries(params).map(([name, value]) => (
        <span key={name}>
          {name} = {String(value)}
        </span>
      ))}
    </>
  );
}

export function History({
  id,
  node,
  title,
  runId,
  receive,
  onSelectRun,
  onUnavailable,
  showAction,
}: Props) {
  const { key, state } = useLocation();
  const { version } = useSessionState();
  const full = can(useSession(), 'edit_reports');
  const listQuery = useQuery({
    queryKey: ['dashboard-history', version, id, node, runId, key],
    gcTime: 0,
    retry: false,
    queryFn: async ({ signal }) => {
      const items = await readVersions(id, node, signal);
      return items.map((item) => ({
        item,
        href: linkTo('/reports/:id/dashboards/:node/versions/:runId', {
          id,
          node,
          runId: item.run_id,
        }),
      }));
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
  const latestRun = listQuery.data?.[0]?.item.run_id;
  useLayoutEffect(() => {
    onSelectRun(latestRun);
    return () => onSelectRun(undefined);
  }, [latestRun, onSelectRun]);
  const check = useQuery({
    queryKey: ['dashboard-version', version, id, node, run_id, key, listQuery.dataUpdatedAt],
    gcTime: 0,
    retry: false,
    enabled: false,
    queryFn: async ({ signal }) => {
      if (!run_id || !selected) return false;
      return checkFrame(
        id,
        node,
        { kind: 'versions', resultId: run_id, src: '/api/v1' + selected.href },
        full,
        signal,
      );
    },
  });
  const error = listQuery.isFetching ? null : (listQuery.error ?? check.error);
  useLayoutEffect(() => {
    if (error && 'status' in error && (error.status === 404 || error.status === 403))
      onUnavailable(error);
  }, [error, onUnavailable]);
  const pending = !rows || (selected && (check.isFetching || !check.isFetchedAfterMount));
  const missing = rows && (!selected || check.data === false) && (runId || rows.length > 0);
  const readyFile = useVersionFile({
    id,
    node,
    run: !error && !missing && !pending ? run_id : undefined,
    onUnavailable,
    standalone: !receive,
  });
  return (
    <section className={styles.history} aria-label="Готовые отчёты">
      {receive ? (
        <Receive key={key} {...receive} readyFile={readyFile} />
      ) : (
        <>
          {readyFile?.button}
          {readyFile?.error}
        </>
      )}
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
              <summary>Выбрать дату</summary>
              {rows.map(({ item, href }) => (
                <Link
                  className={styles.caption}
                  key={href}
                  to={href}
                  state={{ fromCatalog: state?.fromCatalog }}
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
              <Link
                state={{ fromCatalog: state?.fromCatalog }}
                to={linkTo('/reports/:id/dashboards/:node', { id, node })}
              >
                Открыть текущий результат
              </Link>
            </p>
          ) : selected ? (
            <div className={styles.caption}>
              <strong>{runId ? 'Сохранённая версия' : 'Последняя версия'}</strong>
              <Caption item={selected.item} />
              {selected.item.period && (
                <details>
                  <summary>Границы периода</summary>
                  <span>
                    [{selected.item.period.from}, {selected.item.period.to})
                  </span>
                </details>
              )}
            </div>
          ) : (
            <p role="status">
              Нет сохранённых версий. Здесь сохраняется каждый успешно созданный HTML боевого
              запуска вручную («Действия → Запустить с рассылкой») или по расписанию, в том числе
              при частичном успехе и без получателей. Личное получение, тест, просмотр и проба не
              добавляют версий.
            </p>
          )}
        </>
      )}
      {!error && selected && !missing && (
        <Frame
          key={selected.href + ':' + listQuery.dataUpdatedAt}
          src={'/api/v1' + selected.href}
          title={title + ' · ' + runDate(selected.item.created_at, selected.item.period?.timezone)}
          id={id}
          node={node}
          onUnavailable={onUnavailable}
          onAction={async (action) => showAction(action, selected.item)}
          visible={!pending}
          onLoad={() => void check.refetch()}
        />
      )}
    </section>
  );
}
