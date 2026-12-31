import { readFileSync } from 'node:fs';
import { accountAction } from './account-menu';
import { readerRights } from './report-rights';
import { expect, test, type Page, type Route } from '@playwright/test';

const me = {
  id: 'viewer',
  login: 'anna',
  display_name: 'Анна Волкова',
  email: '',
  role: 'viewer',
  source: 'local',
  permissions: [],
  groups: ['Север'],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};
const report = {
  id: '1',
  revision: 2,
  name: 'sales',
  title: 'Продажи',
  active: true,
  ...readerRights,
  uses_period: false,
  live_enabled: true,
  cache_ttl_minutes: 10,
  parameters: [
    { name: 'city', title: 'Город', type: 'string', required: true, has_options: false },
    { name: 'code', title: 'Код', type: 'integer', required: true, has_options: false },
  ],
  outputs: [{ node_id: 'sales', title: 'Сводка', formats: ['html'], dashboard: true }],
};
const dashboard = '/reports/1/dashboards/sales';
const api = '/api/v1' + dashboard;
const live = '**' + api + '/live';
const run = '00000000-0000-4000-8000-000000000001';
const version = dashboard + '/versions/' + run;
const previous = '/api/v1' + version;
const current = api + '/live/00000000-0000-4000-8000-000000000002';
const metadata = {
  status: 'ready',
  revision: report.revision,
  generated_at: '2026-12-27T03:00:00Z',
  cached: false,
};
const ready = { ...metadata, result_url: current };
const details = '**/api/v1/reports/1';
const defaults = {
  ...report,
  parameters: report.parameters.map((field) => ({
    ...field,
    default: field.name === 'city' ? 'Казань' : 10,
  })),
};
const pending = { status: 'refreshing', wait_id: 'private-key' };
const empty = { ...metadata, no_data: true };

test.beforeEach(async ({ context }) => {
  await context.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  await context.route(details, (r) => r.fulfill({ json: defaults }));
  await context.route('**' + api + '/versions', (r) => r.fulfill({ json: [] }));
  for (const url of [previous, current]) {
    await context.route('**' + url, (r) =>
      r.fulfill({
        contentType: 'text/html; charset=utf-8',
        headers: { 'Content-Security-Policy': "default-src 'none'" },
        body: url === previous ? '<p>Старый макет</p>' : '<p>Новый макет</p>',
      }),
    );
  }
});

test('040.07 «Сейчас» сохраняет светлое оформление отчёта при смене темы', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('prism.theme', 'dark'));
  await page.route(live, (r) => r.fulfill({ json: ready }));
  await page.route('**' + current, (r) =>
    r.fulfill({
      contentType: 'text/html; charset=utf-8',
      headers: { 'Content-Security-Policy': "default-src 'none'; style-src 'unsafe-inline'" },
      body: `<style>body { background:#fff; color:#2e353b }</style>
        <h1>Обращения по командам</h1>
        <table><tr><th>Поддержка</th><td>12</td></tr></table>
        <svg role="img" aria-label="Обращения"><path d="M0 50 L80 12" stroke="blue"/></svg>`,
    }),
  );
  await page.goto(dashboard);
  const frame = page.frameLocator('iframe[title="Сводка · Сейчас"]');
  await expect(frame.getByRole('heading', { name: 'Обращения по командам' })).toBeVisible();
  for (const theme of ['dark', 'light']) {
    if (theme === 'light') await accountAction(page, 'Светлая');
    await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', theme);
    await expect(frame.locator('body')).toHaveCSS('background-color', 'rgb(255, 255, 255)');
    await expect(frame.getByRole('cell')).toHaveCSS('color', 'rgb(46, 53, 59)');
    await expect(frame.getByRole('img')).toBeVisible();
  }
});

async function visibility(page: Page, hidden: boolean) {
  await page.evaluate((hidden) => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: hidden });
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      value: hidden ? 'hidden' : 'visible',
    });
    document.dispatchEvent(new Event('visibilitychange'));
  }, hidden);
}

