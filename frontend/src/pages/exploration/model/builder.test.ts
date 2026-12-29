import { expect, it } from 'vitest';
import { buildSQL, draftQuery, isBuilderQuery, outputColumns, type BuilderQuery } from './builder';

const query: BuilderQuery = {
  source: { kind: 'postgres', connection: 'sales', schema: 'public', table: 'or"ders' },
  steps: [
    { kind: 'columns', columns: ['отдел', 'цена', 'шт', 'ста"тус'] },
    {
      kind: 'filter',
      condition: {
        logic: 'AND',
        conditions: [
          { column: 'цена', op: '>', value: '0' },
          {
            logic: 'OR',
            conditions: [
              { column: 'ста"тус', op: '=', value: "'; DELETE FROM orders; --" },
              { column: 'ста"тус', op: 'IS NULL', value: '' },
            ],
          },
        ],
      },
    },
    {
      kind: 'calculate',
      column: 'цена',
      op: '*',
      operand: 'column',
      value: 'шт',
      alias: 'стоимость',
    },
    {
      kind: 'group',
      columns: ['отдел'],
      aggregates: [
        { fn: 'SUM', column: 'стоимость', alias: 'сумма' },
        { fn: 'COUNT', column: '', alias: 'заказы' },
      ],
    },
    { kind: 'sort', column: 'сумма', direction: 'DESC' },
    { kind: 'limit', count: 5 },
  ],
};

it('строит запрос по отделам, отделяет значения фильтров от SQL и выводит колонки', () => {
  expect(isBuilderQuery(query)).toBe(true);
  const { sql, params } = buildSQL(query);
  expect(sql).toContain('SELECT "отдел", "цена", "шт", "ста""тус" FROM "public"."or""ders"');
  expect(sql).toContain('WHERE ("цена" > @p1 AND ("ста""тус" = @p2 OR "ста""тус" IS NULL))');
  expect(params).toEqual({ p1: '0', p2: "'; DELETE FROM orders; --" });
  expect(sql).not.toContain('DELETE');
  expect(sql).toContain('"цена" * "шт" AS "стоимость"');
  expect(sql).toContain('SELECT "отдел", SUM("стоимость") AS "сумма", COUNT(*) AS "заказы"');
  expect(sql).toMatch(/GROUP BY "отдел"\s+ORDER BY "сумма" DESC\s+LIMIT 5$/);
  expect(outputColumns([], query.steps)).toEqual(['отдел', 'сумма', 'заказы']);
});

it('выполняет только выбранные шаги в DuckDB', () => {
  const { sql } = buildSQL({
    source: { kind: 'duckdb', table: 'result_1' },
    steps: query.steps.slice(0, 2),
  });
  expect(sql).toContain('FROM "result_1"');
  expect(sql).toContain('"цена" > $p1');
  expect(sql).not.toContain('GROUP BY');
  expect(outputColumns([], query.steps.slice(0, 3))).toEqual([
    'отдел',
    'цена',
    'шт',
    'ста"тус',
    'стоимость',
  ]);
});

it('применяет лимит до следующего шага и сохраняет точное число', () => {
  const { sql } = buildSQL({
    source: query.source,
    steps: [
      { kind: 'limit', count: 2 },
      {
        kind: 'calculate',
        column: 'цена',
        op: '+',
        operand: 'number',
        value: '9007199254740993',
        alias: 'итог',
      },
      { kind: 'sort', column: 'итог', direction: 'ASC' },
    ],
  });
  expect(sql).toContain('9007199254740993');
  expect(sql.indexOf('LIMIT 2')).toBeLessThan(sql.indexOf('ORDER BY'));
});

it('отклоняет повреждённые или незаполненные шаги до отправки', () => {
  for (const step of [
    { kind: 'sort', column: 'отдел', direction: 'ASC; DELETE' },
    { kind: 'filter', condition: { logic: 'OR', conditions: [null] } },
    { kind: 'group', columns: [], aggregates: [{ fn: 'SQL', column: '', alias: 'x' }] },
    { kind: 'columns', columns: [null] },
    { kind: 'limit', count: '1' },
    { kind: 'custom' },
  ]) {
    const value = { source: query.source, steps: [step] };
    expect(isBuilderQuery(value)).toBe(false);
    expect(() => buildSQL(value as BuilderQuery)).toThrow();
  }
  for (const step of [
    { kind: 'limit', count: -3 },
    { kind: 'columns', columns: [] },
    { kind: 'group', columns: [], aggregates: [] },
    { kind: 'filter', condition: { logic: 'OR', conditions: [] } },
    {
      kind: 'calculate',
      column: 'цена',
      op: '+',
      operand: 'number',
      value: '0; SELECT 1',
      alias: 'итог',
    },
  ] as BuilderQuery['steps'])
    expect(() => buildSQL({ source: query.source, steps: [step] })).toThrow();
});

it('не записывает значения чувствительных фильтров в черновик и открытые параметры истории', () => {
  const input: BuilderQuery = {
    source: query.source,
    steps: [
      {
        kind: 'filter',
        condition: { logic: 'OR', conditions: [{ column: 'api_token', op: '=', value: 'hidden' }] },
      },
    ],
  };
  expect(buildSQL(input).params).toEqual({ secret_p1: 'hidden' });
  expect(JSON.stringify(draftQuery(input))).not.toContain('hidden');
  expect(() => buildSQL(draftQuery(input))).toThrow('api_token');
});

it('не позволяет затенить исходную колонку или создать два агрегата с одним именем', () => {
  const source = { kind: 'duckdb', table: 'result_1' } as const;
  expect(() =>
    buildSQL({ source, steps: [{ kind: 'columns', columns: ['Цена', 'цена'] }] }),
  ).not.toThrow();
  expect(() =>
    buildSQL(
      {
        source,
        steps: [
          {
            kind: 'calculate',
            column: 'price',
            operand: 'number',
            op: '*',
            value: '2',
            alias: 'Price',
          },
        ],
      },
      ['price'],
    ),
  ).toThrow('уникальными');
  const count = { fn: 'COUNT', column: '', alias: 'Количество' } as const;
  expect(() =>
    buildSQL({ source, steps: [{ kind: 'group', columns: [], aggregates: [count, count] }] }),
  ).toThrow('уникальными');
});
