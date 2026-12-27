import { useLayoutEffect, useRef, useState } from 'react';
import {
  apiError,
  trialLua,
  type LuaRecordWritable,
  type TrialLuaData,
  type TrialLuaResponse,
} from '../../api';
import { CommandError } from '../CommandError';
import styles from './Code.module.css';

type Input = { name: string; rows: string };

function record(value: unknown): value is LuaRecordWritable {
  return (
    !!value &&
    typeof value === 'object' &&
    !Array.isArray(value) &&
    Object.entries(value).every(
      ([key, v]) =>
        key.trim() &&
        (v === null || typeof v === 'string' || typeof v === 'boolean' || Number.isFinite(v)),
    )
  );
}

function parse(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return undefined;
  }
}

function request(code: string, tables: Input[], parameters: string) {
  const sources: string[] = [];
  const inputs: TrialLuaData['body']['inputs'] = Object.create(null);
  for (const [i, table] of tables.entries()) {
    const name = table.name.trim();
    if (!name) return 'Укажите имя таблицы ' + (i + 1) + '.';
    if (Object.hasOwn(inputs, name)) return 'Имя таблицы ' + (i + 1) + ' повторяется.';
    const rows = parse(table.rows);
    if (!Array.isArray(rows) || !rows.every(record))
      return 'Таблица ' + (i + 1) + '. Введите массив объектов JSON без вложенных значений.';
    inputs[name] = rows;
    sources.push(JSON.stringify(name) + ':' + table.rows);
  }
  const params = parse(parameters);
  if (!record(params)) return 'Параметры должны быть объектом JSON без вложенных значений.';
  // Передаём исходный JSON, чтобы сохранить точность чисел и проверку дублей на сервере.
  return {
    body: { code, inputs, params },
    bodySerializer: () =>
      `{"code":${JSON.stringify(code)},"inputs":{${sources.join(',')}},"params":${parameters}}`,
  };
}

type TrialInput = {
  tables: Input[];
  params: string;
};

export type TrialDraft = [TrialInput, (value: TrialInput) => void];
export const emptyTrial: TrialInput = { tables: [], params: '{}' };

export function LuaTrial({ code, draft }: { code: string; draft?: TrialDraft }) {
  const local = useState(emptyTrial);
  const [{ tables, params }, setDraft] = draft ?? local;
  function setTables(tables: Input[]) {
    setDraft({ tables, params });
  }
  const controller = useRef<AbortController | null>(null);
  const output = useRef<HTMLDivElement>(null);
  const [pending, setPending] = useState(false);
  const [result, setResult] = useState<TrialLuaResponse | ReturnType<typeof apiError>>();
  useLayoutEffect(() => {
    setResult(undefined);
    setPending(false);
    return () => controller.current?.abort();
  }, [code, tables, params]);

  useLayoutEffect(() => {
    output.current?.scrollIntoView({ block: 'nearest' });
  }, [result]);

  async function run() {
    const options = request(code, tables, params);
    if (typeof options === 'string') {
      setResult({ diagnostic: { message: options } });
      return;
    }
    const current = new AbortController();
    controller.current = current;
    setResult(undefined);
    setPending(true);
    const response = await trialLua({ ...options, signal: current.signal }).catch(() => undefined);
    if (current.signal.aborted) return;
    setPending(false);
    if (response?.data) {
      setResult(response.data);
      return;
    }
    const failure = apiError(response ?? { error: undefined });
    if (failure.status === 422)
      failure.message =
        'Используйте строки, числа, true, false или null. Допускается до 10 000 ячеек, включая пропуски и параметры.';
    if (failure.status === 413)
      failure.message =
        'Уменьшите код или входные данные. Размер запроса ограничен 256 КиБ и настройками HTTP.';
    setResult(failure);
  }

  return (
    <section className={styles.trial} aria-label="Проба Lua" onChange={(e) => e.stopPropagation()}>
      {tables.map((table, i) => {
        function change(patch: Partial<Input>) {
          setTables(tables.map((item, j) => (i === j ? { ...item, ...patch } : item)));
        }
        return (
          <div key={i} className={styles.trialRow}>
            <label>
              Имя таблицы {i + 1}
              <input
                value={table.name}
                autoComplete="off"
                placeholder="sales"
                onKeyDown={(e) => {
                  if (e.key === 'Enter') e.preventDefault();
                }}
                onChange={(e) => change({ name: e.target.value })}
              />
            </label>
            <label>
              Записи {i + 1} (JSON)
              <textarea
                spellCheck={false}
                rows={2}
                placeholder={'[{"amount":7}]'}
                value={table.rows}
                onChange={(e) => change({ rows: e.target.value })}
              />
            </label>
            <button
              type="button"
              aria-label={'Удалить входную таблицу ' + (i + 1)}
              onClick={() => setTables(tables.filter((_, j) => j !== i))}
            >
              Удалить
            </button>
          </div>
        );
      })}
      <div className={styles.trialRow}>
        <button type="button" onClick={() => setTables([...tables, { name: '', rows: '[]' }])}>
          Добавить входную таблицу
        </button>
        <label>
          Параметры (JSON)
          <textarea
            spellCheck={false}
            rows={2}
            value={params}
            onChange={(e) => setDraft({ tables, params: e.target.value })}
          />
        </label>
        {pending ? (
          <button
            type="button"
            onClick={() => {
              controller.current?.abort();
              setPending(false);
            }}
          >
            Отменить выполнение
          </button>
        ) : (
          <button className={styles.execute} type="button" onClick={run}>
            Выполнить скрипт
          </button>
        )}
      </div>
      {pending && <span role="status">Выполняем скрипт…</span>}
      {result && (
        <div ref={output} className={styles.output}>
          <Result result={result} />
        </div>
      )}
    </section>
  );
}

function Result({ result }: { result: TrialLuaResponse | ReturnType<typeof apiError> }) {
  if ('diagnostic' in result) {
    const { line, message } = result.diagnostic;
    return (
      <div role="alert">
        {line && 'Строка ' + line + ': '}
        {message}
      </div>
    );
  }
  if (!('outputs' in result)) return <CommandError failure={result} />;
  return (
    <div role="status">
      {Object.keys(result.outputs).length === 0 && 'Нет выходных таблиц.'}
      {Object.entries(result.outputs).map(([name, { columns, rows }]) => (
        <table key={name}>
          <caption>
            {name} · Строк: {rows.length}
          </caption>
          <thead>
            <tr>
              {columns.map((column) => (
                <th key={column.name}>
                  {column.name} · {column.type}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row, i) => (
              <tr key={i}>
                {row.map((cell, j) => (
                  <td key={j}>{String(cell)}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      ))}
    </div>
  );
}
