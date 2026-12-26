import { afterEach, beforeEach, expect, expectTypeOf, it, vi } from 'vitest';
import {
  apiError,
  getComponents,
  getMe,
  getOpenApi,
  getParameterOptions,
  getPublicReport,
  getReport,
  getRunArtifact,
  listReports,
  login,
  logout,
  pageParams,
  saveReport,
  setCsrfProvider,
  type GetPublicReportResponse,
  type GetPublicReportResponses,
} from './index';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const network = vi.fn<(request: Request) => Promise<Response>>();
const options = { path: { id: 'report', name: 'city' } };

beforeEach(() => {
  vi.stubGlobal('fetch', network.mockReset());
  network.mockImplementation(async () => Response.json({}));
});

afterEach(() => {
  setCsrfProvider(() => null);
});

it('использует cookie и актуальный CSRF только для нужных операций', async () => {
  let token: string | null = 'first';
  setCsrfProvider(() => token);
  const headers = { Authorization: 'Bearer personal', 'X-CSRF-Token': 'stale' };
  await login({ body: { login: 'user', password: 'pass' }, headers });
  await getMe({ headers });
  await getParameterOptions({ ...options, headers });
  token = 'second';
  await logout({ headers });
  token = null;
  await logout({ headers });

  const requests = network.mock.calls.map(([request]) => request);
  expect(requests.map((request) => request.headers.get('X-CSRF-Token'))).toEqual([
    null,
    null,
    'first',
    'second',
    null,
  ]);
  expect(requests[1]?.url).toBe('https://cabinet.test/api/v1/auth/me');
  for (const request of requests) {
    expect(request.credentials).toBe('same-origin');
    expect(request.redirect).toBe('error');
    expect(request.headers.has('Authorization')).toBe(false);
  }
});

it('выбирает CSRF по фактической операции независимо от security в настройках SDK', async () => {
  setCsrfProvider(() => 'current');
  const security = [{ type: 'apiKey', name: 'X-CSRF-Token' }] as const;
  await login({ body: { login: 'user', password: 'pass' }, security });
  await getMe({ security });
  await getParameterOptions({ ...options, security: [] });
  await logout({ security: [] });
  expect(network.mock.calls.map(([r]) => r.headers.get('X-CSRF-Token'))).toEqual([
    null,
    null,
    'current',
    'current',
  ]);
});

it('отклоняет чужой origin, выход из API и разрешение редиректов до отправки', async () => {
  for (const baseUrl of ['https://outside.test', 'https://cabinet.test/outside']) {
    expect((await getMe({ baseUrl })).error).toBeDefined();
  }
  const override = { baseUrl: location.origin, url: '/api/v1/../../outside' };
  const outside = await getMe(override);
  expect(outside.request?.url).toBe('https://cabinet.test/outside');
  expect(outside.error).toBeDefined();
  expect((await logout({ redirect: 'follow' })).error).toBeDefined();
  expect(network).not.toHaveBeenCalled();
});

it('читает саму спецификацию как текст YAML', async () => {
  network.mockResolvedValueOnce(
    new Response('openapi: 3.1.0', {
      headers: { 'Content-Type': 'application/yaml' },
    }),
  );
  expect((await getOpenApi()).data).toBe('openapi: 3.1.0');
});

it('различает HTML и файл публичного отчёта в результатах и типах SDK', async () => {
  const path = { token: 'a'.repeat(43) };
  network.mockResolvedValueOnce(
    new Response('<p>HTML</p>', {
      headers: { 'Content-Type': 'text/html; charset=utf-8', 'Content-Disposition': 'inline' },
    }),
  );
  const html = await getPublicReport({ path });
  expectTypeOf(html.data).toEqualTypeOf<string | Blob | undefined>();
  expectTypeOf<GetPublicReportResponse>().toEqualTypeOf<string | Blob>();
  expectTypeOf<GetPublicReportResponses[200]>().toEqualTypeOf<string | Blob>();
  expect(html.data).toBe('<p>HTML</p>');
  for (const type of ['application/octet-stream', 'text/csv', 'text/html']) {
    network.mockResolvedValueOnce(
      new Response('file', {
        headers: { 'Content-Type': type, 'Content-Disposition': 'attachment; filename=report' },
      }),
    );
    const file = await getPublicReport({ path, throwOnError: true });
    expectTypeOf(file.data).toEqualTypeOf<string | Blob>();
    expect(file.data).toBeInstanceOf(Blob);
  }
});

