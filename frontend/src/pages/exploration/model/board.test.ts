import { expect, it } from 'vitest';
import { appendPanel, convertBoard, convertPanel } from './board';
import type { TransferRequest } from './transfer';

const steps: TransferRequest[] = [
  {
    kind: 'postgres',
    connection: 'sales',
    sql: 'select * from orders where region = @region',
    params: { region: 'Урал' },
  },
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
const saved = {
  items: [
    { kind: 'bar', names: ['city', 'amount'] },
    { kind: 'combo', names: ['city', 'amount', 'paid'] },
  ],
};

it('вычисляет один граф с постоянными параметрами для всех панелей и не переносит значения строк', () => {
  const board = convertBoard(steps, data, 'Заказы', saved);
  const { nodes, panels, items } = board.definition;
  expect(nodes).toMatchObject([
    { properties: { params: { region: 'Урал' } } },
    { inputs: ['step1'], properties: { sql: expect.stringContaining('SELECT * FROM step1') } },
  ]);
  const source = { scope: 'shared', node: 'step2', table: 'step2' };
  expect(panels).toMatchObject([
    { source, visualization: { kind: 'bar', x: 'city', series: [{ field: 'amount' }] } },
    {
      source,
      visualization: {
        kind: 'combo',
        x: 'city',
        series: [
          { field: 'amount', as: 'bar' },
          { field: 'paid', as: 'line' },
        ],
      },
    },
  ]);
  expect(items).toEqual(panels.map(({ id }) => ({ panel: id })));
  expect(JSON.stringify(board)).not.toMatch(/tmp_session|private_row|=params/);
  const alert = convertBoard(steps, data, 'Заказы', saved, 1);
  expect(alert.definition.panels).toMatchObject([
    { source, visualization: panels[1]!.visualization },
  ]);
});

it('добавляет независимую панель один раз, не трогает вкладки, запросы и фильтры прежних панелей', () => {
  const doc = convertBoard(steps, data, 'Заказы', undefined);
  expect(doc.definition.panels[0]!.visualization).toEqual({ kind: 'table' });
  const first = doc.definition.panels[0]!.id;
  doc.definition.tabs = [{ id: 'tab', items: [{ group: { id: 'g', panels: [first] } }] }];
  delete doc.definition.items;
  doc.definition.variables = [{ id: 'v', type: 'text', scope: 'dashboard', column: 'city' }];
  const panel = convertPanel(steps, data, 'Город', saved, 0);
  expect(panel).toMatchObject({
    title: 'Город',
    source: { scope: 'local', node: 'step2', table: 'step2' },
    nodes: doc.definition.nodes,
    visualization: { kind: 'bar' },
  });
  expect(panel).not.toHaveProperty('id');
  const next = appendPanel(doc, panel).definition;
  const id = next.panels[1]!.id;
  expect(id).not.toBe(first);
  expect(next.items).toEqual([{ panel: id }]);
  expect(next.panels).toEqual([...doc.definition.panels, { id, ...panel }]);
  expect(next.tabs).toEqual(doc.definition.tabs);
  expect(next.nodes).toEqual(doc.definition.nodes);
  expect(next.variables![0]!.exclude).toEqual([id]);
  expect(doc.definition.variables[0]!.exclude).toBeUndefined();
});

it('отклоняет недоступные поля, временные источники и непереносимые параметры до записи', () => {
  expect(() => convertPanel(steps, data, 'X', saved, 2)).toThrow();
  expect(() =>
    convertBoard(steps, data, 'X', { items: [{ kind: 'bar', names: ['city', 'lost'] }] }),
  ).toThrow();
  for (const requests of [
    [{ kind: 'duckdb', sql: 'select * from tmp_session' }],
    [steps[0], { kind: 'duckdb', previous: true, sql: 'select $x from input', params: { x: '3' } }],
    [{ ...steps[0], params: { region: '=params.region' } }],
    [{ ...steps[0], params: { password: 'private' } }],
  ])
    expect(() => convertBoard(requests as TransferRequest[], data, 'X', undefined)).toThrow();
});

it('привязывает гистограмму с одним интервалом и суммируемые пары тепловой карты', () => {
  const points = {
    ...data,
    columns: [...data.columns, { name: 'region', type: 'string' }],
    rows: [
      ['A', 3, 1, 'X'],
      ['A', 3, 2, 'X'],
    ],
  };
  const { definition } = convertBoard(steps, points, 'Сводка', {
    items: [
      { kind: 'histogram', names: ['amount'] },
      { kind: 'heatmap', names: ['city', 'region', 'paid'], calculation: 'sum' },
    ],
  });
  expect(definition.panels.map((p) => p.visualization)).toEqual([
    { kind: 'histogram', y: 'amount', bins: 1 },
    { kind: 'heatmap', x: 'city', y: 'region', value: 'paid' },
  ]);
});

it('не заменяет подпись карты одной из координат', () => {
  const geo = {
    ...data,
    columns: [
      { name: 'lon', type: 'number' },
      { name: 'lat', type: 'number' },
    ],
    rows: [[38, 55]],
  };
  expect(() =>
    convertPanel(steps, geo, 'Карта', { items: [{ kind: 'map', names: ['lon', 'lat'] }] }, 0),
  ).toThrow(/подписи/);
});

it('не переносит сумму как отдельные строки дашборда', () => {
  const chart = { items: [{ ...saved.items[0], calculation: 'sum' }] };
  const repeated = { ...data, rows: [...data.rows, ...data.rows] };
  expect(() => convertBoard(steps, repeated, 'sales', chart)).toThrow('Сгруппируйте');
  expect(() => convertBoard(steps, data, 'sales', chart)).not.toThrow();
});
