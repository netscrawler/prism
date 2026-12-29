import { expect, test, type Page } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/datasets/' + id;
const api = '**/api/v1' + path;

async function open(page: Page, level = 'manage') {
  await session(page);
  await page.route(api, (r) =>
    r.fulfill({ headers: { etag: '"7"' }, json: { id, name: 'Заказы', level } }),
  );
  await page.route(api + '/access', (r) =>
    r.fulfill({
      headers: { etag: '"7"' },
      json: { owner_id: id, users: [], groups: [], everyone: null },
    }),
  );
  await page.route('**/api/v1/groups*', (r) => r.fulfill({ json: { items: [] } }));
  await page.route('**/api/v1/connections?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/datasets?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto(path + '/access');
  await expect(page.getByText(/Ваш доступ/)).toBeVisible();
}

for (const archive of [true, false]) {
  const label = archive ? 'Архивировать' : 'Удалить';
  test(label + ' набор — отмена, скрытая зависимость, успех', async ({ page }) => {
    await open(page);
    let writes = 0;
    await page.route(api + (archive ? '/archive' : ''), async (r) => {
      expect(r.request().method()).toBe(archive ? 'POST' : 'DELETE');
      expect(r.request().headers()['if-match']).toBe('"7"');
      writes++;
      if (writes === 1) return r.fulfill({ status: 409, json: { error: 'dataset_in_use' } });
      await r.fulfill({ status: 204 });
    });
    const button = page.getByRole('button', { name: label + ' набор' });
    await button.click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toContainText('Заказы');
    await expect(dialog.getByText('Отмена')).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(button).toBeFocused();
    expect(writes).toBe(0);
    await button.click();
    await dialog.getByText(label, { exact: true }).click();
    await expect(page.getByText(/Набор используется/)).toBeVisible();
    await button.click();
    await dialog.getByText(label, { exact: true }).click();
    await expect(page).toHaveURL('/datasets');
    await expect(page.getByText('Нет доступных наборов данных.')).toBeVisible();
    expect(writes).toBe(2);
  });
}

test('Устаревшая ревизия блокирует удаление до перечитывания', async ({ page }) => {
  await open(page);
  await page.route(api, (r) => r.fulfill({ status: 409, json: { error: 'version_conflict' } }));
  const button = page.getByRole('button', { name: 'Удалить набор' });
  await button.click();
  await page.getByRole('dialog').getByText('Удалить', { exact: true }).click();
  await expect(page.getByText(/Сравните изменения/)).toBeVisible();
  await expect(button).toBeDisabled();
});

test('Редактор без управления не получает назначения и команды удаления', async ({ page }) => {
  let reads = 0;
  page.on('request', (r) => {
    if (r.url().endsWith('/api/v1' + path + '/access')) reads++;
  });
  await open(page, 'edit');
  await expect(page.getByText('Редактирование', { exact: false }).first()).toBeVisible();
  expect(reads).toBe(0);
  await expect(page.getByRole('button', { name: /Архивировать набор|Удалить набор/ })).toHaveCount(
    0,
  );
});

test('Отказ в удалении после отзыва прав скрывает назначения и карточку', async ({ page }) => {
  await open(page);
  await expect(page.getByLabel(/UUID владельца/)).toBeVisible();
  await page.route(api, (r) => r.fulfill({ status: 404, json: { error: 'not_found' } }));
  await page.getByRole('button', { name: 'Удалить набор' }).click();
  await page.getByRole('dialog').getByText('Удалить', { exact: true }).click();
  await expect(page).toHaveTitle(/Объект недоступен/);
  await expect(page.getByLabel(/UUID владельца/)).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Заказы' })).toHaveCount(0);
});
