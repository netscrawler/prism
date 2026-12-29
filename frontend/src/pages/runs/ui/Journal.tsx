import { useMediaQuery } from '@mantine/hooks';
import { useQueryClient } from '@tanstack/react-query';
import dayjs from 'dayjs';
import { CircleAlert, LoaderCircle, RefreshCw } from 'lucide-react';
import { useLayoutEffect, useState } from 'react';
import { Link, useLocation } from 'react-router';
import { runReason, kinds, runContext, readRuns, RunStatus, states } from '../../../entities/run';
import {
  can,
  useBeforeSessionCheck,
  useListReturn,
  useSession,
  useSessionState,
} from '../../../entities/session';
import { pageParams, type RunKind, type RunState } from '../../../shared/api';
import { linkTo } from '../../../shared/routes';
import {
  AppliedFilters,
  FilterOptionsError,
  sameSelection,
  selectedNames,
} from '../../../shared/ui/AppliedFilters';
import filterStyles from '../../../shared/ui/AppliedFilters.module.css';
import { useJournalPage } from '../../../shared/ui/useJournalPage';
import { RunNames, useRunOptions } from './RunNames';
import { CreatedPeriod, emptyPeriod, periodSummary } from '../../../shared/ui/CreatedPeriod';
import styles from './Journal.module.css';

