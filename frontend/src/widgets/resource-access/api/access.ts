import {
  apiError,
  readError,
  getScriptAccess,
  setScriptAccess,
  getConnectionAccess,
  setConnectionAccess,
  getSecretAccess,
  setSecretAccess,
  type ObjectAccessWrite,
} from '../../../shared/api';

export type Resource = 'script' | 'secret' | 'connection';
export type Failure = ReturnType<typeof apiError>;

export async function readAccess(resource: Resource, id: string, signal: AbortSignal) {
  const result =
    resource === 'connection'
      ? await getConnectionAccess({ path: { connection_id: id }, signal })
      : resource === 'secret'
        ? await getSecretAccess({ path: { id }, signal })
        : await getScriptAccess({ path: { id }, signal });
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

export async function saveAccess(
  resource: Resource,
  id: string,
  etag: string,
  body: ObjectAccessWrite,
) {
  const headers = { 'If-Match': etag };
  const result =
    resource === 'connection'
      ? await setConnectionAccess({ path: { connection_id: id }, headers, body })
      : resource === 'secret'
        ? await setSecretAccess({ path: { id }, headers, body })
        : await setScriptAccess({ path: { id }, headers, body });
  if (result.response?.status !== 204) throw apiError({ ...result, error: result.error });
}
