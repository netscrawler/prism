import { useMediaQuery } from '@mantine/hooks';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useSessionState } from '../../../entities/session';
import {
  listAuditEvents,
  pageParams,
  readError,
  type ListAuditEventsData,
} from '../../../shared/api';
import { RequestId } from '../../../shared/ui/RequestId';
import styles from '../../../shared/ui/Resource.module.css';
import { Filters } from './Filters';
import { Events } from './Events';

const path = '/api/v1/audit';
type Query = NonNullable<ListAuditEventsData['query']>;

export function Audit() {
  const { version, state, clearFailure } = useSessionState();
  const failure = state.failure?.path;
  const denied = failure === path || failure === '/api/v1/audit/filter-options';
  const queries = useQueryClient();
  const compact = useMediaQuery('(max-width: 960px)');
  const [expanded, setExpanded] = useState(false);
  const [filters, setFilters] = useState<Query>({});
  const [offset, setOffset] = useState(0);
  const { limit } = pageParams();
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: ['audit', version, filters, offset],
    queryFn: async ({ signal }) => {
      const result = await listAuditEvents({ signal, query: { ...filters, limit, offset } });
      if (
        !Array.isArray(result.data?.items) ||
        !Number.isSafeInteger(result.data.total) ||
        result.data.total < 0
      )
        throw readError(result);
      return result.data;
    },
    enabled: !denied,
    networkMode: 'always',
    retry: false,
    gcTime: 0,
  });
  useEffect(() => {
    if (data && offset >= data.total) setOffset(pageParams({ offset }, data.total).offset);
  }, [data, offset]);

  return (
    <section className={styles.page}>
      <header className={styles.row}>
        <h2>Журнал аудита</h2>
        {compact && !denied && (
          <button aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
            Фильтры
          </button>
        )}
        <button
          disabled={isFetching}
          onClick={() => {
            if (denied) {
              setFilters({});
              setOffset(0);
              void queries.resetQueries({ queryKey: ['audit', version] });
              clearFailure(failure);
            } else {
              void queries.resetQueries({ queryKey: ['audit-filter-options', version] });
              void refetch();
            }
          }}
        >
          <RefreshCw size={15} aria-hidden />
          Обновить
        </button>
      </header>
      {!denied && (
        <Filters
          hidden={compact && !expanded}
          loading={isFetching}
          apply={(next) => {
            setFilters(next);
            setOffset(0);
          }}
        />
      )}
      {!denied && error && (
        <div role="alert">
          <CircleAlert aria-hidden size={15} /> {error.message}
          {'requestId' in error && typeof error.requestId === 'string' && (
            <RequestId requestId={error.requestId} />
          )}
        </div>
      )}
      {!denied && !error && (
        <>
          <div className={styles.row}>
            <span role="status">
              {data ? 'Всего: ' + data.total.toLocaleString('ru-RU') : null}
              {isFetching && (
                <>
                  <LoaderCircle aria-hidden size={15} /> {data ? 'Обновляем…' : 'Загружаем…'}
                </>
              )}
            </span>
            {data && data.total > limit && (
              <>
                <button disabled={!offset} onClick={() => setOffset(offset - limit)}>
                  Назад
                </button>
                {offset / limit + 1} из {Math.ceil(data.total / limit)}
                <button
                  disabled={offset + limit >= data.total}
                  onClick={() => setOffset(offset + limit)}
                >
                  Далее
                </button>
              </>
            )}
          </div>
          {data &&
            (data.items.length ? (
              <Events events={data.items} />
            ) : (
              <p role="status">
                {Object.values(filters).some(Boolean)
                  ? 'Совпадений нет. Сбросьте фильтры или измените условия.'
                  : 'Событий пока нет.'}
              </p>
            ))}
        </>
      )}
    </section>
  );
}
