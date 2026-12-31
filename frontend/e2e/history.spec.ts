import { readFile } from 'node:fs/promises';
import { ownerRights, readerRights } from './report-rights';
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
  live_enabled: false,
  parameters: [
    { name: 'city', title: 'Город', type: 'string', required: false, has_options: false },
  ],
  outputs: ['sales', 'other'].map((node_id) => ({
    node_id,
    title: 'Сводка',
    formats: ['html'],
    dashboard: true,
  })),
};
const manual = {
  run_id: '00000000-0000-4000-8000-000000000001',
  created_at: '2026-12-16T02:00:00Z',
  period: null,
  params: {},
};
const cron = {
  run_id: '00000000-0000-4000-8000-000000000002',
  created_at: '2026-12-16T01:00:00Z',
  period: { from: '2026-12-15T00:00:01.123Z', to: '2026-12-15T00:00:30Z', timezone: 'UTC' },
  params: { city: 'Казань' },
};
const dashboard = '/reports/1/dashboards/sales';
const versions = '**/api/v1' + dashboard + '/versions';
const old = dashboard + '/versions/' + cron.run_id;
const missing = { status: 404, json: { error: 'not_found', message: 'Продажи' } };

async function intercept(page: Page, url: string) {
  let capture!: (route: Route) => void;
  const pending = new Promise<Route>((resolve) => {
    capture = resolve;
  });
  await page.route(url, capture);
  return () => pending;
}

async function setup(page: Page) {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  await page.route('**/api/v1/reports/1', (r) => r.fulfill({ json: report }));
  await page.route(versions, (r) => r.fulfill({ json: [manual, cron] }));
  await page.route(versions + '/*', (r) =>
    r.fulfill({
      contentType: 'text/html; charset=utf-8',
      headers: { 'Content-Security-Policy': "default-src 'none'" },
      body: r.request().url().endsWith(cron.run_id) ? '<p>Старый макет</p>' : '<p>Новый макет</p>',
    }),
  );
  await page.route('**/api/v1/reports/1/outputs/*/view', (r) =>
    r.fulfill({
      json: {
        status: 'ready',
        revision: report.revision,
        generated_at: manual.created_at,
        cached: true,
        result_url: '/api/v1' + dashboard + '/versions/' + manual.run_id,
      },
    }),
  );
  page.on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (!path.startsWith('/api/v1/')) return;
    const post = path.endsWith('/view') || path === '/api/v1/home/visits';
    expect(request.method(), path).toBe(post ? 'POST' : 'GET');
    expect(path).not.toMatch(/^\/api\/v1\/runs|\/live$/);
  });
}

test.beforeEach(async ({ page }) => setup(page));

test('@F12 чужой cron доступен без журнала, после отзыва группы «Назад» не показывает снимок', async ({
  page,
}) => {
  await page.goto(dashboard);
  await page.getByRole('link', { name: 'Готовые отчёты' }).click();
  const frame = page.locator('iframe');
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Новый макет');
  const first = await frame.elementHandle();
  await page.frameLocator('iframe').getByText('Новый макет').click();
  await page.locator('summary').filter({ hasText: 'Выбрать дату' }).click();
  await page.locator('a[href="' + old + '"]').press('Enter');
  await expect(page).toHaveURL(old);
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Старый макет');
  expect(await first.evaluate((el) => el.isConnected)).toBe(false);
  await expect(frame).toHaveAttribute('sandbox', 'allow-scripts');
  await expect(frame).toHaveAttribute('title', /\S/);
  await expect(frame).toHaveAttribute('src', '/api/v1' + old);
  await expect(page.locator('a[href="/runs/' + cron.run_id + '"]')).toHaveCount(0);
  await expect(
    page
      .getByText(/00:00:01\.123.*00:00:30/)
      .filter({ visible: true })
      .first(),
  ).toBeVisible();
  await page.getByRole('button', { name: 'Скачать', exact: true }).click();
  await page.getByRole('button', { name: /^Пересчитать по текущему/ }).click();
  await page.getByRole('textbox', { name: 'Город' }).fill('Москва');
  await expect(
    page
      .getByText(/Казань/)
      .filter({ visible: true })
      .first(),
  ).toBeVisible();

  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.getByRole('link', { name: 'К каталогу' }).click();
  await expect(frame).toHaveCount(0);
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, groups: [] } }));
  const check = await intercept(page, '**/api/v1/reports/1');
  let attached = 0;
  page.on('frameattached', () => attached++);
  await page.goBack();
  const request = await check();
  await expect(page.getByText(/Продажи|Казань/)).toHaveCount(0);
  expect(attached).toBe(0);
  await request.fulfill(missing);
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page.getByText(/Продажи|Казань/)).toHaveCount(0);
  expect(attached).toBe(0);
});

