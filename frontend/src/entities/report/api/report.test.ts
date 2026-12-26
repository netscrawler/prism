import { expect, it, vi } from 'vitest';
import { readReport, selectOutput } from './report';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const rights = (edit: boolean) => ({
  actions: { view: true, use: true, edit, manage: false },
  group_names: [],
  groups_partial: false,
});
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
  { full: false, body: { ...rights(false), id: '42', active: true, ...summary, outputs } },
  {
    full: true,
    body: {
      ...rights(true),
      id: '42',
      active: true,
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
  expect(report).toMatchObject({ ...summary, active: true, archived: false, outputs });
  expect(selectOutput(report.outputs)?.node_id).toBe('z');
  expect(selectOutput(report.outputs, 'a')?.node_id).toBe('a');
  expect(selectOutput(report.outputs, 'gone')).toBeUndefined();
  expect(selectOutput(report.outputs, 'pdf')).toBeUndefined();
  expect(selectOutput(report.outputs.slice(0, 1))?.node_id).toBe('pdf');
  expect(fetch).toHaveBeenCalledTimes(1);
});

it('по умолчанию DSL выключен, архив не теряется', async () => {
  vi.stubGlobal('fetch', async () =>
    Response.json({
      ...rights(true),
      id: '42',
      active: false,
      archived: true,
      dsl: { ...summary, nodes },
    }),
  );
  expect(await readReport('42', true, signal)).toMatchObject({ active: false, archived: true });
});

it('скрывает несовместимую проекцию и данные другой карточки', async () => {
  vi.stubGlobal('fetch', async () =>
    Response.json({
      ...rights(true),
      id: '42',
      active: false,
      archived: false,
      dsl: { ...summary, nodes },
    }),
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

it.each([true, false])(
  'не округляет параметры и не переносит источник в форму, полная проекция %s',
  async (full) => {
    const parameters = [
      {
        name: 'id',
        type: 'integer',
        default: 1,
        ...(full ? { options_from: { node: 'private' } } : { has_options: true }),
      },
    ];
    const data = full
      ? {
          ...rights(true),
          id: '42',
          active: false,
          archived: false,
          dsl: { ...summary, nodes, parameters },
        }
      : {
          ...rights(false),
          id: '42',
          active: true,
          ...summary,
          outputs,
          parameters,
          uses_period: true,
          period_presets: ['today'],
        };
    vi.stubGlobal(
      'fetch',
      async () =>
        new Response(JSON.stringify(data).replace('"default":1', '"default":9007199254740993')),
    );
    const result = await readReport('42', full, signal);
    expect(result.presets).toEqual(full ? ['today', 'yesterday', 'week', 'month'] : ['today']);
    expect(result.defaultPeriod).toBe('today');
    expect(result.parameters).toEqual([
      {
        name: 'id',
        type: 'integer',
        default: '9007199254740993',
        required: false,
        has_options: true,
      },
    ]);
  },
);
it('скрывает текст повреждённого ответа', async () => {
  vi.stubGlobal('fetch', async () => new Response('private'));
  await expect(readReport('42', true, signal)).rejects.toThrow(
    'Не удалось прочитать описание отчёта.',
  );
});

it.each([
  [false, true, 1, 1],
  [false, true, 1440, 1440],
  [false, false, undefined, undefined],
  [true, true, undefined, 10],
  [true, true, 37, 37],
  [true, false, 37, undefined],
  [true, undefined, undefined, undefined],
  [true, undefined, 37, undefined],
] as const)(
  'читает live для full=%s, enabled=%s и TTL=%s',
  async (full, enabled, cache_ttl_minutes, ttl) => {
    const data = full
      ? {
          archived: false,
          dsl: { ...summary, active: true, nodes, live: { enabled, cache_ttl_minutes } },
        }
      : { ...summary, outputs, live_enabled: enabled, cache_ttl_minutes };
    vi.stubGlobal('fetch', async () =>
      Response.json({ ...rights(full), id: '42', active: true, ...data }),
    );
    expect((await readReport('42', full, signal)).liveTtl).toBe(ttl);
  },
);

it.each([undefined, 0, 1.1, 1441, true])(
  'отклоняет ошибочный TTL viewer %s',
  async (cache_ttl_minutes) => {
    vi.stubGlobal('fetch', async () =>
      Response.json({
        ...rights(false),
        id: '42',
        active: true,
        ...summary,
        outputs,
        live_enabled: true,
        cache_ttl_minutes,
      }),
    );
    await expect(readReport('42', false, signal)).rejects.toThrow(
      'Не удалось прочитать описание отчёта.',
    );
  },
);

it.each([undefined, null, 'false', 1])(
  'отклоняет неподтверждённую активность %s',
  async (active) => {
    vi.stubGlobal('fetch', async () =>
      Response.json({ ...rights(false), id: '42', ...summary, outputs, active }),
    );
    await expect(readReport('42', false, signal)).rejects.toThrow();
  },
);

it('не подменяет активность зрителя фактом видимости', async () => {
  vi.stubGlobal('fetch', async () =>
    Response.json({ ...rights(false), id: '42', ...summary, outputs, active: false }),
  );
  expect((await readReport('42', false, signal)).active).toBe(false);
});

it('отклоняет расхождение активности с рабочим DSL', async () => {
  vi.stubGlobal('fetch', async () =>
    Response.json({
      ...rights(true),
      id: '42',
      active: false,
      archived: false,
      dsl: { ...summary, active: true, nodes },
    }),
  );
  await expect(readReport('42', true, signal)).rejects.toThrow();
});