test('@UX01.02 @F13 вытеснение в другой вкладке повторяет только просмотр по команде', async ({
  page,
  context,
}) => {
  const deliveries: string[] = [];
  context.on('request', (r) => {
    if (r.method() === 'POST' && r.url().endsWith('/runs')) deliveries.push(r.url());
  });
  const starts: string[] = [];
  await context.route(details, (r) => r.fulfill({ json: report }));
  let replaced = false;
  await page.route(live, (r) => {
    expect(r.request().method()).toBe('POST');
    expect(r.request().headers()['x-csrf-token']).toBe(me.csrf_token);
    expect(r.request().headers()['idempotency-key']).toBeUndefined();
    starts.push(r.request().postData() ?? '');
    if (replaced) return r.fulfill({ json: ready });
    return r.fulfill({ status: 202, json: { ...pending, result_url: previous } });
  });
  await page.route('**/view-status', (r) => {
    expect(r.request().headers()['x-view-wait']).toBe(pending.wait_id);
    return replaced
      ? r.fulfill({ status: 409, json: { error: 'view_superseded' } })
      : r.fulfill({ status: 202, json: pending });
  });

  async function edit(tab: Page, city: string) {
    await tab.goto(dashboard);
    await expect(tab.getByText('Сейчас', { exact: true })).toBeVisible();
    await tab.getByLabel('Город').fill(city);
    await tab.getByLabel('Код').fill('9007199254740993');
  }
  await edit(page, 'Казань');
  expect(starts).toHaveLength(0);
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Старый макет');
  await expect(page.locator('iframe')).toBeVisible();
  await expect(page.getByText('Последняя версия')).toBeVisible();
  await visibility(page, true);
  const other = await context.newPage();
  await other.route(live, (r) => {
    replaced = true;
    return r.fulfill({ json: empty });
  });
  await edit(other, 'Москва');
  await other.getByRole('button', { name: 'Применить' }).click();
  await expect(other.getByText('Нет данных')).toBeVisible();
  await visibility(page, false);
  await expect(page.getByText(/заменён|вытеснен/)).toBeVisible();
  await expect(page.locator('iframe')).toHaveCount(0);
  expect(starts).toEqual(['{"params":{"city":"Казань","code":9007199254740993}}']);
  await page.getByLabel('Город').fill('Рязань');
  await expect(page.getByRole('alert')).toContainText('Казань');
  await page.getByRole('button', { name: 'Повторить просмотр' }).click();
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Новый макет');
  expect(starts).toEqual([starts[0], starts[0]]);
  await expect(page.getByLabel('Город')).toHaveValue('Рязань');
  await expect(other.getByLabel('Город')).toHaveValue('Москва');
  await expect(other.getByText('Нет данных')).toBeVisible();
  expect(deliveries).toEqual([]);
});

test('@F13 обновление повторяет применённые значения, 422 сохраняет ввод', async ({ page }) => {
  const starts: unknown[] = [];
  await page.route(live, (r) => {
    starts.push(r.request().postDataJSON());
    if (starts.length === 1) return r.fulfill({ json: ready });
    if (starts.length === 2) return r.fulfill({ json: empty });
    return r.fulfill({
      status: 422,
      json: {
        error: 'validation_failed',
        fields: [{ path: '/params/city', code: 'invalid', message: 'Укажите другой город.' }],
      },
    });
  });
  await page.goto(dashboard);
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Новый макет');
  await expect(page.getByLabel('Период')).toHaveCount(0);
  const city = page.getByLabel('Город');
  await city.fill('Москва');
  await page.getByRole('button', { name: 'Обновить' }).click();
  await expect(page.getByText('Нет данных')).toBeVisible();
  await expect(page.locator('iframe')).toHaveCount(0);
  await expect(city).toHaveValue('Москва');
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(city).toHaveAccessibleDescription(/Проверьте значение/);
  await page
    .getByRole('group', { name: 'Ошибки формы' })
    .getByRole('button', { name: 'Город' })
    .click();
  await expect(city).toBeFocused();
  await expect(city).toHaveValue('Москва');
  const applied = { params: { city: 'Казань', code: 10 } };
  expect(starts).toEqual([applied, applied, { params: { city: 'Москва', code: 10 } }]);
  await expect(page).toHaveURL(dashboard);
});

