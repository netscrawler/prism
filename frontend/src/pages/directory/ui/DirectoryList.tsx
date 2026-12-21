import { useQuery } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useLayoutEffect, useState, type ReactNode } from 'react';
import { useListReturn, useSessionState } from '../../../entities/session';
import { listLdapMappings, pageParams, readError, type LdapMapping } from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';

type ListProps = {
  action: (remember: (id: string) => void) => ReactNode;
  onRefresh: () => void;
  children: (rows: LdapMapping[], remember: (id: string) => void) => ReactNode;
};

export function DirectoryList({ action, onRefresh, children }: ListProps) {
  const { version, state, clearFailure } = useSessionState();
  const path = '/api/v1/ldap-mappings';
  const denied = state.failure?.path === path;
  const { saved, remember, restore } = useListReturn<null>(version);
  const [page, setPage] = useState(saved?.page ?? 1);
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: ['ldap-mappings', version, page],
    queryFn: async ({ signal }) => {
      const result = await listLdapMappings({ signal, query: { offset, limit } });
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
            <button disabled={page === 1} onClick={() => setPage(page - 1)}>
              Назад
            </button>
            {page} из {count}
            <button disabled={page >= count} onClick={() => setPage(page + 1)}>
              Далее
            </button>
          </>
        )}
        <button
          id="refresh-list"
          disabled={isFetching}
          onClick={() => {
            onRefresh();
            if (denied) clearFailure(path);
            else void refetch();
          }}
        >
          <RefreshCw size={15} aria-hidden />
          Обновить
        </button>
        {action(rememberRow)}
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
        (data.items.length ? (
          children(data.items, rememberRow)
        ) : (
          <p role="status">Сопоставлений пока нет.</p>
        ))}
    </>
  );
}
