import {
  apiError,
  createSecret,
  deleteSecret,
  getSecret,
  listConnections,
  listSecrets,
  pages,
  type Connection,
  readError,
  saveSecret,
  type SecretMetadata,
  type ListSecretsData,
} from '../../../shared/api';
import { routePattern } from '../../../shared/routes';
import type { Input } from '../model/form';

export type Target = { secret: SecretMetadata; etag: string };
export type Failure = ReturnType<typeof apiError>;

export async function readSecret(id: string, signal: AbortSignal): Promise<Target> {
  const result = await getSecret({ path: { id }, signal });
  if (!result.data) throw readError(result);
  const etag = result.response?.headers.get('ETag');
  if (!etag) throw new Error('Сервер не вернул версию секрета.');
  return { secret: result.data, etag };
}

export async function linkedConnections(id: string, signal: AbortSignal) {
  const items = await pages<Connection>((query) =>
    listConnections({ query: { ...query, kind: 'http' }, signal }),
  );
  return items
    .filter((item) => item.http_credential?.id === id)
    .map(({ id, name }) => ({ id, name }));
}

export async function readSecrets(
  query: ListSecretsData['query'],
  signal: AbortSignal,
): Promise<{ items: SecretMetadata[]; total: number }> {
  const result = await listSecrets({ query, signal });
  if (!result.data) throw readError(result);
  return result.data;
}

export async function findSecret(name: string, signal: AbortSignal) {
  let offset = 0;
  while (true) {
    const { items, total } = await readSecrets({ q: name, limit: 200, offset }, signal);
    const found = items.find((row) => row.name === name);
    if (found) return found;
    offset += items.length;
    if (offset >= total) return null;
    if (!items.length) throw new Error('Не удалось проверить результат создания секрета.');
  }
}

function mutation({ secret, etag }: Target) {
  return { path: { id: secret.id }, headers: { 'If-Match': etag } };
}

export async function writeSecret(body: Input, target?: Target) {
  const result =
    'name' in body
      ? await createSecret({ body })
      : await saveSecret({ ...mutation(target!), body });
  if (
    result.response?.ok &&
    (typeof result.data?.id !== 'string' ||
      routePattern('/secrets/' + result.data.id) !== '/secrets/:id' ||
      (target && target.secret.id !== result.data.id))
  )
    throw apiError({ error: undefined });
  if (!result.data) {
    const failure = apiError(result);
    for (const field of failure.fields) delete field.message;
    throw failure;
  }
  return result.data;
}

export async function removeSecret(target: Target) {
  const result = await deleteSecret(mutation(target));
  if (result.response?.status !== 204) throw apiError({ ...result, error: result.error });
}
