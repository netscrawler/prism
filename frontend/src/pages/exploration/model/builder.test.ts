import { expect, it } from 'vitest';
import {
  buildSQL,
  draftQuery,
  editStep,
  finishEdit,
  isBuilderQuery,
  outputColumns,
  type BuilderQuery,
} from './builder';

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

const join = {
  kind: 'join',
  type: 'INNER',
  source: { kind: 'postgres', connection: 'sales', schema: 'crm', table: 'clients' },
  left: 'buyer',
  right: 'id',
  fields: [{ column: 'full"name', alias: 'client' }],
} as const satisfies BuilderQuery['steps'][number];

const rank = {
  kind: 'window',
  fn: 'RANK',
  partition: 'client',
  order: 'amount',
  direction: 'DESC',
  alias: 'place',
} as const;

it('соединяет данные в PostgreSQL, ранжирует внутри групп и фильтрует результат', () => {
  const steps: BuilderQuery['steps'] = [
    join,
    rank,
    { kind: 'filter', condition: { column: 'place', op: '=', value: '1' } },
  ];
  const { sql, params } = buildSQL({ source: query.source, steps });
  expect(sql).toContain('lhs.*, rhs."full""name" AS "client"');
  expect(sql).toContain('INNER JOIN "crm"."clients" AS rhs ON lhs."buyer" = rhs."id"');
  expect(sql).toContain('RANK() OVER (PARTITION BY "client" ORDER BY "amount" DESC) AS "place"');
  expect(sql).toMatch(/WHERE "place" = @p1$/);
  expect(params).toEqual({ p1: '1' });
  expect(outputColumns(['amount', 'buyer'], steps)).toEqual(['amount', 'buyer', 'client', 'place']);
});

it('оборачивает шаги DuckDB в подзапрос и CTE, сохраняя параметры и колонки', () => {
  const source = { kind: 'duckdb', table: 'result_1' } as const;
  const steps: BuilderQuery['steps'] = [
    { ...join, type: 'LEFT', source: { kind: 'duckdb', table: 'result_2' } },
    { kind: 'filter', condition: { column: 'client', op: '=', value: 'Алиса' } },
    { kind: 'subquery', alias: 'вы"борка' },
    { ...rank, fn: 'ROW_NUMBER', partition: '' },
    { kind: 'cte', alias: 'итог' },
    { kind: 'sort', column: 'place', direction: 'ASC' },
  ];
  const preview = buildSQL({ source, steps: steps.slice(0, 3) });
  expect(preview.sql).toContain('LEFT JOIN "result_2" AS rhs');
  expect(preview.sql).toContain('WHERE "client" = $p1\n) AS "вы""борка"');
  expect(preview.params).toEqual({ p1: 'Алиса' });
  const { sql, params } = buildSQL({ source, steps });
  expect(sql).toContain('WITH "итог" AS (\nSELECT *, ROW_NUMBER() OVER (ORDER BY "amount" DESC)');
  expect(sql).toContain(preview.sql);
  expect(sql).toMatch(/SELECT \* FROM "итог"\nORDER BY "place" ASC$/);
  expect(params).toEqual(preview.params);
  expect(outputColumns([], steps)).toEqual(['client', 'place']);
});

it('отклоняет чужое подключение, неполные настройки и повреждённые операции', () => {
  for (const step of [
    { ...join, type: 'CROSS' },
    { ...join, source: { kind: 'postgres', table: 'clients' } },
    { ...join, fields: [null] },
    { ...rank, fn: 'random' },
    { ...rank, direction: 'ASC; DELETE' },
    { kind: 'subquery', alias: 1 },
    { kind: 'cte', alias: '\0' },
  ])
    expect(isBuilderQuery({ source: query.source, steps: [step] })).toBe(false);
  for (const step of [
    { ...join, source: { ...join.source, connection: 'other' } },
    { ...join, source: { kind: 'duckdb', table: 'result_2' } },
    { ...join, fields: [] },
    { ...join, right: '' },
    { ...rank, order: '' },
    { kind: 'cte', alias: ' ' },
  ] satisfies BuilderQuery['steps'])
    expect(() => buildSQL({ source: query.source, steps: [step] })).toThrow();
  for (const step of [join, rank])
    expect(() => buildSQL({ source: query.source, steps: [step] }, ['client', 'place'])).toThrow(
      'уникальными',
    );
});

