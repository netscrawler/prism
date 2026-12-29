import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ArrowDown, ArrowUp, ArrowUpDown, TriangleAlert } from 'lucide-react';
import { useBeforeSessionCheck, useSessionState } from '../../../entities/session';
import { instant, parameterTypes, resolveValues } from '../../../features/report-parameters';
import type { DatasetColumn, DatasetSource } from '../../../shared/api';
import { useDatasetSource } from '../../../features/dataset-source';
import { useLocation } from 'react-router';
import { Failure } from '../../../shared/ui/Failure';
import styles from '../../../shared/ui/Resource.module.css';
import { readRows, type Selection } from '../api/data';
import css from './Data.module.css';

export function Data({ id }: { id: string }) {
  const source = useDatasetSource(id);
  if (source.error) return <Failure error={source.error} retry={() => source.refetch()} />;
  if (!source.data || source.isFetching) return <p role="status">Загружаем таблицы…</p>;
  if (!source.data.tables.length) return <p>Нет опубликованных таблиц.</p>;
  return <Query key={id + ':' + source.data.version} id={id} source={source.data} />;
}

function Query({ id, source }: { id: string; source: DatasetSource }) {
  const query = useMutation({ mutationFn: readRows, retry: false, gcTime: 0 });
  return (
    <>
      <QueryForm
        id={id}
        source={source}
        action="Показать данные"
        pending={query.isPending}
        reset={query.reset}
        submit={query.mutate}
      />
      {query.isPending && <p role="status">Загружаем данные…</p>}
      {query.error && <Failure error={query.error} />}
      {query.data && <Rows result={query.data} />}
    </>
  );
}

export function QueryForm({
  id,
  source,
  action,
  pending,
  reset,
  submit,
}: {
  id: string;
  source: DatasetSource;
  action: string;
  pending: boolean;
  reset: () => void;
  submit: (selection: Selection) => void;
}) {
  const { version } = useSessionState();
  const client = useQueryClient();
  const entry = ['dataset-query-input', version, id, source.version, useLocation().key];
  type Input = { table: string; values: Record<string, string | undefined> };
  const [saved] = useState(() => client.getQueryData<Input>(entry));
  const [table, setTable] = useState(saved?.table ?? source.tables[0]!);
  const fields = source.parameters.map((f) => ({
    ...f,
    has_options: false,
    required: f.required && !f.has_default,
  }));
  const [values, setValues] = useState<Input['values']>(
    () => saved?.values ?? Object.fromEntries(fields.map((f) => [f.name, undefined])),
  );
  useBeforeSessionCheck(() => client.setQueryData(entry, { table, values }));
  const { params, errors } = resolveValues(fields, values);
  return (
    <form
      className={styles.filters}
      onSubmit={(event) => {
        event.preventDefault();
        if (params && !pending) submit({ id, version: source.version, table, params });
      }}
    >
      <label>
        Таблица
        <select
          value={table}
          onChange={(event) => {
            reset();
            setTable(event.target.value);
          }}
        >
          {source.tables.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </select>
      </label>
      {fields.map((f) => {
        const error = values[f.name] !== undefined && errors[f.name];
        const input = {
          value: values[f.name] ?? '',
          required: f.required,
          'aria-invalid': Boolean(error),
          onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => {
            reset();
            setValues({ ...values, [f.name]: event.target.value || undefined });
          },
        };
        return (
          <label key={f.name}>
            {f.name} · {parameterTypes[f.type]}
            {f.required && ' *'}
            {f.has_default && ' (есть умолчание)'}
            {f.type === 'boolean' ? (
              <select {...input}>
                <option value="">{f.has_default ? 'По умолчанию' : 'Не задано'}</option>
                <option value="true">Да</option>
                <option value="false">Нет</option>
              </select>
            ) : (
              <input
                {...input}
                type={f.type === 'date' ? 'date' : 'text'}
                placeholder={f.has_default ? 'По умолчанию' : undefined}
              />
            )}
            {error && <small role="alert">{error}</small>}
          </label>
        );
      })}
      <button className={styles.create} disabled={!params || pending}>
        {action}
      </button>
    </form>
  );
}

type Result = Awaited<ReturnType<typeof readRows>>;
type Cell = Result['rows'][number][number];
function display(value: Cell) {
  if (value === null) return 'NULL';
  return typeof value === 'boolean' ? (value ? 'Да' : 'Нет') : String(value);
}

function compare(type: DatasetColumn['type'], a: Cell, b: Cell) {
  if (a === b) return 0;
  if (a === null || b === null) return a === null ? 1 : -1;
  if (type === 'integer' || type === 'duration') return Number(BigInt(a) - BigInt(b));
  if (type === 'number') return Number(a) - Number(b);
  if (type === 'datetime') return Number(instant(String(a)) - instant(String(b)));
  return display(a).localeCompare(display(b), 'ru');
}

function Rows({ result: { table, columns, rows, warning } }: { result: Result }) {
  const [filter, setFilter] = useState('');
  const [sort, setSort] = useState<{ index: number; desc: boolean }>();
  const [limit, setLimit] = useState(100);
  const search = filter.toLowerCase();
  const visible = search
    ? rows.filter((row) => row.some((value) => display(value).toLowerCase().includes(search)))
    : rows.slice();
  const alignment = columns.map(({ type }) =>
    ['integer', 'duration', 'number'].includes(type) ? css.numeric : undefined,
  );
  if (sort) {
    const { index, desc } = sort;
    visible.sort((a, b) => compare(columns[index]!.type, a[index]!, b[index]!) * (desc ? -1 : 1));
  }
  return (
    <>
      {warning && (
        <p className={css.warning} role="status">
          <TriangleAlert size={15} aria-hidden /> {warning}
        </p>
      )}
      {rows.length ? (
        <div className={styles.filters}>
          <label>
            Фильтр по строкам
            <input
              type="search"
              value={filter}
              onChange={(event) => {
                setFilter(event.target.value);
                setLimit(100);
              }}
            />
          </label>
          <span>
            Строк {visible.length} из {rows.length}
          </span>
        </div>
      ) : (
        <p role="status">В таблице нет строк.</p>
      )}
      <div className={css.scroll}>
        <table aria-label={table}>
          <thead>
            <tr>
              {columns.map(({ name }, index) => {
                const active = sort?.index === index;
                const Icon = active ? (sort.desc ? ArrowDown : ArrowUp) : ArrowUpDown;
                return (
                  <th
                    scope="col"
                    className={alignment[index]}
                    key={name}
                    aria-sort={active ? (sort.desc ? 'descending' : 'ascending') : undefined}
                  >
                    <button
                      type="button"
                      onClick={() => setSort({ index, desc: active && !sort.desc })}
                    >
                      {name} <Icon size={13} aria-hidden />
                    </button>
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody>
            {visible.slice(0, limit).map((row, i) => (
              <tr key={i}>
                {row.map((v, j) => (
                  <td key={j} className={alignment[j]}>
                    {display(v)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {!!rows.length && !visible.length && <p role="status">Нет совпадений.</p>}
      {visible.length > limit && (
        <button onClick={() => setLimit(limit + 100)}>Показать ещё</button>
      )}
    </>
  );
}
