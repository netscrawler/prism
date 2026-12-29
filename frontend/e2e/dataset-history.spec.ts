import { expect, test, type Page } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/datasets/' + id;
const api = '**/api/v1' + path;
const card = { id, name: 'Заказы', published: true, level: 'edit' };
const first = { version: 1, name: 'Заявки', description: '', published_at: '2026-12-29T05:34:12Z' };
const second = { ...first, name: card.name, version: 2 };
const message = 'Проверьте совместимость таблиц, колонок, параметров и зависимостей.';
const incompatible = {
  status: 422,
  json: {
    error: 'validation_failed',
    fields: [{ field: 'definition', code: 'incompatible_dataset', message }],
  },
};

async function open(page: Page, role = 'editor', level = 'edit') {
  await session(page, role);
  await page.route(api, (r) => r.fulfill({ json: { ...card, level }, headers: { ETag: '"7"' } }));
  await page.route(api + '/versions?*', (r) =>
    r.fulfill({ json: { items: [second, first], total: 2 } }),
  );
  await page.route(api + '/source*', (r) =>
    r.fulfill({ json: { version: 2, tables: ['orders'], parameters: [] } }),
  );
  await page.goto(path + '/history');
}

test('Зритель и пользователь с правом просмотра видят историю без отката', async ({ page }) => {
  await page.route(api + '/results', (r) =>
    r.fulfill({ json: { items: [{ id: 5, created_at: first.published_at, current: false }] } }),
  );
  for (const [role, level] of [
    ['viewer', 'manage'],
    ['editor', 'view'],
  ]) {
    await open(page, role, level);
    await expect(page.getByRole('cell', { name: /Заявки/ })).toBeVisible();
    await expect(page.locator('time').first()).toHaveAttribute('datetime', second.published_at);
    await page.getByRole('button', { name: 'Показать версии данных' }).click();
    await expect(page.getByRole('table', { name: 'Сохранённые данные' })).toBeVisible();
    await expect(page.getByRole('button', { name: /Откатить|Восстановить/ })).toHaveCount(0);
  }
});

test('Отмена и подтверждение отката с ревизией карточки обновляют определение', async ({
  page,
}) => {
  let writes = 0;
  await page.route(api + '/rollback', async (r) => {
    writes++;
    expect(r.request().headers()['if-match']).toBe('"7"');
    expect(r.request().postDataJSON()).toEqual({ version: 1 });
    await page.route(api, (req) =>
      req.fulfill({ json: { ...card, name: first.name }, headers: { ETag: '"8"' } }),
    );
    await page.route(api + '/versions?*', (req) =>
      req.fulfill({ json: { items: [{ ...first, version: 3 }, second, first], total: 3 } }),
    );
    await r.fulfill({ json: { version: 3 }, headers: { ETag: '"8"' } });
  });
  await open(page);
  const rollback = page.getByRole('button', { name: 'Откатить к версии 1' });
  await rollback.click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  expect(writes).toBe(0);
  await rollback.click();
  await dialog.getByRole('button', { name: 'Откатить' }).click();
  await expect(page.getByRole('heading', { name: first.name })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Откатить к версии 3' })).toBeVisible();
  expect(writes).toBe(1);
});

test('Несовместимость и конфликт ревизии без автоматического отката', async ({ page }) => {
  let writes = 0;
  await page.route(api + '/rollback', (r) =>
    r.fulfill(++writes === 1 ? incompatible : { status: 409, json: { error: 'version_conflict' } }),
  );
  await open(page);
  const rollback = page.getByRole('button', { name: 'Откатить к версии 1' });
  const confirm = page.getByRole('dialog').getByRole('button', { name: 'Откатить' });
  await rollback.click();
  await confirm.click();
  await expect(page.getByRole('alert')).toContainText(message);
  await rollback.click();
  await confirm.click();
  await expect(page.getByRole('alert')).toContainText('Сравните изменения');
  await page.getByRole('button', { name: 'Перечитать набор' }).click();
  await expect(rollback).toBeEnabled();
  expect(writes).toBe(2);
});

test('Публикация сообщает о несовместимости определения', async ({ page }) => {
  await session(page);
  await page.route(api, (r) => r.fulfill({ json: card }));
  await page.route(api + '/draft', (r) =>
    r.fulfill({
      headers: { ETag: '"7"' },
      json: { name: card.name, definition: { schema_version: 2, nodes: [], outputs: [] } },
    }),
  );
  await page.route(api + '/publish', (r) => r.fulfill(incompatible));
  await page.goto(path + '/refresh');
  await page.getByRole('button', { name: 'Опубликовать', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText(message);
});

test('Отказ в чтении публикаций требует ручного повтора', async ({ page }) => {
  await session(page);
  await page.route(api, (r) => r.fulfill({ json: { ...card, level: 'view' } }));
  let reads = 0;
  await page.route(api + '/versions?*', (r) =>
    r.fulfill(++reads === 1 ? { status: 403, json: {} } : { json: { items: [], total: 0 } }),
  );
  await page.goto(path + '/history');
  await page.getByRole('button', { name: 'Повторить загрузку публикаций' }).click();
  await expect(page.getByText('Нет опубликованных версий.')).toBeVisible();
  expect(reads).toBe(2);
});
