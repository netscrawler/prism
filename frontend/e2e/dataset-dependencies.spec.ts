import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/datasets/' + id;
const api = '**/api/v1' + path;
const card = { id, name: 'Заказы', level: 'view', published: true };
const other = id.slice(0, -1) + '3';
const dataset = { id: other, name: 'Продажи', kind: 'dataset', href: '/datasets/' + other };
const report = { id: other, name: 'Итоги', kind: 'report', href: '/reports/' + other };

test.beforeEach(async ({ page }) => {
  await session(page, 'viewer');
  await page.route(api, (r) => r.fulfill({ json: card }));
});

test('Зависимости — разрешённые ссылки и страницы', async ({ page }) => {
  await page.route(api + '/consumers?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('limit')).toBe('50');
    const items = params.get('offset') === '50' ? [report] : [dataset];
    return r.fulfill({ json: { items, total: 51 } });
  });
  await page.route('**/api/v1' + dataset.href, (r) =>
    r.fulfill({ json: { ...card, id: other, name: dataset.name } }),
  );
  await page.goto(path);
  await page.getByRole('link', { name: 'Зависимости' }).click();
  await expect(page.getByText('Всего: 51')).toBeVisible();
  await page.getByRole('link', { name: dataset.name }).click();
  await expect(page).toHaveURL(dataset.href);
  await page.goBack();
  await page.getByRole('button', { name: 'Далее' }).click();
  await page.getByRole('link', { name: report.name }).click();
  await expect(page).toHaveURL(report.href);
});

test('Зависимости — повтор после отказа и пустая выдача', async ({ page }) => {
  let count = 0;
  await page.route(api + '/consumers?*', (r) =>
    ++count === 1
      ? r.fulfill({ status: 403, json: {} })
      : r.fulfill({ json: { items: [], total: 0 } }),
  );
  await page.goto(path + '/dependencies');
  await page.getByRole('button', { name: 'Повторить загрузку' }).click();
  await expect(page.getByText('Нет доступных потребителей.')).toBeVisible();
  expect(count).toBe(2);
});

test('Потеря view закрывает обе вкладки и прямые ссылки', async ({ page }) => {
  let count = 0;
  await page.route(api + '/**', (r) => {
    count++;
    return r.fulfill({ json: { items: [dataset], total: 1 } });
  });
  await page.goto(path + '/dependencies');
  await expect(page.getByRole('link', { name: dataset.name })).toBeVisible();
  await page.route(api, (r) => r.fulfill({ json: { ...card, level: 'use' } }));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page).toHaveURL(path);
  await expect(page.getByText(dataset.name)).toHaveCount(0);
  for (const tab of ['dependencies', 'history']) {
    await page.goto(path + '/' + tab);
    await expect(page).toHaveURL(path);
    await expect(page.getByRole('link', { name: /Зависимости|История/ })).toHaveCount(0);
  }
  expect(count).toBe(1);
});

test('Зависимости — загрузка, сбой и безопасные ссылки после повтора', async ({ page }) => {
  const dashboard = {
    kind: 'dashboard',
    id: other,
    name: 'Сводка',
    href: '/dashboards/' + other,
  };
  const items = [dashboard, { ...dataset, href: 'https://example.org' + dataset.href }];
  await page.route(api + '/consumers?*', (r) =>
    r.fulfill({ json: { items, total: items.length } }),
  );
  await page.route(
    api + '/consumers?*',
    async (r) => {
      await expect(page.getByText('Загружаем зависимости…')).toBeVisible();
      await r.fulfill({ status: 500, json: {} });
    },
    { times: 1 },
  );
  await page.goto(path + '/dependencies');
  await page.getByRole('button', { name: 'Повторить', exact: true }).click();
  await expect(page.getByRole('link', { name: dashboard.name })).toHaveAttribute(
    'href',
    dashboard.href,
  );
  await expect(page.getByText(dataset.name)).toBeVisible();
  await expect(page.getByRole('link', { name: dataset.name })).toHaveCount(0);
});

test('Зависимости — открытие дашборда, проверка UUID и отзыв доступа', async ({ page }) => {
  const href = '/dashboards/' + other;
  const dashboard = { kind: 'dashboard', id: other, name: 'Сводка', href };
  const items = [dashboard, { ...dashboard, id, name: 'Чужая ссылка' }];
  await page.route(api + '/consumers?*', (r) =>
    r.fulfill({ json: { items, total: items.length } }),
  );
  await page.route('**/api/v1' + href + '/view', (r) =>
    r.fulfill({
      json: {
        name: dashboard.name,
        version: 1,
        items: [],
        tabs: [],
        panels: {},
        options: {},
        option_warnings: {},
      },
    }),
  );
  await page.goto(path + '/dependencies');
  await expect(page.getByText('Чужая ссылка')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Чужая ссылка' })).toHaveCount(0);
  await page.getByRole('link', { name: dashboard.name }).click();
  await expect(page).toHaveURL(href);
  await expect(page.getByRole('heading', { name: dashboard.name })).toBeVisible();
  items.length = 0;
  await page.goBack();
  await expect(page.getByText('Нет доступных потребителей.')).toBeVisible();
  await expect(page.getByRole('link', { name: dashboard.name })).toHaveCount(0);
});
