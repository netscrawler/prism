import { validActions, type ReportViewer } from '../../../shared/api';

type Rights = Pick<ReportViewer, 'actions' | 'group_names' | 'groups_partial'>;

export function rights({ actions, group_names, groups_partial }: Rights) {
  if (
    !validActions(actions) ||
    !Array.isArray(group_names) ||
    !group_names.every((name) => typeof name === 'string') ||
    typeof groups_partial !== 'boolean'
  )
    throw new Error('Не удалось прочитать права на отчёт.');
  return { actions, group_names, groups_partial };
}
