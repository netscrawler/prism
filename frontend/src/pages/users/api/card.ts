import { apiError, createUser, readUser, readUsers, saveUser } from '../../../shared/api';
import { routePattern } from '../../../shared/routes';
import { update, type Values } from '../model/form';

export type Target = Awaited<ReturnType<typeof readUser>>;
export async function findUser(login: string, signal: AbortSignal) {
  const users = await readUsers(signal, login);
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
