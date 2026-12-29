import { expect, it } from 'vitest';
import { allowsPlacement, arrange, placePanel, position, gridRows, type Definition } from './grid';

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
  const [row] = gridRows(items, layout);
  const moved = position(def, row!, 'b', cell);
  expect(moved.panels.map((p) => p.layout)).toEqual([{ ...cell, y: 4 }, cell, cell]);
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
