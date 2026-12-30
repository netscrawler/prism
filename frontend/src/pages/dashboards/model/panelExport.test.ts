import { expect, it, vi } from 'vitest';
import type { DashboardResult } from '../../../shared/api';
import { panelExport } from './panelExport';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const board: DashboardResult = {
  name: 'Динамика продаж',
  items: [{ panel: 'network' }],
  tabs: [{ id: 'day', items: [{ group: { id: 'sales', panels: ['orders'] } }] }],
  titles: { orders: 'Выручка', network: 'Выручка' },
  panels: {},
  options: { city: ['Москва', 'Рязань'] },
  option_warnings: {},
  filters: [
    { id: 'city', type: 'multi', scope: 'dashboard', exclude: ['network'] },
    { id: 'paid', type: 'toggle', scope: 'tab', target: 'day' },
    { id: 'cost', type: 'number', scope: 'group', target: 'sales' },
    { id: 'name', type: 'text', scope: 'panel', target: 'orders' },
  ],
};

it('учитывает охват и исключения, различает панели с одним заголовком', () => {
  const values = { city: ['Рязань'], paid: false, cost: 0, name: 'Закрыто' };
  const orders = panelExport(board, values, 'orders', undefined, false);
  const network = panelExport(board, values, 'network', undefined, false);
  expect(orders.title).toBe('Выручка · orders');
  expect(network.title).toBe('Выручка · network');
  expect(orders.slice).toBe('city — Рязань · paid — Нет · cost — 0 · name — Закрыто');
  expect(network.slice).toBe('Без фильтра «city»');
  expect(orders.filename).toMatch(/Выручка.*orders.*с отбором.*\.csv$/);
  expect(network.filename).toMatch(/Выручка.*network.*без отбора.*\.csv$/);
  expect(orders.filename).not.toMatch(/Закрыто|Рязань/);
});

it('в повторе учитывает только выбранный город и не переносит его в имя', () => {
  const repeat = { id: 'city', value: 'Рязань' };
  const instance = { id: 'orders', label: 'Выручка · Рязань', repeat };
  const result = panelExport(
    board,
    board.options,
    JSON.stringify(repeat),
    instance,
    false,
    new Date(0),
    2,
  );
  expect(result.filename).toContain('№2');
  expect(result.slice).toBe('city — Рязань');
  expect(result.filename).not.toMatch(/Москва|Рязань/);
});

it('учитывает ограничения ссылки и очищает имя файла', () => {
  const guest = { ...board, titles: { orders: '../Сумма: *?\n' } };
  const result = panelExport(guest, { secret: 'Скрыто' }, 'orders', undefined, true);
  expect(result.slice).toContain('ссылки');
  expect(result.slice).not.toMatch(/Скрыто|Без фильтров/);
  expect(result.filename).not.toMatch(/Скрыто|без отбора|[/:*?\n]|^\./);
});
