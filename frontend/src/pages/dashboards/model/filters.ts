import type { DashboardFilterField } from '../../../shared/api';
import type { Values } from '../../../features/dashboard-filters';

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
