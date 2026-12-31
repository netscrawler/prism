import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { createExecution } from './session';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const id = '00000000-0000-4000-8000-000000000001';
const source = { kind: 'postgres', connection: 'db', schema: 'public', table: 'events' } as const;
const raw =
  '{"name":"result","columns":[{"name":"id","type":"BIGINT"}],"rows":[[9007199254740993],[null]]}';
const missing = () => Response.json({}, { status: 404 });

beforeEach(() => {
  const storage = new Map<string, string>();
  vi.stubGlobal('localStorage', {
    getItem: storage.get.bind(storage),
    setItem: storage.set.bind(storage),
    removeItem: storage.delete.bind(storage),
  });
});

afterEach(() => vi.restoreAllMocks());

it('возвращается в личную сессию без повторного чтения или создания, сохраняя только ID', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }, { status: 201 }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(Response.json({ id }));
  const first = createExecution('a', vi.fn());
  const leave = first.start();
  await first.run('tab1', source);
  expect(first.getState().results.get('tab1')?.[0]).toMatchObject({
    raw,
    data: { rows: [['9007199254740993'], [null]] },
  });
  expect(localStorage.getItem('prism.exploration.a')).toBe(id);
  leave();
  const other = createExecution('b', vi.fn());
  other.start();
  expect(other.getState().active).toBe(false);
  const returned = createExecution('a', vi.fn());
  returned.start();
  await vi.waitFor(() => expect(returned.getState().busy).toBe(false));
  expect(returned.getState().active).toBe(true);
  expect(returned.getState().results.size).toBe(0);
  expect(fetch.mock.calls.map(([r]) => new URL((r as Request).url).pathname)).toEqual([
    '/api/v1/exploration-sessions',
    '/api/v1/exploration-sessions/' + id + '/execute',
    '/api/v1/exploration-sessions/' + id + '/resume',
  ]);
});

it('отличает недоступный источник от истёкшей сессии и очищает все вкладки только после подтверждения', async () => {
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(missing())
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(Response.json({}, { status: 503 }))
    .mockResolvedValueOnce(missing())
    .mockResolvedValueOnce(missing());
  const model = createExecution('a', vi.fn());
  await model.run('t1', source);
  await model.run('t2', source);
  expect(model.getState().results.get('t2')?.[0]?.error).toBeTruthy();
  await model.end();
  expect(model.getState().message).toContain('Не удалось завершить');
  expect(model.getState().results.get('t1')?.[0]?.raw).toEqual(raw);
  await model.run('t2', source);
  expect(model.getState().results.size).toBe(0);
  expect(model.getState().active).toBe(false);
  expect(model.getState().message).toContain('истекла');
});

it('игнорирует запоздалое чтение после смены источника и завершения сессии', async () => {
  let finish!: (response: Response) => void;
  const late = new Promise<Response>((resolve) => {
    finish = resolve;
  });
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockReturnValueOnce(late)
    .mockResolvedValueOnce(new Response(null, { status: 204 }));
  const model = createExecution('a', vi.fn());
  await model.run('t1', source);
  const reading = model.run('t2', source);
  await vi.waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
  model.clear('t2');
  expect(model.getState().results.size).toBe(1);
  await model.end();
  finish(new Response(raw));
  await reading;
  expect(model.getState().results.size).toBe(0);
  expect(model.getState().active).toBe(false);
  expect(localStorage.getItem('prism.exploration.a')).toBeFalsy();
});

const first = { kind: 'postgres', connection: 'db', sql: 'select 1' } as const;
const next = { kind: 'duckdb', sql: 'select * from input', previous: true } as const;

it('привязывает input к таблице текущего запуска и не меняет исходный шаг', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(Response.json({ id }));
  const model = createExecution('a', vi.fn());
  for (const name of ['one', 'two"quoted']) {
    fetch.mockResolvedValueOnce(Response.json({ name })).mockResolvedValueOnce(new Response(raw));
    await model.run('t1', [first, next]);
    expect(
      model
        .getState()
        .results.get('t1')
        ?.map((result) => result.steps),
    ).toEqual([[first], [first, next]]);
    const request = fetch.mock.calls.at(-1)![0] as Request;
    expect(await request.json()).toEqual({
      kind: 'duckdb',
      sql:
        'WITH input AS (SELECT * FROM "' +
        name.replaceAll('"', '""') +
        '")\nSELECT * FROM (\nselect * from input\n) AS output',
    });
  }
});

