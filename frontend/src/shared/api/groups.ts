import { listGroups, type Group, type GroupListItem } from './generated';
import { readError } from './errors';
import { routePattern } from '../routes';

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
