import { useState } from 'react';
import { useDebouncedValue } from '@mantine/hooks';
import type { ExplorationDsl } from '../../../shared/api';
import { useCatalog } from '../api/useCatalog';
import {
  buildSQL,
  draftQuery,
  isBuilderQuery,
  outputColumns,
  type BuilderQuery,
  type Operation,
  type Source,
} from '../model/builder';
import { explorationId } from '../model/library';
import type { useExecution } from '../model/session';
import { nextId, selection } from '../model/tabs';
import { OperationFields, newOperation, operationNames } from './OperationFields';
import css from './Exploration.module.css';

type Tab = ExplorationDsl['tabs'][number];
export type BuilderHistory = { past: BuilderQuery[]; future: BuilderQuery[]; preview?: number };
type Props = {
  tab: Tab;
  replace: (tab: Tab) => void;
  account: string;
  connections: string[];
  session: ReturnType<typeof useExecution>;
  history?: BuilderHistory;
  remember: (history: BuilderHistory) => void;
};

function generate(query: BuilderQuery, columns?: string[]) {
  try {
    return buildSQL(query, columns);
  } catch (error) {
    return { error: error instanceof Error ? error.message : 'Проверьте настройки шага.' };
  }
}

export function Builder({
  tab,
  replace,
  account,
  connections,
  session,
  history = { past: [], future: [] },
  remember,
}: Props) {
  const items = tab.steps ?? [];
  const current = items.find((s) => s.id === tab.state?.builderStep && s.mode === 'builder');
  const saved = isBuilderQuery(current?.query) ? current.query : undefined;
  const [applied, setApplied] = useState<{ saved: BuilderQuery; query: BuilderQuery }>();
  const query = applied && applied.saved === saved ? applied.query : saved;
  const steps = query?.steps ?? [];
  const [editing, setEditing] = useState<{ index: number; value: Operation }>();
  const [draft, setDraft] = useState<Source>();
  const [kind, setKind] = useState<Operation['kind']>('columns');
  const table = session.tables.at(-1);
  const source: Source =
    draft ??
    query?.source ??
    (table ? { kind: 'duckdb', table: table.name } : { kind: 'postgres', ...selection(tab) });
  const connection = source.kind === 'postgres' ? source.connection : '';
  const [delayed] = useDebouncedValue(connection, 300);
  const catalog = useCatalog(account, connection, !!connection.trim() && delayed === connection);
  const local = session.tables.find((t) => t.name === source.table);
  const relations =
    source.kind === 'postgres' && !catalog.error
      ? catalog.data?.objects.filter((o) => o.schema === source.schema)
      : undefined;
  const columns =
    (source.kind === 'duckdb'
      ? local
      : relations?.find((o) => o.name === source.table)
    )?.columns.map((c) => c.name) ?? [];
  const loading = session.results.get(tab.id)?.at(-1)?.loading;
  const busy = session.busy || loading;
  const { past, future } = history;
  const count = history.preview ?? steps.length;
  const generated = generate({ source, steps: steps.slice(0, count) }, columns);
  // После возобновления список таблиц пуст. Доступ к сохранённому результату проверит сервер.
  const missing = source.kind === 'duckdb' && !local && (!session.active || !!draft || !query);
  function save(
    next: BuilderQuery,
    changes: BuilderHistory = { past: saved ? [...past, saved] : [], future: [] },
  ) {
    session.clear(tab.id);
    const clean = draftQuery(next);
    setApplied({ saved: clean, query: next });
    const item: NonNullable<Tab['steps']>[number] = {
      id: current?.id ?? nextId(items, 'builder'),
      mode: 'builder',
      execution: next.source.kind === 'postgres' ? 'source' : 'duckdb',
      query: clean,
    };
    replace({
      ...tab,
      state: { ...tab.state, builderStep: item.id },
      steps: current ? items.map((s) => (s === current ? item : s)) : [...items, item],
    });
    remember(changes);
    setDraft(undefined);
    setEditing(undefined);
  }
  function preview(index: number) {
    const result = generate({ source, steps: steps.slice(0, index) }, columns);
    remember({ ...history, preview: index });
    if ('error' in result) {
      session.clear(tab.id);
      return;
    }
    void session.run(tab.id, [
      {
        ...result,
        kind: source.kind,
        connection: source.kind === 'postgres' ? source.connection : undefined,
        exploration_id: explorationId(tab),
      },
    ]);
  }
  if (draft || !query) {
    const check = generate({ source, steps: [] });
    return (
      <div className={css.sql}>
        {current && !query && (
          <p role="alert">
            Не удалось прочитать шаги. Выбор источника заменит настройки конструктора.
          </p>
        )}
        <div className={css.fields}>
          <label>
            Источник конструктора
            <select
              value={source.kind}
              onChange={(e) =>
                setDraft(
                  e.target.value === 'postgres'
                    ? { kind: 'postgres', ...selection(tab) }
                    : { kind: 'duckdb', table: table?.name ?? '' },
                )
              }
            >
              <option value="postgres">Таблица PostgreSQL</option>
              <option value="duckdb">Результат в DuckDB</option>
            </select>
          </label>
          {source.kind === 'postgres' ? (
            <>
              <label>
                Подключение
                <input
                  list="builder-connections"
                  value={source.connection}
                  onChange={(e) => setDraft({ ...source, connection: e.target.value })}
                />
              </label>
              <datalist id="builder-connections">
                {connections.map((name) => (
                  <option key={name}>{name}</option>
                ))}
              </datalist>
              <label>
                Схема
                <input
                  value={source.schema}
                  onChange={(e) => setDraft({ ...source, schema: e.target.value })}
                />
              </label>
              <label>
                Таблица
                <input
                  list="builder-tables"
                  value={source.table}
                  onChange={(e) => setDraft({ ...source, table: e.target.value })}
                />
              </label>
              <datalist id="builder-tables">
                {relations?.map((o) => (
                  <option key={o.name}>{o.name}</option>
                ))}
              </datalist>
            </>
          ) : (
            <label>
              Результат
              <select
                value={source.table}
                onChange={(e) => setDraft({ ...source, table: e.target.value })}
              >
                {!local && <option value={source.table}>Выберите результат</option>}
                {session.tables.map((t, i) => (
                  <option key={t.name} value={t.name}>
                    {i + 1}. {t.name} · {t.columns.map((c) => c.name).join(', ')}
                  </option>
                ))}
              </select>
            </label>
          )}
        </div>
        {source.kind === 'duckdb' && !table && <p>Сначала прочитайте таблицу или выполните SQL.</p>}
        <div className={css.bar}>
          <button
            disabled={busy || missing || 'error' in check}
            onClick={() => save({ source, steps: saved?.steps ?? [] })}
          >
            Применить источник
          </button>
          {query && <button onClick={() => setDraft(undefined)}>Отменить правку</button>}
        </div>
      </div>
    );
  }
  const inputs = editing ? outputColumns(columns, steps.slice(0, editing.index)) : columns;
  const active = editing && generate({ source, steps: [editing.value] }, inputs);
  return (
    <div className={css.sql}>
      <div className={css.bar}>
        <h2>Шаги</h2>
        <button
          disabled={busy || !!editing || !past.length}
          onClick={() =>
            save(past.at(-1)!, { past: past.slice(0, -1), future: [saved!, ...future] })
          }
        >
          Отменить
        </button>
        <button
          disabled={busy || !!editing || !future.length}
          onClick={() => save(future[0]!, { past: [...past, saved!], future: future.slice(1) })}
        >
          Повторить
        </button>
      </div>
      <ol className={css.chain}>
        {[
          source.kind === 'postgres'
            ? source.connection + ' · ' + source.schema + '.' + source.table
            : 'DuckDB · ' + source.table,
          ...steps.map((s) => operationNames[s.kind]),
        ].map((title, i) => (
          <li key={i}>
            <button
              disabled={busy || !!editing || missing}
              aria-pressed={count === i}
              aria-label={'Предпросмотр ' + (i === 0 ? 'источника' : 'шага ' + i) + ' · ' + title}
              onClick={() => preview(i)}
            >
              {i ? i + '. ' : 'Источник · '}
              {title}
            </button>
            <button
              disabled={busy || !!editing}
              aria-label={i ? 'Изменить шаг ' + i : 'Изменить источник'}
              onClick={() => {
                if (i) setEditing({ index: i - 1, value: steps[i - 1]! });
                else setDraft(source);
              }}
            >
              Изменить
            </button>
            {i > 0 && (
              <button
                disabled={busy || !!editing}
                aria-label={'Удалить шаг ' + i}
                onClick={() => save({ source, steps: steps.filter((_, index) => index !== i - 1) })}
              >
                Удалить
              </button>
            )}
          </li>
        ))}
      </ol>
      {missing && (
        <p role="alert">Результат недоступен. Загрузите данные заново и измените источник.</p>
      )}
      {editing ? (
        <div className={css.sql}>
          <h3>
            {operationNames[editing.value.kind]} · шаг {editing.index + 1}
          </h3>
          <OperationFields
            columns={inputs}
            value={editing.value}
            onChange={(value) => setEditing({ ...editing, value })}
          />
          {active && 'error' in active && <p role="alert">{active.error}</p>}
          <div className={css.bar}>
            <button
              disabled={!!active && 'error' in active}
              onClick={() => {
                const next = steps.slice();
                next[editing.index] = editing.value;
                save({ source, steps: next });
              }}
            >
              Применить шаг
            </button>
            <button onClick={() => setEditing(undefined)}>Отменить правку</button>
          </div>
        </div>
      ) : (
        <div className={css.fields}>
          <label>
            Новый шаг
            <select value={kind} onChange={(e) => setKind(e.target.value as Operation['kind'])}>
              {Object.entries(operationNames).map(([key, title]) => (
                <option key={key} value={key}>
                  {title}
                </option>
              ))}
            </select>
          </label>
          <button
            disabled={busy}
            onClick={() =>
              setEditing({
                index: steps.length,
                value: newOperation(kind, outputColumns(columns, steps)),
              })
            }
          >
            Добавить шаг
          </button>
        </div>
      )}
      <div className={css.bar}>
        {loading ? (
          <button onClick={() => session.cancel(tab.id)}>Остановить</button>
        ) : (
          <button
            className={css.execute}
            disabled={busy || !!editing || missing}
            onClick={() => preview(steps.length)}
          >
            Выполнить
          </button>
        )}
        <span>{count ? 'Предпросмотр до шага ' + count : 'Предпросмотр источника'}</span>
      </div>
      {'error' in generated ? (
        <p role="alert">{generated.error}</p>
      ) : (
        <details>
          <summary>Показать SQL</summary>
          <pre className={css.query}>{generated.sql}</pre>
        </details>
      )}
    </div>
  );
}
