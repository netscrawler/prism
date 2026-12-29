import { expect, it } from 'vitest';
import { bySchema, objectKey, selectSQL, type Relation } from './catalog';

const orders: Relation = {
  schema: 'sales.eu',
  name: 'За"казы',
  kind: 'view',
  description: 'Оплаченные покупки',
  columns: [
    { name: 'order id', type: 'integer', description: 'Номер заказа' },
    { name: 'total".rub', type: 'numeric' },
  ],
};
const other = { ...orders, schema: 'sales', name: 'eu.За"казы' };

it('ищет объекты по схеме, именам и описаниям без учёта регистра', () => {
  for (const search of [' SALES ', 'за"к', 'ПОКУПКИ', 'ORDER', 'номер']) {
    expect(bySchema([orders], search).get(orders.schema)).toEqual([orders]);
  }
  expect(bySchema([orders], 'нет').size).toBe(0);
});

it('оставляет в личном списке только доступные объекты в порядке списка', () => {
  const next = { ...orders, name: 'next' };
  const keys = [objectKey(next), objectKey(other), objectKey(orders)];
  expect(bySchema([orders, next], '', keys).get(orders.schema)).toEqual([next, orders]);
  expect(bySchema([orders], '', [objectKey(other)]).size).toBe(0);
  expect(bySchema([orders], '', []).size).toBe(0);
});

it('цитирует каждое имя отдельно и исключает отсутствующие колонки', () => {
  expect(selectSQL(orders, ['total".rub', 'old'])).toBe(
    'SELECT "total"".rub" FROM "sales.eu"."За""казы";',
  );
  expect(selectSQL(orders, ['order id', 'total".rub'])).toBe(
    'SELECT "order id", "total"".rub" FROM "sales.eu"."За""казы";',
  );
  expect(selectSQL(orders, ['old'])).toBe('');
  expect(selectSQL(orders, [])).toBe('');
});
