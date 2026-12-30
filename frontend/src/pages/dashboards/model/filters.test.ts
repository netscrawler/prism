import { expect, it } from 'vitest';
import { filterSummary, sameFilters } from './filters';

it('возврат значений снимает правки независимо от порядка полей', () => {
  const values = { city: ['Рязань'], cost: 0, paid: false };
  expect(sameFilters(values, { paid: false, cost: 0, city: ['Рязань'] })).toBe(true);
  expect(sameFilters(values, { ...values, city: ['Москва'] })).toBe(false);
  expect(sameFilters(values, { ...values, cost: '0' })).toBe(false);
  expect(sameFilters(values, { city: ['Рязань'], cost: 0 })).toBe(false);
});

it('подписывает пустой вариант, ноль и выключенный фильтр', () => {
  expect(filterSummary({ city: ['Рязань', ''], cost: 0, paid: false })).toBe(
    'city — Рязань, (пусто) · cost — 0 · paid — Нет',
  );
  expect(filterSummary({})).toBe('Без фильтров');
});
