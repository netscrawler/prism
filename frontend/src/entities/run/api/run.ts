import {
  getRun,
  listRuns,
  pageParams,
  readError,
  type ListRunsData,
  type RunJournalEntry,
  type RunFullDetail,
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
    (row.dataset_name !== undefined && typeof row.dataset_name !== 'string') ||
    (row.dataset_version !== undefined &&
      (!count(row.dataset_version) || row.dataset_version < 1)) ||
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
      ? !('type' in row && Object.hasOwn(kinds, row.type)) ||
        (row.actor_name != null && typeof row.actor_name !== 'string') ||
        (row.preview_node != null && typeof row.preview_node !== 'string') ||
        (row.document_source != null &&
          !['version', 'draft', 'unknown'].includes(row.document_source))
      : 'type' in row ||
        'actor_id' in row ||
        !['file', 'email', 'telegram', 'view', 'dataset'].includes(row.mode))
  )
    invalid();
}

function count(value: number) {
  return Number.isSafeInteger(value) && value >= 0;
}

function strings(values: string[]) {
  return Array.isArray(values) && values.every((value) => typeof value === 'string');
}

function checkDiagnostics(run: RunFullDetail) {
  if (
    (run.draft_dsl != null && typeof run.draft_dsl !== 'string') ||
    (run.artifacts_expired != null && typeof run.artifacts_expired !== 'boolean') ||
    !Array.isArray(run.nodes) ||
    !Array.isArray(run.deliveries) ||
    (run.cleanup_obligation_id != null && typeof run.cleanup_obligation_id !== 'string') ||
    (run.report_id != null &&
      (typeof run.report_id !== 'string' ||
        routePattern('/reports/' + run.report_id + '/edit') !== '/reports/:id/edit')) ||
    (run.report_version != null && !count(run.report_version))
  )
    invalid();

  for (const node of run.nodes) {
    if (
      !node ||
      typeof node.node_id !== 'string' ||
      typeof node.component !== 'string' ||
      !['succeeded', 'failed', 'warned', 'skipped', 'pruned', 'cancelled'].includes(node.state) ||
      !count(node.duration_ms) ||
      (node.started_at != null &&
        (typeof node.started_at !== 'string' || !Number.isFinite(Date.parse(node.started_at)))) ||
      (node.failed_format !== undefined &&
        !['text', 'html', 'png', 'pdf', 'csv', 'xlsx'].includes(node.failed_format)) ||
      (node.missing_column !== undefined &&
        (typeof node.missing_column !== 'string' ||
          !/^[A-Za-z_][A-Za-z0-9_]{0,62}$/.test(node.missing_column))) ||
      (node.code != null && typeof node.code !== 'string') ||
      (node.message != null && typeof node.message !== 'string') ||
      (node.tables != null &&
        (!Array.isArray(node.tables) ||
          node.tables.some((t) => typeof t?.name !== 'string' || !count(t.rows)))) ||
      (node.artifacts != null &&
        (!Array.isArray(node.artifacts) ||
          node.artifacts.some((a) => typeof a?.name !== 'string' || !count(a.size))))
    )
      invalid();
  }

  for (const item of run.deliveries) {
    if (
      !item ||
      typeof item.id !== 'string' ||
      !['sent', 'pending', 'failed', 'unknown'].includes(item.state) ||
      !['email', 'tg', 'max', 'smb'].includes(item.target?.channel) ||
      (item.target.addresses != null && !strings(item.target.addresses)) ||
      (item.target.chat_id != null && typeof item.target.chat_id !== 'string') ||
      (item.target.thread_id != null && !Number.isSafeInteger(item.target.thread_id)) ||
      !strings(item.artifact_ids) ||
      !Number.isFinite(Date.parse(item.created_at)) ||
      !Number.isFinite(Date.parse(item.updated_at)) ||
      (item.error_code != null &&
        !['delivery_failed', 'delivery_unknown'].includes(item.error_code))
    )
      invalid();
  }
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

export function retryAfterMs(value: unknown): number {
  return typeof value === 'string' && /^\d+$/.test(value) ? Number(value) * 1000 : 0;
}

export async function readRun(
  id: string,
  full: boolean,
  signal: AbortSignal,
  onPause?: (ms: number) => void,
) {
  const result = await getRun({ path: { id }, signal, cache: 'no-store' });
  const pause = retryAfterMs(result.response?.headers.get('Retry-After'));
  if (pause && !signal.aborted) onPause?.(pause);
  if (!result.data) {
    const error = readError(result);
    // При отзыве доступа заменить в кэше прежнюю карточку безопасной ошибкой.
    if (error.status === 404 || error.status === 403) return { unavailable: error };
    throw error;
  }
  checkRun(result.data, full);
  if ('type' in result.data) checkDiagnostics(result.data);
  if (result.data.id.toLowerCase() !== id.toLowerCase()) invalid();
  return { run: result.data, retryAfterMs: pause };
}
