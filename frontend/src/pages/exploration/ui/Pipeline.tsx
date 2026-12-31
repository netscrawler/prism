import { useRef, useState } from 'react';
import { sensitive } from '../model/library';
import {
  parameterValue,
  pipelineBatch,
  readPipeline,
  replacePipeline,
  statements,
  type Node,
  type Tab,
} from '../model/pipeline';
import type { useExecution } from '../model/session';
import { nextId, selection } from '../model/tabs';
import css from './Exploration.module.css';

type Snapshot = { steps: Node[]; index: number };
export type PipelineHistory = { past: Snapshot[]; future: Snapshot[]; index: number };
type Props = {
  tab: Tab;
  session: ReturnType<typeof useExecution>;
  replace: (tab: Tab) => void;
  history?: PipelineHistory;
  remember: (history: PipelineHistory) => void;
};

export function Pipeline({
  tab,
  session,
  replace,
  history = { past: [], future: [], index: 0 },
  remember,
}: Props) {
  const [secrets, setSecrets] = useState<Record<string, string>>({});
  const [error, setError] = useState('');
  const typing = useRef(false);
  const pipeline = readPipeline(tab);
  if (!pipeline)
    return (
      <p role="alert">
        Не удалось прочитать шаги пайплайна. Проверьте запросы и связи в черновике.
      </p>
    );
  const steps = pipeline;
  const { past, future, index } = history;
  const snapshot = { steps, index };
  const step = steps[index];
  const query = step?.query;
  const postgres = step?.execution === 'source';
  const loading = session.results.get(tab.id)?.at(-1)?.loading;
  const busy = loading || session.busy;
  const referenced =
    tab.views?.some((v) => v.step === step?.id) ||
    tab.steps?.some((s) => s.mode !== 'pipeline' && step && s.inputs?.includes(step.id));

  function resetSecrets() {
    session.forgetInputs(tab.id);
    setSecrets({});
  }
  function save(next: Snapshot, undo = [...past, snapshot], redo: Snapshot[] = []) {
    if (steps.length !== next.steps.length) session.clear(tab.id);
    setError('');
    replace(replacePipeline(tab, next.steps));
    remember({ past: undo, future: redo, index: next.index });
  }
  function change(node: Node, text = false) {
    const changed = steps.slice();
    changed[index] = node;
    save({ steps: changed, index }, text && typing.current ? past : [...past, snapshot]);
    typing.current = text;
  }
  function add() {
    const previous = steps.at(-1);
    const table = session.tables.at(-1);
    const local = previous || table;
    const node: Node = {
      id: nextId(tab.steps ?? [], 'pipeline'),
      mode: 'pipeline',
      execution: local ? 'duckdb' : 'source',
      inputs: previous ? [previous.id] : undefined,
      query: {
        sql: previous
          ? 'SELECT * FROM input'
          : table
            ? 'SELECT * FROM "' + table.name.replaceAll('"', '""') + '"'
            : '',
        connection: local ? undefined : selection(tab).connection,
        params: {},
      },
    };
    save({ steps: [...steps, node], index: steps.length });
  }
  function remove() {
    const remaining = steps.filter((s) => s !== step);
    const next = remaining[index];
    if (next)
      remaining[index] = index
        ? { ...next, inputs: [remaining[index - 1]!.id] }
        : { ...next, inputs: undefined, query: { ...next.query, needsSource: true } };
    resetSecrets();
    save({ steps: remaining, index: Math.max(0, Math.min(index, remaining.length - 1)) });
  }
  function run(count: number) {
    try {
      const batch = pipelineBatch(tab, steps.slice(0, count), secrets);
      setError('');
      remember({ ...history, index: count - 1 });
      void session.run(tab, batch);
    } catch (e) {
      session.clear(tab.id);
      setError(e instanceof Error ? e.message : 'Проверьте шаги пайплайна.');
    }
  }
  return (
    <div
      className={css.sql}
      onBlur={() => {
        typing.current = false;
      }}
    >
      <div className={css.bar}>
        <button disabled={busy} onClick={add}>
          Добавить шаг
        </button>
        {step && (
          <button disabled={busy || referenced} onClick={remove}>
            Удалить шаг
          </button>
        )}
        <button
          disabled={busy || !past.length}
          onClick={() => {
            resetSecrets();
            save(past.at(-1)!, past.slice(0, -1), [snapshot, ...future]);
          }}
        >
          Отменить
        </button>
        <button
          disabled={busy || !future.length}
          onClick={() => {
            resetSecrets();
            save(future[0]!, [...past, snapshot], future.slice(1));
          }}
        >
          Повторить
        </button>
      </div>
      {!step && <p>Добавьте первый запрос к PostgreSQL или таблицам DuckDB.</p>}
      <ol className={css.chain}>
        {steps.map((s, i) => (
          <li key={s.id}>
            <button aria-pressed={i === index} onClick={() => remember({ ...history, index: i })}>
              Шаг {i + 1} · {s.execution === 'source' ? 'PostgreSQL' : 'DuckDB'}
            </button>
          </li>
        ))}
      </ol>
      {step && query && (
        <>
          {index === 0 ? (
            <div className={css.fields}>
              <label>
                Место выполнения
                <select
                  disabled={busy}
                  value={postgres ? 'postgres' : 'duckdb'}
                  onChange={(e) => {
                    resetSecrets();
                    const source = e.target.value === 'postgres';
                    change({
                      ...step,
                      execution: source ? 'source' : 'duckdb',
                      query: {
                        ...query,
                        connection: source ? selection(tab).connection : undefined,
                      },
                    });
                  }}
                >
                  <option value="postgres">PostgreSQL</option>
                  <option value="duckdb">DuckDB</option>
                </select>
              </label>
              {postgres && (
                <label>
                  Подключение
                  <input
                    disabled={busy}
                    value={query.connection ?? ''}
                    onChange={(e) => {
                      resetSecrets();
                      change({ ...step, query: { ...query, connection: e.target.value } }, true);
                    }}
                  />
                </label>
              )}
            </div>
          ) : (
            <p>
              Таблица <code>input</code> содержит результат шага {index}.
            </p>
          )}
          {query.needsSource && !error && (
            <p role="alert">Предыдущий шаг удалён. Укажите в SQL новый источник вместо input.</p>
          )}
          <div className={css.fields}>
            <label>
              SQL шага
              <textarea
                rows={5}
                spellCheck={false}
                disabled={busy}
                value={query.sql}
                onChange={(e) =>
                  change(
                    {
                      ...step,
                      query: {
                        ...query,
                        ...(query.needsSource && { needsSource: false }),
                        sql: e.target.value,
                      },
                    },
                    true,
                  )
                }
              />
            </label>
          </div>
          <div className={css.fields}>
            {statements(step)[0]?.names.map((name) => {
              const secret = sensitive.test(name);
              const key = step.id + ':' + name;
              return (
                <label key={key}>
                  {postgres ? '@' : '$'}
                  {name}
                  <input
                    disabled={busy}
                    type={secret ? 'password' : 'text'}
                    autoComplete={secret ? 'new-password' : 'off'}
                    value={parameterValue(step, name, secrets)}
                    onChange={(e) => {
                      if (secret) {
                        session.forgetInputs(tab.id);
                        setError('');
                        setSecrets({ ...secrets, [key]: e.target.value });
                      } else
                        change(
                          {
                            ...step,
                            query: {
                              ...query,
                              params: { ...query.params, [name]: e.target.value },
                            },
                          },
                          true,
                        );
                    }}
                  />
                  {secret && <small>Введите перед запуском. Значение не сохраняется.</small>}
                </label>
              );
            })}
          </div>
          <div className={css.bar}>
            {loading ? (
              <button onClick={() => session.cancel(tab.id)}>Остановить</button>
            ) : (
              <>
                <button disabled={busy} className={css.execute} onClick={() => run(steps.length)}>
                  Выполнить пайплайн
                </button>
                {index < steps.length - 1 && (
                  <button disabled={busy} onClick={() => run(index + 1)}>
                    Выполнить до шага
                  </button>
                )}
              </>
            )}
          </div>
        </>
      )}
      {error && <p role="alert">{error}</p>}
    </div>
  );
}
