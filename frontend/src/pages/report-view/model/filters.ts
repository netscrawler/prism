import { readPrecise } from '../../../entities/report';
import {
  listDashboardVersions,
  readError,
  type DashboardVersionMetadata,
  type ReportRunPeriod,
  type ResolveDashboardClickResponse,
} from '../../../shared/api';

type Context = {
  params: Record<string, unknown>;
  period?: ReportRunPeriod | null;
};

export type ShowAction = (
  action: Exclude<ResolveDashboardClickResponse, { action: 'url' }>,
  context?: Context,
  interval?: number,
) => void;

export async function readVersions(
  id: string,
  node: string,
  signal: AbortSignal,
): Promise<DashboardVersionMetadata[]> {
  const path = { id, node_id: node };
  const list = await listDashboardVersions({ path, signal, parseAs: 'stream' });
  if (!list.response?.ok) throw readError(list);
  const items = await readPrecise(list.response, (source) =>
    /^-?\d+$/.test(source) ? BigInt(source) : Number(source),
  ).catch(() => null);
  if (!Array.isArray(items)) throw new Error('Не удалось прочитать историю.');
  for (const item of items) {
    if (
      typeof item?.run_id !== 'string' ||
      !item.params ||
      typeof item.params !== 'object' ||
      typeof item.created_at !== 'string'
    )
      throw new Error('Не удалось прочитать историю.');
  }
  return items;
}

export async function liveContext(
  id: string,
  node: string,
  frame: { kind: string; resultId: string },
  applied: string,
  signal: AbortSignal,
) {
  if (frame.kind !== 'versions') return (await readPrecise(applied)) as Context;
  const items = await readVersions(id, node, signal);
  const item = items.find((item) => item.run_id.toLowerCase() === frame.resultId.toLowerCase());
  if (!item) throw new Error('Версия недоступна. Обновите данные.');
  return item;
}
