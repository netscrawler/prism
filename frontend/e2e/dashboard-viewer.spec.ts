import { expect, test } from '@playwright/test';
import { accountAction } from './account-menu';
import { id, session } from './lua-fixture';

const path = '/dashboards/' + id;
const api = '**/api/v1' + path + '/view';
const result = {
  name: 'Темп продаж',
  items: [{ panel: 'orders' }, { group: { id: 'errors', collapsed: true, panels: ['pending'] } }],
  tabs: [
    { id: 'today', items: [{ group: { id: 'totals', panels: ['summary'] } }] },
    { id: 'month', items: [{ panel: 'trend' }] },
  ],
  panels: {
    trend: {
      visualization: {
        kind: 'line',
        label: 'Продажи',
        points: [
          { x: 'Январь', position: 0, y: 1 },
          { x: 'Февраль', position: 1, y: 5 },
        ],
      },
    },
    summary: {},
    pending: { error: 'Не удалось получить данные панели.' },
    orders: { visualization: { kind: 'table', columns: ['Заказ'], rows: [['Поставка деталей']] } },
  },
  options: {},
  option_warnings: {},
};

test.beforeEach(async ({ page }) => {
  await session(page, 'viewer');
  await page.route(api, (r) => {
    expect(r.request().method()).toBe('POST');
    expect(r.request().postDataJSON()).toEqual({});
    return r.fulfill({ json: result });
  });
});

test('Порядок, группы, вкладки и режимы показа доступны с клавиатуры', async ({ page }) => {
  await page.goto(path);
  const panels = page.getByRole('heading', { level: 3 });
  await expect(panels).toHaveText(['orders', 'summary']);
  await page.getByText('totals', { exact: true }).press('Enter');
  await page.getByText('errors', { exact: true }).press('Enter');
  await expect(page.getByRole('alert')).toHaveText(result.panels.pending.error);
  await page.getByRole('tab', { name: 'today' }).press('ArrowRight');
  await expect(page.getByRole('tab', { name: 'month', selected: true })).toBeVisible();
  await expect(panels).toHaveText(['orders', 'pending', 'trend']);
  await page.getByRole('tab', { name: 'month' }).press('ArrowLeft');
  await expect(page.getByText('totals', { exact: true })).toBeVisible();
  await expect(panels).toHaveText(['orders', 'pending']);
  await page.getByRole('tab', { name: 'today' }).press('ArrowRight');
  await page.getByRole('button', { name: 'На весь экран' }).click();
  await expect.poll(() => page.evaluate(() => !!document.fullscreenElement)).toBe(true);
  await page.getByRole('button', { name: 'Выйти из полноэкранного режима' }).click();
  await expect.poll(() => page.evaluate(() => !!document.fullscreenElement)).toBe(false);
  const tv = page.getByRole('button', { name: 'Режим телевизора' });
  await tv.press('Enter');
  await expect(page.getByRole('banner')).toBeHidden();
  await expect(page.getByText('Поставка деталей')).toBeVisible();
  const refreshed = page.waitForResponse(api);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await refreshed;
  await expect(page.getByRole('button', { name: 'Выйти из режима телевизора' })).toBeVisible();
  await expect(panels).toHaveText(['orders', 'pending', 'trend']);
  await page.keyboard.press('Escape');
  await expect(tv).toBeFocused();
  await tv.click();
  await page.getByRole('button', { name: 'Выйти из режима телевизора' }).click();
  await accountAction(page, 'Светлая');
  await page.setViewportSize({ width: 390, height: 810 });
  await expect(panels).toHaveText(['orders', 'pending', 'trend']);
  await expect(page.getByRole('img', { name: /Линейный график/ })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
});

test('Просмотр без вкладок и отказ после перезагрузки', async ({ page }) => {
  await page.route(api, (r) =>
    r.fulfill({
      json: {
        ...result,
        tabs: [],
        items: [{ panel: 'orders' }, { panel: 'trend' }, { panel: 'pending' }],
      },
    }),
  );
  await page.goto(path);
  await expect(page.getByRole('heading', { level: 3 })).toHaveText(['orders', 'trend', 'pending']);
  await expect(page.getByRole('tablist')).toHaveCount(0);
  await page.route(api, (r) => r.fulfill({ status: 403, json: {} }));
  await page.reload();
  await expect(page.getByRole('button', { name: 'Повторить загрузку' })).toBeVisible();
  await expect(page.getByText(result.name, { exact: true })).toHaveCount(0);
  await expect(page.getByText('Поставка деталей')).toHaveCount(0);
});
