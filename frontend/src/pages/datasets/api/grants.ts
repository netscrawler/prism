import {
  getDatasetAccess,
  listGroups,
  readError,
  saveDatasetAccess,
  type DatasetAccessWrite,
  type GroupListItem,
} from '../../../shared/api';

export async function readGrants(id: string, signal: AbortSignal) {
  const access = await getDatasetAccess({ path: { id }, signal });
  if (!access.data) throw readError(access);
  const etag = access.response?.headers.get('ETag');
  if (!etag) throw new Error('Не удалось определить ревизию прав.');
  const result = await listGroups({ signal });
  if (!result.data) throw readError(result);
  const groups: GroupListItem[] = result.data.items;
  return { access: access.data, etag, groups };
}

export async function saveGrants(id: string, etag: string, body: DatasetAccessWrite) {
  const result = await saveDatasetAccess({ path: { id }, headers: { 'If-Match': etag }, body });
  if (!result.response?.ok) throw readError(result);
}