test('@F12 исчезнувший файл не подменяется последним, пустую историю можно обновить', async ({
  page,
}) => {
  let removed = false;
  await page.route(versions + '/' + cron.run_id, (r) => {
    if (r.request().isNavigationRequest()) removed = true;
    return removed ? r.fulfill(missing) : r.fallback();
  });
  await page.goto(old);
  await expect(page.getByText(/Версия недоступна/i)).toBeVisible();
  await expect(page.locator('iframe')).toHaveCount(0);
  await page.route(versions, (r) => r.fulfill({ json: [] }));
  await page.goto(dashboard + '/versions');
  await expect(page.getByText(/Нет сохранённых версий/i)).toBeVisible();
  await page.route(versions, (r) => r.fulfill({ json: [manual] }));
  await page.getByRole('button', { name: /Обновить/ }).click();
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Новый макет');
});

test('@F12 смена выхода во время чтения истории не возвращает предыдущий результат', async ({
  page,
}) => {
  const getVersions = await intercept(page, versions);
  await page.route('**/api/v1/reports/1/dashboards/other/versions', (r) => r.fulfill({ json: [] }));
  await page.goto(dashboard);
  await page.getByRole('link', { name: 'Готовые отчёты' }).click();
  const request = await getVersions();
  await page.getByRole('link', { name: /Сводка other/ }).click();
  await page.getByRole('link', { name: 'Готовые отчёты' }).click();
  await expect(page.getByText(/Нет сохранённых версий/i)).toBeVisible();
  await request.fulfill({ json: [manual] });
  await expect(page.locator('iframe')).toHaveCount(0);
});

test('@UX02.06 @UX02.04 @F12 на телефоне исходный размер прокручивается внутри результата', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto(dashboard);
  await page.getByRole('link', { name: 'Готовые отчёты' }).click();
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Новый макет');
  await expect(page.locator('iframe')).toHaveAttribute('sandbox', 'allow-scripts');
  await expect(page.frameLocator('iframe').locator('script')).toHaveCount(0);
  await expect(page.getByRole('combobox', { name: 'Ширина отчёта' })).toHaveCount(0);
  const width = () => page.locator('iframe').evaluate((el) => el.getBoundingClientRect().width);
  expect(await width()).toBeLessThanOrEqual(360);
  await page.getByRole('button', { name: 'Исходный размер' }).click();
  await expect.poll(width).toBeGreaterThan(360);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
});

test('@F12 повторная проверка версии скрывает снимок до ответа и снимает его при отказе', async ({
  page,
}) => {
  await page.goto(old);
  const frame = page.locator('iframe');
  await expect(frame).toBeVisible();
  const prior = await frame.elementHandle();
  let confirm!: (route: Route) => void;
  const pending = new Promise<Route>((resolve) => {
    confirm = resolve;
  });
  await page.route(versions + '/' + cron.run_id, (route) => {
    if (route.request().isNavigationRequest()) return route.fallback();
    confirm(route);
  });
  await page.getByRole('button', { name: 'Обновить', exact: true }).click();
  const request = await pending;
  expect(await prior.evaluate((el) => el.isConnected)).toBe(false);
  await expect(frame).toBeHidden();
  await expect(page.getByText(/Казань/)).toHaveCount(0);
  await page.route('**/api/v1/reports/1', (route) => route.fulfill(missing));
  await request.fulfill(missing);
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(frame).toHaveCount(0);
  await expect(page.getByText(/Продажи|Казань/)).toHaveCount(0);
});

