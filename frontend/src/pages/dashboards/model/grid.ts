import type {
  DashboardDraft,
  DashboardItems,
  DashboardLayout,
  DashboardResult,
} from '../../../shared/api';

export type Definition = DashboardDraft['definition'];
export type Panel = Definition['panels'][number];
export type Group = NonNullable<DashboardItems[number]['group']>;

export function placePanel(def: Definition, id: string, destination?: string): Definition {
  function update(items: DashboardItems = [], tab = '') {
    const next = items
      .filter((item) => item.panel !== id)
      .map((item) => {
        if (!item.group) return item;
        const group = item.group;
        const panels = group.panels.filter((panel) => panel !== id);
        if (destination === tab + '/' + group.id) panels.push(id);
        return { group: { ...group, panels } };
      });
    if (destination === tab) next.push({ panel: id });
    return next;
  }
  return {
    ...def,
    items: update(def.items),
    tabs: def.tabs?.map((tab) => ({ ...tab, items: update(tab.items, tab.id) })),
  };
}

// Сначала резервируем заданные позиции, затем заполняем сетку панелями без координат.
export function arrange(ids: string[], layout: DashboardResult['layout']) {
  const cells = new Map<string, DashboardLayout>();
  function put(id: string, cell: DashboardLayout) {
    let { y } = cell;
    const { x, w, h } = cell;
    const column = [...cells.values()].filter((c) => c.x < x + w && x < c.x + c.w);
    for (const c of column.sort((a, b) => a.y - b.y)) {
      if (y + h <= c.y) break;
      y = Math.max(y, c.y + c.h);
    }
    cells.set(id, { ...cell, y });
  }
  for (const id of ids) {
    if (layout && Object.hasOwn(layout, id)) put(id, layout[id]!);
  }
  for (const [index, id] of ids.entries()) {
    if (!cells.has(id)) put(id, { x: (index % 2) * 6, y: 0, w: 6, h: 4 });
  }
  return cells;
}

export function gridRows(items: DashboardItems, layout: DashboardResult['layout']) {
  const rows: { group?: Group; ids: string[]; cells: ReturnType<typeof arrange> }[] = [];
  let direct: string[] = [];
  function flush() {
    if (direct.length) rows.push({ ids: direct, cells: arrange(direct, layout) });
    direct = [];
  }
  for (const item of items) {
    if (item.group) {
      flush();
      const ids = item.group.panels;
      rows.push({ group: item.group, ids, cells: arrange(ids, layout) });
    } else if (item.panel) direct.push(item.panel);
  }
  flush();
  return rows;
}

// Перетаскиваемая панель занимает выбранное место первой, сдвигая соседей вниз.
export function position(
  def: Definition,
  row: ReturnType<typeof gridRows>[number],
  id: string,
  next: DashboardLayout,
) {
  const layouts = Object.fromEntries(row.cells);
  layouts[id] = next;
  const cells = arrange([id, ...row.ids.filter((key) => key !== id)], layouts);
  return {
    ...def,
    panels: def.panels.map((panel) => {
      const cell = cells.get(panel.id);
      if (!cell || (panel.id !== id && row.cells.get(panel.id)?.y === cell.y)) return panel;
      return { ...panel, layout: { ...cell, y: Math.min(999, cell.y) } };
    }),
  };
}

export function allowsPlacement(
  variables: Definition['variables'],
  id: string,
  destination: string,
) {
  const [tab, group] = destination.split('/');
  return !variables?.some(
    (v) =>
      v.exclude?.includes(id) &&
      ((v.scope === 'tab' && v.target !== tab) || (v.scope === 'group' && v.target !== group)),
  );
}
