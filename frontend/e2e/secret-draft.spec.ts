import { expect, test } from '@playwright/test';
import { session } from './lua-fixture';
import { button, open } from './graph-fixture';

for (const role of ['editor', 'admin']) {
  test(`@G02 № 087 @F33 ${role} · возврат из справочника сохраняет ссылку и обновляет подходящие секреты`, async ({
    page,
  }) => {
    const host = 'orders.test';
    let items = [{ id: '1', name: 'orders', host, revision: 1 }];
    await page.route('**/api/v1/secrets?*', (r) =>
      r.fulfill({ json: { items, total: items.length } }),
    );
    await open(page, {
      nodes: [
        {
          id: 'http',
          component: 'src.http',
          properties: { card_uuid: 'https://orders.test/items' },
        },
      ],
    });
    if (role === 'admin') {
      await session(page, role);
      await page.reload();
      await button(page, 'Схема').click();
    }
    await button(page, 'Выбрать http').click();
    const select = page.getByLabel('Секрет', { exact: true });
    await select.selectOption('orders');
    await page.getByRole('link', { name: 'HTTP-авторизация в подключениях' }).click();
    await expect(page.getByRole('link', { name: 'orders', exact: true })).toBeVisible();
    if (role === 'admin') {
      await page.getByRole('link', { name: 'Создать секрет' }).click();
      await page.locator('input[name=name]').fill('newSecret');
      await page.goBack();
      await button(page, 'Уйти без сохранения').click();
      await expect(page).toHaveURL('/secrets');
    }
    items = [{ id: '2', name: 'fresh', host, revision: 1 }];
    await page.route('**/api/v1/dictionaries', (r) =>
      r.fulfill({ json: { connections: [], secrets: ['fresh'] } }),
    );
    await page.goBack();
    await expect(button(page, 'Выбрать http')).toHaveAttribute('aria-pressed', 'true');
    await expect(select.locator('option[value=fresh]')).toHaveCount(1);
    await expect(select).toHaveValue('orders');
    await expect(select).toHaveAttribute('aria-invalid', 'true');
  });
}
