import { expect, it, vi } from 'vitest';
import { readReport, selectOutput } from './report';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const summary = { name: 'sales', title: 'Продажи' };
const outputs = ['pdf', 'z', 'a'].map((node_id) => ({
  node_id,
  title: summary.title,
  formats: [node_id === 'pdf' ? 'pdf' : 'html'],
  dashboard: node_id !== 'pdf',
}));
const nodes = outputs.map(({ node_id, formats }) => ({
  id: node_id,
  component: 'snk.report',
  properties: { formats },
}));
const signal = new AbortController().signal;

it.each([
  { full: false, body: { id: '42', ...summary, outputs } },
  {
    full: true,
    body: {
      id: '42',
      archived: false,
      dsl: {
        ...summary,
        active: true,
        nodes: [{ component: 'xf.sql', properties: { sql: 'private' } }, ...nodes],
      },
    },
  },
])('читает только сведения о выходах, полная проекция $full', async ({ full, body }) => {
  const fetch = vi.fn(async (request: Request) => {
    expect(request.url).toBe('https://cabinet.test/api/v1/reports/42');
    expect(request.method).toBe('GET');
    return Response.json(body);
  });
  vi.stubGlobal('fetch', fetch);
  const report = await readReport('42', full, signal);
  expect(report).toEqual({ ...summary, active: true, archived: false, outputs });
  expect(selectOutput(report.outputs)?.node_id).toBe('z');
  expect(selectOutput(report.outputs, 'a')?.node_id).toBe('a');
  expect(selectOutput(report.outputs, 'gone')).toBeUndefined();
  expect(selectOutput(report.outputs, 'pdf')).toBeUndefined();
  expect(selectOutput(report.outputs.slice(0, 1))?.node_id).toBe('pdf');
  expect(fetch).toHaveBeenCalledTimes(1);
});

it('по умолчанию DSL выключен, архив не теряется', async () => {
  vi.stubGlobal('fetch', async () =>
    Response.json({ id: '42', archived: true, dsl: { ...summary, nodes } }),
  );
  expect(await readReport('42', true, signal)).toMatchObject({ active: false, archived: true });
});

it('скрывает несовместимую проекцию и данные другой карточки', async () => {
  vi.stubGlobal('fetch', async () =>
    Response.json({ id: '42', archived: false, dsl: { ...summary, nodes } }),
  );
  await expect(readReport('42', false, signal)).rejects.toThrow();
  await expect(readReport('43', true, signal)).rejects.toThrow();
});

it('передаёт отмену и не показывает скрытый заголовок из ошибки', async () => {
  const controller = new AbortController();
  vi.stubGlobal('fetch', async (request: Request) => {
    controller.abort();
    expect(request.signal.aborted).toBe(true);
    return Response.json({ message: 'private', request_id: 'r1' }, { status: 404 });
  });
  await expect(readReport('42', false, controller.signal)).rejects.toMatchObject({
    message: 'Объект недоступен.',
    requestId: 'r1',
  });
});

it('отображает паузу 429 по Retry-After', async () => {
  vi.stubGlobal('fetch', async () =>
    Response.json({ error: 'rate_limited' }, { status: 429, headers: { 'Retry-After': '5' } }),
  );
  await expect(readReport('42', false, signal)).rejects.toThrow('Повторите через 5 с.');
});