test('@F12 повтор после ошибки показывает загрузку вместо старого сообщения', async ({ page }) => {
  await page.goto(dashboard);
  await page.getByRole('link', { name: 'Готовые отчёты' }).click();
  await expect(page).toHaveURL(dashboard + '/versions/' + manual.run_id);
  await expect(page.locator('iframe')).toBeVisible();
  const refresh = page.getByRole('button', { name: 'Обновить', exact: true });
  await page.route(versions, (r) => r.fulfill({ status: 500, json: { error: 'internal' } }));
  await refresh.click();
  const history = page.getByRole('region', { name: 'Готовые отчёты' });
  await expect(history.getByRole('alert')).toBeVisible();
  const retry = await intercept(page, versions);
  await refresh.click();
  const request = await retry();
  await expect(history.getByText('Загружаем версии…')).toBeVisible();
  await expect(history.getByRole('alert')).toHaveCount(0);
  await request.fulfill({ json: [] });
  await expect(history.getByText(/Версия недоступна/)).toBeVisible();
});

test('@C05 совпавший HTML открывается без запроса live и перехода к истории', async ({ page }) => {
  await page.goto('/reports/1');
  await expect(page.locator('iframe')).toBeVisible();
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Новый макет');
  await expect(page.getByText('Сохранённая версия')).toBeVisible();
  await expect(page.getByText('Из кеша')).toBeVisible();
  await expect(page.locator('time')).toHaveAttribute('datetime', manual.created_at);
  await expect(page.getByLabel('Автообновление')).toHaveCount(0);
});

test('@C06 №152 последний и явно выбранный снимки сохраняют запуск при смене выхода', async ({
  page,
}) => {
  const other = '/reports/1/dashboards/other/versions';
  const list = '**/api/v1' + other;
  await page.route(list, (r) =>
    r.fulfill({ json: [cron, { ...manual, params: { city: 'Уфа' } }] }),
  );
  await page.route(list + '/*', (r) =>
    r.fulfill({ contentType: 'text/html', body: 'Второй выход' }),
  );
  await page.goto(dashboard);
  await page.getByRole('link', { name: 'Готовые отчёты' }).click();
  await expect(page.locator('iframe')).toBeVisible();
  const refresh = await intercept(page, versions);
  await page.getByRole('button', { name: 'Обновить', exact: true }).click();
  const stale = await refresh();
  await page.getByRole('link', { name: /Сводка other/ }).click();
  await stale.fulfill({ json: [cron] });
  await expect(page).toHaveURL(other + '/' + manual.run_id);
  await expect(page.getByText('city = Уфа').filter({ visible: true })).toBeVisible();
  await page.route(versions, (r) => r.fulfill({ json: [cron] }));
  await page.getByRole('link', { name: /Сводка sales/ }).click();
  await expect(page.getByText(/Версия недоступна/)).toBeVisible();
  await expect(page.locator('iframe')).toHaveCount(0);
});

