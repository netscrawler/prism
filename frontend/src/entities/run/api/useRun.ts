import { useQuery, useQueryClient } from '@tanstack/react-query';
import { isTemporaryReadError, type RunState } from '../../../shared/api';
import { wait } from '../../../shared/wait';
import { readRun, retryAfterMs } from './run';

export function runInterval(
  state: RunState | undefined,
  reads: number,
  pause: number,
  error: Error | null,
) {
  if (state !== 'queued' && state !== 'running') return false;
  if (error && !isTemporaryReadError(error)) return false;
  const delay = error && 'retryAfter' in error ? retryAfterMs(error.retryAfter) : pause;
  // При переполнении браузерный таймер сработает почти сразу.
  if (delay > 2_147_483_647) return false;
  return Math.max(delay, Math.min(30000, 1000 * 2 ** reads));
}

export function useRun(id: string, full: boolean, version: number, key: string, enabled = true) {
  const client = useQueryClient();
  const pauseKey = ['run-pause', version, id.toLowerCase()];
  const query = useQuery({
    queryKey: ['run', version, id, key],
    networkMode: 'always',
    queryFn: async ({ signal }) => {
      // Перепроверка сеанса при фокусе размонтирует карточку. Сохраняем только срок.
      const until = client.getQueryData<number>(pauseKey);
      if (until) {
        const remaining = until - Date.now();
        if (remaining > 0) await wait(remaining, signal);
        client.removeQueries({ queryKey: pauseKey, exact: true });
      }
      return readRun(id, full, signal, (ms) => client.setQueryData(pauseKey, Date.now() + ms));
    },
    enabled,
    retry: false,
    gcTime: 0,
    refetchInterval: ({ state }) =>
      runInterval(
        state.data?.run?.state,
        state.dataUpdateCount + state.errorUpdateCount,
        state.data?.retryAfterMs ?? 0,
        state.error,
      ),
  });
  return { ...query, retryAt: client.getQueryData<number>(pauseKey) ?? 0 };
}
