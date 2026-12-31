import type { GetExplorationResultResponse as Table } from '../../../shared/api';
import { timestamp } from './charts';
import { groupKey, numeric } from './columns';
import { decimalUnits } from './numbers';

type Row = Table['rows'][number];
type Conflict = { side: 'before' | 'after'; record: Record<string, unknown> };
export type Difference = {
  delta: number | string | null;
  percent: number | null;
  approximate?: boolean;
};
type Change = Difference & {
  kind: 'added' | 'removed' | 'changed';
  key: Row;
  before?: Record<string, unknown>;
  after?: Record<string, unknown>;
};

// preserveNumber сохраняет точные числа как JSON.rawJSON без строкового преобразования.
function text(value: Row[number]) {
  return typeof value === 'string' ? value : JSON.stringify(value);
}

function difference(
  a: string[],
  b: string[],
): Difference & {
  before: number | string | null;
  after: number | string | null;
} {
  const values = decimalUnits([...a, ...b]);
  if (!values) return { before: null, after: null, delta: null, percent: null };
  const { units, format } = values;
  const sum = (x: bigint, y: bigint) => x + y;
  const left = units.slice(0, a.length).reduce(sum, 0n);
  const right = units.slice(a.length).reduce(sum, 0n);
  const before = a.length ? format(left) : null;
  const after = b.length ? format(right) : null;
  const delta = before === null || after === null ? null : format(right - left);
  if (!left || delta === null) return { before, after, delta, percent: null };
  const numerator = (right - left) * 100n;
  const integer = Number(numerator / left);
  if (numerator % left === 0n && Number.isSafeInteger(integer))
    return { before, after, delta, percent: integer };
  // Сумма и разница могут выйти за диапазон DOUBLE даже при конечном проценте.
  const places = Math.max(0, 20 + String(left).length - String(numerator).length);
  const quotient = (numerator * 10n ** BigInt(places)) / left;
  const percent = Number(quotient + 'e-' + places);
  if (!Number.isFinite(percent)) return { before, after, delta, percent: null };
  return { before, after, delta, percent, approximate: true };
}

function snapshot({ columns, rows }: Table) {
  const index = new Map(columns.map(({ name }, i) => [name, i]));
  const type = (name: string) => columns[index.get(name)!]?.type;
  const cell = (row: Row, name: string) => row[index.get(name)!] ?? null;
  function comparable(row: Row, name: string) {
    const value = cell(row, name);
    if (typeof value === 'string' && type(name) === 'number' && numeric(value))
      return groupKey(value.trim(), 'number');
    if (value === null || typeof value === 'boolean' || typeof value === 'string')
      return JSON.stringify(value);
    return groupKey(text(value), 'number');
  }
  function amounts(group: Row[] = [], metric: string) {
    return group
      .map((row) => text(cell(row, metric)).trim())
      .filter(numeric)
      .map((raw) => raw.replace(/^([+-]?)\./, (_, sign: string) => sign + '0.'));
  }
  function keyed(keys: string[]) {
    const result = new Map<string, Row[]>();
    for (const row of rows) {
      const key = JSON.stringify(keys.map((name) => comparable(row, name)));
      const group = result.get(key);
      if (group) group.push(row);
      else result.set(key, [row]);
    }
    return result;
  }
  function series(date: string) {
    const sums = new Map<bigint, { date: string; rows: Row[] }>();
    let start: bigint | undefined;
    for (const row of rows) {
      const day = cell(row, date);
      if (typeof day !== 'string' || !day) continue;
      // Date.parse сохраняет только миллисекунды.
      const fraction = day.match(/\.(\d+)/)?.[1] ?? '';
      const time = BigInt(timestamp(day)) * 1000000n + BigInt(fraction.padEnd(9, '0').slice(3, 9));
      if (start === undefined || time < start) start = time;
      const point = sums.get(time);
      if (point) point.rows.push(row);
      else sums.set(time, { date: day, rows: [row] });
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
  function record(row: Row) {
    return Object.fromEntries(columns.map(({ name }, i) => [name, row[i]]));
  }
  return { index, type, cell, comparable, amounts, keyed, series, isDate, record };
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

  function compare(
    keys: string[],
    metric: string,
    sum = false,
  ): { rows: Change[]; error?: string; conflicts?: Conflict[] } {
    if (ambiguous)
      return { rows: [], error: 'В снимке повторяются имена колонок. Задайте уникальные имена.' };
    if (!common.length) return { rows: [], error: 'Нет общих колонок для сопоставления строк.' };
    if (!keys.length || keys.some((name) => !common.includes(name)))
      return { rows: [], error: 'Выберите ключ из общих колонок.' };
    const first = left.keyed(keys),
      second = right.keyed(keys);
    if (sum && (!metrics.includes(metric) || keys.includes(metric)))
      return { rows: [], error: 'Выберите числовой показатель вне ключа.' };
    if (!sum) {
      const conflicts: Conflict[] = [];
      for (const [groups, source, side] of [
        [first, left, 'before'],
        [second, right, 'after'],
      ] as const) {
        for (const group of groups.values()) {
          if (group.length > 1)
            for (const row of group) conflicts.push({ side, record: source.record(row) });
        }
      }
      if (conflicts.length)
        return {
          rows: [],
          error:
            'Ключ повторяется. Выберите другую колонку или добавьте в ключ ещё одно измерение.',
          conflicts,
        };
    }
    const rows: Change[] = [];
    for (const key of new Set([...first.keys(), ...second.keys()])) {
      const x = first.get(key),
        y = second.get(key);
      const before = x?.[0],
        after = y?.[0];
      if (
        !sum &&
        before &&
        after &&
        common.every((name) => left.comparable(before, name) === right.comparable(after, name))
      )
        continue;
      const {
        before: previous,
        after: current,
        ...change
      } = difference(left.amounts(x, metric), right.amounts(y, metric));
      if (sum && before && after && previous === current) continue;
      const keyValues = keys.map((name) =>
        before ? left.cell(before, name) : right.cell(after!, name),
      );
      function aggregate(value: string | number | null) {
        return {
          ...Object.fromEntries(keys.map((name, i) => [name, keyValues[i]])),
          [metric]: value,
        };
      }
      rows.push({
        kind: !before ? 'added' : !after ? 'removed' : 'changed',
        key: keyValues,
        before: before && (sum ? aggregate(previous) : left.record(before)),
        after: after && (sum ? aggregate(current) : right.record(after)),
        ...change,
      });
    }
    return { rows };
  }

  function periods(date: string, metric: string) {
    if (!dates.includes(date) || !metrics.includes(metric)) return [];
    const first = left.series(date),
      second = right.series(date);
    return [...new Set([...first.keys(), ...second.keys()])]
      .sort((a, b) => Number(a - b))
      .map((offset) => {
        const x = first.get(offset),
          y = second.get(offset);
        return {
          offset: Number(offset) / 1000000,
          beforeDate: x?.date ?? null,
          afterDate: y?.date ?? null,
          ...difference(left.amounts(x?.rows, metric), right.amounts(y?.rows, metric)),
        };
      });
  }

  return { schema, common, metrics, dates, compare, periods };
}
