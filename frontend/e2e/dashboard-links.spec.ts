import { expect, test, type Page } from '@playwright/test';
import { session, id } from './lua-fixture';
import { accountAction } from './account-menu';

const path = '/dashboards/' + id;
const token = 'a'.repeat(43);
const shared = '/shared/dashboards/' + token;
const api = '**/api/v1' + path;
const view = '**/api/v1/public/dashboards/' + token + '/view';
const password = 'public-secret';
const layout = {
  version: 2,
  name: 'Продажи',
  items: [],
  tabs: [{ id: 'today', items: [{ panel: 'orders' }] }],
  panels: {},
  options: {},
  option_warnings: {},
};

async function themes(page: Page, screen: string) {
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    if (screen === 'links') await accountAction(page, theme);
    else {
      await page.getByRole('button', { name: /^Тема / }).click();
      await page.getByRole('button', { name: theme, exact: true }).click();
    }
    for (const width of [1920, 1280, 768, 360]) {
      await page.setViewportSize({ width, height: 900 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      if (process.env.PRISM_SCREENSHOTS)
        await page.screenshot({
          path: '/tmp/04026' + screen + theme + width + '.png',
          fullPage: true,
        });
    }
  }
}

test('Выпуск и отзыв ссылки на выбранные панели', async ({ page }) => {
  await session(page);
  const card = { id, name: layout.name, description: '', level: 'publish' };
  await page.route(api, (r) => r.fulfill({ json: card }));
  await page.route(api + '/draft', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: { name: card.name, definition: { schema_version: 2, panels: [] } },
    }),
  );
  await page.route(api + '/versions?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [
          { version: 2, author_id: id, published_at: '2026-12-29T00:00:00Z', name: card.name },
        ],
      },
    }),
  );
  await page.route(api + '/view', (r) =>
    r.fulfill({
      json: {
        ...layout,
        tabs: [...layout.tabs, { id: 'year', items: [{ panel: 'income' }] }],
        filters: [{ id: 'region', scope: 'dashboard', type: 'text' }],
      },
    }),
  );
  let active = false;
  await page.route(api + '/links', (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({ json: { items: active ? [{ id, protected: true, version: 2 }] : [] } });
    expect(r.request().postDataJSON()).toEqual({
      version: 2,
      password,
      tabs: ['today'],
      panels: ['orders'],
      fixed_params: { region: 'Урал' },
      allow_export: false,
      allow_drilldown: false,
      frame_ancestors: ['https://portal.example.org'],
    });
    active = true;
    return r.fulfill({ status: 201, json: { url: shared } });
  });
  await page.route(api + '/links/' + id, (r) => {
    expect(r.request().method()).toBe('DELETE');
    active = false;
    return r.fulfill({ status: 204 });
  });
  await page.goto(path + '?edit=1');
  await page.getByRole('button', { name: 'Версии', exact: true }).click();
  await page.getByText('Публичные ссылки', { exact: true }).press('Enter');
  await expect(page.getByText('Нет активных ссылок.')).toBeVisible();
  await themes(page, 'links');
  await page.getByLabel(/Пароль \(/).fill(password);
  await page.getByLabel(/Сайты для iframe/).fill('https://portal.example.org');
  await page.getByLabel('Вкладка year').uncheck();
  await page.getByRole('textbox', { name: 'region' }).fill('Урал');
  await page.getByRole('button', { name: 'Создать публичную ссылку' }).press('Enter');
  await expect(page.getByLabel(/Скопируйте адрес/)).toHaveValue(new URL(shared, page.url()).href);
  await page.getByRole('button', { name: 'Отозвать' }).click();
  await expect(page.getByRole('button', { name: 'Отмена' })).toBeFocused();
  await page.getByRole('button', { name: 'Отозвать ссылку' }).click();
  await expect(page.getByText('Нет активных ссылок.')).toBeVisible();
  await expect(page.getByLabel(/Скопируйте адрес/)).toHaveCount(0);
});

test('Пароль без сессии, обновление и недоступность после отзыва', async ({ page }) => {
  let revoked = false;
  const requests: string[] = [];
  await page.route('**/api/v1/**', (r) => {
    requests.push(r.request().url());
    return r.abort();
  });
  await page.route(view, (r) => {
    const body = r.request().postDataJSON();
    if (revoked) return r.fulfill({ status: 404, json: {} });
    if (body.password !== password) return r.fulfill({ status: 401, json: {} });
    expect(r.request().headers()['x-csrf-token']).toBeUndefined();
    return r.fulfill({
      json: {
        ...layout,
        filters: [{ id: 'code', type: 'text', scope: 'dashboard' }],
        panels: body.panels.length
          ? {
              orders: {
                visualization: { kind: 'table', columns: ['Заказ'], rows: [['Поставка деталей']] },
              },
            }
          : {},
      },
    });
  });
  await page.goto(shared);
  const field = page.getByLabel('Пароль ссылки', { exact: true });
  await expect(field).toBeFocused();
  await themes(page, 'password');
  await field.fill('wrong');
  await field.press('Enter');
  await expect(page.getByRole('alert')).toContainText('Неверный пароль');
  await field.fill(password);
  await field.press('Enter');
  await expect(page.getByText('Поставка деталей')).toBeVisible();
  await expect(page.getByText('Личные наборы в этом браузере')).toHaveCount(0);
  await themes(page, 'guest');
  expect(page.url()).not.toContain(password);
  revoked = true;
  await page.getByRole('button', { name: 'Обновить текущие данные', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('Объект недоступен');
  await expect(page.getByText('Поставка деталей')).toHaveCount(0);
  expect(requests).toEqual([]);
});

test('iframe проверяет точный источник из frame-ancestors', async ({ page, baseURL }) => {
  const url = new URL(shared, baseURL).href;
  await page.route('https://**.example.org/', (r) =>
    r.fulfill({ contentType: 'text/html', body: '<iframe src="' + url + '"></iframe>' }),
  );
  await page.route(url, async (r) =>
    r.fulfill({
      response: await r.fetch(),
      headers: { 'Content-Security-Policy': 'frame-ancestors https://portal.example.org' },
    }),
  );
  let views = 0;
  await page.route(view, (r) => {
    views++;
    return r.fulfill({ status: 401, json: {} });
  });
  await page.goto('https://portal.example.org/');
  await expect(
    page.frameLocator('iframe').getByLabel('Пароль ссылки', { exact: true }),
  ).toBeVisible();
  await page.goto('https://other.portal.example.org/');
  await expect.poll(() => page.frames()[1]?.url()).toBe('chrome-error://chromewebdata/');
  expect(views).toBe(1);
});

test('Недоступный параметр ссылки не запускает повторные запросы', async ({ page }) => {
  let calls = 0;
  await page.route(view, (r) => {
    calls++;
    if (r.request().postDataJSON().panels.length)
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [{ field: 'values.region', code: 'invalid_variable' }],
        },
      });
    return r.fulfill({ json: layout });
  });
  await page.goto(shared);
  const retry = page.getByRole('button', { name: 'Повторить' });
  await expect(retry).toBeVisible();
  expect(calls).toBe(2);
  await retry.click();
  await expect.poll(() => calls).toBe(4);
  await expect(retry).toBeVisible();
});