const path = { id: 'report' };
const etag = '"report:report:7"';

it('читает текст без потери чисел и отправляет снимок с исходным If-Match', async () => {
  const snapshot = String.raw`{"dsl":{"schema_version":2, "value":1e200000,"label":"\u0000"}}`;
  network.mockResolvedValueOnce(
    new Response(snapshot, {
      headers: { 'Content-Type': 'application/json', ETag: etag, 'X-Request-ID': 'read' },
    }),
  );
  const controller = new AbortController();
  const report = await getReport({ path, parseAs: 'stream', signal: controller.signal });
  expect(await report.response?.text()).toBe(snapshot);
  expect(report.response?.status).toBe(200);
  expect(report.response?.headers.get('X-Request-ID')).toBe('read');
  controller.abort();
  expect(network.mock.calls[0]?.[0].signal.aborted).toBe(true);

  network.mockResolvedValueOnce(
    Response.json(
      { error: 'version_conflict' },
      {
        status: 409,
        headers: { ETag: '"report:report:8"', 'X-Request-ID': 'write' },
      },
    ),
  );
  const saved = await saveReport({
    path,
    headers: { 'If-Match': report.response!.headers.get('ETag')! },
    body: { dsl: { schema_version: 2 } },
    bodySerializer: () => snapshot,
  });
  const put = network.mock.calls[1]![0];
  expect(put.headers.get('If-Match')).toBe(etag);
  expect(put.headers.get('Content-Type')).toBe('application/json');
  expect(await put.text()).toBe(snapshot);
  expect(saved.error?.error).toBe('version_conflict');
  expect(saved.response?.status).toBe(409);
  expect(saved.response?.headers.get('ETag')).toBe('"report:report:8"');
  expect(saved.response?.headers.get('X-Request-ID')).toBe('write');
});

it('принимает 204, файлы разных форматов и JSON ошибки скачивания', async () => {
  network.mockResolvedValueOnce(new Response(null, { status: 204 }));
  const result = await logout();
  expect(result.response?.status).toBe(204);
  expect(result.error).toBeUndefined();

  const file = { path: { id: 'run', artifact_id: 'artifact' } };
  for (const type of ['application/octet-stream', 'text/csv']) {
    network.mockResolvedValueOnce(new Response('a,b', { headers: { 'Content-Type': type } }));
    const { data } = await getRunArtifact(file);
    expect(data).toBeInstanceOf(Blob);
    expect(await data?.text()).toBe('a,b');
  }
  network.mockResolvedValueOnce(Response.json({ error: 'result_expired' }, { status: 410 }));
  const failure = await getRunArtifact(file);
  expect(failure.response?.status).toBe(410);
  expect(failure.error?.error).toBe('result_expired');
});

it.each([
  [401, 'unauthorized', 'войдите'],
  [403, 'csrf_failed', 'профиль'],
  [403, 'password_change_required', 'пароль'],
  [403, 'permission_denied', 'прав'],
  [404, 'not_found', 'недоступен'],
  [409, 'version_conflict', 'сравните'],
  [409, 'result_not_ready', 'ожидание'],
  [410, 'result_expired', 'истёк'],
  [410, 'result_unavailable', 'недоступен'],
  [413, 'body_too_large', 'размер'],
  [428, 'if_match_required', 'заново'],
  [429, 'rate_limited', 'позже'],
  [503, 'internal', 'состояние'],
  [409, 'new_code', 'выполнить'],
] as const)('объясняет %i %s без данных запроса', async (status, error, expected) => {
  network.mockResolvedValueOnce(
    Response.json(
      { error, message: 'SECRET', code: 200 },
      {
        status,
        headers: { 'X-Request-ID': 'request', 'Retry-After': '5' },
      },
    ),
  );
  const detail = apiError(await getMe());
  expect(detail).toMatchObject({ status, error, requestId: 'request', retryAfter: '5' });
  expect(detail.message.toLowerCase()).toContain(expected);
  expect(detail.message).not.toContain('SECRET');
});

