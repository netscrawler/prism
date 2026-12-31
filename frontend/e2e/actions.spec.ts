import { readerRights } from './report-rights';
import { accountAction } from './account-menu';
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
  report_timezone: 'UTC',
};
const report = {
  id: '1',
  revision: 2,
  name: 'sales',
  title: 'Продажи',
  active: true,
  ...readerRights,
  uses_period: true,
  default_period: 'today',
  period_presets: ['today', 'week'],
  live_enabled: true,
  cache_ttl_minutes: 10,
  parameters: [
    { name: 'city', title: 'Город', type: 'string', default: 'Омск' },
    { name: 'code', title: 'Код', type: 'integer', default: 10 },
    { name: 'day', title: 'Дата', type: 'date', default: '2026-12-19' },
    { name: 'paid', title: 'Оплачено', type: 'boolean', default: true },
  ],
  outputs: ['sales', 'other'].map((node_id) => ({
    node_id,
    title: 'Сводка',
    formats: ['html'],
    dashboard: true,
  })),
};
const run_id = '00000000-0000-4000-8000-000000000001';
const result_id = '00000000-0000-4000-8000-000000000002';
const dashboard = '/reports/1/dashboards/sales';
const version = dashboard + '/versions/' + run_id;
const api = '**/api/v1' + dashboard;
const period = { from: '2026-12-15T00:00:01.123Z', to: '2026-12-15T00:00:30Z' };
const snapshot = {
  run_id,
  created_at: '2026-12-16T01:00:00Z',
  period: { ...period, timezone: 'UTC' },
  params: { city: 'Казань', day: '2026-12-15T00:00:00Z', code: 11, paid: true },
};
const message = { type: 'on_click', block_id: 'sales', row_index: 0 };
const target = '00000000-0000-4000-8000-000000000003';
const url = 'https://example.test/details';
const missing = { status: 404, json: { error: 'not_found', message: 'Скрытый отчёт' } };
const filter = '{"action":"filter","params":{"code":9007199254740993,"paid":false}}';

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  await page.route('**/api/v1/reports/1', (r) => r.fulfill({ json: report }));
  await page.route(api + '/versions', (r) => r.fulfill({ json: [snapshot] }));
  await page.route('**/{dashboards,outputs}/*/{live,view}', (r) =>
    r.fulfill({
      json: {
        status: 'ready',
        revision: report.revision,
        generated_at: snapshot.created_at,
        cached: false,
        result_url: new URL(r.request().url()).pathname + '/' + result_id,
      },
    }),
  );
  await page.route('**/api/v1/reports/*/{dashboards,outputs}/*/{versions,live,view}/*', (r) =>
    r.fulfill({
      contentType: 'text/html; charset=utf-8',
      body: `<button onclick='parent.postMessage(${JSON.stringify(message)}, "*")'>Строка</button>`,
    }),
  );
});

async function click(page: Page) {
  await expect(page.locator('iframe:visible')).toBeVisible();
  await page.frameLocator('iframe:visible').getByRole('button', { name: 'Строка' }).click();
}

