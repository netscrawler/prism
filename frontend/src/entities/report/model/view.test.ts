import { afterEach, expect, it, vi } from 'vitest';
import { setCsrfProvider } from '../../../shared/api';
import { liveResult } from '../api/viewStatus';
import { enqueueView, loadOptions } from './view';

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
  const ready = { status: 'ready', no_data: true };
  const fetch = vi
    .fn()
    .mockRejectedValueOnce(new TypeError())
    .mockResolvedValueOnce(Response.json({ status: 'refreshing' }, { status: 202 }))
    .mockResolvedValueOnce(Response.json(ready));
  vi.stubGlobal('fetch', fetch);
  for (let i = 0; i < 3; i++) await expect(loadOptions('42', 'a', signal)).rejects.toThrow();
  expect(fetch).toHaveBeenCalledTimes(3);
});

it('завершает live без данных до запуска options', async () => {
  vi.useFakeTimers();
  const ready = { status: 'ready', no_data: true };
  const fetch = vi.fn().mockResolvedValueOnce(Response.json(ready)).mockResolvedValueOnce(values());
  vi.stubGlobal('fetch', fetch);
  const live = enqueueView('42', signal, liveResult, async () => ({ response: pending() }));
  const options = loadOptions('42', 'a', signal);
  await vi.runAllTimersAsync();
  expect(await live).toEqual(ready);
  expect(await options).toEqual(expected);
});
