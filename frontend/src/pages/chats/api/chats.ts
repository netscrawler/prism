import {
  apiError,
  createChat,
  deleteChat,
  getChat,
  listChats,
  readError,
  saveChat,
  type Chat,
  type ChatInput,
  type ListChatsData,
} from '../../../shared/api';
import { routePattern } from '../../../shared/routes';

export async function readChats(
  query: ListChatsData['query'],
  signal: AbortSignal,
): Promise<{ items: Chat[]; total: number }> {
  const result = await listChats({ query, signal });
  if (!result.data) throw readError(result);
  return result.data;
}

export async function readChat(id: string, signal: AbortSignal) {
  const result = await getChat({ path: { id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag || result.data.id.toLowerCase() !== id.toLowerCase())
    throw new Error('Не удалось проверить версию чата.');
  return { chat: result.data, etag };
}
export type Target = Awaited<ReturnType<typeof readChat>>;
export type Failure = ReturnType<typeof apiError>;

export async function findChat({ chat_id, channel }: ChatInput, signal: AbortSignal) {
  const q = BigInt(chat_id).toString();
  let offset = 0;
  while (true) {
    const { items, total } = await readChats({ q, limit: 200, offset }, signal);
    const found = items.find((c) => c.channel === channel && c.chat_id === q);
    if (found) return found;
    offset += items.length;
    if (offset >= total) return null;
    if (!items.length) throw new Error('Не удалось проверить создание чата.');
  }
}

function mutation({ chat, etag }: Target) {
  return { path: { id: chat.id }, headers: { 'If-Match': etag } };
}
export async function writeChat(body: ChatInput, target?: Target) {
  const result = target
    ? await saveChat({ ...mutation(target), body })
    : await createChat({ body });
  if (!result.response?.ok) throw apiError(result);
  const updated = result.data;
  if (
    !updated ||
    routePattern('/chats/' + updated.id) !== '/chats/:id' ||
    (target && updated.id !== target.chat.id)
  )
    throw apiError({ error: undefined });
  return updated;
}
export async function removeChat(target: Target) {
  const result = await deleteChat(mutation(target));
  if (result.response?.status !== 204) throw apiError(result);
}
