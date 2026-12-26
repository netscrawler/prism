import { accountAction, avatar } from './account-menu';
import { expect, test } from '@playwright/test';
import { button } from './graph-fixture';

import { id, api, session, mockLuaAnalysis } from './lua-fixture';

test.beforeEach(mockLuaAnalysis);

const script = {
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
  await expect(page.getByRole('link', { name: 'Создать скрипт' })).toHaveCount(0);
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