for (const source of [version, dashboard]) {
  const saved = source === version;
  test.describe('@F14 ' + (saved ? 'история' : 'live'), () => {
    test.beforeEach(({ page }) => {
      let count = 0;
      page.on('request', (request) => {
        if (!request.url().endsWith('/click')) return;
        expect(++count).toBe(1);
        expect(request.method()).toBe('POST');
        expect(request.headers()['x-csrf-token']).toBe(me.csrf_token);
        expect(request.postDataJSON()).toEqual({
          block_id: 'sales',
          row_index: 0,
          ...(saved ? { run_id } : { result_id }),
        });
      });
    });

    test('filter сохраняет показанные период и параметры вне черновика', async ({ page }) => {
      await page.route(api + '/click', (r) =>
        r.fulfill({ contentType: 'application/json', body: filter }),
      );
      await page.goto(source);
      await expect(page.locator('iframe')).toBeVisible();
      if (saved) {
        await page.getByRole('button', { name: 'Скачать', exact: true }).click();
        await page.getByRole('button', { name: /^Пересчитать по текущему/ }).click();
      }
      await page.getByLabel('Город').fill('Черновик');
      await page.getByRole('combobox', { name: 'Период', exact: true }).selectOption('week');
      if (saved) {
        await page.getByRole('button', { name: 'Скачать', exact: true }).click();
      } else {
        await page.getByRole('combobox', { name: 'Ширина отчёта' }).selectOption('sheet');
      }
      const next = page.waitForRequest(api + '/live', { timeout: 5000 });
      await click(page);
      const request = await next;
      expect(request.postData()).toContain('"code":9007199254740993');
      expect(request.postDataJSON()).toMatchObject({
        params: {
          city: saved ? 'Казань' : 'Омск',
          day: saved ? '2026-12-15' : '2026-12-19',
          paid: false,
        },
        period: saved ? period : { preset: 'today' },
      });
      await expect(page).toHaveURL(dashboard);
    });
    test('open_report передаёт типы только в памяти, «Назад» возвращает источник', async ({
      page,
    }) => {
      await page.route(api + '/click', (r) =>
        r.fulfill({
          contentType: 'application/json',
          body: `{"action":"open_report","report_id":"${target}","params":{"city":"${saved ? '' : '007'}","code":9007199254740993,"paid":false}}`,
        }),
      );
      await page.route('**/api/v1/reports/' + target, (r) =>
        r.fulfill({
          json: {
            ...report,
            id: target,
            title: 'Детали',
            parameters: report.parameters.map((f) =>
              f.name === 'city' ? { ...f, enum: ['', 'Омск', '007'] } : f,
            ),
          },
        }),
      );
      await page.goto(source);
      const next = page.waitForRequest('**/api/v1/reports/' + target + '/dashboards/sales/live', {
        timeout: 5000,
      });
      await click(page);
      const request = await next;
      expect(request.postData()).toContain('"code":9007199254740993');
      expect(request.postDataJSON().params).toMatchObject({
        city: saved ? '' : '007',
        paid: false,
      });
      await expect(page).toHaveURL(new RegExp('/reports/' + target + '(/dashboards/sales)?$'));
      expect(
        await page.evaluate(() => JSON.stringify([history.state, localStorage, sessionStorage])),
      ).not.toContain('9007199254740993');
      const city = page.getByLabel('Город');
      await expect(city.locator('option:checked')).toHaveText(saved ? 'Пустая строка' : '007');
      await city.selectOption({ label: 'Не задано' });
      await city.selectOption({ label: 'Пустая строка' });
      await expect(city.locator('option:checked')).toHaveText('Пустая строка');
      await page.goBack();
      await expect(page).toHaveURL(source);
      await expect(page.locator('iframe')).toBeVisible();
    });

    test('@UX01.04 url открывает отдельную вкладку без opener и referrer', async ({
      page,
      context,
    }) => {
      await page.route(api + '/click', (r) => r.fulfill({ json: { action: 'url', url } }));
      await context.route(url, (r) =>
        r.fulfill({ contentType: 'text/html; charset=utf-8', body: 'Детали' }),
      );
      await page.goto(source);
      const opened = context.waitForEvent('page', { timeout: 5000 });
      await click(page);
      const tab = await opened;
      await expect(tab).toHaveURL(url);
      expect(await tab.evaluate(() => [window.opener === null, document.referrer])).toEqual([
        true,
        '',
      ]);
      await expect(page).toHaveURL(source);
      await expect(page.getByText('Открыть ссылку', { exact: true })).toHaveCount(0);
      expect(context.pages()).toHaveLength(2);
    });
  });
}

