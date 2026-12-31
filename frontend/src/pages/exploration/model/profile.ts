import { decimalSeries } from './numbers';
import type { ExecuteExplorationResponse as Table } from '../../../shared/api';
import type { Row } from './cells';
import { groupKey, numeric } from './columns';

type Cell = Row[number];

function field(rows: Row[], column: Table['columns'][number], index: number) {
  const counts = new Map<Cell, { value: string | null; count: number }>();
  for (const row of rows) {
    const value = row[index] ?? null;
    const key = groupKey(value, column.type);
    const entry = counts.get(key);
    if (entry) entry.count++;
    else counts.set(key, { value: value === null ? null : String(value), count: 1 });
  }
  const nulls = counts.get(null)?.count ?? 0;
  const empty = counts.get('')?.count ?? 0;
  const distinct = counts.size;
  const duplicates = rows.length - distinct;
  const key = rows.length > 0 && !nulls && !empty && !duplicates;
  const values = Array.from(counts.values(), (entry) => entry.value).filter(
    (value): value is string => value !== null && value !== '',
  );
  let type = 'Текст';
  if (!values.length) type = '—';
  else if (values.every(numeric)) type = 'Число';
  else if (values.every((value) => /^(true|false)$/i.test(value))) type = 'Логический';
  else if (
    values.every(
      (value) => /^\d{4}-\d{2}-\d{2}(?:[T ].*)?$/.test(value) && Number.isFinite(Date.parse(value)),
    )
  )
    type = 'Дата';
  const numericColumn = ['integer', 'number', 'duration'].includes(column.type);
  const numbers =
    type === 'Число' && numericColumn
      ? rows.map((row) => (row[index] == null || row[index] === '' ? NaN : Number(row[index])))
      : undefined;
  // Числа в текстовом поле могут ссылаться на числовой ключ без смены типа самого поля.
  const domain =
    type === 'Число' && !numericColumn
      ? new Set(values.map((value) => groupKey(value.trim(), 'number')))
      : counts;
  const scale =
    numbers?.reduce(
      (max, value) => (Number.isFinite(value) ? Math.max(max, Math.abs(value)) : max),
      0,
    ) || 1;
  return {
    domain,
    scale,
    counts,
    numbers,
    summary: { name: column.name, type, distinct, duplicates, nulls, empty, key },
  };
}

export function histogram(values: number[]) {
  const min = values[0]!,
    max = values.at(-1)!;
  const size = min === max ? 1 : Math.min(10, Math.ceil(Math.sqrt(values.length)));
  function boundary(i: number) {
    if (i === 0) return min;
    if (i === size) return max;
    const fraction = i / size;
    return Number.isFinite(max - min)
      ? min + (max - min) * fraction
      : min * (1 - fraction) + max * fraction;
  }
  const bins = Array.from({ length: size }, (_, i) => ({
    from: boundary(i),
    to: boundary(i + 1),
    count: 0,
  }));
  let i = 0;
  for (const value of values) {
    while (i < size - 1 && value >= bins[i]!.to) i++;
    bins[i]!.count++;
  }
  return bins;
}

function describe(numbers: number[], scale: number, rows: Row[], selected: number) {
  const exact = decimalSeries(
    rows.map((row) => row[selected]).filter((value) => value != null && value !== ''),
  );
  if (exact) return exact.describe();
  const values = numbers.filter(Number.isFinite).sort((a, b) => a - b);
  const min = values[0]!,
    max = values.at(-1)!;
  function percentile(p: number) {
    const position = (values.length - 1) * p;
    const fraction = position % 1;
    return values[Math.floor(position)]! * (1 - fraction) + values[Math.ceil(position)]! * fraction;
  }
  const p25 = percentile(0.25),
    p75 = percentile(0.75);
  const margin = 1.5 * (p75 - p25);
  const outliers = values.filter((x) => x < p25 - margin || x > p75 + margin);
  const average = values.reduce((sum, value) => sum + value / scale, 0) / values.length;
  const variance =
    values.reduce((sum, value) => sum + (value / scale - average) ** 2, 0) / values.length;
  return {
    min,
    max,
    mean: average * scale,
    median: percentile(0.5),
    p25,
    p75,
    p95: percentile(0.95),
    deviation: Math.sqrt(variance) * scale,
    outliers,
    bins: histogram(values),
  };
}

function correlation(xs: number[], ys: number[], scaleX: number, scaleY: number) {
  let n = 0,
    meanX = 0,
    meanY = 0,
    xx = 0,
    yy = 0,
    xy = 0;
  for (let i = 0; i < xs.length; i++) {
    const x = xs[i]! / scaleX,
      y = ys[i]! / scaleY;
    if (!Number.isFinite(x) || !Number.isFinite(y)) continue;
    n++;
    const dx = x - meanX,
      dy = y - meanY;
    meanX += dx / n;
    meanY += dy / n;
    xx += dx * (x - meanX);
    yy += dy * (y - meanY);
    xy += dx * (y - meanY);
  }
  const r = xy / (Math.sqrt(xx) * Math.sqrt(yy));
  if (Number.isFinite(r)) return Math.max(-1, Math.min(1, r));
}

type Field = ReturnType<typeof field>;

function references(source: Field, target: Field) {
  if (!target.summary.key || source.summary.type !== target.summary.type) return false;
  if (target.domain.size !== target.summary.distinct) return false;
  for (const value of source.domain.keys()) {
    if (value !== null && value !== '' && !target.domain.has(value)) return false;
  }
  return true;
}

export function profile(data: Table, full = false, selected = 0) {
  const rows = full ? data.rows : data.rows.slice(0, 500);
  const count = rows.length;
  const keys = new Set<string>();
  for (const row of rows)
    keys.add(JSON.stringify(data.columns.map(({ type }, i) => groupKey(row[i] ?? null, type))));
  const distinct = keys.size;
  if (!data.columns[selected]) selected = 0;
  const chosen = data.columns[selected];
  const current = chosen && field(rows, chosen, selected);
  const correlations: { name: string; r: number }[] = [];
  const links: { from: string; to: string }[] = [];
  const columns = data.columns.map((column, i) => {
    if (current && i === selected) return current.summary;
    const other = field(rows, column, i);
    if (!current) return other.summary;
    if (current.numbers && other.numbers) {
      const r = correlation(current.numbers, other.numbers, current.scale, other.scale);
      if (r !== undefined) correlations.push({ name: column.name, r });
    }
    const name = current.summary.name;
    if (references(other, current)) links.push({ from: column.name, to: name });
    if (references(current, other)) links.push({ from: name, to: column.name });
    return other.summary;
  });
  const frequencies = Array.from(current?.counts.values() ?? [])
    .sort((a, b) => b.count - a.count)
    .slice(0, 10);
  return {
    count,
    total: data.rows.length,
    distinct,
    duplicates: count - distinct,
    columns,
    frequencies,
    numeric: current?.numbers && describe(current.numbers, current.scale, rows, selected),
    correlations,
    links,
  };
}
