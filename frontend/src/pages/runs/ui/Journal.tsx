import { useMediaQuery } from '@mantine/hooks';
import { useQuery, useQueryClient } from '@tanstack/react-query';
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
import styles from './Journal.module.css';

const uuid = '[a-fA-F0-9]{8}(?:-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}';
const empty = { report_id: '', actor_id: '', type: '', state: '', from: '', to: '' };

export function Journal() {
  const full = can(useSession(), 'full_journal');
  const { version, state, clearFailure } = useSessionState();
  const { state: origin } = useLocation();
  const { saved, remember, restore } = useListReturn<typeof empty>(version);
  const queries = useQueryClient();
  const report_id =
    queries.getQueryData<string>(['list-return', 'runs-filter', origin?.filterKey]) ?? '';
  const [filters, setFilters] = useState(saved?.filters ?? { ...empty, report_id });
  const [draft, setDraft] = useState(filters);
  const invalidRange = !!draft.from && !!draft.to && Date.parse(draft.from) >= Date.parse(draft.to);
  const [page, setPage] = useState(saved?.page ?? 1);
  const compact = useMediaQuery('(max-width: 960px)');
  const [expanded, setExpanded] = useState(!!filters.report_id);
  const { limit } = pageParams();
  const offset = (page - 1) * limit;
  const denied = state.failure?.path === '/api/v1/runs';
  const query = {
    report_id: filters.report_id || undefined,
    actor_id: filters.actor_id || undefined,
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
    const last = pageParams({ offset }, data.total).offset;
    if (offset > last) {
      change(filters, last / limit + 1);
      document.getElementById('refresh-runs')?.focus();
    } else restore('refresh-runs');
  }, [data, filters, limit, offset, restore]);

  function change(next: typeof empty, nextPage = 1) {
    remember(document.activeElement?.id || 'refresh-runs', next, nextPage);
    setFilters(next);
    setPage(nextPage);
  }
  function field(key: keyof typeof empty) {
    return {
      value: draft[key],
      onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) =>
        setDraft({ ...draft, [key]: event.target.value }),
    };
  }

  const rows = data?.items.map((row) => {
    const link = (
      <Link
        id={'run-' + row.id}
        to={linkTo('/runs/:id', { id: row.id })}
        state={{ fromJournal: true }}
        onClick={(event) => remember(event.currentTarget.id, filters, page)}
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
          onClick={() => void result.refetch()}
        >
          <RefreshCw size={15} aria-hidden />
        </button>
      </header>
      {(!compact || expanded) && (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (!invalidRange) change(draft);
            else document.getElementById('runs-to')?.focus();
          }}
        >
          <label>
            ID отчёта
            <input {...field('report_id')} pattern={uuid} title="UUID отчёта" placeholder="UUID" />
          </label>
          {full && (
            <>
              <label>
                ID автора
                <input
                  {...field('actor_id')}
                  pattern={uuid}
                  title="UUID автора"
                  placeholder="UUID"
                />
              </label>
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
            </>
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
          <label>
            Создан от
            <input {...field('from')} type="datetime-local" max="9999-12-31T23:59" />
          </label>
          <label>
            Создан до (исключая)
            <input
              {...field('to')}
              type="datetime-local"
              id="runs-to"
              aria-invalid={invalidRange}
              aria-describedby={invalidRange ? 'runs-range-error' : undefined}
              max="9999-12-31T23:59"
            />
          </label>
          <button>Применить</button>
          <button
            type="button"
            onClick={() => {
              setDraft(empty);
              change(empty);
            }}
          >
            Сбросить
          </button>
          {invalidRange && (
            <p role="alert" id="runs-range-error">
              Конец интервала должен быть позже начала.
            </p>
          )}
        </form>
      )}
      {denied ? (
        <button onClick={() => clearFailure('/api/v1/runs')}>Повторить</button>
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
              {Object.values(filters).some(Boolean)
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
