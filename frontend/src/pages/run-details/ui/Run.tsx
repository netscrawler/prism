import { useForceUpdate } from '@mantine/hooks';
import { ArrowLeft, CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useEffect, useState, type ReactNode } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import {
  runDuration,
  runInstant,
  runReason,
  runContext,
  useRun,
  Artifacts,
  runDate,
  RunStatus,
} from '../../../entities/run';
import { can, useSession, useSessionState } from '../../../entities/session';
import { isTemporaryReadError } from '../../../shared/api';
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
    dataUpdatedAt,
    retryAt,
    error: queryError,
    refetch,
    isFetchedAfterMount,
    isFetching,
  } = useRun(id, full, version, key, !denied);
  const run = data?.run;
  const active = run?.state === 'queued' || run?.state === 'running';
  const stale = run && queryError && isTemporaryReadError(queryError);
  const error = data?.unavailable ?? (stale ? null : queryError);
  const wake = useForceUpdate();
  useEffect(() => {
    const delay = retryAt - Date.now();
    if (delay <= 0 || delay > 2_147_483_647) return;
    const timer = setTimeout(wake, delay);
    return () => clearTimeout(timer);
  }, [retryAt, wake]);
  const paused = Date.now() < retryAt;
  const waiting = isFetching || paused;
  const received = new Date(dataUpdatedAt).toISOString();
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
  const showFiles =
    details &&
    (details.mode === 'file' || details.mode === 'test') &&
    !['queued', 'running'].includes(details.state);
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
          <button type="button" disabled={waiting} onClick={refresh}>
            <RefreshCw aria-hidden size={15} />
            {stale ? 'Проверить статус' : 'Обновить'}
          </button>
        )}
      </ActionBar>
      {denied && failure ? (
        state.failure?.code === 'csrf_failed' && (
          <button type="button" onClick={() => clearFailure(failure)}>
            Повторить
          </button>
        )
      ) : error ? (
        <>
          <p role="alert">
            <CircleAlert aria-hidden size={15} /> {error.message}
          </p>
          {!data?.unavailable && (
            <button type="button" disabled={waiting} onClick={refresh}>
              Повторить
            </button>
          )}
        </>
      ) : !run || !isFetchedAfterMount ? (
        <p role="status">
          <LoaderCircle aria-hidden size={15} />{' '}
          {paused ? 'Проверим статус после паузы сервера.' : 'Загружаем запуск…'}
        </p>
      ) : (
        <>
          <header>
            <h2>{context?.title || 'Запуск'}</h2>
            <span role="status">
              <RunStatus state={run.state} />
            </span>
          </header>
          {stale && (
            <p role="alert">
              <CircleAlert aria-hidden size={15} />{' '}
              {'status' in queryError && queryError.status === 429
                ? queryError.message
                : 'Связь потеряна.'}{' '}
              Последние данные получены <time dateTime={received}>{runInstant(received)}</time>.
            </p>
          )}
          {active && (
            <p>
              Статус обновляется автоматически. Уход со страницы не отменяет запуск. Вернуться можно
              через журнал.
            </p>
          )}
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
            {field('Версия набора', run.dataset_version)}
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
            {field('Создан', runInstant(run.created_at))}
            {field('По расписанию', details?.scheduled_at && runDate(details.scheduled_at))}
            {field('Начат', run.started_at && runInstant(run.started_at))}
            {field('Завершён', run.finished_at && runInstant(run.finished_at))}
            {field('Ожидание в очереди', runDuration(run.created_at, run.started_at))}
            {field('Выполнение', runDuration(run.started_at, run.finished_at))}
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
          {missing && <p role="alert">{missing.message}</p>}
          {own && (run.artifacts.length > 0 || showFiles) && (
            <Artifacts
              run={run}
              refresh={(issue) => {
                if (issue.status === 410) return;
                setMissing(issue.status === 404 ? issue : undefined);
                if (!waiting) void refetch();
              }}
            />
          )}
        </>
      )}
    </section>
  );
}
