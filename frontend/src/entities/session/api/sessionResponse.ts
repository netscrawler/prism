import type { Me } from '../../../shared/api';

export function isBrowserSession(value: unknown): value is Me & { csrf_token: string } {
  if (!value || typeof value !== 'object') return false;
  const me = value as Partial<Me>;

  return (
    typeof me.id === 'string' &&
    me.id.length > 0 &&
    typeof me.login === 'string' &&
    me.login.length > 0 &&
    typeof me.display_name === 'string' &&
    typeof me.email === 'string' &&
    typeof me.source === 'string' &&
    (me.role === 'admin' || me.role === 'editor' || me.role === 'viewer') &&
    Array.isArray(me.permissions) &&
    me.permissions.every(
      (permission) => permission === 'manage_delivery' || permission === 'publish_reports',
    ) &&
    Array.isArray(me.groups) &&
    me.groups.every((group) => typeof group === 'string') &&
    (me.group_details === undefined ||
      (Array.isArray(me.group_details) &&
        me.group_details.length === me.groups.length &&
        me.group_details.every(
          (group, index) =>
            typeof group?.id === 'string' &&
            group.id.length > 0 &&
            group.name === me.groups?.[index] &&
            typeof group.description === 'string',
        ))) &&
    [me.personal_delivery?.email, me.personal_delivery?.telegram].every(
      (version) => version === null || (typeof version === 'string' && version.trim().length > 0),
    ) &&
    typeof me.telegram_linked === 'boolean' &&
    typeof me.csrf_token === 'string' &&
    me.csrf_token.trim().length > 0 &&
    typeof me.must_change_password === 'boolean' &&
    typeof me.report_timezone === 'string' &&
    me.report_timezone.length > 0
  );
}