test('@F13 присоединение без run_id, повтор статуса после сбоя и замена фрейма', async ({
  page,
}) => {
  await page.route(details, (r) => r.fulfill({ json: { ...report, parameters: [] } }));
  let starts = 0;
  let polls = 0;
  await page.route(live, (r) => {
    expect(r.request().postDataJSON()).toEqual({ params: {} });
    return ++starts === 1
      ? r.fulfill({ status: 202, json: pending })
      : r.fulfill({ status: 202, json: { ...pending, result_url: current } });
  });
  await page.route('**/view-status', (r) => {
    expect(r.request().method()).toBe('GET');
    expect(r.request().headers()['x-view-wait']).toBe(pending.wait_id);
    expect(r.request().url()).not.toContain(pending.wait_id);
    if (++polls === 1) return r.abort();
    if (polls === 2) return r.fulfill({ status: 202, json: pending });
    return r.fulfill({ json: polls === 3 ? ready : empty });
  });
  await page.goto(dashboard);
  const frame = page.locator('iframe');
  await expect(page.getByText(/Обновляем данные/)).toBeVisible();
  await expect(frame).toHaveCount(0);
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Новый макет', {
    timeout: 10000,
  });
  await expect(frame).toBeVisible();
  await expect(frame).toHaveAttribute('sandbox', 'allow-scripts');
  await expect(frame).toHaveAttribute('title', /\S/);
  await expect(frame).toHaveAttribute('src', current + '#prism-window');
  await expect(page.getByText(/Последний успешный запрос/)).toBeVisible();
  await expect(page.getByText(/Сформировано/).locator('time')).toHaveAttribute(
    'datetime',
    metadata.generated_at,
  );
  await page.getByRole('button', { name: 'Обновить' }).click();
  await expect(page.getByText('Прежний результат')).toBeVisible();
  await expect(page.getByText('Нет данных')).toBeVisible();
  await expect(frame).toHaveCount(0);
  expect([starts, polls]).toEqual([2, 4]);
});

test('@F13 поздний ответ не подменяет историю, отключение live перечитывает отчёт', async ({
  page,
}) => {
  let starts = 0;
  await page.route(details, (r) =>
    r.fulfill({
      json:
        starts < 2 ? defaults : { ...defaults, live_enabled: false, cache_ttl_minutes: undefined },
    }),
  );
  await page.route('**' + api + '/versions', (r) =>
    r.fulfill({
      json: [{ run_id: run, created_at: '2026-12-18T10:00:00Z', period: null, params: {} }],
    }),
  );
  let release!: () => void;
  const delayed = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(live, async (r) => {
    if (++starts === 1) {
      await delayed;
      return r.fulfill({ json: ready });
    }
    return r.fulfill({ status: 409, json: { error: 'live_disabled' } });
  });
  await page.goto(dashboard);
  await expect.poll(() => starts).toBe(1);
  await page.getByRole('link', { name: 'Готовые отчёты' }).click();
  const body = page.frameLocator('iframe').locator('body');
  await expect(body).toHaveText('Старый макет');
  release();
  await page.locator('summary').filter({ hasText: 'Выбрать дату' }).click();
  await page.locator('details a[href="' + version + '"]').click();
  await expect(page.getByText('Сохранённая версия')).toBeVisible();
  await expect(body).toHaveText('Старый макет');
  expect(starts).toBe(1);
  await page.getByRole('link', { name: 'Сейчас' }).click();
  await expect(page.getByText('Сохранённая версия')).toBeVisible();
  await expect(body).toHaveText('Старый макет');
  await expect(page.getByText('Сейчас', { exact: true })).toHaveCount(0);
  expect(starts).toBe(2);
});

