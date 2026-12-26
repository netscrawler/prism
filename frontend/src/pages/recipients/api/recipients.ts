import {
  apiError,
  createChatTopic,
  listChatTopics,
  createRecipient,
  deleteRecipient,
  getRecipient,
  listRecipients,
  pages,
  readError,
  saveRecipient,
  type Recipient,
  type RecipientChoice,
  type RecipientInput,
  type ListRecipientsData,
} from '../../../shared/api';
import { routePattern } from '../../../shared/routes';

export async function readRecipients(
  query: ListRecipientsData['query'],
  signal: AbortSignal,
): Promise<{ items: Recipient[]; total: number }> {
  const result = await listRecipients({ query, signal });
  if (!result.data) throw readError(result);
  const rows: (Recipient | RecipientChoice)[] = result.data.items;
  const items = rows.filter((item): item is Recipient => 'revision' in item && item.actions?.view);
  return { items, total: result.data.total };
}

export async function readRecipient(id: string, signal: AbortSignal) {
  const result = await getRecipient({ path: { id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag || result.data.id.toLowerCase() !== id.toLowerCase())
    throw new Error('Не удалось проверить версию получателя.');
  return { recipient: result.data, etag };
}
export type Target = Awaited<ReturnType<typeof readRecipient>>;
export type Failure = ReturnType<typeof apiError>;

export async function findRecipient(name: string, signal: AbortSignal) {
  const rows = await pages<Pick<Recipient, 'id' | 'name' | 'actions'>>((query) =>
    listRecipients({ query: { ...query, q: name }, signal }),
  );
  return rows.find((item) => item.actions?.view && item.name === name)?.id ?? null;
}

function mutation({ recipient, etag }: Target) {
  return { path: { id: recipient.id }, headers: { 'If-Match': etag } };
}
export async function writeRecipient(body: RecipientInput, target?: Target) {
  const result = target
    ? await saveRecipient({ ...mutation(target), body })
    : await createRecipient({ body });
  if (!result.response?.ok) throw apiError(result);
  const updated = result.data;
  if (
    !updated ||
    routePattern('/recipients/' + updated.id) !== '/recipients/:id' ||
    (target && updated.id !== target.recipient.id)
  )
    throw apiError({ error: undefined });
  return updated;
}
export async function removeRecipient(target: Target) {
  const result = await deleteRecipient(mutation(target));
  if (result.response?.status !== 204) throw apiError(result);
}

export async function readTopics(id: string, signal: AbortSignal) {
  const result = await listChatTopics({ path: { id }, signal });
  if (!result.data) throw readError(result);
  return result.data;
}

export async function createTopic(id: string, name: string) {
  const result = await createChatTopic({
    path: { id },
    headers: { 'Idempotency-Key': crypto.randomUUID() },
    body: { name },
  });
  if (!result.data) throw readError(result);
  return result.data;
}