it('скрывает значение фильтра по переименованной чувствительной колонке JOIN', () => {
  const input: BuilderQuery = {
    source: { kind: 'duckdb', table: 'orders' },
    steps: [
      {
        ...join,
        source: { kind: 'duckdb', table: 'clients' },
        fields: [{ column: 'api_token', alias: 'ClientID' }],
      },
      { kind: 'filter', condition: { column: 'clientid', op: '=', value: 'hidden' } },
    ],
  };
  expect(buildSQL(input).params).toEqual({ secret_p1: 'hidden' });
  expect(JSON.stringify(draftQuery(input))).not.toContain('hidden');
  expect(() => buildSQL(draftQuery(input))).toThrow('clientid');
  const filter = editStep(input, [], 1);
  expect(() =>
    buildSQL({ source: input.source, steps: [filter[0]!.value] }, [], input.steps.slice(0, 1)),
  ).toThrow('clientid');
});

it('не скрывает ранний фильтр из-за последующего JOIN с тем же именем', () => {
  const input: BuilderQuery = {
    source: query.source,
    steps: [
      { kind: 'filter', condition: { column: 'code', op: '=', value: 'A' } },
      { kind: 'columns', columns: ['buyer'] },
      { ...join, fields: [{ column: 'api_key', alias: 'code' }] },
      { kind: 'filter', condition: { column: 'code', op: '=', value: 'hidden' } },
    ],
  };
  expect(buildSQL(input).params).toEqual({ p1: 'A', secret_p2: 'hidden' });
  expect(draftQuery(input).steps[0]).toEqual(input.steps[0]);
  expect(JSON.stringify(draftQuery(input))).not.toContain('hidden');
});

it('после отбора колонок позволяет повторно использовать имя для ранга', () => {
  const input: BuilderQuery = {
    source: query.source,
    steps: [
      { ...join, fields: [{ column: 'api_key', alias: 'place' }] },
      { kind: 'columns', columns: ['amount', 'client'] },
      rank,
      { kind: 'filter', condition: { column: 'place', op: '=', value: '1' } },
    ],
  };
  expect(buildSQL(input).params).toEqual({ p1: '1' });
  expect(draftQuery(input)).toEqual(input);
});

it('UX05.05 · правки независимы от документа и возвращаются к своему шагу без секретов', () => {
  const saved = draftQuery(query);
  const limiting = editStep(saved, [], 5, { kind: 'limit', count: 7 });
  const filter = editStep(saved, limiting, 1, {
    kind: 'filter',
    condition: { column: 'api_token', op: '=', value: 'hidden' },
  });
  const edits = editStep(saved, filter, 5);
  expect(edits[0]?.value).toEqual({ kind: 'limit', count: 7 });
  expect(edits.slice(1)).toEqual([
    { index: 1, value: { kind: 'filter', condition: { column: 'api_token', op: '=', value: '' } } },
  ]);
  expect(filter.slice(1)).toEqual(limiting);
  expect(saved).toEqual(query);
});

it('UX05.05 · применение JOIN меняет маску отложенного фильтра, отмена сохраняет ввод', () => {
  const base: BuilderQuery = { source: query.source, steps: [join] };
  const pending = editStep(base, [], 1, {
    kind: 'filter',
    condition: { column: 'client', op: '=', value: 'visible' },
  });
  const changed = { ...join, fields: [{ column: 'api_key', alias: 'client' }] };
  const edits = editStep(base, pending, 0, changed);
  const applied = { ...base, steps: [changed] };
  expect(JSON.stringify(finishEdit(applied, edits))).not.toContain('visible');
  expect(finishEdit(base, edits)).toEqual(pending);
  expect(base.steps).toEqual([join]);
});
