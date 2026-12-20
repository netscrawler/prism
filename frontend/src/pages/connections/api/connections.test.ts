import { afterEach, expect, it, vi } from 'vitest';
import { readConnection, checkConnection, removeConnection, writeConnection } from './connections';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
afterEach(() => vi.restoreAllMocks());

const body = {
  kind: 'grafana',
  name: 'metrics',
  properties: { url: 'https://example.test' },
} as const;
const etag = '"connection:42:9"';
const path = '/api/v1/connections/42';

it('передаёт ETag карточки целиком при изменении и удалении', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(
      Response.json({ ...body, id: '42', secrets: { token: true } }, { headers: { ETag: etag } }),
    )
    .mockResolvedValueOnce(Response.json({ ...body, id: '42' }))
    .mockResolvedValueOnce(new Response(null, { status: 204 }));
  const target = await readConnection('42', new AbortController().signal);
  await writeConnection({ ...body, secrets: { token: null } }, target);
  await removeConnection(target);
  const requests = fetch.mock.calls.map(([r]) => r as Request);
  expect(
    requests.map((r) => [r.method, new URL(r.url).pathname, r.headers.get('If-Match')]),
  ).toEqual([
    ['GET', path, null],
    ['PUT', path, etag],
    ['DELETE', path, etag],
  ]);
  expect(await requests[1]!.json()).toEqual({ ...body, secrets: { token: null } });
});

it('различает проверки по ID и по телу, не повторяет 429', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ ok: false, latency_ms: 10, error: { code: 'timeout' } }))
    .mockResolvedValueOnce(
      Response.json({ error: 'rate_limited' }, { status: 429, headers: { 'Retry-After': '12' } }),
    );
  await expect(checkConnection('42')).resolves.toMatchObject({ ok: false });
  await expect(checkConnection(body)).rejects.toMatchObject({ status: 429, retryAfter: '12' });
  const requests = fetch.mock.calls.map(([r]) => r as Request);
  expect(requests.map((r) => new URL(r.url).pathname)).toEqual([
    path + '/test',
    '/api/v1/connections/test',
  ]);
  expect(requests[0]!.body).toBeNull();
  expect(await requests[1]!.json()).toEqual(body);
});
