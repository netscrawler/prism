import {
  getRun,
  listRuns,
  pageParams,
  readError,
  type ListRunsData,
  type RunJournalEntry,
} from '../../../shared/api';
import { routePattern } from '../../../shared/routes';
import { kinds, modes, states } from '../model';

function invalid(): never {
  throw new Error('Не удалось прочитать данные запуска.');
}

function checkRun(row: RunJournalEntry, full: boolean) {
  if (
    !row ||
    typeof row.id !== 'string' ||
    routePattern('/runs/' + row.id) !== '/runs/:id' ||
    !Object.hasOwn(states, row.state) ||
    !Object.hasOwn(modes, row.mode) ||
    !Number.isFinite(Date.parse(row.created_at)) ||
    (row.report_title != null && typeof row.report_title !== 'string') ||
    !Array.isArray(row.artifacts) ||
    row.artifacts.some(
      (file) =>
        !file ||
        typeof file.id !== 'string' ||
        typeof file.name !== 'string' ||
        typeof file.format !== 'string' ||
        typeof file.export_node !== 'string' ||
        !Number.isSafeInteger(file.size_bytes) ||
        file.size_bytes < 0 ||
        !Number.isFinite(Date.parse(file.expires_at)),
    ) ||
    (full
      ? !('type' in row && Object.hasOwn(kinds, row.type))
      : 'type' in row || 'actor_id' in row || !['file', 'telegram', 'view'].includes(row.mode))
  )
    invalid();
}

export async function readRuns(
  query: NonNullable<ListRunsData['query']>,
  full: boolean,
  signal: AbortSignal,
) {
  const result = await listRuns({
    query: { ...query, ...pageParams(query) },
    signal,
    cache: 'no-store',
  });
  if (!result.data) throw readError(result);
  const { items, total } = result.data;
  if (!Array.isArray(items) || !Number.isSafeInteger(total) || total < 0) invalid();
  const rows: RunJournalEntry[] = items;
  for (const row of rows) checkRun(row, full);
  return { items: rows, total };
}

export async function readRun(id: string, full: boolean, signal: AbortSignal) {
  const result = await getRun({ path: { id }, signal, cache: 'no-store' });
  if (!result.data) {
    const error = readError(result);
    // При отзыве доступа заменить в кэше прежнюю карточку безопасной ошибкой.
    if (error.status === 404 || error.status === 403) return { unavailable: error };
    throw error;
  }
  checkRun(result.data, full);
  if (result.data.id.toLowerCase() !== id.toLowerCase()) invalid();
  const seconds = result.response?.headers.get('Retry-After');
  const retryAfterMs = seconds && /^\d+$/.test(seconds) ? Number(seconds) * 1000 : 0;
  return { run: result.data, retryAfterMs };
}