test('@UX01.04 @F14 старое и чужое окна, подделка и поздний ответ не влияют на новый выход', async ({
  page,
  context,
}) => {
  const clicks: Route[] = [];
  await page.route('**/dashboards/*/click', (r) => {
    clicks.push(r);
  });
  await page.goto(dashboard);
  await click(page);
  await expect.poll(() => clicks.length).toBe(1);
  const old = await page
    .locator('iframe')
    .evaluateHandle((el) => (el as HTMLIFrameElement).contentWindow!);
  await page.getByRole('link', { name: /Сводка other/ }).click();
  const other = '/reports/1/dashboards/other';
  await expect(page.locator('iframe')).toHaveAttribute(
    'src',
    '/api/v1' + other + '/live/' + result_id + '#prism-window',
  );
  await expect(page.locator('iframe')).toBeVisible();
  await clicks[0]!.fulfill({ json: { action: 'url', url } });
  await page.evaluate(
    ({ old, message }) => {
      window.dispatchEvent(
        new MessageEvent('message', { source: old, data: message, origin: 'null' }),
      );
      window.postMessage(message, '*');
    },
    { old, message: { ...message, row_index: 1 } },
  );
  await page
    .frameLocator('iframe')
    .locator('body')
    .evaluate((_, message) => {
      parent.postMessage(
        { ...message, row_index: 2, action: 'url', url: 'https://example.test/' },
        '*',
      );
    }, message);
  await click(page);
  await expect.poll(() => clicks.length).toBe(2);
  expect(clicks[1]!.request().postDataJSON().row_index).toBe(0);
  await clicks[1]!.fulfill({ status: 422, json: { error: 'invalid_value' } });
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page).toHaveURL(other);
  expect(clicks).toHaveLength(2);
  expect(context.pages()).toHaveLength(1);
  await expect(page.locator('a[href="' + url + '"]')).toHaveCount(0);
  await expect(page.locator('iframe')).toBeVisible();
});

test('@F14 во время 202 filter использует показанный снимок', async ({ page }) => {
  const pending = {
    status: 202,
    json: { status: 'refreshing', wait_id: 'key', result_url: '/api/v1' + version },
  };
  await page.route(api + '/live', (r) => r.fulfill(pending), { times: 1 });
  await page.route('**/view-status', (r) => r.fulfill(pending));
  await page.route(api + '/click', (r) => {
    expect(r.request().postDataJSON()).toEqual({ run_id, block_id: 'sales', row_index: 0 });
    return r.fulfill({ contentType: 'application/json', body: filter });
  });
  await page.goto(dashboard);
  await expect(page.locator('iframe')).toHaveAttribute('src', '/api/v1' + version);
  const next = page.waitForRequest(api + '/live', { timeout: 5000 });
  await click(page);
  expect((await next).postDataJSON()).toMatchObject({
    period,
    params: { city: 'Казань', day: '2026-12-15', paid: false },
  });
});

test('@C05 фильтр PDF объясняет ограничение на месте и сохраняет выбранный выход', async ({
  page,
}) => {
  const pdf = { node_id: 'sales', title: 'Сводка', formats: ['pdf'], dashboard: false };
  await page.route('**/api/v1/reports/1', (r) =>
    r.fulfill({ json: { ...report, outputs: [pdf] } }),
  );
  await page.route(api + '/click', (r) => {
    expect(r.request().postDataJSON().result_id).toBe(result_id);
    return r.fulfill({ contentType: 'application/json', body: filter });
  });
  const starts: string[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/view') || r.url().endsWith('/live'))
      starts.push(new URL(r.url()).pathname);
  });
  await page.goto('/reports/1');
  await click(page);
  await expect(page.getByRole('alert')).toHaveText('Для фильтра нужен живой режим.');
  await expect(page).toHaveURL('/reports/1');
  await expect(page.locator('iframe')).toBeVisible();
  expect(starts).toEqual(['/api/v1/reports/1/outputs/sales/view']);
});

