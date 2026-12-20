import { expect, test } from '@playwright/test';
import { button, open } from './graph-fixture';

test('@F33 возврат из справочника сохраняет ссылку и обновляет подходящие секреты', async ({
  page,
}) => {
  const host = 'orders.test';
  let items = [{ id: '1', name: 'orders', host, revision: 1 }];
  await page.route('**/api/v1/secrets?*', (r) =>
    r.fulfill({ json: { items, total: items.length } }),
  );
  await open(page, {
    nodes: [
      { id: 'http', component: 'src.http', properties: { card_uuid: 'https://orders.test/items' } },
    ],
  });
  await button(page, 'Выбрать http').click();
  const select = page.getByLabel('Секрет', { exact: true });
  await select.selectOption('orders');
  await page.getByRole('link', { name: 'Справочник HTTP-секретов' }).click();
  await expect(page.getByRole('link', { name: 'orders', exact: true })).toBeVisible();
  items = [{ id: '2', name: 'fresh', host, revision: 1 }];
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({ json: { connections: [], secrets: ['fresh'] } }),
  );
  await page.getByRole('link', { name: 'Вернуться к черновику' }).click();
  await button(page, 'Схема').click();
  await button(page, 'Выбрать http').click();
  await expect(select.locator('option[value=fresh]')).toHaveCount(1);
  await expect(select).toHaveValue('orders');
  await expect(select).toHaveAttribute('aria-invalid', 'true');
});
