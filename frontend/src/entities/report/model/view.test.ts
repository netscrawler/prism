import { afterEach, expect, it, vi } from 'vitest';
import { setCsrfProvider } from '../../../shared/api';
import { loadView, loadOptions } from './view';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
const signal = new AbortController().signal;
const pending = () => Response.json({ status: 'refreshing', wait_id: 'key' }, { status: 202 });
const values = () => new Response('{"values":[9007199254740993,0.0100,false,"текст"]}');
const expected = ['9007199254740993', '0.0100', false, 'текст'];

afterEach(() => {
  vi.useRealTimers();
  setCsrfProvider(() => null);
});

it('сохраняет порядок при 202 и сбое статуса, точно читает оба пути 200', async () => {
  vi.useFakeTimers();
  setCsrfProvider(() => 'csrf');
  const fetch = vi
    .fn<(request: Request) => Promise<Response>>()
    .mockResolvedValueOnce(pending())
    .mockResolvedValueOnce(pending())
    .mockRejectedValueOnce(new TypeError())
    .mockResolvedValueOnce(values())
    .mockResolvedValueOnce(values());
  vi.stubGlobal('fetch', fetch);
  const a = loadOptions('42', 'a', signal);
  const b = loadOptions('42', 'b', signal);
  await vi.runAllTimersAsync();
  expect(await a).toEqual(expected);
  expect(await b).toEqual(expected);
  const status = ['/api/v1/reports/42/view-status', null, 'key', 'no-store'];
  expect(
    fetch.mock.calls.map(([r]) => [
      r.url.slice(location.origin.length),
      r.headers.get('X-CSRF-Token'),
      r.headers.get('X-View-Wait'),
      r.cache,
    ]),
  ).toEqual([
    ['/api/v1/reports/42/params/a/options', 'csrf', null, 'no-store'],
    status,
    status,
    status,
    ['/api/v1/reports/42/params/b/options', 'csrf', null, 'no-store'],
  ]);
});

it.each([404, 409, 410])('останавливается на %i, пропускает следующий запрос', async (status) => {
  vi.useFakeTimers();
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(pending())
    .mockResolvedValueOnce(Response.json({}, { status }))
    .mockResolvedValueOnce(values());
  vi.stubGlobal('fetch', fetch);
  const failed = expect(loadOptions('42', 'a', signal)).rejects.toMatchObject({ status });
  const next = loadOptions('42', 'b', signal);
  await vi.runAllTimersAsync();
  await failed;
  expect(await next).toEqual(expected);
  expect(fetch).toHaveBeenCalledTimes(3);
});

it('исключает отменённые действия при смене сессии, снимает таймер', async () => {
  vi.useFakeTimers();
  const fetch = vi.fn().mockResolvedValueOnce(pending()).mockResolvedValueOnce(values());
  vi.stubGlobal('fetch', fetch);
  const session = new AbortController();
  const results = Promise.allSettled(
    ['a', 'b'].map((name) => loadOptions('42', name, session.signal)),
  );
  await vi.advanceTimersByTimeAsync(0);
  expect(vi.getTimerCount()).toBe(1);
  session.abort();
  expect((await results).map((r) => r.status)).toEqual(['rejected', 'rejected']);
  expect(vi.getTimerCount()).toBe(0);
  expect(await loadOptions('42', 'c', signal)).toEqual(expected);
  expect(fetch).toHaveBeenCalledTimes(2);
});

it('останавливается при сбое старта, потере wait_id или чужом типе ответа', async () => {
  const ready = {
    status: 'ready',
    no_data: true,
    cached: false,
    generated_at: '2026-12-27T00:00:00Z',
    revision: '4',
  };
  const fetch = vi
    .fn()
    .mockRejectedValueOnce(new TypeError())
    .mockResolvedValueOnce(Response.json({ status: 'refreshing' }, { status: 202 }))
    .mockResolvedValueOnce(Response.json(ready));
  vi.stubGlobal('fetch', fetch);
  for (let i = 0; i < 3; i++) await expect(loadOptions('42', 'a', signal)).rejects.toThrow();
  expect(fetch).toHaveBeenCalledTimes(3);
});

