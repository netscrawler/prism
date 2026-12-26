import type { Node } from 'jsonc-parser';
import { formatJson, parseSource } from './Document';

// Скаляр хранит JSON-литерал, чтобы число не прошло через округление Number.
type Value = string | Map<string, Value> | Value[];
type Field = {
  key: string;
  label: string;
  before: string | undefined;
  local: string | undefined;
  server: string | undefined;
};

function read(text: string) {
  function value(node: Node): Value {
    if (node.type === 'array') return node.children!.map(value);
    if (node.type === 'object')
      return new Map(
        node.children!.map((member) => {
          const [name, child] = member.children!;
          return [name!.value, value(child!)];
        }),
      );
    return node.type === 'string'
      ? JSON.stringify(node.value)
      : text.slice(node.offset, node.offset + node.length);
  }
  return value(parseSource(text));
}

function json(value: Value, sorted = false): string {
  if (typeof value === 'string') return value;
  if (Array.isArray(value)) return '[' + value.map((item) => json(item, sorted)).join(',') + ']';
  const keys = [...value.keys()];
  if (sorted) keys.sort();
  return (
    '{' + keys.map((k) => JSON.stringify(k) + ':' + json(value.get(k)!, sorted)).join(',') + '}'
  );
}

function identity(item: Value): string | undefined {
  if (!(item instanceof Map)) return;
  const id = item.get('id');
  if (typeof id === 'string' && id.startsWith('"')) return JSON.parse(id);
  const blocks = item.get('blocks');
  if (Array.isArray(blocks)) return blocks.map(identity).join(', ');
}

function display(value?: Value) {
  if (value === undefined) return;
  const text = json(value, true);
  if (!Array.isArray(value)) return text;
  const ids = value.map(identity);
  return (
    (ids.length && ids.every(Boolean) ? ids.join(' → ') : 'Элементов — ' + value.length) +
    '\n' +
    text
  );
}

export function reviewReport(base: string, local: string, server = base) {
  const fields: Field[] = [];
  function compare(
    before: Value | undefined,
    mine: Value | undefined,
    current: Value | undefined,
    path: string[],
    label: string,
  ): (selected: Set<string>) => Value | undefined {
    if (before instanceof Map && mine instanceof Map && current instanceof Map) {
      const keys = new Set([...current.keys(), ...mine.keys(), ...before.keys()]);
      const children = [...keys].map((key) => ({
        key,
        merge: compare(
          before.get(key),
          mine.get(key),
          current.get(key),
          [...path, key],
          label ? label + '.' + key : key,
        ),
      }));
      return (selected) => {
        const result = new Map<string, Value>();
        for (const child of children) {
          const value = child.merge(selected);
          if (value !== undefined) result.set(child.key, value);
        }
        return result;
      };
    }
    if (Array.isArray(before) && Array.isArray(mine) && Array.isArray(current)) {
      const ids = before.map(identity);
      const sameOrder = (list: Value[]) =>
        list.length === ids.length && list.every((item, i) => identity(item) === ids[i]);
      if (
        ids.every(Boolean) &&
        new Set(ids).size === ids.length &&
        sameOrder(mine) &&
        sameOrder(current)
      ) {
        const children = before.map((item, i) =>
          compare(item, mine[i], current[i], [...path, String(i)], label + '[' + ids[i] + ']'),
        );
        return (selected) => children.map((merge) => merge(selected)!);
      }
    }
    const key = JSON.stringify(path);
    const field = {
      key,
      label,
      before: display(before),
      local: display(mine),
      server: display(current),
    };
    if (field.before !== field.local || field.before !== field.server) fields.push(field);
    return (selected) => (selected.has(key) ? mine : current);
  }
  const original = read(base);
  const merge = compare(original, read(local), server === base ? original : read(server), [], '');
  return { fields, merge: (selected: Set<string>) => formatJson(json(merge(selected)!)).text };
}
