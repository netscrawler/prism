import type { Panel } from '../model/grid';
import css from './Grid.module.css';

type Kind = NonNullable<Panel['visualization']>['kind'];

export const visualizationNames: Record<Kind, string> = {
  table: 'Таблица',
  line: 'Линия',
  stat: 'Stat',
  kpi: 'KPI',
  gauge: 'Gauge',
  bar_gauge: 'Bar Gauge',
  sparkline: 'Sparkline',
};

export function Settings({
  panel,
  set,
}: {
  panel: Pick<Panel, 'visualization'>;
  set: (view: Panel['visualization']) => void;
}) {
  const view = panel.visualization;
  const indicator = view && view.kind !== 'table' && view.kind !== 'line' ? view : undefined;
  const scale =
    indicator?.kind === 'gauge' || indicator?.kind === 'bar_gauge' ? indicator : undefined;

  function select(kind: Kind) {
    if (kind === 'table') return set({ kind });
    const y = view && 'y' in view ? view.y : '';
    if (kind === 'line') return set({ kind, x: '', y });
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
      {view?.kind === 'line' && (
        <label>
          Ось X
          <input required value={view.x} onChange={(e) => set({ ...view, x: e.target.value })} />
        </label>
      )}
      {view && view.kind !== 'table' && (
        <label>
          {indicator ? 'Колонка' : 'Ось Y'}
          <input required value={view.y} onChange={(e) => set({ ...view, y: e.target.value })} />
        </label>
      )}
      {scale && (
        <div className={css.size}>
          {number('min', 'Минимум', '0')}
          {number('max', 'Максимум', '100')}
        </div>
      )}
      {number('warning', 'Предупреждение от')}
      {number('critical', 'Критический порог')}
    </>
  );
}
