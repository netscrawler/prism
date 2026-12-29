import { expect, test } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/datasets/' + id + '/history';
const api = '**/api/v1/datasets/' + id;
const created = '2026-12-27T14:00:00Z';
const old = '9007199254740993';
const results = [
  { id: 33, created_at: '2026-12-28T15:00:00Z', current: true },
  { id: 22, created_at: created, current: false },
];

test.beforeEach(async ({ page }) => {
  await session(page);
  await page.route(api, (r) =>
    r.fulfill({
      json: { id, level: 'edit', published: true, name: 'Заказы' },
      headers: { ETag: '"1"' },
    }),
  );
  const items = [2, 1].map((version) => ({
    version,
    name: 'Заказы',
    description: '',
    published_at: created,
  }));
  await page.route(api + '/versions?*', (r) => r.fulfill({ json: { items, total: items.length } }));
  await page.route(api + '/source?*', (r) =>
    r.fulfill({
      json: {
        version: Number(new URL(r.request().url()).searchParams.get('version')),
        tables: ['orders', 'sales'],
        parameters: [{ name: 'region', type: 'integer', required: true, has_default: false }],
      },
    }),
  );
  await page.route(api + '/results', (r) =>
    r.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({ items: results }).replace('"id":22', '"id":' + old),
    }),
  );
});

test('Восстановление точной версии без исполнения источников', async ({ page }) => {
  const writes: string[] = [];
  const bodies: string[] = [];
  page.on('request', (req) => {
    if (req.method() !== 'POST' || !req.url().includes('/datasets/')) return;
    if (!req.url().endsWith('/results')) writes.push(req.url());
    bodies.push(req.postData()!);
  });
  await page.route(api + '/results/' + old + '/restore', async (r) => {
    await page.route(api + '/results', (q) =>
      q.fulfill({ json: { items: [{ id: 44, current: true, created_at: created }] } }),
    );
    return r.fulfill({ status: 204 });
  });
  await page.goto(path);
  await page.getByRole('combobox', { name: 'Публикация', exact: true }).selectOption('1');
  await page.getByRole('combobox', { name: 'Таблица', exact: true }).selectOption('sales');
  const show = page.getByRole('button', { name: 'Показать версии данных' });
  await expect(show).toBeDisabled();
  await page.getByLabel(/^region/).fill(old);
  await show.click();
  const restore = page.getByRole('button', { name: 'Восстановить', exact: true });
  await expect(page.getByRole('cell').filter({ hasText: old })).toBeVisible();
  await restore.click();
  await expect(page.getByRole('dialog')).toContainText(old);
  await expect(page.getByRole('button', { name: 'Отмена' })).toBeFocused();
  await page.keyboard.press('Escape');
  expect(writes).toEqual([]);
  await restore.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Восстановить' }).click();
  await expect(
    page.getByRole('row').filter({ hasText: 'Текущая' }).locator('time'),
  ).toHaveAttribute('datetime', created);
  await expect(restore).toHaveCount(0);
  expect(writes).toHaveLength(1);
  expect(writes[0]).toContain('/results/' + old + '/restore');
  expect(bodies).toEqual(
    Array(3).fill('{"table":"sales","version":1,"params":{"region":' + old + '}}'),
  );
});

test('Смена выбора и отказ при восстановлении убирают старые действия', async ({ page }) => {
  await page.route(api + '/results/*/restore', (r) => r.fulfill({ status: 404, json: {} }));
  await page.goto(path);
  const region = page.getByLabel(/^region/);
  const show = page.getByRole('button', { name: 'Показать версии данных' });
  const restore = page.getByRole('button', { name: 'Восстановить', exact: true });
  await region.fill('1');
  await show.click();
  await expect(restore).toBeVisible();
  await region.fill('2');
  await expect(restore).toHaveCount(0);
  await show.click();
  await expect(restore).toBeVisible();
  await page.getByRole('combobox', { name: 'Таблица', exact: true }).selectOption('sales');
  await expect(restore).toHaveCount(0);
  await show.click();
  await expect(restore).toBeVisible();
  await page.getByRole('combobox', { name: 'Публикация', exact: true }).selectOption('1');
  await expect(restore).toHaveCount(0);
  await region.fill('2');
  await show.click();
  await restore.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Восстановить' }).click();
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(restore).toHaveCount(0);
  await page.route(api + '/results', (r) => r.fulfill({ json: { items: [] } }));
  await show.click();
  await expect(page.getByText('Нет сохранённых версий данных.')).toBeVisible();
});

test('Отказ при чтении таблиц требует ручного повтора, просмотр не даёт восстановление', async ({
  page,
}) => {
  await page.route(api, (r) =>
    r.fulfill({ json: { id, level: 'view', published: true, name: 'Заказы' } }),
  );
  let attempts = 0;
  await page.route(api + '/source?*', (r) =>
    ++attempts === 1 ? r.fulfill({ status: 403, json: {} }) : r.fallback(),
  );
  await page.goto(path);
  const retry = page.getByRole('button', { name: 'Повторить загрузку таблиц' });
  await expect(retry).toBeVisible();
  expect(attempts).toBe(1);
  await retry.click();
  await page.getByLabel(/^region/).fill('1');
  await page.getByRole('button', { name: 'Показать версии данных' }).click();
  await expect(page.getByText('Предыдущая')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Восстановить' })).toHaveCount(0);
  expect(attempts).toBe(2);
});
