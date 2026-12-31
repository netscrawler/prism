import { useState } from 'react';
import { profile } from '../model/profile';
import type { ExecuteExplorationResponse as Table } from '../../../shared/api';
import css from './Statistics.module.css';

export type Analysis = { selected: number; result: ReturnType<typeof profile> };

const compact = new Intl.NumberFormat('ru', { maximumSignificantDigits: 8 }).format;
const precise = new Intl.NumberFormat('ru', { maximumSignificantDigits: 17 }).format;

function Distribution({
  title,
  rows,
}: {
  title: string;
  rows: { label: string; count: number }[];
}) {
  const max = Math.max(...rows.map((row) => row.count));
  return (
    <section>
      <h3>{title}</h3>
      <dl>
        {rows.map(({ label, count }, index) => (
          <div className={css.bar} key={index}>
            <dt>{label}</dt>
            <dd>
              <span style={{ width: (100 * count) / max + '%' }} />
              {count}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

export function Statistics({
  data,
  initial,
  remember,
}: {
  data: Table;
  initial?: Analysis;
  remember: (analysis: Analysis) => void;
}) {
  const [{ selected, result }, setAnalysis] = useState(
    () => initial ?? { selected: 0, result: profile(data) },
  );
  const { count, total, columns, numeric, correlations, links, frequencies } = result;
  const full = count === total;
  const numberFormat = numeric?.bins.some(
    ({ from, to }) =>
      typeof from === 'string' ||
      typeof to === 'string' ||
      (from !== to && compact(from) === compact(to)),
  )
    ? precise
    : compact;
  function format(value: number | string) {
    return typeof value === 'string' ? value : numberFormat(value);
  }
  function boundary(value: number | string) {
    if (typeof value === 'number') return numberFormat(value);
    const [whole, fraction] = value.split('.');
    const integer = whole === '-0' ? '-0' : BigInt(whole!).toLocaleString('ru');
    return fraction ? integer + ',' + fraction : integer;
  }
  function analyze(index: number, all: boolean) {
    const next = { selected: index, result: profile(data, all, index) };
    remember(next);
    setAnalysis(next);
  }
  if (!count) return <p role="status">Нет строк для анализа.</p>;
  return (
    <div className={css.profile} role="region" aria-label="Статистика результата" tabIndex={0}>
      <div className={css.summary}>
        <strong role="status">
          {full ? 'Обработано строк ·' : 'Строк в выборке · первые'} {count} из {total}
        </strong>
        <span>
          Различных строк · {result.distinct} · Повторов · {result.duplicates}
        </span>
        {!full && (
          <button onClick={() => analyze(selected, true)}>Анализ всех строк таблицы</button>
        )}
      </div>
      <div className={css.scroll} tabIndex={0} role="region" aria-label="Сводка по колонкам">
        <table>
          <thead>
            <tr>
              <th>Колонка</th>
              <th>Возможный тип</th>
              <th>Различных</th>
              <th>NULL</th>
              <th>Пустых</th>
              <th>Повторов</th>
              <th>Возможный ключ</th>
            </tr>
          </thead>
          <tbody>
            {columns.map((field, index) => (
              <tr key={index}>
                <td>
                  <button aria-pressed={selected === index} onClick={() => analyze(index, full)}>
                    {field.name}
                  </button>
                </td>
                <td>{field.type}</td>
                <td>{field.distinct}</td>
                <td>{field.nulls}</td>
                <td>{field.empty}</td>
                <td>{field.duplicates}</td>
                <td>{field.key ? 'Да' : '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <h3 className={css.field}>{columns[selected]?.name}</h3>
      <div className={css.details}>
        {numeric && (
          <>
            <section>
              <h3>Числа · приближённо</h3>
              <dl>
                {Object.entries({
                  Минимум: numeric.min,
                  Максимум: numeric.max,
                  Среднее: numeric.mean,
                  Медиана: numeric.median,
                  '25-й перцентиль': numeric.p25,
                  '75-й перцентиль': numeric.p75,
                  '95-й перцентиль': numeric.p95,
                  'Стандартное отклонение': numeric.deviation,
                }).map(([label, value]) => (
                  <div key={label}>
                    <dt>{label}</dt>
                    <dd>{format(value)}</dd>
                  </div>
                ))}
                <div>
                  <dt>Выбросы</dt>
                  <dd>{numeric.outliers.length}</dd>
                </div>
              </dl>
              {numeric.outliers.length > 0 && (
                <div>
                  {numeric.outliers
                    .slice(0, 10)
                    .map((value) => format(value))
                    .join(' · ')}
                  {numeric.outliers.length > 10 && '…'}
                </div>
              )}
            </section>
            <Distribution
              title="Гистограмма · приближённо"
              rows={numeric.bins.map(({ from, to, count }, i) => ({
                label:
                  '[' +
                  boundary(from) +
                  '; ' +
                  boundary(to) +
                  (i === numeric.bins.length - 1 ? ']' : ')'),
                count,
              }))}
            />
          </>
        )}
        <Distribution
          title="Частые значения"
          rows={frequencies.map(({ value, count }) => ({
            label: value === null ? 'NULL' : JSON.stringify(value),
            count,
          }))}
        />
        {correlations.length > 0 && (
          <section>
            <h3>Корреляция Пирсона · приближённо</h3>
            <dl>
              {correlations.map(({ name, r }, i) => (
                <div key={i}>
                  <dt>{name}</dt>
                  <dd>{compact(r)}</dd>
                </div>
              ))}
            </dl>
          </section>
        )}
        {links.length > 0 && (
          <section>
            <h3>Возможные связи</h3>
            {links.map(({ from, to }, i) => (
              <div key={i}>
                {from} → {to}
              </div>
            ))}
          </section>
        )}
      </div>
    </div>
  );
}
