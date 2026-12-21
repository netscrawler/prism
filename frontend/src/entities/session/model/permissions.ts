import type { Me } from '../../../shared/api';

const access = {
  profile: 'viewer',
  reports: 'viewer',
  own_runs: 'viewer',
  edit_reports: 'editor',
  report_access: 'editor',
  full_journal: 'editor',
  read_resources: 'editor',
  read_delivery: 'editor',
  restore_reports: 'admin',
  delete_reports: 'admin',
  manage_resources: 'admin',
  administration: 'admin',
} as const;

export type Action = keyof typeof access | 'password' | Me['permissions'][number];

export function can(me: Me, action: Action): boolean {
  if (action === 'password') return me.source === 'local' || me.source === 'ldap';
  if (me.must_change_password) return false;
  if (me.role === 'admin') return true;
  if (action === 'manage_delivery' || action === 'publish_reports') {
    return me.role === 'editor' && me.permissions.includes(action);
  }
  return access[action] === 'viewer' || (access[action] === 'editor' && me.role === 'editor');
}
