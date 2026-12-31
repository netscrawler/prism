import type { ColumnSource } from 'hyparquet-writer';
import type { ExecuteExplorationResponse as Table } from '../../../shared/api';
import type { Row } from './cells';
import { numeric } from './columns';

function csvField(value: Row[number], isNumber = false) {
  if (value === null) return '';
  const text = String(value);
  if (isNumber && numeric(value)) return text;
  const safe = /^\s*[=+@-]/.test(text) ? "'" + text : text;
  return /[;",\r\n]/.test(safe) ? '"' + safe.replaceAll('"', '""') + '"' : safe;
}

function parquetColumn({ columns, rows }: Table, index: number): ColumnSource {
  const { name, type } = columns[index]!;
  const values = rows.map((row) => row[index]!);
  if (type === 'boolean') return { name, type: 'BOOLEAN', data: values };
  if (type === 'integer' || type === 'duration') {
    const data = values.map((value) => (value === null ? null : BigInt(value)));
    if (data.every((n) => n === null || BigInt.asIntN(64, n) === n))
      return { name, type: 'INT64', data };
  }
  if (
    type === 'number' &&
    values.every((v) => {
      if (v === null) return true;
      const n = Number(v);
      return String(n) === String(v) && (!Number.isInteger(n) || Number.isSafeInteger(n));
    })
  ) {
    return { name, type: 'DOUBLE', data: values.map((v) => (v === null ? null : Number(v))) };
  }
  return { name, type: 'STRING', data: values.map((v) => (v === null ? null : String(v))) };
}

function numericColumns(columns: Table['columns']) {
  return columns.map(({ type }) => ['integer', 'number', 'duration'].includes(type));
}

export function tableJson({ columns, rows }: Table) {
  const numbers = numericColumns(columns);
  const values = rows.map((row) =>
    row.map((value, i) => {
      if (!numbers[i] || typeof value !== 'string') return value;
      const n = Number(value);
      // Длинные целые и DECIMAL с потерей цифр или масштаба остаются текстом.
      return String(n) === value && Number.isSafeInteger(Number(value.replace('.', '')))
        ? n
        : value;
    }),
  );
  return JSON.stringify({ columns, rows: values });
}

export async function exportTable(
  data: Table,
  format: 'csv' | 'json' | 'xlsx' | 'parquet',
): Promise<Blob> {
  const { columns, rows } = data;
  if (format === 'json') return new Blob([tableJson(data)], { type: 'application/json' });
  const names = columns.map(({ name }) => name);
  if (format === 'parquet') {
    if (new Set(names).size !== names.length)
      throw new Error('В Parquet нужны уникальные имена колонок.');
    const { parquetWriteBuffer } = await import('hyparquet-writer');
    const columnData = columns.map((_, i) => parquetColumn(data, i));
    return new Blob([parquetWriteBuffer({ columnData })], {
      type: 'application/vnd.apache.parquet',
    });
  }

  const numbers = numericColumns(columns);
  if (format === 'xlsx') {
    const { default: write } = await import('write-excel-file/universal-single-thread');
    const sheet = rows.map((row) =>
      row.map((value, i) => {
        if (!numbers[i] || value === null) return value;
        // Excel хранит только 15 значащих цифр.
        const n = Number(value);
        return String(n) === String(value) && Number(n.toPrecision(15)) === n ? n : String(value);
      }),
    );
    return write([names, ...sheet]).toBlob();
  }

  const lines = [names.map((name) => csvField(name)).join(';')];
  for (const row of rows) lines.push(row.map((v, i) => csvField(v, numbers[i])).join(';') || '""');
  return new Blob(['\uFEFF', lines.join('\r\n'), '\r\n'], {
    type: 'text/csv;charset=utf-8',
  });
}
