import { expect, it } from 'vitest';
import type { ExecuteExplorationResponse as Table } from '../../../shared/api';
import {
  type ChartConfig,
  fields,
  timeChart,
  checkChartTransfer,
  changeChart,
  chartHint,
  charts,
} from './charts';
import { transform } from './columns';

function table(schema: Record<string, string>, rows: Table['rows']): Table {
  return {
    row_limit: 100000,
    completeness: 'complete' as const,
    name: 'result',
    columns: Object.entries(schema).map(([name, type]) => ({ name, type })),
    rows,
  };
}

function suggested(data: Table) {
  const first = charts(data)[0]!;
  return first.render(first.fields.map((f) => f.options[0]!));
}

it('сохраняет нулевой и точный KPI, исключает пустые и нечисловые результаты', () => {
  const metric = { count: 'integer' };
  expect(suggested(table(metric, [[0]]))).toEqual({ kind: 'kpi', label: 'count', value: 0 });
  expect(suggested(table(metric, [['9007199254740993']]))).toMatchObject({
    value: '9007199254740993',
  });
  for (const rows of [[], [[null]], [['']], [['Infinity']]])
    expect(charts(table(metric, rows))).toEqual([]);
  expect(charts(table({ city: 'string' }, [['Омск']]))).toEqual([]);
});

it('строит линию в порядке дат и оставляет пропуск в ряду', () => {
  const data = table({ n: 'number', day: 'date' }, [
    [2, '2026-01-03'],
    [null, '2026-01-02'],
    [0, '2026-01-01'],
  ]);
  expect(suggested(data)).toMatchObject({
    kind: 'line',
    label: 'n',
    time_zone: 'UTC',
    points: [{ y: 0 }, { y: null }, { y: 2 }],
  });
});

it('показывает столбцы по категориям после фильтра и группировки, разрешает смену показателя', () => {
  const data = table({ city: 'string', a: 'integer', b: 'number' }, [
    ['Омск', 0, 2],
    ['Омск', 1, 5],
    ['Тула', 2, 3],
  ]);
  const { table: filtered } = transform(data, [
    { op: 'exclude', column: 0, value: 'Тула' },
    { op: 'group', column: 0, metric: 2, fn: 'sum' },
  ]);
  expect(suggested(filtered)).toMatchObject({
    kind: 'bar',
    series: [{ points: [{ x: 'Омск', y: 7 }] }],
  });
  const bar = charts(data).find((c) => c.kind === 'bar')!;
  expect(bar.render(['city', 'b'])).toMatchObject({
    series: [{ label: 'b', points: [{ y: 2 }, { y: 5 }, { y: 3 }] }],
  });
  expect(bar.render(['city', 'missing'])).toBeUndefined();
  expect(bar.render(['city', 'city'])).toBeUndefined();
});

it('отличает пару чисел от координат и исключает неполные точки', () => {
  expect(
    suggested(
      table({ x: 'integer', y: 'number' }, [
        [0, 1],
        [null, 2],
        [3, null],
      ]),
    ),
  ).toMatchObject({ kind: 'scatter', samples: [['0', '1']] });
  expect(
    suggested(
      table({ latitude: 'number', longitude: 'number' }, [
        [55, 37],
        [100, 130],
      ]),
    ),
  ).toMatchObject({ kind: 'map', samples: [[37, 55, '37, 55']] });
});

it('суммирует совпадающие ячейки тепловой карты без NULL', () => {
  expect(
    suggested(
      table({ x: 'string', y: 'string', count: 'number' }, [
        ['A', 'B', 1],
        ['A', 'B', 2],
        ['X', 'Y', null],
      ]),
    ),
  ).toMatchObject({ kind: 'heatmap', samples: [['A', 'B', 3]] });
});

it('гистограмма учитывает каждое наблюдение, включая строки после первой страницы', () => {
  const rows = Array.from({ length: 501 }, () => [0]);
  expect(suggested(table({ n: 'integer' }, [...rows, [null]]))).toMatchObject({
    kind: 'histogram',
    samples: [[0, 0, 501]],
  });
});

