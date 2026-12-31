import type {
  DashboardDraft,
  DashboardItems,
  DashboardLayout,
  DashboardResult,
} from '../../../shared/api';

export type Definition = DashboardDraft['definition'];
export type Panel = Definition['panels'][number];
export type Device = 'desktop' | 'tablet' | 'phone';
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
export function arrange(ids: string[], layout: DashboardResult['layout'], phone = false) {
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
    if (!cells.has(id)) put(id, { x: phone ? 0 : (index % 2) * 6, y: 0, w: phone ? 12 : 6, h: 4 });
  }
  return cells;
}

export function gridRows(
  items: DashboardItems,
  layout: DashboardResult['layout'],
  device: Device,
  responsive: DashboardResult['responsive'],
) {
  function row(panels: string[], group?: Group) {
    const settings = (id: string) => responsive?.[id]?.[device];
    const hidden = panels.filter((id) => settings(id)?.hidden);
    const ids = panels.filter((id) => !settings(id)?.hidden);
    ids.sort((a, b) => (settings(a)?.order ?? 0) - (settings(b)?.order ?? 0));
    const phone = device === 'phone';
    const positions = Object.fromEntries(
      ids.flatMap((id) => {
        const base = !phone && layout && Object.hasOwn(layout, id) ? layout[id] : undefined;
        const cell = settings(id)?.layout ?? base;
        return cell ? [[id, cell]] : [];
      }),
    );
    return {
      group,
      ids,
      hidden,
      cells: arrange(ids, positions, phone),
      hasLayout: Object.keys(positions).length > 0,
    };
  }
  const rows: ReturnType<typeof row>[] = [];
  let direct: string[] = [];
  function flush() {
    if (direct.length) rows.push(row(direct));
    direct = [];
  }
  for (const item of items) {
    if (item.group) {
      flush();
      rows.push(row(item.group.panels, item.group));
    } else if (item.panel) direct.push(item.panel);
  }
  flush();
  return rows;
}

export function patchDevice(
  panel: Panel,
  device: Device,
  patch: NonNullable<Panel['responsive']>[Device],
): Panel {
  return {
    ...panel,
    responsive: { ...panel.responsive, [device]: { ...panel.responsive?.[device], ...patch } },
  };
}

// Перетаскиваемая панель занимает выбранное место первой, сдвигая соседей вниз.
export function position(
  def: Definition,
  row: ReturnType<typeof gridRows>[number],
  id: string,
  next: DashboardLayout,
  device: Device,
) {
  const layouts = Object.fromEntries(row.cells);
  layouts[id] = next;
  const cells = arrange([id, ...row.ids.filter((key) => key !== id)], layouts);
  return {
    ...def,
    panels: def.panels.map((panel) => {
      const cell = cells.get(panel.id);
      if (!cell || (panel.id !== id && row.cells.get(panel.id)?.y === cell.y)) return panel;
      return patchDevice(panel, device, { layout: { ...cell, y: Math.min(999, cell.y) } });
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

export function keysOf(items: DashboardItems = []) {
  return items.flatMap(({ panel, group }) => (panel ? [panel] : (group?.panels ?? [])));
}

export function commonReceived(
  keys: string[],
  panels: ReadonlyMap<string, { received?: Date; error?: string }>,
) {
  const first = panels.get(keys[0] ?? '')?.received;
  if (!first || keys.length < 2) return;
  return keys.every((key) => {
    const panel = panels.get(key);
    return !panel?.error && panel?.received?.getTime() === first.getTime();
  })
    ? first
    : undefined;
}
