import { useState, useLayoutEffect, useRef, type ReactNode } from 'react';
import { useDebouncedValue } from '@mantine/hooks';
import type { ExplorationDsl } from '../../../shared/api';
import { useCatalog } from '../api/useCatalog';
import {
  buildSQL,
  draftQuery,
  editStep,
  finishEdit,
  type FieldPosition,
  type StepEdit,
  isBuilderQuery,
  isSensitiveColumn,
  outputColumns,
  type BuilderQuery,
  type Operation,
  type Source,
} from '../model/builder';
import { explorationId } from '../model/library';
import type { useExecution } from '../model/session';
import { nextId, selection } from '../model/tabs';
import { OperationFields, newOperation, operationNames, tableFields } from './OperationFields';
import css from './Exploration.module.css';

type Tab = ExplorationDsl['tabs'][number];
export type BuilderHistory = {
  past: BuilderQuery[];
  future: BuilderQuery[];
  preview?: number;
  edits?: StepEdit[];
  draft?: Source;
  sourceFocus?: FieldPosition;
  kind?: Operation['kind'];
};

function EditFields({
  className,
  focus,
  remember,
  children,
}: {
  className?: string;
  focus?: FieldPosition;
  remember: (focus: FieldPosition) => void;
  children: ReactNode;
}) {
  const root = useRef<HTMLDivElement>(null);
  const [initial] = useState(focus);
  useLayoutEffect(() => {
    if (!initial) return;
    const field = root.current?.querySelectorAll<HTMLElement>('input,select')[initial.field];
    field?.focus();
    if (
      field instanceof HTMLInputElement &&
      initial.start !== undefined &&
      field.selectionStart !== null
    )
      field.setSelectionRange(initial.start, initial.end ?? initial.start);
  }, [initial]);
  return (
    <div
      ref={root}
      className={className}
      onBlur={({ target, currentTarget }) => {
        if (!(target instanceof HTMLInputElement || target instanceof HTMLSelectElement)) return;
        const field = Array.from(currentTarget.querySelectorAll('input,select')).indexOf(target);
        if (
          target instanceof HTMLInputElement &&
          target.type !== 'password' &&
          target.selectionStart !== null
        )
          remember({ field, start: target.selectionStart, end: target.selectionEnd ?? undefined });
        else remember({ field });
      }}
    >
      {children}
    </div>
  );
}

type Props = {
  tab: Tab;
  convert: (
    mode: 'sql' | 'pipeline',
    query: ReturnType<typeof buildSQL> & { kind: Source['kind']; connection?: string },
  ) => void;
  replace: (tab: Tab) => void;
  account: string;
  connections: string[];
  session: ReturnType<typeof useExecution>;
  history?: BuilderHistory;
  remember: (history: BuilderHistory) => void;
};

