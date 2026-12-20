import {
  listGroups,
  listRecipients,
  listReports,
  pages,
  readError,
  type GroupListItem,
  type Recipient,
  type ReportListFull,
  type ReportListViewer,
} from '../../../shared/api';

export async function recipients(signal: AbortSignal) {
  const rows = await pages<Recipient>((query) => listRecipients({ query, signal }));
  return rows.filter((row) => row.type === 'tg' || row.type === 'max' || row.type === 'email');
}

export async function scopeOptions(
  kind: 'reports' | 'groups' | 'all',
  signal: AbortSignal,
): Promise<GroupListItem[]> {
  if (kind === 'all') return [];
  if (kind === 'groups') {
    const result = await listGroups({ signal });
    if (!result.data) throw readError(result);
    return result.data.items;
  }
  const lists = await Promise.all(
    [false, true].map(async (archived) => {
      const rows = await pages<ReportListFull | ReportListViewer>((query) =>
        listReports({ query: { ...query, archived }, signal }),
      );
      return rows
        .filter((row) => 'archived' in row && row.archived === archived)
        .map((row) => ({ id: row.id, name: row.name + (archived ? ' · в архиве' : '') }));
    }),
  );
  return lists.flat();
}
