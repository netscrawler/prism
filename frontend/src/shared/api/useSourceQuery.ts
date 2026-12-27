import { useQuery } from '@tanstack/react-query';
import { isTemporaryReadError } from './errors';

export function useSourceQuery<T>(
  queryKey: readonly unknown[],
  enabled: boolean,
  load: (signal: AbortSignal) => Promise<T>,
  refetchOnWindowFocus = false,
) {
  const result = useQuery({
    queryKey,
    queryFn: async ({ signal }) => {
      try {
        return await load(signal);
      } catch (error) {
        // Отказ должен заменить кеш. Иначе 503 при ручном повторе вернёт закрытую карточку.
        if (error instanceof Error && !isTemporaryReadError(error)) return error;
        throw error;
      }
    },
    enabled: (query) => enabled && !query.state.error && !(query.state.data instanceof Error),
    retry: false,
    refetchOnWindowFocus,
    gcTime: 0,
  });
  const { data, error, refetch, isFetching } = result;
  return {
    data: data instanceof Error ? undefined : data,
    error: error ?? (data instanceof Error ? data : null),
    refetch,
    isFetching,
  };
}
