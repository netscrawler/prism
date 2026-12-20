import { useMediaQuery } from '@mantine/hooks';
import { useQuery } from '@tanstack/react-query';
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
import { Events } from './Events';
import css from './Audit.module.css';

const path = '/api/v1/audit';
type Filters = NonNullable<ListAuditEventsData['query']>;

export function Audit() {
  const { version, state, clearFailure } = useSessionState();
  const denied = state.failure?.path === path;
  const compact = useMediaQuery('(max-width: 960px)');
  const [expanded, setExpanded] = useState(false);
  const [filters, setFilters] = useState<Filters>({});
  const [offset, setOffset] = useState(0);
  const [issue, setIssue] = useState('');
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

  function apply(next: Filters) {
    setIssue('');
    setFilters(next);
    setOffset(0);
    clearFailure(path);
  }

  return (
    <section className={styles.page}>
      <header className={styles.row}>
        <h2>Журнал аудита</h2>
        {compact && (
          <button aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
            Фильтры
          </button>
        )}
        <button
          disabled={isFetching}
          onClick={() => (denied ? clearFailure(path) : void refetch())}
        >
          <RefreshCw size={15} aria-hidden />
          Обновить
        </button>
      </header>
      <form
        hidden={compact && !expanded}
        className={styles.filters + ' ' + css.filters}
        autoComplete="off"
        onReset={() => apply({})}
        onSubmit={(e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const fields = new FormData(form);
          const value = (key: string) => fields.get(key)?.toString() || undefined;
          const actor_id = value('actor_id');
          const from = value('from');
          const to = value('to');
          if (actor_id && !/^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i.test(actor_id)) {
            setIssue('Укажите ID исполнителя в формате UUID.');
            form.querySelector<HTMLInputElement>('[name=actor_id]')?.focus();
            return;
          }
          const start = from ? new Date(from + 'Z').toISOString() : undefined;
          const end = to ? new Date(to + 'Z').toISOString() : undefined;
          if (start && end && start >= end) {
            setIssue('Конец интервала должен быть позже начала.');
            form.querySelector<HTMLInputElement>('[name=to]')?.focus();
            return;
          }
          apply({
            actor_id,
            action: value('action'),
            object_type: value('object_type'),
            object_id: value('object_id'),
            from: start,
            to: end,
          });
        }}
      >
        <label>
          ID исполнителя
          <input name="actor_id" placeholder="UUID" />
        </label>
        <label>
          Действие
          <input name="action" />
        </label>
        <label>
          Тип объекта
          <input name="object_type" />
        </label>
        <label>
          Ключ объекта
          <input name="object_id" />
        </label>
        <label>
          От включительно, UTC
          <input name="from" type="datetime-local" step="1" max="9999-12-31T23:59:59" />
        </label>
        <label>
          До исключительно, UTC
          <input name="to" type="datetime-local" step="1" max="9999-12-31T23:59:59" />
        </label>
        <button type="submit" className={styles.create} disabled={isFetching}>
          Применить
        </button>
        <button type="reset">Сбросить</button>
      </form>
      {issue && (
        <p role="alert">
          <CircleAlert aria-hidden size={15} /> {issue}
        </p>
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
