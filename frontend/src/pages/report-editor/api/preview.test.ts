import { afterEach, expect, it, vi } from 'vitest';
import { readPreview, renderSample } from './preview';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
afterEach(() => vi.useRealTimers());

const id = '11111111-1111-4111-8111-111111111111';
const path = '/api/v1/runs/' + id;
const file = {
  id,
  export_node: 'a',
  format: 'json',
  name: 'preview.json',
  size_bytes: 200,
  download_url: path + '/artifacts/' + id,
  expires_at: new Date(Date.now() + 3600000).toISOString(),
};
const run = {
  id,
  type: 'preview',
  nodes: [],
  deliveries: [],
  mode: 'preview',
  state: 'succeeded',
  created_at: new Date(),
  artifacts: [file],
};
const table = {
  name: 'orders',
  columns: [{ name: 'key', type: 'integer' }],
  row_count: 150,
  rows: Array.from({ length: 101 }, () => ['large']),
};
const read = (signal = new AbortController().signal, onState = vi.fn()) =>
  readPreview(id, 'a', signal, onState);

it('опрашивает с учётом Retry-After и читает точные первые 100 строк без служебной таблицы', async () => {
  vi.useFakeTimers();
  const json = JSON.stringify({ tables: [{ ...table, name: '_Params' }, table] }).replaceAll(
    '"large"',
    '9223372036854775807',
  );
  const fetch = vi
    .fn<typeof globalThis.fetch>()
    .mockResolvedValueOnce(
      Response.json({ ...run, state: 'queued' }, { headers: { 'Retry-After': '4' } }),
    )
    .mockResolvedValueOnce(Response.json(run))
    .mockResolvedValueOnce(new Response(json, { headers: { 'Content-Type': 'application/json' } }));
  vi.stubGlobal('fetch', fetch);
  const onState = vi.fn();
  const result = read(undefined, onState);
  await vi.advanceTimersByTimeAsync(3999);
  expect(onState).toHaveBeenCalledWith('В очереди');
  expect(fetch).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(1);
  const { artifact, expires } = await result;
  expect(expires).toBe(Date.parse(file.expires_at));
  expect(artifact.tables).toHaveLength(1);
  expect(artifact.tables[0]?.row_count).toBe(150);
  expect(artifact.tables[0]?.rows).toHaveLength(100);
  expect(artifact.tables[0]?.rows[0]).toEqual(['9223372036854775807']);
  expect(fetch.mock.calls.map(([r]) => r)).toMatchObject(
    [path, path, file.download_url].map((url) => ({
      url: location.origin + url,
      method: 'GET',
      cache: 'no-store',
    })),
  );
});

it.each([
  { mode: 'test' },
  { artifacts: [{ ...file, export_node: 'b' }] },
  { artifacts: [{ ...file, download_url: 'https://example.com/' }] },
  { artifacts: [{ ...file, expires_at: '2000-01-01' }] },
])('останавливает чтение до скачивания при %o', async (patch) => {
  const fetch = vi.fn(async () => Response.json({ ...run, ...patch }));
  vi.stubGlobal('fetch', fetch);
  await expect(read()).rejects.toThrow();
  expect(fetch).toHaveBeenCalledTimes(1);
});

it.each([404, 410])('не повторяет запрос после %i', async (status) => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(Response.json(run))
    .mockResolvedValueOnce(Response.json({ error: 'result_expired' }, { status }));
  vi.stubGlobal('fetch', fetch);
  await expect(read()).rejects.toMatchObject({ status });
  expect(fetch).toHaveBeenCalledTimes(2);
});

it('после отмены наблюдения не скачивает результат', async () => {
  const controller = new AbortController();
  const fetch = vi.fn(async () => {
    controller.abort();
    return Response.json(run);
  });
  vi.stubGlobal('fetch', fetch);
  await expect(read(controller.signal)).rejects.toMatchObject({ name: 'AbortError' });
  expect(fetch).toHaveBeenCalledTimes(1);
});

it('отклоняет результат с неверной шириной строки', async () => {
  vi.stubGlobal(
    'fetch',
    vi
      .fn()
      .mockResolvedValueOnce(Response.json(run))
      .mockResolvedValueOnce(Response.json({ tables: [{ ...table, rows: [[]] }] })),
  );
  await expect(read()).rejects.toThrow(/предпросмотр/);
});

it('при result_not_ready возобновляет наблюдение без нового запуска', async () => {
  vi.useFakeTimers();
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(Response.json(run))
    .mockResolvedValueOnce(Response.json({ error: 'result_not_ready' }, { status: 409 }))
    .mockResolvedValueOnce(Response.json(run))
    .mockResolvedValueOnce(Response.json({ tables: [] }));
  vi.stubGlobal('fetch', fetch);
  const result = read();
  await vi.advanceTimersByTimeAsync(1000);
  await expect(result).resolves.toMatchObject({ artifact: { tables: [] } });
  expect(fetch).toHaveBeenCalledTimes(4);
});

it('передаёт только представление и сохраняет точные числа макета', async () => {
  const result = { html: '<main></main>', script_hashes: [] };
  const fetch = vi.fn(async (request: Request) => {
    expect(request.url).toBe(location.origin + path + '/preview/render');
    expect(request.method).toBe('POST');
    expect(request.cache).toBe('no-store');
    const text = await request.text();
    expect(text).toContain('9223372036854775807');
    expect(JSON.parse(text)).toEqual({
      node_id: 'a',
      title: 'Итоги',
      layout: { max: 1e2, min: Number('9223372036854775807') },
    });
    return Response.json({ ...result, blocks: [] });
  });
  vi.stubGlobal('fetch', fetch);
  const raw = '{"max":1e2,"min":9223372036854775807}';
  await expect(renderSample(id, 'a', raw, 'Итоги', new AbortController().signal)).resolves.toEqual({
    ...result,
    errors: new Map(),
  });
  expect(fetch).toHaveBeenCalledOnce();
});

it('отклоняет ответ с неоднозначным ID или неполной ошибкой блока', async () => {
  const block = { id: 'value', status: 'ok' };
  for (const blocks of [[block, block], [{ id: 'value', status: 'error' }]]) {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => Response.json({ html: '<main></main>', script_hashes: [], blocks })),
    );
    await expect(renderSample(id, 'a', '{}', '', new AbortController().signal)).rejects.toThrow(
      /предпросмотр/,
    );
  }
});
