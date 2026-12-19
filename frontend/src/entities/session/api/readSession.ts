import { apiError, getMe } from '../../../shared/api';
import { isBrowserSession } from './sessionResponse';

export class SessionReadError extends Error {
  constructor(readonly requestId?: string | null) {
    super('Проверка сессии не завершилась');
  }
}

export async function readSession(signal: AbortSignal) {
  const result = await getMe({ signal });
  const { data, response } = result;
  if (response?.status === 401) return null;
  if (!isBrowserSession(data)) {
    throw new SessionReadError(apiError(result).requestId);
  }
  return data;
}