it('не берёт input из предыдущего запуска при отсутствии входа', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw));
  const model = createExecution('a', vi.fn());
  await model.run('t1', [first]);
  await model.run('t1', [next]);
  expect(model.getState().results.get('t1')?.[0]?.error).toContain('предыдущего шага');
  expect(fetch).toHaveBeenCalledTimes(2);
});

it('останавливает серию, сохраняет первый результат и отбрасывает запоздалый ответ', async () => {
  let finish!: (response: Response) => void;
  const late = new Promise<Response>((resolve) => {
    finish = resolve;
  });
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockReturnValueOnce(late);
  const model = createExecution('a', vi.fn());
  const series = model.run('t1', [first, next, next]);
  await vi.waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
  model.cancel('t1');
  finish(new Response(raw));
  await series;
  const results = model.getState().results.get('t1');
  expect(results?.[0]?.raw).toBe(raw);
  expect(results?.[1]?.error).toMatch(/отмен/);
  expect(fetch).toHaveBeenCalledTimes(3);
  expect(model.getState().tables).toEqual([
    { name: 'result', columns: [{ name: 'id', type: 'BIGINT' }] },
  ]);
});

it('не отправляет следующие операторы после ошибки', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(Response.json({}, { status: 400 }));
  const model = createExecution('a', vi.fn());
  await model.run('t1', [first, next, next]);
  const results = model.getState().results.get('t1');
  expect(results?.[0]?.raw).toBe(raw);
  expect(results?.[1]?.error).toBeTruthy();
  expect(fetch).toHaveBeenCalledTimes(3);
});

it('обновляет историю после чтения и после ошибки серии SQL', async () => {
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(Response.json({}, { status: 400 }));
  const reset = vi.fn();
  const model = createExecution('a', vi.fn(), reset);
  await model.run('t1', source);
  expect(reset).toHaveBeenCalledWith('history');
  await model.run('t2', [{ kind: 'duckdb', sql: 'select nope' }]);
  expect(reset.mock.calls).toEqual([['history'], ['history']]);
});

it('не запускает набор с чувствительным параметром до повторного ввода', async () => {
  const fetch = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
    Response.json({
      version: 2,
      tables: ['t'],
      parameters: [{ name: 'access_token', type: 'string' }],
    }),
  );
  const model = createExecution('a', vi.fn());
  await model.run(
    't1',
    { kind: 'dataset', dataset_id: id, version: 2, table: 't' },
    { repeat: true },
  );
  expect(model.getState().results.get('t1')?.[0]?.error).toContain('повторно');
  expect(fetch).toHaveBeenCalledTimes(1);
});

it('различает истёкший результат запуска и недоступную таблицу без выдачи старых строк', async () => {
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(Response.json({ error: 'result_expired' }, { status: 410 }))
    .mockResolvedValueOnce(missing())
    .mockResolvedValueOnce(Response.json({ id }));
  const input = { kind: 'run' as const, run_id: id, artifact_id: id, table: 't' };
  const model = createExecution('a', vi.fn());
  await model.run('t1', input);
  expect(model.getState().results.get('t1')?.[0]?.raw).toBe(raw);
  await model.run('t1', input);
  model.unavailable('run', id);
  const expired = model.getState().results.get('t1')?.[0];
  expect(expired?.error).toContain('истёк');
  expect(expired?.raw).toBeUndefined();
  await model.run('t1', input);
  expect(model.getState().results.get('t1')?.[0]?.error).toContain('недоступен');
  expect(model.getState().active).toBe(true);
});

it.each([403, 404, 410])(
  'отказ %i при повторе очищает тот же запуск и производные результаты, сохраняя другие источники',
  async (status) => {
    const request = { kind: 'run' as const, run_id: id, artifact_id: id, table: 't' };
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(Response.json({ id }))
      .mockResolvedValueOnce(new Response(raw))
      .mockResolvedValueOnce(new Response(raw))
      .mockResolvedValueOnce(new Response(raw))
      .mockResolvedValueOnce(new Response(raw))
      .mockResolvedValueOnce(Response.json({}, { status }))
      .mockResolvedValueOnce(Response.json({ id }));
    const model = createExecution('a', vi.fn());
    await model.run('other', { ...request, run_id: 'other' });
    await model.run('independent', [{ kind: 'duckdb', sql: 'select 1' }]);
    await model.run('first', request);
    await model.run('derived', [{ kind: 'duckdb', sql: 'select * from result' }]);
    await model.run('repeat', request, { repeat: true });
    const { results } = model.getState();
    expect(results.has('first')).toBe(false);
    expect(results.has('derived')).toBe(false);
    expect(results.get('repeat')?.[0]?.error).toBeTruthy();
    expect(results.get('other')?.[0]?.raw).toBe(raw);
    expect(results.get('independent')?.[0]?.raw).toBe(raw);
  },
);

