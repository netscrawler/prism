import { listTokens, listUserTokens, type ApiToken } from './generated';
import { apiError } from './errors';

function validTime(value: unknown) {
  return typeof value === 'string' && Number.isFinite(Date.parse(value));
}

export function isToken(value: unknown): value is ApiToken {
  if (!value || typeof value !== 'object') return false;
  const item = value as Partial<ApiToken>;
  return (
    typeof item.id === 'string' &&
    /^[a-zA-Z0-9-]+$/.test(item.id) &&
    typeof item.name === 'string' &&
    typeof item.prefix === 'string' &&
    item.prefix.length > 0 &&
    item.prefix.length <= 12 &&
    validTime(item.created_at) &&
    validTime(item.expires_at) &&
    (item.last_used_at === null || validTime(item.last_used_at))
  );
}

export async function readTokens(signal: AbortSignal, userId?: string): Promise<ApiToken[]> {
  const request =
    userId === undefined
      ? listTokens({ signal })
      : listUserTokens({ signal, path: { user_id: userId } });
  const result = await request.catch((error: unknown) => ({
    error,
    response: undefined,
    data: undefined,
  }));
  const { status, message, requestId } = apiError(result);
  const items: unknown = result.data?.items;
  if (!Array.isArray(items) || !items.every(isToken) || result.data?.total !== items.length) {
    throw Object.assign(new Error(result.data ? 'Ответ со списком токенов повреждён.' : message), {
      requestId,
      status,
    });
  }
  // Даже при лишних полях ответа в кеш попадают только метаданные.
  return items.map(({ id, name, prefix, created_at, expires_at, last_used_at }) => ({
    id,
    name,
    prefix,
    created_at,
    expires_at,
    last_used_at,
  }));
}
