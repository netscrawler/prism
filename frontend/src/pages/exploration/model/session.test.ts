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
  const series = model.run(
    't1',
    [1, 2, 3].map((n) => ({ kind: 'duckdb', sql: 'select ' + n })),
  );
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
  await model.run(
    't1',
    [1, 2, 3].map((n) => ({ kind: 'duckdb', sql: 'select ' + n })),
  );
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
