import { acceptedRun } from '../../../entities/run';
import {
  createRun,
  previewRun,
  testDraftRun,
  type TestDraftRunData,
  readError,
  type PreviewRunData,
  type ReportRunAccepted,
  type ReportRunInput,
} from '../../../shared/api';

type Input = { headers?: Record<string, string>; id?: string; json: string };

function prepare({ id, json, headers }: Input, signal: AbortSignal) {
  let body: TestDraftRunData['body'] | ReportRunInput | PreviewRunData['body'];
  try {
    body = JSON.parse(json);
  } catch {
    throw new Error('Проверьте JSON запуска.');
  }
  const options = {
    signal,
    headers: { ...headers, 'Idempotency-Key': crypto.randomUUID() },
    bodySerializer: () => json,
  };
  if (
    body?.mode === 'preview' &&
    id === undefined &&
    !('report_revision' in body) &&
    body.dsl?.schema_version === 2 &&
    typeof body.node_id === 'string' &&
    body.node_id
  )
    return () => previewRun({ ...options, body });
  const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;
  if (body?.mode === 'test' && 'dsl' in body) {
    if (
      id === undefined &&
      body.dsl?.schema_version === 2 &&
      ((!('report_id' in body) && !('report_revision' in body)) ||
        (uuid.test(body.report_id ?? '') &&
          Number.isInteger(body.report_revision) &&
          (body.report_revision ?? 0) > 0))
    )
      return () => testDraftRun({ ...options, body });
    throw new Error('Проверьте черновик и ревизию отчёта.');
  }
  if (
    body &&
    body.mode !== 'preview' &&
    ['file', 'email', 'telegram', 'test', 'manual'].includes(body.mode) &&
    Number.isInteger(body.report_revision) &&
    body.report_revision > 0 &&
    id &&
    uuid.test(id)
  )
    return () => createRun({ ...options, path: { id }, body });
  throw new Error('Проверьте отчёт и данные запуска.');
}

function failure(result: Parameters<typeof readError>[0]) {
  const error = readError(result);
  if (error.status === 409) {
    switch (error.code) {
      case 'version_conflict':
        error.message = 'Отчёт изменился. Загрузите актуальную версию.';
        break;
      case 'idempotency_conflict':
        error.message = 'Ключ уже использован для другого запроса. Проверьте журнал.';
        break;
      case 'run_in_progress':
        error.message = 'Запуск уже выполняется. Проверьте журнал.';
        break;
      case 'production_run_in_progress':
        error.message = 'Боевой запуск уже выполняется. Проверьте журнал.';
    }
  }
  if (error.status === 429 && error.code === 'queue_full')
    error.message = 'Очередь заполнена. ' + error.message;
  return error;
}

// Владелец формы прерывает signal при смене сессии.
export function createSubmission(signal: AbortSignal) {
  let pending: Promise<ReportRunAccepted> | undefined;
  let snapshot: ReturnType<typeof prepare> | undefined;
  let expires = 0;

  signal.addEventListener(
    'abort',
    () => {
      snapshot = undefined;
    },
    { once: true },
  );

  async function send(input?: Input) {
    signal.throwIfAborted();
    const previous = snapshot;
    snapshot = undefined;
    const request = input ? prepare(input, signal) : previous;
    if (input) expires = Date.now() + 24 * 60 * 60 * 1000;
    if (!request || Date.now() >= expires) {
      throw Object.assign(new Error('Повтор недоступен. Проверьте журнал перед новой отправкой.'), {
        canRetry: false,
      });
    }
    const result = await request();
    signal.throwIfAborted();
    // Обрыв возможен и после заголовков 202, пока SDK читает тело.
    if (
      !result.response ||
      result.response.status >= 500 ||
      (result.response.status === 202 && result.error)
    ) {
      snapshot = request;
      const error = failure(result);
      error.message = 'Результат отправки неизвестен. Если запрос не дошёл, проверка запустит его.';
      throw Object.assign(error, { canRetry: true, retryUntil: expires });
    }
    if (!result.response.ok) throw failure(result);
    return acceptedRun(result.response.status === 202 ? result.data : undefined);
  }

  function submit(input?: Input) {
    pending ??= send(input).finally(() => {
      pending = undefined;
    });
    return pending;
  }

  return { start: (input: Input) => submit(input), retry: () => submit() };
}
