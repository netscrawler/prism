import { afterEach, expect, it, vi } from 'vitest';
import { readImpact, removeGroup } from './card';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));
afterEach(() => vi.restoreAllMocks());

const impact = { name: 'Север', member_count: 0, assignments: [], blocked: false };
const signal = new AbortController().signal;

it('передаёт ETag показанных последствий без изменения', async () => {
  const etag = '"group-removal:42:8716142471029867777"';
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json(impact, { headers: { ETag: etag } }))
    .mockResolvedValueOnce(new Response(null, { status: 204 }));
  await removeGroup(await readImpact('42', signal));
  const requests = fetch.mock.calls.map(([r]) => r as Request);
  expect(
    requests.map((r) => [r.method, new URL(r.url).pathname, r.headers.get('If-Match')]),
  ).toEqual([
    ['GET', '/api/v1/groups/42/removal-impact', null],
    ['DELETE', '/api/v1/groups/42', etag],
  ]);
});

it('не даёт подтвердить удаление без версии снимка', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(Response.json(impact));
  await expect(readImpact('42', signal)).rejects.toThrow(
    'Не удалось проверить последствия удаления.',
  );
});

it('не принимает неполную оценку доступа к отчёту за отсутствие потерь', async () => {
  const assignments = [{ kind: 'report', name: 'ReviewDraft', retained: ['anna'] }];
  vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
    Response.json({ ...impact, assignments }, { headers: { ETag: '"v1"' } }),
  );
  await expect(readImpact('42', signal)).rejects.toThrow(
    'Не удалось проверить последствия удаления.',
  );
});
