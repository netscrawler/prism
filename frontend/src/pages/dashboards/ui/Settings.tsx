import { Trash2 } from 'lucide-react';
import type { Panel } from '../model/grid';
import css from './Grid.module.css';

type Kind = NonNullable<Panel['visualization']>['kind'];

export const visualizationNames: Record<Kind, string> = {
  table: 'Таблица',
  pivot: 'Сводная таблица',
  conditional_table: 'Таблица с условным форматированием',
  timeline: 'Временная шкала',
  gantt: 'Диаграмма Ганта',
  calendar: 'Календарь',
  state_history: 'История состояний',
  map: 'Карта',
  geo_points: 'Точки',
  geo_regions: 'Регионы',
  logs: 'Логи',
  json: 'JSON',
  events: 'Список событий',
  service_status: 'Статус сервисов',
  line: 'Линия',
  bar: 'Столбцы',
  area: 'Области',
  combo: 'Комбинированный',
  pie: 'Круговая диаграмма',
  doughnut: 'Кольцевая диаграмма',
  scatter: 'Точечная диаграмма',
  bubble: 'Пузырьковая диаграмма',
  heatmap: 'Тепловая карта',
  histogram: 'Гистограмма',
  boxplot: 'Ящик с усами',
  treemap: 'Иерархическая карта',
  sankey: 'Диаграмма Санкея',
  waterfall: 'Каскадная диаграмма',
  stat: 'Stat',
  kpi: 'KPI',
  gauge: 'Gauge',
  bar_gauge: 'Bar Gauge',
  sparkline: 'Sparkline',
};

const columnLabels: Partial<Record<Kind, [string, string?, string?]>> = {
  pivot: ['Строки', 'Столбцы', 'Значение ячейки'],
  heatmap: ['Ось X', 'Ось Y', 'Значение ячейки'],
  timeline: ['Начало', 'Окончание', 'Событие'],
  gantt: ['Начало', 'Окончание', 'Задача'],
  calendar: ['Начало', 'Окончание', 'Событие'],
  state_history: ['Начало', 'Окончание', 'Объект'],
  map: ['Долгота', 'Широта', 'Подпись места'],
  geo_points: ['Долгота', 'Широта', 'Значение точки'],
  geo_regions: ['Код страны (ISO alpha-2)', undefined, 'Значение для суммы'],
  logs: ['Время', 'Уровень', 'Сообщение'],
  events: ['Время', undefined, 'Событие'],
  service_status: ['Сервис', undefined, 'Состояние'],
  pie: ['Подпись сектора', 'Значение сектора'],
  doughnut: ['Подпись сектора', 'Значение сектора'],
  boxplot: ['Колонка группировки', 'Ось Y'],
  treemap: ['Группа', 'Элемент'],
  sankey: ['Источник потока', 'Приёмник потока'],
  waterfall: ['Этап', 'Изменение'],
};

