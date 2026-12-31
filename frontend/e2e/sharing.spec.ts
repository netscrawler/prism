import { ownerRights } from './report-rights';
import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { expect, test, type Page } from '@playwright/test';
import { contracts } from './contracts';

const id = '00000000-0000-4000-8000-000000000002';
const path = '/reports/' + id;
const api = '/api/v1' + path;
const view = 'Все пользователи · Просматривать';
const none = { view: false, use: false, edit: false };
const token = 'A'.repeat(43);
const url = '/api/v1/public/report/' + token;
const downloads = ['pdf', 'csv'].map((format) => ({ format, url: url + '?download=' + format }));
const publication = { id, url, downloads };
const groups = ['Продажи', 'Склад', 'Бухгалтерия'].map((name, i) => ({
  name,
  id: id.slice(0, -1) + (i + 1),
}));
const link = {
  id,
  author_id: id,
  author_login: 'anna',
  created_at: '2026-01-01T10:00:00Z',
  expires_at: null,
  revoked_at: null,
  status: 'active',
};

async function setup(page: Page, publish = false) {
  const writes: string[] = [];
  const report = {
    id,
    ...ownerRights,
    dsl: { schema_version: 2, name: 'Sales', title: 'Продажи', active: true, nodes: [] },
    active: true,
    archived: false,
    version: 3,
    revision: 7,
    access: {
      owner_id: id,
      owner: { view: true, use: true, edit: true },
      everyone: { ...none, view: true },
      groups: none,
      group_ids: groups.slice(0, 2).map((g) => g.id),
    },
    available_groups: groups,
  };
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id,
        login: 'anna',
        display_name: 'Анна Волкова',
        email: '',
        role: 'editor',
        source: 'local',
        permissions: publish ? ['publish_reports'] : [],
        groups: [],
        must_change_password: false,
        telegram_linked: false,
        personal_delivery: { email: null, telegram: null },
        csrf_token: 'csrf',
        report_timezone: 'Europe/Moscow',
      },
    }),
  );
  await page.route('**' + api + '/access', (r) =>
    r.fulfill({
      json: {
        ...report.access,
        revision: report.revision,
        available_groups: report.available_groups,
        available_owners: [
          { id, name: 'Анна' },
          { id: groups[0]!.id, name: 'Иван' },
        ],
      },
      headers: { ETag: '"report:' + id + ':' + report.revision + '"' },
    }),
  );
  await page.route('**' + api, (r) =>
    r.fulfill({ json: report, headers: { ETag: '"report:' + id + ':' + report.revision + '"' } }),
  );
  await page.route('**' + api + '/links', (r) => r.fulfill({ json: { items: [link] } }));
  page.on('request', (req) => {
    if (req.method() !== 'GET') writes.push(req.method() + ' ' + new URL(req.url()).pathname);
  });
  return { report, writes };
}

test('@UX01.05 из публичных ссылок и доступа можно вернуться к выбранной версии', async ({
  page,
}) => {
  const { report } = await setup(page);
  Object.assign(report.dsl, {
    nodes: [{ id: 'out', component: 'snk.report', properties: { formats: ['html'] } }],
  });
  const versions = path + '/dashboards/out/versions';
  const snapshot = versions + '/' + id;
  await page.route('**/api/v1' + versions, (r) =>
    r.fulfill({ json: [{ run_id: id, created_at: link.created_at, period: null, params: {} }] }),
  );
  await page.route('**/api/v1' + snapshot, (r) =>
    r.fulfill({ contentType: 'text/html; charset=utf-8', body: 'Снимок' }),
  );
  await page.goto(snapshot);
  const body = page.frameLocator('iframe').locator('body');
  await expect(body).toHaveText('Снимок');
  await page.getByRole('button', { name: 'Редактировать' }).click();
  await page.getByRole('menuitem', { name: 'Публичные ссылки' }).click();
  const back = page.getByRole('link', { name: 'К отчёту' });
  await expect(back).toHaveAttribute('href', snapshot);
  await page.getByRole('link', { name: 'Доступ', exact: true }).click();
  await expect(page).toHaveURL(path + '/access');
  await back.click();
  await expect(page).toHaveURL(snapshot);
  await expect(body).toHaveText('Снимок');
});