test('@C06 №104 №105 Tickets показывает московские сутки в подписи и выборе даты', async ({
  page,
}) => {
  const period = {
    from: '2026-12-20T21:00:00Z',
    to: '2026-12-21T21:00:00Z',
    timezone: 'Europe/Moscow',
  };
  await page.route(versions, (r) =>
    r.fulfill({
      json: [
        { ...manual, period },
        { ...cron, period: { ...cron.period, timezone: period.timezone } },
      ],
    }),
  );
  await page.goto(dashboard + '/versions/' + manual.run_id);
  await expect(page.getByText(/21 декабря 2026/).filter({ visible: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Готовые отчёты' })).toBeVisible();
  await page.getByText('Выбрать дату', { exact: true }).press('Enter');
  await expect(page.getByRole('link', { name: /21 декабря 2026/ })).toBeVisible();
  await expect(page.locator('a[href="' + old + '"]')).toContainText(
    /03:00:01\.123.*03:00:30.*Europe\/Moscow/,
  );
  await expect(page.getByText(period.from, { exact: false }).filter({ visible: true })).toHaveCount(
    0,
  );
});

test('@C06 №151 пустая история объясняет источники сохранённых версий', async ({ page }) => {
  await page.route(versions, (r) => r.fulfill({ json: [] }));
  await page.goto(dashboard);
  await page.getByRole('link', { name: 'Готовые отчёты' }).click();
  const hint = page.getByText(/Нет сохранённых версий/);
  await expect(hint).toContainText(
    /HTML.*боевого.*вручную.*Запустить с рассылкой.*расписанию.*частичн.*без получателей/i,
  );
  await expect(hint).toContainText(/Личное получение, тест, просмотр и проба не добавляют версий/);
});

for (const [width, height, scroll] of [
  [360, 800, 0],
  [360, 800, 90],
  [768, 1024, 90],
] as const) {
  test(`@UX02.05 фокус остаётся в активном уровне скачивания · ${width} · прокрутка ${scroll}`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height });
    await page.route('**/api/v1/reports/1', (r) =>
      r.fulfill({ json: { ...report, uses_period: true } }),
    );
    if (scroll === 0) {
      await page.route(versions, (r) =>
        r.fulfill({ json: [manual, { ...cron, params: { city: 'Казань '.repeat(130) } }] }),
      );
    }
    await page.goto(old);
    await expect(page.frameLocator('iframe').locator('body')).toHaveText('Старый макет');
    const requests: string[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/api/')) requests.push(r.url());
    });
    const trigger = page.getByRole('button', { name: 'Скачать', exact: true });
    const download = page.getByRole('button', { name: 'Скачать эту версию' });
    const recalculate = page.getByRole('button', { name: /^Пересчитать по текущему/ });
    const conditions = page.getByRole('button', { name: 'Условия снимка' });
    async function move(key: string, target: typeof trigger) {
      await page.keyboard.press(key);
      await expect(target).toBeFocused();
      await expect(target).toBeInViewport({ ratio: 1 });
    }

    await trigger.focus();
    await page.evaluate((y) => window.scrollTo(0, y), scroll);
    await move('Enter', download);
    await move('Shift+Tab', recalculate);
    await move('Tab', download);
    await move('ArrowDown', recalculate);
    await move('ArrowUp', download);
    await move('Tab', recalculate);
    await move('Enter', conditions);
    for (let i = 0; i < 10; i++) await page.keyboard.press('ArrowDown');
    await expect(conditions).toBeInViewport({ ratio: 1 });
    if (scroll) await page.getByText('Снимок', { exact: true }).click();
    await move('Shift+Tab', page.getByRole('button', { name: 'Сформировать заново' }));
    await move('Tab', conditions);
    await move('Escape', recalculate);
    await expect(conditions).toBeHidden();
    await move('Escape', trigger);
    await expect(download).toBeHidden();
    await expect(page.locator('details[open] > summary', { hasText: 'Выбрать дату' })).toHaveCount(
      0,
    );
    await expect(page).toHaveURL(old);
    expect(await page.evaluate(() => window.scrollY)).toBe(scroll);
    expect(requests).toEqual([]);
  });
}

