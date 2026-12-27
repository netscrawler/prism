import { accountAction, avatar } from './account-menu';
import { expect, test } from '@playwright/test';
import { button } from './graph-fixture';

import { id, api, session, mockLuaAnalysis } from './lua-fixture';

test.beforeEach(mockLuaAnalysis);

const script = {
  actions: { view: true, use: true, edit: true, manage: true },
  id,
  name: 'daily',
  revision: 3,
  usage: [{ report_id: '42', report_name: 'Продажи', archived: true }],
};

test('@F34 @R26 поиск и возврат из карточки на страницу каталога', async ({ page }) => {
  await session(page);
  await page.route('**' + api + '*', (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('limit')).toBe('50');
    const offset = Number(params.get('offset'));
    expect([0, 50]).toContain(offset);
    const items =
      params.get('q') === 'day' ? [offset ? script : { ...script, id: '1', name: 'day_one' }] : [];
    return r.fulfill({ json: { items, total: items.length ? 51 : 0, offset, limit: 50 } });
  });
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({ json: { ...script, code: 'return {}' }, headers: { ETag: '"v3"' } }),
  );
  await page.goto('/scripts');
  await expect(page.getByText('Скриптов пока нет.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Создать скрипт' })).toBeVisible();
  const search = page.getByRole('searchbox');
  await search.fill('day');
  await button(page, 'Далее').click();
  const link = page.getByRole('link', { name: script.name, exact: true });
  const row = page.getByRole('row').filter({ has: link });
  await expect(row).toContainText('Продажи');
  await expect(row).toContainText('В архиве');
  await expect(row.getByRole('cell').last()).toHaveText('3');
  await link.click();
  await expect(page.getByRole('heading', { name: script.name })).toBeVisible();
  await page.route('**' + api + '/' + id + '/versions?*', (r) =>
    r.fulfill({ json: { items: [], total: 0 } }),
  );
  await button(page, 'История версий').click();
  await expect(page.getByText('История пуста.')).toBeVisible();
  await expect(page.getByRole('banner')).toContainText('Библиотека элементов / Lua');
  await expect(page.getByRole('link', { name: 'Lua', exact: true })).toHaveAttribute(
    'aria-current',
    'page',
  );
  await button(page, 'К списку Lua').click();
  await expect(search).toHaveValue('day');
  await expect(link).toBeFocused();
  await expect(button(page, 'Далее')).toBeDisabled();
});

test('@F34 повтор после ошибки каталога', async ({ page }) => {
  await session(page);
  await page.route('**' + api + '*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route(
    '**' + api + '*',
    (r) => r.fulfill({ status: 500, json: { request_id: 'req-list' } }),
    { times: 1 },
  );
  await page.goto('/scripts');
  await expect(page.getByRole('alert')).toContainText('Не удалось получить ответ');
  await expect(page.locator('body')).not.toContainText('req-list');
  await button(page, 'Обновить').click();
  await expect(page.getByText('Скриптов пока нет.')).toBeVisible();
});

test('@F34 @R26 зритель не получает данные списка и карточки', async ({ page }) => {
  await session(page, 'viewer');
  await page.route('**/api/v1/reports*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  const requests: string[] = [];
  page.on('request', (request) => {
    if (request.url().includes(api)) requests.push(request.url());
  });
  for (const path of ['/scripts', '/scripts/new', '/scripts/' + id]) {
    await page.goto(path);
    await expect(page).toHaveURL('/reports');
    await expect(page.getByText('Библиотека элементов')).toHaveCount(0);
    await expect(page.locator('a[href="/scripts"]')).toHaveCount(0);
  }
  expect(requests).toEqual([]);
});

test('@F34 @R26 потеря доступа закрывает код и несохранённый ввод', async ({ page }) => {
  await session(page, 'admin');
  const code = '-- private-library-code';
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({ json: { ...script, code }, headers: { ETag: '"v3"' } }),
  );
  await page.route('**/api/v1/reports*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/scripts/' + id);
  const field = page.getByLabel('Код Lua', { exact: true });
  await field.fill(code + '-draft');
  await session(page, 'viewer');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page).toHaveURL('/reports');
  await expect(page.getByText('Библиотека элементов')).toHaveCount(0);
  await expect(field).toHaveCount(0);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(
    await page.evaluate(() =>
      JSON.stringify([
        localStorage,
        sessionStorage,
        history.state,
        location.href,
        document.body.innerHTML,
      ]),
    ),
  ).not.toContain(code);
});

