import { afterEach, expect, it, vi } from 'vitest';
import { setCsrfProvider } from '../../../shared/api';
import { createSubmission } from './submit';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
const id = '00000000-0000-4000-8000-000000000001';
const run_id = '00000000-0000-4000-8000-000000000002';
const accepted = { run_id, status_url: '/api/v1/runs/' + run_id };
const success = () => Response.json(accepted, { status: 202 });
const json = '{"mode":"file","report_revision":9007199254740993,"params":{"n":9007199254740993}}';
const submission = () => createSubmission(new AbortController().signal);

afterEach(() => {
  vi.useRealTimers();
  setCsrfProvider(() => null);
});

it('двойной клик и повтор после потери ответа дают одну задачу с прежним ID', async () => {
  let token = 'first';
  setCsrfProvider(() => token);
  const jobs = new Map<string, string>();
  const fetch = vi.fn(async (request: Request) => {
    const key = request.headers.get('Idempotency-Key')!;
    if (jobs.has(key)) return success();
    jobs.set(key, run_id);
    throw new TypeError('network');
  });
  vi.stubGlobal('fetch', fetch);
  const form = submission();
  const input = { id, json };
  const pending = form.start(input);
  const second = form.start(input);
  await Promise.allSettled([pending, second]);
  expect(fetch).toHaveBeenCalledTimes(1);
  await expect(pending).rejects.toMatchObject({ canRetry: true });
  token = 'second';
  input.id = run_id;
  input.json = '{}';
  await expect(form.retry()).resolves.toEqual(accepted);
  expect(jobs.size).toBe(1);
  expect(fetch).toHaveBeenCalledTimes(2);
  for (const [i, [request]] of fetch.mock.calls.entries()) {
    expect(request.url).toBe(location.origin + '/api/v1/reports/' + id + '/runs');
    expect(request.method).toBe('POST');
    expect(request.headers.get('Idempotency-Key')).toMatch(/^[!-~]{16,128}$/);
    expect(request.headers.get('X-CSRF-Token')).toBe(i ? 'second' : 'first');
    expect(await request.text()).toBe(json);
  }
});

it('новое намерение использует новый ключ даже при тех же данных', async () => {
  const fetch = vi
    .fn<(request: Request) => Promise<Response>>()
    .mockImplementation(async () => success());
  vi.stubGlobal('fetch', fetch);
  const form = submission();
  const inputs = [
    json,
    json,
    ...['telegram', 'email'].map((mode) =>
      JSON.stringify({ mode, report_revision: 4, recipient_version: 'v1' }),
    ),
    JSON.stringify({ mode: 'test', report_revision: 4 }),
    JSON.stringify({ mode: 'manual', report_revision: 4, confirm: true, delivery_version: 'v1' }),
  ];
  for (const json of inputs) await form.start({ id, json });
  expect(new Set(fetch.mock.calls.map(([r]) => r.headers.get('Idempotency-Key'))).size).toBe(
    inputs.length,
  );
  for (const [i, [request]] of fetch.mock.calls.entries()) {
    expect(request.url).toBe(location.origin + '/api/v1/reports/' + id + '/runs');
    expect(await request.text()).toBe(inputs[i]);
  }
});

it.each(['preview', 'test'])('%s повторяет точный снимок DSL по своему адресу', async (mode) => {
  const fetch = vi
    .fn<(request: Request) => Promise<Response>>()
    .mockRejectedValueOnce(new TypeError())
    .mockResolvedValueOnce(success());
  vi.stubGlobal('fetch', fetch);
  const form = submission();
  const json =
    JSON.stringify({ mode, node_id: mode === 'preview' ? 'source' : undefined }).slice(0, -1) +
    ',"dsl":{"schema_version":2,"x-ui":{"x":1e200000}}}';
  const headers = { 'X-Report-ID': id, 'X-Report-Draft': crypto.randomUUID() };
  await expect(form.start({ json, headers })).rejects.toMatchObject({ canRetry: true });
  await expect(form.retry()).resolves.toEqual(accepted);
  const keys = new Set();
  for (const [request] of fetch.mock.calls) {
    expect(request.url).toBe(location.origin + '/api/v1/runs/' + mode);
    expect(request.headers.get('X-Report-ID')).toBe(id);
    expect(request.headers.get('X-Report-Draft')).toBe(headers['X-Report-Draft']);
    expect(await request.text()).toBe(json);
    keys.add(request.headers.get('Idempotency-Key'));
  }
  expect(keys.size).toBe(1);
});

it('не создаёт запуск без ревизии и не подменяет live или preview', async () => {
  const fetch = vi.fn();
  vi.stubGlobal('fetch', fetch);
  const form = submission();
  for (const mode of ['file', 'live', 'preview'])
    await expect(form.start({ id, json: JSON.stringify({ mode }) })).rejects.toThrow('Проверьте');
  expect(fetch).not.toHaveBeenCalled();
});

