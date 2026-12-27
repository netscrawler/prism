import { expect, test, type Page } from '@playwright/test';
import { accountAction, accountLink } from './account-menu';
import { button } from './graph-fixture';

const id = '00000000-0000-4000-8000-000000000002';
const api = '/api/v1/secrets';

async function session(page: Page, role = 'admin') {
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

test('@B02 №004 авторизация доступна из подключений администратора', async ({ page }) => {
  await session(page);
  await page.route('**/api/v1/connections?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**' + api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/secrets/new');
  await accountLink(page, 'Подключения');
  await page.getByRole('link', { name: 'HTTP-авторизация', exact: true }).click();
  await expect(
    page
      .getByRole('navigation', { name: 'Навигация кабинета' })
      .getByRole('link', { name: 'Подключения' }),
  ).toHaveAttribute('aria-current', 'location');
  await page.getByRole('link', { name: 'Создать секрет' }).click();
  await expect(page).toHaveURL('/secrets/new');
});

test('@F33 каталог HTTP-секретов администратора', async ({ page }) => {
  await session(page);
  await page.route('**' + api + '*', (r) =>
    r.fulfill({ json: { items: [], total: 0, limit: 50, offset: 0 } }),
  );
  await page.goto('/secrets');
  await expect(page.getByRole('link', { name: 'Создать секрет' })).toBeVisible();
});

const card = '/secrets/' + id;
const report = '00000000-0000-4000-8000-000000000003';
const run = '00000000-0000-4000-8000-000000000004';
const marker = 'fixture-private-33';
const secret = {
  actions: { view: true, use: true, edit: true, manage: true },
  id,
  name: 'tracker',
  host: 'api.example:8443',
  revision: 1,
  updated_at: '2026-12-10T12:15:00Z',
  updated_by: { id, login: 'author' },
  usages: [{ report_id: report, report_name: 'Продажи', archived: true, node_ids: ['sales_http'] }],
  run_ids: [run],
};
const confirmation = (page: Page) =>
  page.getByRole('checkbox', { name: 'Подтверждаю замену для всех потребителей' });
const field = (page: Page, name: string) => page.locator('form [name="' + name + '"]');

test('@B02 №004 @F33 редактор видит зависимости и возвращается к поиску без прав записи', async ({
  page,
}) => {
  await session(page, 'editor');
  await page.route('**/api/v1/connections?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('kind')).toBe('http');
    const items =
      params.get('offset') === '0'
        ? [{ id: report, name: 'Другой', http_credential: { linked: true } }]
        : [{ id, name: 'DemoHTTP', http_credential: { linked: true, id } }];
    return r.fulfill({ json: { items, total: 2 } });
  });
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({
      json: { ...secret, actions: { view: true, use: false, edit: false, manage: false } },
      headers: { ETag: '"v1"' },
    }),
  );
  await page.route('**' + api + '*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('limit')).toBe('50');
    expect(params.get('offset')).toBe('0');
    return r.fulfill({
      json: { items: params.has('q') ? [secret] : [], total: params.has('q') ? 1 : 0 },
    });
  });
  await page.goto('/secrets');
  await expect(page.getByRole('link', { name: 'Создать секрет' })).toBeVisible();
  const search = page.getByRole('searchbox');
  await search.fill('track');
  const link = page.getByRole('link', { name: secret.name, exact: true });
  await link.click();
  await expect(page).toHaveURL(card);
  const main = page.locator('main');
  for (const text of ['author', secret.host, 'sales_http', /архив/i])
    await expect(main).toContainText(text);
  await expect(page.locator('a[href="/reports/' + report + '/edit"]')).toContainText('Продажи');
  await expect(main.getByRole('link', { name: 'DemoHTTP' })).toHaveAttribute(
    'href',
    '/connections/' + id,
  );
  await expect(main).not.toContainText('Другой');
  await expect(page.locator('a[href="/runs/' + run + '"]')).toBeVisible();
  await expect(page.locator('input[type=password]')).toHaveCount(0);
  await expect(page.getByRole('button', { name: /Заменить|Удалить/ })).toHaveCount(0);
  await page.getByText('К секретам', { exact: true }).click();
  await expect(search).toHaveValue('track');
  await expect(link).toBeFocused();
  await expect(page).toHaveURL('/secrets');
});

