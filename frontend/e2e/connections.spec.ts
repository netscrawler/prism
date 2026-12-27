import { contracts, openEditor } from './contracts';
import { expect, test, type Page, type Request, type Route } from '@playwright/test';
import { accountLink } from './account-menu';
import { button } from './graph-fixture';

const id = '00000000-0000-4000-8000-000000000002';
const api = '/api/v1/connections';
const card = '/connections/' + id;
const reportID = '00000000-0000-4000-8000-000000000003';
const runID = '00000000-0000-4000-8000-000000000004';
const usage = {
  report_id: reportID,
  report_name: 'Продажи',
  archived: true,
  node_ids: ['sales_source'],
};
const field = (page: Page, name: string) => page.locator('form [name="' + name + '"]');
const text = { type: 'string' };
const secret = { ...text, 'x-secret': true };
const integer = { type: 'integer' };
const object = (properties: object) => ({ type: 'object', properties });
const schemas = {
  postgres: object({
    dsn: secret,
    max_conns: integer,
    read_only: { type: 'boolean' },
    statement_timeout: integer,
  }),
  grafana: { ...object({ url: text, token: secret, timeout: integer }), required: ['url'] },
  prometheus: object({
    url: text,
    bearer_token: secret,
    basic_auth: object({ user: text, password: secret }),
    grafana: text,
    datasource_uid: text,
    timeout: integer,
  }),
  zabbix: object({ url: text, token: secret, timeout: integer }),
  http: object({
    auth: text,
    auth_header: text,
    base_url: text,
    headers: { type: 'object', additionalProperties: text },
    password: secret,
    timeout: integer,
    token: secret,
    user: text,
  }),
  metabase: object({ domain: text }),
  jira: object({ JiraHost: text, AuthToken: secret, Timeout: integer }),
  appmetrica: object({ OAuthToken: secret, Timeout: integer }),
};

async function session(page: Page, role = 'admin') {
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({
      json: {
        connections: [{ name: 'graf', kind: 'grafana' }],
        connection_schemas: role !== 'viewer' ? schemas : undefined,
        export_formats: [],
        block_formats: {},
        palette: [],
        style_presets: {},
        recipient_types: [],
        period_presets: [],
        recipients: [],
        chats: [],
        crons: [],
        scripts: [],
        secrets: [],
      },
    }),
  );
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id,
        login: 'anna',
        display_name: 'Анна Волкова',
        email: '',
        role,
        source: 'local',
        permissions: [],
        groups: [],
        must_change_password: false,
        telegram_linked: false,
        personal_delivery: { email: null, telegram: null },
        csrf_token: 'csrf',
        report_timezone: 'Europe/Moscow',
      },
    }),
  );
}

test('@G07 № 019 @F32 каталог подключений администратора', async ({ page }) => {
  await session(page);
  await page.route('**' + api + '*', (r) =>
    r.fulfill({ json: { items: [], total: 0, limit: 50, offset: 0 } }),
  );
  await page.goto('/connections');
  await expect(page.getByRole('link', { name: 'Создать подключение' })).toBeVisible();
  await expect(page.getByText('Подключений пока нет.')).toBeVisible();
  await page.getByLabel('Поиск', { exact: true }).fill('нет совпадений');
  await expect(page.getByText('По заданным условиям ничего не найдено.')).toBeVisible();
  const kind = page.getByLabel('Вид', { exact: true });
  await kind.selectOption('grafana');
  await expect(kind).toHaveValue('grafana');
  await kind.selectOption('');
  await expect(page.getByLabel('Поиск', { exact: true })).toHaveValue('нет совпадений');
  await button(page, 'Сбросить').click();
  await expect(page.getByLabel('Поиск', { exact: true })).toHaveValue('');
  await expect(page.getByText('Подключений пока нет.')).toBeVisible();
});

const existing = {
  id,
  kind: 'grafana',
  name: 'monitor',
  revision: 1,
  source: 'db',
  actions: { view: true, use: true, edit: true, manage: true },
  properties: { url: 'https://monitor.example' },
  secrets: { token: true },
  usages: [usage],
  run_ids: [runID],
};

async function detail(page: Page) {
  await session(page);
  await page.route('**' + api + '*', (r) => r.fulfill({ json: { items: [existing], total: 1 } }));
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({ json: existing, headers: { ETag: '"original"' } }),
  );
}

