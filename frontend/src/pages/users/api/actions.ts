import {
  deleteUser,
  deleteUserTelegramLink,
  resetUserPassword,
  revokeUserSessions,
  revokeUserToken,
  saveUser,
  unlockUser,
  type ApiToken,
  type User,
} from '../../../shared/api';
import { update, values } from '../model/form';

export type Action =
  'disable' | 'enable' | 'unlock' | 'reset' | 'sessions' | 'unlink' | 'delete' | ApiToken;

export function perform(action: Action, user: User, etag: string, password: string) {
  const path = { user_id: user.id };
  const headers = { 'If-Match': etag };
  if (typeof action !== 'string')
    return revokeUserToken({ path: { ...path, token_id: action.id } });
  switch (action) {
    case 'enable':
    case 'disable': {
      const disabled = action === 'disable';
      const body =
        user.source === 'ldap' ? { disabled } : { ...update(values(user), user), disabled };
      return saveUser({ path, headers, body });
    }
    case 'unlock':
      return unlockUser({ path });
    case 'reset':
      return resetUserPassword({ path, body: { new_password: password } });
    case 'sessions':
      return revokeUserSessions({ path });
    case 'unlink':
      return deleteUserTelegramLink({ path, headers });
    case 'delete':
      return deleteUser({ path });
  }
}
