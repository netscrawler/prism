import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/dashboards';
const api = '**/api/v1' + path;

test('Дашборды — возврат к странице и выбранной строке', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(api + '?*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('limit')).toBe('50');
    const name = params.get('offset') === '50' ? 'Продажи' : 'Запасы';
    return r.fulfill({
      json: { items: [{ id, name, description: 'За неделю', level: 'view' }], total: 51 },
    });
  });
  await page.route(api + '/' + id + '/view', (r) =>
    r.fulfill({
      json: {
        version: 1,
        name: 'Продажи',
        items: [],
        tabs: [],
        panels: {},
        options: {},
        option_warnings: {},
      },
    }),
  );
  await page.goto(path);
  await expect(page.getByRole('link', { name: 'Запасы' })).toBeVisible();
  await page.getByRole('button', { name: 'Далее' }).click();
  const link = page.getByRole('link', { name: 'Продажи' });
  await link.click();
  await expect(page).toHaveURL(path + '/' + id);
  await expect(page.getByRole('heading', { name: 'Продажи' })).toBeVisible();
  await page.getByRole('link', { name: 'К дашбордам' }).click();
  await expect(link).toBeFocused();
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.reload();
  await expect(page.getByText('Нет доступных дашбордов.')).toBeVisible();
  await expect(link).toHaveCount(0);
});

test('Дашборды — загрузка и пустой каталог после повтора', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route(
    api + '?*',
    async (r) => {
      await expect(page.getByText('Загружаем дашборды…')).toBeVisible();
      await r.fulfill({ status: 500, json: {} });
    },
    { times: 1 },
  );
  await page.goto(path);
  await page.getByRole('button', { name: 'Повторить', exact: true }).click();
  await expect(page.getByText('Нет доступных дашбордов.')).toBeVisible();
});
