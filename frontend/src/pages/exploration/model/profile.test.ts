import { expect, it } from 'vitest';
import { profile } from './profile';

const complete = { row_limit: 100000, completeness: 'complete' } as const;
const column = { name: 'Код', type: 'integer' };

it('ограничивает выборку первыми 500 строками до явного полного расчёта', () => {
  const data = {
    ...complete,
    name: 'Коды',
    columns: [column],
    rows: Array.from({ length: 500 }, (_, i) => [i]),
  };
  data.rows.push([0]);
  expect(profile(data)).toMatchObject({ count: 500, total: 501, distinct: 500, duplicates: 0 });
  expect(profile(data, true)).toMatchObject({
    count: 501,
    total: 501,
    distinct: 500,
    duplicates: 1,
  });
});

it('различает NULL, текст и пустую строку, считает повторы сверх первого вхождения', () => {
  const result = profile({
    ...complete,
    name: 'Имена',
    columns: [{ name: 'Имя', type: 'string' }],
    rows: [[null], [''], ['NULL'], ['А'], ['А']],
  });
  expect(result).toMatchObject({
    distinct: 4,
    duplicates: 1,
    columns: [{ distinct: 4, duplicates: 1, nulls: 1, empty: 1, key: false }],
  });
  expect(result.frequencies).toEqual([
    { value: 'А', count: 2 },
    { value: null, count: 1 },
    { value: '', count: 1 },
    { value: 'NULL', count: 1 },
  ]);
});

it('применяет правила группировки к составным строкам и точным числам', () => {
  const result = profile({
    ...complete,
    name: 'Коды',
    columns: [column, { name: 'Цена', type: 'number' }],
    rows: [
      ['9007199254740992', '1.0'],
      ['9007199254740993', 1],
      ['9007199254740993', '1e0'],
      ['9007199254740993', 2],
    ],
  });
  expect(result).toMatchObject({
    distinct: 3,
    duplicates: 1,
    columns: [{ distinct: 2 }, { distinct: 2 }],
  });
  expect(result.frequencies[0]).toEqual({ value: '9007199254740993', count: 3 });
});

it('считает перцентили, выбросы, частоты интервалов и отклонение без пропусков', () => {
  const data = {
    ...complete,
    name: 'Ряд',
    columns: [column],
    rows: [1, 2, 3, 4, 100, null, ''].map((x) => [x]),
  };
  const stats = profile(data).numeric!;
  expect(stats).toMatchObject({
    min: 1,
    max: 100,

    median: 3,
    p25: 2,
    p75: 4,
    outliers: [100],
  });
  expect(stats.mean).toBeCloseTo(22);
  expect(stats.p95).toBeCloseTo(80.8);
  expect(stats.deviation).toBeCloseTo(Math.sqrt(1522));
  expect(stats.bins.reduce((total, bin) => total + bin.count, 0)).toBe(5);
  expect(stats.bins.at(-1)).toMatchObject({ to: 100, count: 1 });
});
it('сопоставляет поля только с выбранным и учитывает пропуски попарно', () => {
  const data = {
    ...complete,
    name: 'Дерево',
    columns: [
      column,
      { name: 'Родитель', type: 'integer' },
      { name: 'Текст', type: 'string' },
      { name: 'Постоянная', type: 'number' },
    ],
    rows: [
      [1, null, '30', 7],
      [2, 1, '20', 7],
      [3, 1, '10', 7],
      [4, null, null, 7],
    ],
  };
  const result = profile(data);
  expect(result.columns[0]?.key).toBe(true);
  expect(result.columns[2]?.type).toBe('Число');
  expect(result.links).toEqual([{ from: 'Родитель', to: 'Код' }]);
  expect(profile(data, false, 1).links).toEqual(result.links);
  expect(result.correlations).toEqual([]);
  expect(profile(data, false, 2).numeric).toBeUndefined();
  expect(profile(data, false, 3).numeric).toMatchObject({
    bins: [{ from: 7, to: 7, count: 4 }],
    deviation: 0,
  });
});
it('не создаёт гипотез из пустой таблицы и пропусков', () => {
  for (const rows of [[], [[null], ['']]]) {
    const result = profile({ ...complete, name: 'Данные', columns: [column], rows });
    expect(result.numeric).toBeUndefined();
    expect(result.columns[0]?.key).toBe(false);
    expect(result.correlations).toEqual([]);
    expect(result.links).toEqual([]);
  }
});

it('пустой ответ без колонок не даёт сводки', () => {
  expect(profile({ ...complete, name: 'Данные', columns: [], rows: [] })).toMatchObject({
    columns: [],
    count: 0,
    frequencies: [],
  });
});
it('проверяет связь числового ключа с текстом без изменения уникальности текста', () => {
  const data = {
    ...complete,
    name: 'Дерево',
    columns: [column, { name: 'Родитель', type: 'string' }],
    rows: [
      [1, '1'],
      [2, '01'],
      [3, null],
    ],
  };
  const result = profile(data);
  expect(result.columns[1]?.distinct).toBe(3);
  expect(result.links).toEqual([{ from: 'Родитель', to: 'Код' }]);
});
it('считает корреляцию при очень больших и малых значениях', () => {
  const data = {
    ...complete,
    name: 'Данные',
    columns: [column, { name: 'Доля', type: 'number' }],
    rows: [
      [1e200, 0.3e-200],
      [2e200, 0.2e-200],
      [3e200, 0.1e-200],
    ],
  };
  const result = profile(data);
  expect(result.correlations[0]?.r).toBeCloseTo(-1);
  expect(Number(result.numeric!.mean) / 1e200).toBeCloseTo(2);
  expect(result.numeric!.deviation / 1e200).toBeCloseTo(Math.sqrt(2 / 3));
});

it('относит значения на внутренней границе к следующему интервалу', () => {
  const result = profile({
    ...complete,
    name: 'Ряд',
    columns: [column],
    rows: [[27], [28], [28], [29], [30]],
  });
  expect(result.numeric?.bins.map((bin) => bin.count)).toEqual([1, 2, 2]);
});

it('сохраняет сотые DECIMAL в границах и различает ноль и пропуски', () => {
  const data = {
    ...complete,
    name: 'Суммы',
    columns: [{ name: 'Сумма', type: 'number' }],
    rows: [['123456789012345.69'], ['123456789012345.67'], ['123456789012345.68']],
  };
  expect(profile(data)).toMatchObject({
    distinct: 3,
    duplicates: 0,
    numeric: {
      min: '123456789012345.67',
      max: '123456789012345.69',
      mean: '123456789012345.68',
      median: '123456789012345.68',
      p25: '123456789012345.675',
      p75: '123456789012345.685',
      outliers: [],
      deviation: expect.closeTo(Math.sqrt(2 / 3) / 100, 12),
      bins: [
        { from: '123456789012345.67', to: '123456789012345.68', count: 1 },
        { from: '123456789012345.68', to: '123456789012345.69', count: 2 },
      ],
    },
  });
  expect(profile({ ...data, rows: [['0.00'], ['2e200']] }).numeric!.deviation / 1e200).toBeCloseTo(
    1,
  );
  expect(profile({ ...data, rows: [['123456789012345']] }).numeric?.min).toBe('123456789012345');
  expect(profile({ ...data, rows: [[null], ['0.00']] })).toMatchObject({
    columns: [{ nulls: 1 }],
    numeric: { min: '0.00', max: '0.00' },
  });
});
