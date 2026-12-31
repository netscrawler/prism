import { strFromU8, unzipSync } from 'fflate';
import { parquetReadObjects } from 'hyparquet';
import { expect, it } from 'vitest';
import { exportTable } from './exportTable';

const table = {
  row_limit: 100000,
  completeness: 'complete' as const,
  name: 'result_1',
  warning: 'Служебное сообщение',
  columns: [
    { name: 'Заказ', type: 'integer' },
    { name: 'Итого', type: 'number' },
    { name: '@Текст', type: 'string' },
  ],
  rows: [
    ['9007199254740993', null, '=2+2'],
    ['-1', '0', 'Омск; "центр"\nА'],
    ...Array.from({ length: 100 }, (_, i) => [String(i), 1.5, ' +cmd']),
  ],
};

it('выгружает все строки CSV с защитой текста и заголовков, сохраняя отрицательные числа', async () => {
  const csv = await (await exportTable(table, 'csv')).text();
  expect(csv).toBe(
    "Заказ;Итого;'@Текст\r\n9007199254740993;;'=2+2\r\n" +
      '-1;0;"Омск; ""центр""\nА"\r\n' +
      table.rows
        .slice(2)
        .map(([id]) => id + ";1.5;' +cmd\r\n")
        .join(''),
  );
});

it('сохраняет в JSON только столбцы и строки без потери точности', async () => {
  const rows = [
    ['9007199254740993', null, '001'],
    ['-1', '12000', '12000'],
    ['0', '0.00', ''],
    ['1', '123456789012345.67', ''],
    ['2', '1.5', '1.5'],
  ];
  const json = await (await exportTable({ ...table, rows }, 'json')).text();
  expect(JSON.parse(json)).toEqual({
    columns: table.columns,
    rows: [
      ['9007199254740993', null, '001'],
      [-1, 12000, '12000'],
      [0, '0.00', ''],
      [1, '123456789012345.67', ''],
      [2, 1.5, '1.5'],
    ],
  });
});

it('записывает в XLSX длинные целые и формулы как текст, ноль как число, NULL как пропуск', async () => {
  const book = unzipSync(new Uint8Array(await (await exportTable(table, 'xlsx')).arrayBuffer()));
  const sheet = strFromU8(book['xl/worksheets/sheet1.xml']!);
  const strings = strFromU8(book['xl/sharedStrings.xml']!);
  expect(strings).toContain('9007199254740993');
  expect(strings).toContain('=2+2');
  expect(sheet).not.toContain('<f>');
  expect(sheet).not.toContain('r="B2"');
  expect(sheet).toContain('r="B3"><v>0</v>');
  expect(sheet).toContain('r="A103"><v>99</v>');
});

it('читает Parquet с точными целыми, дробями и NULL в исходном порядке', async () => {
  const file = await (await exportTable(table, 'parquet')).arrayBuffer();
  expect(await parquetReadObjects({ file })).toEqual(
    table.rows.map(([id, amount, text]) => ({
      Заказ: BigInt(id!),
      Итого: amount === null ? null : Number(amount),
      '@Текст': text,
    })),
  );
});

it('сохраняет числа вне диапазона INT64 и точности DOUBLE в Parquet как текст', async () => {
  const rows = [['9223372036854775808', '0.1000000000000000001', '']];
  const file = await (await exportTable({ ...table, rows }, 'parquet')).arrayBuffer();
  expect(await parquetReadObjects({ file })).toEqual([
    { Заказ: rows[0]![0], Итого: rows[0]![1], '@Текст': '' },
  ]);
});

it('не записывает одну колонку дважды при совпадении имён Parquet', async () => {
  const columns = [table.columns[0]!, table.columns[0]!];
  await expect(exportTable({ ...table, columns, rows: [[1, 2]] }, 'parquet')).rejects.toThrow(
    /уникальные/,
  );
});

it('не теряет пустые строки CSV при единственной колонке', async () => {
  const csv = await exportTable(
    { ...table, columns: [table.columns[0]!], rows: [[0], [null], ['']] },
    'csv',
  );
  expect(await csv.text()).toBe('Заказ\r\n0\r\n""\r\n""\r\n');
});
