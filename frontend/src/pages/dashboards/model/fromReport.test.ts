import { expect, it, vi } from 'vitest';
vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
import { fromReport } from './fromReport';

function sink(id: string, input: string, layout: object) {
  return { id, component: 'snk.report', inputs: [input], properties: { layout } };
}

const orders = { id: 'orders', component: 'src.http', output: 'sales', connection: 'store' };
const table = { id: 'total', type: 'table', table: 'sales', w: 7 };

it('переносит вкладки, размещение и обработку с точными числами без выдачи и доставки', () => {
  const script = {
    id: 'script',
    component: 'xf.lua',
    inputs: ['orders'],
    properties: { outputs: [{ name: 'sales' }], limit: 123 },
  };
  const metric = { id: 'kpi', type: 'metric', table: 'sales', field: 'sum', label: 'Итого', w: 5 };
  const rows = [
    { blocks: [table, metric] },
    { blocks: [{ id: 'text', type: 'text', text: 'Чек', w: 12 }] },
  ];
  const first = sink('output', 'script', {
    tabs: [
      { id: 'week', rows },
      { id: 'month', rows },
    ],
  });
  const second = sink('other', 'orders', { rows: [{ blocks: [table] }] });
  const report = {
    name: 'demo',
    title: 'Продажи',
    crons: ['private'],
    recipients: ['private'],
    nodes: [orders, first, script, second],
  };
  const { raw } = fromReport(JSON.stringify(report).replace('123', '9007199254740993'));
  expect(raw).toContain('9007199254740993');
  expect(raw).not.toMatch(/snk.report|private/);
  const {
    name,
    definition: { panels, tabs, nodes },
  } = JSON.parse(raw);
  expect(name).toBe('Продажи');
  expect(nodes.map((n: typeof orders) => n.id)).toEqual(['orders', 'script']);
  expect(tabs.map((t: typeof first) => t.id)).toEqual(['week', 'month', 'other']);
  expect(tabs.flatMap((t: { items: unknown[] }) => t.items)).toEqual(
    panels.map(({ id }: typeof table) => ({ panel: id })),
  );
  expect(new Set(panels.map(({ id }: typeof table) => id)).size).toBe(7);
  expect(panels[0]).toMatchObject({
    source: { scope: 'shared', node: 'script', table: 'sales' },
    layout: { x: 0, y: 0, w: 7 },
  });
  expect(panels[1]).toMatchObject({
    title: 'Итого',
    visualization: { kind: 'stat', y: 'sum' },
    layout: { x: 7, y: 0, w: 5 },
  });
  expect(panels[2]).toMatchObject({
    static: { kind: 'text', content: 'Чек' },
    layout: { x: 0, y: panels[0].layout.h },
  });
  expect(panels[6].source.node).toBe('orders');
});

function chart(fields: object) {
  const block = { ...table, type: 'chart', ...fields };
  return fromReport(
    JSON.stringify({
      name: 'demo',
      nodes: [orders, sink('out', 'orders', { rows: [{ blocks: [block] }] })],
    }),
  );
}

it('сохраняет все серии линии и предупреждает о замене неподдерживаемой диаграммы', () => {
  const { raw } = chart({
    kind: 'line',
    x: 'date',
    series: [{ field: 'a', title: 'A' }, { field: 'b' }],
  });
  const { panels, items } = JSON.parse(raw).definition;
  expect(items).toEqual([{ panel: 'total' }]);
  expect(panels[0].visualization).toEqual({
    kind: 'combo',
    x: 'date',
    series: [
      { field: 'a', as: 'line' },
      { field: 'b', as: 'line' },
    ],
  });
  expect(chart({ kind: 'scatter', x: 'a', y: 'b' }).warnings.join(' ')).toContain('период');
  const fallback = chart({ kind: 'funnel', label: 'stage', value: 'count' });
  expect(JSON.parse(fallback.raw).definition.panels[0].visualization.kind).toBe('table');
  expect(fallback.warnings.join(' ')).toContain('total');
});

it('не создаёт пустой документ и не угадывает источник', () => {
  expect(() => fromReport('{"nodes":[]}')).toThrow(/макет/);
  expect(() => chart({ kind: 'pie', table: 'missing' })).toThrow(/missing/);
});

it('переносит таблицу продаж из опубликованного набора в общую панель', () => {
  const source = {
    id: 'orders',
    component: 'src.dataset',
    properties: { dataset_id: 'fc359ae2-b0fd-4a46-90f4-69f51676d4b8', table: 'orders' },
  };
  const rows = [{ blocks: [{ id: 'sales', type: 'table', table: 'orders', w: 12 }] }];
  const report = { title: 'Sales', nodes: [source, sink('out', 'orders', { rows })] };
  const { raw } = fromReport(JSON.stringify(report));
  expect(JSON.parse(raw)).toEqual({
    name: 'Sales',
    definition: {
      schema_version: 2,
      nodes: [source],
      items: [{ panel: 'sales' }],
      panels: [
        {
          id: 'sales',
          source: { scope: 'shared', node: 'orders', table: 'orders' },
          visualization: { kind: 'table' },
          layout: { x: 0, y: 0, w: 12, h: 4 },
        },
      ],
    },
  });
});