it('через 24 часа от первого запроса и после потери ключа направляет в журнал', async () => {
  vi.useFakeTimers();
  const fetch = vi.fn().mockRejectedValue(new TypeError());
  vi.stubGlobal('fetch', fetch);
  const form = submission();
  await expect(form.start({ id, json })).rejects.toMatchObject({ canRetry: true });
  const retryUntil = Date.now() + 86400000;
  vi.advanceTimersByTime(86400000 - 1);
  await expect(form.retry()).rejects.toMatchObject({ canRetry: true, retryUntil });
  vi.advanceTimersByTime(1);
  await expect(form.retry()).rejects.toThrow('журнал');
  await expect(submission().retry()).rejects.toThrow('журнал');
  expect(fetch).toHaveBeenCalledTimes(2);
});

it('после смены сессии игнорирует запоздалый ответ и запрещает повтор', async () => {
  const session = new AbortController();
  const fetch = vi.fn(async () => {
    session.abort();
    return success();
  });
  vi.stubGlobal('fetch', fetch);
  const form = createSubmission(session.signal);
  await expect(form.start({ id, json })).rejects.toMatchObject({ name: 'AbortError' });
  await expect(form.retry()).rejects.toMatchObject({ name: 'AbortError' });
  expect(fetch).toHaveBeenCalledTimes(1);
});

it.each([
  [409, 'idempotency_conflict', /Ключ.*журнал/],
  [409, 'run_in_progress', /Запуск.*журнал/],
  [409, 'production_run_in_progress', /Боевой.*журнал/],
  [409, 'version_conflict', /актуальную версию/],
  [429, 'queue_full', /Очередь.*5 с/],
] as const)('отказ %i %s без автоматического повтора', async (status, error, message) => {
  vi.useFakeTimers();
  const fetch = vi.fn(async () =>
    Response.json({ error, request_id: 'req' }, { status, headers: { 'Retry-After': '5' } }),
  );
  vi.stubGlobal('fetch', fetch);
  const form = submission();
  await expect(form.start({ id, json })).rejects.toMatchObject({
    status,
    code: error,
    requestId: 'req',
    message: expect.stringMatching(message),
  });
  await vi.runAllTimersAsync();
  await expect(form.retry()).rejects.toThrow('журнал');
  expect(fetch).toHaveBeenCalledTimes(1);
});

it.each([
  { run_id: '42', status_url: '/api/v1/runs/42' },
  {
    run_id: 'AAAAAAAA-0000-4000-8000-000000000001',
    status_url: '/api/v1/runs/AAAAAAAA-0000-4000-8000-000000000001',
  },
  { run_id, status_url: 'https://outside.test' + accepted.status_url },
  { run_id, status_url: '/api/v1/runs/' + id },
  { run_id, status_url: accepted.status_url + '?a=1' },
  { run_id, status_url: accepted.status_url + '/../' + run_id },
])('отклоняет 202 с адресом $status_url', async (data) => {
  const fetch = vi.fn(async () => Response.json(data, { status: 202 }));
  vi.stubGlobal('fetch', fetch);
  const form = submission();
  await expect(form.start({ id, json })).rejects.toThrow('журнал');
  await expect(form.retry()).rejects.toThrow('журнал');
  expect(fetch).toHaveBeenCalledTimes(1);
});

it('сохраняет ошибку параметра и код запроса для формы', async () => {
  const fields = [
    {
      path: '/params/n',
      code: 'param_range',
      message: 'Вне диапазона. Проверьте границы параметра.',
    },
  ];
  vi.stubGlobal('fetch', async () =>
    Response.json({ error: 'validation_failed', fields, request_id: 'req' }, { status: 422 }),
  );
  await expect(submission().start({ id, json })).rejects.toMatchObject({
    fields,
    requestId: 'req',
    status: 422,
  });
});

it('обрыв при чтении тела 202 сохраняет исходный ключ для повтора', async () => {
  const stream = new ReadableStream({
    start(controller) {
      controller.error(new TypeError('network'));
    },
  });
  const fetch = vi
    .fn<(request: Request) => Promise<Response>>()
    .mockResolvedValueOnce(
      new Response(stream, { status: 202, headers: { 'Content-Type': 'application/json' } }),
    )
    .mockResolvedValueOnce(success());
  vi.stubGlobal('fetch', fetch);
  const form = submission();
  await expect(form.start({ id, json })).rejects.toMatchObject({ canRetry: true });
  await expect(form.retry()).resolves.toEqual(accepted);
  const keys = fetch.mock.calls.map(([r]) => r.headers.get('Idempotency-Key'));
  expect(keys[1]).toBe(keys[0]);
});

it('ошибка подготовки нового намерения не оставляет повтор предыдущего', async () => {
  const fetch = vi.fn().mockRejectedValue(new TypeError());
  vi.stubGlobal('fetch', fetch);
  const form = submission();
  await expect(form.start({ id, json })).rejects.toMatchObject({ canRetry: true });
  await expect(form.start({ id, json: '{}' })).rejects.toThrow('Проверьте');
  await expect(form.retry()).rejects.toThrow('журнал');
  expect(fetch).toHaveBeenCalledTimes(1);
});
