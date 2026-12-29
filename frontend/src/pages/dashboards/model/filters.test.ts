import { expect, it } from 'vitest';
import type { DashboardFilterField } from '../../../shared/api';
import { changeFilter, validFilters } from './filters';

const fields: DashboardFilterField[] = [
  { id: 'store', type: 'multi', scope: 'panel', target: 'orders', depends_on: ['city'] },
  { id: 'city', type: 'single', scope: 'dashboard', depends_on: ['region'] },
  { id: 'region', type: 'text', scope: 'dashboard' },
  { id: 'count', type: 'number', scope: 'dashboard' },
  { id: 'cost', type: 'range', scope: 'dashboard' },
  { id: 'day', type: 'date', scope: 'dashboard' },
  { id: 'period', type: 'period', scope: 'dashboard' },
  { id: 'paid', type: 'toggle', scope: 'dashboard' },
];

it('проверяет восстановленные значения без преобразования нуля, false и дат', () => {
  expect(validFilters(fields, {})).toBe(true);
  expect(
    validFilters(fields, {
      store: ['a', 'b'],
      city: 'Москва',
      region: 'Центр',
      count: 0,
      cost: [-0.5, 0],
      day: '2024-02-29',
      period: ['2026-01-01', '2026-01-01'],
      paid: false,
    }),
  ).toBe(true);
  for (const invalid of [
    null,
    [],
    'x',
    { unknown: true },
    { city: [] },
    { store: [] },
    { store: ['a', 1] },
    { paid: 'false' },
    { count: '0' },
    { count: Infinity },
    { count: Number.MAX_SAFE_INTEGER + 1 },
    { cost: [1, Number.MAX_SAFE_INTEGER + 1] },
    { region: false },
    { cost: [3] },
    { cost: [3, 2] },
    { cost: [null, 2] },
    { day: '2025-02-29' },
    { day: '2025-13-01' },
    { period: ['2026-01-02', '2026-01-01'] },
    { period: ['2026-01-01', '2026-01-01T10:00:00Z'] },
  ])
    expect(validFilters(fields, invalid)).toBe(false);
});

it('очищает всех потомков при смене и удалении родителя независимо от порядка полей', () => {
  const values = { region: 'Центр', city: 'Москва', store: ['a'], paid: false };
  expect(changeFilter(fields, values, 'region', 'Юг')).toEqual({ region: 'Юг', paid: false });
  expect(changeFilter(fields, values, 'region', undefined)).toStrictEqual({ paid: false });
  expect(changeFilter(fields, values, 'city', undefined)).toStrictEqual({
    region: 'Центр',
    paid: false,
  });
});
