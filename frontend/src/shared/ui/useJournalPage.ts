import { hashKey, useQuery } from '@tanstack/react-query';
import { useLayoutEffect, useState } from 'react';

type Request<F> = { filters: F; page: number };

export function useJournalPage<F, T>({
  key,
  version,
  denied,
  initial,
  read,
}: {
  key: 'runs' | 'audit';
  version: number;
  denied: boolean;
  initial: Request<F>;
  read: (filters: F, page: number, signal: AbortSignal) => Promise<T>;
}) {
  const [request, setRequest] = useState(initial);
  const [accepted, setAccepted] = useState<Request<F> & { data: T; startedAt: number }>();
  const result = useQuery({
    queryKey: [key, version, request],
    queryFn: async ({ signal }) => ({
      ...request,
      startedAt: Date.now(),
      data: await read(request.filters, request.page, signal),
    }),
    enabled: !denied,
    networkMode: 'always',
    retry: false,
    gcTime: 0,
  });

  // При смене ключа сохраняем строки вместе с условиями, по которым их получили.
  const current = result.isFetchedAfterMount ? result.data : undefined;
  useLayoutEffect(() => {
    if (denied) setAccepted(undefined);
    else if (current) setAccepted(current);
  }, [current, denied]);
  const shown = denied ? undefined : (current ?? accepted);
  const { filters, page } = shown ?? request;

  function retry() {
    void result.refetch();
  }
  function load(filters: F, page: number) {
    const next = { filters, page };
    if (hashKey([request]) === hashKey([next])) retry();
    else setRequest(next);
  }
  return {
    filters,
    page,
    data: shown?.data,
    startedAt: shown?.startedAt ?? 0,
    error: result.error,
    isFetching: result.isFetching,
    load,
    retry,
    refresh: () => load(filters, page),
  };
}
