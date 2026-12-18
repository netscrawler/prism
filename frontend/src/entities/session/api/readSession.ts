import { getMe } from '../../../shared/api';
import { isBrowserSession } from './sessionResponse';

export async function readSession(signal: AbortSignal) {
  const { data, response } = await getMe({ signal });
  if (response?.status === 401) return null;
  if (!isBrowserSession(data)) throw new Error('Проверка сессии не завершилась');
  return data;
}
