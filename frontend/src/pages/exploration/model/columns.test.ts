import { expect, it } from 'vitest';
import { historyReducer, initialHistory, related, selection } from './cells';
import { removeStep, transform, type Step } from './columns';
import { drilldown } from './drilldown';
import { profile } from './profile';

const complete = { row_limit: 100000, completeness: 'complete' } as const;
const orders = {
  ...complete,
  name: 'Заказы',
  warning: 'Первые 100 строк',
  columns: [
    { name: 'Код', type: 'integer' },
    { name: 'Город', type: 'string' },
    { name: 'Стоимость', type: 'number' },
  ],
  rows: [
    ['9007199254740993', 'Омск', '2'],
    ['9007199254740992', 'Омск', '6'],
    [null, 'Тула', '12'],
  ],
};

it('сортирует точные числа и согласует выделение, фильтр и связь после перестановки полей', () => {
  const steps: Step[] = [
    { op: 'asc', column: 0 },
    { op: 'contains', column: 1, value: 'ом' },
    { op: 'pin', column: 1 },
    { op: 'hide', column: 2 },
    { op: 'rename', column: 1, arg: 'Заказ' },
  ];
  const { table, pinned, names } = transform(orders, steps);
  expect(pinned).toBe(true);
  expect(names).toEqual(['Код', 'Город', 'Город', 'Стоимость', 'Код']);
  expect(table.warning).toBe(orders.warning);
  expect(table.columns.map((c) => c.name)).toEqual(['Город', 'Заказ']);
  expect(selection(table.rows, table.columns, [0, 0], [1, 1]).text).toBe(
    'Омск\t9007199254740992\nОмск\t9007199254740993',
  );
  const filtered = transform(orders, [{ op: 'keep', column: 2, value: '2' }, ...steps]);
  expect(related(filtered.relatedRows, filtered.table.rows[0]!, 0, 'string')).toEqual([
    ['Омск', '9007199254740992'],
  ]);
  expect(transform(orders, [...steps, { op: 'unpin', column: 0 }]).pinned).toBe(false);
  expect(orders.rows[0]).toEqual(['9007199254740993', 'Омск', '2']);
});

it('правит условие, отменяет и повторяет сортировку с NULL в конце', () => {
  const sorted = historyReducer(initialHistory, [{ op: 'desc', column: 2 }]);
  const filtered = historyReducer(sorted, [
    ...sorted.present,
    { op: 'exclude', column: 0, value: null },
  ]);
  expect(transform(orders, filtered.present).table.rows.map((row) => row[2])).toEqual(['6', '2']);
  const back = historyReducer(filtered, 'undo');
  expect(transform(orders, back.present).table.rows.map((row) => row[2])).toEqual(['12', '6', '2']);
  expect(historyReducer(back, 'redo')).toEqual(filtered);
  expect(transform(orders, [{ op: 'desc', column: 0 }]).table.rows).toEqual(orders.rows);
});

it('приводит текст к числу и сохраняет NULL при вычислении', () => {
  const data = {
    ...complete,
    name: 'Коды',
    columns: [{ name: 'Код', type: 'string' }],
    rows: [[' А-12 '], [null], ['Б-ошибка']],
  };
  const steps: Step[] = [
    { op: 'exclude', column: 0, value: 'Б-ошибка' },
    { op: 'trim', column: 0 },
    { op: 'replace', column: 0, arg: 'А', replacement: 'Б' },
    { op: 'split', column: 0, arg: '-' },
    { op: 'cast', column: 1, arg: 'number' },
    { op: 'calculate', column: 1, operator: '*', arg: '2' },
  ];
  expect(transform(data, steps).table.rows).toEqual([
    ['Б', '12', 24],
    [null, null, null],
  ]);
  expect(() => transform(data, steps.slice(1))).toThrow(/числ/);
  expect(() =>
    transform(data, [...steps, { op: 'calculate', column: 1, operator: '/', arg: '0' }]),
  ).toThrow(/ноль/);
  expect(
    transform(data, [{ op: 'replace', column: 0, arg: 'А', replacement: '$&' }]).table.rows[0],
  ).toEqual([' $&-12 ']);
  expect(data.rows[0]).toEqual([' А-12 ']);
});