function generate(query: BuilderQuery, columns?: string[], previous?: Operation[]) {
  try {
    return buildSQL(query, columns, previous);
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
  convert,
}: Props) {
  const items = tab.steps ?? [];
  const current = items.find((s) => s.id === tab.state?.builderStep && s.mode === 'builder');
  const saved = isBuilderQuery(current?.query) ? current.query : undefined;
  const [applied, setApplied] = useState<{ saved: BuilderQuery; query: BuilderQuery }>();
  const query = applied && applied.saved === saved ? applied.query : saved;
  const steps = query?.steps ?? [];
  const { draft, edits = [], kind = 'columns' } = history;
  // Значения паролей живут только в открытой форме.
  const [raw, setRaw] = useState<Operation>();
  const editing = edits[0];
  const value = raw ?? editing?.value;
  function setDraft(draft?: Source) {
    setRaw(undefined);
    remember({ ...history, draft, sourceFocus: draft ? history.sourceFocus : undefined });
  }
  function edit(index: number, value: Operation) {
    setRaw(value);
    remember({ ...history, edits: editStep(query!, edits, index, value) });
  }
  const table = session.tables.at(-1);
  const source: Source =
    draft ??
    query?.source ??
    (table ? { kind: 'duckdb', table: table.name } : { kind: 'postgres', ...selection(tab) });
  const connection = source.kind === 'postgres' ? source.connection : '';
  const [delayed] = useDebouncedValue(connection, 300);
  const catalog = useCatalog(account, connection, !!connection.trim() && delayed === connection);
  const tables =
    source.kind === 'duckdb' ? session.tables : catalog.error ? [] : (catalog.data?.objects ?? []);
  const relations =
    source.kind === 'postgres'
      ? tables.filter((t) => 'schema' in t && t.schema === source.schema)
      : tables;
  const selected = relations.find((t) => t.name === source.table);
  const columns =
    selected?.columns.map((c) => c.name) ??
    (source.kind === 'duckdb' ? source.columns : undefined) ??
    [];
  const loading = session.results.get(tab.id)?.at(-1)?.loading;
  const busy = session.busy || loading;
  const { past, future } = history;
  const count = history.preview ?? steps.length;
  const full = generate({ source, steps }, columns);
  const generated =
    count === steps.length ? full : generate({ source, steps: steps.slice(0, count) }, columns);
  // После возобновления список таблиц пуст. Доступ к сохранённому результату проверит сервер.
  const missing = source.kind === 'duckdb' && !selected && (!session.active || !!draft || !query);
  function save(
    next: BuilderQuery,
    changes: BuilderHistory = { past: saved ? [...past, saved] : [], future: [] },
  ) {
    session.forgetInputs(tab.id);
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
    remember({ ...changes, kind, edits: finishEdit(clean, edits) });
    setRaw(undefined);
  }
  function revise(index: number, value?: Operation) {
    const next = steps.slice();
    // Изменение состава колонок может снять маску с последующих фильтров.
    const kind = steps[index]?.kind;
    if (kind === 'join' || kind === 'columns' || kind === 'group')
      next.splice(index + 1, next.length, ...saved!.steps.slice(index + 1));
    if (value) next[index] = value;
    else next.splice(index, 1);
    save({ source, steps: next });
  }
  function preview(index: number) {
    const result = generate({ source, steps: steps.slice(0, index) }, columns);
    remember({ ...history, preview: index });
    if ('error' in result) {
      session.clear(tab.id);
      return;
    }
    void session.run(
      tab,
      [
        {
          ...result,
          kind: source.kind,
          connection: source.kind === 'postgres' ? source.connection : undefined,
          exploration_id: explorationId(tab),
        },
      ],
      { preview: index },
    );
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
        <EditFields
          className={css.fields}
          focus={history.sourceFocus}
          remember={(sourceFocus) => remember({ ...history, sourceFocus })}
        >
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
          {source.kind === 'postgres' && (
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
            </>
          )}
          {tableFields(source, relations, setDraft)}
        </EditFields>
        {source.kind === 'duckdb' && !table && <p>Сначала прочитайте таблицу или выполните SQL.</p>}
        <div className={css.bar}>
          <button
            disabled={busy || missing || 'error' in check}
            onClick={() =>
              save({
                source: source.kind === 'duckdb' ? { ...source, columns } : source,
                steps: saved?.steps ?? [],
              })
            }
          >
            Применить источник
          </button>
          {(query || draft) && <button onClick={() => setDraft(undefined)}>Отменить правку</button>}
          {draft && <span role="status">Шаг не применён</span>}
        </div>
      </div>
    );
  }
  const previous = editing ? steps.slice(0, editing.index) : [];
  const inputs = outputColumns(columns, previous);
  const active = value && generate({ source, steps: [value] }, inputs, previous);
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
              disabled={busy || (i === 0 ? !!editing : editing?.index === i - 1)}
              aria-label={i ? 'Изменить шаг ' + i : 'Изменить источник'}
              onClick={() => {
                if (!i) return setDraft(source);
                const pending = edits.find((edit) => edit.index === i - 1);
                let value = pending?.value ?? steps[i - 1]!;
                if (
                  value.kind === 'join' &&
                  (value.source.kind !== source.kind ||
                    (value.source.kind === 'postgres' && value.source.connection !== connection))
                )
                  value = {
                    ...value,
                    source:
                      source.kind === 'duckdb'
                        ? { kind: 'duckdb', table: '' }
                        : { ...source, table: '' },
                  };
                edit(i - 1, value);
              }}
            >
              Изменить
            </button>
            {i > 0 && edits.some((e) => e.index === i - 1 && e !== editing) && (
              <span>Шаг не применён</span>
            )}
            {i > 0 && (
              <button
                disabled={busy || !!editing}
                aria-label={'Удалить шаг ' + i}
                onClick={() => revise(i - 1)}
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
      {editing && value ? (
        <EditFields
          key={editing.index}
          className={css.sql}
          focus={editing.focus}
          remember={(focus) =>
            remember({ ...history, edits: [{ ...editing, focus }, ...edits.slice(1)] })
          }
        >
          <h3>
            {operationNames[value.kind]} · шаг {editing.index + 1}
          </h3>
          <OperationFields
            columns={inputs}
            tables={tables}
            sensitive={(column) => isSensitiveColumn(query, editing.index, column)}
            value={value}
            onChange={(value) => edit(editing.index, value)}
          />
          {active && 'error' in active && <p role="alert">{active.error}</p>}
          <div className={css.bar}>
            <button
              disabled={!!active && 'error' in active}
              onClick={() => revise(editing.index, value)}
            >
              Применить шаг
            </button>
            <button
              onClick={() => {
                setRaw(undefined);
                remember({ ...history, edits: finishEdit(query, edits) });
              }}
            >
              Отменить правку
            </button>
            <span role="status">Шаг не применён</span>
            {editing.index !== steps.length && edits.some((e) => e.index === steps.length) && (
              <button
                onClick={() => {
                  setRaw(undefined);
                  remember({ ...history, edits: editStep(query, edits, steps.length) });
                }}
              >
                Продолжить новый шаг
              </button>
            )}
          </div>
        </EditFields>
      ) : (
        <div className={css.fields}>
          <label>
            Новый шаг
            <select
              value={kind}
              onChange={(e) => remember({ ...history, kind: e.target.value as Operation['kind'] })}
            >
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
              edit(steps.length, newOperation(kind, outputColumns(columns, steps), source))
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
        {(['sql', 'pipeline'] as const).map((mode) => (
          <button
            key={mode}
            disabled={busy || !!editing || 'error' in full}
            onClick={() => {
              if (!('error' in full))
                convert(mode, {
                  ...full,
                  kind: source.kind,
                  connection: source.kind === 'postgres' ? connection : undefined,
                });
            }}
          >
            {mode === 'sql' ? 'Открыть в SQL' : 'Открыть в пайплайне'}
          </button>
        ))}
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