test('@B02 №004 @F33 прямой переход зрителя не запрашивает секреты', async ({ page }) => {
  await session(page, 'viewer');
  await page.route('**/api/v1/reports*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  const requests: string[] = [];
  page.on('request', (req) => {
    if (req.url().includes(api)) requests.push(req.url());
  });
  for (const path of ['/secrets', '/secrets/new', card]) {
    await page.goto(path);
    await expect(page).toHaveURL('/reports');
    await expect(
      page.getByText('Подключения доступны редакторам и администраторам.'),
    ).toBeVisible();
  }
  await expect(page.locator('a[href="/secrets"]')).toHaveCount(0);
  expect(requests).toEqual([]);
});

async function checkClosed(page: Page) {
  const exposed = await page.evaluate(async (token) => {
    const data = [
      location.href,
      history.state,
      localStorage,
      sessionStorage,
      document.body.outerHTML,
      Array.from(document.querySelectorAll('input'), (input) => input.value),
    ];
    for (const name of await caches.keys()) {
      const cache = await caches.open(name);
      for (const request of await cache.keys()) {
        data.push(request.url, await (await cache.match(request))?.text());
      }
    }
    return JSON.stringify(data).includes(token);
  }, marker);
  expect(exposed).toBe(false);
}

test('@G01 № 053 исправление хоста сохраняет ошибку значения секрета', async ({ page }) => {
  await session(page);
  await page.route('**' + api, (r) =>
    r.fulfill({
      status: 422,
      json: {
        error: 'validation_failed',
        fields: [
          { path: '/host', code: 'secret_host_conflict', message: marker },
          { field: 'value', code: 'invalid', message: marker },
        ],
      },
    }),
  );
  await page.goto('/secrets/new');
  const host = field(page, 'host');
  const value = field(page, 'value');
  await button(page, 'Создать').click();
  await field(page, 'name').fill(secret.name);
  await expect(field(page, 'name')).toHaveAttribute('aria-invalid', 'false');
  await expect(host).toHaveAttribute('aria-invalid', 'true');
  await expect(value).toHaveAttribute('aria-invalid', 'true');
  await host.fill(secret.host);
  await value.fill(marker);
  await button(page, 'Создать').click();
  await expect(host).toHaveAccessibleDescription(/Хост несовместим/);
  await expect(value).toHaveAttribute('aria-invalid', 'true');
  await host.fill('api.example');
  await expect(host).toHaveAttribute('aria-invalid', 'false');
  await expect(value).toHaveAttribute('aria-invalid', 'true');
  await expect(value).toHaveAccessibleDescription(/65536 байт/);
  await expect(page.locator('main')).not.toContainText(marker);
  await value.fill('replacement');
  await expect(page.getByRole('alert')).toHaveCount(0);
});

test('@B02 №004 @F33 создание и совместная замена, несовместимый хост и очистка ввода', async ({
  page,
}) => {
  await session(page);
  const leaks: string[] = [];
  page.on('console', (msg) => {
    if (msg.text().includes(marker)) leaks.push('console');
  });
  page.on('request', (req) => {
    if (req.url().includes(marker) || JSON.stringify(req.headers()).includes(marker))
      leaks.push('url or headers');
    if (
      req.postData()?.includes(marker) &&
      ![api, api + '/' + id].includes(new URL(req.url()).pathname)
    )
      leaks.push('body');
  });
  const record = { ...secret };
  const writes: string[] = [];
  await page.route('**' + api, (r) => {
    const req = r.request();
    expect(req.method()).toBe('POST');
    expect(req.postDataJSON()).toEqual({ name: secret.name, host: secret.host, value: marker });
    expect(req.headers()['x-csrf-token']).toBe('csrf');
    writes.push('POST');
    return r.fulfill({ status: 201, json: record, headers: { ETag: '"v1"' } });
  });
  await page.route('**' + api + '/' + id, (r) => {
    const req = r.request();
    if (req.method() === 'GET')
      return r.fulfill({ json: record, headers: { ETag: '"v' + record.revision + '"' } });
    expect(req.method()).toBe('PUT');
    expect(req.headers()['if-match']).toBe('"v1"');
    expect(req.headers()['x-csrf-token']).toBe('csrf');
    writes.push('PUT');
    const host = writes.length === 2 ? 'other.example' : 'api.example';
    expect(req.postDataJSON()).toEqual({ host, value: ' ' + marker + ' ' });
    if (writes.length === 2)
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [{ path: '/host', code: 'secret_host_conflict', message: marker }],
        },
      });
    record.host = host;
    record.revision++;
    return r.fulfill({ json: record, headers: { ETag: '"v2"' } });
  });
  await page.goto('/secrets/new');
  const host = field(page, 'host');
  const value = field(page, 'value');
  await field(page, 'name').fill(secret.name);
  await expect(value).toHaveAttribute('type', 'password');
  await host.fill('https://' + secret.host);
  await value.fill(marker);
  await button(page, 'Создать').click();
  await expect(host).toHaveAttribute('aria-invalid', 'true');
  await expect(value).toHaveValue(marker);
  expect(writes).toEqual([]);
  await host.fill(secret.host);
  await button(page, 'Создать').click();
  await expect(page).toHaveURL(card);
  await expect(value).toHaveValue('');
  await checkClosed(page);
  await host.fill('other.example');
  await value.fill(' ' + marker + ' ');
  await expect(button(page, 'Заменить')).toBeDisabled();
  await confirmation(page).check();
  await button(page, 'Заменить').click();
  await expect(host).toHaveAttribute('aria-invalid', 'true');
  await expect(page.locator('main')).not.toContainText(marker);
  await expect(value).toHaveValue(' ' + marker + ' ');
  await host.fill('api.example');
  await expect(button(page, 'Заменить')).toBeDisabled();
  await confirmation(page).check();
  await button(page, 'Заменить').click();
  await expect(value).toHaveValue('');
  await expect(host).toHaveValue(record.host);
  expect(writes).toEqual(['POST', 'PUT', 'PUT']);
  await checkClosed(page);
  await page.reload();
  await expect(host).toHaveValue(record.host);
  await expect(page.getByText('Секрет создан.')).toHaveCount(0);
  expect(leaks).toEqual([]);
});

