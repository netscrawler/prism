import { useMemo, useRef } from 'react';
import type { ExecuteExplorationResponse as Table } from '../../../shared/api';
import { Visualization } from '../../../shared/ui/Visualization';
import { charts } from '../model/charts';
import { Export, type CheckExport } from './Export';
import css from './Result.module.css';

type Config = { kind: string; names: string[] };
type Saved = { items: Config[]; active: number };

export function read(value: unknown): Saved | undefined {
  if (!value || typeof value !== 'object' || !('items' in value) || !Array.isArray(value.items))
    return;
  if (
    !value.items.every(
      (item) =>
        typeof item?.kind === 'string' &&
        Array.isArray(item.names) &&
        item.names.every((name: unknown) => typeof name === 'string'),
    )
  )
    return;
  if ('active' in value && typeof value.active === 'number' && value.items[value.active])
    return { items: value.items, active: value.active };
}

type Choice = ReturnType<typeof charts>[number];

function defaults(choice: Choice): Config {
  return { kind: choice.kind, names: choice.fields.map((field) => field.options[0]!) };
}

export function defaultChart(data: Table) {
  const first = charts(data)[0];
  return first && { items: [defaults(first)], active: 0 };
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
  if (!first)
    return (
      <p role="status">Для графика нужны числовые данные. Проверьте типы колонок в таблице.</p>
    );
  const { items, active } = read(saved) ?? { items: [defaults(first)], active: 0 };
  const current = items[active]!;
  const choice = choices.find((item) => item.kind === current.kind);
  const view = choice?.render(current.names);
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
            onChange={(e) => edit(defaults(choices.find((item) => item.kind === e.target.value)!))}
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
                    kind: choice.kind,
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
        <button onClick={() => save({ items: [...items, defaults(first)], active: items.length })}>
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
        {view && checkExport && (
          <Export
            key={JSON.stringify([active, current])}
            data={data}
            checkExport={checkExport}
            chart={chart}
          />
        )}
      </div>
      {view ? (
        <div ref={chart}>
          <p>
            {choice?.title} · {current.names.join(' · ')}
          </p>
          <Visualization view={view} />
        </div>
      ) : (
        <p role="status">График недоступен. Проверьте вид и выбранные колонки.</p>
      )}
    </div>
  );
}
