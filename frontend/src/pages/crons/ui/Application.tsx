import { useQuery } from '@tanstack/react-query';
import { CircleAlert, CircleCheck, Clock } from 'lucide-react';
import { useEffect, useState } from 'react';
import { Link } from 'react-router';
import { useSessionState } from '../../../entities/session';
import type { SchedulerStatus } from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import { readCron, readCrons } from '../api/crons';

type Props = { initial: SchedulerStatus | null; id?: string; reading?: boolean; target?: number };

export function Application({ initial, id, target, reading }: Props) {
  const { state, version, clearFailure } = useSessionState();
  const [delayed, setDelayed] = useState(false);
  const path = '/api/v1/crons' + (id ? '/' + id : '');
  const desired = Math.max(target ?? 0, initial?.desired_revision ?? 0);
  function pending(status: SchedulerStatus | null) {
    return (
      !status ||
      status.state === 'pending' ||
      (status.state === 'applied' &&
        status.applied_revision < Math.max(desired, status.desired_revision))
    );
  }
  const result = useQuery({
    queryKey: ['cron-application', version, id, desired],
    queryFn: async ({ signal }) =>
      id
        ? (await readCron(id, signal)).cron.scheduler
        : ((await readCrons({ limit: 1 }, signal)).items[0]?.scheduler ?? null),
    enabled:
      !reading &&
      state.status === 'authenticated' &&
      state.failure?.path !== path &&
      pending(initial),
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    refetchInterval: (query) =>
      !delayed && !query.state.error && pending(query.state.data ?? initial) ? 1000 : false,
  });
  const status =
    pending(initial) || initial?.state === 'error' ? (result.data ?? initial) : initial;
  const waiting = pending(status);
  useEffect(() => {
    if (!waiting) return;
    const timer = setTimeout(() => setDelayed(true), 5000);
    return () => clearTimeout(timer);
  }, [waiting]);
  const failed = status?.state === 'error';
  const warning = failed || (waiting && delayed);
  const Icon = warning ? CircleAlert : waiting ? Clock : CircleCheck;
  let label = 'Применено';
  if (failed) label = 'Ошибка применения';
  else if (waiting) label = delayed ? 'Применение задерживается' : 'Ожидаем применения';
  return (
    <>
      <h3>Планировщик</h3>
      <p role="status">
        <Icon size={15} aria-hidden /> {label}
      </p>
      {status ? (
        <p>
          Требуемая ревизия {Math.max(desired, status.desired_revision)} · Применена{' '}
          {status.applied_revision}
        </p>
      ) : (
        <p>Применение не подтверждено.</p>
      )}
      {result.error && (
        <p role="alert">
          {result.error.message}{' '}
          {'requestId' in result.error && typeof result.error.requestId === 'string' && (
            <RequestId requestId={result.error.requestId} />
          )}
        </p>
      )}
      {(warning || result.error) && (
        <>
          <p>
            {state.status === 'authenticated' && state.me.role === 'admin' ? (
              <Link to="/system">Диагностика планировщика</Link>
            ) : (
              'Передайте администратору ревизии планировщика.'
            )}
          </p>
          <button
            disabled={result.isFetching}
            onClick={() => {
              clearFailure(path);
              void result.refetch();
            }}
          >
            Проверить применение
          </button>
        </>
      )}
    </>
  );
}
