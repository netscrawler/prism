import {
  validFilters,
  validNumber,
  type Values,
  type Instance,
} from '../../../features/dashboard-filters';
import type { DashboardFilterField } from '../../../shared/api';

export function mappedValues(
  params: Partial<Record<string, string>>,
  row: Record<string, string | number | null>,
) {
  const entries = Object.entries(params);
  if (!entries.length) return;
  const values: Record<string, string> = Object.create(null);
  for (const [name, field] of entries) {
    if (!field || !Object.hasOwn(row, field) || row[field] == null) return;
    const value = row[field];
    if (typeof value === 'number' && !validNumber(value)) return;
    values[name] = String(value);
  }
  return values;
}

export function filterValues(fields: DashboardFilterField[], input: Record<string, string>) {
  const values: Values = Object.create(null);
  for (const [id, value] of Object.entries(input)) {
    if (typeof value !== 'string') return;
    const type = fields.find((field) => field.id === id)?.type;
    switch (type) {
      case 'period':
        values[id] = [value, value];
        break;
      case 'multi':
        values[id] = [value];
        break;
      case 'toggle':
        if (value !== 'true' && value !== 'false') return;
        values[id] = value === 'true';
        break;
      case 'range':
      case 'number':
        if (!/^-?\d+(\.\d+)?([eE][+-]?\d+)?$/.test(value)) return;
        values[id] = type === 'range' ? [Number(value), Number(value)] : Number(value);
        break;
      default:
        values[id] = value;
    }
  }
  if (validFilters(fields, values)) return values;
}

export function externalLink(value: string) {
  if (!/^https?:\/\/[^/]/i.test(value) || /[\s\\]/.test(value) || !URL.canParse(value)) return;
  const url = new URL(value);
  if (!url.username && !url.password) return url.href;
}

export function exploration(
  dashboard_id: string,
  version: number,
  panel_id: string,
  filters: Values,
  repeat?: Instance['repeat'],
) {
  return { dashboard_id, version, panel_id, filters, repeat };
}