test('@F14 без live filter возвращает последнюю версию с пояснением', async ({ page }) => {
  await page.route('**/api/v1/reports/1', (r) =>
    r.fulfill({ json: { ...report, live_enabled: false, cache_ttl_minutes: undefined } }),
  );
  await page.route(api + '/versions', (r) =>
    r.fulfill({
      json: [{ ...snapshot, run_id: result_id, created_at: '2026-12-17T01:00:00Z' }, snapshot],
    }),
  );
  await page.route(api + '/click', (r) =>
    r.fulfill({ contentType: 'application/json', body: filter }),
  );
  await page.goto(version);
  await click(page);
  await expect(page.locator('iframe')).toHaveAttribute(
    'src',
    '/api/v1' + dashboard + '/versions/' + result_id,
  );
  await expect(page.getByText(/отключ|выключ|недоступ/i)).toBeVisible();
});

for (const revoked of [false, true]) {
  test(
    '@F14 отзыв прав на ' + (revoked ? 'источник удаляет результат' : 'цель скрывает её название'),
    async ({ page }) => {
      await page.route(api + '/click', (r) => r.fulfill(missing));
      await page.goto(version);
      await expect(page.locator('iframe')).toBeVisible();
      if (revoked) await page.route('**/api/v1/reports/1', (r) => r.fulfill(missing));
      await click(page);
      if (revoked) {
        await expect(page.locator('iframe')).toHaveCount(0);
        await expect(page.getByText(/Продажи|Казань/)).toHaveCount(0);
      } else {
        await expect(page.getByRole('alert')).toBeVisible();
        await expect(page.locator('iframe')).toBeVisible();
      }
      await expect(page.getByText(/Скрытый отчёт/)).toHaveCount(0);
      await expect(page).toHaveURL(version);
    },
  );
}

test('@UX01.04 @F14 опасная схема отклонена, при блокировке вкладки доступна безопасная ссылка', async ({
  page,
  context,
}) => {
  let address = 'javascript:alert(1)';
  let requests = 0;
  await page.route(api + '/click', (r) => {
    requests++;
    return r.fulfill({ json: { action: 'url', url: address } });
  });
  await context.route(url, (r) => r.fulfill({ contentType: 'text/html', body: 'Details' }));
  await page.goto(dashboard);
  const attempts = await page.evaluateHandle(() => {
    const opened: string[] = [];
    window.open = (url) => {
      opened.push(String(url));
      return null;
    };
    return opened;
  });
  await click(page);
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.locator('a[href^="javascript:"]')).toHaveCount(0);
  address = url;
  await click(page);
  const link = page.locator('a[href="' + url + '"]');
  await expect(link).toBeVisible();
  await expect(link).toContainText('example.test');
  await expect(page.getByRole('status').filter({ has: link })).toContainText(
    'Если вкладка не открылась',
  );
  await expect(link).toHaveAttribute('target', '_blank');
  await expect(link).toHaveAttribute('rel', 'noopener noreferrer');
  expect(await attempts.jsonValue()).toEqual([url]);
  const opened = context.waitForEvent('page', { timeout: 5000 });
  await link.press('Enter');
  const tab = await opened;
  await expect(tab).toHaveURL(url);
  expect(await tab.evaluate(() => [window.opener, document.referrer])).toEqual([null, '']);
  expect(requests).toBe(2);
});

test('@G04 168 @R02 смена темы кабинета сохраняет палитру готового HTML', async ({ page }) => {
  await page.route('**/api/v1' + version, (r) =>
    r.fulfill({
      contentType: 'text/html; charset=utf-8',
      body: '<body style="background:#123456;color:#fff">Снимок</body>',
    }),
  );
  await page.goto(version);
  const body = page.frameLocator('iframe').locator('body');
  await expect(body).toHaveCSS('background-color', 'rgb(18, 52, 86)');
  await accountAction(page, 'Светлая');
  await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');
  await expect(body).toHaveCSS('background-color', 'rgb(18, 52, 86)');
  await expect(body).toHaveCSS('color', 'rgb(255, 255, 255)');
});