test('@F30 редактор меняет группы при all=true и отзывает без права публикации', async ({
  page,
}) => {
  const { report, writes } = await setup(page);
  await page.route('**' + api + '/access', (r) => {
    if (r.request().method() === 'GET') return r.fallback();
    expect(r.request().headers()['if-match']).toBe('"report:' + id + ':7"');
    expect(r.request().headers()['x-csrf-token']).toBe('csrf');
    expect(r.request().postDataJSON()).toEqual({
      ...report.access,
      group_ids: [groups[0]!.id, groups[2]!.id],
    });
    report.access = r.request().postDataJSON();
    report.revision++;
    return r.fulfill({ status: 204 });
  });
  await page.goto(path + '/access');
  await page.getByLabel('Склад').uncheck();
  await page.getByLabel('Бухгалтерия').check();
  await page.getByRole('button', { name: 'Сохранить доступ' }).click();
  await expect(page.getByRole('button', { name: 'Сохранить доступ' })).toBeDisabled();
  await page.getByLabel(view).uncheck();
  await expect(page.getByText(/вернуть/i)).toBeVisible();
  await page.getByRole('link', { name: 'Публичные ссылки' }).click();
  await page.getByRole('button', { name: 'Уйти без сохранения' }).click();
  await expect(page.getByRole('button', { name: 'Создать ссылку' })).toHaveCount(0);
  await page.route('**/api/v1/links/' + id, (r) => r.fulfill({ status: 204 }));
  await page.getByRole('button', { name: 'Отозвать' }).click();
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: 'Отозвать' }).click();
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /Отозвать/ })
    .click();
  await expect.poll(() => writes).toEqual(['PUT ' + api + '/access', 'DELETE /api/v1/links/' + id]);
});

test('@F40 после возврата фокуса удалённая группа не попадает в сохранённый доступ', async ({
  page,
}) => {
  const { report } = await setup(page);
  await page.goto(path + '/access');
  await page.getByLabel('Склад').uncheck();
  await page.getByLabel('Бухгалтерия').check();

  report.available_groups = groups.slice(0, 2);
  const refreshed = page.waitForResponse('**' + api + '/access');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await refreshed;
  await expect(page.getByLabel('Продажи', { exact: true })).toBeChecked();
  await expect(page.getByLabel('Склад')).not.toBeChecked();
  await expect(page.getByRole('main')).not.toContainText(groups[2]!.id);
  await expect(page.getByRole('button', { name: 'Сохранить доступ' })).toBeDisabled();
  await page.getByLabel('Недоступная группа № 1').click();
  await page.route('**' + api + '/access', (r) => {
    if (r.request().method() === 'GET') return r.fallback();
    expect(r.request().headers()['if-match']).toBe('"report:' + id + ':7"');
    expect(r.request().postDataJSON()).toEqual({ ...report.access, group_ids: [groups[0]!.id] });
    report.access = r.request().postDataJSON();
    report.revision++;
    return r.fulfill({ status: 204 });
  });
  await page.getByRole('button', { name: 'Сохранить доступ' }).click();
  await expect(page.getByText('Доступ сохранён.')).toBeVisible();
});