test('@F34 @R02 потерянный ответ создания проверяется по имени без повтора', async ({ page }) => {
  await session(page, 'admin');
  let writes = 0;
  await page.route('**' + api + '*', (route) => {
    if (route.request().method() === 'POST') {
      writes++;
      return route.fulfill({ status: 503, json: {} });
    }
    expect(new URL(route.request().url()).searchParams.get('q')).toBe(script.name);
    return route.fulfill({ json: { items: [script], total: 1 } });
  });
  await page.goto('/scripts/new');
  await page.getByLabel('Имя *').fill(script.name);
  await page.getByLabel('Код Lua', { exact: true }).fill('return {}');
  await expect(button(page, 'Выйти')).toHaveCount(0);
  await button(page, 'Создать').click();
  await expect(page.getByRole('link', { name: 'Открыть скрипт' })).toHaveAttribute(
    'href',
    '/scripts/' + id,
  );
  await expect(button(page, 'Создать')).toBeDisabled();
  expect(writes).toBe(1);
});

test('@F34 @R02 отказ проверки сессии и отмена выхода сохраняют код с исходной ревизией', async ({
  page,
}) => {
  await session(page, 'admin');
  let revision = 1;
  await page.route('**' + api + '/' + id, (r) =>
    r.fulfill({
      json: { ...script, revision, code: 'return ' + revision },
      headers: { ETag: '"v' + revision + '"' },
    }),
  );
  await page.goto('/scripts/' + id);
  const input = page.getByLabel('Код Lua', { exact: true });
  await input.fill('return 42');
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 503, json: {} }), { times: 1 });
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(input).toBeHidden();
  revision = 2;
  await button(page, 'Повторить проверку').click();
  await expect(input).toHaveValue('return 42');
  await expect(button(page, 'Сохранить')).toBeDisabled();
  await expect(page.getByText('return 2', { exact: true })).toBeVisible();
  await accountAction(page, 'Выйти');
  await expect(page.getByRole('dialog')).toHaveAccessibleName('Уйти без сохранения?');
  await expect(button(page, 'Остаться')).toBeFocused();
  await button(page, 'Остаться').click();
  await expect(avatar(page)).toBeFocused();
  await expect(input).toHaveValue('return 42');
});

test('@G09 редактор назначает права и передаёт скрипт только после подтверждения', async ({
  page,
}) => {
  await session(page);
  const none = { view: false, use: false, edit: false };
  const owner = { view: true, use: true, edit: true };
  const target = '00000000-0000-4000-8000-000000000003';
  const group = '00000000-0000-4000-8000-000000000004';
  const body = { owner_id: id, owner, groups: none, everyone: none, group_ids: [] };
  const path = '**' + api + '/' + id;
  let transferred = false;
  await page.route(path, (r) =>
    transferred
      ? r.fulfill({ status: 404, json: { error: 'not_found' } })
      : r.fulfill({ json: { ...script, code: 'return {}' }, headers: { ETag: '"code"' } }),
  );
  await page.route(path + '/access', (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({
        json: {
          ...body,
          creator_id: id,
          revision: 1,
          available_groups: [{ id: group, name: 'Логистика' }],
          available_owners: [
            { id, name: 'Анна' },
            { id: target, name: 'Иван' },
          ],
        },
        headers: { ETag: '"access"' },
      });
    expect(r.request().headers()['if-match']).toBe('"access"');
    expect(r.request().postDataJSON()).toEqual({
      ...body,
      owner_id: target,
      group_ids: [group],
      groups: { ...none, use: true },
      everyone: { ...none, use: true },
    });
    transferred = true;
    return r.fulfill({ status: 204 });
  });
  await page.goto('/scripts/' + id);
  await button(page, 'Доступ').click();
  await expect(page.getByLabel('Владелец · Изменять')).toBeDisabled();
  await page.getByLabel('Логистика').check();
  await button(page, 'Сбросить').click();
  await expect(page.getByRole('dialog')).toHaveAccessibleName(
    'Сбросить изменения доступа к скрипту «daily»?',
  );
  await expect(button(page, 'Отмена')).toBeFocused();
  await button(page, 'Отмена').click();
  await expect(page.getByLabel('Логистика')).toBeChecked();
  await page.getByLabel('Выбранные группы · Использовать').check();
  await page.getByLabel('Все пользователи · Использовать').check();
  await button(page, 'К списку Lua').click();
  await button(page, 'Остаться').click();
  await page.getByRole('combobox', { name: 'Владелец', exact: true }).selectOption(target);
  await button(page, 'Сохранить доступ').click();
  await expect(button(page, 'Отмена')).toBeFocused();
  await expect(page.getByRole('dialog')).toHaveAccessibleName(
    'Передать скрипт «daily» пользователю «Иван»?',
  );
  expect(transferred).toBe(false);
  await expect(page.getByRole('dialog')).toContainText('Администраторы сохранят полный доступ');
  await button(page, 'Передать скрипт').click();
  await expect(page.getByText('Объект недоступен.', { exact: true })).toBeVisible();
  await expect(page.getByLabel('Код Lua', { exact: true })).toHaveCount(0);
  expect(transferred).toBe(true);
});

