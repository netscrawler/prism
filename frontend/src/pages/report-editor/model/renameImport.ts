export type RenamePair = { from: string; to: string };

const headers = [
  ['from', 'to'],
  ['source', 'target'],
  ['old', 'new'],
] as const;

function pair(from: unknown, to: unknown): RenamePair {
  if (
    typeof from !== 'string' ||
    typeof to !== 'string' ||
    !from ||
    !to ||
    /[\r\n\0]/.test(from + to)
  )
    throw new Error('В каждой паре нужны два непустых имени в одну строку.');
  return { from, to };
}

function jsonPairs(text: string) {
  let data: unknown;
  try {
    data = JSON.parse(text);
  } catch {
    throw new Error('Проверьте синтаксис JSON.');
  }
  if (Array.isArray(data)) {
    return data.map((item) => {
      for (const [from, to] of headers) {
        if (item && Object.hasOwn(item, from) && Object.hasOwn(item, to))
          return pair(item[from], item[to]);
      }
      throw new Error('Укажите в JSON пары from/to, source/target или old/new.');
    });
  }
  if (!data || typeof data !== 'object') throw new Error('Нужен объект или массив пар JSON.');
  return Object.entries(data).map(([from, to]) => pair(from, to));
}

function csvName(value: string) {
  const name = value.trim();
  return name.startsWith('"') ? name.slice(1, -1).replaceAll('""', '"') : name;
}

async function parse(extension: string, text: string) {
  if (extension === 'json') return jsonPairs(text);
  if (extension === 'yaml' || extension === 'yml') {
    let data: unknown;
    try {
      const { load, FAILSAFE_SCHEMA } = await import('js-yaml');
      data = load(text, { schema: FAILSAFE_SCHEMA });
    } catch {
      throw new Error('Проверьте синтаксис YAML.');
    }
    if (!data || typeof data !== 'object' || Array.isArray(data))
      throw new Error('В YAML укажите плоский список «поле: новое имя».');
    return Object.entries(data).map(([from, to]) => pair(from, to));
  }
  const lines = text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
  if (extension === 'csv') {
    const rows = lines.map((line, i) => {
      const match = /^("(?:[^"]|"")*"\s*|[^",]*),(\s*"(?:[^"]|"")*"|[^",]*)$/.exec(line);
      if (!match) throw new Error(`В строке CSV № ${i + 1} нужны две колонки через запятую.`);
      return pair(csvName(match[1]!), csvName(match[2]!));
    });
    if (
      headers.some(
        ([from, to]) => rows[0]?.from.toLowerCase() === from && rows[0].to.toLowerCase() === to,
      )
    )
      rows.shift();
    return rows;
  }
  throw new Error('Выберите файл CSV, JSON или YAML.');
}

export async function importRenames(file: File, current: RenamePair[]): Promise<RenamePair[]> {
  if (file.size > 100 * 1024) throw new Error('Размер файла не должен превышать 100 КиБ.');
  let text: string;
  try {
    text = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer());
  } catch {
    throw new Error('Не удалось прочитать файл. Проверьте кодировку UTF-8.');
  }
  const rows = await parse(file.name.slice(file.name.lastIndexOf('.') + 1).toLowerCase(), text);
  if (!rows.length) throw new Error('В файле нет пар для переименования.');
  const seen = new Set(current.map(({ from }) => from));
  const result = [...current];
  for (const row of rows) {
    if (seen.has(row.from)) continue;
    seen.add(row.from);
    result.push(row);
  }
  return result;
}
