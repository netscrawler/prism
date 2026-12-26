import {
  readError,
  listReports,
  pageParams,
  type ListReportsData,
  type ReportListFull,
  type ReportListViewer,
} from '../../../shared/api';
import { routePattern } from '../../../shared/routes';

export async function readCatalog(
  query: NonNullable<ListReportsData['query']>,
  full: boolean,
  signal?: AbortSignal,
) {
  if (!full && query.archived) throw new Error('Архив недоступен.');
  const result = await listReports({ query: { ...query, ...pageParams(query) }, signal });
  if (!result.data) throw readError(result);
  const { total, items } = result.data;
  const invalid = new Error('Не удалось прочитать список отчётов.');
  if (!Number.isSafeInteger(total) || total < 0 || !Array.isArray(items)) throw invalid;
  const rows: (ReportListViewer | ReportListFull)[] = items;
  return {
    total,
    items: rows.map((row) => {
      if (
        !row ||
        typeof row.id !== 'string' ||
        routePattern('/reports/' + row.id) !== '/reports/:id' ||
        typeof row.name !== 'string' ||
        typeof row.title !== 'string' ||
        typeof row.active !== 'boolean'
      )
        throw invalid;
      if (!full) {
        if (!('uses_period' in row) || typeof row.uses_period !== 'boolean') throw invalid;
        const { id, name, title, active, uses_period } = row;
        return { id, name, title, active, uses_period };
      }
      if (
        !('archived' in row) ||
        typeof row.archived !== 'boolean' ||
        typeof row.all !== 'boolean' ||
        !Array.isArray(row.groups) ||
        !row.groups.every((group) => typeof group === 'string') ||
        !Number.isFinite(Date.parse(row.updated_at))
      )
        throw invalid;
      return row;
    }),
  };
}

export async function checkCreatedName(name: string, signal?: AbortSignal) {
  try {
    const { items, total } = await readCatalog({ q: name }, true, signal);
    if (items.some((item) => item.name.toLowerCase() === name.toLowerCase()))
      return 'В каталоге уже есть отчёт с таким именем.';
    return total > items.length
      ? 'Проверьте имя в каталоге.'
      : 'Отчёт с таким именем в каталоге не найден.';
  } catch {
    return 'Не удалось проверить каталог.';
  }
}
