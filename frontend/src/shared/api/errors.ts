import { fieldReason } from './fields';
import type { Error as ApiError, FieldError } from './generated';

function explanation(status: number | undefined, error: string | undefined): string {
  if (!status || status >= 500)
    return 'Не удалось получить ответ. Проверьте состояние перед повтором.';

  switch (status) {
    case 400:
    case 422:
      return 'Проверьте введённые данные.';
    case 401:
      return 'Войдите в кабинет.';
    case 403:
      if (error === 'csrf_failed') return 'Обновите профиль и повторите действие вручную.';
      if (error === 'password_change_required') return 'Смените пароль для продолжения.';
      return 'Недостаточно прав для этого действия.';
    case 404:
      return 'Объект недоступен.';
    case 409:
      if (error === 'view_superseded') return 'Этот расчёт заменён другим.';
      if (error === 'view_failed') return 'Расчёт завершился ошибкой.';
      if (error === 'view_revision_changed')
        return 'Отчёт изменился. Обновите его перед выбором вариантов.';
      if (error === 'version_conflict')
        return 'Сравните изменения с актуальной версией и перенесите свои правки.';
      if (error === 'result_not_ready') return 'Результат ещё не готов. Продолжите ожидание.';
      if (error === 'dataset_in_use')
        return 'Набор используется. Уберите зависимости перед архивацией или удалением. Часть зависимостей может быть скрыта.';
      if (error === 'resource_in_use')
        return 'Объект используется. Список доступных зависимостей может быть неполным.';
      break;
    case 410:
      if (error === 'view_expired') return 'Срок ожидания расчёта истёк.';
      if (error === 'result_expired') return 'Срок хранения результата истёк.';
      if (error === 'result_unavailable') return 'Файл результата недоступен.';
      return 'Объект больше недоступен.';
    case 413:
      return 'Размер запроса превышает допустимый.';
    case 428:
      return 'Загрузите объект заново и проверьте свои правки.';
    case 429:
      return 'Слишком много запросов. Повторите позже.';
  }
  return 'Не удалось выполнить действие. Проверьте состояние перед повтором.';
}

type Dependency = NonNullable<ApiError['dependencies']>[number];

/** Сводка для формы. Сообщения полей берём из валидации, общее пояснение задаём здесь. */
export function apiError({ error, response }: { error: unknown; response?: Response }) {
  const body = error && typeof error === 'object' ? (error as Partial<ApiError>) : {};
  const code = typeof body.error === 'string' ? body.error : undefined;
  const requestId = typeof body.request_id === 'string' ? body.request_id : undefined;
  const status = response?.status;
  const cancelled = error instanceof Error && error.name === 'AbortError';
  const fields: FieldError[] = [];
  if (Array.isArray(body.fields)) {
    for (const field of body.fields) {
      if (typeof field?.code !== 'string') continue;
      const item: FieldError = { code: field.code };
      if (typeof field.field === 'string') item.field = field.field;
      if (typeof field.path === 'string') item.path = field.path;
      if (status === 400 || status === 422) {
        item.message = fieldReason(item, field.message);
      }
      if (item.field !== undefined || item.path !== undefined) fields.push(item);
    }
  }

  const dependencies: Dependency[] = [];
  if (Array.isArray(body.dependencies)) {
    for (const item of body.dependencies) {
      if (
        typeof item?.id === 'string' &&
        ['report', 'connection', 'recipient', 'alert_rule', 'run'].includes(item.type)
      ) {
        dependencies.push({ type: item.type, id: item.id });
      }
    }
  }

  return {
    status,
    error: code,
    cancelled,
    fields,
    dependencies,
    message: cancelled ? 'Запрос отменён.' : explanation(status, code),
    requestId: requestId || response?.headers.get('X-Request-ID'),
    retryAfter: response?.headers.get('Retry-After'),
    etag: response?.headers.get('ETag') ?? (typeof body.etag === 'string' ? body.etag : undefined),
    revision: typeof body.revision === 'number' ? body.revision : undefined,
    truncated: body.truncated === true,
  };
}

export function isTemporaryReadError(error: Error) {
  if (!('status' in error)) return false;
  const { status } = error;
  return (
    status === undefined ||
    status === 408 ||
    status === 429 ||
    (typeof status === 'number' && status >= 500)
  );
}

export function readError(result: Parameters<typeof apiError>[0]) {
  const {
    message,
    status,
    retryAfter,
    requestId,
    fields,
    truncated,
    error: code,
  } = apiError(result);
  const pause = Number(retryAfter);
  const text =
    status === 429 && Number.isSafeInteger(pause) && pause > 0
      ? 'Слишком много запросов. Повторите через ' + pause + ' с.'
      : message;
  return Object.assign(new Error(text), { status, requestId, code, fields, truncated, retryAfter });
}

// Формы редактируют плоские значения, адреса получателя приходят внутри email.
export function remainingFailure<T extends object>(
  failure: ReturnType<typeof apiError> | undefined,
  previous: T,
  next: T,
) {
  if (!failure?.fields.length || (failure.status !== 400 && failure.status !== 422)) return;
  const fields = failure.fields.filter((field) => {
    const key = (field.path || field.field || '')
      .replace(/^\/?(email\/)?/, '')
      .split('/')[0] as keyof T;
    return Object.hasOwn(previous, key) && previous[key] === next[key];
  });
  return fields.length ? { ...failure, fields } : undefined;
}