it.each([undefined, '/previous'])(
  'ожидает live с прежним результатом %s до запуска options',
  async (result_url) => {
    vi.useFakeTimers();
    setCsrfProvider(() => 'csrf');
    const ready = {
      status: 'ready',
      no_data: true,
      cached: false,
      generated_at: '2026-12-27T00:00:00Z',
      revision: '4',
    };
    const fetch = vi
      .fn<(request: Request) => Promise<Response>>()
      .mockResolvedValueOnce(
        Response.json({ status: 'refreshing', wait_id: 'key', result_url }, { status: 202 }),
      )
      .mockResolvedValueOnce(pending())
      .mockResolvedValueOnce(Response.json(ready))
      .mockResolvedValueOnce(values());
    vi.stubGlobal('fetch', fetch);
    const onWait = vi.fn();
    const json = '{"params":{"id":9007199254740993,"share":0.0100}}';
    const live = loadView('42', 'sales', json, signal, onWait);
    const options = loadOptions('42', 'a', signal);
    await vi.advanceTimersByTimeAsync(999);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(onWait).toHaveBeenCalledWith('key', result_url);
    const request = fetch.mock.calls[0]?.[0];
    if (!request) throw new Error('Нет POST');
    expect(request.url).toBe('https://cabinet.test/api/v1/reports/42/dashboards/sales/live');
    expect(request.method).toBe('POST');
    expect(request.headers.get('X-CSRF-Token')).toBe('csrf');
    expect(request.headers.has('Idempotency-Key')).toBe(false);
    expect(await request.text()).toBe(json);
    await vi.runAllTimersAsync();
    expect(await live).toEqual(ready);
    expect(await options).toEqual(expected);
    expect(onWait).toHaveBeenCalledTimes(1);
    expect(
      fetch.mock.calls
        .slice(1)
        .map(([req]) => [req.method, new URL(req.url).pathname, req.headers.get('X-View-Wait')]),
    ).toEqual([
      ['GET', '/api/v1/reports/42/view-status', 'key'],
      ['GET', '/api/v1/reports/42/view-status', 'key'],
      ['GET', '/api/v1/reports/42/params/a/options', null],
    ]);
  },
);

it('отменяет ожидание и возобновляет только GET с паузой до вытеснения', async () => {
  vi.useFakeTimers();
  const fetch = vi
    .fn<(request: Request) => Promise<Response>>()
    .mockResolvedValueOnce(pending())
    .mockResolvedValueOnce(Response.json({ error: 'view_superseded' }, { status: 409 }));
  vi.stubGlobal('fetch', fetch);
  const controller = new AbortController();
  const onWait = vi.fn();
  const cancelled = expect(
    loadView('42', 'sales', '{}', controller.signal, onWait),
  ).rejects.toMatchObject({ name: 'AbortError' });
  await vi.advanceTimersByTimeAsync(0);
  controller.abort();
  await cancelled;
  const failure = expect(
    loadView('42', 'sales', '{}', signal, onWait, 'key'),
  ).rejects.toMatchObject({ status: 409, code: 'view_superseded' });
  await vi.advanceTimersByTimeAsync(999);
  expect(fetch).toHaveBeenCalledTimes(1);
  await vi.runAllTimersAsync();
  await failure;
  expect(fetch.mock.calls.map(([r]) => [r.method, r.headers.get('X-View-Wait')])).toEqual([
    ['POST', null],
    ['GET', 'key'],
  ]);
});

it('не перезапускает live при ошибках, сохраняет поля и Retry-After', async () => {
  const fields = [{ field: 'id', code: 'required' }];
  const fetch = vi
    .fn()
    .mockRejectedValueOnce(new TypeError())
    .mockResolvedValueOnce(Response.json({ fields }, { status: 422 }))
    .mockResolvedValueOnce(Response.json({}, { status: 429, headers: { 'Retry-After': '4' } }));
  vi.stubGlobal('fetch', fetch);
  const start = () => loadView('42', 'sales', '{}', signal, vi.fn());
  await expect(start()).rejects.toThrow();
  await expect(start()).rejects.toMatchObject({ fields });
  await expect(start()).rejects.toMatchObject({ retryAfter: '4' });
  expect(fetch).toHaveBeenCalledTimes(3);
});

it('сохраняет точную ревизию и параметры просмотра без live, ожидает только GET', async () => {
  vi.useFakeTimers();
  setCsrfProvider(() => 'csrf');
  const fetch = vi
    .fn<(request: Request) => Promise<Response>>()
    .mockResolvedValueOnce(pending())
    .mockResolvedValueOnce(
      new Response(
        '{"status":"ready","revision":9007199254740993,"no_data":true,"cached":false,"generated_at":"2026-12-27T01:00:00Z"}',
      ),
    );
  vi.stubGlobal('fetch', fetch);
  const json = '{"params":{"n":9007199254740995}}';
  const view = loadView('42', 'sales', json, signal, vi.fn(), undefined, '9007199254740993');
  await vi.runAllTimersAsync();
  expect(await view).toMatchObject({ revision: '9007199254740993', no_data: true, cached: false });
  expect(fetch.mock.calls.map(([r]) => [r.method, new URL(r.url).pathname])).toEqual([
    ['POST', '/api/v1/reports/42/outputs/sales/view'],
    ['GET', '/api/v1/reports/42/view-status'],
  ]);
  const request = fetch.mock.calls[0]![0];
  expect(request.headers.get('X-CSRF-Token')).toBe('csrf');
  expect(await request.text()).toBe(
    '{"report_revision":9007199254740993,"params":{"n":9007199254740995}}',
  );
});

it('отличает отсутствие разрешённого результата от пустого и не принимает неполную выдачу', async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(Response.json({ status: 'unavailable' }))
    .mockResolvedValueOnce(Response.json({ status: 'ready', no_data: true }));
  vi.stubGlobal('fetch', fetch);
  const open = () => loadView('42', 'sales', '{"params":{}}', signal, vi.fn(), undefined, '1');
  expect(await open()).toEqual({ status: 'unavailable' });
  await expect(open()).rejects.toThrow();
  expect(fetch).toHaveBeenCalledTimes(2);
});
