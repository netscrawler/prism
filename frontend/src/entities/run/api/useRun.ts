import { useQuery } from '@tanstack/react-query';
import { readRun } from './run';

export function useRun(id: string, full: boolean, version: number, key: string, enabled = true) {
  return useQuery({
    queryKey: ['run', version, id, key],
    queryFn: ({ signal }) => readRun(id, full, signal),
    enabled,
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
}
