import { expect, test, type Page } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/dashboards/' + id;
const api = '**/api/v1' + path;
const other = '00000000-0000-4000-8000-000000000003';
const definition = { schema_version: 2, panels: [] };
const initial = { name: 'Запасы', description: '', definition };
const previous = { ...initial, name: 'Остатки' };
const first = { ...previous, version: 1, author_id: other, published_at: '2026-12-01T10:00:00Z' };
const second = { ...initial, version: 2, author_id: id, published_at: '2026-12-02T10:00:00Z' };

async function open(page: Page, level: 'edit' | 'publish' | 'manage') {
  await session(page);
  const state = { etag: '"2"', doc: initial, denied: false };
  await page.route(api, (r) =>
    state.denied
      ? r.fulfill({ status: 404, json: {} })
      : r.fulfill({ json: { id, level, ...state.doc }, headers: { ETag: state.etag } }),
  );
  await page.route(api + '/draft', (r) =>
    r.fulfill({ json: state.doc, headers: { ETag: state.etag } }),
  );
  await page.route(api + '/versions?*', (r) =>
    r.fulfill({ json: { items: [second, first], total: 2 } }),
  );
  await page.goto(path + '?edit=1');
  await page.getByRole('button', { name: /^Версии/ }).click();
  await expect(page.getByText('Автор — ' + other)).toBeVisible();
  return state;
}

test('Редактор сравнивает версии и переходит к личной копии', async ({ page }) => {
  await page.route(api + '/compare?*', (r) => {
    expect(new URL(r.request().url()).searchParams.get('from')).toBe('1');
    expect(new URL(r.request().url()).searchParams.get('to')).toBe('2');
    return r.fulfill({ json: { from: first, to: second } });
  });
  await page.route(api + '/duplicate', (r) => {
    expect(r.request().headers()['if-match']).toBe('"2"');
    return r.fulfill({ status: 201, json: { id: other }, headers: { ETag: '"1"' } });
  });
  const copy = '**/api/v1/dashboards/' + other;
  await page.route(copy, (r) =>
    r.fulfill({
      json: { id: other, level: 'manage', name: 'Копия', description: '' },
      headers: { ETag: '"1"' },
    }),
  );
  await page.route(copy + '/draft', (r) =>
    r.fulfill({ json: { ...initial, name: 'Копия' }, headers: { ETag: '"1"' } }),
  );
  await open(page, 'edit');
  await expect(
    page.getByRole('button', { name: /Опубликовать|Восстановить|Архивировать/ }),
  ).toHaveCount(0);
  await page.getByRole('button', { name: 'Сравнить' }).click();
  const diff = page.getByRole('table', { name: 'Сравнение версий' });
  await expect(diff).toContainText('Остатки');
  await expect(diff).toContainText('Запасы');
  await page.getByRole('button', { name: 'Создать копию' }).click();
  await expect(page).toHaveURL('/dashboards/' + other + '?edit=1');
  await expect(page.getByLabel('Название дашборда')).toHaveValue('Копия');
});

test('Публикация и откат используют последовательные ревизии', async ({ page }) => {
  const state = await open(page, 'publish');
  await expect(page.getByRole('button', { name: 'Архивировать дашборд' })).toHaveCount(0);
  await page.route(api + '/publish', (r) => {
    expect(r.request().headers()['if-match']).toBe('"2"');
    state.etag = '"3"';
    return r.fulfill({ status: 204, headers: { ETag: state.etag } });
  });
  await page.route(api + '/versions/1/rollback', (r) => {
    expect(r.request().headers()['if-match']).toBe('"3"');
    state.etag = '"4"';
    state.doc = previous;
    return r.fulfill({ status: 204, headers: { ETag: state.etag } });
  });
  await page.getByRole('button', { name: 'Опубликовать' }).click();
  await page.getByRole('button', { name: 'Версии', exact: true }).click();
  await page.getByRole('button', { name: 'Восстановить версию 1' }).click();
  await page.getByRole('button', { name: 'Восстановить и опубликовать' }).click();
  await expect(page.getByLabel('Название дашборда')).toHaveValue('Остатки');
});

test('Управляющий снимает назначение и теряет доступ при передаче владения', async ({ page }) => {
  await page.route(api + '/access', (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({
        headers: { ETag: '"2"' },
        json: { owner_id: id, everyone: 'view', users: [{ id: other, level: 'edit' }], groups: [] },
      });
    expect(r.request().headers()['if-match']).toBe('"2"');
    expect(r.request().postDataJSON()).toEqual({
      owner_id: other,
      everyone: null,
      users: [],
      groups: [],
    });
    state.denied = true;
    return r.fulfill({ status: 204, headers: { ETag: '"3"' } });
  });
  const state = await open(page, 'manage');
  await page.getByRole('button', { name: 'Снять права пользователя 1' }).click();
  await page.getByLabel('Все вошедшие').selectOption('');
  await page.getByLabel('UUID владельца').fill(other);
  const reopened = page.waitForResponse(api + '/access');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await reopened;
  await expect(page.getByLabel('UUID владельца')).toHaveValue(other);
  await expect(page.getByRole('button', { name: 'Опубликовать' })).toBeDisabled();
  await page.getByRole('button', { name: 'Сохранить права' }).click();
  await page.getByRole('button', { name: 'Сменить владельца' }).click();
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page.getByText('Запасы', { exact: false })).toHaveCount(0);
  await expect(page.getByLabel('UUID владельца')).toHaveCount(0);
});

test('Чужую ревизию прав не подставляют в архивирование', async ({ page }) => {
  await page.route(api + '/access', (r) =>
    r.fulfill({
      headers: { ETag: '"3"' },
      json: { owner_id: id, everyone: null, users: [], groups: [] },
    }),
  );
  await page.route(api + '/archive', (r) => {
    expect(r.request().headers()['if-match']).toBe('"2"');
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await open(page, 'manage');
  await expect(page.getByRole('alert')).toContainText('Ревизия прав отличается');
  await page.getByRole('button', { name: 'Архивировать дашборд' }).click();
  await page.getByRole('button', { name: 'Архивировать', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Перечитать дашборд' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Архивировать дашборд' })).toBeDisabled();
});

test('Архивирование с подтверждением возвращает в каталог', async ({ page }) => {
  await page.route(api + '/access', (r) =>
    r.fulfill({
      headers: { ETag: '"2"' },
      json: { owner_id: id, everyone: null, users: [], groups: [] },
    }),
  );
  await page.route(api + '/archive', (r) => {
    expect(r.request().headers()['if-match']).toBe('"2"');
    return r.fulfill({ status: 204, headers: { ETag: '"3"' } });
  });
  await page.route('**/api/v1/dashboards?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await open(page, 'manage');
  await page.getByRole('button', { name: 'Архивировать дашборд' }).click();
  await expect(page.getByRole('button', { name: 'Отмена' })).toBeFocused();
  await page.getByRole('button', { name: 'Архивировать', exact: true }).click();
  await expect(page).toHaveURL('/dashboards');
  await expect(page.getByText('Нет доступных дашбордов.')).toBeVisible();
});
