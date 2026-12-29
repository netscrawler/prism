import { expect, it } from 'vitest';
import type { GetExplorationResultResponse as Table } from '../../../shared/api';
import { comparison } from './comparison';
import { preserveNumber } from './numbers';

function table(schema: Record<string, string>, rows: Table['rows']): Table {
  return { columns: Object.entries(schema).map(([name, type]) => ({ name, type })), rows };
}

it('сравнивает колонки по именам, а строки только по общим полям', () => {
  const model = comparison(
    table({ id: 'integer', old: 'string', n: 'integer' }, [
      [1, 'x', 2],
      [2, 'y', 3],
    ]),
    table({ n: 'number', id: 'integer', extra: 'string' }, [
      [3, 2, 'a'],
      [2, 1, 'b'],
    ]),
  );
  expect(model.schema).toEqual([
    { name: 'old', before: 'string' },
    { name: 'n', before: 'integer', after: 'number' },
    { name: 'extra', after: 'string' },
  ]);
  expect(model.common).toEqual(['id', 'n']);
  expect(model.compare(['id'], 'n')).toEqual({ rows: [] });
});

it('различает составные ключи, NULL и ноль, вычисляет изменение от базы', () => {
  const schema = { a: 'string', b: 'string', n: 'number' };
  const model = comparison(
    table(schema, [
      ['a|b', 'c', 80],
      ['a', 'b|c', 0],
      ['a', 'c', null],
      ['x', 'c', 1],
    ]),
    table(schema, [
      ['a', 'c', 0],
      ['a|b', 'c', 60],
      ['a', 'b|c', 5],
      ['y', 'c', 1],
    ]),
  );
  expect(model.compare(['a'], 'n')).toMatchObject({ error: expect.any(String), rows: [] });
  expect(model.compare(['a', 'b'], 'n').rows).toMatchObject([
    { kind: 'changed', key: ['a|b', 'c'], delta: -20, percent: -25 },
    { kind: 'changed', key: ['a', 'b|c'], delta: 5, percent: null },
    { kind: 'changed', before: { n: null }, after: { n: 0 }, delta: null, percent: null },
    { kind: 'removed', before: { a: 'x' }, delta: null, percent: null },
    { kind: 'added', after: { a: 'y' }, delta: null, percent: null },
  ]);
});

it('сохраняет типы ключа и точные числа при чтении и скачивании', () => {
  const rows = JSON.parse(
    '[[9007199254740992,1],[9007199254740993,2],["9007199254740993",3]]',
    preserveNumber,
  );
  const schema = { id: 'integer', n: 'number' };
  const model = comparison(table(schema, rows), table(schema, [rows[2], rows[0]]));
  const result = model.compare(['id'], 'n');
  expect(result.rows).toHaveLength(1);
  expect(JSON.stringify(result.rows[0])).toContain('"id":9007199254740993');
});

it('не сопоставляет строки без общих полей или при повторном ключе справа', () => {
  const a = table({ id: 'string' }, [['a']]);
  for (const b of [table({ n: 'number' }, []), table({ id: 'string' }, [['a'], ['a']])]) {
    expect(comparison(a, b).compare(['id'], '')).toMatchObject({
      error: expect.any(String),
      rows: [],
    });
  }
});

it('не теряет одноимённые колонки при построении записей', () => {
  const a = table({ id: 'integer' }, [[1]]);
  const b = { columns: [...a.columns, ...a.columns], rows: [[1, 2]] };
  expect(comparison(a, b).compare(['id'], '')).toMatchObject({
    error: expect.any(String),
    rows: [],
  });
});

it('суммирует по времени и совмещает по смещению, оставляя пробелы в обоих периодах', () => {
  const schema = { day: 'string', n: 'number' };
  const model = comparison(
    table(schema, [
      ['2026-03-03', 0],
      ['2026-03-01', 2],
      ['2026-03-01', 3],
      [null, 100],
    ]),
    table(schema, [
      ['2026-04-01', 6],
      ['2026-04-02', 4],
      ['2026-04-03', null],
    ]),
  );
  expect(model.metrics).toEqual(['n']);
  expect(model.dates).toEqual(['day']);
  expect(model.periods('day', 'n')).toEqual([
    {
      offset: 0,
      beforeDate: '2026-03-01',
      afterDate: '2026-04-01',
      before: 5,
      after: 6,
      delta: 1,
      percent: 20,
    },
    {
      offset: 86400000,
      beforeDate: null,
      afterDate: '2026-04-02',
      before: null,
      after: 4,
      delta: null,
      percent: null,
    },
    {
      offset: 172800000,
      beforeDate: '2026-03-03',
      afterDate: '2026-04-03',
      before: 0,
      after: null,
      delta: null,
      percent: null,
    },
  ]);
});

it('считает разницу и суммы целых до преобразования в число для графика', () => {
  const schema = { id: 'string', day: 'date', n: 'integer' };
  const a = table(
    schema,
    JSON.parse(
      '[["a","2026-03-01",9007199254740992],["b","2026-03-01",1],["c","2026-03-02",0]]',
      preserveNumber,
    ),
  );
  const b = table(
    schema,
    JSON.parse(
      '[["a","2026-04-01",9007199254740993],["b","2026-04-01",1],["c","2026-04-02",9007199254740993]]',
      preserveNumber,
    ),
  );
  const model = comparison(a, b);
  const changes = model.compare(['id'], 'n');
  expect(changes.rows).toMatchObject([
    { delta: 1, percent: 100 / 9007199254740992 },
    { delta: 0, percent: 0 },
    { delta: '9007199254740993', percent: null },
  ]);
  const points = model.periods('day', 'n');
  expect(points).toMatchObject([
    { before: '9007199254740993', after: '9007199254740994', delta: 1 },
    { before: 0, after: '9007199254740993', delta: '9007199254740993' },
  ]);
  expect(() => JSON.stringify({ changes, points })).not.toThrow();
});

it('не предлагает поля периодов для неоднозначной схемы', () => {
  const a = table({ n: 'integer', day: 'date' }, [[1, '2026-03-01']]);
  const b = { columns: [...a.columns, a.columns[0]!], rows: [[1, '2026-04-01', 2]] };
  const model = comparison(a, b);
  expect(model.metrics).toEqual([]);
  expect(model.dates).toEqual([]);
  expect(model.periods('day', 'n')).toEqual([]);
});

it('не объединяет разные моменты внутри одной миллисекунды', () => {
  const schema = { day: 'timestamp', n: 'integer' };
  const a = table(schema, [
    ['2026-03-01 10:00:00.123456', 1],
    ['2026-03-01 10:00:00.123457', 2],
  ]);
  const b = table(schema, [
    ['2026-04-01T10:00:00.000000001Z', 3],
    ['2026-04-01T10:00:00.000000002Z', 4],
    ['2026-04-01T10:00:00.000001001Z', 5],
  ]);
  expect(comparison(a, b).periods('day', 'n')).toMatchObject([
    { offset: 0, before: 1, after: 3 },
    { offset: 0.000001, before: null, after: 4 },
    { offset: 0.001, before: 2, after: 5 },
  ]);
});
