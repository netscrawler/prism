import { it, expect, vi } from 'vitest';
import { loadBase } from './loadBase';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
const dsl = String.raw`{"schema_version":2, "nodes":[], "x-ui":{"number":1e200000,"note":"\u0000"}}`;
const body = `{"actions":{"view":true,"edit":true,"use":false,"manage":false},"dsl": ${dsl}, "revision":9007199254740993,"id":"42","version":2,"active":false,"archived":false}`;
const signal = new AbortController().signal;
it('извлекает текст DSL и точную ревизию из полной проекции', async () => {
  vi.stubGlobal(
    'fetch',
    async () => new Response(body, { headers: { ETag: '"report-42-9007199254740993"' } }),
  );
  expect(await loadBase('42', signal)).toEqual({
    actions: { view: true, edit: true, use: false, manage: false },
    id: '42',
    text: dsl,
    revision: '9007199254740993',
    version: '2',
    active: false,
    archived: false,
    etag: '"report-42-9007199254740993"',
  });
  await expect(loadBase('43', signal)).rejects.toThrow();
});
it.each([
  body.replace('"active":false,', ''),
  body.replace('"active":false', '"active":true'),
  body.replace(dsl, '[]'),
  body.replace('revision', 'bad'),
  body.replace('dsl', 'viewer'),
  body.replace('"version":2', '"version":"2"'),
])('отклоняет несовместимый ответ %#', async (text) => {
  vi.stubGlobal('fetch', async () => new Response(text, { headers: { ETag: '"example"' } }));
  await expect(loadBase('42', signal)).rejects.toThrow();
});
it('требует ETag и передаёт статус отказа', async () => {
  vi.stubGlobal('fetch', async () => new Response(body));
  await expect(loadBase('42', signal)).rejects.toThrow();
  vi.stubGlobal('fetch', async () => new Response(null, { status: 404 }));
  await expect(loadBase('42', signal)).rejects.toMatchObject({ status: 404 });
});
