import { expect, it } from 'vitest';
import { importRenames } from './renameImport';

const id = { from: 'id', to: 'номер' };
const amount = { from: 'amount', to: 'total' };

it.each([
  ['json', '{"id":"номер","amount":"total"}'],
  ['json', '[{"from":"id","to":"номер"},{"old":"amount","new":"total"}]'],
  ['json', '[{"source":"id","target":"номер"},{"from":"amount","to":"total"}]'],
  ['CSV', '\uFEFFold,new\r\nid,номер\r\namount,total\r\n'],
  ['csv', 'source,target\nid,номер\namount,total'],
  ['csv', 'id,номер\namount,total'],
  ['yaml', '# Поля заказов\nid: номер\n"amount": "total"'],
  ['yml', "id: 'номер'\namount: total"],
])('импортирует пары из %s', async (ext, text) => {
  expect(await importRenames(new File([text], 'fields.' + ext), [])).toEqual([id, amount]);
});

it('добавляет только новые имена, сохраняет запятые и кавычки CSV', async () => {
  const csv = 'from,to\nid,ignored\n"a,b","c""d"\n"a,b",ignore';
  const current = [id];
  expect(await importRenames(new File([csv], 'fields.csv'), current)).toEqual([
    id,
    { from: 'a,b', to: 'c"d' },
  ]);
  expect(current).toEqual([id]);
});

it.each([
  ['json', '{'],
  ['json', 'null'],
  ['json', '{"id":1}'],
  ['json', '[{"from":"id","new":"name"}]'],
  ['csv', 'from,to'],
  ['csv', 'a,b\nc,'],
  ['csv', 'a,b,c'],
  ['csv', 'a,"b'],
  ['yaml', '# только комментарий'],
  ['yaml', 'a:\n  b: c'],
  ['yml', 'a: [b, c]'],
  ['yaml', 'id: order_id\n  amount: total'],
  ['txt', 'a,b'],
])('отклоняет ошибочный %s целиком', async (ext, text) => {
  const current = [id];
  await expect(importRenames(new File([text], 'data.' + ext), current)).rejects.toThrow(/[а-я]/);
  expect(current).toEqual([id]);
});

it('проверяет UTF-8 и размер до разбора', async () => {
  const invalid = new File([new Uint8Array([0xff, 44, 98])], 'invalid.csv');
  await expect(importRenames(invalid, [])).rejects.toThrow('UTF-8');
  const text = 'a,b'.padEnd(100 * 1024);
  expect(await importRenames(new File([text], 'max.csv'), [])).toEqual([{ from: 'a', to: 'b' }]);
  await expect(importRenames(new File([text + ' '], 'big.csv'), [])).rejects.toThrow('100 КиБ');
});

it('сохраняет двоеточие в имени и исключает комментарий YAML', async () => {
  const file = new File(['"old:key": new\namount: total\t# comment'], 'names.yaml');
  expect(await importRenames(file, [])).toEqual([{ from: 'old:key', to: 'new' }, amount]);
});