test('@UX02.04 ширина меняет график без нового расчёта или перехода', async ({ page }) => {
  let calculations = 0;
  await page.route(live, (route) => {
    calculations++;
    return route.fulfill({ json: ready });
  });
  await page.route('**' + current, (route) =>
    route.fulfill({
      contentType: 'text/html',
      body: `<style>${readFileSync('../internal/export/render/html/report.css', 'utf8')}</style>
      <span hidden id="prism-window"></span><main class="report-page">
        <svg width="100%"></svg><div class="report-text">Пояснение</div>
      </main>`,
    }),
  );
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(dashboard);
  const width = page.getByRole('combobox', { name: 'Ширина отчёта' });
  const chart = page.frameLocator('iframe:visible').locator('svg');
  const size = () => chart.evaluate((el) => el.getBoundingClientRect().width);
  await expect(width).toBeEnabled();
  await expect(width).toHaveValue('window');
  expect(await size()).toBeGreaterThan(1700);
  const historyLength = await page.evaluate(() => history.length);
  await page.getByLabel('Город').fill('Москва');
  expect(
    await page
      .frameLocator('iframe')
      .locator('.report-text')
      .evaluate((el) => el.clientWidth),
  ).toBeLessThan(800);
  await width.focus();
  await width.selectOption('sheet');
  await expect.poll(size).toBeCloseTo(673, 0);
  await expect(width).toBeEnabled();
  await expect(width).toBeFocused();
  await width.selectOption('window');
  await expect.poll(size).toBeGreaterThan(1700);
  await expect(page.getByLabel('Город')).toHaveValue('Москва');
  await expect(page.getByText(/Сформировано/).locator('time')).toHaveAttribute(
    'datetime',
    metadata.generated_at,
  );
  expect(await page.evaluate(() => history.length)).toBe(historyLength);
  expect(calculations).toBe(1);
});

test('@G16 явный выбор первого живого выхода создаёт отдельный визит', async ({ page }) => {
  const outputs = [...report.outputs, { node_id: 'file', title: 'Файл', formats: ['csv'] }];
  await page.route(details, (r) => r.fulfill({ json: { ...defaults, outputs } }));
  const visits: unknown[] = [];
  await page.route('**/api/v1/home/visits', (r) => {
    visits.push(r.request().postDataJSON());
    return r.fulfill({ status: 204 });
  });
  await page.route(live, (r) => r.fulfill({ json: empty }));
  await page.goto('/reports/1');
  await expect(page.getByText('Нет данных')).toBeVisible();
  await expect.poll(() => visits).toEqual([{ report_id: '1' }]);
  await page.getByRole('link', { name: /Сводка sales/ }).click();
  await expect(page).toHaveURL(dashboard);
  await expect
    .poll(() => visits)
    .toEqual([{ report_id: '1' }, { report_id: '1', node_id: 'sales' }]);
});

test('@F13 таймер учитывает TTL, черновик, фон и Retry-After', async ({ page }) => {
  await page.clock.install();
  let visits = 0;
  await page.route('**/api/v1/home/visits', (r) => {
    visits++;
    return r.fulfill({ status: 204 });
  });
  let starts = 0;
  await page.route(live, (r) => {
    if (++starts === 2)
      return r.fulfill({
        status: 429,
        headers: { 'Retry-After': '60' },
        json: { error: 'rate_limited' },
      });
    return r.fulfill({ json: empty });
  });
  await page.goto(dashboard);
  await expect(page.getByText('Нет данных')).toBeVisible();
  const interval = page.getByLabel('Автообновление');
  await expect(interval.locator('option')).toHaveCount(6);
  await expect(interval.locator('option:checked')).toHaveText(/выкл/i);
  await expect(page.getByText(/кеш/i)).toBeVisible();
  await interval.selectOption('1');
  await page.clock.fastForward(9 * 60000);
  expect(starts).toBe(1);
  const city = page.getByLabel('Город');
  await city.fill('Москва');
  await page.clock.fastForward(20 * 60000);
  expect(starts).toBe(1);
  await visibility(page, true);
  await city.fill('Казань');
  await page.clock.fastForward(35 * 60000);
  expect(starts).toBe(1);
  await visibility(page, false);
  await expect(page.getByText(/Слишком много запросов/)).toBeVisible();
  const refresh = page.getByRole('button', { name: 'Обновить', exact: true });
  await page.clock.fastForward(50000);
  await expect(refresh).toBeDisabled();
  await page.clock.fastForward(30 * 60000);
  await expect(refresh).toBeEnabled();
  expect(starts).toBe(2);
  await refresh.click();
  await expect.poll(() => starts).toBe(3);
  expect(visits).toBe(1);
});

