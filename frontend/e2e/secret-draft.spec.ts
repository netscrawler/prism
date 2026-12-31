import { expect, test } from '@playwright/test';
import { session } from './lua-fixture';
import { button, open } from './graph-fixture';

for (const role of ['editor', 'admin']) {
  const tag = role === 'admin' ? '@UX03.01 ' : '';
  test(`${tag}@G02 № 087 @F33 ${role} · возврат из справочника сохраняет ссылку и обновляет подходящие секреты`, async ({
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
      const value = page.getByLabel('Значение *', { exact: true });
      await value.fill('draft-only');
      const writes: string[] = [];
      page.on('request', (request) => {
        if (request.method() !== 'GET' && request.url().includes('/api/v1/'))
          writes.push(request.url());
      });
      const moduleUrl =
        /\/(assets\/(?:retry-\d+\/)?runs-[^/]+\.js|src\/pages\/runs\/index\.ts)(\?.*)?$/;
      await page.route(moduleUrl, (route) => route.abort());
      const runs = page.locator('nav a[href="/runs"]');
      const error = page.getByRole('dialog', { name: 'Не удалось открыть раздел' });
      await runs.click();
      await error.getByRole('button', { name: 'Отмена' }).click();
      await expect(runs).toBeFocused();
      await expect(page).toHaveURL('/secrets/new');
      await expect(value).toHaveValue('draft-only');
      await runs.press('Enter');
      await expect(error).toBeVisible();
      await page.unroute(moduleUrl);
      await button(page, 'Повторить переход').click();
      await button(page, 'Остаться').click();
      await expect(page).toHaveURL('/secrets/new');
      await expect(value).toHaveValue('draft-only');
      expect(writes).toEqual([]);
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
