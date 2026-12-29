import { afterEach, expect, it, vi } from 'vitest';
import { loadDraft, saveDraft } from './draft';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
afterEach(() => vi.restoreAllMocks());

const signal = new AbortController().signal;
const headers = { ETag: '"draft:1:0"' };

it('открывает пустую вкладку с серверной ревизией и обновляет её после записи', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json(null, { headers }))
    .mockResolvedValueOnce(Response.json({}, { headers: { ETag: '"draft:1:1"' } }));
  const { doc, etag } = await loadDraft(signal);
  expect(doc).toEqual({ schema_version: 2, tabs: [{ id: 'tab1' }] });
  expect(await saveDraft(doc, etag)).toBe('"draft:1:1"');
  const req = fetch.mock.calls[1]![0] as Request;
  expect(req.headers.get('If-Match')).toBe(headers.ETag);
  expect(await req.json()).toEqual(doc);
});

it('сохраняет точные числа параметров и запросов при изменении вкладок', async () => {
  const text =
    '{"schema_version":2,"tabs":[{"id":"a","parameters":[{"id":"p","value":9007199254740993}],"steps":[{"id":"q","mode":"sql","execution":"source","query":0.1234567890123456789}]}]}';
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(new Response(text, { headers }))
    .mockResolvedValueOnce(Response.json({}, { headers }));
  const { doc, etag } = await loadDraft(signal);
  await saveDraft({ ...doc, tabs: [{ id: 'b' }, ...doc.tabs] }, etag);
  const req = fetch.mock.calls[1]![0] as Request;
  expect(await req.text()).toContain(text.slice(text.indexOf('{"id":"a"'), -2));
});

it('не принимает документ без ETag и не повторяет запись при конфликте', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json(null))
    .mockResolvedValueOnce(Response.json({}, { status: 409 }));
  await expect(loadDraft(signal)).rejects.toThrow(/ревизию/);
  await expect(saveDraft({ schema_version: 2, tabs: [{ id: 'a' }] }, headers.ETag)).rejects.toThrow(
    /другой/,
  );
  expect(fetch).toHaveBeenCalledTimes(2);
});
