import { useQuery } from '@tanstack/react-query';
import { useSessionState } from '../../entities/session';
import { readGroups, type Group, type LdapMappingInput } from '../../shared/api';

export const roles = { admin: 'Администратор', editor: 'Редактор', viewer: 'Зритель' };
export const permissions = {
  manage_delivery: 'Управление доставкой',
  publish_reports: 'Публикация отчётов',
};

export function targetName(rule: LdapMappingInput, groups: Group[]) {
  if (rule.kind === 'role') return rule.role ? roles[rule.role] : 'Роль не указана';
  if (rule.kind === 'permission')
    return rule.permission ? permissions[rule.permission] : 'Полномочие не указано';
  return (
    groups.find((g) => g.id === rule.access_group_id)?.name ??
    rule.access_group_id ??
    'Группа не указана'
  );
}

export function useGroups(active: boolean) {
  const { version, state } = useSessionState();
  return useQuery({
    queryKey: ['groups', version, 'admin'],
    queryFn: ({ signal }) => readGroups(signal),
    enabled: active && state.failure?.path !== '/api/v1/groups',
    retry: false,
    gcTime: 0,
  });
}