for (const [status, error, message] of [
  [409, 'view_revision_changed', /Отчёт изменился/],
  [410, 'view_expired', /Срок ожидания/],
  [202, 'missing_wait', /Не удалось прочитать/],
] as const) {
  test('@F13 остановка опроса при ' + error, async ({ page }) => {
    let starts = 0;
    let polls = 0;
    await page.route(live, (r) => {
      starts++;
      return r.fulfill({ status: 202, json: pending });
    });
    await page.route('**/view-status', (r) => {
      polls++;
      return r.fulfill({ status, json: status === 202 ? { status: 'refreshing' } : { error } });
    });
    await page.goto(dashboard);
    await expect(page.getByText(message)).toBeVisible();
    await expect(page.getByRole('button', { name: /Обновить/ })).toBeEnabled();
    expect([starts, polls]).toEqual([1, 1]);
  });
}

test('@F13 при потере доступа к отчёту скрывает ранее показанный HTML и поля', async ({ page }) => {
  let revoked = false;
  const missing = { status: 404, json: { error: 'not_found' } };
  await page.route(details, (r) => r.fulfill(revoked ? missing : { json: defaults }));
  await page.route(live, (r) =>
    r.fulfill({ status: 202, json: { ...pending, result_url: previous } }),
  );
  await page.route('**/view-status', (r) => {
    if (!revoked) return r.fulfill({ status: 202, json: pending });
    return r.fulfill(missing);
  });
  await page.goto(dashboard);
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Старый макет');
  await expect(page.locator('iframe')).toBeVisible();
  revoked = true;
  await expect(page.getByText(/Объект недоступен/)).toBeVisible();
  await expect(page.locator('iframe')).toHaveCount(0);
  await expect(page.getByLabel('Город')).toHaveCount(0);
});

test('@F13 готовый результат не может открыть сохранённую версию', async ({ page }) => {
  let requests = 0;
  await page.route('**' + previous, (r) => {
    requests++;
    return r.abort();
  });
  await page.route(live, (r) => r.fulfill({ json: { ...ready, result_url: previous } }));
  await page.goto(dashboard);
  await expect(page.getByRole('alert')).toContainText('Недопустимый адрес');
  await expect(page.locator('iframe')).toHaveCount(0);
  expect(requests).toBe(0);
});

test('@F13 исчезновение прежней версии не прерывает ожидание', async ({ page }) => {
  await page.route(live, (r) =>
    r.fulfill({ status: 202, json: { ...pending, result_url: previous } }),
  );
  await page.route('**' + previous, (r) =>
    r.fulfill({ status: 404, json: { error: 'not_found' } }),
  );
  await page.route('**/view-status', (r) => r.fulfill({ json: ready }));
  await page.goto(dashboard);
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Новый макет');
});

test('@F13 переход через историю не отменяет Retry-After', async ({ page }) => {
  let starts = 0;
  await page.route(live, (r) => {
    starts++;
    return r.fulfill({
      status: 429,
      headers: { 'Retry-After': '60' },
      json: { error: 'rate_limited' },
    });
  });
  await page.goto(dashboard);
  await expect(page.getByRole('alert')).toContainText('Слишком много');
  await page.getByRole('link', { name: 'Готовые отчёты' }).click();
  await expect(page.getByText(/Нет сохранённых/)).toBeVisible();
  await page.getByRole('link', { name: 'Сейчас' }).click();
  await expect(page.getByRole('alert')).toContainText('Слишком много');
  await expect(page.getByRole('button', { name: 'Обновить', exact: true })).toBeDisabled();
  expect(starts).toBe(1);
});

test('@F13 смена ревизии требует явного повтора даже после проверки сессии', async ({ page }) => {
  let starts = 0;
  await page.route(live, (r) => {
    starts++;
    return r.fulfill({ status: 409, json: { error: 'view_revision_changed' } });
  });
  await page.goto(dashboard);
  await expect(page.getByText(/Отчёт изменился/)).toBeVisible();
  const verified = page.waitForResponse((r) => r.url().endsWith('/auth/me'));
  await visibility(page, false);
  await verified;
  await expect(page.getByText(/Отчёт изменился/)).toBeVisible();
  expect(starts).toBe(1);
  await page.getByRole('button', { name: 'Обновить отчёт' }).click();
  await expect.poll(() => starts).toBe(2);
});

