import { expect, test } from 'vitest';
import type { DashboardResult } from '../../../shared/api';
import { expand } from './repeat';

const board: DashboardResult = {
  name: 'Продажи',
  items: [{ panel: 'orders' }, { panel: 'total' }],
  tabs: [{ id: 'tab', items: [{ group: { id: 'g', panels: ['a', 'b'], repeat: 'city' } }] }],
  repeat: { orders: 'city' },
  filters: [{ id: 'city', type: 'multi', scope: 'dashboard' }],
  layout: { orders: { x: 1, y: 0, w: 4, h: 3 } },
  responsive: { a: { phone: { hidden: true } } },
  panels: {},
  options: {},
  option_warnings: {},
};

test('Для каждого значения группа и панель наследуют макет и свой отбор', () => {
  const view = expand(board, { city: ['Б', 'А', 'В', 'А'] }, { city: ['А', 'Б'], text: 'чай' });
  const ids = view.items.map((item) => item.panel!);
  expect(ids[2]).toBe('total');
  expect(view.instances.get(ids[0]!)).toMatchObject({
    id: 'orders',
    repeat: { id: 'city', value: 'Б' },
  });
  expect(view.layout[ids[1]!]).toEqual(board.layout!.orders);
  const groups = view.tabs[0]!.items!.map((item) => item.group!);
  expect(groups).toHaveLength(2);
  expect(groups[0]!.id).not.toBe(groups[1]!.id);
  const [a, b] = groups[1]!.panels;
  expect(view.responsive[a!]?.phone?.hidden).toBe(true);
  expect(view.instances.get(b!)?.repeat).toEqual({ id: 'city', value: 'А' });
});

test('Пустой список, лимит и стабильные ключи при обновлении', () => {
  const show = (city: string[]) => expand(board, { city }, {});
  expect(show([]).items).toEqual([{ panel: 'total' }]);
  expect(show([]).messages.get('')?.[0]).toContain('Нет значений');
  const list = Array.from({ length: 11 }, (_, i) => String(i));
  expect(show(list.slice(1)).messages.size).toBe(0);
  const view = show(list);
  expect(view.items).toHaveLength(11);
  expect(view.tabs[0]?.items).toHaveLength(10);
  expect(view.messages.get('')?.[0]).toContain('10 из 11');
  expect(show(['1', 'новый']).items[0]).toEqual(view.items[1]);
});

test('Заголовок библиотеки сохраняет значение повтора и ID запроса', () => {
  const view = expand({ ...board, titles: { orders: 'Продажи' } }, { city: ['Б'] }, {});
  expect(view.instances.get(view.items[0]!.panel!)).toMatchObject({
    id: 'orders',
    label: 'Продажи · Б',
  });
});

test('повтор группы сохраняет различимые названия из сводки фильтра', () => {
  const view = expand(board, { city: ['Рязань'] }, {}, (id) => 'Продажи · ' + id);
  const keys = view.tabs[0]!.items[0]!.group!.panels;
  expect(keys.map((key) => view.instances.get(key)?.label)).toEqual([
    'Продажи · a · Рязань',
    'Продажи · b · Рязань',
  ]);
});
