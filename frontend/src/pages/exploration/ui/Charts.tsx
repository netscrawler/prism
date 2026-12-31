import { useMemo, useRef } from 'react';
import type { ExecuteExplorationResponse as Table } from '../../../shared/api';
import { Visualization } from '../../../shared/ui/Visualization';
import {
  chartHint,
  charts,
  changeChart,
  needsSum,
  repeatsCategory,
  type ChartConfig as Config,
} from '../model/charts';
import { Export, type CheckExport } from './Export';
import css from './Result.module.css';

type Saved = { items: Config[]; active: number };

export function read(value: unknown): Saved | undefined {
  if (!value || typeof value !== 'object' || !('items' in value) || !Array.isArray(value.items))
    return;
  if (
    !value.items.every(
      (item) =>
        typeof item?.kind === 'string' &&
        (item.calculation === undefined ||
          item.calculation === 'sum' ||
          item.calculation === 'rows') &&
        Array.isArray(item.names) &&
        item.names.every((name: unknown) => typeof name === 'string'),
    )
  )
    return;
  if ('active' in value && typeof value.active === 'number' && value.items[value.active])
    return { items: value.items, active: value.active };
}

export function defaultChart(data: Table) {
  const first = charts(data)[0];
  return first && { items: [changeChart(first)], active: 0 };
}

export type ChartSettings = {
  saved: unknown;
  save: (value: Saved) => void;
};

export function Charts({
  data,
  saved,
  save,
  checkExport,
}: ChartSettings & { data: Table; checkExport: CheckExport | undefined }) {
  const chart = useRef<HTMLDivElement>(null);
  const choices = useMemo(() => charts(data), [data]);
  const first = choices[0];
  if (!data.rows.length) return <p role="status">В таблице нет строк.</p>;
  const settings = read(saved);
  if (!first) return <p role="status">{chartHint(data, settings?.items[settings.active])}</p>;
  const { items, active } = settings ?? { items: [changeChart(first)], active: 0 };
  const current = items[active]!;
  const choice = choices.find((item) => item.kind === current.kind);
  const view = choice?.render(current.names);
  const calculation = current.calculation ?? 'rows';
  const confirmSum = view && needsSum(data, view, calculation);
  const showCalculation = view && repeatsCategory(view);
  const sectors =
    calculation === 'rows' && (view?.kind === 'pie' || view?.kind === 'doughnut')
      ? view.points.filter((p) => p.y !== null && p.y > 0).length
      : 0;
  function edit(config: Config) {
    save({ items: items.map((item, i) => (i === active ? config : item)), active });
  }
  return (
    <div className={css.charts}>
      <div className={css.tools}>
        {items.length > 1 && (
          <label>
            Представление
            <select
              value={active}
              onChange={(e) => save({ items, active: e.target.selectedIndex })}
            >
              {items.map(({ kind }, i) => (
                <option key={i} value={i}>
                  {i + 1} · {choices.find((item) => item.kind === kind)?.title ?? 'Недоступно'}
                </option>
              ))}
            </select>
          </label>
        )}
        <label>
          Вид графика
          <select
            value={choice?.kind ?? ''}
            onChange={(e) =>
              edit(
                changeChart(
                  choices.find((item) => item.kind === e.target.value)!,
                  current,
                ),
              )
            }
          >
            {!choice && (
              <option disabled value="">
                Выберите вид
              </option>
            )}
            {choices.map((item) => (
              <option key={item.kind} value={item.kind}>
                {item.title}
              </option>
            ))}
          </select>
        </label>
        {choice?.fields.map(({ label, options }, i) => {
          const name = current.names[i];
          const available = name !== undefined && options.includes(name);
          return (
            <label key={i}>
              {label}
              <select
                value={available ? name : ''}
                onChange={(e) =>
                  edit({
                    ...current,
                    ...(i === 0 && current.calculation === 'sum' && { calculation: 'rows' }),
                    names: choice.fields.map((_, j) =>
                      j === i ? e.target.value : (current.names[j] ?? ''),
                    ),
                  })
                }
              >
                {!available && (
                  <option disabled value="">
                    {name || 'Выберите поле'}
                  </option>
                )}
                {options.map((option) => (
                  <option key={option} value={option}>
                    {option}
                  </option>
                ))}
              </select>
            </label>
          );
        })}
        {showCalculation && (
          <label>
            Расчёт
            <select
              value={calculation}
              onChange={(e) =>
                edit({ ...current, calculation: e.target.value === 'sum' ? 'sum' : 'rows' })
              }
            >
              <option value="rows">Отдельные строки</option>
              <option value="sum">Сумма по {current.names[0]}</option>
            </select>
          </label>
        )}
        <button
          onClick={() => save({ items: [...items, changeChart(first)], active: items.length })}
        >
          Добавить график
        </button>
        {items.length > 1 && (
          <button
            onClick={() =>
              save({ items: items.filter((_, i) => i !== active), active: Math.max(0, active - 1) })
            }
          >
            Удалить график
          </button>
        )}
        {view && !confirmSum && checkExport && (
          <Export
            key={JSON.stringify([active, current])}
            data={data}
            checkExport={checkExport}
            chart={chart}
          />
        )}
      </div>
      {confirmSum ? (
        <div className={css.tools}>
          Для повторяющихся пар {current.names[0]} и {current.names[1]} нужна сумма{' '}
          {current.names[2]}.
          <button onClick={() => edit({ ...current, calculation: 'sum' })}>Суммировать</button>
        </div>
      ) : view ? (
        <div ref={chart}>
          <p>
            {choice?.title} ·{' '}
            {view.kind === 'heatmap'
              ? 'Сумма ' + current.names[2] + ' по ' + current.names[0] + ' и ' + current.names[1]
              : current.names.join(' · ')}
            {showCalculation &&
              (calculation === 'sum' ? ' · Сумма по ' + current.names[0] : ' · Отдельные строки')}
          </p>
          {sectors > 20 && showCalculation && (
            <p>Много секторов ({sectors}). Выберите сумму, чтобы сравнить категории.</p>
          )}
          <Visualization view={view} calculation={calculation} />
        </div>
      ) : (
        <p role="status">График недоступен. {chartHint(data, current)} </p>
      )}
    </div>
  );
}