test('@G05 № 009 @F32 @R03 администратор открывает подключения из меню и возвращается к поиску', async ({
  page,
}) => {
  await detail(page);
  const writes: string[] = [];
  page.on('request', (req) => {
    if (req.method() !== 'GET') writes.push(req.url());
  });
  await page.goto('/password');
  await accountLink(page, 'Подключения');
  await expect(page.getByRole('link', { name: 'monitor' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Создать подключение' })).toBeVisible();
  await page.getByLabel('Поиск', { exact: true }).fill('monitor');
  const filtered = page.waitForRequest((req) => {
    const url = new URL(req.url());
    return (
      url.pathname === api &&
      url.searchParams.get('q') === 'monitor' &&
      url.searchParams.get('kind') === 'grafana' &&
      url.searchParams.get('offset') === '0'
    );
  });
  await page.getByRole('combobox', { name: 'Вид', exact: true }).selectOption('grafana');
  await filtered;
  await page.getByRole('link', { name: 'monitor' }).click();
  await expect(page).toHaveURL(card);
  await expect(page.getByText('Задано', { exact: true })).toBeVisible();
  await expect(page.locator('main')).toContainText('sales_source');
  await expect(page.locator('a[href="/reports/' + reportID + '/edit"]')).toContainText('Продажи');
  await expect(page.locator('a[href="/runs/' + runID + '"]')).toBeVisible();
  await expect(button(page, 'Проверить сохранённое')).toBeVisible();
  await page
    .getByRole('navigation', { name: 'Действия страницы' })
    .getByRole('button', { name: 'К списку подключений' })
    .click();
  await expect(page.getByLabel('Поиск', { exact: true })).toHaveValue('monitor');
  await expect(page.getByRole('link', { name: 'monitor' })).toBeFocused();
  await expect(page.getByRole('combobox', { name: 'Вид', exact: true })).toHaveValue('grafana');
  expect(page.url()).not.toContain('monitor');
  expect(writes).toEqual([]);
});

test('@R03 поздний ответ карточки после понижения роли не открывает данные даже через историю', async ({
  page,
}) => {
  await detail(page);
  await page.route('**/api/v1/reports*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  let delayed: Route | undefined;
  await page.route('**' + api + '/' + id, (r) => {
    delayed = r;
  });
  await page.goto('/connections');
  await page.getByRole('link', { name: 'monitor' }).click();
  await expect.poll(() => delayed).toBeTruthy();
  await session(page, 'viewer');
  const requests: string[] = [];
  page.on('request', (req) => {
    if (req.url().includes(api)) requests.push(req.url());
  });
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page).toHaveURL('/reports');
  await delayed!.fulfill({ json: existing, headers: { ETag: '"original"' } });
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
  await expect(page.getByText('sales_source')).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL('/reports');
  await expect(page.getByRole('link', { name: 'monitor' })).toHaveCount(0);
  expect(requests).toEqual([]);
});

async function remove(page: Page) {
  await button(page, 'Удалить').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
  await dialog.getByRole('button', { name: /Удалить/ }).click();
}

const token = 'fixture-private-32';
const host = 'https://source.example';
const cases = [
  ['postgres', 'max_conns', 4, 'dsn'],
  ['grafana', 'url', host, 'token'],
  ['prometheus', 'url', host, 'bearer_token'],
  ['zabbix', 'url', host, 'token'],
  ['http', 'base_url', host, 'token'],
  ['metabase', 'domain', host, ''],
  ['jira', 'JiraHost', host, 'AuthToken'],
  ['appmetrica', 'Timeout', 1000000000, 'OAuthToken'],
] as const;

for (const [kind, property, value, key] of cases) {
  test(
    '@F32 ' + kind + ' · создание, две проверки, изменение и защита удаления',
    async ({ page }) => {
      await session(page);
      const writes: Request[] = [];
      const name = 'source-' + kind;
      const postgres = {
        host: '::1',
        user: 'test user',
        database: 'demo',
        port: 5432,
        sslmode: 'require',
      };
      const record = {
        ...(kind === 'postgres' ? { postgres: { ...postgres, has_password: true } } : {}),
        id,
        kind,
        name,
        source: 'db',
        actions: { view: true, use: true, edit: true, manage: true },
        revision: 0,
        properties: { [property]: value, ...(kind === 'http' ? { auth: 'bearer' } : {}) },
        secrets: key ? { [key]: true } : {},
        usages: [] as (typeof usage)[],
      };
      const headers = () => ({ ETag: '"connection:' + id + ':' + record.revision + '"' });
      const draft = { kind, name, properties: { [property]: value } };
      let inUse = true;
      await page.route(/\/api\/v1\/connections(?:[/?]|$)/, (r) => {
        const req = r.request();
        const path = new URL(req.url()).pathname;
        if (req.method() === 'GET') {
          if (path === api + '/' + id) return r.fulfill({ json: record, headers: headers() });
          const items = record.revision ? [record] : [];
          return r.fulfill({ json: { items, total: items.length } });
        }
        writes.push(req);
        expect(req.headers()['x-csrf-token']).toBe('csrf');
        if (path === api + '/test') return r.fulfill({ json: { ok: true, latency_ms: 317 } });
        if (path === api + '/' + id + '/test')
          return r.fulfill({
            json: { ok: false, latency_ms: 10000, error: { code: 'timeout', message: 'timeout' } },
          });
        if (req.method() === 'POST') {
          expect(path).toBe(api);
          record.revision++;
          return r.fulfill({ status: 201, json: record, headers: headers() });
        }
        expect(path).toBe(api + '/' + id);
        expect(req.headers()['if-match']).toBe(headers().ETag);
        if (req.method() === 'PUT') {
          record.revision++;
          record.properties = req.postDataJSON().properties;
          record.usages = [usage];
          return r.fulfill({ json: { ...record, affected_reports: [usage] }, headers: headers() });
        }
        if (inUse)
          return r.fulfill({
            status: 409,
            json: {
              error: 'resource_in_use',
              truncated: true,
              dependencies: [{ type: 'run', id: runID }],
            },
          });
        record.revision = 0;
        return r.fulfill({ status: 204 });
      });
      await page.goto('/connections/new');
      await page.getByRole('combobox', { name: 'Вид', exact: true }).selectOption(kind);
      await page.getByLabel('Имя', { exact: true }).fill(name);
      const display = (input: string | number) =>
        String(property === 'Timeout' ? Number(input) / 1e9 : input);
      await field(page, property).fill(display(value));
      if (kind === 'http') await field(page, 'auth').selectOption('bearer');
      if (kind === 'postgres') {
        await expect(field(page, 'dsn')).toHaveCount(0);
        for (const [k, v] of Object.entries(postgres)) {
          if (k === 'sslmode') await field(page, k).selectOption(String(v));
          else await field(page, k).fill(String(v));
        }
        await field(page, 'password').fill(token);
      } else if (key) await field(page, key).fill(token);
      await button(page, 'Проверить подключение').click();
      await expect(page.getByText(/Проверка пройдена/)).toBeVisible();
      await expect(page.locator('main')).toContainText('317');
      expect(record.revision).toBe(0);
      await button(page, 'Сохранить').click();
      await expect(page).toHaveURL(card);
      await expect(field(page, property)).toHaveValue(display(value));
      await expect(page.locator('main')).toContainText('Ревизия 1');
      await expect(page.locator('main')).toContainText('dependency_changed');
      expect(writes).toHaveLength(2);
      for (const request of writes) {
        const body = request.postDataJSON();
        expect(body).toMatchObject(draft);
        if (kind === 'postgres') expect(body.postgres).toEqual({ ...postgres, password: token });
        expect(body.secrets ?? {}).toEqual(key && kind !== 'postgres' ? { [key]: token } : {});
        expect(JSON.stringify(body.properties)).not.toContain(token);
      }
      expect(await page.content()).not.toContain(token);
      if (kind === 'prometheus') await expect(field(page, 'basic_auth.password')).toHaveValue('');
      else if (kind === 'postgres') await expect(field(page, 'password')).toHaveValue('');
      else await expect(page.locator('input[type="password"]')).toHaveCount(0);
      await button(page, 'Проверить сохранённое').click();
      await expect(page.getByText(/Превышено время ожидания/)).toBeVisible();
      expect(writes[2]?.postData()).toBeNull();
      expect(record.revision).toBe(1);
      const next = typeof value === 'number' ? value + 1 : value + '/updated';
      await field(page, property).fill(display(next));
      const replace = key && typeof value === 'string';
      if (replace) {
        await button(page, 'Сохранить').click();
        await expect(page.getByText(/Назначение изменилось/)).toBeVisible();
        expect(writes).toHaveLength(3);
        if (kind === 'http') await field(page, 'http_credential').selectOption('local');
        else await field(page, 'action.' + key).selectOption('replace');
        await field(page, key).fill('fresh');
      }
      await button(page, 'Сохранить').click();
      await expect(page.locator('main')).toContainText('Ревизия 2');
      await expect(page.locator('main')).toContainText('Продажи');
      expect(record.properties).toMatchObject({ [property]: next });
      expect(writes[3]?.postDataJSON().secrets ?? {}).toEqual(replace ? { [key]: 'fresh' } : {});
      await remove(page);
      await expect(page.locator('a[href="/runs/' + runID + '"]')).toBeVisible();
      await expect(page.getByText('Показаны не все зависимости.')).toBeVisible();
      expect(record.revision).toBe(2);
      inUse = false;
      await remove(page);
      await expect(page).toHaveURL('/connections');
      expect(record.revision).toBe(0);
      expect(writes.map((r) => r.method())).toEqual([
        'POST',
        'POST',
        'POST',
        'PUT',
        'DELETE',
        'DELETE',
      ]);
    },
  );
}

test('@G02 № 087 @F32 проверка введённого требует секрет заново, очистка передаёт null', async ({
  page,
}) => {
  await detail(page);
  const writes: Request[] = [];
  page.on('request', (req) => {
    if (req.method() !== 'GET') writes.push(req);
  });
  await page.route('**' + api + '/test', (r) => r.fulfill({ json: { ok: true, latency_ms: 17 } }));
  const server = structuredClone(existing);
  await page.route('**' + api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      const input = r.request().postDataJSON();
      server.revision++;
      server.properties = input.properties;
      server.secrets.token = !!input.secrets.token;
    }
    return r.fulfill({ json: server, headers: { ETag: '"v' + server.revision + '"' } });
  });
  await page.goto(card);
  await field(page, 'url').fill(host);
  await button(page, 'Проверить подключение').click();
  await expect(page.locator('main')).toContainText('введите секрет заново');
  expect(writes).toHaveLength(0);
  const action = field(page, 'action.token');
  await action.selectOption('replace');
  await field(page, 'token').fill(token);
  await button(page, 'Проверить подключение').click();
  await expect(page.getByText(/Проверка пройдена/)).toBeVisible();
  await button(page, 'К списку подключений').click();
  await button(page, 'Остаться').click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(field(page, 'token')).toHaveValue(token);
  expect(writes[0]?.postDataJSON()).toMatchObject({
    properties: { url: host },
    secrets: { token },
  });
  await button(page, 'Сохранить').click();
  await expect(page.locator('main')).toContainText('Ревизия 2');
  expect(writes[1]?.postDataJSON().secrets).toEqual({ token });
  await action.selectOption('clear');
  await button(page, 'Сохранить').click();
  await expect(page.locator('main')).toContainText('Ревизия 3');
  expect(writes[2]?.postDataJSON().secrets).toEqual({ token: null });
  expect(server.secrets.token).toBe(false);
});

test('@F32 смена вида удаляет старый секрет, вложенная авторизация и Grafana', async ({ page }) => {
  await session(page);
  const drafts: object[] = [];
  await page.route('**' + api + '/test', (r) => {
    drafts.push(r.request().postDataJSON());
    return r.fulfill({ json: { ok: true, latency_ms: 12 } });
  });
  await page.goto('/connections/new');
  await page.getByRole('combobox', { name: 'Вид', exact: true }).selectOption('postgres');
  await field(page, 'password').fill('discard-this');
  page.once('dialog', (d) => d.accept());
  await page.getByRole('combobox', { name: 'Вид', exact: true }).selectOption('prometheus');
  await page.getByLabel('Имя', { exact: true }).fill('metrics');
  await field(page, 'url').fill(host);
  await field(page, 'basic_auth.user').fill('reader');
  await field(page, 'basic_auth.password').fill(token);
  await button(page, 'Проверить подключение').click();
  await expect
    .poll(() => drafts)
    .toEqual([
      {
        kind: 'prometheus',
        name: 'metrics',
        properties: { url: host, basic_auth: { user: 'reader' } },
        secrets: { 'basic_auth.password': token },
      },
    ]);
  await field(page, 'url').clear();
  await field(page, 'basic_auth.user').clear();
  await field(page, 'basic_auth.password').clear();
  await field(page, 'grafana').selectOption('graf');
  await field(page, 'datasource_uid').fill('metrics_uid');
  await button(page, 'Проверить подключение').click();
  await expect
    .poll(() => drafts[1])
    .toMatchObject({ properties: { grafana: 'graf', datasource_uid: 'metrics_uid' }, secrets: {} });
});

test('@F32 общий лимит на две проверки и пауза Retry-After', async ({ page }) => {
  await detail(page);
  const checks: string[] = [];
  await page.route(/\/api\/v1\/connections\/(?:[^/]+\/)?test$/, (r) => {
    checks.push(new URL(r.request().url()).pathname);
    if (checks.length === 11)
      return r.fulfill({
        status: 429,
        headers: { 'Retry-After': '60' },
        json: { error: 'rate_limited' },
      });
    return r.fulfill({ json: { ok: true, latency_ms: checks.length } });
  });
  await page.goto(card);
  await field(page, 'action.token').selectOption('replace');
  await field(page, 'token').fill(token);
  const draft = button(page, 'Проверить подключение');
  const saved = button(page, 'Проверить сохранённое');
  for (let i = 0; i < 11; i++) {
    const response = page.waitForResponse(/\/api\/v1\/connections\/(?:[^/]+\/)?test$/);
    await (i % 2 ? draft : saved).click();
    expect((await response).status()).toBe(i === 10 ? 429 : 200);
  }
  await expect(page.getByText(/Повторите через/)).toBeVisible();
  await expect(saved).toBeDisabled();
  await expect(draft).toBeDisabled();
  expect(checks).toEqual(
    Array.from({ length: 11 }, (_, i) => api + (i % 2 ? '' : '/' + id) + '/test'),
  );
});

for (const [status, error] of [
  [409, 'version_conflict'],
  [428, 'if_match_required'],
] as const) {
  test('@G03 № 162 @G02 № 087 @F32 ручной перенос после ' + status, async ({ page }) => {
    await session(page);
    const matches: string[] = [];
    let delayed: Route | undefined;
    const server = structuredClone(existing);
    server.secrets.token = false;
    await page.route('**' + api + '/' + id, (r) => {
      const req = r.request();
      if (status === 409 && req.method() === 'GET' && matches.length === 1 && !delayed) {
        delayed = r;
        return;
      }
      if (req.method() === 'GET')
        return r.fulfill({ json: server, headers: { ETag: '"v' + server.revision + '"' } });
      matches.push(req.headers()['if-match']!);
      server.revision++;
      if (matches.length === 1) {
        server.properties.url = 'https://changed.example';
        return r.fulfill({ status, json: { error } });
      }
      server.properties = req.postDataJSON().properties;
      return r.fulfill({ json: { ...server, affected_reports: [] } });
    });
    await page.goto(card);
    await field(page, 'url').fill(host);
    await button(page, 'Сохранить').click();
    if (status === 409) {
      await expect.poll(() => !!delayed).toBe(true);
      const verified = page.waitForResponse('**/api/v1/auth/me');
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await verified;
      await delayed!.abort();
    }
    await expect(page.getByText('На сервере · Ревизия 2')).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Сравните изменения' })).toBeVisible();
    await expect(field(page, 'url')).toHaveValue(host);
    const apply = button(page, 'Применить перенос');
    const variant = page.getByLabel('Вариант · URL', { exact: true });
    await expect(apply).toBeDisabled();
    await variant.selectOption('local');
    await button(page, 'Отмена').click();
    await expect(apply).toBeDisabled();
    await expect(field(page, 'url')).toHaveValue(host);
    await variant.selectOption('server');
    await expect(apply).toBeDisabled();
    await variant.selectOption('local');
    await apply.click();
    await button(page, 'К списку подключений').click();
    await button(page, 'Остаться').click();
    await expect(field(page, 'url')).toHaveValue(host);
    expect(matches).toEqual(['"v1"']);
    await button(page, 'Сохранить').click();
    await expect.poll(() => matches).toEqual(['"v1"', '"v2"']);
    expect(server.properties.url).toBe(host);
    await expect(page.getByText('Ревизия 3', { exact: false }).first()).toBeVisible();
    await button(page, 'К списку подключений').click();
    await expect(page).toHaveURL('/connections');
  });
}

test('@G03 № 162 очистка уже удалённого токена не даёт применить пустой перенос', async ({
  page,
}) => {
  await session(page);
  let writes = 0;
  await page.route('**' + api + '/' + id, (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({
        json: { ...existing, revision: writes + 1, secrets: { token: !writes } },
        headers: { ETag: '"v' + (writes + 1) + '"' },
      });
    writes++;
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await page.goto(card);
  const action = field(page, 'action.token');
  await action.selectOption('clear');
  await button(page, 'Сохранить').click();
  await expect(page.getByText('На сервере · Ревизия 2')).toBeVisible();
  await expect(page.getByLabel('Вариант · Токен', { exact: true })).toHaveCount(0);
  await expect(button(page, 'Применить перенос')).toBeDisabled();
  await button(page, 'К списку подключений').click();
  await button(page, 'Остаться').click();
  await expect(action).toHaveValue('clear');
  expect(writes).toBe(1);
});

test('@G03 № 162 перенос вложенного секрета и свежего таймаута при повторном конфликте', async ({
  page,
}) => {
  await session(page);
  const writes: Request[] = [];
  await page.route('**' + api + '/' + id, (r) => {
    const req = r.request();
    if (req.method() === 'GET') {
      const revision = writes.length + 1;
      return r.fulfill({
        json: {
          ...existing,
          revision,
          kind: 'prometheus',
          properties: {
            ...existing.properties,
            timeout: revision * 1e9,
            basic_auth: { user: 'reader' },
          },
          secrets: { 'basic_auth.password': true },
        },
        headers: { ETag: '"v' + revision + '"' },
      });
    }
    writes.push(req);
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await page.goto(card);
  await field(page, 'url').fill(host);
  await field(page, 'action.basic_auth.password').selectOption('replace');
  await field(page, 'basic_auth.password').fill(token);
  const save = button(page, 'Сохранить');
  const apply = button(page, 'Применить перенос');
  const password = page.getByLabel('Вариант · Пароль Basic', { exact: true });
  await save.click();
  await expect(apply).toBeDisabled();
  const url = page.getByLabel('Вариант · URL', { exact: true });
  await url.selectOption('local');
  await expect(apply).toBeDisabled();
  await password.selectOption('local');
  await expect(page.locator('main')).not.toContainText(token);
  await apply.click();
  expect(writes).toHaveLength(1);
  await expect(field(page, 'timeout')).toHaveValue('2');
  await expect(field(page, 'basic_auth.password')).toHaveValue(token);
  await save.click();
  await expect(apply).toBeDisabled();
  expect(writes[1]?.headers()['if-match']).toBe('"v2"');
  expect(writes[1]?.postDataJSON()).toMatchObject({
    properties: { url: host, timeout: 2e9 },
    secrets: { 'basic_auth.password': token },
  });
  await url.selectOption('local');
  await password.selectOption('server');
  await apply.click();
  await expect(field(page, 'timeout')).toHaveValue('3');
  await expect(field(page, 'action.basic_auth.password')).toHaveValue('keep');
  await save.click();
  await expect(page.getByText(/Назначение изменилось/)).toBeVisible();
  expect(writes).toHaveLength(2);
  await field(page, 'action.basic_auth.password').selectOption('replace');
  await field(page, 'basic_auth.password').fill('fresh');
  await save.click();
  await expect(apply).toBeVisible();
  expect(writes[2]?.headers()['if-match']).toBe('"v3"');
  expect(writes[2]?.postDataJSON().secrets).toEqual({ 'basic_auth.password': 'fresh' });
  await button(page, 'Отказаться от своих правок').click();
  await button(page, 'Подтвердить отказ').click();
  await expect(field(page, 'url')).toHaveValue(existing.properties.url);
  await expect(field(page, 'timeout')).toHaveValue('4');
  await button(page, 'К списку подключений').click();
  await expect(page).toHaveURL('/connections');
  expect(writes).toHaveLength(3);
});

test('@G02 № 087 @F32 после удаления последней строки открывается предыдущая страница', async ({
  page,
}) => {
  await detail(page);
  let total = 51;
  await page.route('**' + api + '*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('limit')).toBe('50');
    const items =
      params.get('offset') === '50'
        ? total === 51
          ? [existing]
          : []
        : [{ ...existing, id: reportID, name: 'first' }];
    return r.fulfill({ json: { items, total } });
  });
  await page.route('**' + api + '/' + id, (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({
        json: { ...existing, usages: [], run_ids: [] },
        headers: { ETag: '"original"' },
      });
    expect(r.request().method()).toBe('DELETE');
    total--;
    return r.fulfill({ status: 204 });
  });
  await page.goto('/connections');
  await button(page, 'Далее').click();
  await page.getByRole('link', { name: 'monitor' }).click();
  await field(page, 'url').fill(host);
  await remove(page);
  await expect(page.getByText('Всего: 50')).toBeVisible();
  await expect(page.getByRole('link', { name: 'first' })).toBeVisible();
  expect(total).toBe(50);
});

test('@F32 после неопределённого POST сверяет имя и вид без повторной записи', async ({ page }) => {
  await session(page);
  const methods: string[] = [];
  await page.route('**' + api + '*', (r) => {
    const req = r.request();
    methods.push(req.method());
    if (req.method() === 'POST')
      return r.fulfill({ status: 500, json: { error: 'internal_error' } });
    const params = new URL(req.url()).searchParams;
    expect(params.get('q')).toBe(existing.name);
    expect(params.get('kind')).toBe(existing.kind);
    return r.fulfill({ json: { total: 1, items: [existing] } });
  });
  await page.goto('/connections/new');
  await page.getByRole('combobox', { name: 'Вид', exact: true }).selectOption(existing.kind);
  await page.getByLabel('Имя', { exact: true }).fill(existing.name);
  await field(page, 'url').fill(existing.properties.url);
  await button(page, 'Сохранить').click();
  await expect(page.getByRole('link', { name: 'Сверить настройки' })).toHaveAttribute('href', card);
  expect(methods).toEqual(['POST', 'GET']);
});

test('@F32 поздний ответ проверки не меняет другой черновик', async ({ page }) => {
  await detail(page);
  let finish!: () => void;
  const wait = new Promise<void>((resolve) => {
    finish = resolve;
  });
  const path = '**' + api + '/' + id + '/test';
  await page.route(path, async (r) => {
    await wait;
    await r.fulfill({ json: { ok: true, latency_ms: 317 } });
  });
  await page.goto(card);
  const request = page.waitForRequest(path);
  const saved = button(page, 'Проверить сохранённое');
  await saved.click();
  await request;
  await expect(saved).toBeDisabled();
  await button(page, 'К списку подключений').click();
  await page.getByRole('link', { name: 'Создать подключение' }).click();
  await page.getByLabel('Имя', { exact: true }).fill('other');
  const response = page.waitForResponse(path);
  finish();
  await response;
  await expect(page.getByLabel('Имя', { exact: true })).toHaveValue('other');
  await expect(page.getByText(/Проверка пройдена/)).toHaveCount(0);
});

test('@F32 после сбоя чтения за успешной записью форма берёт свойства свежей ревизии', async ({
  page,
}) => {
  await session(page);
  let reads = 0;
  const writes: Request[] = [];
  const fresh = { url: 'https://new.example', timeout: 23 };
  await page.route('**' + api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      writes.push(r.request());
      return r.fulfill({ json: { ...existing, revision: 2 } });
    }
    reads++;
    if (reads === 2) return r.fulfill({ status: 500, json: { error: 'internal_error' } });
    return r.fulfill({
      json:
        reads === 1
          ? { ...existing, secrets: { token: false } }
          : { ...existing, revision: 3, properties: fresh },
      headers: { ETag: '"v' + reads + '"' },
    });
  });
  await page.goto(card);
  await field(page, 'url').fill(host);
  await button(page, 'Сохранить').click();
  await button(page, 'Повторить загрузку').click();
  await expect(field(page, 'url')).toHaveValue(fresh.url);
  await button(page, 'Сохранить').click();
  await expect.poll(() => writes.length).toBe(2);
  expect(writes[1]?.headers()['if-match']).toBe('"v3"');
  expect(writes[1]?.postDataJSON().properties).toEqual(fresh);
});

test('@F32 @R03 смена роли закрывает карточку и секрет администратора', async ({ page }) => {
  await page.route('**/api/v1/reports*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await detail(page);
  await page.goto(card);
  await field(page, 'action.token').selectOption('replace');
  await field(page, 'token').fill(token);
  await session(page, 'viewer');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page).toHaveURL('/reports');
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
  await expect(page.getByText('sales_source')).toHaveCount(0);
  await expect(page.locator('input[type=password]')).toHaveCount(0);
  await expect(button(page, 'Сохранить')).toHaveCount(0);
  expect(
    await page.evaluate(() =>
      JSON.stringify([localStorage, sessionStorage, history.state, document.body.innerText]),
    ),
  ).not.toContain(token);
});

test('@F32 возврат из менеджера паролей сохраняет ввод в той же сессии', async ({ page }) => {
  await detail(page);
  await page.goto(card);
  await field(page, 'url').fill(host);
  await field(page, 'action.token').selectOption('replace');
  await field(page, 'token').fill(token);
  const verified = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await verified;
  await expect(field(page, 'url')).toHaveValue(host);
  await expect(field(page, 'token')).toHaveValue(token);
});

test('@F32 несовместимые свойства не раскрывают секрет', async ({ page }) => {
  await session(page);
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({ json: { ...existing, properties: { token } }, headers: { ETag: '"original"' } }),
  );
  await page.goto(card);
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.locator('main')).not.toContainText(token);
  await expect(button(page, 'Сохранить')).toHaveCount(0);
});
test('@G01 № 053 @F32 валидация URL и заголовка переводит фокус без показа ответа', async ({
  page,
}) => {
  await session(page);
  await page.route('**' + api, (r) =>
    r.fulfill({
      status: 422,
      json: {
        error: 'validation_failed',
        fields: ['/properties/base_url', '/properties/headers/test'].map((path) => ({
          path,
          code: 'invalid',
          message: 'private-marker',
        })),
      },
    }),
  );
  await page.goto('/connections/new');
  await page.getByLabel('Вид', { exact: true }).selectOption('http');
  await page.getByLabel('Имя', { exact: true }).fill('source');
  await field(page, 'base_url').fill('https://example.test');
  await button(page, 'Добавить заголовок').click();
  await field(page, 'headerName').fill('test');
  await button(page, 'Сохранить').click();
  await expect(field(page, 'base_url')).toBeFocused();
  const url = page.getByText(/Укажите абсолютный URL HTTP/);
  const headers = page.getByText(/Проверьте имя и значение заголовка/);
  await expect(url).toBeVisible();
  await expect(headers).toBeVisible();
  await field(page, 'base_url').fill('https://new.example.test');
  await expect(field(page, 'base_url')).toBeFocused();
  await expect(url).toHaveCount(0);
  await expect(headers).toBeVisible();
  await button(page, 'Открытые заголовки HTTP').click();
  await expect(field(page, 'headerName')).toBeFocused();
  await expect(page.locator('main')).not.toContainText('private-marker');
  await field(page, 'headerValue').fill('ok');
  await expect(page.getByRole('alert')).toHaveCount(0);
});

