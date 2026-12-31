import { expect, it } from 'vitest';
import { chartCategories } from './chartCategories';

const points = [700, 650, null, 0].map((y, i) => ({
  x: ['Казань', 'Казань', 'A', 'B'][i]!,
  position: Math.max(0, i - 1),
  y,
}));
const series = [
  { label: 'total', as: 'bar' as const, points },
  { label: 'orders', as: 'line' as const, points: points.map((p) => ({ ...p, y: 1 })) },
];

it('суммирует по исходной категории внутри серии, сохраняя состав, пропуск и ноль', () => {
  const result = chartCategories(series, 'sum');
  expect(result.series[0]?.points).toMatchObject([
    { x: 'Казань', y: 1350, parts: [700, 650] },
    { x: 'A', y: null },
    { x: 'B', y: 0 },
  ]);
  expect(result.series[1]?.points.map((p) => p.y)).toEqual([2, 1, 1]);
});

it('разводит позиции наблюдений, сохраняя исходные ключи и порядок', () => {
  const result = chartCategories(series, 'rows');
  expect(result.series[0]?.points.slice(0, 2)).toMatchObject([
    { x: 'Казань', caption: 'Казань · 1', position: 0, y: 700 },
    { x: 'Казань', caption: 'Казань · 2', position: 1, y: 650 },
  ]);
});

it('для круга собирает подписи независимо от номера и пропускает отсутствующие точки второй серии', () => {
  const first = series[0]!;
  const separate = points.map((p, position) => ({ ...p, position }));
  const { series: result } = chartCategories(
    [
      { ...first, points: separate },
      { ...first, points: [separate[2]!] },
    ],
    'sum',
    'x',
  );
  expect(result[0]?.points.map((p) => p.y)).toEqual([1350, null, 0]);
  expect(result[1]?.points).toMatchObject([
    { absent: true },
    { x: 'A', y: null },
    { absent: true },
  ]);
});

it('отличает имя с номером от подписи повтора и не передаёт бесконечность графику', () => {
  const source = [
    {
      ...series[0]!,
      points: ['Казань', 'Казань', 'Казань · 1'].map((x, position) => ({ x, position, y: 1e308 })),
    },
  ];
  const labels = chartCategories(source, 'rows', 'x').series[0]!.points.map((p) => p.caption);
  expect(new Set(labels).size).toBe(3);
  const sum = chartCategories(source, 'sum', 'x');
  expect(sum.overflow).toBe(true);
  expect(sum.series[0]!.points[0]?.y).toBeNull();
});
