import { GripVertical, Plus } from 'lucide-react';
import { useState, type PointerEvent } from 'react';
import type { DashboardItems, DashboardLayout, DashboardResult } from '../../../shared/api';
import { Confirm } from '../../../shared/ui/Confirm';
import { Visualization } from '../../../shared/ui/Visualization';
import {
  allowsPlacement,
  gridRows,
  placePanel,
  position,
  type Definition,
  type Panel,
} from '../model/grid';
import { GridRows } from './GridRows';
import css from './Grid.module.css';

type Props = {
  definition: Definition;
  change: (next: Definition) => void;
  preview?: DashboardResult;
};

const kinds = { panel: 'панель', group: 'группу', tab: 'вкладку' };

export function GridEditor({ definition, change, preview }: Props) {
  const { panels, tabs = [], variables = [] } = definition;
  const [active, setActive] = useState('');
  const [picked, pick] = useState('');
  const [newId, setId] = useState('');
  const [error, setError] = useState('');
  const [removing, setRemoving] = useState(false);
  const pages = [{ id: '', items: definition.items }, ...tabs];
  const page = pages.find((t) => t.id === active) ?? pages[0]!;
  const items = page.items ?? [];
  const locations = pages.flatMap((t) => {
    const title = t.id ? 'Вкладка ' + t.id : 'Дашборд';
    return [
      { value: t.id, title },
      ...(t.items ?? []).flatMap(({ group }) =>
        group ? [{ value: t.id + '/' + group.id, title: title + ' · ' + group.id }] : [],
      ),
    ];
  });
  const layout = Object.fromEntries(panels.flatMap((p) => (p.layout ? [[p.id, p.layout]] : [])));
  const rows = gridRows(items, layout);
  const selected = rows.find((row) => row.cells.has(picked)) ?? rows.find((row) => row.ids.length);
  const id = selected?.cells.has(picked) ? picked : selected?.ids[0];
  const panel = panels.find((p) => p.id === id);
  const cell = id && selected?.cells.get(id);
  const location = page.id + (selected?.group ? '/' + selected.group.id : '');
  function setItems(next: DashboardItems) {
    change(
      page.id
        ? { ...definition, tabs: tabs.map((t) => (t.id === page.id ? { ...t, items: next } : t)) }
        : { ...definition, items: next },
    );
  }
  function add(kind: keyof typeof kinds) {
    const used = new Set([
      ...panels.map((p) => p.id),
      ...locations.map((loc) => loc.value.split('/').pop()),
    ]);
    let index = 1;
    while (used.has(kind + '_' + index)) index++;
    const key = newId || kind + '_' + index;
    if (!/^[a-z0-9_]{1,64}$/.test(key)) return setError('Используйте до 64 символов a–z, 0–9 и _.');
    if (used.has(key)) return setError('ID уже занят.');
    setId('');
    setError('');
    if (kind === 'tab') {
      change({ ...definition, tabs: [...tabs, { id: key, items: [] }] });
      setActive(key);
    } else if (kind === 'group') {
      setItems([...items, { group: { id: key, panels: [] } }]);
    } else {
      change(placePanel({ ...definition, panels: [...panels, { id: key }] }, key, page.id));
      pick(key);
    }
  }
  function resize(key: string, next: DashboardLayout) {
    const row = rows.find((row) => row.cells.has(key))!;
    change(position(definition, row, key, next));
  }
  function move(destination: string) {
    if (!id) return;
    change(placePanel(definition, id, destination));
    setActive(destination.split('/')[0]!);
    pick(id);
  }
  function drag(event: PointerEvent<HTMLButtonElement>, key: string, start: DashboardLayout) {
    if (event.button !== 0 || !event.isPrimary || matchMedia('(max-width:767px)').matches) return;
    const handle = event.currentTarget;
    const card = handle.closest('article')!;
    const grid = card.parentElement!.parentElement!;
    const style = getComputedStyle(grid);
    const gap = parseFloat(style.gap);
    const width = (grid.clientWidth + gap) / 12;
    const height = parseFloat(style.gridAutoRows) + gap;
    const { clientX, clientY, pointerId } = event;
    pick(key);
    handle.setPointerCapture(pointerId);
    let x = start.x,
      y = start.y;
    handle.onpointermove = (e) => {
      x = Math.max(0, Math.min(12 - start.w, start.x + Math.round((e.clientX - clientX) / width)));
      y = Math.max(0, Math.min(999, start.y + Math.round((e.clientY - clientY) / height)));
      card.style.translate = (x - start.x) * width + 'px ' + (y - start.y) * height + 'px';
    };
    handle.onlostpointercapture = () => {
      card.style.translate = '';
      handle.onpointermove = handle.onpointerup = handle.onlostpointercapture = null;
    };
    handle.onpointerup = () => {
      if (x !== start.x || y !== start.y) resize(key, { ...start, x, y });
    };
  }

  return (
    <div className={css.editor}>
      <aside className={css.tools}>
        <h3>Добавить</h3>
        <input
          aria-label="ID нового элемента"
          placeholder="ID по желанию"
          maxLength={64}
          value={newId}
          onChange={(e) => {
            setError('');
            setId(e.target.value);
          }}
        />
        {error && <p role="alert">{error}</p>}
        {(Object.keys(kinds) as (keyof typeof kinds)[]).map((kind) => (
          <button key={kind} aria-label={'Добавить ' + kinds[kind]} onClick={() => add(kind)}>
            <Plus size={14} aria-hidden />
            {kind === 'panel' ? 'Панель' : kind === 'group' ? 'Группа' : 'Вкладка'}
          </button>
        ))}
      </aside>
      <section>
        <div className={css.pages}>
          {pages.map((t) => (
            <button key={t.id} aria-pressed={t.id === page.id} onClick={() => setActive(t.id)}>
              {t.id || 'Дашборд'}
            </button>
          ))}
          {page.id &&
            !items.length &&
            !variables.some((v) => v.scope === 'tab' && v.target === page.id) && (
              <button
                onClick={() => {
                  change({ ...definition, tabs: tabs.filter((t) => t.id !== page.id) });
                  setActive('');
                }}
              >
                Удалить пустую вкладку
              </button>
            )}
        </div>
        {!items.length && <p>Добавьте панель или группу.</p>}
        <GridRows
          rows={rows}
          group={(group, children) => (
            <section className={css.group}>
              <div className={css.pages}>
                <h3>{group.id}</h3>
                <label>
                  <input
                    type="checkbox"
                    checked={!!group.collapsed}
                    onChange={(e) =>
                      setItems(
                        items.map((item) =>
                          item.group === group
                            ? { group: { ...group, collapsed: e.target.checked } }
                            : item,
                        ),
                      )
                    }
                  />{' '}
                  Свернуть при открытии
                </label>
                {!group.panels.length &&
                  !variables.some((v) => v.scope === 'group' && v.target === group.id) && (
                    <button onClick={() => setItems(items.filter((item) => item.group !== group))}>
                      Удалить пустую группу
                    </button>
                  )}
              </div>
              {children}
            </section>
          )}
          panel={(key, start) => {
            const result = preview?.panels[key];
            return (
              <article className={css.card} data-selected={id === key || undefined}>
                <button
                  className={css.handle}
                  aria-pressed={id === key}
                  aria-label={'Переместить ' + key}
                  onClick={() => pick(key)}
                  onPointerDown={(e) => drag(e, key, start)}
                >
                  <GripVertical size={15} aria-hidden />
                  {key}
                </button>
                {result?.warning && <p role="status">{result.warning}</p>}
                {result?.error ? (
                  <p role="alert">{result.error}</p>
                ) : result?.visualization ? (
                  <Visualization view={result.visualization} data={result.data} />
                ) : (
                  <p>
                    {preview
                      ? 'Нет данных'
                      : panels.find((p) => p.id === key)?.source
                        ? 'Проверьте черновик для предпросмотра'
                        : 'Нет источника данных'}
                  </p>
                )}
              </article>
            );
          }}
        />
      </section>
      <aside className={css.properties}>
        {panel && cell ? (
          <>
            <h3>Панель · {panel.id}</h3>
            <label>
              Размещение
              <select
                aria-label="Размещение"
                value={location}
                onChange={(e) => move(e.target.value)}
              >
                {locations.map((loc) => (
                  <option
                    key={loc.value}
                    value={loc.value}
                    disabled={!allowsPlacement(variables, panel.id, loc.value)}
                  >
                    {loc.title}
                  </option>
                ))}
              </select>
            </label>
            {locations.some((loc) => !allowsPlacement(variables, panel.id, loc.value)) && (
              <p>Перенос ограничен исключениями из фильтров.</p>
            )}
            <Size key={id} cell={cell} set={(layout) => resize(panel.id, layout)} />
            {panel.source && (
              <Settings
                panel={panel}
                set={(visualization) =>
                  change({
                    ...definition,
                    panels: panels.map((p) => (p === panel ? { ...p, visualization } : p)),
                  })
                }
              />
            )}
            {variables.some(
              (v) => (v.scope === 'panel' && v.target === id) || v.exclude?.includes(panel.id),
            ) ? (
              <p>Для удаления снимите привязки переменных.</p>
            ) : (
              <button onClick={() => setRemoving(true)}>Удалить панель</button>
            )}
            {removing && (
              <Confirm
                title="Удалить панель?"
                action="Удалить панель"
                onCancel={() => setRemoving(false)}
                onConfirm={() => {
                  change(
                    placePanel(
                      { ...definition, panels: panels.filter((p) => p !== panel) },
                      panel.id,
                    ),
                  );
                  setRemoving(false);
                }}
              >
                Панель {panel.id} и её локальные настройки будут удалены из черновика.
              </Confirm>
            )}
          </>
        ) : (
          <p>Выберите панель для настройки.</p>
        )}
      </aside>
    </div>
  );
}

function Size({ cell, set }: { cell: DashboardLayout; set: (next: DashboardLayout) => void }) {
  const [empty, clear] = useState<keyof DashboardLayout>();
  function field(key: keyof DashboardLayout, label: string, max: number) {
    const offset = key === 'x' || key === 'y' ? 1 : 0;
    return (
      <label>
        {label}
        <input
          type="number"
          min={1}
          max={max}
          value={empty === key ? '' : cell[key] + offset}
          onBlur={() => clear(undefined)}
          onChange={(e) => {
            clear(e.target.value ? undefined : key);
            const value = e.target.valueAsNumber;
            if (Number.isInteger(value) && value >= 1 && value <= max)
              set({ ...cell, [key]: value - offset });
          }}
        />
      </label>
    );
  }
  return (
    <div className={css.size}>
      {field('x', 'Столбец', 13 - cell.w)}
      {field('y', 'Строка', 1000)}
      {field('w', 'Ширина', 12 - cell.x)}
      {field('h', 'Высота', 100)}
    </div>
  );
}

function Settings({ panel, set }: { panel: Panel; set: (view: Panel['visualization']) => void }) {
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