test('@R19 смена подключения и узла, закрытие редактора и отзыв доступа', async ({ page }) => {
  await contracts(page);
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({
      json: {
        connections: ['first', 'second'].map((name) => ({ name, kind: 'postgres' })),
      },
    }),
  );
  const path = '**/api/v1/editor/postgres/completions';
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  const names: string[] = [];
  await page.route(path, async (r) => {
    const { connection, cursor } = r.request().postDataJSON();
    names.push(connection);
    if (connection === 'first') await wait;
    await r.fulfill({
      json: { from: cursor, to: cursor, items: [{ label: connection, insert: connection }] },
    });
  });
  const me = page.waitForResponse('**/api/v1/auth/me');
  await openEditor(
    page,
    ['a', 'b'].map((id) => ({
      id,
      component: 'src.postgres',
      connection: 'first',
      properties: { query: '' },
    })),
  );
  await button(page, 'Схема').click();
  const expand = button(page, 'Развернуть SQL');
  const dialog = page.getByRole('dialog');
  const sql = dialog.getByRole('textbox');
  await expand.click();
  await sql.fill('SELECT * FROM ');
  await expect.poll(() => names).toEqual(['first']);
  await button(page, 'Свернуть').click();
  await button(page, 'Выбрать b').click();
  await page.getByLabel('Подключение', { exact: true }).selectOption('second');
  await expand.click();
  await sql.fill('SELECT * FROM ');
  const options = dialog.getByRole('option');
  await expect(options).toHaveText(['second']);
  release();
  let hold!: (route: Route) => void;
  const pending = new Promise<Route>((resolve) => {
    hold = resolve;
  });
  await page.route(path, hold, { times: 1 });
  const viewer = { ...(await (await me).json()), role: 'viewer' };
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: viewer }));
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await sql.press('s');
  const late = await pending;
  await expect(options).toHaveCount(0);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page).toHaveURL('/reports');
  const { cursor } = late.request().postDataJSON();
  await late.fulfill({
    json: { from: cursor, to: cursor, items: [{ label: 'hidden_table', insert: 'hidden_table' }] },
  });
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText('hidden_table')).toHaveCount(0);
});