it('отказ при загрузке параметров повтора убирает результаты набора и отбрасывает запоздалый ответ', async () => {
  const request = { kind: 'dataset' as const, dataset_id: id, version: 3, table: 't' };
  let finish!: (response: Response) => void;
  const late = new Promise<Response>((resolve) => {
    finish = resolve;
  });
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(new Response(raw))
    .mockReturnValueOnce(late)
    .mockResolvedValueOnce(missing());
  const reset = vi.fn();
  const model = createExecution('a', vi.fn(), reset);
  await model.run('first', request);
  await model.run('other', { ...request, dataset_id: 'other' });
  const pending = model.run('late', request);
  await vi.waitFor(() => expect(fetch).toHaveBeenCalledTimes(4));
  await model.run('repeat', request, { repeat: true });
  finish(new Response(raw));
  await pending;
  expect(reset).toHaveBeenCalledWith('catalog');
  const { results, tables } = model.getState();
  expect(tables).toEqual([]);
  expect(results.has('first')).toBe(false);
  expect(results.has('late')).toBe(false);
  expect(results.get('repeat')?.[0]?.error).toContain('недоступен');
  expect(results.get('other')?.[0]?.raw).toBe(raw);
});

it('отказ локальному SQL очищает входы и предыдущие результаты серии', async () => {
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(missing())
    .mockResolvedValueOnce(Response.json({ id }));
  const model = createExecution('a', vi.fn());
  await model.run('source', { kind: 'dataset', dataset_id: id, version: 1, table: 't' });
  await model.run('sql', [{ kind: 'duckdb', sql: 'select * from result' }, next, next]);
  const { results } = model.getState();
  expect(results.has('source')).toBe(false);
  expect(results.get('sql')).toHaveLength(1);
  expect(results.get('sql')?.[0]?.error).toContain('недоступен');
});

it('после отзыва просмотра панели убирает её результаты и производную таблицу', async () => {
  const input = {
    kind: 'dashboard' as const,
    dashboard_id: id,
    version: 2,
    panel_id: 'sales',
    filters: {},
  };
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(missing());
  const model = createExecution('a', vi.fn());
  await model.run('first', input);
  await model.run('derived', [{ kind: 'duckdb', sql: 'select * from result' }]);
  await model.run('repeat', input, { repeat: true });
  const { results } = model.getState();
  expect([...results.keys()]).toEqual(['repeat']);
  expect(results.get('repeat')?.[0]?.error).toContain('недоступен');
});

it('не повторяет панель без повторного ввода чувствительного фильтра', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ version: 1, filters: [{ id: 'secret' }] }));
  const model = createExecution('a', vi.fn());
  await model.run(
    'repeat',
    { kind: 'dashboard', dashboard_id: id, version: 1, panel_id: 'sales', filters: {} },
    { repeat: true },
  );
  expect(fetch).toHaveBeenCalledTimes(1);
  expect(model.getState().results.get('repeat')?.[0]?.error).toContain('фильтры');
});

it('после возобновления сессии отзыв панели убирает результаты SQL с неизвестными зависимостями', async () => {
  localStorage.setItem('prism.exploration.a', id);
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw));
  const model = createExecution('a', vi.fn());
  model.start();
  await vi.waitFor(() => expect(model.getState().busy).toBe(false));
  await model.run('derived', [{ kind: 'duckdb', sql: 'select * from result' }]);
  expect(model.getState().results.get('derived')?.[0]?.raw).toBe(raw);
  model.unavailable('dashboard', id);
  expect(model.getState().results.size).toBe(0);
});

it('при отказе в повторе Jira убирает исходную и производную таблицы', async () => {
  const input = { kind: 'jira' as const, connection: 'tracker', table: 'project = DEV' };
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(missing())
    .mockResolvedValueOnce(Response.json({ id }));
  const model = createExecution('a', vi.fn());
  await model.run('first', input);
  await model.run('derived', [{ kind: 'duckdb', sql: 'select * from result' }]);
  await model.run('repeat', input, { repeat: true });
  expect([...model.getState().results.keys()]).toEqual(['repeat']);
  expect(model.getState().results.get('repeat')?.[0]?.error).toContain('недоступен');
});

