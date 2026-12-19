import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowLeft,
  ChevronRight,
  CircleAlert,
  FileDown,
  LoaderCircle,
  PauseCircle,
} from 'lucide-react';
import { useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Link, useLocation, useNavigate } from 'react-router';
import { readReport, selectOutput } from '../../../entities/report';
import { JournalLink } from '../../../entities/run';
import { Parameters, type ParameterDraft } from '../../../features/report-parameters';
import { can, useSession, useSessionState } from '../../../entities/session';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import { History } from './History';
import styles from './Report.module.css';

export function Report({
  id,
  node,
  runId,
  trail,
}: {
  id: string;
  node?: string;
  runId?: string;
  trail: HTMLSpanElement | null;
}) {
  const { state: location, key } = useLocation();
  const navigate = useNavigate();
  const { state, version, clearFailure } = useSessionState();
  const me = useSession();
  const full = can(me, 'edit_reports');
  const path = '/api/v1/reports/' + id;
  const failure = state.failure?.path;
  const denied = failure === path || failure?.startsWith(path + '/dashboards/');
  const queries = useQueryClient();
  const [unavailable, setUnavailable] = useState<Error & { requestId?: string }>();
  const { data, error, refetch, isFetchedAfterMount } = useQuery({
    queryKey: ['report', version, id, key],
    queryFn: ({ signal }) => readReport(id, full, signal),
    retry: false,
    enabled: !denied && !unavailable,
    gcTime: 0,
  });
  const entry = ['report-parameters', version, id, key, data?.revision];
  useLayoutEffect(() => {
    if (error && 'status' in error && (error.status === 404 || error.status === 403))
      setUnavailable(error);
  }, [error]);
  useLayoutEffect(() => {
    if (!unavailable && !denied) return;
    queries.removeQueries({ queryKey: ['report-parameters', version, id] });
    queries.removeQueries({ queryKey: ['report', version, id] });
    queries.removeQueries({ queryKey: ['dashboard-history', version, id] });
    queries.removeQueries({ queryKey: ['dashboard-version', version, id] });
  }, [unavailable, denied, queries, version, id]);
  const selected = data && selectOutput(data.outputs, node, location?.file);
  const selectedLink = useRef<HTMLAnchorElement>(null);
  const missing = useRef<HTMLParagraphElement>(null);
  useLayoutEffect(() => {
    if (location?.focusOutput && isFetchedAfterMount)
      (selectedLink.current ?? missing.current)?.focus();
  }, [location, isFetchedAfterMount]);
  const parameters =
    selected && data?.active && !data.archived && (data.presets || data.parameters.length > 0) ? (
      <Parameters
        key={JSON.stringify([version, id, data.revision])}
        initial={queries.getQueryData<ParameterDraft>(entry)}
        remember={(input) => queries.setQueryData(entry, input)}
        onUnavailable={setUnavailable}
        reportId={id}
        zone={me.report_timezone}
        fields={data.parameters}
        presets={data.presets}
        defaultPeriod={data.defaultPeriod}
      />
    ) : null;
  const back = (
    <>
      <ArrowLeft size={15} aria-hidden />К каталогу
    </>
  );
  return (
    <div className={styles.report}>
      {location?.fromCatalog ? (
        <button type="button" onClick={() => void navigate(-1)}>
          {back}
        </button>
      ) : (
        <Link className={styles.back} to="/reports">
          {back}
        </Link>
      )}
      {unavailable ? (
        <>
          <p role="alert">{unavailable.message}</p>
          {unavailable.requestId && <RequestId requestId={unavailable.requestId} />}
          <button type="button" onClick={() => setUnavailable(undefined)}>
            Обновить отчёт
          </button>
        </>
      ) : denied ? (
        <button type="button" onClick={() => clearFailure(failure ?? path)}>
          Повторить
        </button>
      ) : error ? (
        <>
          <p role="alert">
            <CircleAlert size={15} aria-hidden /> {error.message}
          </p>
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
          <button type="button" onClick={() => void refetch()}>
            Повторить
          </button>
        </>
      ) : !data || !isFetchedAfterMount ? (
        <p role="status">
          <LoaderCircle size={15} aria-hidden /> Загружаем отчёт…
        </p>
      ) : (
        <>
          {trail &&
            createPortal(
              <>
                <span className={styles.parent}>
                  Отчёты <ChevronRight size={13} aria-hidden />
                </span>{' '}
                {data.title}
              </>,
              trail,
            )}
          <header>
            <h2>{data.title}</h2>
            <code>{data.name}</code>
            <JournalLink className={styles.back} reportId={id} />
          </header>
          {(data.archived || !data.active) && (
            <p role="status">
              <PauseCircle size={15} aria-hidden />{' '}
              {data.archived ? 'Отчёт в архиве.' : 'Отчёт выключен.'} Запуск недоступен.
            </p>
          )}
          <nav className={styles.outputs} aria-label="Выходы отчёта">
            {data.outputs.map((output) => (
              <Link
                key={output.node_id}
                ref={output === selected ? selectedLink : undefined}
                replace
                to={
                  output.dashboard
                    ? linkTo('/reports/:id/dashboards/:node', { id, node: output.node_id })
                    : linkTo('/reports/:id', { id })
                }
                state={{
                  focusOutput: true,
                  fromCatalog: location?.fromCatalog,
                  file: output.dashboard ? undefined : output.node_id,
                }}
                aria-current={output === selected ? 'page' : undefined}
              >
                <span>
                  {output.title} <code>{output.node_id}</code>
                </span>
                <small>{output.formats.join(', ').toUpperCase()}</small>
              </Link>
            ))}
          </nav>
          {selected?.dashboard && parameters ? (
            <details className={styles.receipt}>
              <summary>Параметры нового получения</summary>
              {parameters}
            </details>
          ) : (
            parameters
          )}
          {!selected ? (
            <p role="alert" ref={missing} tabIndex={-1}>
              <CircleAlert size={15} aria-hidden /> Выбранный выход недоступен.
            </p>
          ) : selected.dashboard ? (
            <History
              id={id}
              node={selected.node_id}
              title={selected.title}
              runId={runId}
              onUnavailable={setUnavailable}
            />
          ) : (
            data.active &&
            !data.archived && (
              <p role="status">
                <FileDown size={15} aria-hidden /> Получение · {selected.title} ·{' '}
                {selected.formats.join(', ').toUpperCase()}
              </p>
            )
          )}
        </>
      )}
    </div>
  );
}