test('@G02 № 087 DemoHTTP защищает URL, заголовки и режим секрета до возврата к базе', async ({
  page,
}) => {
  await detail(page);
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({
      json: {
        ...existing,
        name: 'DemoHTTP',
        kind: 'http',
        properties: { base_url: host, auth: 'bearer' },
      },
      headers: { ETag: '"v1"' },
    }),
  );
  await page.goto(card);
  const back = button(page, 'К списку подключений');
  const url = field(page, 'base_url');
  await url.fill(host + '/new');
  await back.click();
  await button(page, 'Остаться').click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(url).toHaveValue(host + '/new');
  await url.fill(host);
  await expect(url).toHaveValue(host);
  await button(page, 'Добавить заголовок').click();
  await back.click();
  await button(page, 'Остаться').click();
  await button(page, 'Удалить заголовок 1').click();
  const action = field(page, 'http_credential');
  await action.selectOption('clear');
  await back.click();
  await button(page, 'Остаться').click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await field(page, 'auth').selectOption('bearer');
  await back.click();
  await expect(page).toHaveURL('/connections');
});

test('@G16 ссылка Prism защищает изменения формы подключения', async ({ page }) => {
  await detail(page);
  await page.route('**/api/v1/home', (r) => r.fulfill({ json: { pinned: [], recent: [] } }));
  await page.goto('/connections/new');
  const name = field(page, 'name');
  await name.fill('DemoHTTP');
  const prism = page.getByRole('link', { name: 'Prism', exact: true });
  await prism.click();
  await button(page, 'Остаться').click();
  await expect(name).toHaveValue('DemoHTTP');
  await prism.click();
  await button(page, 'Уйти без сохранения').click();
  await expect(page).toHaveTitle('Главная — Prism');
});