for (const [status, error] of [
  [409, 'version_conflict'],
  [428, 'if_match_required'],
] as const) {
  test(
    '@B02 №004 @G02 № 087 @F33 перенос на новую ревизию после ' +
      status +
      ' требует повторной команды',
    async ({ page }) => {
      await session(page);
      const matches: string[] = [];
      const record = { ...secret };
      await page.route('**' + api + '/' + id, (r) => {
        const req = r.request();
        if (req.method() === 'GET')
          return r.fulfill({ json: record, headers: { ETag: '"v' + record.revision + '"' } });
        matches.push(req.headers()['if-match']!);
        record.revision++;
        if (matches.length === 1) {
          record.host = 'server.example';
          return r.fulfill({ status, json: { error } });
        }
        expect(req.postDataJSON()).toEqual({ host: 'new.example', value: marker });
        record.host = 'new.example';
        return r.fulfill({ json: record, headers: { ETag: '"v3"' } });
      });
      await page.goto(card);
      await field(page, 'host').fill('new.example');
      await field(page, 'value').fill(marker);
      await expect(button(page, 'Заменить')).toBeDisabled();
      await confirmation(page).check();
      await button(page, 'Заменить').click();
      await expect(page.locator('main')).toContainText('server.example');
      await expect(field(page, 'host')).toHaveValue('new.example');
      await expect(field(page, 'value')).toHaveValue(marker);
      await button(page, 'Перенести изменения').click();
      await expect(confirmation(page)).not.toBeChecked();
      await button(page, 'К секретам').click();
      await button(page, 'Остаться').click();
      await expect(field(page, 'value')).toHaveValue(marker);
      expect(matches).toEqual(['"v1"']);
      await expect(button(page, 'Заменить')).toBeDisabled();
      await confirmation(page).check();
      await button(page, 'Заменить').click();
      await expect(field(page, 'value')).toHaveValue('');
      expect(matches).toEqual(['"v1"', '"v2"']);
    },
  );
}

