import { expect, it } from 'vitest';
import { panelNames, excludedFilters, filterSummary, sameFilters } from './filters';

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
