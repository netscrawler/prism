import { useState } from 'react';
import { useDebouncedValue } from '@mantine/hooks';
import { Code } from '../../../shared/ui/code-editor/Code';
import type { ExplorationDsl, ExplorationSqlEntry } from '../../../shared/api';
import { useCatalog } from '../api/useCatalog';
import { nextId, selection } from '../model/tabs';
import { splitSQL, formatSQL, suggestSQL, type Dialect } from '../model/sql';
import type { useExecution } from '../model/session';
import { explorationId, sensitive } from '../model/library';
import { Library } from './Library';
import css from './Exploration.module.css';

type Tab = ExplorationDsl['tabs'][number];

export function Sql({
  tab,
  account,
  session,
  replace,
  edit,
  open,
}: {
  tab: Tab;
  account: string;
  session: ReturnType<typeof useExecution>;
  replace: (tab: Tab) => void;
  open: (entry: ExplorationSqlEntry) => void;
  edit: (fields: { connection: string }) => void;
}) {
  const steps = tab.steps ?? [];
  const current = steps.find((s) => s.id === tab.state?.sqlStep && s.mode === 'sql');
  const text = typeof current?.query === 'string' ? current.query : '';
  const dialect: Dialect = current?.execution === 'duckdb' ? 'duckdb' : 'postgres';
  const postgres = dialect === 'postgres';
  const { connection } = selection(tab);
  const [delayed] = useDebouncedValue(connection, 300);
  const catalog = useCatalog(
    account,
    connection,
    postgres && !!connection.trim() && connection === delayed,
  );
  const objects = !catalog.error && !catalog.isFetching ? catalog.data?.objects : undefined;
  const tables = postgres ? (objects ?? []) : session.tables;
  const loading = session.results.get(tab.id)?.at(-1)?.loading;
  const statements = splitSQL(text, dialect);
  const names = new Set(statements.flatMap((s) => s.names));
  const target = JSON.stringify([account, dialect, connection]);
  const [privateFields, setPrivateFields] = useState<{
    target: string;
    values: Record<string, string>;
  }>({ target, values: {} });
  if (privateFields.target !== target) setPrivateFields({ target, values: {} });
  const params = tab.state?.sqlParams;
  const values = params && typeof params === 'object' ? params : {};
  function value(name: string) {
    if (sensitive.test(name)) return privateFields.values[name] ?? '';
    const val = Reflect.get(values, name);
    return typeof val === 'string' ? val : '';
  }
  function change(query: string, execution: Dialect) {
    if (execution !== dialect) session.forgetInputs(tab.id);
    const source = tab.sources?.find((item) => item.kind === 'postgres');
    const step: (typeof steps)[number] = {
      id: current?.id ?? nextId(steps, 'sql'),
      mode: 'sql',
      execution: execution === 'postgres' ? 'source' : 'duckdb',
      sources: execution === 'postgres' && source ? [source.id] : undefined,
      query,
    };
    replace({
      ...tab,
      state: { ...tab.state, sqlStep: step.id },
      steps: current ? steps.map((item) => (item === current ? step : item)) : [...steps, step],
    });
  }
  const [missing, setMissing] = useState('');
  function run(query: string) {
    const batch = splitSQL(query, dialect);
    if (!batch.length) return;
    const required = batch
      .flatMap((s) => s.names)
      .find((name) => sensitive.test(name) && !value(name));
    setMissing(required ?? '');
    if (required) {
      session.clear(tab.id);
      return;
    }
    void session.run(
      tab,
      batch.map(({ sql, names }) => ({
        exploration_id: explorationId(tab),
        kind: dialect,
        connection: postgres ? connection : undefined,
        sql,
        params: Object.fromEntries(names.map((name) => [name, value(name)])),
      })),
      { selection: query !== text },
    );
  }
  return (
    <div className={css.sql}>
      <div className={css.fields}>
        <label>
          Место выполнения
          <select
            value={dialect}
            disabled={loading}
            onChange={(e) => change(text, e.target.value as Dialect)}
          >
            <option value="postgres">PostgreSQL</option>
            <option value="duckdb">DuckDB</option>
          </select>
        </label>
        {postgres && (
          <label>
            Подключение
            <input value={connection} onChange={(e) => edit({ connection: e.target.value })} />
          </label>
        )}
      </div>
      <Code
        language="sql"
        label="SQL-запрос"
        hints={[]}
        value={text}
        readOnly={false}
        onChange={(query) => change(query, dialect)}
        description={
          'Ctrl+Enter выполняет выделение или весь текст. Параметр — ' +
          (postgres ? '@name' : '$name') +
          '.'
        }
        sql={{
          dialect,
          format: formatSQL,
          library: (selected, insert) => (
            <Library
              account={account}
              selected={selected}
              insert={insert}
              open={open}
              query={{
                kind: dialect,
                sql: text,
                connection: postgres ? connection : undefined,
                params: Object.fromEntries(
                  [...names]
                    .filter((name) => !sensitive.test(name))
                    .map((name) => [name, value(name)]),
                ),
              }}
            />
          ),
          run:
            session.busy || loading || !statements.length || (postgres && !connection.trim())
              ? undefined
              : run,
          cancel: loading ? () => session.cancel(tab.id) : undefined,
        }}
        local={{
          key: JSON.stringify([dialect, connection, postgres ? !!objects : tables.length]),
          suggest: (query, cursor) => suggestSQL(query, cursor, dialect, tables),
        }}
      />
      {missing && names.has(missing) && !value(missing) && (
        <p role="alert">Введите значение параметра {missing}.</p>
      )}
      {names.size > 0 && (
        <div className={css.fields}>
          {Array.from(names, (name) => (
            <label key={name}>
              {postgres ? '@' : '$'}
              {name}
              <input
                type={sensitive.test(name) ? 'password' : 'text'}
                autoComplete={sensitive.test(name) ? 'new-password' : 'off'}
                value={value(name)}
                onChange={(e) => {
                  if (sensitive.test(name)) {
                    session.forgetInputs(tab.id);
                    setPrivateFields({
                      target,
                      values: { ...privateFields.values, [name]: e.target.value },
                    });
                  } else
                    replace({
                      ...tab,
                      state: { ...tab.state, sqlParams: { ...values, [name]: e.target.value } },
                    });
                }}
              />
              {sensitive.test(name) && (
                <small>Введите перед запуском. Значение не сохраняется.</small>
              )}
            </label>
          ))}
        </div>
      )}
    </div>
  );
}
