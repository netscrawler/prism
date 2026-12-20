import { afterEach, expect, it, vi } from 'vitest';
import { findSecret } from './secrets';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
afterEach(() => vi.restoreAllMocks());

it('проверяет точное имя на следующих страницах после неизвестного результата создания', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ items: [{ name: 'key1' }], total: 2 }))
    .mockResolvedValueOnce(Response.json({ items: [{ name: 'key' }], total: 2 }));
  const signal = new AbortController().signal;
  await expect(findSecret('key', signal)).resolves.toEqual({ name: 'key' });
  expect(
    fetch.mock.calls.map(([r]) => new URL((r as Request).url).searchParams.get('offset')),
  ).toEqual(['0', '1']);
});