test('@G09 отзыв при неизменном me убирает код и историю, включая поздний ответ', async ({
  page,
}) => {
  await session(page, 'admin');
  let revoked = false;
  const path = '**' + api + '/' + id;
  await page.route(path, (r) =>
    revoked
      ? r.fulfill({ status: 404, json: { error: 'not_found' } })
      : r.fulfill({ json: { ...script, code: '-- закрытый код' }, headers: { ETag: '"code"' } }),
  );
  await page.route('**' + api + '?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/scripts/' + id);
  const input = page.getByLabel('Код Lua', { exact: true });
  await input.fill('-- закрытый черновик');
  const held = new Promise<import('@playwright/test').Route>((resolve) => {
    void page.route(path + '/versions?*', (r) => resolve(r));
  });
  await button(page, 'История версий').click();
  const late = await held;
  revoked = true;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(input).toHaveCount(0);
  await late.fulfill({ json: { items: [], total: 0 } });
  await expect(page.getByRole('heading', { name: script.name })).toHaveCount(0);
  await expect(button(page, 'История версий')).toHaveCount(0);
  await page.getByRole('link', { name: 'К списку Lua' }).click();
  await expect(page).toHaveURL('/scripts');
  await page.goBack();
  await expect(page).toHaveURL('/scripts/' + id);
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(input).toHaveCount(0);
});

test('@G09 отказ записи лишает редактора правки без смены профиля', async ({ page }) => {
  await session(page);
  let editable = true;
  await page.route('**' + api + '/' + id, (r) => {
    if (r.request().method() === 'PUT') {
      editable = false;
      return r.fulfill({ status: 403, json: { error: 'forbidden' } });
    }
    return r.fulfill({
      json: {
        ...script,
        actions: { ...script.actions, edit: editable, manage: false },
        code: 'return 1',
      },
      headers: { ETag: '"script"' },
    });
  });
  await page.goto('/scripts/' + id);
  const input = page.getByLabel('Код Lua', { exact: true });
  await input.fill('return 2');
  await expect(button(page, 'Доступ')).toHaveCount(0);
  await expect(button(page, 'Удалить')).toHaveCount(0);
  await button(page, 'Сохранить').click();
  await expect(input).toHaveValue('return 1');
  await expect(input).not.toBeEditable();
  await expect(button(page, 'Сохранить')).toHaveCount(0);
});

test('@G09 конфликт прав сохраняет ввод до сверки и не повторяет запись', async ({ page }) => {
  await session(page);
  const path = '**' + api + '/' + id;
  const none = { view: false, use: false, edit: false };
  const tags: string[] = [];
  await page.route(path, (r) =>
    r.fulfill({ json: { ...script, code: 'return 1' }, headers: { ETag: '"script"' } }),
  );
  await page.route(path + '/access', (r) => {
    if (r.request().method() === 'PUT') {
      tags.push(r.request().headers()['if-match']!);
      return tags.length === 1
        ? r.fulfill({ status: 409, json: { error: 'version_conflict' } })
        : r.fulfill({ status: 204 });
    }
    return r.fulfill({
      json: {
        creator_id: id,
        owner_id: id,
        owner: { view: true, use: true, edit: true },
        groups: none,
        everyone: { ...none, use: tags.length > 0 },
        group_ids: [],
        revision: tags.length + 1,
        available_groups: [],
        available_owners: [{ id, name: 'Анна' }],
      },
      headers: { ETag: tags.length ? '"access2"' : '"access1"' },
    });
  });
  await page.goto('/scripts/' + id);
  await button(page, 'Доступ').click();
  const view = page.getByLabel('Все пользователи · Просматривать');
  await view.check();
  const rechecked = page.waitForResponse((r) => r.url().endsWith('/access'));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await rechecked;
  await expect(view).toBeChecked();
  await button(page, 'Сохранить доступ').click();
  await page.getByLabel('Вариант · Все пользователи').selectOption('local');
  await button(page, 'Применить перенос').click();
  expect(tags).toEqual(['"access1"']);
  await expect(view).toBeChecked();
  await button(page, 'Сохранить доступ').click();
  await expect(page.getByText('Доступ сохранён.')).toBeVisible();
  expect(tags).toEqual(['"access1"', '"access2"']);
});