it('отменяет группировку, сохраняя поля и фильтр, пересчитывает сводку после правки', () => {
  const before = historyReducer(initialHistory, [
    { op: 'exclude', column: 1, value: 'Тула' },
    { op: 'rename', column: 2, arg: 'Цена' },
  ]);
  const grouped = historyReducer(before, [
    ...before.present,
    { op: 'group', column: 1, metric: 2, fn: 'sum' },
  ]);
  const back = historyReducer(grouped, 'undo');
  const previous = transform(orders, back.present).table;
  expect(previous.rows).toEqual(orders.rows.slice(0, 2));
  expect(previous.columns[2]).toEqual({ name: 'Цена', type: 'number' });
  const summary = transform(orders, historyReducer(back, 'redo').present);
  expect(summary.table.rows).toEqual([['Омск', 8]]);
  expect(summary.relatedRows).toEqual(summary.table.rows);
  expect(
    transform(orders, [{ op: 'exclude', column: 1, value: 'Омск' }, ...grouped.present.slice(1)])
      .table.rows,
  ).toEqual([['Тула', 12]]);
  expect(transform(orders, [{ op: 'aggregate', column: 2, fn: 'sum' }]).table.rows).toEqual([[20]]);
});

it('различает NULL, текст и пустое значение, не округляет минимум и максимум', () => {
  const data = {
    ...orders,
    columns: [orders.columns[1]!],
    rows: [[null], [null], ['NULL'], [''], ['']],
  };
  expect(transform(data, [{ op: 'unique', column: 0 }]).table.rows).toEqual([
    [null],
    ['NULL'],
    [''],
  ]);
  const aggregate = (fn: 'min' | 'max' | 'avg' | 'count') =>
    transform(orders, [{ op: 'aggregate', column: 0, fn }]).table.rows;
  expect(aggregate('min')).toEqual([['9007199254740992']]);
  expect(aggregate('max')).toEqual([['9007199254740993']]);
  expect(aggregate('count')).toEqual([[3]]);
  expect(transform(orders, [{ op: 'aggregate', column: 2, fn: 'avg' }]).table.rows).toEqual([
    [20 / 3],
  ]);
  expect(
    transform({ ...orders, rows: [] }, [{ op: 'aggregate', column: 2, fn: 'avg' }]).table.rows,
  ).toEqual([[null]]);
});

it('различает десятичные значения, которые округляются до одного числа', () => {
  const values = [
    '1.00000000000000002',
    '1.00000000000000001',
    '-1.00000000000000001',
    '-1.00000000000000002',
    '1e0',
    '1.0',
  ];
  const data = {
    ...complete,
    name: 'Дроби',
    columns: [{ name: 'Доля', type: 'number' }],
    rows: values.map((x) => [x]),
  };
  expect(transform(data, [{ op: 'asc', column: 0 }]).table.rows.map((row) => row[0])).toEqual([
    values[3],
    values[2],
    values[4],
    values[5],
    values[1],
    values[0],
  ]);
});

it('возвращает скрытое поле, сохраняя ссылки при переносе, переименовании и группировке', () => {
  const steps: Step[] = [
    { op: 'hide', column: 1 },
    { op: 'pin', column: 1 },
    { op: 'rename', column: 0, arg: 'Цена' },
    { op: 'group', column: 1, metric: 0, fn: 'sum' },
  ];
  const restored = removeStep(steps, 0);
  expect(transform(orders, restored.slice(0, 2)).table.columns.map((c) => c.name)).toEqual([
    'Цена',
    'Код',
    'Город',
  ]);
  expect(transform(orders, restored).table).toEqual(transform(orders, steps).table);
});

it('не теряет связанные записи при приведении отобранных строк к числу', () => {
  const data = {
    ...orders,
    rows: [
      ['1', 'Омск', '2'],
      ['2', 'Омск', 'неизвестно'],
    ],
  };
  const { table, relatedRows } = transform(data, [
    { op: 'keep', column: 2, value: '2' },
    { op: 'cast', column: 2, arg: 'number' },
    { op: 'calculate', column: 2, arg: '1' },
  ]);
  expect(related(relatedRows, table.rows[0]!, 1, 'string')).toEqual([
    ['2', 'Омск', 'неизвестно', null],
  ]);
});

