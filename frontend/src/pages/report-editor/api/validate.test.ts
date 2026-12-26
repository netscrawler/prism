import { afterEach, expect, it, vi } from 'vitest';
import { setCsrfProvider } from '../../../shared/api';
import { validate } from './validate';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
afterEach(() => setCsrfProvider(() => null));

it.each([undefined, '42'])('проверяет точный снимок без записи, id %s', async (id) => {
  const source = String.raw`{"schema_version":2,"x-ui":{"n":1e200000,"s":"\u0000"}}`;
  setCsrfProvider(() => 'csrf');
  const fetch = vi.fn(async (request: Request) => {
    expect(request.url).toBe(
      'https://cabinet.test/api/v1/reports' + (id ? '/42' : '') + '/validate',
    );
    expect(request.headers.get('X-CSRF-Token')).toBe('csrf');
    expect(request.method).toBe('POST');
    expect(await request.text()).toBe(`{"dsl":${source}}`);
    return Response.json({ valid: true, fields: [] });
  });
  vi.stubGlobal('fetch', fetch);
  expect(await validate(id, source, new AbortController().signal)).toBeNull();
  expect(fetch).toHaveBeenCalledTimes(1);
});

it('ограничивает список ошибок и сохраняет исходные пути', async () => {
  const field = { path: '/dsl/nodes/0/properties/~1~0', code: 'invalid', message: 'Ошибка' };
  vi.stubGlobal('fetch', async () =>
    Response.json({ fields: Array(101).fill(field), request_id: 'request' }, { status: 422 }),
  );
  const failure = await validate('42', '{}', new AbortController().signal);
  expect(failure?.fields).toHaveLength(100);
  expect(failure?.fields).toMatchObject(Array(100).fill({ path: field.path, code: field.code }));
  expect(failure?.fields[0]?.message).not.toBe(field.message);
  expect(failure?.truncated).toBe(true);
  expect(failure?.requestId).toBe('request');
});

it('показывает срок до следующей проверки, не повторяя запрос', async () => {
  const fetch = vi.fn(async () =>
    Response.json({}, { status: 429, headers: { 'Retry-After': '12' } }),
  );
  vi.stubGlobal('fetch', fetch);
  const failure = await validate(undefined, '{}', new AbortController().signal);
  expect(failure?.message).toContain('12 с.');
  expect(fetch).toHaveBeenCalledTimes(1);
});