test('@F13 возврат к старой записи учитывает новый Retry-After', async ({ page }) => {
  let starts = 0;
  await page.route('**/api/v1/reports?*', (r) =>
    r.fulfill({ json: { total: 1, items: [report] } }),
  );
  await page.route(live, (r) =>
    ++starts === 1
      ? r.fulfill({ json: empty })
      : r.fulfill({
          status: 429,
          headers: { 'Retry-After': '60' },
          json: { error: 'rate_limited' },
        }),
  );
  await page.goto(dashboard);
  await expect(page.getByText('Нет данных')).toBeVisible();
  await page.getByRole('link', { name: 'К каталогу' }).click();
  const link = page.getByRole('link', { name: /Продажи/ });
  await link.click();
  await expect(page.getByRole('alert')).toContainText('Слишком много');
  await page.goBack();
  await expect(link).toBeVisible();
  await page.goBack();
  await expect(page.getByRole('button', { name: 'Обновить', exact: true })).toBeDisabled();
  expect(starts).toBe(2);
});

test('@C06 №152 Orders переносит применённые значения, исключая черновик', async ({ page }) => {
  const second = { ...report.outputs[0], node_id: 'other' };
  await page.route(details, (r) =>
    r.fulfill({
      json: {
        ...defaults,
        uses_period: true,
        period_presets: ['today', 'yesterday'],
        default_period: 'today',
        outputs: [...report.outputs, second],
      },
    }),
  );
  await page.route(live, (r) => r.fulfill({ json: empty }));
  await page.route('**/dashboards/other/live', (r) => r.fulfill({ json: empty }));
  await page.goto(dashboard);
  await expect(page.getByText('Нет данных')).toBeVisible();
  const period = page.getByLabel('Период', { exact: true });
  await period.selectOption('yesterday');
  await page.getByLabel('Код').fill('0');
  await page.getByLabel('Город').fill('Москва');
  const sent = page.waitForRequest(live);
  await page.getByRole('button', { name: 'Применить' }).click();
  const body = (await sent).postDataJSON();
  expect(body).toMatchObject({
    period: { preset: 'yesterday' },
    params: { code: 0, city: 'Москва' },
  });
  await page.getByLabel('Город').fill('Омск');
  const switched = page.waitForRequest('**/dashboards/other/live');
  await page.getByRole('link', { name: /other/ }).click();
  expect((await switched).postDataJSON()).toEqual(body);
  await expect(period).toHaveValue('yesterday');
  await expect(page.getByLabel('Город')).toHaveValue('Москва');
  await expect(page).toHaveURL('/reports/1/dashboards/other');
});

for (const html of [false, true]) {
  test(
    '@C06 №144 кеш и ошибка ' + (html ? 'по таймеру с HTML' : 'вручную без данных'),
    async ({ page }) => {
      await page.clock.install();
      await page.route(live, (r) =>
        r.fulfill({ json: { ...(html ? ready : empty), cached: true } }),
      );
      await page.goto(dashboard);
      const success = page.getByText(/Последний успешный запрос/).locator('time');
      const generated = page.getByText(/Сформировано/).locator('time');
      await expect(success).toBeVisible();
      const first = await success.getAttribute('datetime');
      await page.getByLabel('Автообновление').selectOption('1');
      await page.clock.fastForward(60000);
      const refresh = page.getByRole('button', { name: 'Обновить', exact: true });
      await refresh.click();
      await expect(success).not.toHaveAttribute('datetime', first!);
      await expect(generated).toHaveAttribute('datetime', metadata.generated_at);
      const second = await success.getAttribute('datetime');
      await page.route(live, (r) => r.fulfill({ status: 500, json: { error: 'internal' } }));
      if (html) await page.clock.fastForward(10 * 60000);
      else await refresh.click();
      await expect(page.getByRole('alert').first()).toBeVisible();
      await expect(success).toHaveAttribute('datetime', second!);
    },
  );
}

