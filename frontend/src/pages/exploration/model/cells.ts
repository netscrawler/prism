import { decimalSeries } from './numbers';
import type { Step } from './columns';
import type { ExecuteExplorationResponse } from '../../../shared/api';

export type Row = ExecuteExplorationResponse['rows'][number];
export type Filter = {
  column: number;
  op: 'keep' | 'exclude' | 'contains';
  value: Row[number];
};

type History = { past: Step[][]; present: Step[]; future: Step[][] };
export const initialHistory: History = { past: [], present: [], future: [] };

export function historyReducer(
  { past, present, future }: History,
  action: Step[] | 'undo' | 'redo',
): History {
  if (action === 'undo') {
    const previous = past.at(-1);
    if (previous)
      return { past: past.slice(0, -1), present: previous, future: [present, ...future] };
  } else if (action === 'redo') {
    if (future[0]) return { past: [...past, present], present: future[0], future: future.slice(1) };
  } else {
    return { past: [...past, present], present: action, future: [] };
  }
  return { past, present, future };
}

export function applyFilters(rows: Row[], filters: Filter[]) {
  if (!filters.length) return rows;
  return rows.filter((row) =>
    filters.every(({ column, op, value }) => {
      const cell = row[column];
      if (op === 'contains')
        return cell != null && String(cell).toLowerCase().includes(String(value).toLowerCase());
      return op === 'keep' ? cell === value : cell !== value;
    }),
  );
}

export function related(rows: Row[], row: Row, column: number) {
  const key = row[column];
  if (key == null || key === '') return [];
  return rows.filter((other) => other !== row && other[column] === key);
}

export function selection(
  rows: Row[],
  columns: ExecuteExplorationResponse['columns'],
  start: [number, number],
  end: [number, number],
) {
  const top = Math.min(start[0], end[0]);
  const bottom = Math.max(start[0], end[0]);
  const left = Math.min(start[1], end[1]);
  const right = Math.max(start[1], end[1]);
  const single = top === bottom && left === right;
  const values: string[] = [];
  const numeric = columns
    .slice(left, right + 1)
    .map(({ type }) => ['integer', 'number', 'duration'].includes(type));
  function field(cell: Row[number], index: number) {
    const value = cell === null ? 'NULL' : String(cell);
    const number = numeric[index] && value.trim() ? Number(value) : NaN;
    if (Number.isFinite(number)) values.push(value);
    return !single && /[\t\r\n"]/.test(value) ? '"' + value.replaceAll('"', '""') + '"' : value;
  }
  const text = rows
    .slice(top, bottom + 1)
    .map((row) =>
      row
        .slice(left, right + 1)
        .map(field)
        .join('\t'),
    )
    .join('\n');
  let stats = decimalSeries(values)?.stats;
  if (!stats && values.length) {
    const numbers = values.map(Number);
    const sum = numbers.reduce((a, b) => a + b, 0);
    stats = {
      sum,
      average: sum / numbers.length,
      min: numbers.reduce((a, b) => Math.min(a, b)),
      max: numbers.reduce((a, b) => Math.max(a, b)),
    };
  }
  return { top, bottom, left, right, text, stats };
}