test('@G09 передача в соседней вкладке закрывает управление, сохраняет просмотр', async ({
  page,
}) => {
  await session(page);
  const path = '**' + api + '/' + id;
  let owner = true;
  const none = { view: false, use: false, edit: false };
  await page.route(path, (r) =>
    r.fulfill({
      json: {
        ...script,
        actions: { ...script.actions, manage: owner, edit: owner },
        code: 'return 1',
      },
      headers: { ETag: '"script"' },
    }),
  );
  await page.route(path + '/access', (r) => {
    if (r.request().method() === 'PUT') owner = false;
    if (!owner) return r.fulfill({ status: 403, json: { error: 'forbidden' } });
    return r.fulfill({
      json: {
        creator_id: id,
        owner_id: id,
        owner: { view: true, use: true, edit: true },
        groups: none,
        everyone: { ...none, view: true },
        group_ids: [],
        revision: 1,
        available_groups: [],
        available_owners: [{ id, name: 'Анна' }],
      },
      headers: { ETag: '"access"' },
    });
  });
  await page.goto('/scripts/' + id);
  await button(page, 'Доступ').click();
  await page.getByLabel('Все пользователи · Использовать').check();
  await button(page, 'Сохранить доступ').click();
  await expect(page.getByText('Только чтение.', { exact: false })).toBeVisible();
  await expect(page.getByLabel('Код Lua', { exact: true })).toHaveValue('return 1');
  await expect(button(page, 'Доступ')).toHaveCount(0);
  await expect(page.getByRole('form', { name: 'Доступ к скрипту' })).toHaveCount(0);
  await expect(button(page, 'Удалить')).toHaveCount(0);
});

test('@G09 отзыв просмотра убирает строку и связи из открытого списка при том же профиле', async ({
  page,
}) => {
  await session(page);
  let granted = true;
  const path = '**' + api + '?*';
  await page.route(path, (r) =>
    r.fulfill({ json: granted ? { items: [script], total: 1 } : { items: [], total: 0 } }),
  );
  await page.goto('/scripts');
  const link = page.getByRole('link', { name: script.name, exact: true });
  await expect(link).toBeVisible();
  await expect(page.getByText('Продажи')).toBeVisible();
  granted = false;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Скриптов пока нет.')).toBeVisible();
  await expect(link).toHaveCount(0);
  await expect(page.getByText('Продажи')).toHaveCount(0);
});

test('@G09 исчезнувшие группа и кандидат видимы, ошибки записи можно исправить', async ({
  page,
}) => {
  await session(page);
  const path = '**' + api + '/' + id;
  const none = { view: false, use: false, edit: false };
  const groups = [
    { id: 'one', name: 'Север' },
    { id: 'two', name: 'Юг' },
  ];
  let removed = false;
  await page.route(path, (r) =>
    r.fulfill({ json: { ...script, code: 'return 1' }, headers: { ETag: '"script"' } }),
  );
  await page.route(path + '/access', (r) => {
    if (r.request().method() === 'PUT') {
      removed = true;
      return r.fulfill({
        status: 422,
        json: {
          error: 'validation_failed',
          fields: [{ field: 'group_ids', code: 'invalid_groups' }],
        },
      });
    }
    return r.fulfill({
      json: {
        creator_id: id,
        owner_id: id,
        owner: { view: true, use: true, edit: true },
        groups: none,
        everyone: none,
        group_ids: ['one', 'two'],
        revision: 1,
        available_groups: removed ? groups : [...groups, { id: 'three', name: 'Запад' }],
        available_owners: removed
          ? [{ id, name: 'Анна' }]
          : [
              { id, name: 'Анна' },
              { id: 'candidate', name: 'Иван' },
            ],
      },
      headers: { ETag: '"access"' },
    });
  });
  await page.goto('/scripts/' + id);
  await button(page, 'Доступ').click();
  await page.getByLabel('Север').uncheck();
  await page.getByLabel('Север').check();
  const save = button(page, 'Сохранить доступ');
  await expect(save).toBeDisabled();
  await page.getByLabel('Запад').check();
  const owner = page.getByRole('combobox', { name: 'Владелец' });
  await owner.selectOption('candidate');
  await save.click();
  await button(page, 'Передать скрипт').click();
  await expect(page.getByText('Группы · Выберите существующие группы без повторов.')).toBeVisible();
  await expect(owner.locator('option:checked')).toHaveText('Пользователь недоступен');
  await expect(save).toBeDisabled();
  await page.getByLabel('Недоступная группа').click();
  await expect(page.getByLabel('Недоступная группа')).toHaveCount(0);
  await owner.selectOption(id);
  await expect(save).toBeDisabled();
  await expect(page.getByText('Изменения доступа ещё не действуют.')).toHaveCount(0);
});
