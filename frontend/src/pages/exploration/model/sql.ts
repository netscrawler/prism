import type { Relation } from './catalog';

export type Dialect = 'postgres' | 'duckdb';
export type SQLTable = Pick<Relation, 'name' | 'columns' | 'description'> & { schema?: string };

export function* tokens(text: string) {
  const pattern =
    /--[^\r\n]*|\/\*|\$(?:[\p{L}_][\p{L}\p{N}_]*)?\$|[eE]'(?:''|\\[\s\S]|[^'\\])*(?:'|$)|'(?:''|[^'])*(?:'|$)|"(?:""|[^"])*(?:"|$)|[@$][a-zA-Z_]\w*|[\p{L}\p{N}_][\p{L}\p{N}_$]*|\S/gu;
  let match;
  while ((match = pattern.exec(text))) {
    const start = match.index;
    const token = match[0];
    if (token === '/*') {
      const comment = /\/\*|\*\//g;
      comment.lastIndex = pattern.lastIndex;
      let depth = 1;
      while (depth) {
        const part = comment.exec(text);
        if (!part) break;
        depth += part[0] === '/*' ? 1 : -1;
      }
      pattern.lastIndex = depth ? text.length : comment.lastIndex;
    } else if (token.startsWith('$') && token.endsWith('$') && token.length > 1) {
      const end = text.indexOf(token, pattern.lastIndex);
      pattern.lastIndex = end < 0 ? text.length : end + token.length;
    }
    yield {
      start,
      end: pattern.lastIndex,
      value: text.slice(start, pattern.lastIndex),
      comment: token.startsWith('--') || token === '/*',
    };
  }
}

export function splitSQL(text: string, dialect: Dialect) {
  const statements: { sql: string; names: string[] }[] = [];
  const names = new Set<string>();
  const prefix = dialect === 'postgres' ? '@' : '$';
  let start = 0,
    content = false;
  function finish(end: number) {
    if (content) statements.push({ sql: text.slice(start, end).trim(), names: [...names] });
    start = end + 1;
    names.clear();
    content = false;
  }
  for (const token of tokens(text)) {
    if (token.comment) continue;
    if (token.value === ';') {
      finish(token.start);
      continue;
    }
    content = true;
    if (token.value.startsWith(prefix) && /^[@$][a-zA-Z_]\w*$/.test(token.value))
      names.add(token.value.slice(1));
  }
  finish(text.length);
  return statements;
}

const clauses = /^(from|where|having|limit|offset|order|group|union|returning|qualify)$/i;
const keyword =
  /^(select|distinct|with|as|and|or|not|null|is|on|join|left|right|full|inner|outer|cross|by|asc|desc|case|when|then|else|end|explain|analyze|insert|into|values|create|temporary|temp|table|update|set|delete)$/i;

export function formatSQL(text: string) {
  let out = '',
    end = 0;
  for (const { start, end: next, value } of tokens(text)) {
    const gap = text.slice(end, start);
    const line = clauses.test(value) && gap && out;
    out +=
      (line ? '\n' : gap) +
      (clauses.test(value) || keyword.test(value) ? value.toUpperCase() : value);
    end = next;
  }
  return out.trim();
}

const functions = {
  postgres: ['date_trunc', 'to_char', 'generate_series', 'string_agg', 'jsonb_agg', 'now'],
  duckdb: ['date_trunc', 'strftime', 'range', 'list', 'unnest', 'arg_max'],
};
export const quote = (value: string) => '"' + value.replaceAll('"', '""') + '"';
const unquote = (value: string) =>
  value.startsWith('"') ? value.slice(1).replace(/"$/, '').replaceAll('""', '"') : value;

export function suggestSQL(text: string, cursor: number, dialect: Dialect, tables: SQLTable[]) {
  const words: string[] = [];
  let from = cursor,
    to = cursor;
  for (const { start, end, value, comment } of tokens(text)) {
    if (value === ';') {
      if (start >= cursor) break;
      words.length = 0;
      continue;
    }
    if (start < cursor && end >= cursor) {
      if (comment || /^([eE]?'|\$)/.test(value)) return;
      if (/^["\p{L}_]/u.test(value)) {
        from = start;
        to = end;
        continue;
      }
    }
    if (!comment) words.push(value);
  }
  const prefix = unquote(text.slice(from, cursor)).toLowerCase();
  const before = text.slice(0, from);
  const qualifier = /("(?:""|[^"])*"|[\p{L}\p{N}_]+)\.\s*$/u.exec(before);
  const scope = qualifier && unquote(qualifier[1]!).toLowerCase();
  const inFrom = /\b(from|join)\s*$/i.test(before);
  const items: { label: string; insert: string }[] = [];
  function add(name: string, insert: string, ...details: (string | undefined)[]) {
    if (name.toLowerCase().startsWith(prefix) && items.length < 100)
      items.push({ label: [name, ...details].filter(Boolean).join(' · '), insert });
  }
  const sources = new Map<string, SQLTable>();
  for (let i = 0; i < words.length; i++) {
    if (!/^(from|join)$/i.test(words[i]!)) continue;
    const schema = words[i + 2] === '.' ? unquote(words[i + 1]!) : undefined;
    let pos = i + (schema ? 3 : 1);
    const name = unquote(words[pos] ?? '');
    const table = tables.find(
      (t) => (!schema || t.schema === schema) && t.name.toLowerCase() === name.toLowerCase(),
    );
    if (!table) continue;
    if (words[++pos]?.toLowerCase() === 'as') pos++;
    const alias = words[pos] ?? '';
    const hasAlias = /^["\p{L}_]/u.test(alias) && !keyword.test(alias) && !clauses.test(alias);
    sources.set(hasAlias ? alias : quote(name), table);
    if (hasAlias && !scope && !inFrom) add(unquote(alias), alias, table.name);
  }
  if (!scope && !inFrom) {
    for (const fn of [
      'count',
      'sum',
      'min',
      'max',
      'avg',
      'coalesce',
      'round',
      ...functions[dialect],
    ])
      add(fn, fn + '(', 'функция');
  }
  for (const table of tables) {
    if (scope && scope !== table.schema?.toLowerCase()) continue;
    add(
      table.name,
      (!scope && table.schema ? quote(table.schema) + '.' : '') + quote(table.name),
      table.schema,
      table.description,
    );
    if (items.length >= 100) break;
  }
  if (!inFrom) {
    const candidates = sources.size ? sources : tables.map((t) => [t.name, t] as const);
    for (const [alias, table] of candidates) {
      if (scope && unquote(alias).toLowerCase() !== scope) continue;
      for (const field of table.columns)
        add(field.name, quote(field.name), field.type, field.description);
      if (items.length >= 100) break;
    }
  }
  if (!scope && !prefix && !inFrom && !/\b(select|where|on|by|having)\s+$/i.test(before)) return;
  return { from, to, items };
}
