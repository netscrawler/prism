import { readPrecise } from '../../../entities/report';
import {
  readError,
  resolveDashboardClick,
  type ResolveDashboardClickResponse,
} from '../../../shared/api';

export const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;

export function clickFields(data: unknown) {
  if (!data || typeof data !== 'object' || Array.isArray(data) || Object.keys(data).length !== 3)
    return;
  const { type, block_id, row_index } = data as Record<string, unknown>;
  if (
    type !== 'on_click' ||
    typeof block_id !== 'string' ||
    !block_id.trim() ||
    typeof row_index !== 'number' ||
    !Number.isInteger(row_index) ||
    row_index < 0 ||
    row_index > 2147483647
  )
    return;
  return { block_id, row_index };
}

export function safeUrl(url: string) {
  if (typeof url !== 'string' || !/^https?:\/\/[^/\\\s]/i.test(url) || !URL.canParse(url))
    throw new Error('Небезопасная ссылка.');
  return new URL(url).href;
}

export async function resolveClick(
  id: string,
  node: string,
  { kind, resultId }: { kind: 'live' | 'versions' | 'view'; resultId: string },
  fields: NonNullable<ReturnType<typeof clickFields>>,
  signal: AbortSignal,
) {
  const result = await resolveDashboardClick({
    path: { id, node_id: node },
    body: { ...fields, ...(kind === 'versions' ? { run_id: resultId } : { result_id: resultId }) },
    signal,
    parseAs: 'stream',
  });
  signal.throwIfAborted();
  if (!result.response?.ok) {
    const error = readError(result);
    if (error.status === 404) error.message = 'Действие недоступно.';
    if (error.status === 422) error.message = 'Выберите другую строку или точку.';
    throw error;
  }
  const action = (await readPrecise(result.response).catch(
    () => null,
  )) as ResolveDashboardClickResponse;
  if (action?.action === 'url') return { action: 'url', url: safeUrl(action.url) } as const;
  if (
    (action?.action === 'filter' ||
      (action?.action === 'open_report' &&
        typeof action.report_id === 'string' &&
        uuid.test(action.report_id))) &&
    action.params &&
    typeof action.params === 'object' &&
    !Array.isArray(action.params)
  )
    return action;
  throw new Error('Не удалось прочитать действие.');
}
