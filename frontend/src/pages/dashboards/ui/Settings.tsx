import type { Panel } from '../model/grid';

export function Settings({
  panel,
  set,
}: {
  panel: Pick<Panel, 'visualization'>;
  set: (view: Panel['visualization']) => void;
}) {
  const view = panel.visualization;
  return (
    <>
      <label>
        Визуализация
        <select
          aria-label="Визуализация"
          value={view?.kind ?? 'table'}
          onChange={(e) =>
            set(e.target.value === 'line' ? { kind: 'line', x: '', y: '' } : { kind: 'table' })
          }
        >
          <option value="table">Таблица</option>
          <option value="line">Линия</option>
        </select>
      </label>
      {view?.kind === 'line' && (
        <>
          <label>
            Ось X
            <input required value={view.x} onChange={(e) => set({ ...view, x: e.target.value })} />
          </label>
          <label>
            Ось Y
            <input required value={view.y} onChange={(e) => set({ ...view, y: e.target.value })} />
          </label>
        </>
      )}
    </>
  );
}
