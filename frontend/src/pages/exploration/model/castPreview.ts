import type { Row } from './cells';
import { castValue, groupKey } from './columns';

export function castPreview(rows: Row[], column: number, from: string, to: string) {
  const first = new Map<Row[number], string>();
  const merged: string[] = [],
    errors: string[] = [];
  for (const row of rows) {
    const value = row[column];
    if (value == null) continue;
    const text = String(value);
    const converted = castValue(text, to);
    if (converted === null) {
      if (errors.length < 3 && !errors.includes(text)) errors.push(text);
      continue;
    }
    const key = groupKey(converted, to);
    const previous = first.get(key);
    if (previous === undefined) first.set(key, text);
    else if (previous !== text && groupKey(previous, from) !== groupKey(text, from)) {
      if (!merged.length) merged.push(previous);
      if (merged[0] === previous && merged.length < 3 && !merged.includes(text)) merged.push(text);
    }
  }
  return { merged, errors };
}
