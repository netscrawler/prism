import {
  apiError,
  createGroup,
  deleteGroup,
  getGroup,
  getGroupRemovalImpact,
  readGroups,
  readError,
  saveGroup,
} from '../../../shared/api';
import type { Selection } from './members';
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

export async function findGroup(name: string, signal: AbortSignal) {
  const groups = await readGroups(signal);
  return groups.find((item) => item.name.toLowerCase() === name)?.id ?? null;
}

export async function writeGroup(
  name: string,
  description: string,
  selection: Selection[],
  target?: Target,
) {
  const body = {
    name,
    description: description === (target?.group.description ?? '') ? undefined : description,
    member_changes: selection.length
      ? selection.map(({ user, member }) => ({ user_id: user.id, revision: user.revision, member }))
      : undefined,
  };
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

export async function readImpact(id: string, signal: AbortSignal) {
  const result = await getGroupRemovalImpact({ path: { group_id: id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  const impact = result.data;
  if (
    !etag ||
    typeof impact.name !== 'string' ||
    !impact.name ||
    !Number.isSafeInteger(impact.member_count) ||
    impact.member_count < 0 ||
    typeof impact.blocked !== 'boolean' ||
    !Array.isArray(impact.assignments) ||
    impact.assignments.some(
      (item) =>
        !item?.kind ||
        (item.name !== undefined && typeof item.name !== 'string') ||
        (item.kind === 'report' &&
          item.name &&
          (!Array.isArray(item.lost) || !Array.isArray(item.retained))),
    )
  )
    throw new Error('Не удалось проверить последствия удаления.');
  return { id, impact, etag };
}

export type Removal = Awaited<ReturnType<typeof readImpact>>;

export async function removeGroup({ id, etag }: Removal) {
  const result = await deleteGroup({ path: { group_id: id }, headers: { 'If-Match': etag } });
  if (result.response?.status !== 204) throw apiError(result);
}
