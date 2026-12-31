import { expect, it } from 'vitest';
import type { DashboardResult } from '../../../shared/api';
import {
  panelSummary,
  compactSummary,
  panelNames,
  excludedFilters,
  filterSummary,
  sameFilters,
} from './filters';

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

it('срез таблицы ограничен областью фильтров и конкретным повтором', () => {
  const board: DashboardResult = {
    name: 'Заказы',
    items: [{ panel: 'total' }],
    tabs: [{ id: 'today', items: [{ group: { id: 'g', panels: ['orders', 'sales'] } }] }],
    filters: [
      { id: 'city', type: 'multi', scope: 'dashboard', exclude: ['total'] },
      { id: 'paid', type: 'toggle', scope: 'tab', target: 'today' },
      { id: 'min', type: 'number', scope: 'group', target: 'g' },
      { id: 'status', type: 'text', scope: 'panel', target: 'orders' },
    ],
    panels: {},
    options: {},
    option_warnings: {},
  };
  const values = { city: ['Москва', 'Рязань'], paid: false, min: 0, status: 'Новые' };
  expect(panelSummary(board, 'orders', values, { id: 'city', value: 'Рязань' })).toBe(
    'city — Рязань · +3',
  );
  expect(panelSummary(board, 'sales', values)).toBe('city — Москва, Рязань · +2');
  expect(panelSummary(board, 'total', values)).toBe('');
  expect(panelSummary(board, 'orders', {})).toBe('');
});

it('в телевизоре период остаётся видимым рядом с городами конкретной панели', () => {
  const board: DashboardResult = {
    name: 'План',
    tabs: [],
    items: [{ panel: 'sales' }],
    panels: {},
    options: {},
    option_warnings: {},
    filters: [
      { id: 'city', type: 'multi', scope: 'dashboard', exclude: ['total'] },
      { id: 'period', type: 'period', scope: 'panel', target: 'sales' },
    ],
  };
  const values = { city: ['Москва', 'Рязань', 'Казань'], period: ['2026-12-01', '2026-12-31'] };
  expect(panelSummary(board, 'sales', values, undefined, true)).toBe(
    'city — Москва, Рязань и ещё 1 · period — 2026-12-01 … 2026-12-31',
  );
  expect(panelSummary(board, 'sales', values, { id: 'city', value: 'Казань' }, true)).toBe(
    'city — Казань · period — 2026-12-01 … 2026-12-31',
  );
  expect(panelSummary(board, 'total', values, undefined, true)).toBe('Без фильтров');
});
