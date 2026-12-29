import { expect, it, vi } from 'vitest';
import { loadDraft, save } from './draft';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

it('передаёт настройки и точный JSON определения без пересборки при правке названия', async () => {
  const definition =
    '{"schema_version":2,"nodes":[],"outputs":[],"cache":{"ttl_seconds":300},"x-ui":{"n":9007199254740993}}';
  const body = '{"name":"Заказы","definition":' + definition + '}';
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(new Response(body, { headers: { ETag: '"1"' } }))
    .mockResolvedValueOnce(new Response(null, { status: 204, headers: { ETag: '"2"' } }));
  vi.stubGlobal('fetch', fetch);
  const { doc, etag } = await loadDraft('42', new AbortController().signal);
  expect(await save({ ...doc, name: 'Отгрузки' }, '42', etag)).toEqual({ etag: '"2"' });
  const request: Request = fetch.mock.calls[1]![0];
  expect(request.headers.get('If-Match')).toBe('"1"');
  expect(await request.text()).toContain(definition);
});
