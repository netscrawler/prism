import { applyEdits, format, findNodeAtLocation as at, type Node } from 'jsonc-parser';
import { inspect, parseSource, readBase } from '../../../entities/report-draft';
import {
  diffReportVersions,
  getReportVersion,
  readError,
  rollbackReport,
} from '../../../shared/api';

function exact(text: string, node?: Node) {
  if (!node) throw new Error('В ответе нет значения.');
  return text.slice(node.offset, node.offset + node.length);
}

export async function snapshot(id: string, version: number, signal: AbortSignal) {
  const result = await getReportVersion({ path: { id, version }, signal, parseAs: 'stream' });
  if (!result.response?.ok) throw readError(result);
  const raw = await result.response.text();
  const root = parseSource(raw);
  if (at(root, ['version'])?.value !== version) throw new Error('Получена другая версия отчёта.');
  const text = exact(raw, at(root, ['dsl']));
  const meta = inspect(text);
  const pretty = applyEdits(text, format(text, undefined, { insertSpaces: true, tabSize: 2 }));
  const dsl = at(root, ['dsl'])!;
  const references = new Set<string>();
  function add(label: string, ref?: Node) {
    if (ref?.type === 'string' && ref.value) references.add(label + ' «' + ref.value + '»');
  }
  for (const name of at(dsl, ['recipients'])?.children ?? []) add('получатель', name);
  for (const name of at(dsl, ['crons'])?.children ?? []) add('расписание', name);
  for (const node of at(dsl, ['nodes'])?.children ?? []) {
    add('подключение', at(node, ['connection']));
    add('секрет', at(node, ['properties', 'secret']));
    add('скрипт', at(node, ['properties', 'script_name']));
  }
  return { ...meta, text: pretty, references: [...references] };
}

export async function compare(id: string, from: number, to: number, signal: AbortSignal) {
  const result = await diffReportVersions({
    path: { id },
    query: { from, to },
    signal,
    parseAs: 'stream',
  });
  if (!result.response?.ok) throw readError(result);
  const raw = await result.response.text();
  const changes = at(parseSource(raw), ['changes']);
  if (changes?.type !== 'array') throw new Error('Не удалось прочитать сравнение.');
  return (changes.children ?? []).map((change) => {
    const path = at(change, ['path'])?.value;
    if (typeof path !== 'string') throw new Error('Не удалось прочитать путь изменения.');
    function side(key: string) {
      const present = at(change, [key + '_present']);
      if (present?.type !== 'boolean') throw new Error('Не удалось определить наличие значения.');
      return present.value ? exact(raw, at(change, [key + '_value'])) : undefined;
    }
    return { path, before: side('old'), after: side('new') };
  });
}

export async function rollback(id: string, version: number, etag: string) {
  const result = await rollbackReport({
    path: { id },
    headers: { 'If-Match': etag },
    body: { version },
    parseAs: 'stream',
  });
  if (!result.response?.ok) throw readError(result);
  return readBase(result.response, id);
}
