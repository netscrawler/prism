type Context = {
  tables: string[];
  fieldsByTable: Map<string, string[]>;
  params: string[];
};

const luaKeywords = new Set(
  'and break do else elseif end false for function goto if in local nil not or repeat return then true until while'.split(
    ' ',
  ),
);
const sqlKeywords = new Set(
  'all analyse analyze and any array as asc asymmetric both case cast check collate column constraint create cross current_date current_time current_timestamp current_user default deferrable desc describe distinct do else end except false fetch for foreign from full grant group having in initially inner intersect into is join lateral leading left limit natural not null offset on only or order outer pivot pivot_longer pivot_wider placing positional primary qualify references returning right sample select semi some summarize symmetric table then to trailing true union unique unpivot using variadic when where window with'.split(
    ' ',
  ),
);

export function luaRef(name: string) {
  return /^[a-z_]\w*$/i.test(name) && !luaKeywords.has(name)
    ? '.' + name
    : '[' + JSON.stringify(name) + ']';
}

export function sqlName(name: string, quoted = false) {
  return !quoted && /^[a-z_]\w*$/i.test(name) && !sqlKeywords.has(name.toLowerCase())
    ? name
    : '"' + name.replaceAll('"', '""') + '"';
}

function unquote(token: string) {
  return token.startsWith('"') ? token.slice(1).replace(/"$/, '').replaceAll('""', '"') : token;
}

function sql({ tables, fieldsByTable, params }: Context, query: string, cursor: number) {
  const tokens: string[] = [];
  let from = cursor,
    to = cursor,
    prefix = '',
    quoted = false,
    before = 0;
  // Пропускаем комментарии и строковые литералы, но читаем FROM и JOIN и справа от курсора.
  for (const match of query.matchAll(
    /--[^\n]*|\/\*[\s\S]*?(?:\*\/|$)|'(?:''|[^'])*(?:'|$)|"(?:""|[^"])*(?:"|$)|[\p{L}\p{N}_$]+|\S/gu,
  )) {
    const token = match[0];
    const end = match.index + token.length;
    const atCursor = match.index < cursor && cursor <= end;
    if (/^(--|\/\*|')/.test(token)) {
      if (atCursor) return;
      continue;
    }
    const nextWord =
      match.index === cursor && from === cursor && !sqlKeywords.has(token.toLowerCase());
    if ((atCursor || nextWord) && /^["\p{L}\p{N}_$]/u.test(token)) {
      from = match.index;
      quoted = token.startsWith('"');
      // Незакрытая кавычка может захватить весь остаток запроса.
      to = end;
      if (quoted && !/^[\p{L}\p{N}_$]*"$/u.test(query.slice(cursor, end))) {
        const name = unquote(token);
        const known =
          tables.includes(name) ||
          params.includes(name) ||
          name === '_params' ||
          tables.some((table) => fieldsByTable.get(table)?.includes(name));
        if (!known || !token.endsWith('"')) to = cursor;
      }
      prefix = unquote(query.slice(from, cursor)).toLowerCase();
    } else if (end <= cursor) before = tokens.length + 1;
    tokens.push(token);
  }
  const last = tokens[before - 1] ?? '';
  const names = [...tables, '_params'];
  const item = (name: string) => ({ label: name, insert: sqlName(name, quoted) });
  const matches = (name: string) => name.toLowerCase().startsWith(prefix);
  const sources = new Map<string, string>();
  let afterTable = -1;
  for (const [i, token] of tokens.entries()) {
    if (!/^(from|join)$/i.test(token) && !(token === ',' && i === afterTable)) continue;
    if (i === before - 1) return { from, to, items: names.filter(matches).map(item) };
    const table = unquote(tokens[i + 1] ?? '').toLowerCase();
    const name = names.find((t) => t.toLowerCase() === table);
    if (!name) continue;
    const aliasIndex = i + (tokens[i + 2]?.toLowerCase() === 'as' ? 3 : 2);
    const alias = tokens[aliasIndex] ?? '';
    const hasAlias = /^["\p{L}_]/u.test(alias) && !sqlKeywords.has(alias.toLowerCase());
    afterTable = hasAlias ? aliasIndex + 1 : i + 2;
    sources.set(hasAlias ? unquote(alias) : name, name);
  }
  const fields = (name: string) => (name === '_params' ? params : (fieldsByTable.get(name) ?? []));
  if (last === '.') {
    const qualifier = unquote(tokens[before - 2] ?? '').toLowerCase();
    const name =
      [...sources].find(([alias]) => alias.toLowerCase() === qualifier)?.[1] ??
      names.find((t) => t.toLowerCase() === qualifier);
    if (name) return { from, to, items: fields(name).filter(matches).map(item) };
    return;
  }
  if (!prefix && !quoted && !/^(select|where|on|by|having|,|\()$/i.test(last)) return;
  if (!sources.size) for (const table of tables) sources.set(table, table);
  const columns = [...sources].flatMap(([alias, table]) =>
    fields(table)
      .filter(matches)
      .map((name) => ({ alias, name })),
  );
  const counts = new Map<string, number>();
  for (const { name } of columns) {
    const key = name.toLowerCase();
    counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  const items = columns.map(({ alias, name }) => {
    if (counts.get(name.toLowerCase()) === 1) return item(name);
    const insert = sqlName(alias) + '.' + sqlName(name, quoted);
    return { label: insert, insert };
  });
  return { from, to, items };
}

function lua({ tables, fieldsByTable, params }: Context, query: string, cursor: number) {
  const left = query.slice(0, cursor);
  const path =
    /(?<![\w.:])(params|inputs)(?:(?:\.([a-zA-Z_]\w*)|\[(["'])((?:(?!\3)[^\\]|\\.)*)\3\])(?<record>\.records\[\w+\])?)?\.(?<prefix>[\p{L}\p{N}_]*)$/u.exec(
      left,
    );
  if (!path) return;
  for (const token of left.matchAll(
    /(?:--)?\[(=*)\[[\s\S]*?(?:\]\1\]|$)|--[^\n]*|"(?:[^"\\]|\\.)*(?:"|$)|'(?:[^'\\]|\\.)*(?:'|$)/g,
  )) {
    if (token.index < path.index && token.index + token[0].length > path.index) return;
  }
  const table = path[2] ?? path[4]?.replace(/\\(["'\\])/g, '$1');
  if (table && (path[1] !== 'inputs' || !tables.includes(table))) return;
  let names = path[1] === 'inputs' ? tables : params;
  if (table) names = path.groups!.record ? (fieldsByTable.get(table) ?? []) : ['records'];
  const prefix = path.groups!.prefix!;
  const from = cursor - prefix.length - 1;
  const to = cursor + /^[\p{L}\p{N}_]*/u.exec(query.slice(cursor))![0].length;
  const items = names
    .filter((name) => name.startsWith(prefix))
    .map((label) => ({
      label,
      insert: luaRef(label),
    }));
  return { from, to, items };
}

export function inputCompletion(
  language: 'sql' | 'lua',
  context: Context,
  query: string,
  cursor: number,
) {
  const result = language === 'sql' ? sql(context, query, cursor) : lua(context, query, cursor);
  return result?.items.length ? result : undefined;
}
