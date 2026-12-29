import { expect, it } from 'vitest';
import { distribution, type DistributionView } from './distribution';

function options(kind: DistributionView['kind'], samples: (number | string)[][]) {
  return distribution({ kind, columns: [], samples }, (name) => name);
}

it('сохраняет числовую шкалу и масштабирует пузыри по третьему измерению', () => {
  const samples = [
    [0, 1, -3],
    [1, 0, 0],
    [10, 5, 7],
  ];
  const points = samples.map((row) => row.slice(0, 2));
  expect(options('scatter', points)).toMatchObject({
    xAxis: { type: 'value' },
    yAxis: { type: 'value' },
    series: [{ type: 'scatter', data: points }],
  });
  expect(options('bubble', samples)).toMatchObject({
    visualMap: { min: -3, max: 7, dimension: 2, inRange: { symbolSize: [6, 28] } },
    series: [{ type: 'scatter', data: samples }],
  });
});

it('сохраняет только переданные пары тепловой карты и нулевую сумму', () => {
  const samples = [
    ['А', 'Пн', 0],
    ['Б', 'Вт', 5],
  ];
  expect(options('heatmap', samples)).toMatchObject({
    xAxis: { data: ['А', 'Б'] },
    yAxis: { data: ['Пн', 'Вт'] },
    visualMap: { min: 0, max: 5, dimension: 2 },
    series: [{ type: 'heatmap', data: samples }],
  });
});

it('передаёт в ящик с усами пять статистик своей группы', () => {
  expect(
    options('boxplot', [
      ['А', -2, 0, 1, 3, 7],
      ['Б', 5, 5, 5, 5, 5],
    ]),
  ).toMatchObject({
    xAxis: { data: ['А', 'Б'] },
    series: [
      {
        type: 'boxplot',
        data: [
          [-2, 0, 1, 3, 7],
          [5, 5, 5, 5, 5],
        ],
      },
    ],
  });
});

it('подписывает все интервалы с учётом включённой границы последнего', () => {
  expect(
    options('histogram', [
      [-2, 0, 1],
      [0, 2, 3],
    ]),
  ).toMatchObject({
    xAxis: { data: ['[-2, 0)', '[0, 2]'] },
    series: [{ type: 'bar', data: [1, 3] }],
  });
});

it('сохраняет точные подписи соседних интервалов и переводит размер пузыря в число', () => {
  expect(
    options('histogram', [
      ['9007199254740992', '9007199254740992.5', 1],
      ['9007199254740992.5', '9007199254740993', 1],
    ]),
  ).toMatchObject({
    xAxis: {
      data: ['[9007199254740992, 9007199254740992.5)', '[9007199254740992.5, 9007199254740993]'],
    },
  });
  expect(options('bubble', [[1, 2, '9007199254740992']])).toMatchObject({
    series: [{ data: [[1, 2, 2 ** 53]] }],
  });
});
