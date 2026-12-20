import { useQuery } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useLayoutEffect, useState, type ReactNode } from 'react';
import { useListReturn, useSessionState } from '../../../entities/session';
import { pageParams, readError } from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';

type ListProps<T> = {
  resource: 'ldap-mappings' | 'ldap-tombstones';
  load: (options: {
    query: ReturnType<typeof pageParams>;
    signal: AbortSignal;
  }) => Promise<{ data?: { items: T[]; total: number }; response?: Response; error?: unknown }>;
  empty: string;
  busy?: boolean;
  action?: (remember: (id: string) => void) => ReactNode;
  onRefresh?: () => void;
  children: (rows: T[], remember: (id: string) => void) => ReactNode;
};

export function DirectoryList<T>({
  resource,
  load,
  empty,
  busy,
  action,
  onRefresh,
  children,
}: ListProps<T>) {
  const { version, state, clearFailure } = useSessionState();
  const path = '/api/v1/' + resource;
  const denied = state.failure?.path === path;
  const { saved, remember, restore } = useListReturn<null>(version);
  const [page, setPage] = useState(saved?.page ?? 1);
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: [resource, version, page],
    queryFn: async ({ signal }) => {
      const result = await load({ signal, query: { offset, limit } });
      if (!result.data?.items) throw readError({ ...result, error: result.error });
      return result.data;
    },
    enabled: !denied,
    retry: false,
    gcTime: 0,
  });
  const count = Math.max(1, Math.ceil((data?.total ?? 0) / limit));
  useLayoutEffect(() => {
    if (!data || denied || error) return;
    if (page > count) setPage(count);
    else restore('refresh-list');
  }, [data, denied, error, page, count, restore]);
  function rememberRow(id: string) {
    remember(id, null, page);
  }
  return (
    <>
      <div className={styles.row}>
        <span role="status">
          {!denied &&
            !error &&
            (data ? (
              <>
                Всего: {data.total}
                {isFetching && ' · Обновляем…'}
              </>
            ) : (
              <>
                <LoaderCircle size={15} aria-hidden /> Загружаем…
              </>
            ))}
        </span>
        {!denied && !error && count > 1 && (
          <>
            <button disabled={busy || page === 1} onClick={() => setPage(page - 1)}>
              Назад
            </button>
            {page} из {count}
            <button disabled={busy || page >= count} onClick={() => setPage(page + 1)}>
              Далее
            </button>
          </>
        )}
        <button
          id="refresh-list"
          disabled={busy || isFetching}
          onClick={() => {
            onRefresh?.();
            if (denied) clearFailure(path);
            else void refetch();
          }}
        >
          <RefreshCw size={15} aria-hidden />
          Обновить
        </button>
        {action?.(rememberRow)}
      </div>
      {!denied && error && (
        <div role="alert">
          <CircleAlert size={15} aria-hidden /> {error.message}
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
        </div>
      )}
      {!denied &&
        !error &&
        data &&
        page <= count &&
        (data.items.length ? children(data.items, rememberRow) : <p role="status">{empty}</p>)}
    </>
  );
}