const empty = {
  reports: [] as string[],
  actors: [] as string[],
  type: '',
  state: '',
  ...emptyPeriod,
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
  const { saved, remember, restore } = useListReturn<{
    applied: typeof empty;
    draft?: typeof empty;
    expanded: boolean;
  }>(version);
  const queries = useQueryClient();
  const reportId =
    queries.getQueryData<string>(['list-return', 'runs-filter', origin?.filterKey]) ?? '';
  const failure = state.failure?.path;
  const denied = failure === '/api/v1/runs' || failure === '/api/v1/runs/filter-options';
  const {
    filters,
    page,
    data: result,
    startedAt,
    error,
    isFetching,
    load,
    refresh,
    retry,
  } = useJournalPage({
    key: 'runs',
    version,
    denied,
    initial: {
      filters: saved?.filters.applied ?? { ...empty, reports: reportId ? [reportId] : [] },
      page: saved?.page ?? 1,
    },
    read: (next, nextPage, signal) =>
      readRuns(
        {
          report_id: next.reports.length ? next.reports : undefined,
          actor_id: full && next.actors.length ? next.actors : undefined,
          type: (next.type || undefined) as RunKind | undefined,
          state: (next.state || undefined) as RunState | undefined,
          from: next.from ? new Date(next.from).toISOString() : undefined,
          to: next.to ? new Date(next.to).toISOString() : undefined,
          limit: next.limit,
          offset: (nextPage - 1) * next.limit,
        },
        full,
        signal,
      ),
  });
  const [draft, setDraft] = useState(saved?.filters.draft ?? filters);
  const rangeError = periodError(draft.from, draft.to);
  const compact = useMediaQuery('(max-width: 960px)');
  const [expanded, setExpanded] = useState(saved?.filters.expanded ?? filters.reports.length > 0);
  const { limit } = filters;
  const [reset, setReset] = useState(0);
  const offset = (page - 1) * limit;
  const options = useRunOptions(
    !denied && [filters, draft].some((value) => value.reports.length || value.actors.length),
  );
  // Свежий справочник может подтвердить отзыв доступа раньше обновления списка.
  const reports = options.data?.reports;
  const revoked =
    !full &&
    options.dataUpdatedAt >= startedAt &&
    reports &&
    result?.items.some(
      (row) => row.report_id && !reports.some((report) => report.id === row.report_id),
    );
  const data = revoked ? undefined : result;
  useBeforeSessionCheck(() => {
    if (!denied && data)
      remember(
        document.activeElement?.id || 'refresh-runs',
        { applied: filters, draft, expanded },
        page,
      );
  });
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const names = options.error && !error ? undefined : options.data;
  const conditions = [
    ...selectedNames('Отчёт', filters.reports, names?.reports),
    ...selectedNames('Автор', filters.actors, names?.actors),
  ];
  if (filters.type) conditions.push('Тип: ' + kinds[filters.type as RunKind]);
  if (filters.state) conditions.push('Состояние: ' + states[filters.state as RunState]);
  if (filters.from || filters.to) conditions.push(periodSummary(filters.from, filters.to, zone));
  const dirty =
    !sameSelection(draft.reports, filters.reports) ||
    !sameSelection(draft.actors, filters.actors) ||
    draft.type !== filters.type ||
    draft.state !== filters.state ||
    draft.from !== filters.from ||
    draft.to !== filters.to;
  useLayoutEffect(() => {
    if (!data || isFetching || error) return;
    const last = pageParams({ limit, offset }, data.total).offset;
    if (offset > last) {
      load(filters, last / limit + 1);
      document.getElementById('refresh-runs')?.focus();
    } else restore('refresh-runs');
  }, [data, filters, limit, offset, restore, isFetching, error, load]);

  function field(key: 'type' | 'state') {
    return {
      value: draft[key],
      onChange: (event: React.ChangeEvent<HTMLSelectElement>) =>
        setDraft({ ...draft, [key]: event.target.value }),
    };
  }

  const rows = data?.items.map((row) => {
    const { created, description, author, title: name } = runContext(row);
    const title = name || 'Запуск ' + row.id;
    const time = <time dateTime={row.created_at}>{created}</time>;
    const link = (
      <Link
        aria-label={[title, created, description, author].filter(Boolean).join(' · ')}
        id={'run-' + row.id}
        to={linkTo('/runs/:id', { id: row.id })}
        state={{ fromJournal: true }}
        onClick={(event) => remember(event.currentTarget.id, { applied: filters, expanded }, page)}
      >
        {title}
      </Link>
    );
    const status = (
      <>
        <RunStatus state={row.state} />
        {row.skip_reason && <small>{runReason(row.skip_reason)}</small>}
        {row.error && <small>{runReason(row.error.code)}</small>}
      </>
    );
    if (compact)
      return (
        <li key={row.id}>
          {link}
          <small>{time}</small>
          <div>{description}</div>
          {status}
          <details>
            <summary>Подробности</summary>
            {author && <div>Автор · {author}</div>}
            <div>
              ID запуска · <code>{row.id}</code>
            </div>
          </details>
        </li>
      );
    return (
      <tr key={row.id}>
        <td>
          {link}
          {author && <small>{author}</small>}
        </td>
        <td>{time}</td>
        <td>{description}</td>
        <td>{status}</td>
      </tr>
    );
  });

  return (
    <section className={styles.journal}>
      <header>
        <h2>{full ? 'Журнал запусков' : 'Мои запуски'}</h2>
        {compact && !denied && (
          <button aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
            Фильтры{data && conditions.length > 0 ? ' (' + conditions.length + ')' : ''}
          </button>
        )}
        <button
          id="refresh-runs"
          aria-label="Обновить список"
          title="Обновить список"
          disabled={denied || isFetching}
          onClick={() => {
            void queries.refetchQueries({ queryKey: ['run-filter-options', version] });
            refresh();
          }}
        >
          <RefreshCw size={15} aria-hidden />
        </button>
      </header>
      {!denied && (!compact || expanded) && (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (!rangeError) load({ ...draft, limit }, 1);
            else document.getElementById('runs-period-target')?.focus();
          }}
        >
          <RunNames
            options={options}
            key={reset}
            full={full}
            reports={draft.reports}
            actors={draft.actors}
            onChange={(selection) => setDraft({ ...draft, ...selection })}
          />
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
            zone={zone}
            from={draft.from}
            to={draft.to}
            manualEndTime={draft.manualEndTime}
            suggestedEnd={draft.suggestedEnd}
            error={rangeError}
            onChange={(period) => setDraft({ ...draft, ...period })}
          />
          <label className={styles.size}>
            Результатов на странице
            <select
              value={limit}
              onChange={(event) => {
                const size = Number(event.target.value);
                load({ ...filters, limit: size }, 1);
              }}
            >
              {[25, 50, 100, 200].map((size) => (
                <option key={size}>{size}</option>
              ))}
            </select>
          </label>
          <div className={filterStyles.actions}>
            <button className={styles.apply}>Применить</button>
            <button
              type="button"
              onClick={() => {
                setReset(reset + 1);
                setDraft({ ...empty, limit });
                load({ ...empty, limit }, 1);
              }}
            >
              Сбросить
            </button>
          </div>
        </form>
      )}
      {!denied && <FilterOptionsError error={options.error} refetch={options.refetch} />}
      {data && <AppliedFilters conditions={conditions} dirty={dirty} />}
      {denied ? (
        <button onClick={() => clearFailure(failure)}>Повторить</button>
      ) : (
        error && (
          <>
            <p role="alert">
              <CircleAlert aria-hidden size={15} /> {error.message}
            </p>
            <button onClick={retry}>Повторить</button>
          </>
        )
      )}
      {revoked && !error && !isFetching && (
        <p role="status">Доступные отчёты изменились. Обновите список.</p>
      )}
      {isFetching && (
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
                <button disabled={isFetching || page === 1} onClick={() => load(filters, page - 1)}>
                  Назад
                </button>
                Страница {page} из {Math.ceil(data.total / limit)}
                <button
                  disabled={isFetching || offset + limit >= data.total}
                  onClick={() => load(filters, page + 1)}
                >
                  Далее
                </button>
              </>
            )}
          </div>
          {!rows?.length ? (
            <p>
              {conditions.length
                ? 'Ничего не найдено. Сбросьте фильтры.'
                : 'Нет доступных запусков.'}
            </p>
          ) : compact ? (
            <ul aria-label="Список запусков">{rows}</ul>
          ) : (
            <table aria-label="Список запусков">
              <thead>
                <tr>
                  <th>Отчёт или набор данных</th>
                  <th>Создан</th>
                  <th>{full ? 'Тип и режим' : 'Режим'}</th>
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