for (const [url, run, body] of [
  [old, cron.run_id, '<p>Самара</p>'],
  [dashboard, manual.run_id, '<p>Новый макет</p>'],
] as const) {
  test(
    '@UX02.06 @UX01.06 @C07 № 038 скачивается показанная версия без расчёта · ' + url,
    async ({ page }) => {
      if (url === old) {
        await page.route('**/api/v1/auth/me', (r) =>
          r.fulfill({ json: { ...me, report_timezone: 'posix/Europe/Moscow' } }),
        );
        await page.route('**/api/v1/reports/1', (r) =>
          r.fulfill({ json: { ...report, uses_period: true } }),
        );
        await page.route(versions, (r) =>
          r.fulfill({ json: [{ ...cron, params: { city: 'Самара' } }] }),
        );
        await page.route(versions + '/' + run, (r) =>
          r.fulfill({ contentType: 'text/html', body }),
        );
      }
      await page.goto(url);
      await expect(page.locator('iframe')).toBeVisible();
      const requests: string[] = [];
      page.on('request', (r) => requests.push(r.method() + ' ' + new URL(r.url()).pathname));
      await page.getByRole('button', { name: 'Скачать', exact: true }).click();
      const delayed = await intercept(page, versions + '/' + run);
      const download = page.waitForEvent('download');
      const save = page.getByRole('button', { name: 'Скачать эту версию' });
      if (url === old) {
        await expect(page.getByRole('button', { name: 'Сформировать заново' })).toBeHidden();
        const recalculate = page.getByRole('button', { name: /^Пересчитать по текущему/ });
        await recalculate.click();
        await save.click();
        await page.keyboard.press('Shift+Tab');
        await expect(recalculate).toBeFocused();
      } else await page.getByRole('button', { name: 'HTML выбранной версии' }).click();
      const request = await delayed();
      const trigger = page.getByRole('button', { name: 'Скачать', exact: true });
      await trigger.press('Escape');
      await expect(trigger).toHaveAttribute('aria-expanded', 'false');
      await request.fallback();
      const file = await download;
      expect(file.suggestedFilename()).toBe(
        url === old ? 'Сводка-sales-2026-12-16T01-00-00Z.html' : 'sales-' + run + '.html',
      );
      expect(await readFile(await file.path())).toEqual(Buffer.from(body));
      expect(requests.filter((r) => r.includes('/api/'))).toEqual([
        'GET /api/v1' + dashboard + '/versions/' + run,
      ]);
    },
  );
}

test('@C07 № 038 истечение при скачивании не подменяет версию', async ({ page }) => {
  await page.goto(old);
  await expect(page.locator('iframe')).toBeVisible();
  const next = await intercept(page, versions + '/' + cron.run_id);
  await page.getByRole('button', { name: 'Скачать', exact: true }).click();
  await page.getByRole('button', { name: 'Скачать эту версию' }).click();
  const request = await next();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: 'Скачать', exact: true })).toHaveAttribute(
    'aria-expanded',
    'false',
  );
  await request.fulfill({ status: 410, json: { error: 'result_expired' } });
  await expect(page.getByText(/Срок хранения версии истёк/)).toBeVisible();
  await expect(page).toHaveURL(old);
});

test('@C07 № 038 архив разрешает только скачивание снимка, отзыв доступа закрывает результат', async ({
  page,
}) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  await page.route('**/api/v1/reports/1', (r) =>
    r.fulfill({
      json: {
        id: report.id,
        revision: 2,
        active: true,
        archived: true,
        updated_at: manual.created_at,
        ...ownerRights,
        dsl: {
          name: report.name,
          title: report.title,
          active: true,
          nodes: [{ id: 'sales', component: 'snk.report', properties: { formats: ['html'] } }],
        },
      },
    }),
  );
  await page.goto(old);
  const save = page.getByRole('button', { name: 'Скачать эту версию' });
  await expect(save).toBeVisible();
  await expect(page.getByRole('button', { name: 'Отправить себе' })).toHaveCount(0);
  await page.route(versions + '/' + cron.run_id, (r) =>
    r.fulfill({ status: 403, json: { error: 'forbidden' } }),
  );
  await save.click();
  await expect(page.locator('iframe')).toHaveCount(0);
  await expect(save).toHaveCount(0);
});

test('@C07 № 038 смена выхода отменяет скачивание прежней версии', async ({ page }) => {
  await page.goto(old);
  await expect(page.locator('iframe')).toBeVisible();
  const next = await intercept(page, versions + '/' + cron.run_id);
  await page.route('**/api/v1/reports/1/dashboards/other/versions', (r) => r.fulfill({ json: [] }));
  await page.getByRole('button', { name: 'Скачать', exact: true }).click();
  await page.getByRole('button', { name: 'Скачать эту версию' }).click();
  const request = await next();
  const aborted = page.waitForEvent('requestfailed', (r) => r === request.request());
  await page.getByRole('link', { name: /Сводка other/ }).click();
  await aborted;
  await expect(page.getByText('Версия недоступна.', { exact: false })).toBeVisible();
});

