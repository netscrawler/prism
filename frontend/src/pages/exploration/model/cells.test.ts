import { expect, it } from 'vitest';
import { historyReducer, initialHistory, related, selection, type Filter, type Row } from './cells';
import { transform } from './columns';

const columns = [
  { name: 'Сумма', type: 'number' },
  { name: 'Описание', type: 'string' },
  { name: 'Код', type: 'integer' },
];
const rows: Row[] = [
  ['2', '123', '9007199254740993'],
  [null, 'NULL', '9007199254740992'],
  ['6', '', '9007199254740993'],
];

it('отличает NULL, текст и пустое значение и применяет все шаги к исходным строкам', () => {
  const data = {
    name: 'Таблица',
    columns,
    rows,
    row_limit: 100000,
    completeness: 'complete',
  } as const;
  const filtered = (steps: Filter[]) => transform(data, steps).table.rows;
  expect(filtered([{ column: 0, op: 'keep', value: null }])).toEqual([rows[1]]);
  expect(filtered([{ column: 1, op: 'contains', value: 'ul' }])).toEqual([rows[1]]);
  expect(filtered([{ column: 0, op: 'contains', value: 'null' }])).toEqual([]);
  expect(
    filtered([
      { column: 2, op: 'keep', value: '9007199254740993' },
      { column: 1, op: 'exclude', value: '' },
    ]),
  ).toEqual([rows[0]]);
});

it('отменяет и повторяет правку, сбрасывает повтор при новом действии', () => {
  const filter: Filter = { column: 0, op: 'keep', value: '2' };
  const first = historyReducer(initialHistory, [filter]);
  const edited = historyReducer(first, [{ ...filter, value: '6' }]);
  const back = historyReducer(edited, 'undo');
  expect(back.present).toEqual([filter]);
  expect(historyReducer(back, 'redo')).toEqual(edited);
  expect(historyReducer(back, []).future).toEqual([]);
});

it('находит другие строки по непустому ключу и различает совпадающие записи', () => {
  const source = rows[0]!;
  const duplicate = [...source];
  const matches = related([...rows, duplicate], source, 2, 'integer');
  expect(matches).toEqual([rows[2], duplicate]);
  expect(matches).not.toContain(source);
  for (const key of [null, '']) expect(related([[key]], [key], 0, 'string')).toEqual([]);
});

it('считает числа внутри обратного выделения, сохраняя порядок и точность при копировании', () => {
  expect(selection(rows, columns, [2, 1], [0, 0])).toEqual({
    top: 0,
    bottom: 2,
    left: 0,
    right: 1,
    text: '2\t123\nNULL\tNULL\n6\t',
    stats: { sum: 8, average: 4, min: 2, max: 6 },
  });
  expect(selection(rows, columns, [0, 2], [0, 2]).text).toBe('9007199254740993');
  expect(selection(rows, columns, [1, 0], [1, 1]).stats).toBeUndefined();
});

it('экранирует разделители в диапазоне, но оставляет одиночную ячейку как есть', () => {
  const text = 'a\t"b"\nc';
  const data = [['0', text]];
  expect(selection(data, columns, [0, 1], [0, 1]).text).toBe(text);
  expect(selection(data, columns, [0, 0], [0, 1]).text).toBe('0\t"a\t""b""\nc"');
});

it('сохраняет сотые рядом с числом в экспоненциальной записи', () => {
  const values = [['123456789012345.68', '1e-8']];
  const range = selection(values, [columns[0]!, columns[0]!], [0, 0], [0, 1]);
  expect(range.stats).toMatchObject({
    max: '123456789012345.68',
    sum: '123456789012345.68000001',
  });
});