export function Settings({
  panel,
  set,
}: {
  panel: Pick<Panel, 'visualization'>;
  set: (view: Panel['visualization']) => void;
}) {
  const view = panel.visualization;
  const indicator =
    view && 'y' in view && !('x' in view) && view.kind !== 'histogram' ? view : undefined;
  const chart = view && 'series' in view ? view : undefined;
  const [category, measure, valueLabel = 'Вес'] = columnLabels[view?.kind ?? 'table'] ?? [
    'Ось X',
    'Ось Y',
  ];
  const scale =
    indicator?.kind === 'gauge' || indicator?.kind === 'bar_gauge' ? indicator : undefined;

  function select(kind: Kind) {
    if (kind === 'table') return set({ kind });
    const x = view && 'x' in view ? view.x : '';
    const y = view && 'y' in view ? view.y : (chart?.series[0]?.field ?? '');
    if (kind === 'bubble') return set({ kind, x, y, size: '' });
    const value = view && 'value' in view ? view.value : '';
    if (kind === 'state_history') return set({ kind, x, y, value, state: '' });
    if (kind === 'json') return set({ kind, value });
    if (kind === 'geo_regions' || kind === 'events' || kind === 'service_status')
      return set({ kind, x, value });
    if (
      kind === 'logs' ||
      kind === 'map' ||
      kind === 'geo_points' ||
      kind === 'timeline' ||
      kind === 'gantt' ||
      kind === 'calendar' ||
      kind === 'pivot' ||
      kind === 'heatmap' ||
      kind === 'treemap' ||
      kind === 'sankey'
    )
      return set({ kind, x, y, value });
    if (kind === 'histogram') return set({ kind, y, bins: 10 });
    if (
      kind === 'line' ||
      kind === 'pie' ||
      kind === 'doughnut' ||
      kind === 'scatter' ||
      kind === 'waterfall' ||
      kind === 'boxplot'
    )
      return set({ kind, x, y });
    if (kind === 'bar' || kind === 'area' || kind === 'combo') {
      const series = chart?.series.map(({ field }) => ({ field })) ?? [{ field: y }];
      if (kind !== 'combo') return set({ kind, x, series });
      if (series.length === 1) series.push({ field: '' });
      return set({
        kind,
        x,
        series: series.map(({ field }, i) => ({ field, as: i === 0 ? 'bar' : 'line' })),
      });
    }
    if (scale && (kind === 'gauge' || kind === 'bar_gauge')) return set({ ...scale, kind });
    set({ kind, y, warning: indicator?.warning, critical: indicator?.critical });
  }

  function number(
    field: 'warning' | 'critical' | 'min' | 'max',
    label: string,
    placeholder?: string,
  ) {
    if (!indicator) return;
    const value = field === 'min' || field === 'max' ? scale?.[field] : indicator[field];
    return (
      <label>
        {label}
        <input
          type="number"
          step="any"
          placeholder={placeholder}
          value={value ?? ''}
          onChange={({ target }) =>
            set({ ...indicator, [field]: target.value === '' ? undefined : target.valueAsNumber })
          }
        />
      </label>
    );
  }

  return (
    <>
      <label>
        Визуализация
        <select
          aria-label="Визуализация"
          value={view?.kind ?? 'table'}
          onChange={(e) => select(e.target.value as Kind)}
        >
          {Object.entries(visualizationNames).map(([kind, name]) => (
            <option key={kind} value={kind}>
              {name}
            </option>
          ))}
        </select>
      </label>
      {view && 'x' in view && (
        <label>
          {category}
          <input required value={view.x} onChange={(e) => set({ ...view, x: e.target.value })} />
        </label>
      )}
      {view && 'y' in view && (
        <label>
          {'x' in view ? measure : 'Колонка'}
          <input required value={view.y} onChange={(e) => set({ ...view, y: e.target.value })} />
        </label>
      )}
      {view?.kind === 'bubble' && (
        <label>
          Размер пузыря
          <input
            required
            value={view.size}
            onChange={(e) => set({ ...view, size: e.target.value })}
          />
        </label>
      )}
      {view && 'value' in view && (
        <label>
          {view.kind === 'json' ? 'Колонка JSON' : valueLabel}
          <input
            required
            value={view.value}
            onChange={(e) => set({ ...view, value: e.target.value })}
          />
        </label>
      )}
      {view?.kind === 'state_history' && (
        <label>
          Состояние
          <input
            required
            value={view.state}
            onChange={(e) => set({ ...view, state: e.target.value })}
          />
        </label>
      )}
      {view?.kind === 'histogram' && (
        <label>
          Число интервалов
          <input
            required
            type="number"
            min={1}
            max={100}
            value={view.bins || ''}
            onChange={(e) => set({ ...view, bins: Number(e.target.value) })}
          />
        </label>
      )}
      {chart && <Series chart={chart} set={set} />}
      {scale && (
        <div className={css.size}>
          {number('min', 'Минимум', '0')}
          {number('max', 'Максимум', '100')}
        </div>
      )}
      {view?.kind === 'conditional_table' && <small>Задайте хотя бы один порог.</small>}
      {number('warning', 'Предупреждение от')}
      {number('critical', 'Критический порог')}
    </>
  );
}

type Chart = Extract<NonNullable<Panel['visualization']>, { series: unknown }>;
type Row = { field: string; as?: 'bar' | 'line' };

function Series({ chart, set }: { chart: Chart; set: (view: Chart) => void }) {
  const rows: Row[] = chart.series;
  function update(series: Row[]) {
    if (chart.kind !== 'combo') return set({ ...chart, series });
    set({ ...chart, series: series.map(({ field, as = 'line' }) => ({ field, as })) });
  }
  function change(index: number, row: Row) {
    update(rows.map((item, i) => (i === index ? row : item)));
  }
  return (
    <>
      {rows.map((row, i) => (
        <div className={css.series} key={i}>
          <label>
            Колонка серии {i + 1}
            <input
              required
              value={row.field}
              onChange={(e) => change(i, { ...row, field: e.target.value })}
            />
          </label>
          {chart.kind === 'combo' && (
            <label>
              Вид серии {i + 1}
              <select
                aria-label={'Вид серии ' + (i + 1)}
                value={row.as}
                onChange={(e) => change(i, { ...row, as: e.target.value as Row['as'] })}
              >
                <option value="bar">Столбцы</option>
                <option value="line">Линия</option>
              </select>
            </label>
          )}
          {rows.length > 1 && (
            <button
              type="button"
              aria-label={'Удалить серию ' + (i + 1)}
              onClick={() => update(rows.filter((_, n) => n !== i))}
            >
              <Trash2 size={15} aria-hidden />
            </button>
          )}
        </div>
      ))}
      <button
        type="button"
        disabled={rows.length >= 20}
        onClick={() => update([...rows, { field: '' }])}
      >
        Добавить серию
      </button>
    </>
  );
}