test('@G02 № 087 имя нового подключения переживает отмену перехода и перезагрузки', async ({
  page,
}) => {
  await detail(page);
  await page.goto('/connections');
  await page.getByRole('link', { name: 'Создать подключение' }).click();
  const name = field(page, 'name');
  await name.fill('DemoHTTP');
  await accountLink(page, 'Пароль');
  await button(page, 'Остаться').click();
  const warning = page.waitForEvent('dialog');
  await page.evaluate(() => setTimeout(() => location.reload(), 0));
  const dialog = await warning;
  expect(dialog.type()).toBe('beforeunload');
  await dialog.dismiss();
  await expect(name).toHaveValue('DemoHTTP');
  await page.goBack();
  await button(page, 'Уйти без сохранения').click();
  await expect(page).toHaveURL('/connections');
});

test('@G02 № 087 незавершённое число защищено до очистки поля', async ({ page }) => {
  await detail(page);
  await page.goto('/connections/new');
  const limit = field(page, 'max_conns');
  const back = button(page, 'К списку подключений');
  await limit.press('-');
  await back.click();
  await button(page, 'Остаться').click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await limit.press('End');
  await limit.press('5');
  await expect(limit).toHaveValue('-5');
  await limit.press('Backspace');
  await limit.press('Backspace');
  await back.click();
  await expect(page).toHaveURL('/connections');
});

