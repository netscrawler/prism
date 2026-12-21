import { useMediaQuery } from '@mantine/hooks';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import dayjs from 'dayjs';
import { CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useLayoutEffect, useState } from 'react';
import { Link, useLocation } from 'react-router';
import {
  runReason,
  kinds,
  modes,
  readRuns,
  runDate,
  RunStatus,
  states,
} from '../../../entities/run';
import { can, useListReturn, useSession, useSessionState } from '../../../entities/session';
import { pageParams, type RunKind, type RunState } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import { RequestId } from '../../../shared/ui/RequestId';
import { RunNames } from './RunNames';
import { CreatedPeriod } from '../../../shared/ui/CreatedPeriod';
import styles from './Journal.module.css';

const empty = {
  reports: [] as string[],
  actors: [] as string[],
  type: '',
  state: '',
  from: '',
  to: '',
  limit: 50,
};

function periodError(from: string, to: string) {
  if ([from, to].some((value) => value && dayjs(value).format('YYYY-MM-DDTHH:mm') !== value))
    return 'Выбранное время не существует в этой часовой зоне.';
  if (from && to && Date.parse(from) >= Date.parse(to))
    return 'Конец интервала должен быть позже начала.';
}

export function Journal() {
  const full = can(useSession(), 'full_journal');
  const { version, state, clearFailure } = useSessionState();
  const { state: origin } = useLocation();
  const { saved, remember, restore } = useListReturn<typeof empty & { expanded?: boolean }>(
    version,
  );
  const queries = useQueryClient();
  const reportId =
    queries.getQueryData<string>(['list-return', 'runs-filter', origin?.filterKey]) ?? '';
  const [filters, setFilters] = useState(
    saved?.filters ?? { ...empty, reports: reportId ? [reportId] : [] },
  );
  const [draft, setDraft] = useState(filters);
  const rangeError = periodError(draft.from, draft.to);
  const [page, setPage] = useState(saved?.page ?? 1);
  const compact = useMediaQuery('(max-width: 960px)');
  const [expanded, setExpanded] = useState(saved?.filters.expanded ?? filters.reports.length > 0);
  const { limit } = filters;
  const [reset, setReset] = useState(0);
  const offset = (page - 1) * limit;
  const failure = state.failure?.path;
  const denied = failure === '/api/v1/runs' || failure === '/api/v1/runs/filter-options';
  const query = {
    report_id: filters.reports.length ? filters.reports : undefined,
    actor_id: full && filters.actors.length ? filters.actors : undefined,
    type: (filters.type || undefined) as RunKind | undefined,
    state: (filters.state || undefined) as RunState | undefined,
    from: filters.from ? new Date(filters.from).toISOString() : undefined,
    to: filters.to ? new Date(filters.to).toISOString() : undefined,
    limit,
    offset,
  };
  const result = useQuery({
    queryKey: ['runs', version, query],
    queryFn: ({ signal }) => readRuns(query, full, signal),
    enabled: !denied,
    retry: false,
    gcTime: 0,
  });
  const { error } = result;
  const data = !denied && !error && result.isFetchedAfterMount ? result.data : undefined;
  useLayoutEffect(() => {
    if (!data) return;
    const last = pageParams({ limit, offset }, data.total).offset;
    if (offset > last) {
      change(filters, last / limit + 1);
      document.getElementById('refresh-runs')?.focus();
    } else restore('refresh-runs');
  }, [data, filters, limit, offset, restore]);

  function change(next: typeof empty, nextPage = 1) {
    remember(document.activeElement?.id || 'refresh-runs', { ...next, expanded }, nextPage);
    setFilters(next);
    setPage(nextPage);
  }
  function field(key: 'type' | 'state') {
    return {
      value: draft[key],
      onChange: (event: React.ChangeEvent<HTMLSelectElement>) =>
        setDraft({ ...draft, [key]: event.target.value }),
    };
  }

  const rows = data?.items.map((row) => {
    const link = (
      <Link
        id={'run-' + row.id}
        to={linkTo('/runs/:id', { id: row.id })}
        state={{ fromJournal: true }}
        onClick={(event) => remember(event.currentTarget.id, { ...filters, expanded }, page)}
      >
        {row.report_title || 'Запуск ' + row.id}
      </Link>
    );
    const status = (
      <>
        <RunStatus state={row.state} />
        {row.skip_reason && <small>{runReason(row.skip_reason)}</small>}
        {row.error && <small>{runReason(row.error.code)}</small>}
      </>
    );
    const created = <time dateTime={row.created_at}>{runDate(row.created_at)}</time>;
    const source = full && 'type' in row ? kinds[row.type] : null;
    const mode = modes[row.mode];
    if (compact)
      return (
        <li key={row.id}>
          {link}
          {status}
          <details>
            <summary>Подробности</summary>
            <div>Создан · {created}</div>
            {source && <div>Тип · {source}</div>}
            <div>Режим · {mode}</div>
          </details>
        </li>
      );
    return (
      <tr key={row.id}>
        <td>{link}</td>
        <td>{created}</td>
        {full && <td>{source}</td>}
        <td>{mode}</td>
        <td>{status}</td>
      </tr>
    );
  });

  return (
    <section className={styles.journal}>
      <header>
        <h2>{full ? 'Журнал запусков' : 'Мои запуски'}</h2>
        {compact && (
          <button aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
            Фильтры
          </button>
        )}
        <button
          id="refresh-runs"
          aria-label="Обновить список"
          title="Обновить список"
          disabled={denied || result.isFetching}
          onClick={() => {
            void queries.resetQueries({ queryKey: ['run-filter-options', version] });
            void result.refetch();
          }}
        >
          <RefreshCw size={15} aria-hidden />
        </button>
      </header>
      {(!compact || expanded) && (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (!rangeError) change(draft);
            else document.getElementById('runs-period-target')?.focus();
          }}
        >
          {!denied && (
            <RunNames
              key={reset}
              full={full}
              reports={draft.reports}
              actors={draft.actors}
              onChange={(selection) => setDraft({ ...draft, ...selection })}
            />
          )}
          {full && (
            <label>
              Тип
              <select {...field('type')}>
                <option value="">Все</option>
                {Object.entries(kinds).map(([key, title]) => (
                  <option key={key} value={key}>
                    {title}
                  </option>
                ))}
              </select>
            </label>
          )}
          <label>
            Состояние
            <select {...field('state')}>
              <option value="">Все</option>
              {Object.entries(states).map(([key, title]) => (
                <option key={key} value={key}>
                  {title}
                </option>
              ))}
            </select>
          </label>
          <CreatedPeriod
            id="runs-period"
            label="Период создания"
            zone={Intl.DateTimeFormat().resolvedOptions().timeZone}
            from={draft.from}
            to={draft.to}
            invalid={!!rangeError}
            onChange={(from, to) => setDraft({ ...draft, from, to })}
          />
          <label className={styles.size}>
            Результатов на странице
            <select
              value={limit}
              onChange={(event) => {
                const size = Number(event.target.value);
                setDraft({ ...draft, limit: size });
                change({ ...filters, limit: size });
              }}
            >
              {[25, 50, 100, 200].map((size) => (
                <option key={size}>{size}</option>
              ))}
            </select>
          </label>
          <button className={styles.apply}>Применить</button>
          <button
            type="button"
            onClick={() => {
              setReset(reset + 1);
              setDraft({ ...empty, limit });
              change({ ...empty, limit });
            }}
          >
            Сбросить
          </button>
          {rangeError && (
            <p role="alert" id="runs-period-error">
              {rangeError}
            </p>
          )}
        </form>
      )}
      {denied ? (
        <button onClick={() => clearFailure(failure)}>Повторить</button>
      ) : (
        error && (
          <>
            <p role="alert">
              <CircleAlert aria-hidden size={15} /> {error.message}
            </p>
            {'requestId' in error && typeof error.requestId === 'string' && (
              <RequestId requestId={error.requestId} />
            )}
            <button onClick={() => void result.refetch()}>Повторить</button>
          </>
        )
      )}
      {result.isFetching && (
        <p role="status">
          <LoaderCircle aria-hidden size={15} /> {data ? 'Обновляем список…' : 'Загружаем запуски…'}
        </p>
      )}
      {data && (
        <>
          <div className={styles.pages}>
            <span role="status">Всего: {data.total.toLocaleString('ru-RU')}</span>
            {data.total > limit && (
              <>
                <button disabled={page === 1} onClick={() => change(filters, page - 1)}>
                  Назад
                </button>
                Страница {page} из {Math.ceil(data.total / limit)}
                <button
                  disabled={offset + limit >= data.total}
                  onClick={() => change(filters, page + 1)}
                >
                  Далее
                </button>
              </>
            )}
          </div>
          {!rows?.length ? (
            <p>
              {filters.reports.length ||
              filters.actors.length ||
              filters.type ||
              filters.state ||
              filters.from ||
              filters.to
                ? 'Ничего не найдено. Сбросьте фильтры.'
                : 'Нет доступных запусков.'}
            </p>
          ) : compact ? (
            <ul aria-label="Список запусков">{rows}</ul>
          ) : (
            <table aria-label="Список запусков">
              <thead>
                <tr>
                  <th>Отчёт</th>
                  <th>Создан</th>
                  {full && <th>Тип</th>}
                  <th>Режим</th>
                  <th>Состояние</th>
                </tr>
              </thead>
              <tbody>{rows}</tbody>
            </table>
          )}
        </>
      )}
    </section>
  );
}
