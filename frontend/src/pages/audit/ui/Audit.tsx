import { useMediaQuery } from '@mantine/hooks';
import { useQueryClient } from '@tanstack/react-query';
import { CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useEffect, useLayoutEffect, useState } from 'react';
import { useBeforeSessionCheck, useListReturn, useSessionState } from '../../../entities/session';
import { listAuditEvents, pageParams, readError } from '../../../shared/api';
import { exclusiveEnd } from '../../../shared/ui/CreatedPeriod';
import { useJournalPage } from '../../../shared/ui/useJournalPage';
import styles from '../../../shared/ui/Resource.module.css';
import { Filters, initialDraft, initialFilters } from './Filters';
import { Events } from './Events';

const path = '/api/v1/audit';
function values(ids: string[]) {
  return ids.length ? ids : undefined;
}

async function read(
  { selected, from, to }: typeof initialFilters,
  offset: number,
  signal: AbortSignal,
) {
  const result = await listAuditEvents({
    signal,
    query: {
      actor_id: values(selected.actors.filter((id) => !id.startsWith('['))),
      actor_ref: values(selected.actors.filter((id) => id.startsWith('['))),
      action: values(selected.actions),
      object_type: values(selected.object_types),
      object_ref: values(selected.objects),
      from: from ? new Date(from + 'Z').toISOString() : undefined,
      to: to ? new Date(exclusiveEnd(to) + 'Z').toISOString() : undefined,
      limit: pageParams().limit,
      offset,
    },
  });
  if (
    !Array.isArray(result.data?.items) ||
    !Number.isSafeInteger(result.data.total) ||
    result.data.total < 0
  )
    throw readError(result);
  return result.data;
}

export function Audit() {
  const { version, state, clearFailure } = useSessionState();
  const failure = state.failure?.path;
  const denied = failure === path || failure === '/api/v1/audit/filter-options';
  const queries = useQueryClient();
  const compact = useMediaQuery('(max-width: 960px)');
  const { saved, remember, restore, forget } = useListReturn<{
    expanded: boolean;
    applied: typeof initialFilters;
    draft: typeof initialDraft;
    opened: number[];
  }>(version);
  const [expanded, setExpanded] = useState(saved?.filters.expanded ?? false);
  const [draft, setDraft] = useState(saved?.filters.draft ?? initialDraft);
  const [opened, setOpened] = useState(saved?.filters.opened ?? []);
  const {
    filters,
    page: offset,
    data,
    error,
    isFetching,
    load,
    refresh,
  } = useJournalPage({
    key: 'audit',
    version,
    denied,
    initial: { filters: saved?.filters.applied ?? initialFilters, page: saved?.page ?? 0 },
    read,
  });
  const count = data
    ? Object.values(filters.selected).flat().length + Number(!!(filters.from || filters.to))
    : 0;
  useBeforeSessionCheck(() => {
    if (!denied)
      remember(
        document.activeElement?.id ?? '',
        { expanded, applied: filters, draft, opened },
        offset,
      );
  });
  const { limit } = pageParams();
  useLayoutEffect(() => {
    if (saved && (data || denied || error)) {
      if (data && !denied) restore();
      forget();
    }
  }, [data, denied, error, saved, restore, forget]);
  useEffect(() => {
    if (data && offset && offset >= data.total && !isFetching && !error)
      load(filters, pageParams({ offset }, data.total).offset);
  }, [data, offset, error, isFetching, filters, load]);

  function changePage(next: number, selection = filters) {
    setOpened([]);
    load(selection, next);
  }

  return (
    <section className={styles.page}>
      <header className={styles.row}>
        <h2>Журнал аудита</h2>
        {compact && !denied && (
          <button aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
            Фильтры{count > 0 && ` (${count})`}
          </button>
        )}
        <button
          disabled={isFetching}
          onClick={() => {
            if (denied) {
              setDraft(initialDraft);
              changePage(0, initialFilters);
              void queries.resetQueries({ queryKey: ['audit', version] });
              clearFailure(failure);
            } else {
              void queries.refetchQueries({ queryKey: ['audit-filter-options', version] });
              refresh();
            }
          }}
        >
          <RefreshCw size={15} aria-hidden />
          Обновить
        </button>
      </header>
      {!denied && (
        <Filters
          draft={draft}
          change={setDraft}
          hidden={compact && !expanded}
          applied={data ? filters : undefined}
          apply={(next) => changePage(0, next)}
        />
      )}
      {!denied && error && (
        <div role="alert">
          <CircleAlert aria-hidden size={15} /> {error.message}
        </div>
      )}
      {!denied && (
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
                <button disabled={!offset} onClick={() => changePage(offset - limit)}>
                  Назад
                </button>
                {offset / limit + 1} из {Math.ceil(data.total / limit)}
                <button
                  disabled={offset + limit >= data.total}
                  onClick={() => changePage(offset + limit)}
                >
                  Далее
                </button>
              </>
            )}
          </div>
          {data &&
            (data.items.length ? (
              <Events
                events={data.items}
                opened={opened}
                toggle={(id) =>
                  setOpened((ids) =>
                    ids.includes(id) ? ids.filter((item) => item !== id) : [...ids, id],
                  )
                }
              />
            ) : (
              <p role="status">
                {count
                  ? 'Совпадений нет. Сбросьте фильтры или измените условия.'
                  : 'Событий пока нет.'}
              </p>
            ))}
        </>
      )}
    </section>
  );
}
