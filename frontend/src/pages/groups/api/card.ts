import {
  apiError,
  createGroup,
  deleteGroup,
  getGroup,
  listGroups,
  readError,
  saveGroup,
  type Group,
  type GroupListItem,
} from '../../../shared/api';
import { routePattern } from '../../../shared/routes';

export async function readGroup(id: string, signal: AbortSignal) {
  const result = await getGroup({ path: { group_id: id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag || result.data.id.toLowerCase() !== id.toLowerCase())
    throw new Error('Не удалось проверить версию группы.');
  return { group: result.data, etag };
}
export type Target = Awaited<ReturnType<typeof readGroup>>;

export async function readGroups(signal: AbortSignal) {
  const result = await listGroups({ signal });
  const items: (Group | GroupListItem)[] | undefined = result.data?.items;
  if (!items) throw readError(result);
  if (
    !items.every(
      (item): item is Group =>
        'revision' in item && routePattern('/groups/' + item.id) === '/groups/:id',
    )
  )
    throw new Error('Не удалось проверить список групп.');
  return items;
}

export async function findGroup(name: string, signal: AbortSignal) {
  const groups = await readGroups(signal);
  return groups.find((item) => item.name.toLowerCase() === name)?.id ?? null;
}

export async function writeGroup(name: string, target?: Target) {
  const body = { name };
  const result = target
    ? await saveGroup({
        path: { group_id: target.group.id },
        headers: { 'If-Match': target.etag },
        body,
      })
    : await createGroup({ body });
  if (!result.response?.ok) throw apiError(result);
  if (
    !result.data ||
    routePattern('/groups/' + result.data.id) !== '/groups/:id' ||
    (target && target.group.id !== result.data.id)
  )
    throw apiError({ error: undefined });
  return result.data.id;
}

export async function removeGroup(id: string) {
  const result = await deleteGroup({ path: { group_id: id } });
  if (result.response?.status !== 204) throw apiError(result);
}