it('совмещает ряды на общей оси UTC и даёт выбрать размер пузырей', () => {
  const data = table({ day: 'datetime', a: 'integer', b: 'number', size: 'number' }, [
    ['2026-01-02T00:00:00', 1, 2, 3],
    ['2026-01-02T01:00:00+03:00', 4, 5, 6],
  ]);
  const choices = charts(data);
  expect(choices.find((c) => c.kind === 'combo')?.render(['day', 'a', 'b'])).toMatchObject({
    series: [
      { as: 'bar', points: [{ y: 4 }, { y: 1, position: Date.UTC(2026, 0, 2) }] },
      { as: 'line', points: [{ y: 5 }, { y: 2 }] },
    ],
  });
  expect(choices.find((c) => c.kind === 'bubble')?.render(['a', 'b', 'size'])).toMatchObject({
    samples: [
      ['1', '2', '3'],
      ['4', '5', '6'],
    ],
  });
});

it('берёт последние два числа для KPI и сохраняет пропуски мини-графика', () => {
  const views = charts(table({ n: 'number' }, [[5], [null], [0], [null]]));
  expect(views.find((c) => c.kind === 'kpi')?.render(['n'])).toMatchObject({ value: 0, delta: -5 });
  expect(views.find((c) => c.kind === 'sparkline')?.render(['n'])).toMatchObject({
    values: [5, null, 0, null],
  });
  expect(suggested(table({ n: 'number' }, [['2.5']]))).toMatchObject({ value: 2.5 });
  expect(
    charts(table({ n: 'integer' }, [['9007199254740992'], ['9007199254740993']]))
      .find((c) => c.kind === 'kpi')
      ?.render(['n']),
  ).toMatchObject({ delta: '1' });
});

it('не передаёт десятичную дробь в целочисленный режим мини-графика', () => {
  const mixed = charts(table({ n: 'number' }, [[1.5], ['9007199254740993']]));
  expect(mixed.find((c) => c.kind === 'sparkline')?.render(['n'])).toMatchObject({
    value: '9007199254740993',
  });
  const views = charts(table({ n: 'number' }, [['2'], [1.5]]));
  expect(views.find((c) => c.kind === 'sparkline')?.render(['n'])).toMatchObject({
    values: [2, 1.5],
  });
});

it('объясняет недоступные оси даже при исчезновении вида графика', () => {
  const data = table({ code: 'string', amount: 'string', n: 'integer', empty: 'string' }, [
    ['001', '10', 5, null],
    ['1', 'Х', 7, null],
  ]);
  expect(chartHint(data)).toContain('Проверьте значения в полях «code», «amount»');
  expect(chartHint(data, { kind: 'scatter', names: ['n', 'amount'] })).toContain('«amount»');
  expect(chartHint(data, { kind: 'bar', names: ['n', 'amount'] })).toContain('«n»');
  expect(chartHint(data, { kind: 'pie', names: ['n', 'amount'] })).toContain('Текст');
  expect(chartHint(table({ code: 'string', sales: 'string' }, [['001', '15']]))).toContain(
    'Можно преобразовать «sales»',
  );
});

it('гистограмма использует числовой ключ после смены типа', () => {
  const data = table({ code: 'string' }, [['001'], ['01'], ['1']]);
  expect(charts(data)).toEqual([]);
  const cast = transform(data, [{ op: 'cast', arg: 'number', column: 0 }]).table;
  expect(suggested(cast)).toMatchObject({ kind: 'histogram', samples: [[1, 1, 3]] });
});

it('сохраняет пустые категории после отбора и пропуски на обеих осях тепловой карты', () => {
  const data = table({ partner: 'string', city: 'string', amount: 'integer' }, [
    [null, '', 100],
    [null, '', 300],
    ['', null, 100],
    ['X', 'Y', 0],
  ]);
  const { table: filtered } = transform(data, [{ op: 'exclude', column: 0, value: 'X' }]);
  expect(suggested(filtered)).toMatchObject({
    kind: 'heatmap',
    samples: [
      ['Пропуск', 'Пустая строка', 400],
      ['Пустая строка', 'Пропуск', 100],
    ],
  });
});

