import {
  apiError,
  createCron,
  deleteCron,
  getCron,
  listCrons,
  pages,
  previewCron,
  readError,
  saveCron,
  type Cron,
  type CronChoice,
  type SchedulerStatus,
  type CronInput,
  type ListCronsData,
} from '../../../shared/api';
import { routePattern } from '../../../shared/routes';

export async function readCrons(
  query: ListCronsData['query'],
  signal: AbortSignal,
): Promise<{ items: Cron[]; total: number }> {
  const result = await listCrons({ query, signal });
  if (!result.data) throw readError(result);
  const rows: (Cron | CronChoice)[] = result.data.items;
  const items = rows.filter((item): item is Cron => 'revision' in item && item.actions?.view);
  return { items, total: result.data.total };
}

export async function readCron(id: string, signal: AbortSignal) {
  const result = await getCron({ path: { id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag || result.data.id.toLowerCase() !== id.toLowerCase())
    throw new Error('Не удалось проверить версию расписания.');
  return { cron: result.data, etag };
}
export type Target = Awaited<ReturnType<typeof readCron>>;
export type Failure = ReturnType<typeof apiError>;

export async function findCron(name: string, signal: AbortSignal) {
  const rows = await pages<Pick<Cron, 'id' | 'name' | 'actions'>>((query) =>
    listCrons({ query: { ...query, q: name }, signal }),
  );
  return rows.find((item) => item.actions?.view && item.name === name)?.id ?? null;
}

function mutation({ cron, etag }: Target) {
  return { path: { id: cron.id }, headers: { 'If-Match': etag } };
}
export async function writeCron(body: CronInput, target?: Target) {
  const result = target
    ? await saveCron({ ...mutation(target), body })
    : await createCron({ body });
  if (!result.response?.ok) throw apiError(result);
  const updated = result.data;
  if (
    !updated ||
    routePattern('/crons/' + updated.id) !== '/crons/:id' ||
    (target && updated.id !== target.cron.id)
  )
    throw apiError({ error: undefined });
  return updated;
}
export async function removeCron(target: Target): Promise<SchedulerStatus | null> {
  const result = await deleteCron(mutation(target));
  if (result.response?.status !== 204) throw apiError(result);

  const headers = result.response.headers;
  const desired_revision = Number(headers.get('X-Scheduler-Desired-Revision') ?? NaN);
  const applied_revision = Number(headers.get('X-Scheduler-Applied-Revision') ?? NaN);
  if (!Number.isSafeInteger(desired_revision) || !Number.isSafeInteger(applied_revision))
    return null;
  return {
    desired_revision,
    applied_revision,
    state: applied_revision >= desired_revision ? 'applied' : 'pending',
  };
}

export async function previewSchedule(cron: string, signal: AbortSignal) {
  const result = await previewCron({ body: { cron }, signal });
  if (result.data) return { runs: result.data.next_runs };
  if (result.response?.status === 422) return { failure: apiError(result) };
  throw readError(result);
}
