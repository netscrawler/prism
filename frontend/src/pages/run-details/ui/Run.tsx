import { ArrowLeft, CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import {
  runReason,
  runContext,
  useRun,
  Artifacts,
  runDate,
  RunStatus,
} from '../../../entities/run';
import { can, useSession, useSessionState } from '../../../entities/session';
import { usePageError } from '../../../shared/routes';
import { ActionBar } from '../../../shared/ui/ActionBar';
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
  } = useRun(id, full, version, key, !denied);
  const run = data?.run;
  const error = data?.unavailable ?? queryError;
  usePageError(error, denied);
  const back = (
    <>
      <ArrowLeft size={15} aria-hidden />К журналу
    </>
  );
  const details = full && run && 'type' in run ? run : undefined;
  const context = run && runContext(run);
  const draft = details?.document_source === 'draft';
  const own = !full || details?.actor_id === me.id;
  const [missing, setMissing] = useState<{ message: string; requestId?: string | null }>();
  const refresh = () => {
    setMissing(undefined);
    void refetch();
  };
  return (
    <section className={styles.run}>
      <ActionBar>
        {location?.fromJournal ? (
          <button type="button" onClick={() => void navigate(-1)}>
            {back}
          </button>
        ) : (
          <Link to="/runs">{back}</Link>
        )}
        {run && isFetchedAfterMount && !denied && !error && (
          <button type="button" disabled={isFetching} onClick={refresh}>
            <RefreshCw aria-hidden size={15} />
            Обновить
          </button>
        )}
      </ActionBar>
      {denied && failure ? (
        <button type="button" onClick={() => clearFailure(failure)}>
          Повторить
        </button>
      ) : error ? (
        <>
          <p role="alert">
            <CircleAlert aria-hidden size={15} /> {error.message}
          </p>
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
          </header>
          {details && details.nodes.length > 0 && (
            <Timeline key={version + '/' + id} run={details} />
          )}
          {details?.type === 'test' &&
            !details.nodes.length &&
            !details.draft_dsl &&
            details.document_source !== 'version' &&
            !['queued', 'running'].includes(details.state) && (
              <p>Схема запуска недоступна. Снимок не сохранился или нет доступа.</p>
            )}
          <dl>
            {field('ID запуска', <code>{run.id}</code>)}
            {field(full ? 'Тип и режим' : 'Режим', context?.description)}
            {field('Автор', context?.author)}
            {field('ID автора', details?.actor_id && <code>{details.actor_id}</code>)}
            {field(draft ? 'Базовая версия' : 'Версия отчёта', details?.report_version)}
            {field(draft ? 'Базовая ревизия' : 'Ревизия отчёта', details?.report_revision)}
            {field(
              'Обязательство очистки',
              details?.cleanup_obligation_id && <code>{details.cleanup_obligation_id}</code>,
            )}
            {field(
              'Период',
              run.period && (
                <>
                  С {runDate(run.period.from, run.period.timezone)} до{' '}
                  {runDate(run.period.to, run.period.timezone)} · {run.period.timezone}
                </>
              ),
            )}
            {field('Создан', context?.created)}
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
            </>
          )}
          {details && details.deliveries.length > 0 && (
            <Deliveries deliveries={details.deliveries} />
          )}
          {details?.mode === 'file' && !own && <p>Файлы доступны только автору запуска.</p>}
          {details?.mode === 'file' &&
            own &&
            !details.artifacts.length &&
            !['queued', 'running'].includes(details.state) && (
              <p>
                {details.artifacts_expired
                  ? 'Срок хранения файлов истёк.'
                  : 'Нет доступных файлов.'}
              </p>
            )}
          {missing && <p role="alert">{missing.message}</p>}
          {own && run.artifacts.length > 0 && (
            <Artifacts
              run={run}
              refresh={(issue) => {
                if (issue.status === 410) return;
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