test('@UX01.05 ссылка на готовый отчёт сохраняет снимок после переименования', async ({
  page,
  context,
}) => {
  const history = dashboard + '/versions';
  const pinned = history + '/' + manual.run_id;
  await page.goto(dashboard);
  const tab = page.getByRole('link', { name: 'Готовые отчёты' });
  await expect(tab).toHaveAttribute('href', history);
  await tab.click();
  await expect(page).toHaveURL(pinned);
  await expect(tab).toHaveAttribute('href', pinned);
  await expect(page.getByText('Редакция неизвестна').filter({ visible: true })).toBeVisible();

  const renamed = {
    ...report,
    title: 'Продажи после правки',
    outputs: [{ ...report.outputs[0], title: 'Суммы после сверки' }],
    revision: 3,
  };
  await page.route('**/api/v1/reports/1', (r) => r.fulfill({ json: renamed }));
  await page.route(versions, (r) => r.fulfill({ json: [cron, { ...manual, report_revision: 1 }] }));
  await page.reload();
  await expect(page.getByRole('heading', { name: renamed.title })).toBeVisible();
  await expect(page.getByText('Текущие названия отчёта и выходов')).toBeVisible();
  await expect(page.getByRole('navigation', { name: 'Выходы отчёта' })).toHaveCount(0);
  await page.getByText('Об отчёте').click();
  await expect(page.getByText(/Выход Суммы после сверки/)).toBeVisible();
  await expect(page.getByText('Редакция 1').filter({ visible: true })).toBeVisible();
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Новый макет');

  const other = await context.newPage();
  await setup(other);
  await other.route('**/api/v1/reports/1', (r) => r.fulfill({ json: renamed }));
  await other.route(versions, (r) => r.fulfill({ json: [cron, manual] }));
  await other.goto(page.url());
  await expect(other.frameLocator('iframe').locator('body')).toHaveText('Новый макет');
  await other.route('**/api/v1/auth/me', (r) =>
    r.fulfill({ json: { ...me, id: 'editor', role: 'editor' } }),
  );
  await other.route('**/api/v1/reports/1', (r) => r.fulfill(missing));
  await other.goto(page.url());
  await expect(other.getByText('Объект недоступен.')).toBeVisible();
  await expect(other.getByText(/Продажи|Суммы после сверки/)).toHaveCount(0);
  await expect(other.locator('iframe')).toHaveCount(0);

  await page.route(versions, (r) => r.fulfill({ json: [cron] }));
  await page.reload();
  await expect(page.getByText(/Версия недоступна/)).toBeVisible();
  await expect(page.locator('iframe')).toHaveCount(0);
  await expect(page).toHaveURL(pinned);
});

test('@UX01.07 возврат к точной версии и вводу пересчёта', async ({ page }) => {
  await page.route('**/api/v1/auth/sessions', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/reports/1', (r) =>
    r.fulfill({
      json: { ...report, outputs: report.outputs.map((o) => ({ ...o, formats: ['html', 'pdf'] })) },
    }),
  );
  await page.goto(old);
  const send = page.getByRole('button', { name: 'Отправить себе' });
  await send.click();
  await page.getByRole('button', { name: 'Текущие значения по умолчанию' }).click();
  const city = page.getByLabel('Город');
  await city.fill('Рязань');
  await page.getByRole('link', { name: /Привязать Telegram/ }).click();
  await page.getByRole('link', { name: 'Вернуться к отчёту' }).click();
  await expect(page).toHaveURL(old);
  await expect(page.frameLocator('iframe').locator('body')).toHaveText('Старый макет');
  await send.click();
  await expect(city).toHaveValue('Рязань');
  await expect(page.getByRole('button', { name: 'На мою почту' })).toBeDisabled();
  await expect(page.getByRole('alert')).toHaveCount(0);
});
