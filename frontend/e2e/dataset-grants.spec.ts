import { expect, test, type Page } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/datasets/' + id;
const api = '**/api/v1' + path;
const user = id.slice(0, -1) + '3';
const group = id.slice(0, -1) + '4';
const initial = { owner_id: id, everyone: null, groups: [], users: [] };

async function card(page: Page, level = 'manage', role = 'editor') {
  await session(page, role);
  await page.route(api, (r) =>
    r.fulfill({ json: { id, name: 'Заказы', level }, headers: { ETag: '"1"' } }),
  );
  await page.route('**/api/v1/groups', (r) =>
    r.fulfill({ json: { items: [{ id: group, name: 'Продажи' }] } }),
  );
  await page.route('**/api/v1/connections?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
}

test('Выдача и отзыв прав сохраняют все назначения с ревизией доступа', async ({ page }) => {
  await card(page);
  let rights = initial;
  await page.route(api + '/access', async (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({ json: rights, headers: { ETag: '"3"' } });
    expect(r.request().headers()['if-match']).toBe('"3"');
    rights = r.request().postDataJSON();
    await r.fulfill({ status: 204 });
  });
  await page.goto(path + '/access');
  const all = page.getByLabel('Все вошедшие');
  await all.selectOption('view');
  await expect(page.getByRole('button', { name: 'Удалить набор' })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Архивировать набор' })).toBeDisabled();
  await page.getByRole('button', { name: 'Отменить изменения' }).click();
  await expect(page.getByRole('button', { name: 'Удалить набор' })).toBeEnabled();
  await all.selectOption('view');
  await page.getByRole('button', { name: 'Добавить пользователя' }).click();
  await page.getByLabel('UUID пользователя 1').fill(user);
  await page.getByRole('combobox', { name: 'Права пользователя 1' }).selectOption('edit');
  await page.getByRole('button', { name: 'Добавить группу' }).click();
  await page.getByLabel('Группа 1').selectOption({ label: 'Продажи' });
  await page.getByRole('combobox', { name: 'Права группы 1' }).selectOption('manage');
  const save = page.getByRole('button', { name: 'Сохранить права' });
  const reloaded = page.waitForResponse(
    (r) => r.url().endsWith(path + '/access') && r.request().method() === 'GET',
  );
  await save.click();
  await reloaded;
  await expect(page.getByRole('combobox', { name: 'Права группы 1' })).toHaveValue('manage');
  expect(rights).toEqual({
    owner_id: id,
    everyone: 'view',
    users: [{ id: user, level: 'edit' }],
    groups: [{ id: group, level: 'manage' }],
  });
  await all.selectOption('');
  await page.getByRole('button', { name: 'Снять права пользователя 1' }).click();
  await page.getByRole('button', { name: 'Снять права группы 1' }).click();
  await save.click();
  await expect.poll(() => rights).toEqual(initial);
});

test('После подтверждения смены владельца утраченные права скрываются', async ({ page }) => {
  await card(page);
  let writes = 0;
  await page.route(api + '/access', async (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({ json: initial, headers: { ETag: '"3"' } });
    writes++;
    expect(r.request().postDataJSON()).toEqual({ ...initial, owner_id: user });
    await page.route(api, (req) => req.fulfill({ json: { id, level: 'use', name: 'Заказы' } }));
    await r.fulfill({ status: 204 });
  });
  await page.goto(path + '/access');
  const owner = page.getByLabel('UUID владельца');
  await owner.fill(user);
  const save = page.getByRole('button', { name: 'Сохранить права' });
  await save.click();
  const cancel = page.getByRole('button', { name: 'Отмена' });
  await expect(cancel).toBeFocused();
  await cancel.click();
  expect(writes).toBe(0);
  await save.click();
  await page.getByRole('button', { name: 'Сменить владельца' }).click();
  await expect(page).toHaveURL(path);
  await expect(owner).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Заказы' })).toBeVisible();
  expect(writes).toBe(1);
});

test('При конфликте редактор перечитывает права вручную', async ({ page }) => {
  await card(page);
  let writes = 0;
  await page.route(api + '/access', (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({
        json: { ...initial, everyone: writes ? 'edit' : null },
        headers: { ETag: '"5"' },
      });
    writes++;
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await page.goto(path + '/access');
  const all = page.getByLabel('Все вошедшие');
  await all.selectOption('use');
  await page.getByRole('button', { name: 'Сохранить права' }).click();
  await expect(page.getByText(/Сравните изменения/)).toBeVisible();
  await expect(all).toHaveValue('use');
  await page.getByRole('button', { name: 'Перечитать права' }).click();
  await expect(all).toHaveValue('edit');
  expect(writes).toBe(1);
});

test('Уровень edit и роль viewer исключают запрос назначений', async ({ page }) => {
  let reads = 0;
  await page.route(api + '/access', (r) => {
    reads++;
    return r.fulfill({ status: 403 });
  });
  for (const [level, role] of [
    ['edit', 'editor'],
    ['manage', 'viewer'],
  ]) {
    await card(page, level, role);
    await page.goto(path + '/access');
    await expect(page.getByRole('heading', { name: 'Заказы' })).toBeVisible();
    if (role === 'viewer') {
      await expect(page).toHaveURL(path);
      await expect(page.getByRole('link', { name: 'Доступ', exact: true })).toHaveCount(0);
    }
    await expect(page.getByLabel('UUID владельца')).toHaveCount(0);
  }
  expect(reads).toBe(0);
});

test('Согласование обновляет предупреждение без потери правок назначений', async ({ page }) => {
  await card(page);
  const connection = {
    id: user,
    kind: 'jira',
    name: 'Задачи',
    properties: { JiraHost: 'issues.example.com' },
  };
  await page.route(api + '/access', (r) => r.fulfill({ json: initial, headers: { ETag: '"1"' } }));
  await page.route('**/api/v1/connections?*', (r) =>
    r.fulfill({ json: { items: [connection], total: 1 } }),
  );
  await page.route('**/api/v1/connections/' + user, (r) =>
    r.fulfill({ json: connection, headers: { ETag: '"4"' } }),
  );
  await page.route(api + '/connections/' + user, (r) => r.fulfill({ status: 204 }));
  await page.route(
    api,
    (r) =>
      r.fulfill({
        json: { id, name: 'Заказы', level: 'manage', connection_warning: true },
        headers: { ETag: '"1"' },
      }),
    { times: 1 },
  );
  await page.goto(path + '/access');
  const all = page.getByLabel('Все вошедшие');
  await all.selectOption('view');
  await page.getByRole('combobox', { name: 'Подключение', exact: true }).selectOption(user);
  await expect(page.getByText(/issues.example.com/)).toBeVisible();
  const warning = page.getByText('Нет доступа к подключению.');
  await expect(warning).toBeVisible();
  await page.getByRole('button', { name: 'Разрешить публикацию' }).click();
  await expect(warning).toHaveCount(0);
  await expect(all).toHaveValue('view');
});
