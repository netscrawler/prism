import type { ExecuteExplorationResponse as Table } from '../../../shared/api';
import type { Row } from './cells';
import { timeKey, timestamp } from './charts';
import { groupKey } from './columns';

type Cell = Row[number];
export type Level = { column: number; value: Cell };

function append<K>(groups: Map<K, Row[]>, key: K, row: Row) {
  const group = groups.get(key);
  if (group) group.push(row);
  else groups.set(key, [row]);
}

export function drilldown(
  data: Table,
  path: Level[],
  metric: number,
  time: number,
  dimension: number,
) {
  const key = (column: number, value: Cell) => groupKey(value, data.columns[column]!.type);
  const filters = path.map(({ column, value }) => ({ column, match: key(column, value) }));
  const rows = data.rows.filter((row) =>
    filters.every(({ column, match }) => key(column, row[column]!) === match),
  );
  const groups = new Map<Cell, Row[]>();
  const dates = new Map<number, Row[]>();
  for (const row of rows) {
    if (dimension >= 0) append(groups, key(dimension, row[dimension]!), row);
    if (time >= 0) {
      const position = timestamp(timeKey(String(row[time]), data.columns[time]!.type));
      if (Number.isFinite(position)) append(dates, position, row);
    }
  }

  function total(group: Row[]) {
    if (metric < 0) return group.length;
    let sum: number | null = null;
    for (const row of group) {
      const value = row[metric];
      if (value != null && value !== '') sum = (sum ?? 0) + Number(value);
    }
    return Number.isFinite(sum) ? sum : null;
  }

  return {
    rows,
    total: total(rows),
    groups: Array.from(groups.values(), (group) => ({
      value: group[0]![dimension]!,
      total: total(group),
    })),
    points: Array.from(dates, ([position, group]) => ({
      x: timeKey(String(group[0]![time]), data.columns[time]!.type),
      position,
      y: total(group),
    })).sort((a, b) => a.position - b.position),
  };
}