test('@G02 № 087 @F33 удаление после снятия зависимостей возвращает на предыдущую страницу', async ({
  page,
}) => {
  await session(page);
  let total = 51;
  let deletes = 0;
  await page.route('**' + api + '*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    const items =
      params.get('offset') === '50'
        ? total === 51
          ? [secret]
          : []
        : [{ ...secret, id: report, name: 'first' }];
    return r.fulfill({ json: { items, total } });
  });
  await page.route('**' + api + '/' + id, (r) => {
    const req = r.request();
    if (req.method() === 'GET')
      return r.fulfill({ json: { ...secret, usages: [], run_ids: [] }, headers: { ETag: '"v1"' } });
    expect(req.method()).toBe('DELETE');
    expect(req.headers()['if-match']).toBe('"v1"');
    deletes++;
    if (deletes === 1)
      return r.fulfill({
        status: 409,
        json: {
          error: 'resource_in_use',
          truncated: true,
          dependencies: [
            { type: 'report', id: report },
            { type: 'run', id: run },
          ],
        },
      });
    total--;
    return r.fulfill({ status: 204 });
  });
  await page.goto('/secrets');
  await button(page, 'Далее').click();
  await page.getByRole('link', { name: secret.name, exact: true }).click();
  async function remove() {
    await button(page, 'Удалить').click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toContainText(secret.name);
    await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
    await button(page, 'Удалить секрет').click();
  }
  await field(page, 'value').fill(marker);
  await remove();
  await expect(page.locator('a[href="/reports/' + report + '/edit"]')).toBeVisible();
  await expect(page.locator('a[href="/runs/' + run + '"]')).toBeVisible();
  await expect(page.locator('main')).toContainText(/не все|неполный/);
  expect(deletes).toBe(1);
  await expect(field(page, 'value')).toHaveValue(marker);
  await remove();
  await expect(page).toHaveURL('/secrets');
  await expect(page.getByRole('link', { name: 'first' })).toBeVisible();
  expect(deletes).toBe(2);
});

test('@G02 № 087 @F33 возврат по истории и отзыв роли не восстанавливают секрет', async ({
  page,
}) => {
  await session(page);
  await page.route('**' + api + '*', (r) => r.fulfill({ json: { items: [secret], total: 1 } }));
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({ json: secret, headers: { ETag: '"v1"' } }),
  );
  await page.goto('/secrets');
  await page.getByRole('link', { name: secret.name, exact: true }).click();
  await field(page, 'value').fill(marker);
  await page.evaluate(() => {
    window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true }));
    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
  });
  await expect(field(page, 'value')).toBeEnabled();
  await expect(field(page, 'value')).toHaveValue('');
  await field(page, 'value').fill(marker);
  await page.goBack();
  await button(page, 'Уйти без сохранения').click();
  await expect(page.getByRole('searchbox')).toBeVisible();
  await checkClosed(page);
  await page.goForward();
  await expect(field(page, 'value')).toHaveValue('');
  await field(page, 'value').fill(marker);
  await button(page, 'К секретам').click();
  await expect(button(page, 'Остаться')).toBeFocused();
  await session(page, 'editor');
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({
      json: { ...secret, actions: { view: true, use: false, edit: false, manage: false } },
      headers: { ETag: '"v1"' },
    }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.locator('input[type=password]')).toHaveCount(0);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.locator('main')).toContainText('sales_http');
  await checkClosed(page);
});

test('@F33 лимит задан в байтах UTF-8, конфликт имени сохраняет ввод', async ({ page }) => {
  await session(page);
  const limit = 'я'.repeat(32768);
  let attempts = 0;
  await page.route('**' + api, (r) => {
    attempts++;
    expect(r.request().postDataJSON().value).toBe(limit);
    return r.fulfill({ status: 409, json: { error: 'secret_name_conflict' } });
  });
  await page.goto('/secrets/new');
  const name = field(page, 'name');
  const value = field(page, 'value');
  await name.fill(secret.name);
  await field(page, 'host').fill(secret.host);
  await value.fill(limit + 'x');
  await button(page, 'Создать').click();
  await expect(value).toHaveAttribute('aria-invalid', 'true');
  expect(attempts).toBe(0);
  await value.fill(limit);
  await button(page, 'Создать').click();
  await expect(name).toHaveAttribute('aria-invalid', 'true');
  await expect(value).toHaveValue(limit);
  expect(attempts).toBe(1);
});

for (const status of [201, 503]) {
  test(`@F33 после неопределённого POST (${status}) сверяет только отправленное имя`, async ({
    page,
  }) => {
    await session(page);
    let writes = 0;
    await page.route('**' + api + '*', (r) => {
      if (r.request().method() === 'POST') {
        writes++;
        return r.fulfill({ status, contentType: 'application/json', body: '' });
      }
      expect(new URL(r.request().url()).searchParams.get('q')).toBe(secret.name);
      return r.fulfill({ json: { items: [secret], total: 1 } });
    });
    await page.goto('/secrets/new');
    const name = field(page, 'name');
    await name.fill(secret.name);
    await field(page, 'host').fill(secret.host);
    await field(page, 'value').fill(marker);
    await button(page, 'Создать').click();
    const link = page.getByRole('link', { name: 'Открыть секрет' });
    await expect(link).toHaveAttribute('href', card);
    await name.fill('other');
    await expect(link).toHaveCount(0);
    await expect(field(page, 'value')).toHaveValue(marker);
    expect(writes).toBe(1);
  });
}