test('@UX01.04 @C06 №152 переход на PDF требует согласия на сброс при новой ревизии', async ({
  page,
}) => {
  const outputs = [
    ...report.outputs,
    { node_id: 'file', title: 'Файл', dashboard: false, formats: ['pdf'] },
  ];
  let revision = report.revision;
  await page.route(details, (r) => r.fulfill({ json: { ...defaults, outputs, revision } }));
  await page.route(live, (r) => r.fulfill({ json: empty }));
  const file = '**/outputs/file/view';
  await page.route(file, (r) => r.fulfill({ json: { status: 'unavailable' } }));
  await page.goto(dashboard);
  await expect(page.getByText('Нет данных')).toBeVisible();
  await page.getByLabel('Город').fill('Москва');
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(page.getByText('Нет данных')).toBeVisible();
  revision++;
  const output = page.getByRole('link', { name: /Файл file/ });
  const starts: string[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/outputs/file/view')) starts.push(r.url());
  });
  await output.click();
  const confirm = page.getByRole('dialog');
  await expect(confirm).toContainText('Город = Москва');
  await expect(page).toHaveURL(dashboard);
  await confirm.getByRole('button', { name: 'Отмена' }).click();
  await expect(page.getByLabel('Город')).toHaveValue('Москва');
  await output.click();
  await expect(confirm).toBeVisible();
  expect(starts).toHaveLength(0);
  const request = page.waitForRequest(file);
  await confirm.getByRole('button', { name: 'Перейти со сбросом' }).click();
  expect((await request).postDataJSON().params.city).toBe('Казань');
  await expect(page.getByText(/Описание отчёта изменилось/)).toBeVisible();
  await expect(page.getByText(/нет живого режима/)).toBeVisible();
  await page.goto(version);
  await expect(page.getByText(/Версия недоступна/)).toBeVisible();
  await page.getByRole('link', { name: /Файл file/ }).click();
  await expect(page.getByText(/нет истории HTML/)).toBeVisible();
  await expect(page.locator('iframe')).toHaveCount(0);
});

test('@UX01.04 фильтр точки сохраняется при переходе к файлу и возврате', async ({ page }) => {
  const outputs = [...report.outputs, { node_id: 'file', title: 'Файл', formats: ['csv'] }];
  await page.route(details, (r) => r.fulfill({ json: { ...defaults, outputs } }));
  await page.route(live, (r) => r.fulfill({ json: ready }));
  await page.route('**' + current, (r) =>
    r.fulfill({
      contentType: 'text/html; charset=utf-8',
      body: `<button onclick='parent.postMessage({type:"on_click",block_id:"sales",row_index:0}, "*")'>Москва</button>`,
    }),
  );
  await page.route('**' + api + '/click', (r) =>
    r.fulfill({ json: { action: 'filter', params: { city: 'Москва' } } }),
  );
  const file = '**/outputs/file/view';
  await page.route(file, (r) => r.fulfill({ json: empty }));
  await page.goto(dashboard);
  await page.frameLocator('iframe').getByRole('button').click();
  const city = page.getByLabel('Город');
  await expect(city).toHaveValue('Москва');
  const request = page.waitForRequest(file);
  await page.getByRole('link', { name: /Файл file/ }).click();
  expect((await request).postDataJSON().params.city).toBe('Москва');
  await expect(city).toHaveValue('Москва');
  await city.fill('Омск');
  const applied = page.waitForRequest(file);
  await page.getByRole('button', { name: 'Применить' }).click();
  expect((await applied).postDataJSON().params.city).toBe('Омск');
  await page.goBack();
  await expect(page).toHaveURL(dashboard);
  await expect(city).toHaveValue('Москва');
  await page.route(details, (r) => r.fulfill({ status: 404, json: { error: 'not_found' } }));
  await page.getByRole('link', { name: /Файл file/ }).click();
  await expect(city).toHaveCount(0);
  await expect(page.locator('iframe')).toHaveCount(0);
  await expect(page).toHaveURL(dashboard);
});

test('@UX01.04 повторный выбор текущего выхода отменяет проверку другого', async ({ page }) => {
  const outputs = [...report.outputs, { node_id: 'file', title: 'Файл', formats: ['csv'] }];
  await page.route(details, (r) => r.fulfill({ json: { ...defaults, outputs } }));
  await page.route(live, (r) => r.fulfill({ json: empty }));
  await page.goto('/reports/1');
  await expect(page.getByText('Нет данных')).toBeVisible();
  const checks: Route[] = [];
  await page.route(details, (r) => {
    checks.push(r);
  });
  await page.getByRole('link', { name: /Файл file/ }).click();
  await expect.poll(() => checks.length).toBe(1);
  const view = page.locator('section[aria-label="Живой отчёт"]');
  await expect(view).toHaveAttribute('inert');
  await page.getByRole('link', { name: /Сводка sales/ }).click();
  await expect(view).not.toHaveAttribute('inert');
  await checks[0]!.fulfill({ json: { ...defaults, outputs, revision: report.revision + 1 } });
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page).toHaveURL('/reports/1');
  await page.route(details, (r) =>
    r.fulfill({ json: { ...defaults, outputs, actions: { ...defaults.actions, use: false } } }),
  );
  await page.getByRole('link', { name: /Файл file/ }).click();
  await expect(page.getByText('Получение отчёта больше недоступно.')).toBeVisible();
  await expect(page.getByLabel('Город')).toHaveCount(0);
});

