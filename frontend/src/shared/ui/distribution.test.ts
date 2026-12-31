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

it('разделяет одноимённые элементы разных групп и исключает нулевую площадь', () => {
  expect(
    options('treemap', [
      ['А', 'Доставка', 5],
      ['Б', 'Доставка', 4],
      ['А', 'Продажи', 2],
      ['В', 'Доставка', 0],
    ]),
  ).toMatchObject({
    series: [
      {
        type: 'treemap',
        data: [
          {
            name: 'А',
            children: [
              { name: 'А\nДоставка', value: 1 },
              { name: 'А\nПродажи', value: 0.4 },
            ],
          },
          { name: 'Б', children: [{ name: 'Б\nДоставка', value: 0.8 }] },
        ],
      },
    ],
  });
});

it('связывает потоки через общий узел и пропускает нулевые связи', () => {
  expect(
    options('sankey', [
      ['А', '__proto__', 5],
      ['__proto__', 'В', 5],
      ['Г', 'А', 0],
    ]),
  ).toMatchObject({
    series: [
      {
        type: 'sankey',
        data: [{ name: 'А' }, { name: '__proto__' }, { name: 'В' }],
        links: [
          { source: 0, target: 1, value: 1 },
          { source: 1, target: 2, value: 1 },
        ],
      },
    ],
  });
});

it('строит каскад по накопленным суммам через ноль с итогом от нуля', () => {
  expect(
    options('waterfall', [
      ['А', 5, 5],
      ['Б', -8, -3],
      ['В', 1, -2],
    ]),
  ).toMatchObject({
    xAxis: { data: ['А', 'Б', 'В', 'Итого'] },
    series: [
      {
        type: 'custom',
        encode: { x: 0, y: [1, 2] },
        data: [
          [0, 0, 5],
          [1, 5, -3],
          [2, -3, -2],
          [3, 0, -2],
        ],
      },
    ],
  });
});

it.each([1e307, 1e-310])('сохраняет пропорции потоков при масштабе %s', (weight) => {
  expect(
    options('sankey', [
      ['А', 'Б', weight],
      ['А', 'В', weight / 2],
    ]),
  ).toMatchObject({
    series: [{ links: [{ value: 1 }, { value: expect.closeTo(0.5, 10) }] }],
  });
});

it.each([1e-21, 1e308])('сохраняет размах каскада при масштабе %s', (value) => {
  const view = options('waterfall', [['А', value, value]]);
  expect(view).toMatchObject({
    series: [
      {
        data: [
          [0, 0, expect.closeTo(1)],
          [1, 0, expect.closeTo(1)],
        ],
      },
    ],
  });
  expect(view).toMatchObject({ yAxis: { axisLabel: { formatter: expect.any(Function) } } });
});

it('в системном контрасте поток Санкея виден на белом фоне', () => {
  expect(
    distribution({ kind: 'sankey', columns: [], samples: [['А', 'Б', 5]] }, (name) => name, true),
  ).toMatchObject({
    series: [{ lineStyle: { opacity: 0.65 } }],
  });
});
