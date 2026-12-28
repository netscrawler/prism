import { expect, it, vi } from 'vitest';
import { axisDefaults, changeChart, chartFields } from './chart';
import { layout } from './rows';
vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const sales = new Map([
  ['region', 'string'],
  ['day', 'date'],
  ['paid', 'integer'],
]);

it.each(['line', 'area', 'bar', 'combo'])('@E03 №031 %s выбирает дату и меру', (kind) => {
  const series = kind === 'combo' ? { field: 'paid', as: 'bar', axis: 'left' } : { field: 'paid' };
  expect(axisDefaults({ kind }, sales)).toEqual({ x: 'day', series: [series] });
  expect(axisDefaults({ kind, x: 'region', series: [{ field: 'old' }] }, sales)).toEqual({});
});

it('@E03 №031 учитывает группировку, неоднозначность и отсутствие схемы', () => {
  const line = { kind: 'line', split_by: 'region' };
  expect(axisDefaults(line, sales)).toEqual({ x: 'day', value: 'paid' });
  expect(axisDefaults(line)).toEqual({});
  expect(axisDefaults(line, new Map())).toEqual({});
  const orders = new Map(sales).set('sent', 'number');
  expect(axisDefaults(line, orders)).toEqual({ x: 'day' });
  expect(axisDefaults(line, orders.set('time', 'datetime'))).toEqual({});
});

it.each(['scatter', 'bubble'])('@E03 №031 %s сохраняет ручную ось в числовой паре', (kind) => {
  const pair = new Map(sales).set('sent', 'number');
  expect(axisDefaults({ kind }, pair)).toEqual({ x: 'paid', y: 'sent' });
  expect(axisDefaults({ kind, y: 'paid' }, pair)).toEqual({ x: 'sent' });
  expect(axisDefaults({ kind, x: 'sent' }, pair)).toEqual({ y: 'paid' });
  expect(axisDefaults({ kind }, pair.set('pending', 'number'))).toEqual({});
});

it('@E03 №031 у тепловой карты две категории и числовое значение', () => {
  expect(axisDefaults({ kind: 'heatmap' }, sales)).toEqual({
    x: 'day',
    y: 'region',
    value: 'paid',
  });
});

it.each(['pie', 'doughnut', 'funnel', 'treemap', 'gauge', 'radar', 'sankey'])(
  '@E03 №031 %s без привязок X и Y',
  (kind) => expect(axisDefaults({ kind }, sales)).toEqual({}),
);

it('переносит серии при смене вида и предупреждает о потере осей', () => {
  const line = {
    kind: 'line',
    x: 'day',
    series: [{ field: 'sales', title: 'Продажи', color: 'red' }],
    stacked: true,
  };
  const combo = changeChart(line, 'combo');
  expect(combo.losses).toEqual(['stacked']);
  expect(combo.changes.series).toEqual([{ ...line.series[0], as: 'bar', axis: 'left' }]);
  const radar = changeChart({ ...line, ...combo.changes }, 'radar');
  expect(radar.losses).toEqual(['x', 'as', 'axis']);
  expect(radar.changes.series).toEqual(line.series);
  expect(changeChart(line, 'bar')).toEqual({ changes: { kind: 'bar' }, losses: [] });
});

it('при переключении между сериями и группировкой сохраняет совместимые поля', () => {
  const area = { kind: 'area', x: 'day', value: 'total', split_by: 'office' };
  expect(changeChart(area, 'bar').changes).toEqual({ kind: 'bar' });
  expect(changeChart(area, 'area', false).losses).toEqual(['split_by', 'value']);
  expect(changeChart({ kind: 'line', series: [{ field: 'x' }] }, 'line', true).changes).toEqual({
    kind: 'line',
    series: undefined,
    split_by: '',
  });
  expect(chartFields(area)).toContain('split_by');
  expect(chartFields({ kind: 'line' })).toContain('series');
});

it('точечно меняет вид графика без округления соседних чисел', () => {
  const chart = {
    id: 'a',
    w: 6,
    type: 'chart',
    table: 'sales',
    kind: 'gauge',
    value: 'total',
    min: 0,
    max: 10,
  };
  const text = JSON.stringify({
    nodes: [
      {
        component: 'snk.report',
        properties: { layout: { page: { orientation: 'portrait' }, rows: [{ blocks: [chart] }] } },
      },
    ],
    'x-ui': { n: 123 },
  }).replace('123', '1e200000');
  const { changes, losses } = changeChart(chart, 'pie');
  expect(losses).toEqual(['min', 'max']);
  const result = layout(text, 0).editBlock({ tab: 0, row: 0, block: 0 }).patch([], changes);
  expect(result).toContain('1e200000');
  expect(layout(result, 0).rows![0]!.blocks[0]).toEqual({
    id: 'a',
    w: 6,
    type: 'chart',
    table: 'sales',
    kind: 'pie',
    value: 'total',
  });
});
