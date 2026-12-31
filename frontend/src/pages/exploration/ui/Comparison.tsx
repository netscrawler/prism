import { useMemo, useState, type ReactNode } from 'react';
import {
  getExplorationResult,
  readError,
  type GetExplorationResultResponse as Snapshot,
} from '../../../shared/api';
import { useSourceQuery } from '../../../shared/api/useSourceQuery';
import { download } from '../../../shared/download';
import { Visualization } from '../../../shared/ui/Visualization';
import { exportSuffix, resultSummary } from '../model/completeness';
import { comparison, type Difference as MetricDifference } from '../model/comparison';
import { preserveNumber, formatDecimal } from '../model/numbers';
import css from './Result.module.css';

async function snapshot(id: string, signal: AbortSignal) {
  const result = await getExplorationResult({
    path: { execution_id: id },
    signal,
    parseAs: 'stream',
  });
  if (!result.response?.ok) throw readError(result);
  return JSON.parse(await result.response.text(), preserveNumber) as Snapshot;
}

export function Comparison({
  account,
  base,
  target,
}: {
  account: string;
  base: string;
  target: string;
}) {
  const query = useSourceQuery(
    ['exploration', account, 'history', 'comparison', base, target],
    true,
    (signal) => Promise.all([snapshot(base, signal), snapshot(target, signal)]),
  );
  if (query.isFetching) return <p role="status">Загружаем снимки…</p>;
  if (query.error || !query.data)
    return (
      <p role="alert">
        Не удалось прочитать оба снимка. Проверьте доступ и срок хранения.{' '}
        <button onClick={() => query.refetch()}>Повторить</button>
      </p>
    );
  return <Difference key={base + target} base={base} target={target} data={query.data} />;
}

const changes = { added: 'Добавлена', removed: 'Удалена', changed: 'Изменена' };
const number = new Intl.NumberFormat('ru-RU', { maximumSignificantDigits: 16 });
const rounded = new Intl.NumberFormat('ru-RU', { maximumSignificantDigits: 6 });

function amount(value: number | string | null) {
  if (value === null) return '—';
  const raw = String(value);
  if (!/^[+-]?\d+(?:\.\d+)?$/.test(raw)) return raw;
  return formatDecimal(raw);
}

function difference({ delta, percent, approximate }: MetricDifference) {
  let change = '—';
  if (percent !== null)
    change = (approximate ? '≈ ' + rounded.format(percent) : number.format(percent)) + ' %';
  return (
    <>
      <td className={css.number}>{amount(delta)}</td>
      <td className={css.number}>{change}</td>
    </>
  );
}

function values(metric: string, record?: Record<string, unknown>) {
  if (!record) return '—';
  return Object.entries(record).map(([name, value]) => (
    <div key={name}>
      {name} ={' '}
      {name === metric && value != null
        ? amount(typeof value === 'string' ? value : JSON.stringify(value))
        : JSON.stringify(value)}
    </div>
  ));
}

