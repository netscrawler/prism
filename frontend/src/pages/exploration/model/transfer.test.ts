import { expect, it } from 'vitest';
import { preserveNumber } from './numbers';
import { transferGraph, type TransferRequest } from './transfer';

const source: TransferRequest = {
  kind: 'postgres',
  connection: 'sales',
  sql: 'select * from orders where region = @region',
  params: { region: 'Урал' },
  exploration_id: 'temporary',
};

it('связывает шаги и переносит значения в отдельные параметры без подстановки в SQL', () => {
  const graph = transferGraph([
    source,
    {
      kind: 'duckdb',
      previous: true,
      sql: "select '$region', n from input where n > $region::int -- $region",
      params: { region: '2' },
    },
    { kind: 'duckdb', previous: true, sql: 'select sum(n) as n from input' },
  ]);
  expect(graph.parameters).toEqual([
    { name: 'p1', type: 'string', default: 'Урал' },
    { name: 'p2', type: 'string', default: '2' },
  ]);
  expect(graph.nodes).toMatchObject([
    {
      id: 'step1',
      component: 'src.postgres',
      connection: 'sales',
      output: 'step1',
      properties: { query: source.sql, params: { region: '=params.p1' } },
    },
    { id: 'step2', component: 'xf.sql', inputs: ['step1'], output: 'step2' },
    { id: 'step3', component: 'xf.sql', inputs: ['step2'], output: 'step3' },
  ]);
  expect(graph.nodes[1]!.properties.sql).toContain(
    "select '$region', n from input where n > (SELECT p2 FROM _params)::int",
  );
  expect(graph.nodes[2]!.properties.sql).toContain('SELECT * FROM step2');
  expect(JSON.stringify(graph)).not.toContain('temporary');
});

it('экранирует PostgreSQL и сохраняет версию набора и точные константы', () => {
  const table = transferGraph([
    { kind: 'postgres', connection: 'db', schema: 'my"db', table: 't' },
  ]);
  expect(table.nodes[0]!.properties.query).toBe('SELECT * FROM "my""db"."t"');
  const data = transferGraph([
    {
      kind: 'dataset',
      dataset_id: 'sales',
      version: 7,
      table: 't',
      dataset_params: JSON.parse('{"a":9007199254740993}', preserveNumber),
    },
  ]);
  expect(JSON.stringify(data.nodes[0]!.properties)).toBe(
    '{"dataset_id":"sales","version":7,"table":"t","constants":{"a":9007199254740993}}',
  );
});

it('берёт только описание прикладного источника', () => {
  const request = {
    kind: 'jira',
    connection: 'jira',
    table: 'project=ABC',
    params: { fields: 'summary' },
    rows: [['private']],
  } as const;
  const graph = transferGraph([request]);
  expect(graph.nodes[0]).toMatchObject({
    component: 'src.jira',
    properties: { card_uuid: 'project=ABC', params: { fields: '=params.p1' } },
  });
  expect(JSON.stringify(graph)).not.toContain('private');
});

it('не создаёт граф из временных таблиц, неподдержанных зависимостей или секретов', () => {
  for (const batch of [
    [],
    [source, source],
    [{ kind: 'duckdb', sql: 'select * from temp' }],
    [{ kind: 'run', run_id: 'r', artifact_id: 'a', table: 't' }],
    [source, { kind: 'duckdb', previous: true, sql: 'select * from input join tmp using(id)' }],
    [source, { kind: 'duckdb', previous: true, sql: 'select * from input, tmp' }],
    [source, { kind: 'duckdb', previous: true, sql: 'PIVOT tmp ON city USING count(*)' }],
    [{ ...source, params: { secret_p1: 'private' } }],
    [{ ...source, sql: "select * from orders where password='private'" }],
    [
      {
        kind: 'dataset',
        dataset_id: 'd',
        version: 1,
        table: 't',
        dataset_params: { token: 'private' },
      },
    ],
  ] satisfies TransferRequest[][]) {
    expect(() => transferGraph(batch)).toThrow(/^(?!.*private)/);
  }
});

it.each(['Bearer private', 'https://user:private@example.net/', 'password=private'])(
  'блокирует встроенные реквизиты %s',
  (value) => {
    expect(() => transferGraph([{ ...source, params: { region: value } }])).toThrow('реквизиты');
    expect(() =>
      transferGraph([
        {
          kind: 'dataset',
          dataset_id: 'd',
          version: 1,
          table: 't',
          dataset_params: { region: value },
        },
      ]),
    ).toThrow('реквизиты');
  },
);

it('выбирает режим Grafana и URL AppMetrica по правилам коллекторов', () => {
  const grafana = transferGraph([{ kind: 'grafana', connection: 'alerts', table: 'active' }]);
  expect(grafana.nodes[0]).toMatchObject({
    component: 'src.grafana_alerts',
    properties: { query: 'active' },
  });
  const app = transferGraph([
    {
      kind: 'appmetrica',
      connection: 'stats',
      table: 'data',
      params: { ids: '1', metrics: 'users', date1: '2026-01-01', date2: '2026-01-02' },
    },
  ]);
  expect(app.nodes[0]).toMatchObject({
    component: 'src.appmetrica',
    properties: { card_uuid: 'https://api.appmetrica.yandex.net/stat/v1/data' },
  });
});

it('сохраняет разные колонки с одинаковым исходным именем и исключает ложные параметры pgx', () => {
  const request = { ...source, sql: 'select 1 as n, 2 as n', aliases: ['n', 'n_2'] };
  expect(transferGraph([request]).nodes[0]!.properties.query).toContain('AS source("n", "n_2")');
  expect(() => transferGraph([{ ...source, sql: 'select $$user@example.org$$ as email' }])).toThrow(
    'кавычки',
  );
});

it('оставляет имена вычисленных полей DuckDB после замены параметров', () => {
  const graph = transferGraph([
    source,
    {
      kind: 'duckdb',
      previous: true,
      sql: 'select $region from input',
      params: { region: '2' },
      aliases: ['$region'],
    },
  ]);
  expect(graph.nodes[1]!.properties.sql).toContain('AS output("$region")');
});
