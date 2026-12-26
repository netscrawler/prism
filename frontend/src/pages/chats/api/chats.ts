import {
  apiError,
  deleteChat,
  getChat,
  listChats,
  readError,
  saveChat,
  type Chat,
  type ChatChoice,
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
  const rows: (Chat | ChatChoice)[] = result.data.items;
  const items = rows.filter((item): item is Chat => 'revision' in item && item.actions?.view);
  return { items, total: result.data.total };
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

function mutation({ chat, etag }: Target) {
  return { path: { id: chat.id }, headers: { 'If-Match': etag } };
}
export async function writeChat(body: ChatInput, target: Target) {
  const result = await saveChat({ ...mutation(target), body });
  if (!result.response?.ok) throw apiError(result);
  const updated = result.data;
  if (
    !updated ||
    routePattern('/chats/' + updated.id) !== '/chats/:id' ||
    updated.id !== target.chat.id
  )
    throw apiError({ error: undefined });
  return updated;
}
export async function removeChat(target: Target) {
  const result = await deleteChat(mutation(target));
  if (result.response?.status !== 204) throw apiError(result);
}
