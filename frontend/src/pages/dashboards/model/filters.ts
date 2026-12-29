import type { DashboardFilterField } from '../../../shared/api';

export type Values = Record<string, unknown>;

function day(value: unknown) {
  return (
    typeof value === 'string' &&
    /^\d{4}-\d{2}-\d{2}$/.test(value) &&
    new Date(value).toJSON() === value + 'T00:00:00.000Z'
  );
}

export function validNumber(value: unknown) {
  return Number.isFinite(value) && (!Number.isInteger(value) || Number.isSafeInteger(value));
}

function valid(type: DashboardFilterField['type'], value: unknown) {
  switch (type) {
    case 'text':
    case 'single':
      return typeof value === 'string';
    case 'multi':
      return (
        Array.isArray(value) && value.length > 0 && value.every((item) => typeof item === 'string')
      );
    case 'toggle':
      return typeof value === 'boolean';
    case 'number':
      return validNumber(value);
    case 'date':
      return day(value);
    case 'range':
    case 'period':
      return (
        Array.isArray(value) &&
        value.length === 2 &&
        value.every(type === 'range' ? validNumber : day) &&
        value[0] <= value[1]
      );
  }
}

export function validFilters(fields: DashboardFilterField[], values: unknown): values is Values {
  if (!values || typeof values !== 'object' || Array.isArray(values)) return false;
  const types = new Map(fields.map((field) => [field.id, field.type]));
  return Object.entries(values).every(([id, value]) => {
    const type = types.get(id);
    return type && valid(type, value);
  });
}

export function changeFilter(
  fields: DashboardFilterField[],
  values: Values,
  id: string,
  value: unknown,
): Values {
  const next = { ...values, [id]: value };
  if (value === undefined) delete next[id];
  const changed = new Set([id]);
  for (const parent of changed) {
    for (const field of fields) {
      if (field.depends_on?.includes(parent)) {
        delete next[field.id];
        changed.add(field.id);
      }
    }
  }
  return next;
}