it.each([400, 422])('сохраняет сводку полей %i в порядке ответа', async (status) => {
  const fields = [
    { field: 'name', code: 'missing' },
    { field: 'name', code: 'empty' },
    { path: '/nodes/0', field: 'node', code: 'invalid', message: 'Узел недоступен.' },
    { path: '', code: 'invalid', message: 'Проверьте документ.' },
  ];
  network.mockResolvedValueOnce(
    Response.json(
      {
        error: 'validation_failed',
        fields,
        truncated: true,
        request_id: 'validation',
      },
      { status },
    ),
  );
  expect(apiError(await getMe())).toMatchObject({
    fields: [
      { field: 'name', code: 'missing' },
      { field: 'name', code: 'empty' },
      { path: '/nodes/0', field: 'node', code: 'invalid' },
      { path: '', code: 'invalid' },
    ],
    truncated: true,
    requestId: 'validation',
  });
});

it('сохраняет зависимости при resource_in_use и текущую ревизию при конфликте', async () => {
  const dependencies = [
    { type: 'run', id: 'run' },
    { type: 'report', id: 'report' },
  ];
  network.mockResolvedValueOnce(
    Response.json(
      {
        error: 'resource_in_use',
        dependencies,
      },
      { status: 409 },
    ),
  );
  const inUse = apiError(await getMe());
  expect(inUse.dependencies).toEqual(dependencies);
  expect(inUse.message).toContain('неполн');
  network.mockResolvedValueOnce(
    Response.json(
      {
        error: 'version_conflict',
        revision: 7,
        etag,
      },
      { status: 409 },
    ),
  );
  expect(apiError(await getMe())).toMatchObject({ revision: 7, etag });
});

it('различает сетевой сбой, отмену и чужой формат ошибки без вывода секретов', async () => {
  network
    .mockRejectedValueOnce(new TypeError('SECRET'))
    .mockRejectedValueOnce(new DOMException('SECRET', 'AbortError'))
    .mockResolvedValueOnce(new Response('<html>SECRET</html>', { status: 502 }));
  expect(apiError(await getMe()).message).toContain('состояние');
  expect(apiError(await getMe()).cancelled).toBe(true);
  expect(apiError(await getMe()).message).not.toContain('SECRET');
});

// Состояние одной вкладки. Новое чтение обновляет базу, ввод остаётся у пользователя.
function reportForm() {
  let pending = false;
  const state = { draft: '', base: '', etag: '' };
  async function read() {
    const { data, response } = await getReport({ path });
    if (data && 'dsl' in data) {
      state.base = String(data.dsl.title);
      state.etag = response!.headers.get('ETag')!;
    }
  }

  async function save() {
    if (pending) return;
    pending = true;
    try {
      const dsl = { schema_version: 2 as const, title: state.draft };
      const result = await saveReport({ path, headers: { 'If-Match': state.etag }, body: { dsl } });
      if (!result.error) return;
      const failure = apiError(result);
      if (
        failure.status === 428 ||
        (failure.status === 409 && failure.error === 'version_conflict')
      ) {
        await read();
      }
      return failure;
    } finally {
      pending = false;
    }
  }

  return { state, read, save };
}

