import { expect, it } from 'vitest';
import { compactSummary, panelNames, excludedFilters, filterSummary, sameFilters } from './filters';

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

it('учитывает только применённые исключения, включая ноль и выключенный фильтр', () => {
  const fields = ['paid', 'cost', 'city'].map((id) => ({ id, exclude: ['total'] }));
  const values = { paid: false, cost: 0 };
  expect(excludedFilters(fields, values, 'total')).toEqual(['paid', 'cost']);
  expect(excludedFilters(fields, values, 'orders')).toEqual([]);
});

it('различает совпадающие заголовки, в том числе с именем по умолчанию', () => {
  const name = panelNames([
    ['a', 'b'],
    ['b', undefined],
    ['c', 'Продажи'],
  ]);
  expect([name('a'), name('b'), name('c')]).toEqual(['b · a', 'b', 'Продажи']);
});

it('в сводке считает остальные условия отдельно от выбранных городов', () => {
  expect(compactSummary({})).toBe('Без фильтров');
  expect(compactSummary({ city: ['Москва', 'Самара'], sum: 0, paid: false })).toBe(
    'city — Москва, Самара · +2',
  );
  expect(compactSummary({ city: ['Москва', 'Рязань', 'Самара'] })).toBe(
    'city — Москва, Рязань и ещё 1',
  );
});

it('длинное значение не вытесняет число остальных условий', () => {
  expect(compactSummary({ city: 'Р'.repeat(2400), sum: 0 })).toMatch(/^city — Р{56}… · \+1$/);
});
