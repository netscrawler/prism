import { routePattern } from '../../../shared/routes';
import {
  apiError,
  createScript,
  deleteScript,
  saveScript,
  rollbackScript,
  type ScriptWrite,
  getScript,
  getScriptAccess,
  setScriptAccess,
  type ScriptAccessWrite,
  listScripts,
  readError,
  type ScriptListItem,
  type ListScriptsData,
} from '../../../shared/api';

export async function readScript(id: string, signal: AbortSignal) {
  const result = await getScript({ path: { id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag) throw new Error('Сервер не вернул версию скрипта.');
  return { script: result.data, etag };
}

export async function readScripts(
  query: ListScriptsData['query'],
  signal: AbortSignal,
): Promise<{ items: ScriptListItem[]; total: number }> {
  const result = await listScripts({ query, signal });
  if (!result.data) throw readError(result);
  return result.data;
}

export type Failure = ReturnType<typeof apiError>;
export type Target = Awaited<ReturnType<typeof readScript>>;

export async function findScript(name: string, signal: AbortSignal) {
  let offset = 0;
  while (true) {
    const { items, total } = await readScripts({ q: name, limit: 200, offset }, signal);
    const match = items.find((item) => item.name.toLowerCase() === name.toLowerCase());
    if (match) return match;
    offset += items.length;
    if (offset >= total) return null;
    if (!items.length) throw new Error('Не удалось проверить результат создания скрипта.');
  }
}

function mutation({ script, etag }: Target) {
  return { path: { id: script.id }, headers: { 'If-Match': etag } };
}

export async function writeScript(body: ScriptWrite, target?: Target, rollback?: number) {
  let result;
  if (!target) result = await createScript({ body });
  else if (rollback !== undefined)
    result = await rollbackScript({ ...mutation(target), body: { version: rollback } });
  else result = await saveScript({ ...mutation(target), body });
  if (!result.response?.ok) throw apiError(result);
  const updated = result.data;
  if (
    !updated ||
    routePattern('/scripts/' + updated.id) !== '/scripts/:id' ||
    (target && updated.id !== target.script.id)
  )
    throw apiError({ error: undefined });
  return updated;
}

export async function removeScript(target: Target) {
  const result = await deleteScript(mutation(target));
  if (result.response?.status !== 204) throw apiError({ ...result, error: result.error });
}

export async function readAccess(id: string, signal: AbortSignal) {
  const result = await getScriptAccess({ path: { id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag) throw new Error('Сервер не вернул версию доступа.');
  const { owner_id, owner, groups, everyone, group_ids, available_groups, available_owners } =
    result.data;
  return {
    etag,
    values: { owner_id, owner, groups, everyone, group_ids },
    available_groups,
    available_owners,
  };
}

export async function saveAccess(id: string, etag: string, body: ScriptAccessWrite) {
  const result = await setScriptAccess({ path: { id }, headers: { 'If-Match': etag }, body });
  if (result.response?.status !== 204) throw apiError({ ...result, error: result.error });
}
