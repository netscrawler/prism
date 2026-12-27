import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useSessionState } from '../../entities/session';
import { getSystemStatus, readGroups, type Group, type LdapMappingInput } from '../../shared/api';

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

export function useDirectoryStatus(active: boolean) {
  const { version } = useSessionState();
  const client = useQueryClient();
  const queryKey = ['directory-status', version];
  const status = useQuery({
    queryKey,
    queryFn: async ({ signal }) => {
      const configured = (await getSystemStatus({ signal })).data?.ldap?.configured;
      return typeof configured === 'boolean' ? configured : null;
    },
    enabled: active,
    retry: false,
    networkMode: 'always',
    gcTime: 0,
  });

  async function refresh() {
    // Иначе refetch может дождаться первого снимка, сделанного до ошибки записи.
    await client.cancelQueries({ queryKey });
    const current = await status.refetch();
    return current.error ? null : current.data;
  }

  return { configured: status.error ? null : status.data, loading: status.isFetching, refresh };
}