function Grid<T>({
  title,
  columns,
  items,
  row,
  plot,
}: {
  title: string;
  columns: string[];
  items: T[];
  row: (item: T) => ReactNode;
  plot?: (page: T[]) => ReactNode;
}) {
  const [start, setStart] = useState(0);
  const page = items.slice(start, start + 100);
  return (
    <>
      <div className={css.tools}>
        <strong>
          {title} · {items.length}
        </strong>
        {items.length > 100 && (
          <>
            <button disabled={!start} onClick={() => setStart(start - 100)}>
              Назад
            </button>
            {start + 1}–{start + page.length}
            <button disabled={start + 100 >= items.length} onClick={() => setStart(start + 100)}>
              Далее
            </button>
          </>
        )}
      </div>
      {plot?.(page)}
      <div
        className={css.scroll + ' ' + css.comparisonGrid}
        tabIndex={0}
        role="region"
        aria-label={title}
      >
        <table aria-label={title}>
          <thead>
            <tr>
              {columns.map((name) => (
                <th key={name}>{name}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {page.map((item, i) => (
              <tr key={i}>{row(item)}</tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}

function Difference({
  base,
  target,
  data,
}: {
  base: string;
  target: string;
  data: [Snapshot, Snapshot];
}) {
  const model = useMemo(() => comparison(...data), [data]);
  const [keys, setKeys] = useState<string[]>([]);
  const [metric, setMetric] = useState(model.metrics[0] ?? '');
  const [date, setDate] = useState('');
  const { schema, common, metrics, dates } = model;
  const [sum, setSum] = useState(false);
  const { error, rows, conflicts } = useMemo(
    () => model.compare(keys, metric, sum),
    [model, keys, metric, sum],
  );
  function changeKeys(next: string[]) {
    setSum(false);
    setKeys(next);
  }
  const periods = useMemo(
    () => (date && metric ? model.periods(date, metric) : []),
    [model, date, metric],
  );
  function save() {
    const json = JSON.stringify({
      base,
      target,
      keys,
      metric,
      date,
      schema,
      rows,
      error,
      periods,
      aggregation: sum ? 'sum' : undefined,
    });
    download(
      new Blob([json], { type: 'application/json' }),
      'comparison' + exportSuffix(...data) + '.json',
    );
  }
  return (
    <section aria-label="Сравнение выполнений" className={css.panel}>
      <p>
        База · {resultSummary(data[0])}
        <br />
        Сравнение · {resultSummary(data[1])}
      </p>
      {schema.length ? (
        <Grid
          title="Различия схемы"
          columns={['Колонка', 'Тип в базе', 'Новый тип']}
          items={schema}
          row={(field) => (
            <>
              <td>{field.name}</td>
              <td>{field.before ?? '—'}</td>
              <td>{field.after ?? '—'}</td>
            </>
          )}
        />
      ) : (
        <p>Схемы совпадают.</p>
      )}
      <div className={css.charts}>
        <div className={css.tools}>
          {common.length > 0 && (
            <label>
              Добавить в ключ
              <select value="" onChange={(e) => changeKeys([...keys, e.target.value])}>
                <option value="" disabled>
                  Выберите колонку
                </option>
                {common.map((name) => (
                  <option value={name} disabled={keys.includes(name)} key={name}>
                    {name}
                  </option>
                ))}
              </select>
            </label>
          )}
          {metrics.length > 0 && (
            <label>
              Показатель
              <select
                value={metric}
                onChange={(e) => {
                  setSum(false);
                  setMetric(e.target.value);
                }}
              >
                {metrics.map((name) => (
                  <option value={name} key={name}>
                    {name}
                  </option>
                ))}
              </select>
            </label>
          )}
          {metrics.length > 0 && dates.length > 0 && (
            <label>
              Сравнить периоды
              <select value={date} onChange={(e) => setDate(e.target.value)}>
                <option value="">Без сравнения периодов</option>
                {dates.map((name) => (
                  <option value={name} key={name}>
                    {name}
                  </option>
                ))}
              </select>
            </label>
          )}
          <button onClick={save}>Скачать различия JSON</button>
        </div>
        {metric && (
          <p>
            {keys.includes(metric)
              ? '«' + metric + '» входит в ключ. Изменение'
              : 'Если добавить «' + metric + '» в ключ, изменение'}{' '}
            показателя выглядит как удаление и добавление строки.
          </p>
        )}
        {keys.length > 0 && (
          <div className={css.tools}>
            Ключ{' '}
            {keys.map((name) => (
              <button
                key={name}
                aria-label={'Убрать из ключа ' + name}
                onClick={() => changeKeys(keys.filter((k) => k !== name))}
              >
                {name} ×
              </button>
            ))}
          </div>
        )}
        {sum && (
          <div className={css.tools}>
            Сумма «{metric}» по ключу
            <button onClick={() => setSum(false)}>Сравнить отдельные строки</button>
          </div>
        )}
        {error ? (
          <>
            <p role="status">{error}</p>
            {conflicts && (
              <>
                {metric && !keys.includes(metric) && (
                  <div className={css.tools}>
                    <button onClick={() => setSum(true)}>Сравнить суммы по ключу</button>
                  </div>
                )}
                <Grid
                  key={JSON.stringify(keys)}
                  title="Повторяющиеся строки"
                  columns={['Снимок', 'Строка']}
                  items={conflicts}
                  row={({ side, record }) => (
                    <>
                      <td>{side === 'before' ? 'База' : 'Сравнение'}</td>
                      <td>{values(metric, record)}</td>
                    </>
                  )}
                />
              </>
            )}
          </>
        ) : !rows.length ? (
          <p>Различий в строках нет.</p>
        ) : (
          <Grid
            key={JSON.stringify(keys)}
            title="Различия строк"
            columns={['Строка', 'Ключ', 'Разница', 'Изменение', 'Было', 'Стало']}
            items={rows}
            row={(r) => (
              <>
                <td>{changes[r.kind]}</td>
                <td>{JSON.stringify(r.key)}</td>
                {difference(r)}
                <td>{values(metric, r.before)}</td>
                <td>{values(metric, r.after)}</td>
              </>
            )}
          />
        )}
        {date &&
          (periods.length ? (
            <>
              <p>
                Сумма «{metric}» по времени от начала каждого периода. Прочерк означает отсутствие
                значения или неопределённый процент.
              </p>
              <Grid
                key={JSON.stringify([date, metric])}
                title="Сравнение периодов"
                columns={['Дата базы', 'База', 'Новая дата', 'Сравнение', 'Разница', 'Изменение']}
                items={periods}
                plot={(page) => (
                  <Visualization
                    view={{
                      kind: 'combo',
                      series: (['before', 'after'] as const).map((side) => ({
                        label: side === 'before' ? 'База' : 'Сравнение',
                        as: 'line',
                        points: page.map((p, position) => {
                          const value = Number(p[side]);
                          return {
                            position,
                            x: '+' + number.format(p.offset / 3600000) + ' ч',
                            y: p[side] !== null && Number.isFinite(value) ? value : null,
                          };
                        }),
                      })),
                    }}
                  />
                )}
                row={(p) => (
                  <>
                    <td>{p.beforeDate ?? '—'}</td>
                    <td className={css.number}>{amount(p.before)}</td>
                    <td>{p.afterDate ?? '—'}</td>
                    <td className={css.number}>{amount(p.after)}</td>
                    {difference(p)}
                  </>
                )}
              />
            </>
          ) : (
            <p>Нет точек для сравнения.</p>
          ))}
      </div>
    </section>
  );
}