it('объединяет равные числа при сохранении исходной записи и точности', () => {
  const data = {
    ...complete,
    name: 'Значения',
    columns: [orders.columns[1]!],
    rows: ['2', '2.0', '2e0', '2.00000000000000001', '-0', '0'].map((x) => [x]),
  };
  const cast: Step = { op: 'cast', column: 0, arg: 'number' };
  expect(transform(data, [cast, { op: 'group', column: 0 }]).table.rows).toEqual([
    ['2', 3],
    ['2.00000000000000001', 1],
    ['-0', 2],
  ]);
  expect(transform(data, [cast, { op: 'unique', column: 0 }]).table.rows).toEqual([
    ['2'],
    ['2.00000000000000001'],
    ['-0'],
  ]);
});

it('сортирует DECIMAL и считает сводку без округления до соседней сотой', () => {
  const values = ['123456789012345.69', '-123456789012345.68', '123456789012345.68', null, '0.00'];
  const data = { ...orders, columns: [orders.columns[2]!], rows: values.map((value) => [value]) };
  const sorted = transform(data, [{ op: 'asc', column: 0 }]).table.rows;
  expect(sorted).toEqual([[values[1]], ['0.00'], [values[2]], [values[0]], [null]]);
  expect(selection(sorted, data.columns, [2, 0], [4, 0]).stats).toMatchObject({
    min: values[2],
    max: values[0],
    sum: '246913578024691.37',
    average: '123456789012345.685',
  });
  expect(transform(data, [{ op: 'aggregate', column: 0, fn: 'sum' }]).table.rows).toEqual([
    [values[0]],
  ]);
});

it('согласует отбор, группировку, профиль и детализацию по типу на момент шага', () => {
  const data = {
    ...complete,
    name: 'Операции',
    columns: [
      { name: 'code', type: 'string' },
      { name: 'amount', type: 'integer' },
    ],
    rows: [
      ['001', 100],
      ['01', 300],
      ['1', 100],
      [null, 50],
    ],
  };
  const filter = { op: 'keep', column: 0, value: '001' } as const;
  const cast: Step = { op: 'cast', column: 0, arg: 'number' };
  const history = historyReducer(initialHistory, [cast]);
  const original = transform(data, historyReducer(history, 'undo').present).table;
  expect(profile(original).columns[0]?.distinct).toBe(4);
  expect(transform(original, [filter]).table.rows).toEqual([data.rows[0]]);
  expect(transform(data, [filter, cast]).table.rows).toEqual([data.rows[0]]);
  const numeric = transform(data, history.present).table;
  const detail = drilldown(numeric, [filter], 1, -1, -1);
  expect(detail.rows).toHaveLength(3);
  expect(detail.total).toBe(500);
  expect(profile(numeric).frequencies[0]).toEqual({ value: '001', count: 3 });
  expect(transform(numeric, [{ op: 'group', column: 0, metric: 1, fn: 'sum' }]).table.rows).toEqual(
    [
      ['001', 500],
      [null, 50],
    ],
  );
  expect(transform(numeric, [filter]).table.rows).toEqual(detail.rows);
  expect(transform(numeric, [{ ...filter, op: 'exclude' }]).table.rows).toEqual([[null, 50]]);
  expect(related(numeric.rows, numeric.rows[0]!, 0, 'number')).toEqual(detail.rows.slice(1));
});

it('при отборе различает соседние сотые DECIMAL и объединяет равные записи', () => {
  const data = {
    ...orders,
    columns: [orders.columns[2]!],
    rows: [['123456789012345.680'], ['123456789012345.68'], ['123456789012345.69'], [null]],
  };
  expect(
    transform(data, [{ op: 'keep', column: 0, value: '123456789012345.68' }]).table.rows,
  ).toEqual(data.rows.slice(0, 2));
});

it('не связывает отброшенные неверные числа с ключом после смены типа', () => {
  const data = { ...orders, columns: [orders.columns[1]!], rows: [['1'], ['1e'], ['01']] };
  const { table, relatedRows } = transform(data, [
    { op: 'exclude', column: 0, value: '1e' },
    { op: 'cast', column: 0, arg: 'number' },
  ]);
  expect(related(relatedRows, table.rows[0]!, 0, 'number')).toEqual([['01']]);
});