it('не смешивает служебные подписи с именами, нулём и отсутствующей суммой', () => {
  const data = table({ partner: 'string', amount: 'integer' }, [
    [null, 1],
    ['', 2],
    ['NULL', 0],
    ['Пропуск', 3],
    ['Пустая строка', 4],
    ['Текст «NULL»', 5],
    ['Пустая  строка', 6],
    [0, null],
  ]);
  expect(suggested(data)).toMatchObject({
    series: [
      {
        points: [
          { x: 'Пропуск', y: 1 },
          { x: 'Пустая строка', y: 2 },
          { x: 'Текст «NULL»', y: 0 },
          { x: 'Текст «Пропуск»' },
          { x: 'Текст «Пустая строка»' },
          { x: 'Текст «Текст «NULL»»' },
          { x: 'Текст «Пустая␣␣строка»' },
          { x: '0', y: null },
        ],
      },
    ],
  });
});

it('переносит сумму и выбранные поля по роли между кругом и картой без дублирования оси', () => {
  const options = charts(
    table({ shop: 'string', city: 'string', id: 'integer', total: 'integer' }, [
      ['A', 'Омск', 1, 12],
      ['A', 'Омск', 2, 5],
    ]),
  );
  const pie = { kind: 'pie', names: ['city', 'total'], calculation: 'sum' as const };
  const heat = changeChart(
    options.find((c) => c.kind === 'heatmap')!,
    pie,
  );
  expect(heat).toEqual({ kind: 'heatmap', names: ['city', 'shop', 'total'], calculation: 'sum' });
  expect(
    changeChart(
      options.find((c) => c.kind === 'pie')!,
      heat,
    ),
  ).toEqual(pie);
});

it('отличает время от текста и не переносит 30 февраля в март', () => {
  const text = table({ day: 'string', sales: 'number' }, [['2026-02-28', 1]]);
  expect(fields(text)).toMatchObject({ categories: [0], times: [] });
  const invalid = table({ day: 'date', sales: 'number' }, [['2026-02-30', 1]]);
  expect(fields(invalid)).toMatchObject({ categories: [], times: [] });
  expect(chartHint(invalid, { kind: 'line', names: ['day', 'sales'] })).toContain('day');
});

it('разбивает даты по городу и требует выбора суммы при повторе', () => {
  const data = table({ day: 'date', city: 'string', sales: 'number' }, [
    ['2026-12-29', 'Казань', 8400],
    ['2026-12-28T00:00:00+05:00', 'Пермь', 12000],
    ['2026-12-28', 'Казань', 9300],
  ]);
  const names = ['day', 'sales'];
  const config = { kind: 'line', names };
  const line = charts(data)[0]!;
  const view = line.render(names)!;
  const render = (settings: Partial<ChartConfig>) =>
    timeChart(data, line.render(names)!, { ...config, ...settings }, line.splitOptions);
  expect(render({})).toMatchObject({ repeated: true });
  expect(render({ split: 'city' })).toMatchObject({
    repeated: false,
    view: {
      series: [
        { label: 'Казань', points: [{ y: 9300 }, { y: 8400 }] },
        { label: 'Пермь', points: [{ y: 12000 }, { y: null }] },
      ],
    },
  });
  expect(render({ calculation: 'sum' })).toMatchObject({
    view: { points: [{ y: 21300 }, { y: 8400 }] },
  });
  expect(() => checkChartTransfer(data, view, { split: 'city' })).toThrow(/запрос/);
  expect(() => checkChartTransfer(data, view, { calculation: 'sum' })).toThrow(/запрос/);
  expect(render({ split: 'missing' }).error).toContain('missing');
  data.rows.push(['2026-12-29', 'Пермь', null], ['2026-12-29', 'Пермь', 0]);
  expect(render({ split: 'city', calculation: 'sum' })).toMatchObject({
    repeated: true,
    view: { series: [{}, { points: [{ y: 12000 }, { y: 0 }] }] },
  });
});

it('не создаёт тысячи серий из поля идентификатора и не показывает бесконечную сумму', () => {
  const data = table(
    { day: 'date', id: 'string', amount: 'number' },
    Array.from({ length: 101 }, (_, i) => ['2026-12-28', String(i), 1e308]),
  );
  const line = charts(data)[0]!;
  const config = { kind: 'line', names: ['day', 'amount'] };
  const base = line.render(config.names)!;
  expect(timeChart(data, base, { ...config, split: 'id' }, line.splitOptions).error).toContain(
    '100 серий',
  );
  expect(
    timeChart(data, base, { ...config, calculation: 'sum' }, line.splitOptions).error,
  ).toContain('Сумма слишком велика');
});