test('@G02 № 087 уход из новой формы секрета с частичным вводом', async ({ page }) => {
  await session(page);
  await page.route('**' + api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/secrets/new');
  await field(page, 'name').fill(secret.name);
  await field(page, 'host').fill(secret.host);
  await button(page, 'К секретам').click();
  await button(page, 'Остаться').click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(field(page, 'name')).toHaveValue(secret.name);
  await expect(field(page, 'host')).toHaveValue(secret.host);
  await field(page, 'name').fill('');
  await field(page, 'host').fill('');
  await field(page, 'value').fill(marker);
  await button(page, 'К секретам').click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.getByRole('dialog')).not.toContainText(marker);
  await button(page, 'Уйти без сохранения').click();
  await expect(page).toHaveURL('/secrets');
  await expect(page.getByRole('searchbox')).toBeVisible();
  await checkClosed(page);
});

test('@G02 № 042 переход назад заменяет запрос выхода и не завершает сеанс', async ({ page }) => {
  await session(page);
  await page.route('**' + api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/secrets');
  await page.getByRole('link', { name: 'Создать секрет' }).click();
  await field(page, 'name').fill(secret.name);
  await accountAction(page, 'Выйти');
  await expect(button(page, 'Остаться')).toBeFocused();
  await page.goBack();
  await page.keyboard.press('Escape');
  await expect(page.locator('dialog[open]')).toHaveCount(0);
  await expect(field(page, 'name')).toHaveValue(secret.name);
});

test('@G02 № 087 сбой проверки сессии скрывает форму и сохраняет ввод при повторе', async ({
  page,
}) => {
  await session(page);
  await page.goto('/secrets/new');
  const name = field(page, 'name');
  await name.fill(secret.name);
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 503, json: {} }), { times: 1 });
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(name).toBeHidden();
  await button(page, 'Повторить проверку').click();
  await expect(name).toHaveValue(secret.name);
  await button(page, 'К секретам').click();
  await expect(button(page, 'Остаться')).toBeFocused();
});

test('@G02 № 087 повтор проверки сохраняет замену, запись отменяет запрос выхода', async ({
  page,
}) => {
  await session(page);
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**' + api + '/' + id, async (r) => {
    if (r.request().method() === 'PUT') await wait;
    await r.fulfill({ json: secret, headers: { ETag: '"v1"' } });
  });
  await page.goto(card);
  const input = field(page, 'value');
  await input.fill(marker);
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 503, json: {} }), { times: 1 });
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await page.route('**' + api + '/' + id, (r) => r.fulfill({ status: 503, json: {} }), {
    times: 1,
  });
  await button(page, 'Повторить проверку').click();
  await button(page, 'Повторить загрузку').click();
  await expect(input).toHaveValue(marker);
  await expect(button(page, 'Заменить')).toBeDisabled();
  await confirmation(page).check();
  await button(page, 'Заменить').click();
  await accountAction(page, 'Выйти');
  await expect(button(page, 'Остаться')).toBeFocused();
  release();
  await expect(input).toHaveValue('');
  await input.fill('next');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await button(page, 'К секретам').click();
  await button(page, 'Остаться').click();
  await expect(input).toHaveValue('next');
});

test('@G02 № 087 отказ чтения не повторяется после проверки прежней роли', async ({ page }) => {
  await session(page);
  let reads = 0;
  await page.route('**' + api + '/' + id, (r) => {
    reads++;
    if (reads === 2) return r.fulfill({ status: 403, json: { error: 'forbidden' } });
    return r.fulfill({ json: secret, headers: { ETag: '"v1"' } });
  });
  await page.goto(card);
  await field(page, 'value').fill(marker);
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 503, json: {} }), { times: 1 });
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await button(page, 'Повторить проверку').click();
  await expect(
    page.getByText('Недостаточно прав для этого действия.', { exact: true }).first(),
  ).toBeVisible();
  await expect(field(page, 'value')).toHaveCount(0);
  await button(page, 'Повторить загрузку').click();
  await expect(field(page, 'value')).toHaveValue('');
  expect(reads).toBe(3);
});
