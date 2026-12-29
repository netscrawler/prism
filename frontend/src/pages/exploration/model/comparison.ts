import type { GetExplorationResultResponse as Table } from '../../../shared/api';
import { timestamp } from './charts';
import { groupKey, numeric } from './columns';

type Row = Table['rows'][number];
type Amount = bigint | number | null;
type Change = {
  kind: 'added' | 'removed' | 'changed';
  key: Row;
  before?: Record<string, unknown>;
  after?: Record<string, unknown>;
  delta: number | string | null;
  percent: number | null;
};

// preserveNumber сохраняет точные числа как JSON.rawJSON без строкового преобразования.
function text(value: Row[number]) {
  return typeof value === 'string' ? value : JSON.stringify(value);
}

function comparable(value: Row[number]) {
  if (value === null || typeof value === 'boolean' || typeof value === 'string')
    return JSON.stringify(value);
  return groupKey(text(value), 'number');
}

function output(value: Amount) {
  if (typeof value === 'bigint' && !Number.isSafeInteger(Number(value))) return String(value);
  return value !== null && Number.isFinite(Number(value)) ? Number(value) : null;
}

function difference(before: Amount, after: Amount) {
  if (before === null || after === null) return { delta: null, percent: null };
  const delta =
    typeof before === 'bigint' && typeof after === 'bigint'
      ? after - before
      : Number(after) - Number(before);
  const percent = before ? (Number(delta) / Number(before)) * 100 : null;
  return { delta: output(delta), percent: Number.isFinite(percent) ? percent : null };
}

function snapshot({ columns, rows }: Table) {
  const index = new Map(columns.map(({ name }, i) => [name, i]));
  const type = (name: string) => columns[index.get(name)!]?.type;
  const cell = (row: Row, name: string) => row[index.get(name)!] ?? null;
  function amount(row: Row | undefined, metric: string) {
    const value = row && cell(row, metric);
    if (value == null) return null;
    const raw = text(value).trim();
    if (/^[+-]?\d+$/.test(raw)) return BigInt(raw);
    return numeric(raw) ? Number(raw) : null;
  }
  function keyed(keys: string[]) {
    const result = new Map<string, Row>();
    for (const row of rows) {
      const key = JSON.stringify(keys.map((name) => comparable(cell(row, name))));
      if (result.has(key)) return;
      result.set(key, row);
    }
    return result;
  }
  function series(date: string, metric: string) {
    const sums = new Map<bigint, { date: string; sum: Amount }>();
    let start: bigint | undefined;
    for (const row of rows) {
      const day = cell(row, date);
      if (typeof day !== 'string' || !day) continue;
      // Date.parse сохраняет только миллисекунды.
      const fraction = day.match(/\.(\d+)/)?.[1] ?? '';
      const time = BigInt(timestamp(day)) * 1000000n + BigInt(fraction.padEnd(9, '0').slice(3, 9));
      if (start === undefined || time < start) start = time;
      const point = sums.get(time) ?? { date: day, sum: null };
      const value = amount(row, metric);
      if (value !== null) {
        const sum = point.sum ?? 0n;
        point.sum =
          typeof sum === 'bigint' && typeof value === 'bigint'
            ? sum + value
            : Number(sum) + Number(value);
      }
      sums.set(time, point);
    }
    return new Map(Array.from(sums, ([time, point]) => [time - start!, point]));
  }
  function isDate(name: string) {
    let found = false;
    for (const row of rows) {
      const value = cell(row, name);
      if (value == null || value === '') continue;
      if (typeof value !== 'string' || !Number.isFinite(timestamp(value))) return false;
      found = true;
    }
    return found;
  }
  function record(row: Row | undefined) {
    return row && Object.fromEntries(columns.map(({ name }, i) => [name, row[i]]));
  }
  return { index, type, cell, amount, keyed, series, isDate, record };
}

export function comparison(a: Table, b: Table) {
  const left = snapshot(a),
    right = snapshot(b);
  const schema = Array.from(new Set([...left.index.keys(), ...right.index.keys()]), (name) => ({
    name,
    before: left.type(name),
    after: right.type(name),
  })).filter((column) => column.before !== column.after);
  const ambiguous = left.index.size !== a.columns.length || right.index.size !== b.columns.length;
  const common = ambiguous ? [] : [...left.index.keys()].filter((name) => right.index.has(name));
  const metrics = common.filter((name) =>
    [left, right].every((side) => ['integer', 'duration', 'number'].includes(side.type(name)!)),
  );
  const dates = common.filter((name) => left.isDate(name) && right.isDate(name));

  function compare(keys: string[], metric: string): { rows: Change[]; error?: string } {
    if (ambiguous)
      return { rows: [], error: 'В снимке повторяются имена колонок. Задайте уникальные имена.' };
    if (!common.length) return { rows: [], error: 'Нет общих колонок для сопоставления строк.' };
    if (!keys.length || keys.some((name) => !common.includes(name)))
      return { rows: [], error: 'Выберите ключ из общих колонок.' };
    const first = left.keyed(keys),
      second = right.keyed(keys);
    if (!first || !second)
      return { rows: [], error: 'Ключ повторяется. Добавьте колонки к ключу.' };
    const rows: Change[] = [];
    for (const key of new Set([...first.keys(), ...second.keys()])) {
      const before = first.get(key),
        after = second.get(key);
      if (
        before &&
        after &&
        common.every(
          (name) => comparable(left.cell(before, name)) === comparable(right.cell(after, name)),
        )
      )
        continue;
      rows.push({
        kind: !before ? 'added' : !after ? 'removed' : 'changed',
        key: keys.map((name) => (before ? left.cell(before, name) : right.cell(after!, name))),
        before: left.record(before),
        after: right.record(after),
        ...difference(left.amount(before, metric), right.amount(after, metric)),
      });
    }
    return { rows };
  }

  function periods(date: string, metric: string) {
    if (!dates.includes(date) || !metrics.includes(metric)) return [];
    const first = left.series(date, metric),
      second = right.series(date, metric);
    return [...new Set([...first.keys(), ...second.keys()])]
      .sort((a, b) => Number(a - b))
      .map((offset) => {
        const x = first.get(offset),
          y = second.get(offset);
        const before = x?.sum ?? null,
          after = y?.sum ?? null;
        return {
          offset: Number(offset) / 1000000,
          beforeDate: x?.date ?? null,
          afterDate: y?.date ?? null,
          before: output(before),
          after: output(after),
          ...difference(before, after),
        };
      });
  }

  return { schema, common, metrics, dates, compare, periods };
}
