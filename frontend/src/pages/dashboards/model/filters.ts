import type { DashboardFilterField, DashboardResult } from '../../../shared/api';
import type { Instance, Values } from '../../../features/dashboard-filters';

export function sameFilters(draft: Values, applied: Values) {
  return (
    Object.keys(draft).length === Object.keys(applied).length &&
    Object.entries(draft).every(
      ([id, value]) =>
        Object.hasOwn(applied, id) && JSON.stringify(value) === JSON.stringify(applied[id]),
    )
  );
}

function label(value: unknown) {
  if (value === '') return '(пусто)';
  if (typeof value === 'boolean') return value ? 'Да' : 'Нет';
  return String(value ?? '…');
}

export function filterSummary(values?: Values | null) {
  return (
    Object.entries(values ?? {})
      .map(
        ([key, value]) =>
          key + ' — ' + (Array.isArray(value) ? value.map(label).join(', ') : label(value)),
      )
      .join(' · ') || 'Без фильтров'
  );
}

export function excludedFilters(
  fields: Pick<DashboardFilterField, 'id' | 'exclude'>[],
  applied: Values,
  panel: string,
) {
  return fields
    .filter(({ id, exclude }) => Object.hasOwn(applied, id) && exclude?.includes(panel))
    .map((field) => field.id);
}

export function panelNames(entries: [string, string | undefined][]) {
  const titles = new Map(entries);
  const seen = new Set<string>();
  const duplicates = new Set<string>();
  for (const [id, title] of titles) {
    const name = title || id;
    if (seen.has(name)) duplicates.add(name);
    seen.add(name);
  }
  return (id: string) => {
    const name = titles.get(id) || id;
    return name !== id && duplicates.has(name) ? name + ' · ' + id : name;
  };
}

export function compactSummary(values: Values) {
  const entries = Object.entries(values);
  const first = entries[0];
  if (!first) return 'Без фильтров';
  const [id, value] = first;
  const summary =
    Array.isArray(value) && value.length > 2
      ? filterSummary({ [id]: value.slice(0, 2) }) + ' и ещё ' + (value.length - 2)
      : filterSummary({ [id]: value });
  const brief = Array.from(summary);
  const text = brief.length > 64 ? brief.slice(0, 63).join('') + '…' : summary;
  return entries.length > 1 ? text + ' · +' + (entries.length - 1) : text;
}

export function panelSummary(
  board: DashboardResult,
  id: string,
  values: Values,
  repeat?: Instance['repeat'],
  detailed = false,
) {
  if (!repeat && !Object.keys(values).length) return detailed ? 'Без фильтров' : '';
  const tab = board.tabs.find((t) =>
    t.items?.some((item) => item.panel === id || item.group?.panels.includes(id)),
  );
  const group = (tab?.items ?? board.items).find((item) => item.group?.panels.includes(id))?.group;
  const targets = { tab: tab?.id, group: group?.id, panel: id };
  const applied: Values = Object.create(null);
  const conditions: string[] = [];
  for (const field of board.filters ?? []) {
    if (field.exclude?.includes(id)) continue;
    if (field.scope !== 'dashboard' && field.target !== targets[field.scope]) continue;
    const key = field.id;
    if (key !== repeat?.id && !Object.hasOwn(values, key)) continue;
    const value = key === repeat?.id ? repeat.value : values[key];
    if (!detailed) applied[key] = value;
    else if (Array.isArray(value) && (field.type === 'range' || field.type === 'period'))
      conditions.push(key + ' — ' + value.map(label).join(' … '));
    else if (Array.isArray(value) && value.length > 2)
      conditions.push(filterSummary({ [key]: value.slice(0, 2) }) + ' и ещё ' + (value.length - 2));
    else conditions.push(filterSummary({ [key]: value }));
  }
  if (detailed) return conditions.join(' · ') || 'Без фильтров';
  return Object.keys(applied).length ? compactSummary(applied) : '';
}
