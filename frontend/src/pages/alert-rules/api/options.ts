import {
  listDatasets,
  listCrons,
  viewDashboard,
  type CronChoice,
  listGroups,
  listReports,
  pages,
  readError,
  type AlertRuleScope,
  type DatasetSummary,
  type GroupListItem,
  type ReportListFull,
  type ReportListViewer,
} from '../../../shared/api';

import { recipientsList } from '../../../entities/report';

export async function recipients(signal: AbortSignal) {
  const rows = await recipientsList(signal);
  return rows.filter((row) => row.type === 'tg' || row.type === 'max' || row.type === 'email');
}

export type ScopeOption = GroupListItem & { title?: string; archived?: boolean };

export async function scopeOptions(
  kind: AlertRuleScope['kind'],
  signal: AbortSignal,
): Promise<ScopeOption[]> {
  if (kind === 'all' || kind === 'panel') return [];
  if (kind === 'datasets') {
    const rows = await pages<DatasetSummary>((query) => listDatasets({ query, signal }));
    return rows.filter(({ level }) => level === 'view' || level === 'edit' || level === 'manage');
  }
  if (kind === 'groups') {
    const result = await listGroups({ query: { purpose: 'alert' }, signal });
    if (!result.data) throw readError(result);
    return result.data.items;
  }
  const lists = await Promise.all(
    [false, true].map(async (archived) => {
      const rows = await pages<ReportListFull | ReportListViewer>((query) =>
        listReports({ query: { ...query, archived }, signal }),
      );
      return rows
        .filter((row) => ('archived' in row ? row.archived : false) === archived)
        .map(({ id, name, title }) => ({ id, name, title, archived }));
    }),
  );
  return lists.flat();
}

export async function panelOptions(id: string, panel: string, signal: AbortSignal) {
  const [result, schedules] = await Promise.all([
    viewDashboard({ path: { id }, body: { panels: [panel] }, signal }),
    pages<CronChoice>((query) => listCrons({ query: { ...query, purpose: 'use' }, signal })),
  ]);
  if (!result.data) throw readError(result);
  const data = result.data.panels[panel]?.data;
  if (!data) throw new Error('Не удалось получить данные панели.');
  return {
    title: result.data.name + ' · ' + (result.data.titles?.[panel] || panel),
    columns: data.columns
      .filter(({ type }) => type === 'number' || type === 'integer')
      .map(({ name }) => name),
    schedules: schedules.filter((row) => row.enabled && row.actions.use),
  };
}
