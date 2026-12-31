import { getNodeValue, findNodeAtLocation } from 'jsonc-parser';
import { getReport, readError, validActions, type ObjectActions } from '../../../shared/api';
import { inspectNode, parseSource, type Base } from '../model/Document';

export async function loadBase(id: string, signal: AbortSignal): Promise<Base> {
  const { error, response } = await getReport({ path: { id }, signal, parseAs: 'stream' });
  if (!response?.ok) throw readError({ error, response });
  return readBase(response, id);
}

export async function readBase(response: Response, id?: string): Promise<Base> {
  const raw = await response.text();
  const root = parseSource(raw);
  const etag = response.headers.get('ETag');
  const reportId = findNodeAtLocation(root, ['id'])?.value;
  const active = findNodeAtLocation(root, ['active'])?.value;
  const archived = findNodeAtLocation(root, ['archived'])?.value;
  function fragment(key: string) {
    const node = findNodeAtLocation(root, [key]);
    return node ? raw.slice(node.offset, node.offset + node.length) : '';
  }
  const node = findNodeAtLocation(root, ['actions']);
  const actions: ObjectActions = node && getNodeValue(node);
  if (!validActions(actions) || !actions.edit)
    throw Object.assign(new Error('Объект недоступен.'), {
      status: 404,
      viewOnly:
        validActions(actions) &&
        actions.view &&
        typeof reportId === 'string' &&
        reportId.toLowerCase() === id?.toLowerCase(),
    });
  const dsl = findNodeAtLocation(root, ['dsl']);
  const version = fragment('version');
  const revision = fragment('revision');
  if (
    !etag ||
    typeof reportId !== 'string' ||
    !reportId ||
    (id && reportId.toLowerCase() !== id.toLowerCase()) ||
    typeof archived !== 'boolean' ||
    !/^[1-9]\d*$/.test(version) ||
    !/^[1-9]\d*$/.test(revision) ||
    !dsl ||
    inspectNode(dsl).active !== active
  )
    throw new Error('Не удалось прочитать документ отчёта.');
  const text = raw.slice(dsl.offset, dsl.offset + dsl.length);
  return { id: id ?? reportId, text, version, revision, etag, active, archived, actions };
}
