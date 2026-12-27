import type { User } from '../../../shared/api';

export type Selection = { user: User; member: boolean };

export function belongs(user: User, groupId: string) {
  return user.groups.some((group) => group.id === groupId);
}

export function reviewMembers(
  selection: Selection[],
  users: User[],
  groupId: string | undefined | null,
) {
  if (!selection.length) return [];
  const byId = new Map(users.map((user) => [user.id, user]));
  return selection.map(({ user, member }) => {
    const current = byId.get(user.id);
    return {
      user,
      member,
      current: current?.source === 'local' ? current : undefined,
      included: groupId && current ? belongs(current, groupId) : undefined,
    };
  });
}
