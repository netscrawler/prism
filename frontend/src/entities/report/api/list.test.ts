import { expect, it, vi } from 'vitest';
import { readCatalog } from './list';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const row = {
  actions: { view: true, use: true, edit: false, manage: false },
  group_names: [],
  groups_partial: false,
  id: '42',
  name: 'sales',
  title: 'Продажи',
};
const full = {
  ...row,
  active: true,
  archived: false,
  all: true,
  groups: [],
  updated_at: '2026-12-19T10:00:00Z',
  last_run_status: null,
};
const signal = new AbortController().signal;

it('применяет фильтры и смещение на сервере и сохраняет total', async () => {
  const items = [full];
  const fetch = vi.fn<(request: Request) => Promise<Response>>(async () =>
    Response.json({ total: 51, items }),
  );
  vi.stubGlobal('fetch', fetch);
  const query = {
    q: 'Продажи',
    active: true,
    archived: false,
    group_id: ['52889678-db45-4eda-b892-3d3cc08a85ef', '52889678-db45-4eda-b892-3d3cc08a85ea'],
    offset: 50,
  };
  await expect(readCatalog(query, true, signal)).resolves.toEqual({ items, total: 51 });
  const url = new URL(fetch.mock.calls[0]![0].url);
  expect(url.searchParams.getAll('group_id')).toEqual(query.group_id);
  expect(Object.fromEntries(url.searchParams)).toEqual({
    ...query,
    group_id: query.group_id[1],
    offset: '50',
    active: 'true',
    archived: 'false',
    limit: '50',
  });
});

it('не отдаёт зрителю расширенные данные или архив', async () => {
  const viewer = { ...row, active: true, uses_period: true };
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(Response.json({ items: [{ ...viewer, ...full }], total: 1 }))
    .mockResolvedValueOnce(Response.json({ items: [full], total: 1 }));
  vi.stubGlobal('fetch', fetch);
  await expect(readCatalog({}, false, signal)).resolves.toEqual({ items: [viewer], total: 1 });
  await expect(readCatalog({}, false, signal)).rejects.toThrow();
  await expect(readCatalog({ archived: true }, false, signal)).rejects.toThrow();
  expect(fetch).toHaveBeenCalledTimes(2);
});

it('передаёт отмену и возвращает безопасную ошибку запроса', async () => {
  const controller = new AbortController();
  vi.stubGlobal('fetch', async (request: Request) => {
    controller.abort();
    expect(request.signal.aborted).toBe(true);
    return Response.json({ message: 'секрет', request_id: 'req' }, { status: 403 });
  });
  await expect(readCatalog({}, false, controller.signal)).rejects.toMatchObject({
    status: 403,
    requestId: 'req',
    message: 'Недостаточно прав для этого действия.',
  });
});

it('для каталога показывает одну подсказку о паузе', async () => {
  vi.stubGlobal('fetch', async () =>
    Response.json({}, { status: 429, headers: { 'Retry-After': '5' } }),
  );
  await expect(readCatalog({}, false, signal)).rejects.toThrow(
    'Слишком много запросов. Повторите через 5 с.',
  );
});

it('требует активность в сокращённом ответе', async () => {
  vi.stubGlobal('fetch', async () =>
    Response.json({ items: [{ ...row, uses_period: true }], total: 1 }),
  );
  await expect(readCatalog({}, false, signal)).rejects.toThrow();
});