for (const path of ['/connections/new', card]) {
  test('@G02 № 087 повтор проверки сохраняет поля ' + path, async ({ page }) => {
    await detail(page);
    await page.goto(path);
    const input = field(page, path === card ? 'url' : 'name');
    const value = path === card ? host : 'DemoHTTP';
    await input.fill(value);
    await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 503, json: {} }), {
      times: 1,
    });
    await page.evaluate(() => window.dispatchEvent(new Event('focus')));
    await expect(input).toBeHidden();
    if (path === card)
      await page.route('**' + api + '/' + id, (r) =>
        r.fulfill({ json: { ...existing, revision: 2 }, headers: { ETag: '"v2"' } }),
      );
    if (path === card)
      await page.route('**' + api + '/' + id, (r) => r.fulfill({ status: 503, json: {} }), {
        times: 1,
      });
    await button(page, 'Повторить проверку').click();
    if (path === card) await button(page, 'Повторить загрузку').click();
    await expect(input).toHaveValue(value);
    if (path === card) {
      await expect(button(page, 'Применить перенос')).toBeVisible();
      await expect(button(page, 'Сохранить')).toBeDisabled();
    }
  });
}

test('@G11 отзыв вложенной Grafana и отчёта скрывает старый ввод, ссылки и сравнение', async ({
  page,
}) => {
  await session(page, 'editor');
  let revision = 1;
  let attached = true;
  const path = '**' + api + '/' + id;
  await page.route(path, (r) => {
    if (r.request().method() === 'PUT') revision++;
    return r.fulfill({
      headers: { ETag: '"v' + revision + '"' },
      json: {
        ...existing,
        revision,
        kind: 'prometheus',
        run_ids: [],
        actions: { ...existing.actions, use: attached },
        properties: attached
          ? { grafana: 'graf', datasource_uid: 'old-uid', timeout: 3 }
          : { timeout: 3 },
        usages: attached ? [usage] : [],
        affected_reports: [usage],
        secrets: { bearer_token: false },
      },
    });
  });
  await page.goto(card);
  await field(page, 'timeout').fill('4');
  await button(page, 'Сохранить').click();
  await expect(page.getByText('Подключение сохранено.')).toBeVisible();
  await expect(page.locator('main')).toContainText('Продажи');
  await field(page, 'datasource_uid').fill('draft-uid');
  attached = false;
  revision++;
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({ json: { connections: [], connection_schemas: schemas } }),
  );
  const refresh = page.waitForResponse(path);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await refresh;
  await expect(field(page, 'datasource_uid')).toHaveValue('');
  await expect(field(page, 'grafana')).toHaveValue('');
  await expect(page.getByText('Сравните изменения')).toHaveCount(0);
  await expect(page.locator('main')).not.toContainText('Продажи');
  await expect(page.locator('a[href*="' + reportID + '"]')).toHaveCount(0);
  await expect(button(page, 'Проверить сохранённое')).toHaveCount(0);
  await field(page, 'url').fill(host);
  revision++;
  const changed = page.waitForResponse(path);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await changed;
  await expect(page.getByText('Сравните изменения')).toBeVisible();
  await expect(button(page, 'Сохранить')).toBeDisabled();
});

