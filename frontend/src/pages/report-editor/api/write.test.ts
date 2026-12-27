import { expect, it, vi } from 'vitest';
import { reducer } from '../../../entities/report-draft';
import { write } from './write';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
it.each([undefined, '42'])('отправляет точный DSL и принимает новую базу, id %s', async (id) => {
  const text = String.raw`{"schema_version":2,"x-ui":{"n":1e200000,"s":"\u0000"}}`;
  const snapshot = reducer(null, {
    type: 'open',
    owner: 'editor',
    base: { text, id, etag: id && '"1"' },
  })!;
  snapshot.connectionDraft = crypto.randomUUID();
  const comment = 'a"\nb';
  vi.stubGlobal('fetch', async (request: Request) => {
    expect(request.headers.get('X-Report-Draft')).toBe(snapshot.connectionDraft);
    expect(request.headers.has('X-Report-ID')).toBe(false);
    expect(request.method).toBe(id ? 'PUT' : 'POST');
    expect(request.headers.get('If-Match')).toBe(id ? '"1"' : null);
    expect(await request.text()).toBe(`{"dsl":${text},"comment":${JSON.stringify(comment)}}`);
    return new Response(
      `{"id":"42","actions":{"view":true,"edit":true,"use":false,"manage":false},"dsl":${text},"active":false,"archived":false,"revision":9007199254740993,"version":2}`,
      { headers: { ETag: '"2"' } },
    );
  });
  expect(await write(snapshot, comment, new AbortController().signal)).toMatchObject({
    id: '42',
    text,
    etag: '"2"',
    revision: '9007199254740993',
  });
});
