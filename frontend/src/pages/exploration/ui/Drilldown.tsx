import { useMemo, useRef, useState, type ReactNode } from 'react';
import { pageParams, type ExecuteExplorationResponse as Table } from '../../../shared/api';
import { Paging } from '../../../shared/ui/Paging';
import { Visualization } from '../../../shared/ui/Visualization';
import { fields } from '../model/charts';
import { drilldown, type Level } from '../model/drilldown';
import css from './Result.module.css';

export type DrillState = { path: Level[]; metric: number; time: number; dimension: number };
type Props = {
  data: Table;
  initial?: DrillState;
  remember: (state: DrillState) => void;
  children: (records: Table) => ReactNode;
};

function label(value: Level['value']) {
  if (value === null) return 'NULL';
  if (typeof value === 'string' && (!value.trim() || value === 'NULL' || value.startsWith('«')))
    return '«' + value + '»';
  return String(value);
}

export function Drilldown({ data, initial, remember, children }: Props) {
  const { metrics, times } = useMemo(() => fields(data), [data]);
  const [state, set] = useState<DrillState>(
    () => initial ?? { path: [], metric: -1, time: times[0] ?? -1, dimension: -1 },
  );
  const { path, metric, time, dimension } = state;
  const dimensionField = useRef<HTMLSelectElement>(null);
  const [page, setPage] = useState(1);
  const { limit } = pageParams();
  const { rows, total, points, groups } = useMemo(
    () => drilldown(data, path, metric, time, dimension),
    [data, path, metric, time, dimension],
  );
  if (!data.rows.length) return <p role="status">В таблице нет строк.</p>;
  const name = (i: number) => data.columns[i]!.name;
  const measure = (i: number) => (i === -1 ? 'Количество строк' : '≈ Сумма · ' + name(i));
  function change(patch: Partial<DrillState>) {
    const next = { ...state, ...patch };
    if (patch.path) {
      dimensionField.current?.focus();
      dimensionField.current?.closest('.' + css.charts)?.scrollTo(0, 0);
    }
    set(next);
    remember(next);
    setPage(1);
  }
  function back(depth: number) {
    change({ path: path.slice(0, depth), dimension: path[depth]!.column });
  }
  return (
    <div className={css.charts} data-drilldown>
      {path.length > 0 && (
        <nav aria-label="Путь детализации" className={css.tools}>
          <button onClick={() => back(0)}>Все записи</button>
          {path.map(({ column, value }, i) => {
            const title = name(column) + ' · ' + label(value);
            return i === path.length - 1 ? (
              <strong key={column} aria-current="step">
                {title}
              </strong>
            ) : (
              <button key={column} onClick={() => back(i + 1)}>
                {title}
              </button>
            );
          })}
        </nav>
      )}
      <div className={css.tools}>
        <label>
          Показатель
          <select value={metric} onChange={(e) => change({ metric: Number(e.target.value) })}>
            {[-1, ...metrics].map((i) => (
              <option key={i} value={i}>
                {measure(i)}
              </option>
            ))}
          </select>
        </label>
        {times.length > 0 && (
          <label>
            Время
            <select value={time} onChange={(e) => change({ time: Number(e.target.value) })}>
              {times.map((i) => (
                <option key={i} value={i}>
                  {name(i)}
                </option>
              ))}
            </select>
          </label>
        )}
        <label>
          Измерение
          <select
            ref={dimensionField}
            value={dimension}
            onChange={(e) => change({ dimension: Number(e.target.value) })}
          >
            <option value={-1}>Записи</option>
            {data.columns.map(
              (col, i) =>
                !path.some((step) => step.column === i) && (
                  <option key={i} value={i}>
                    {col.name}
                  </option>
                ),
            )}
          </select>
        </label>
        <strong role="status">Итого {total ?? '—'}</strong>
      </div>
      {points.some((p) => p.y !== null) ? (
        <Visualization
          view={{
            kind: 'line',
            points,
            label: measure(metric),
            time_zone: 'UTC',
          }}
        />
      ) : (
        <p>Для динамики нужны даты и значения показателя.</p>
      )}
      {dimension < 0 ? (
        children({ ...data, rows })
      ) : (
        <>
          <div className={css.scroll}>
            <table aria-label="Разбивка">
              <thead>
                <tr>
                  <th scope="col">{name(dimension)}</th>
                  <th scope="col" className={css.number}>
                    {measure(metric)}
                  </th>
                </tr>
              </thead>
              <tbody>
                {groups.slice((page - 1) * limit, page * limit).map(({ value, total }, i) => (
                  <tr key={i}>
                    <td>
                      <button
                        className={css.cell}
                        onClick={() =>
                          change({ path: [...path, { column: dimension, value }], dimension: -1 })
                        }
                      >
                        {label(value)}
                      </button>
                    </td>
                    <td className={css.number}>{total ?? '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {groups.length > limit && <Paging page={page} total={groups.length} setPage={setPage} />}
        </>
      )}
    </div>
  );
}
