import { expect, it } from 'vitest';
import { convertDataset, convertReport } from './conversion';
import type { TransferRequest } from './transfer';

const requests: TransferRequest[] = [
  { kind: 'postgres', connection: 'sales', sql: 'select * from orders' },
  { kind: 'duckdb', previous: true, sql: 'select city, amount, paid from input' },
];
const data = {
  row_limit: 100000,
  completeness: 'complete' as const,
  name: 'tmp_session',
  columns: [
    { name: 'city', type: 'string' },
    { name: 'amount', type: 'number' },
    { name: 'paid', type: 'integer' },
  ],
  rows: [['private_row', 2, 1]],
};

it('объявляет схему набора по последнему выходу и не сохраняет строки', () => {
  const draft = convertDataset(requests, data, 'Заказы');
  const last = draft.definition.nodes.at(-1)!;
  expect(last.component).toBe('xf.sql');
  expect(draft.definition.outputs).toEqual([
    { node: last.id, table: last.output, columns: data.columns },
  ]);
  expect(JSON.stringify(draft)).not.toMatch(/tmp_session|private_row/);
  expect(() =>
    convertDataset(
      requests,
      { ...data, columns: [...data.columns, { name: 'CITY', type: 'string' }] },
      'Заказы',
    ),
  ).toThrow();
});

const bar = { kind: 'bar', names: ['city', 'amount'] };
it('привязывает все графики к пересчитываемой таблице и не сохраняет образцы', () => {
  const report = convertReport(requests, data, 'orders', {
    items: [bar, { kind: 'combo', names: ['city', 'amount', 'paid'] }],
    active: 1,
  });
  const { nodes } = report.dsl;
  const { id, output } = convertDataset(requests, data, 'Заказы').definition.nodes[1]!;
  expect(nodes[1]).toMatchObject({ id, output });
  expect(nodes[2]).toMatchObject({
    component: 'snk.report',
    inputs: [id],
    properties: {
      layout: {
        tabs: [
          {
            rows: [
              {
                blocks: [{ kind: 'bar', table: output, x: 'city', series: [{ field: 'amount' }] }],
              },
              {
                blocks: [
                  {
                    kind: 'combo',
                    table: output,
                    x: 'city',
                    series: [
                      { field: 'amount', as: 'bar' },
                      { field: 'paid', as: 'line' },
                    ],
                  },
                ],
              },
            ],
          },
        ],
      },
    },
  });
  expect(JSON.stringify(report)).not.toMatch(/tmp_session|private_row/);
});

it('создаёт таблицу без настроенных графиков, отказывает при несовместимом представлении', () => {
  const { nodes } = convertReport(requests, data, 'orders', undefined).dsl;
  expect(nodes.at(-1)).toMatchObject({
    properties: {
      layout: { tabs: [{ rows: [{ blocks: [{ type: 'table', table: 'step2' }] }] }] },
    },
  });
  for (const item of [
    { kind: 'map', names: ['amount', 'paid'] },
    { ...bar, names: ['city', 'missing'] },
    { kind: 'kpi', names: ['paid'] },
    null,
  ])
    expect(() => convertReport(requests, data, 'orders', { items: [bar, item] })).toThrow(
      'График 2',
    );
  expect(() =>
    convertReport(requests, { ...data, rows: Array(5001).fill(data.rows[0]) }, 'orders', {
      items: [bar],
    }),
  ).toThrow('5000');
});

it('не теряет группировку тепловой карты при повторяющихся координатах', () => {
  const heatmap = {
    items: [{ kind: 'heatmap', names: ['city', 'area', 'paid'], calculation: 'sum' }],
  };
  const result = {
    ...data,
    columns: [...data.columns, { name: 'area', type: 'string' }],
    rows: [
      ['Омск', 2, 1, 'А'],
      ['Омск', 3, 2, 'А'],
    ],
  };
  expect(() => convertReport(requests, result, 'orders', heatmap)).toThrow('Сгруппируйте');
});

it('не переносит сумму как отдельные строки отчёта', () => {
  const chart = { items: [{ ...bar, calculation: 'sum' }] };
  const repeated = { ...data, rows: [...data.rows, ...data.rows] };
  expect(() => convertReport(requests, repeated, 'sales', chart)).toThrow('Сгруппируйте');
  expect(() => convertReport(requests, data, 'sales', chart)).not.toThrow();
});
