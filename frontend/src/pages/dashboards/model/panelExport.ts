import { panelTitle, type Instance, type Values } from '../../../features/dashboard-filters';
import type { DashboardResult } from '../../../shared/api';
import { filterSummary } from './filters';
import { keysOf } from './grid';

export function panelExport(
  result: DashboardResult,
  values: Values,
  key: string,
  instance: Instance | undefined,
  guest: boolean,
  openedAt = new Date(),
  position?: number,
) {
  const panel = instance?.id ?? key;
  const tab = result.tabs.find(({ items }) => keysOf(items).includes(panel));
  const group = (tab?.items ?? result.items).find((item) =>
    item.group?.panels.includes(panel),
  )?.group;
  const targets = { dashboard: undefined, tab: tab?.id, group: group?.id, panel };
  const applied: Values = Object.create(null);
  const notes: string[] = [];
  for (const { id, scope, target, exclude } of result.filters ?? []) {
    if (targets[scope] !== target) continue;
    const repeat = instance?.repeat;
    if (repeat?.id !== id && !Object.hasOwn(values, id)) continue;
    if (exclude?.includes(panel)) notes.push('Без фильтра «' + id + '»');
    else applied[id] = repeat?.id === id ? repeat.value : values[id];
  }

  const filtered = Object.keys(applied).length > 0;
  if (filtered) notes.unshift(filterSummary(applied));
  if (guest) notes.push('Действуют условия ссылки');
  const slice = notes.join(' · ') || 'Без фильтров';

  const title = panelTitle(result, panel);
  const safeTitle = title
    .replace(/[^\p{L}\p{N} _-]+/gu, ' ')
    .trim()
    .slice(0, 32);
  const name = safeTitle && safeTitle !== panel ? safeTitle + ' · ' + panel : panel;
  const label = filtered ? 'с отбором' : guest ? 'по ссылке' : 'без отбора';
  const copy = instance && position ? ' №' + position : '';
  const time = openedAt.toISOString().replaceAll(':', '-');
  return {
    key,
    title: instance?.label ?? (title === panel ? panel : title + ' · ' + panel),
    slice,
    filename: name + copy + ' · ' + label + ' · ' + time + '.csv',
  };
}
