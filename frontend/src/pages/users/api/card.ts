import {
  apiError,
  createUser,
  getUser,
  listUsers,
  pages,
  readError,
  saveUser,
  type User,
} from '../../../shared/api';
import { routePattern } from '../../../shared/routes';
import { update, type Values } from '../model/form';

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
export type Target = Awaited<ReturnType<typeof readUser>>;
export async function findUser(login: string, signal: AbortSignal) {
  const users = await pages<User>(async (query) => {
    const result = await listUsers({ query: { ...query, q: login }, signal });
    if (!result.data?.items) throw readError(result);
    return { data: { items: result.data.items, total: result.data.total } };
  });
  return users.find((user) => user.login.toLowerCase() === login)?.id ?? null;
}
export async function writeUser(input: Values, target?: Target, password?: string) {
  const result = target
    ? await saveUser({
        path: { user_id: target.user.id },
        headers: { 'If-Match': target.etag },
        body: update(input, target.user),
      })
    : await createUser({
        body: { ...input, login: input.login.trim().toLowerCase(), password: password! },
      });
  if (!result.response?.ok) throw apiError(result);
  if (
    !result.data ||
    routePattern('/users/' + result.data.id) !== '/users/:id' ||
    (target && target.user.id !== result.data.id)
  )
    throw apiError({ error: undefined });
  return result.data;
}
