import { useQuery } from '@tanstack/react-query';
import { ArrowLeft, CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import { runReason, kinds, modes, readRun, runDate, RunStatus } from '../../../entities/run';
import { can, useSession, useSessionState } from '../../../entities/session';
import { RequestId } from '../../../shared/ui/RequestId';
import { Artifacts } from './Artifacts';
import { Deliveries } from './Deliveries';
import { Timeline } from './Timeline';
import styles from './Run.module.css';

function field(label: string, value: ReactNode) {
  return value == null ? null : (
    <>
      <dt>{label}</dt>
      <dd>{value}</dd>
    </>
  );
}

export function Run({ id }: { id: string }) {
  const me = useSession();
  const full = can(me, 'full_journal');
  const { version, state, clearFailure } = useSessionState();
  const { state: location, key } = useLocation();
  const navigate = useNavigate();
  const path = '/api/v1/runs/' + id;
  const failure = state.failure?.path;
  const denied = failure === path || failure?.startsWith(path + '/artifacts/');
  const {
    data,
    error: queryError,
    refetch,
    isFetchedAfterMount,
    isFetching,
  } = useQuery({
    queryKey: ['run', version, id, key],
    queryFn: ({ signal }) => readRun(id, full, signal),
    enabled: !denied,
    retry: false,
    gcTime: 0,
    refetchInterval: ({ state }) => {
      const { data } = state;
      if (state.error || !data?.run) return false;
      if (data.run.state !== 'queued' && data.run.state !== 'running') return false;
      // При переполнении браузерный таймер сработает почти сразу.
      if (data.retryAfterMs > 2_147_483_647) return false;
      return Math.max(data.retryAfterMs, Math.min(30000, 1000 * 2 ** state.dataUpdateCount));
    },
  });
  const run = data?.run;
  const error = data?.unavailable ?? queryError;
  const back = (
    <>
      <ArrowLeft size={15} aria-hidden />К журналу
    </>
  );
  const details = full && run && 'type' in run ? run : undefined;
  const [missing, setMissing] = useState<{ message: string; requestId?: string | null }>();
  const refresh = () => {
    setMissing(undefined);
    void refetch();
  };
  return (
    <section className={styles.run}>
      {location?.fromJournal ? (
        <button type="button" onClick={() => void navigate(-1)}>
          {back}
        </button>
      ) : (
        <Link to="/runs">{back}</Link>
      )}
      {denied && failure ? (
        <button type="button" onClick={() => clearFailure(failure)}>
          Повторить
        </button>
      ) : error ? (
        <>
          <p role="alert">
            <CircleAlert aria-hidden size={15} /> {error.message}
          </p>
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
          <button type="button" onClick={refresh}>
            Повторить
          </button>
        </>
      ) : !run || !isFetchedAfterMount ? (
        <p role="status">
          <LoaderCircle aria-hidden size={15} /> Загружаем запуск…
        </p>
      ) : (
        <>
          <header>
            <h2>{run.report_title || 'Запуск'}</h2>
            <span role="status">
              <RunStatus state={run.state} />
            </span>
            <button type="button" disabled={isFetching} onClick={refresh}>
              <RefreshCw aria-hidden size={15} />
              Обновить
            </button>
          </header>
          {details && details.nodes.length > 0 && <Timeline key={version} run={details} />}
          <dl>
            {field('ID запуска', <code>{run.id}</code>)}
            {field('Тип', details && kinds[details.type])}
            {field('ID автора', details?.actor_id && <code>{details.actor_id}</code>)}
            {field('Версия', details?.report_version)}
            {field('Ревизия', details?.report_revision)}
            {field(
              'Обязательство очистки',
              details?.cleanup_obligation_id && <code>{details.cleanup_obligation_id}</code>,
            )}
            {field('Режим', modes[run.mode])}
            {field(
              'Период',
              run.period && (
                <>
                  С {runDate(run.period.from, run.period.timezone)} до{' '}
                  {runDate(run.period.to, run.period.timezone)} · {run.period.timezone}
                </>
              ),
            )}
            {field('Создан', runDate(run.created_at))}
            {field('По расписанию', details?.scheduled_at && runDate(details.scheduled_at))}
            {field('Начат', run.started_at && runDate(run.started_at))}
            {field('Завершён', run.finished_at && runDate(run.finished_at))}
            {field('Крайний срок', details?.deadline_at && runDate(details.deadline_at))}
          </dl>
          {run.skip_reason && <p>Причина пропуска — {runReason(run.skip_reason)}</p>}
          {run.error && (
            <>
              <p role="alert">
                <CircleAlert size={15} aria-hidden /> {runReason(run.error.code)}{' '}
                <code>{run.error.code}</code>
              </p>
              {run.error.request_id && <RequestId requestId={run.error.request_id} />}
            </>
          )}
          {details && details.deliveries.length > 0 && (
            <Deliveries deliveries={details.deliveries} />
          )}
          {missing && <p role="alert">{missing.message}</p>}
          {missing?.requestId && <RequestId requestId={missing.requestId} />}
          {(!full || details?.actor_id === me.id) && run.artifacts.length > 0 && (
            <Artifacts
              run={run}
              refresh={(issue) => {
                setMissing(issue.status === 404 ? issue : undefined);
                void refetch();
              }}
            />
          )}
        </>
      )}
    </section>
  );
}