test('@B02 № 085, 011 ошибка ввода снимает успех проверки сохранённого', async ({ page }) => {
  await detail(page);
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({
      json: {
        ...existing,
        name: 'DemoHTTP',
        kind: 'http',
        properties: { base_url: host },
        secrets: {},
      },
      headers: { ETag: '"original"' },
    }),
  );
  await page.route('**' + api + '/' + id + '/test', (r) =>
    r.fulfill({ json: { ok: true, latency_ms: 317 } }),
  );
  await page.goto(card);
  await field(page, 'base_url').fill('не адрес');
  await button(page, 'Проверить сохранённое').click();
  await expect(page.getByText(/Проверка пройдена/)).toBeVisible();
  await page.locator('button[value=check]').click();
  await expect(page.getByText(/Проверка пройдена/)).toHaveCount(0, { timeout: 1000 });
  await expect(field(page, 'base_url')).toBeFocused();
  await expect(button(page, 'Проверить подключение')).toBeVisible();
});

test('@B02 № 082, 083, 086 сохраняет открытые поля вида и требует URL', async ({ page }) => {
  await session(page);
  await page.goto('/connections/new');
  await field(page, 'name').fill('test');
  await field(page, 'max_conns').fill('9');
  await field(page, 'read_only').selectOption('false');
  await field(page, 'kind').selectOption('grafana');
  await page.locator('button[value=check]').click();
  await expect(field(page, 'url')).toBeFocused({ timeout: 1000 });
  await field(page, 'kind').selectOption('postgres');
  await expect(field(page, 'max_conns')).toHaveValue('9');
  await expect(field(page, 'read_only')).toHaveValue('false');
});