test('@F30 выпуск с подтверждением, однократное копирование и потеря ответа', async ({
  page,
  context,
}) => {
  const { writes } = await setup(page, true);
  const requests: string[] = [];
  page.on('request', (req) => requests.push(req.url()));
  await context.grantPermissions(['clipboard-write', 'clipboard-read']);
  let finish!: () => void;
  const wait = new Promise<void>((resolve) => {
    finish = resolve;
  });
  let reads = 0;
  const bodies: unknown[] = [];
  await page.route('**' + api + '/links', async (r) => {
    if (r.request().method() === 'GET') {
      reads++;
      if (reads === 2) await wait;
      return r.fulfill({ json: { items: bodies.length ? [link] : [] } });
    }
    bodies.push(r.request().postDataJSON());
    return bodies.length === 1 ? r.fulfill({ status: 201, json: publication }) : r.abort();
  });
  await page.goto(path + '/links');
  const create = page.getByRole('button', { name: 'Создать ссылку' });
  const confirm = page.getByRole('dialog').getByRole('button', { name: 'Создать' });
  const expiry = page.getByLabel(/Действует до/);
  await expiry.fill('2000-01-01T10:00');
  await expect(create).toBeDisabled();
  await page.getByLabel('Бессрочно').check();
  await create.click();
  await page.keyboard.press('Escape');
  expect(writes).toEqual([]);
  await create.click();
  await confirm.click();
  const address = page.getByLabel('Просмотр', { exact: true });
  await expect(address).toBeFocused();
  for (const [label, path] of [
    ['Просмотр', url],
    ['Скачать PDF', downloads[0]!.url],
    ['Скачать CSV', downloads[1]!.url],
  ] as const) {
    const expected = new URL(path, page.url()).href;
    await expect(page.getByLabel(label, { exact: true })).toHaveValue(expected);
    await page.getByRole('button', { name: 'Копировать адрес «' + label + '»' }).click();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(expected);
  }
  await page.getByRole('button', { name: 'Скрыть' }).click();
  await expect(page.getByRole('textbox', { name: /Просмотр|Скачать/ })).toHaveCount(0);
  finish();
  await expect(create).toBeFocused();
  await page.reload();
  await expect(page.getByText('anna', { exact: true }).first()).toBeVisible();
  await expect(address).toHaveCount(0);
  expect(
    await page.evaluate(() => JSON.stringify([localStorage, sessionStorage, history.state])),
  ).not.toContain(token);
  await expiry.fill('2099-01-01T10:00');
  await create.click();
  const before = reads;
  await confirm.click();
  await expect(page.getByText(/Ответ не получен/)).toBeVisible();
  await expect.poll(() => reads).toBeGreaterThan(before);
  expect(bodies).toEqual([
    { confirm: true, expires_at: null },
    {
      confirm: true,
      expires_at: await page.evaluate(() => new Date('2099-01-01T10:00').toISOString()),
    },
  ]);
  expect(requests.some((r) => r.includes(token))).toBe(false);
});

