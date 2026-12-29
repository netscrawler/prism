import {
  apiError,
  readError,
  getConnection,
  getDictionaries,
  listConnections,
  pages,
  createConnection,
  saveConnection,
  deleteConnection,
  testConnection,
  testConnectionDraft,
  type Connection,
  type ConnectionInputWritable,
  type ListConnectionsData,
} from '../../../shared/api';

export type Failure = ReturnType<typeof apiError>;
type Target = { connection: Connection; etag: string };

export function availableConnections(admin: boolean, signal: AbortSignal) {
  return pages<Connection>((query) =>
    listConnections({ query: { ...query, mine: admin ? undefined : true }, signal }),
  );
}

export async function readConnections(
  query: ListConnectionsData['query'],
  signal: AbortSignal,
): Promise<{ items: Connection[]; total: number }> {
  const result = await listConnections({ query, signal });
  if (!result.data) throw readError(result);
  return result.data;
}

export async function readConnection(id: string, signal: AbortSignal): Promise<Target> {
  const result = await getConnection({ path: { connection_id: id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag) throw new Error('Сервер не вернул версию подключения.');
  return { connection: result.data, etag };
}

export async function readDictionaries(signal: AbortSignal) {
  const result = await getDictionaries({ signal });
  if (!result.data) throw readError(result);
  return result.data;
}

function mutation({ connection, etag }: Target) {
  return { path: { connection_id: connection.id }, headers: { 'If-Match': etag } };
}

export async function writeConnection(
  body: ConnectionInputWritable,
  target?: Target,
  headers?: Record<string, string>,
) {
  const result = target
    ? await saveConnection({ ...mutation(target), body })
    : await createConnection({ body, headers });
  if (!result.data) throw apiError(result);
  return result.data;
}

export async function removeConnection(target: Target) {
  const result = await deleteConnection(mutation(target));
  if (result.response?.status !== 204) throw apiError({ ...result, error: result.error });
}

export async function checkConnection(
  input: string | ConnectionInputWritable,
  headers?: Record<string, string>,
) {
  const result =
    typeof input === 'string'
      ? await testConnection({ path: { connection_id: input } })
      : await testConnectionDraft({ body: input, headers });
  if (!result.data) throw apiError(result);
  return result.data;
}