it('для повторов и всей цепочки SQL использует открытое исследование вместо ID из истории', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }, { status: 201 }))
    .mockImplementation(async () => new Response(raw));
  const session = createExecution('a', vi.fn());
  session.setExploration(id);
  await session.run('tab1', { ...source, exploration_id: 'old' }, { repeat: true });
  await session.run('tab1', [
    { kind: 'duckdb', sql: 'select 1' },
    { kind: 'duckdb', sql: 'select 2' },
  ]);
  expect(fetch).toHaveBeenCalledTimes(4);
  for (const [req] of fetch.mock.calls.slice(1))
    expect(await (req as Request).json()).toMatchObject({ exploration_id: id });
});

it('не оставляет чувствительные значения в цепочке и отделяет независимый запрос', async () => {
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockImplementation(async () => new Response(raw));
  const model = createExecution('a', vi.fn());
  await model.run('t1', [
    { ...first, sql: 'select @token', params: { token: 'private' } },
    next,
    first,
  ]);
  expect(
    model
      .getState()
      .results.get('t1')
      ?.map((result) => result.steps),
  ).toEqual([undefined, undefined, [first]]);
});

it('передаёт имена полей каждого шага при дубликатах и замене параметров', async () => {
  const response = (...names: string[]) =>
    Response.json({
      name: 'tmp',
      columns: names.map((name) => ({ name, type: 'integer' })),
      rows: [],
    });
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(response('n', 'n_2'))
    .mockResolvedValueOnce(response('$region'));
  const model = createExecution('a', vi.fn());
  await model.run('t1', [
    { ...first, sql: 'select 1 as n, 2 as n' },
    { ...next, sql: 'select $region from input', params: { region: '2' } },
  ]);
  expect(model.getState().results.get('t1')?.[1]?.steps).toMatchObject([
    { aliases: ['n', 'n_2'] },
    { aliases: ['$region'] },
  ]);
});

it('отказ экспорта закрывает сессию для просмотра и отменяет запоздалое чтение', async () => {
  const request = { kind: 'dataset' as const, dataset_id: id, version: 3, table: 't' };
  let finish!: (response: Response) => void;
  const late = new Promise<Response>((resolve) => {
    finish = resolve;
  });
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(new Response(raw))
    .mockReturnValueOnce(late)
    .mockResolvedValueOnce(missing());
  const model = createExecution('a', vi.fn());
  model.setExploration(id);
  await model.run('first', request);
  await model.run('derived', [{ kind: 'duckdb', sql: 'select * from result' }]);
  const pending = model.run('late', request);
  await vi.waitFor(() => expect(fetch).toHaveBeenCalledTimes(4));
  expect(await model.checkExport(new AbortController().signal)).toBe(false);
  finish(new Response(raw));
  await pending;
  expect(model.getState().results.size).toBe(0);
  expect(model.getState().tables).toEqual([]);
  expect(model.getState().message).toContain('Не удалось подтвердить доступ');
});

it('при отказе PostgreSQL убирает SQL и зависимый результат даже в другой вкладке', async () => {
  vi.spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(missing())
    .mockResolvedValueOnce(Response.json({ id }));
  const model = createExecution('a', vi.fn());
  await model.run('source', [first]);
  await model.run('derived', [{ ...next, previous: false }]);
  await model.run('other', [first]);
  expect([...model.getState().results.keys()]).toEqual(['other']);
});

it('привязывает живые вкладки к созданному исследованию для выгрузки и следующих чтений', async () => {
  const fetch = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw))
    .mockResolvedValueOnce(Response.json({ id }))
    .mockResolvedValueOnce(new Response(raw));
  const model = createExecution('a', vi.fn());
  await model.run('first', source);
  const original = model.getState().results.get('first')![0]!.data;
  model.setExploration('new');
  expect(await model.checkExport(new AbortController().signal)).toBe(true);
  await model.run('second', source);
  expect(model.getState().results.get('first')![0]!.data).toBe(original);
  const requests = fetch.mock.calls.map(([r]) => r as Request);
  expect(new URL(requests[2]!.url).searchParams.get('exploration_id')).toBe('new');
  expect(await requests[3]!.json()).toMatchObject({ exploration_id: 'new' });
});
