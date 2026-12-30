import type { DashboardItems, DashboardResult } from '../../../shared/api';
import type { Values } from './filters';

const limit = 10;
export type Instance = { id: string; label: string; repeat: { id: string; value: string } };

export function panelTitle(board: DashboardResult, id: string) {
  return board.titles && Object.hasOwn(board.titles, id) ? board.titles[id] || id : id;
}

export function hasRepeat(board: DashboardResult) {
  const repeats = (item: DashboardItems[number]) => item.group?.repeat;
  return (
    !!board.repeat ||
    board.items.some(repeats) ||
    board.tabs.some((tab) => tab.items?.some(repeats))
  );
}

export function expand(
  board: DashboardResult,
  options: DashboardResult['options'] | undefined,
  applied: Values,
  panelName = (id: string) => panelTitle(board, id),
) {
  const instances = new Map<string, Instance>();
  const labels = new Map<string, string>();
  const messages = new Map<string, string[]>();
  const layout = { ...board.layout };
  const responsive = { ...board.responsive };

  function copies(id: string, variable: string, tab: string) {
    const selected = Object.hasOwn(applied, variable) ? applied[variable] : undefined;
    const allowed =
      selected === undefined ? undefined : new Set(Array.isArray(selected) ? selected : [selected]);
    const list = options && Object.hasOwn(options, variable) ? options[variable] : undefined;
    const values = [...new Set(list)].filter((value) => !allowed || allowed.has(value));
    if (!values.length || values.length > limit) {
      let message = 'Нет значений для повторения.';
      if (!options) message = 'Загружаем варианты…';
      else if (!list) message = 'Список недоступен.';
      else if (values.length > limit)
        message = `Показано ${limit} из ${values.length}. Уточните фильтр ${variable}.`;
      messages.set(tab, [...(messages.get(tab) ?? []), id + ' — ' + message]);
    }
    return values.slice(0, limit).map((value) => {
      const repeat = { id: variable, value };
      const key = (name: string) => JSON.stringify([name, variable, value]);
      const label = (name: string) => name + ' · ' + (value || '(пусто)');
      function panel(name: string) {
        const k = key(name);
        instances.set(k, { id: name, label: label(panelName(name)), repeat });
        if (Object.hasOwn(layout, name)) layout[k] = layout[name]!;
        if (Object.hasOwn(responsive, name)) responsive[k] = responsive[name]!;
        return k;
      }
      return { panel, key: key(id), label: label(id) };
    });
  }

  function items(source: DashboardItems = [], tab = ''): DashboardItems {
    function panels(id: string) {
      const variable =
        board.repeat && Object.hasOwn(board.repeat, id) ? board.repeat[id] : undefined;
      return variable ? copies(id, variable, tab).map((copy) => copy.panel(id)) : [id];
    }
    const result: DashboardItems = [];
    for (const { panel, group } of source) {
      if (group?.repeat) {
        for (const copy of copies(group.id, group.repeat, tab)) {
          labels.set(copy.key, copy.label);
          result.push({ group: { ...group, id: copy.key, panels: group.panels.map(copy.panel) } });
        }
      } else if (group) result.push({ group: { ...group, panels: group.panels.flatMap(panels) } });
      else if (panel) for (const key of panels(panel)) result.push({ panel: key });
    }
    return result;
  }
  return {
    items: items(board.items),
    tabs: board.tabs.map((tab) => ({ ...tab, items: items(tab.items, tab.id) })),
    layout,
    responsive,
    instances,
    labels,
    messages,
  };
}
