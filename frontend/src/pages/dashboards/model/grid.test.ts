import { expect, it } from 'vitest';
import {
  commonReceived,
  allowsPlacement,
  arrange,
  placePanel,
  position,
  gridRows,
  type Definition,
} from './grid';

it('сохраняет графы и единственную ссылку при переносе между корнем, группой и вкладкой', () => {
  const definition: Definition = {
    schema_version: 2,
    panels: [{ id: 'sales', nodes: [{ id: 'orders' }], layout: { x: 1, y: 0, w: 8, h: 4 } }],
    items: [{ panel: 'sales' }],
    tabs: [{ id: 'week', items: [{ group: { id: 'city', collapsed: true, panels: [] } }] }],
    variables: [{ id: 'date', scope: 'dashboard', type: 'date', column: 'day' }],
  };
  const grouped = placePanel(definition, 'sales', 'week/city');
  expect(grouped.items).toEqual([]);
  expect(grouped.tabs?.[0]?.items?.[0]?.group?.panels).toEqual(['sales']);
  const direct = placePanel(grouped, 'sales', 'week');
  expect(direct.tabs?.[0]?.items).toEqual([
    { group: { id: 'city', collapsed: true, panels: [] } },
    { panel: 'sales' },
  ]);
  expect(placePanel(direct, 'sales', '')).toEqual(definition);
  expect(definition.items).toEqual([{ panel: 'sales' }]);
});

it('смешивает автоматические и заданные позиции без перекрытий', () => {
  const layout = { x: 0, y: 0, w: 6, h: 4 };
  const cells = arrange(['auto', 'other', 'a', 'b'], { a: layout, b: layout });
  expect(cells.get('a')).toEqual(layout);
  expect(cells.get('b')).toEqual({ ...layout, y: 4 });
  expect(cells.get('auto')).toEqual({ ...layout, y: 8 });
  expect(cells.get('other')).toEqual({ ...layout, x: 6 });
  expect(layout.y).toBe(0);
});

it('освобождает выбранную позицию, не смещая панели другой группы', () => {
  const cell = { x: 0, y: 0, w: 6, h: 4 };
  const items = [{ panel: 'a' }, { panel: 'b' }, { group: { id: 'g', panels: ['c'] } }];
  const layout = { a: cell, b: { ...cell, x: 6 }, c: cell };
  const def: Definition = {
    schema_version: 2,
    items,
    panels: Object.entries(layout).map(([id, layout]) => ({ id, layout })),
  };
  const [row] = gridRows(items, layout, 'tablet', undefined);
  const moved = position(def, row!, 'b', cell, 'tablet');
  expect(moved.panels.map((p) => p.responsive?.tablet?.layout)).toEqual([
    { ...cell, y: 4 },
    cell,
    undefined,
  ]);
  expect(moved.panels.map((p) => p.layout)).toEqual(Object.values(layout));
});

it('перенос не нарушает исключения из фильтров группы и вкладки', () => {
  const variable = { id: 'day', column: 'date', type: 'date' as const, exclude: ['sales'] };
  const tab = { ...variable, scope: 'tab' as const, target: 'week' };
  const group = { ...variable, scope: 'group' as const, target: 'city' };
  expect(allowsPlacement([tab], 'sales', 'week/city')).toBe(true);
  expect(allowsPlacement([tab], 'sales', '')).toBe(false);
  expect(allowsPlacement([group], 'sales', 'week')).toBe(false);
  expect(allowsPlacement([group], 'other', 'week')).toBe(true);
});

it('применяет порядок внутри групп, исключает скрытые и оставляет автоматическую колонку телефона', () => {
  const items = [{ panel: 'a' }, { group: { id: 'g', panels: ['b', 'c', 'd', 'e'] } }];
  const cell = { x: 2, y: 0, w: 5, h: 2 };
  const responsive = {
    a: { phone: { hidden: true } },
    b: { tablet: { hidden: true }, phone: { order: 2 } },
    c: { tablet: { layout: cell }, phone: { order: 1 } },
    d: { tablet: { layout: cell }, phone: { order: 1 } },
  };
  const [direct, group] = gridRows(items, { b: cell }, 'phone', responsive);
  expect(direct?.hidden).toEqual(['a']);
  expect(direct?.ids).toEqual([]);
  expect(group?.hasLayout).toBe(false);
  expect(group?.ids).toEqual(['e', 'c', 'd', 'b']);
  expect(group?.cells.get('b')).toEqual({ x: 0, y: 12, w: 12, h: 4 });
  const tablet = gridRows(items, { b: cell }, 'tablet', responsive)[1]!;
  expect(tablet.ids).toEqual(['c', 'd', 'e']);
  expect(tablet.cells.get('c')).toEqual(cell);
  expect(tablet.cells.get('d')).toEqual({ ...cell, y: 2 });
});

it('общее время относится только к показанным панелям с одинаковым успехом', () => {
  const received = new Date(1000);
  const panels = new Map([
    ['a', { received }],
    ['b', { received: new Date(1000) }],
    ['old', { received: new Date(999) }],
    ['failed', { error: 'сбой', received }],
  ]);
  expect(commonReceived(['a', 'b'], panels)).toBe(received);
  for (const key of ['old', 'failed', 'empty'])
    expect(commonReceived(['a', key], panels)).toBeUndefined();
});
