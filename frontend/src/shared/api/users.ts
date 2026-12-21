import { getUser, listUsers, type User } from './generated';
import { pages } from './pages';
import { readError } from './errors';

export async function readUser(id: string, signal: AbortSignal) {
  const result = await getUser({ path: { user_id: id }, signal });
  if (!result.data) throw readError(result);
  const user = result.data;
  const etag = result.response?.headers.get('ETag');
  if (
    !etag ||
    user.id.toLowerCase() !== id.toLowerCase() ||
    (user.source === 'local' && user.role === 'none')
  )
    throw new Error('Не удалось проверить версию учётной записи.');
  return { user, etag };
}

export function readUsers(signal: AbortSignal, q?: string) {
  return pages<User>(async (query) => {
    const result = await listUsers({ query: { ...query, q }, signal });
    if (!result.data?.items) throw readError(result);
    return { data: { items: result.data.items, total: result.data.total } };
  });
}
