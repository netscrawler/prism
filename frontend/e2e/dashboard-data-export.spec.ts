import { expect, test, type Page } from '@playwright/test';
import { accountAction } from './account-menu';
import { id, session } from './lua-fixture';

const path = '/dashboards/' + id;
const layout = {
  version: 3,
  name: 'Поступления',
  allow_export: true,
  export_panels: ['orders', 'region'],
  titles: { orders: 'Заказы', region: 'Выручка' },
  items: [{ panel: 'orders' }, { panel: 'note' }],
  tabs: [
    {
      id: 'week',
      items: [{ group: { id: 'cities', collapsed: true, panels: ['region'], repeat: 'city' } }],
    },
  ],
  panels: {
    orders: { visualization: { kind: 'table', columns: ['Заказ'], rows: [] } },
    note: { static: { kind: 'text', content: 'Описание' } },
  },
  filters: [{ id: 'city', scope: 'dashboard', type: 'multi' }],
  options: { city: ['Москва', 'Самара', 'Казань'] },
  option_warnings: {},
};

async function compare(page: Page, screen: string) {
  const dialog = page.getByRole('dialog', { name: 'Скачать данные' });
  for (const [width, height] of [
    [1920, 1080],
    [1280, 720],
    [768, 1024],
    [360, 800],
  ] as const) {
    await page.setViewportSize({ width, height });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    expect(await dialog.evaluate((el) => el.scrollWidth === el.clientWidth)).toBe(true);
    if (process.env.PRISM_SCREENSHOTS)
      await page.screenshot({ path: '/tmp/04028' + screen + width + '.png' });
  }
}

test('XLSX учитывает фильтры, порядок выбора и повторы в свёрнутой группе', async ({ page }) => {
  await session(page, 'viewer');
  const api = '**/api/v1' + path;
  await page.route(api + '/view', (r) => r.fulfill({ json: layout }));
  const values = { city: ['Самара', 'Казань'] };
  let attempt = 0;
  await page.route(api + '/export', (r) => {
    expect(r.request().postDataJSON()).toEqual({
      version: 3,
      format: 'xlsx',
      values,
      panels: ['Казань', 'Самара'].map((value) => ({
        id: 'region',
        repeat: { id: 'city', value },
      })),
    });
    if (!attempt++) return r.fulfill({ status: 422, json: {} });
    return r.fulfill({
      body: 'book',
      contentType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    });
  });
  await page.goto(path + '?' + new URLSearchParams({ filters: JSON.stringify(values) }));
  const open = page.getByRole('button', { name: 'Скачать', exact: true });
  const dialog = page.getByRole('dialog', { name: 'Скачать данные' });
  await expect(page.getByText('cities · Самара')).toBeVisible();
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    await open.press('Enter');
    await expect(dialog.getByRole('checkbox')).toHaveCount(3);
    await expect(dialog.getByRole('checkbox').first()).toBeFocused();
    await compare(page, 'cabinet' + theme);
    await page.keyboard.press('Tab');
    await expect(dialog.getByRole('checkbox').nth(1)).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(open).toBeFocused();
  }
  await open.click();
  const csv = dialog.getByText('Скачать CSV');
  await dialog.getByLabel(/Казань/).press('Space');
  await expect(csv).toBeEnabled();
  await dialog.getByLabel(/Самара/).check();
  await expect(csv).toBeDisabled();
  const xlsx = dialog.getByText('Скачать XLSX');
  await xlsx.click();
  await expect(dialog.getByRole('alert')).toContainText('доступность выбранных панелей');
  const file = page.waitForEvent('download');
  await xlsx.click();
  expect((await file).suggestedFilename()).toBe('Поступления.xlsx');
  await expect(dialog).toBeHidden();
});

test('CSV по ссылке передаёт пароль в теле, запрет убирает действие', async ({ page }) => {
  const token = 'x'.repeat(43);
  const api = '**/api/v1/public/dashboards/' + token;
  const password = 'public-secret';
  let allow = true;
  await page.route(api + '/view', (r) => {
    if (allow && !r.request().postDataJSON().password) return r.fulfill({ status: 401, json: {} });
    return r.fulfill({
      json: { ...layout, allow_export: allow, export_panels: ['orders'], tabs: [], filters: [] },
    });
  });
  await page.route(api + '/export', (r) => {
    expect(r.request().postDataJSON()).toEqual({
      version: 3,
      format: 'csv',
      values: {},
      panels: [{ id: 'orders' }],
      password,
    });
    return r.fulfill({ body: 'id\n1', contentType: 'text/csv' });
  });
  await page.goto('/shared/dashboards/' + token);
  const field = page.getByLabel('Пароль ссылки', { exact: true });
  await field.fill(password);
  await field.press('Enter');
  const open = page.getByRole('button', { name: 'Скачать', exact: true });
  for (const theme of ['Тёмная', 'Светлая']) {
    await page.getByRole('button', { name: /^Тема / }).click();
    await page.getByRole('button', { name: theme, exact: true }).click();
    await open.press('Enter');
    await expect(page.getByRole('checkbox')).toBeChecked();
    await compare(page, 'guest' + theme);
    if (theme === 'Тёмная') await page.keyboard.press('Escape');
  }
  const file = page.waitForEvent('download');
  await page.getByText('Скачать CSV').click();
  expect((await file).suggestedFilename()).toBe('Поступления.csv');
  allow = false;
  await page.reload();
  await expect(page.getByText('Описание')).toBeVisible();
  await expect(open).toHaveCount(0);
});
