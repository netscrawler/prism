import type { GetExplorationCatalogResponse } from '../../../shared/api';

export type Relation = GetExplorationCatalogResponse['objects'][number];

export function objectKey(item: Relation) {
  return JSON.stringify([item.schema, item.name]);
}

export function bySchema(objects: Relation[], search: string, keys?: string[]) {
  const query = search.trim().toLowerCase();
  const matches = (text?: string) => text?.toLowerCase().includes(query);
  const groups = new Map<string, Relation[]>();
  if (keys) {
    const current = new Map(objects.map((item) => [objectKey(item), item]));
    objects = keys.flatMap((key) => current.get(key) ?? []);
  }
  for (const item of objects) {
    if (
      query &&
      !matches(item.schema) &&
      !matches(item.name) &&
      !matches(item.description) &&
      !item.columns.some((column) => matches(column.name) || matches(column.description))
    )
      continue;
    const group = groups.get(item.schema);
    if (group) group.push(item);
    else groups.set(item.schema, [item]);
  }
  return groups;
}

export function selectSQL(item: Relation, selected: string[]) {
  const quote = (name: string) => '"' + name.replaceAll('"', '""') + '"';
  const columns = item.columns
    .filter((col) => selected.includes(col.name))
    .map((col) => quote(col.name));
  return columns.length
    ? `SELECT ${columns.join(', ')} FROM ${quote(item.schema)}.${quote(item.name)};`
    : '';
}