test('@R06 не показывает адрес скачивания с чужим токеном и не повторяет выпуск', async ({
  page,
}) => {
  const { writes } = await setup(page, true);
  await page.route('**' + api + '/links', (route) =>
    route.request().method() === 'GET'
      ? route.fulfill({ json: { items: [link] } })
      : route.fulfill({
          status: 201,
          json: {
            id,
            url,
            downloads: [
              { format: 'csv', url: '/api/v1/public/report/' + 'B'.repeat(43) + '?download=csv' },
            ],
          },
        }),
  );
  await page.goto(path + '/links');
  await page.getByLabel('Бессрочно').check();
  await page.getByRole('button', { name: 'Создать ссылку' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Создать' }).click();
  await expect(page.getByText(/Ответ не получен/)).toBeVisible();
  await expect(page.getByRole('textbox', { name: /Просмотр|Скачать/ })).toHaveCount(0);
  expect(writes).toEqual(['POST ' + api + '/links']);
});

test('@F30 выключенный, архивный и требующий ввода отчёт не публикуются', async ({ page }) => {
  const { report } = await setup(page, true);
  for (const [archived, active] of [
    [true, true],
    [false, false],
    [false, true],
  ] as const) {
    report.active = active;
    report.archived = archived;
    Object.assign(report.dsl, {
      active,
      parameters: active && !archived ? [{ name: 'q', type: 'string', required: true }] : [],
    });
    await page.goto(path + '/links');
    if (!active)
      await expect(
        page.getByText(/После выключения отчёта просмотр и скачивание остаются доступны/),
      ).toBeVisible();
    await expect(page.getByRole('button', { name: 'Отозвать' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Создать ссылку' })).toHaveCount(0);
  }
});

test('@F30 неизвестная публичная ссылка не открывает кабинет', async ({ request }) => {
  const result = await request.get('/api/v1/public/report/' + 'Z'.repeat(43), { maxRedirects: 0 });
  expect(result.status()).toBe(404);
  expect((await result.json()).error).toBe('not_found');
});

test('@F30 конфликт сохраняет выбор, снятый другим редактором флаг нельзя вернуть', async ({
  page,
}) => {
  const { report, writes } = await setup(page);
  await page.route('**' + api + '/access', (r) => {
    if (r.request().method() === 'GET') return r.fallback();
    report.access.everyone.view = false;
    report.revision++;
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await page.goto(path + '/access');
  await page.getByLabel('Склад').uncheck();
  await page.getByRole('button', { name: 'Сохранить доступ' }).click();
  await expect(page.getByText(/Конфликт ревизий/)).toBeVisible();
  await expect(page.getByText('Мой вариант').first()).toBeVisible();
  await page.getByLabel('Вариант · Группы').selectOption('local');
  await page.getByRole('button', { name: 'Применить перенос' }).click();
  await expect(page.getByLabel('Склад')).not.toBeChecked();
  await expect(page.getByLabel(view)).toBeDisabled();
  await expect(page.getByLabel(view)).not.toBeChecked();
  expect(report.access.group_ids).toHaveLength(2);
  expect(writes).toEqual(['PUT ' + api + '/access']);
});

for (const initial of [true, false]) {
  test(
    '@F30 смена all с ' + initial + ' обновляет ревизию и сохраняет текст черновика',
    async ({ page }) => {
      await contracts(page);
      const { report } = await setup(page, !initial);
      let finish!: () => void;
      const wait = new Promise<void>((resolve) => {
        finish = resolve;
      });
      report.access.everyone.view = initial;
      await page.route('**' + api + '/access', async (r) => {
        if (r.request().method() === 'GET') return r.fallback();
        if (initial) await wait;
        expect(r.request().postDataJSON()).toEqual({
          ...report.access,
          everyone: { ...none, view: !initial },
        });
        report.access.everyone.view = !initial;
        report.revision++;
        return r.fulfill({ status: 204 });
      });
      await page.goto(path + '/edit');
      const title = page.getByLabel('Заголовок', { exact: true });
      await title.fill('Черновик');
      await page.getByRole('link', { name: 'Доступ', exact: true }).click();
      await page.getByLabel(view).click();
      await page.getByRole('button', { name: 'Сохранить доступ' }).click();
      if (!initial) {
        await expect(page.getByText('Доступ сохранён.')).toBeVisible();
        await expect(page.getByText(/Версия 3 .*Ревизия 8/)).toBeVisible();
      }
      await page.getByRole('link', { name: 'В редактор' }).click();
      if (initial) {
        await page.getByRole('button', { name: 'Уйти без сохранения' }).click();
        await expect(title).toHaveValue('Черновик');
        const refreshed = page.waitForResponse((r) => r.url().endsWith(api));
        finish();
        await refreshed;
      }
      await expect(title).toHaveValue('Черновик');
      await expect(page.getByText(/Отчёт на сервере изменился/)).toHaveCount(0);
    },
  );
}

test('@F30 возврат фокуса во время выпуска блокирует повтор до обновления списка', async ({
  page,
}) => {
  const { writes } = await setup(page, true);
  let finish!: () => void;
  const wait = new Promise<void>((resolve) => {
    finish = resolve;
  });
  let created = false;
  await page.route('**' + api + '/links', async (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({ json: { items: created ? [link] : [] } });
    await wait;
    created = true;
    return r.fulfill({ status: 201, json: publication });
  });
  await page.goto(path + '/links');
  const create = page.getByRole('button', { name: 'Создать ссылку' });
  await page.getByLabel('Бессрочно').check();
  await create.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Создать' }).click();
  await expect.poll(() => writes.length).toBe(1);
  const me = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await me;
  await expect(page.getByLabel('Бессрочно')).toBeDisabled();
  finish();
  await expect(page.getByRole('button', { name: 'Отозвать' })).toBeEnabled();
  await expect(page.getByText(/Проверьте список/)).toBeVisible();
  await expect(page.getByLabel('Просмотр', { exact: true })).toHaveCount(0);
  expect(writes.length).toBe(1);
});

test('@F30 при исчезновении отчёта после выпуска скрывает и заголовок, и адрес', async ({
  page,
}) => {
  await setup(page, true);
  let missing = false;
  await page.route('**' + api + '/links', (r) => {
    if (r.request().method() === 'POST') {
      missing = true;
      return r.fulfill({
        status: 201,
        json: publication,
      });
    }
    return missing
      ? r.fulfill({ status: 404, json: { error: 'not_found' } })
      : r.fulfill({ json: { items: [] } });
  });
  await page.goto(path + '/links');
  await page.getByLabel('Бессрочно').check();
  await page.getByRole('button', { name: 'Создать ссылку' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Создать' }).click();
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.getByText('Продажи', { exact: true })).toHaveCount(0);
  await expect(page.getByLabel('Просмотр', { exact: true })).toHaveCount(0);
});

// Пути стенда по порядку — прежние HTML и CSV, отзыв, просмотр PDF + CSV до и после выключения (два отчёта).
// fetch вне трассировки Playwright, чтобы токены не попали в отчёт.
const fixtures = process.env.PRISM_E2E_PUBLIC_LINKS;
if (fixtures) {
  async function download(view: Response, query: string, format: string) {
    const file = await fetch(new URL(query, view.url), { redirect: 'error' });
    expect(file.status).toBe(200);
    expect(file.headers.get('content-type')).toContain(
      format === 'pdf' ? 'application/pdf' : 'text/csv',
    );
    const disposition = file.headers.get('content-disposition') ?? '';
    expect(/^attachment;.*filename\*?=.+/.test(disposition)).toBe(true);
    let data = Buffer.from(await file.arrayBuffer());
    if (format === 'pdf') {
      expect(data.subarray(0, 5).toString() === '%PDF-').toBe(true);
      // Временные метки двух расчётов PDF могут различаться.
      const text = spawnSync('pdftotext', ['-', '-'], { input: data });
      expect(text.status).toBe(0);
      data = text.stdout;
    }
    expect(data.includes('msk')).toBe(true);
    return { disposition, data };
  }

  test('@F30 публичная выдача HTML, файла и 410 без сессии', async ({ baseURL }) => {
    const paths: string[] = JSON.parse(readFileSync(fixtures, 'utf8'));
    expect(paths.length).toBe(5);
    const [html, csv, gone, active, inactive] = await Promise.all(
      paths.map(async (path) => {
        if (!/^\/api\/v1\/public\/report\/[A-Za-z0-9_-]{43}$/.test(path))
          throw Error('Неверный путь публичной ссылки');
        return fetch(new URL(path, baseURL), { redirect: 'error' });
      }),
    );
    expect(html?.status).toBe(200);
    expect(html?.headers.get('content-type')).toContain('text/html');
    expect((await html!.text()).includes('/live')).toBe(false);
    expect(csv?.status).toBe(200);
    expect(csv?.headers.get('content-type')).toContain('text/csv');
    expect((await csv!.text()).length).toBeGreaterThan(0);
    expect(gone?.status).toBe(410);
    for (const view of [active!, inactive!]) {
      expect(view.status).toBe(200);
      expect(view.headers.get('referrer-policy')).toBe('no-referrer');
      const body = await view.text();
      expect(body.includes('Скачать')).toBe(true);
      expect(body.includes('src="?content=html#prism-phone"')).toBe(true);
      const content = await fetch(new URL('?content=html', view.url), { redirect: 'error' });
      expect(content.status).toBe(200);
      expect(content.headers.get('content-type')).toContain('text/html');
      expect((await content.text()).includes('/live')).toBe(false);
      const links = [...body.matchAll(/<a [^>]*href="([^"]+)"[^>]*>([^<]+)<\/a>/g)];
      for (const format of ['csv', 'pdf']) {
        const query = '?download=' + format;
        const href = links.find(([, , label]) => label === format.toUpperCase())?.[1];
        if (href !== query) throw Error('Неверный адрес скачивания ' + format);
        const direct = await download(view, query, format);
        const fromView = await download(view, href, format);
        expect(fromView.disposition === direct.disposition).toBe(true);
        expect(fromView.data.equals(direct.data)).toBe(true);
      }
    }
  });
}

test('@G10 №106–107 итог учитывает общие права, переход защищён до сохранения', async ({
  page,
}) => {
  const { report, writes } = await setup(page, true);
  await page.route('**' + api + '/access', (r) => {
    if (r.request().method() === 'GET') return r.fallback();
    report.access = r.request().postDataJSON();
    report.revision++;
    return r.fulfill({ status: 204 });
  });
  await page.goto(path + '/links');
  await page.getByRole('link', { name: 'Доступ', exact: true }).click();
  await page.getByLabel('Выбранные группы · Использовать').check();
  await expect(page.getByText(/Просмотр остаётся у всех/)).toBeVisible();
  await expect(page.locator('dd').nth(1)).toHaveText('Просмотр результата · Запуск');
  await expect(page.getByText('Изменения доступа ещё не действуют.')).toBeVisible();
  for (const name of ['Публичные ссылки', 'К каталогу', 'Назад']) {
    if (name === 'Назад') await page.goBack();
    else await page.getByRole('link', { name }).click();
    await page.getByRole('button', { name: 'Остаться' }).click();
    await expect(page.getByLabel('Выбранные группы · Использовать')).toBeChecked();
  }
  expect(writes).toEqual([]);
  await page.getByLabel(view).uncheck();
  await expect(page.locator('dd').nth(1)).toHaveText('Запуск и свой результат');
  await page.getByRole('link', { name: 'К каталогу' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Сохранить доступ' }).click();
  await expect(page.getByText('Доступ сохранён.')).toBeVisible();
  expect(report.access.everyone.view).toBe(false);
  expect(report.access.groups.use).toBe(true);
});

test('@G10 при передаче отчёта бывший владелец теряет управление', async ({ page }) => {
  const { report, writes } = await setup(page);
  await page.route('**' + api + '/access', (r) => {
    if (r.request().method() === 'GET') return r.fallback();
    report.actions = { ...ownerRights.actions, manage: false };
    return r.fulfill({ status: 204 });
  });
  await page.goto(path + '/access');
  await page.getByRole('combobox', { name: 'Владелец' }).selectOption({ label: 'Иван' });
  await page.getByRole('button', { name: 'Сохранить доступ' }).click();
  await expect(page.getByRole('dialog')).toContainText('Иван');
  expect(writes).toEqual([]);
  await page.getByRole('button', { name: 'Передать отчёт' }).click();
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Публичные ссылки' })).toHaveCount(0);
  expect(writes).toEqual(['PUT ' + api + '/access']);
});

test('@G10 закрытая форма не восстанавливается после позднего ответа при прежней роли', async ({
  page,
}) => {
  const { report } = await setup(page);
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  let requests = 0;
  await page.route('**' + api + '/access', async (r) => {
    requests++;
    await wait;
    return r.fallback();
  });
  await page.goto(path + '/access');
  await expect.poll(() => requests).toBe(1);
  report.actions = { ...ownerRights.actions, manage: false };
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  release();
  await expect(page.getByRole('main')).not.toContainText('Продажи');
  await expect(page.getByRole('combobox')).toHaveCount(0);
});

test('@G10 отказ от правок не воскрешает их по Назад', async ({ page }) => {
  const { writes } = await setup(page);
  await page.goto(path + '/access');
  await page.getByLabel(view).uncheck();
  await page.getByRole('link', { name: 'Публичные ссылки' }).click();
  await page.getByRole('button', { name: 'Уйти без сохранения' }).click();
  await expect(page.getByRole('button', { name: 'Отозвать' })).toBeVisible();
  await page.goBack();
  await expect(page.getByLabel(view)).toBeChecked();
  expect(writes).toEqual([]);
});
