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