it.each([409, 428])('после %i вторая вкладка переносит ввод только вручную', async (status) => {
  const first = reportForm();
  const second = reportForm();
  const newer = '"report:report:8"';
  const base = Response.json({ dsl: { title: 'исходный' } }, { headers: { ETag: etag } });
  const changed = Response.json({ dsl: { title: 'первый' } }, { headers: { ETag: newer } });
  network
    .mockResolvedValueOnce(base.clone())
    .mockResolvedValueOnce(base)
    .mockResolvedValueOnce(changed.clone())
    .mockResolvedValueOnce(
      Response.json(
        {
          error: status === 409 ? 'version_conflict' : 'if_match_required',
        },
        { status },
      ),
    )
    .mockResolvedValueOnce(changed);

  await first.read();
  await second.read();
  first.state.draft = 'первый';
  second.state.draft = 'второй';
  await first.save();
  await Promise.all([second.save(), second.save()]);
  expect(second.state).toEqual({ draft: 'второй', base: 'первый', etag: newer });
  expect(network.mock.calls.map(([r]) => r.method)).toEqual(['GET', 'GET', 'PUT', 'PUT', 'GET']);

  second.state.draft = 'первый и второй';
  await second.save();
  const writes = network.mock.calls.map(([r]) => r).filter((r) => r.method === 'PUT');
  expect(writes.map((r) => r.headers.get('If-Match'))).toEqual([etag, etag, newer]);
  expect(await writes[2]?.json()).toMatchObject({ dsl: { title: 'первый и второй' } });
});

it.each(['network', '503'])(
  'при сбое %s не повторяет запись или запуск вариантов',
  async (cause) => {
    const form = reportForm();
    form.state.draft = 'ввод';
    form.state.etag = etag;
    network.mockImplementation(async () => {
      if (cause === 'network') throw new TypeError('network');
      return Response.json({ error: 'internal' }, { status: 503 });
    });
    const [failure] = await Promise.all([form.save(), form.save()]);
    expect(failure?.message).toContain('состояние');
    expect(form.state.draft).toBe('ввод');
    await getParameterOptions(options);
    expect(network.mock.calls.map(([r]) => r.method)).toEqual(['PUT', 'GET']);
  },
);

it('не применяет поздний ответ к другому объекту или фильтру', async () => {
  for (const load of [
    (id: string, signal: AbortSignal) => getReport({ path: { id }, signal }),
    (q: string, signal: AbortSignal) => listReports({ query: { q, ...pageParams() }, signal }),
  ]) {
    let finish!: (value: Response) => void;
    const slow = new Promise<Response>((resolve) => {
      finish = resolve;
    });
    network.mockReturnValueOnce(slow).mockResolvedValueOnce(Response.json({ id: 'new' }));
    let current: AbortController | undefined;
    let visible: unknown;
    async function select(value: string) {
      current?.abort();
      current = new AbortController();
      const { signal } = current;
      const result = await load(value, signal);
      if (!signal.aborted) visible = result.data;
    }
    const first = select('old');
    await select('new');
    finish(Response.json({ id: 'old' }));
    await first;
    expect(visible).toEqual({ id: 'new' });
  }
});

it('ограничивает страницу, учитывает total после удаления и сохраняет массивы', async () => {
  expect(pageParams({ limit: 900, offset: -1 })).toEqual({ limit: 200, offset: 0 });
  expect(pageParams({ limit: 0 })).toEqual({ limit: 1, offset: 0 });
  const page = pageParams({ offset: 50 });
  network.mockResolvedValueOnce(Response.json({ items: [], total: 50 }));
  const result = await listReports({ query: page });
  expect(pageParams(page, result.data?.total)).toEqual({ limit: 50, offset: 0 });
  await listReports({ query: { q: 'новый', ...pageParams() } });
  expect(new URL(network.mock.calls[1]![0].url).searchParams.get('offset')).toBe('0');
  network.mockResolvedValueOnce(Response.json([{ kind: 'source' }]));
  expect((await getComponents()).data).toEqual([{ kind: 'source' }]);
});