for (const theme of ['light', 'dark']) {
  test('@B02 № 012,013 проверка размеров и порядка действий ' + theme, async ({ page }) => {
    await session(page);
    await page.addInitScript((value) => localStorage.setItem('prism.theme', value), theme);
    await page.goto('/connections/new');
    const save = button(page, 'Сохранить'),
      check = button(page, 'Проверить подключение');
    await save.focus();
    await page.keyboard.press('Tab');
    await expect(check).toBeFocused();
    for (const [width, height] of [
      [360, 800],
      [768, 1024],
      [1280, 720],
      [1920, 1080],
    ] as const) {
      await page.setViewportSize({ width, height });
      await expect(check).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
        width,
      );
      const bounds = await check.boundingBox();
      expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(width);
      if (width === 360) expect(bounds!.height).toBeGreaterThanOrEqual(44);
      if (process.env.B02_CAPTURE)
        await page.screenshot({ path: process.env.B02_CAPTURE + '/' + theme + width + '.png' });
    }
  });
}
test('@B02 №061,084 переключение авторизации и создание общей без скрытых полей', async ({
  page,
}) => {
  await session(page);
  await page.goto('/connections/new');
  await field(page, 'kind').selectOption('http');
  await field(page, 'name').fill('DemoHTTP');
  await field(page, 'base_url').fill(host);
  await expect(field(page, 'token')).toHaveCount(0);
  await field(page, 'auth').selectOption('basic');
  await field(page, 'user').fill('reader');
  await field(page, 'password').fill('old-password');
  await field(page, 'auth').selectOption('header');
  await expect(field(page, 'password')).toHaveCount(0);
  await field(page, 'auth_header').fill('X-Test');
  await field(page, 'auth').selectOption('bearer');
  await expect(field(page, 'auth_header')).toHaveCount(0);
  await field(page, 'http_credential').selectOption('create');
  await field(page, 'http_credential.name').fill('Team');
  await field(page, 'token').fill(token);
  await page.route('**' + api + '/test', (r) => r.fulfill({ json: { ok: true, latency_ms: 2 } }));
  const request = page.waitForRequest('**' + api + '/test');
  await button(page, 'Проверить подключение').click();
  expect((await request).postDataJSON()).toEqual({
    kind: 'http',
    name: 'DemoHTTP',
    properties: { base_url: host, auth: 'bearer', headers: {} },
    http_credential: { action: 'create', name: 'Team', host: 'source.example', value: token },
  });
});

test('@B02 №010 перенос базы PostgreSQL сохраняет новый хост', async ({ page }) => {
  await session(page);
  let writes = 0;
  await page.route('**' + api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      writes++;
      return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
    }
    return r.fulfill({
      headers: { ETag: '"v' + writes + '"' },
      json: {
        ...existing,
        kind: 'postgres',
        revision: 1 + writes,
        properties: {},
        secrets: { dsn: true },
        postgres: {
          host: writes ? 'fresh' : 'old',
          port: 5432,
          database: 'demo',
          user: 'reader',
          sslmode: 'require',
          has_password: true,
        },
      },
    });
  });
  await page.goto(card);
  await field(page, 'database').fill('sales');
  await field(page, 'statement_timeout').fill('0.0001');
  await button(page, 'Сохранить').click();
  await expect(field(page, 'statement_timeout')).toBeFocused();
  expect(writes).toBe(0);
  await field(page, 'statement_timeout').clear();
  await button(page, 'Сохранить').click();
  await page.getByLabel('Вариант · База данных').selectOption('local');
  await button(page, 'Применить перенос').click();
  await expect(field(page, 'host')).toHaveValue('fresh');
  await expect(field(page, 'database')).toHaveValue('sales');
  expect(writes).toBe(1);
});

test('@B02 №083 возврат к исходному виду защищает ввод другого подключения', async ({ page }) => {
  await session(page);
  await page.goto('/connections/new');
  await field(page, 'kind').selectOption('grafana');
  await field(page, 'url').fill(host);
  await field(page, 'kind').selectOption('postgres');
  await button(page, 'К списку подключений').click();
  await button(page, 'Остаться').click();
  await field(page, 'kind').selectOption('grafana');
  await expect(field(page, 'url')).toHaveValue(host);
});

test('@B03 № 129 повтор HTTP-заголовка возвращает фокус на второе имя', async ({ page }) => {
  await session(page);
  const writes: Request[] = [];
  await page.route('**' + api, (route) => {
    writes.push(route.request());
    return route.abort();
  });
  await page.goto('/connections/new');
  await page.getByLabel('Вид', { exact: true }).selectOption('http');
  await field(page, 'name').fill('source');
  await field(page, 'base_url').fill('https://example.test');
  const names = field(page, 'headerName');
  for (const name of ['X-Review', 'x-review']) {
    await button(page, 'Добавить заголовок').click();
    await names.last().fill(name);
  }
  await button(page, 'Сохранить').click();
  await expect(names.nth(1)).toBeFocused();
  await expect(names.first()).toHaveValue('X-Review');
  expect(writes).toHaveLength(0);
});