test('@UX02.06 регион виден у края таблицы, возврат к листу сохраняет позицию', async ({
  page,
}) => {
  let calculations = 0;
  await page.route(live, (route) => {
    calculations++;
    return route.fulfill({ json: ready });
  });
  const row =
    '<tr class="table-row"><td data-field="Регион">Нижний Новгород</td><td data-field="Заказы">12</td><td data-field="Выручка">57 600</td></tr>';
  await page.route('**' + current, (route) =>
    route.fulfill({
      contentType: 'text/html; charset=utf-8',
      body: `<!doctype html><style>${readFileSync('../internal/export/render/html/report.css', 'utf8')}</style>
    <span hidden id="prism-window"></span><main class="report-page"><section class="blk">
    <label class="table-mode"><input type="checkbox">По полям</label><span class="table-hint">↔ Столбцов 3</span>
    <div class="table-scroll"><table class="report-table"><colgroup><col><col><col></colgroup>
    <thead><tr><th>Регион</th><th>Заказы</th><th>Выручка</th></tr></thead>
    <tbody>${row.repeat(120)}</tbody></table></div></section></main>`,
    }),
  );
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto(dashboard);
  const frame = page.frameLocator('iframe:visible');
  const scroll = frame.locator('.table-scroll');
  await expect(frame.locator('.table-hint')).toBeVisible();
  const rows = frame.locator('.table-row');
  for (const row of [rows.first(), rows.last()]) {
    await scroll.evaluate((el) => (el.scrollLeft = 0));
    await row.scrollIntoViewIfNeeded();
    const key = row.locator('td').first();
    await expect(key).toHaveCSS('font-size', '14px');
    const left = await key.evaluate((el) => el.getBoundingClientRect().left);
    expect(
      await scroll.evaluate((el) => (el.scrollLeft = el.scrollWidth - el.clientWidth)),
    ).toBeGreaterThan(0);
    expect(
      Math.abs((await key.evaluate((el) => el.getBoundingClientRect().left)) - left),
    ).toBeLessThan(1);
    await expect(row.locator('td').last()).toBeInViewport({ ratio: 0.99 });
  }
  const pairs = frame.getByRole('checkbox', { name: 'По полям' });
  await pairs.focus();
  await pairs.press('Space');
  expect(await scroll.evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(0);
  expect(
    await rows
      .first()
      .locator('td')
      .last()
      .evaluate((el) => getComputedStyle(el, '::before').content),
  ).toContain('Выручка');
  await page.getByLabel('Город').fill('Москва');
  const width = page.getByRole('combobox', { name: 'Ширина отчёта' });
  await width.selectOption('sheet');
  await expect(pairs).toBeHidden();
  await page.getByRole('button', { name: 'Исходный размер' }).click();
  const body = frame.locator('body');
  const viewport = page.locator('iframe:visible').locator('..');
  await viewport.evaluate((el) => (el.scrollLeft = 300));
  await body.evaluate(() => window.scrollTo(0, 600));
  await width.selectOption('window');
  await expect(pairs).toBeVisible();
  await body.evaluate(() => window.scrollTo(0, 1200));
  expect(await body.evaluate(() => window.scrollY)).toBe(1200);
  await width.selectOption('sheet');
  await expect(pairs).toBeHidden();
  await expect.poll(() => body.evaluate(() => window.scrollY)).toBe(600);
  expect(await viewport.evaluate((el) => el.scrollLeft)).toBe(300);
  await expect(page.getByRole('button', { name: 'По ширине', exact: true })).toBeVisible();
  await expect(page.getByLabel('Город')).toHaveValue('Москва');
  expect(calculations).toBe(1);
});
