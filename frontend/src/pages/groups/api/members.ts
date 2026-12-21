import { readUser, saveUser, readError, type User } from '../../../shared/api';

export function belongs(user: User, groupId: string) {
  return user.groups.some((group) => group.id === groupId);
}

function access(user: User) {
  return [user.role, ...user.permissions, ...user.groups.map((group) => group.name)].join(', ');
}

export async function addMember(id: string, groupId: string, signal: AbortSignal) {
  const { user, etag } = await readUser(id, signal);
  signal.throwIfAborted();
  if (user.source !== 'local' || user.role === 'none')
    return { message: 'Ручное назначение недоступно.' };
  if (belongs(user, groupId)) return { message: 'Уже в группе.' };
  const { display_name, email, disabled, role, permissions, groups } = user;
  const result = await saveUser({
    path: { user_id: id },
    headers: { 'If-Match': etag },
    signal,
    body: {
      display_name,
      email,
      disabled,
      role,
      permissions: role === 'editor' ? permissions : [],
      groups: [...groups.map((group) => group.id), groupId],
    },
  });
  if (result.data?.id === id && belongs(result.data, groupId))
    return { message: 'Добавлен в группу.' };
  const error = readError(result);
  const conflict = error.code === 'version_conflict' || error.status === 428;
  if (!conflict && error.status && error.status >= 400 && error.status < 500) throw error;
  signal.throwIfAborted();
  const { requestId } = error;
  let current: User;
  try {
    current = (await readUser(id, signal)).user;
  } catch (reason) {
    const failure = reason as ReturnType<typeof readError>;
    if (failure.status === 401 || failure.status === 403) throw failure;
    return {
      message: 'Результат не подтверждён. Обновите состав.',
      requestId: requestId ?? failure.requestId,
    };
  }
  const member = belongs(current, groupId);
  if (conflict) {
    const action = member ? 'Уже в группе.' : 'Проверьте и добавьте заново.';
    return {
      message: `Конфликт версий. Было «${access(user)}», сейчас «${access(current)}». ${action}`,
      requestId,
    };
  }
  return {
    message: member ? 'Уже в группе.' : 'Назначение не подтверждено. Пользователя нет в группе.',
    requestId,
  };
}
