import { expect, it, vi } from 'vitest';
import { changeChart, chartFields } from './chart';
import { layout } from './rows';
vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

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
