import { isBrowserSession } from '../../../entities/session';
import { apiError, login, type LoginRequest } from '../../../shared/api';

function loginFailure(detail: ReturnType<typeof apiError>) {
  let message = detail.message;
  let retryUntil = 0;
  const adUnavailable = detail.status === 503 && detail.error === 'ldap_unavailable';
  const incomplete = detail.status !== undefined && detail.status >= 200 && detail.status < 300;

  if (detail.status === 401) {
    message =
      detail.error === 'no_role'
        ? 'Обратитесь к администратору за доступом.'
        : 'Неверный логин или пароль.';
  } else if (adUnavailable) {
    message = 'Служба AD недоступна. Повторите вход позже.';
  } else if (detail.status === 429) {
    const seconds = Number(detail.retryAfter);
    if (Number.isSafeInteger(seconds) && seconds > 0 && seconds <= 2_147_483)
      retryUntil = Date.now() + seconds * 1000;
    message = 'Слишком много попыток входа.';
  } else if (!detail.status) {
    message = 'Не удалось связаться с сервером. Проверьте состояние сессии.';
  } else if (incomplete) {
    message = 'Не удалось подтвердить вход. Проверьте состояние сессии.';
  }

  return {
    message,
    retryUntil,
    requestId: detail.requestId,
    fields: detail.fields,
    verifySession: incomplete || !detail.status || (detail.status >= 500 && !adUnavailable),
  };
}

export async function signIn(body: LoginRequest, signal: AbortSignal) {
  try {
    const result = await login({ body, signal });
    if (isBrowserSession(result.data)) return { me: result.data };
    return { error: loginFailure(apiError(result)) };
  } catch (error) {
    return { error: loginFailure(apiError({ error })) };
  }
}
