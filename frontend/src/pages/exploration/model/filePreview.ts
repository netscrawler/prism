import { timestamp } from './charts';
import { looksNumeric } from './columns';

function guess(values: string[]) {
  if (!values.length) return 'Текст';
  if (values.every(looksNumeric)) return 'Число';
  if (values.every((v) => Number.isFinite(timestamp(v)))) return 'Дата';
  if (values.every((v) => /^(true|false)$/i.test(v))) return 'Логический';
  return 'Текст';
}

export async function filePreview(source: File | string) {
  const limit = 64 * 1024;
  const paste = typeof source === 'string';
  const cut = (paste ? source.length : source.size) > limit;
  const sample = source.slice(0, limit);
  let text = (typeof sample === 'string' ? sample : await sample.text()).replace(/^\uFEFF/, '');
  const separator = paste ? '\t' : ',';
  if (!cut && text.endsWith(separator)) text += '\n';
  const field = new RegExp(
    `(?:"((?:[^"]|"")*)"|([^"${separator}\\r\\n]*))(${separator}|\\r?\\n|$)`,
    'y',
  );
  const rows: string[][] = [];
  let row: string[] = [];
  while (field.lastIndex < text.length && rows.length <= 20) {
    const cell = field.exec(text);
    if (!cell || (!cell[3] && cut)) break;
    if (row.length < 9) row.push(cell[1]?.replaceAll('""', '"') ?? cell[2] ?? '');
    if (cell[3] !== separator) {
      if (row.length > 1 || row[0]) rows.push(row);
      row = [];
    }
  }
  const header = rows.shift();
  if (!header) return;
  const columns = header.slice(0, 8).map((name, i) => {
    const values = rows.map((r) => r[i] ?? '').filter(Boolean);
    return (name.length > 64 ? name.slice(0, 64) + '…' : name) + ' — ' + guess(values);
  });
  if (header.length > 8) columns.push('…');
  return { count: rows.length, columns };
}
