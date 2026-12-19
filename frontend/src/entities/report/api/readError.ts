import { apiError } from '../../../shared/api';

export function readError(result: Parameters<typeof apiError>[0]) {
  const { message, status, retryAfter, requestId, error: code } = apiError(result);
  const pause = Number(retryAfter);
  const text =
    status === 429 && Number.isSafeInteger(pause) && pause > 0
      ? 'Слишком много запросов. Повторите через ' + pause + ' с.'
      : message;
  return Object.assign(new Error(text), { status, requestId, code });
}
