import {
  apiError,
  createAlertRule,
  deleteAlertRule,
  getAlertRule,
  listAlertRules,
  pages,
  readError,
  saveAlertRule,
  type AlertRule,
  type AlertRuleInput,
  type ListAlertRulesData,
} from '../../../shared/api';
import { routePattern } from '../../../shared/routes';

export async function readAlertRules(
  query: ListAlertRulesData['query'],
  signal: AbortSignal,
): Promise<{ items: AlertRule[]; total: number }> {
  const result = await listAlertRules({ query, signal });
  if (!result.data) throw readError(result);
  return result.data;
}

export async function readAlertRule(id: string, signal: AbortSignal) {
  const result = await getAlertRule({ path: { id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag || result.data.id.toLowerCase() !== id.toLowerCase())
    throw new Error('Не удалось проверить версию правила.');
  return { rule: result.data, etag };
}
export type Target = Awaited<ReturnType<typeof readAlertRule>>;
export type Failure = ReturnType<typeof apiError>;

export async function findAlertRule(name: string, signal: AbortSignal) {
  const rows = await pages<AlertRule>((query) =>
    listAlertRules({ query: { ...query, q: name }, signal }),
  );
  return rows.find((item) => item.name === name)?.id ?? null;
}

export async function writeAlertRule(body: AlertRuleInput, target?: Target) {
  const result = target
    ? await saveAlertRule({
        path: { id: target.rule.id },
        headers: { 'If-Match': target.etag },
        body,
      })
    : await createAlertRule({ body });
  if (!result.response?.ok) throw apiError(result);
  const updated = result.data;
  if (
    !updated ||
    routePattern('/alert-rules/' + updated.id) !== '/alert-rules/:id' ||
    (target && updated.id !== target.rule.id)
  )
    throw apiError({ error: undefined });
  return updated;
}
export async function removeAlertRule(target: Target) {
  const result = await deleteAlertRule({ path: { id: target.rule.id } });
  if (result.response?.status !== 204) throw apiError(result);
}
