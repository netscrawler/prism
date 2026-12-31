import { expect, test, type Page } from '@playwright/test';
import { id, session } from './lua-fixture';

const admin = {
  id: id.replace(/2$/, '3'),
  login: 'boris',
  display_name: 'Борис',
  email: 'boris@example.org',
  source: 'local',
  role: 'admin',
  permissions: ['manage_delivery', 'publish_reports'],
  groups: [],
  disabled: false,
  locked: false,
  telegram_linked: false,
  last_login_at: null,
  created_at: '2026-01-01T10:00:00Z',
  revision: 1,
};
const api = '**/api/v1/users/' + admin.id;
const headers = { ETag: '"user-v1"' };

test.beforeEach(async ({ page }) => {
  await session(page, 'admin');
  await page.route('**/api/v1/groups', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/users/*/tokens', (r) => r.fulfill({ json: { items: [], total: 0 } }));
});

async function confirmAction(page: Page, name: string) {
  await page.getByRole('button', { name, exact: true }).click({ timeout: 5000 });
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText(admin.login);
  await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
  return dialog;
}

test('@F39 самозащита администратора', async ({ page }) => {
  await page.route('**/api/v1/users/' + id, (r) =>
    r.fulfill({ headers, json: { ...admin, id, login: 'anna', display_name: 'Анна Волкова' } }),
  );
  await page.goto('/users/' + id);
  await expect(page.getByText(/меню пользователя.*Пароль/)).toBeVisible();
  await expect(page.getByRole('main').locator('a[href="/password"]')).toHaveCount(0);
  await expect(
    page.getByRole('button', { name: /^(Сбросить пароль|Отключить|Удалить)$/ }),
  ).toHaveCount(0);
  await expect(page.getByLabel(/^Роль/)).toBeDisabled();
});

test('@F39 при параллельном понижении двух local-admin сервер защищает последнего', async ({
  page,
}) => {
  let writes = 0;
  let refreshed = false;
  await page.route(api, (r) => {
    if (r.request().method() === 'PUT') {
      writes++;
      expect(r.request().headers()['if-match']).toBe(headers.ETag);
      expect(r.request().postDataJSON()).toMatchObject({ role: 'viewer', permissions: [] });
      // Другой запрос уже понизил второго администратора.
      return r.fulfill({ status: 409, json: { error: 'last_local_admin' } });
    }
    refreshed = writes > 0;
    return r.fulfill({ headers, json: admin });
  });
  await page.goto('/users/' + admin.id);
  await page.getByLabel(/^Роль/).selectOption('viewer', { timeout: 5000 });
  await expect(page.getByText(/публичн.*ссыл/i)).toBeVisible();
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(page.getByText(/последн.*администратор/i)).toBeVisible();
  await expect.poll(() => refreshed).toBe(true);
  await expect(page.getByLabel(/^Роль/)).toHaveValue('admin');
  expect(writes).toBe(1);
});

test('@F39 включение LDAP без роли по ETag', async ({ page }) => {
  let user = { ...admin, source: 'ldap', role: 'none', permissions: [], disabled: true };
  await page.route(api, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe(headers.ETag);
      expect(r.request().postDataJSON()).toEqual({ disabled: false });
      user = { ...user, disabled: false, revision: 2 };
    }
    return r.fulfill({ headers: user.disabled ? headers : { ETag: '"user-v2"' }, json: user });
  });
  await page.goto('/users/' + admin.id);
  const dialog = await confirmAction(page, 'Включить');
  await dialog.getByRole('button', { name: 'Включить' }).click();
  await expect(page.getByRole('button', { name: 'Отключить' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Сбросить пароль' })).toHaveCount(0);
  expect(user.disabled).toBe(false);
});

test('@F39 завершение всех сеансов выбранной учётки без отзыва токенов', async ({ page }) => {
  await page.route(api, (r) => r.fulfill({ headers, json: admin }));
  const requests: string[] = [];
  await page.route(api + '/**', (r) => {
    if (r.request().method() === 'GET') return r.fallback();
    requests.push(r.request().method() + ' ' + new URL(r.request().url()).pathname);
    return r.fulfill({ status: 204 });
  });
  await page.goto('/users/' + admin.id);
  const dialog = await confirmAction(page, 'Завершить все сеансы');
  await expect(dialog).toContainText(/токен/i);
  expect(requests).toEqual([]);
  await dialog.getByRole('button', { name: /Завершить/ }).click();
  await expect(dialog).toBeHidden();
  expect(requests).toEqual(['DELETE /api/v1/users/' + admin.id + '/sessions']);
});

test('@G07 № 019 @F39 фильтры, возврат к строке и отсутствие запросов на каждую учётку', async ({
  page,
}) => {
  const user = { ...admin, id, login: 'anna' };
  let details = 0;
  await page.route('**/api/v1/users/' + id, (r) => {
    details++;
    return r.fulfill({ json: user, headers: { ETag: '"v1"' } });
  });
  let params: Record<string, string> | undefined;
  await page.route('**/api/v1/users?*', (r) => {
    params = Object.fromEntries(new URL(r.request().url()).searchParams);
    return r.fulfill({ json: { items: [user], total: 1 } });
  });
  await page.goto('/users');
  const search = page.getByRole('searchbox');
  await search.fill('ann');
  await page.getByLabel('Источник').selectOption('local');
  await page.getByLabel('Роль').selectOption('admin');
  await page.getByLabel('Состояние').selectOption('false');
  await expect
    .poll(() => params)
    .toMatchObject({
      q: 'ann',
      source: 'local',
      role: 'admin',
      disabled: 'false',
      offset: '0',
      limit: '50',
    });
  const row = page.getByRole('link', { name: 'anna', exact: true });
  await expect(row).toBeVisible();
  expect(details).toBe(0);
  await row.click();
  await expect.poll(() => details).toBe(1);
  await page.goBack();
  await expect(search).toHaveValue('ann');
  await expect(row).toBeFocused();
  await expect(page.getByLabel('Состояние')).toHaveValue('false');
  await page.getByLabel('Роль').selectOption('');
  await expect
    .poll(() => params)
    .toEqual({ q: 'ann', source: 'local', disabled: 'false', offset: '0', limit: '50' });
  await page.getByRole('button', { name: 'Сбросить' }).click();
  await expect.poll(() => params).toEqual({ offset: '0', limit: '50' });
  await expect(search).toHaveValue('');
});

test('@A01 № 007, 165, 166 @F39 создание local сохраняет только права выбранной роли', async ({
  page,
}) => {
  const password = 'local-test-only!';
  const group = { id, name: 'Смена' };
  const user = { ...admin, role: 'viewer', permissions: [], groups: [group] };
  await page.route('**/api/v1/groups', (r) => r.fulfill({ json: { items: [group], total: 1 } }));
  await page.route('**/api/v1/users', (r) => {
    expect(r.request().postDataJSON()).toEqual({
      login: user.login,
      password,
      display_name: user.display_name,
      email: '',
      role: 'viewer',
      permissions: [],
      groups: [id],
    });
    return r.fulfill({ status: 201, json: user, headers });
  });
  await page.route(api, (r) => r.fulfill({ headers, json: user }));
  await page.goto('/users/new');
  await page.getByRole('button', { name: 'Создать', exact: true }).click();
  await expect(page.locator('input[aria-invalid=true]')).toHaveCount(3);
  await page.getByRole('button', { name: /Введите имя/ }).click();
  await expect(page.getByLabel(/^Имя/)).toBeFocused();
  const login = page.getByLabel(/^Логин/);
  await login.fill(user.login);
  for (const label of [/^Начальный пароль/, /^Имя/, /^Почта/, /^Роль/]) {
    await page.keyboard.press('Tab');
    await expect(page.getByLabel(label)).toBeFocused();
  }
  await page.getByLabel(/^Имя/).fill(user.display_name);
  await page.getByLabel(/^Начальный пароль/).fill(password);
  const role = page.getByLabel(/^Роль/);
  await role.selectOption('editor');
  await expect(page.getByText(/SQL.*Lua/)).toBeVisible();
  await expect(page.getByLabel('Управление доставкой')).toHaveAccessibleDescription(
    /просмотр и изменение.*использования.*запуска.*сам отчёт/i,
  );
  await page.getByLabel('Публикация отчётов').check();
  await page.getByLabel('Управление доставкой').check();
  await role.selectOption('viewer');
  await role.press('Tab');
  await expect(page.getByLabel('Смена')).toBeFocused();
  await page.getByLabel('Смена').check();
  await page.getByRole('button', { name: 'Создать', exact: true }).click();
  await expect(page).toHaveURL('/users/' + user.id);
  await expect(page.getByText('Учётная запись создана.')).toBeVisible();
  await expect(page.getByLabel('Смена')).toBeChecked();
  await role.selectOption('editor');
  await expect(page.getByLabel('Управление доставкой')).not.toBeChecked();
  await expect(page.getByLabel(/^Новый пароль/)).toHaveValue('');
});

test('@F39 после CSRF и конфликта сохраняет ввод и переносит правку только вручную', async ({
  page,
}) => {
  let writes = 0;
  let user = admin;
  await page.route(api, (r) => {
    if (r.request().method() === 'PUT') {
      writes++;
      if (writes === 1) return r.fulfill({ status: 403, json: { error: 'csrf_failed' } });
      if (writes === 2) {
        user = { ...user, display_name: 'Борис Петров', revision: 2 };
        return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
      }
      expect(r.request().headers()['if-match']).toBe('"user-v2"');
      expect(r.request().postDataJSON()).toMatchObject({
        email: 'changed@example.org',
        display_name: 'Борис Петров',
      });
      user = { ...user, email: 'changed@example.org', revision: 3 };
    }
    return r.fulfill({ headers: { ETag: '"user-v' + user.revision + '"' }, json: user });
  });
  await page.goto('/users/' + admin.id);
  const email = page.getByLabel('Почта');
  const save = page.getByRole('button', { name: 'Сохранить', exact: true });
  await email.fill('changed@example.org');
  await save.click();
  await expect(page.getByText(/повторите действие вручную/i).first()).toBeVisible();
  await expect(save).toBeEnabled();
  expect(writes).toBe(1);
  await save.click();
  await page.getByRole('button', { name: 'Перенести изменения' }).click();
  await expect(email).toHaveValue('changed@example.org');
  await expect(page.getByLabel(/^Имя/)).toHaveValue('Борис Петров');
  expect(writes).toBe(2);
  await save.click();
  await expect(page.getByText('Изменения сохранены.')).toBeVisible();
});

test('@F39 администратор может аннулировать код ещё до привязки Telegram', async ({ page }) => {
  await page.route(api, (r) => r.fulfill({ headers, json: admin }));
  let calls = 0;
  await page.route(api + '/telegram-link', (r) => {
    expect(r.request().method()).toBe('DELETE');
    expect(r.request().headers()['if-match']).toBe(headers.ETag);
    calls++;
    return r.fulfill({ status: 204 });
  });
  await page.goto('/users/' + admin.id);
  const name = 'Аннулировать код Telegram';
  const dialog = await confirmAction(page, name);
  await dialog.getByRole('button', { name }).click();
  await expect.poll(() => calls).toBe(1);
});

test('@G05 № 009 возврат из создания учётной записи по закладке и из списка', async ({ page }) => {
  await page.route('**/api/v1/users?*', (r) => r.fulfill({ json: { items: [admin], total: 1 } }));
  await page.goto('/users/new');
  const back = page.getByRole('button', { name: 'К учётным записям' });
  const title = page.getByRole('heading', { name: 'Новая локальная учётная запись' });
  await expect(title).toBeVisible();
  const box = (await back.boundingBox())!;
  const heading = (await title.boundingBox())!;
  expect(heading.y).toBeGreaterThanOrEqual(box.y + box.height);
  await back.click();
  await expect(page).toHaveURL('/users');
  const search = page.getByRole('searchbox');
  await search.fill('bor');
  const create = page.getByRole('link', { name: 'Создать учётную запись' });
  await create.click();
  const login = page.getByLabel(/^Логин/);
  await login.fill('boris');
  await back.click();
  await page.getByRole('button', { name: 'Остаться' }).click();
  await expect(back).toBeFocused();
  await expect(login).toHaveValue('boris');
  await back.click();
  await page.getByRole('button', { name: 'Уйти без сохранения' }).click();
  await expect(create).toBeFocused();
  await expect(search).toHaveValue('bor');
});

test('@A01 № 079 права роли в списке и карточке без пустых контактов', async ({ page }) => {
  const editor = { ...admin, role: 'editor', display_name: '', email: '', permissions: [] };
  await page.route('**/api/v1/users?*', (r) =>
    r.fulfill({ json: { items: [editor, { ...admin, id, login: 'anna', email: '' }], total: 2 } }),
  );
  await page.route(api, (r) => r.fulfill({ headers, json: editor }));
  await page.goto('/users');
  const row = page.getByRole('row').filter({ hasText: editor.login });
  await expect(row).toContainText(/SQL.*Lua/);
  await expect(row).toContainText('Дополнительных полномочий нет');
  await expect(row.locator('td').first()).not.toContainText('—');
  await expect(page.getByRole('row').filter({ hasText: 'anna' })).toContainText('Полный доступ');
  await page.getByRole('link', { name: editor.login }).click();
  const info = page.locator('dl').filter({ hasText: 'Последний вход' });
  await expect(info).toContainText(/SQL.*Lua/);
  await expect(info.locator('dt').filter({ hasText: /^(Имя|Почта)$/ })).toHaveCount(0);
});

test('@A01 № 165 выбор редактора сохраняется до записи другой роли', async ({ page }) => {
  let user = { ...admin, role: 'editor', permissions: [] as string[] };
  await page.route(api, (r) => {
    if (r.request().method() === 'PUT') {
      const body = r.request().postDataJSON();
      expect(body).toMatchObject(
        user.revision === 1
          ? { role: 'editor', permissions: admin.permissions }
          : { role: 'viewer', permissions: [] },
      );
      user = { ...user, ...body, revision: user.revision + 1 };
    }
    return r.fulfill({ json: user, headers: { ETag: '"user-v' + user.revision + '"' } });
  });
  await page.goto('/users/' + admin.id);
  const role = page.getByLabel(/^Роль/);
  const delivery = page.getByLabel('Управление доставкой');
  const flags = [delivery, page.getByLabel('Публикация отчётов')];
  for (const flag of flags) await flag.check();
  await role.selectOption('viewer');
  await role.selectOption('editor');
  for (const flag of flags) await expect(flag).toBeChecked();
  const save = page.getByRole('button', { name: 'Сохранить', exact: true });
  await save.click();
  await expect(page.getByText('Ревизия 2')).toBeVisible();
  await expect(page.locator('dl').filter({ hasText: 'Последний вход' })).toContainText(
    /Управление доставкой.*Публикация отчётов/,
  );
  await role.selectOption('viewer');
  await expect(page.getByText(/ссылки пользователя будут отозваны/)).toBeVisible();
  await save.click();
  await expect(page.getByText('Ревизия 3')).toBeVisible();
  await role.selectOption('editor');
  for (const flag of flags) await expect(flag).not.toBeChecked();

  // Возврат к исходному зрителю снимает признак изменений формы.
  await delivery.check();
  await role.selectOption('viewer');
  await expect(save).toBeDisabled();
  await role.selectOption('editor');
  await expect(delivery).toBeChecked();
  await page.getByRole('button', { name: 'Отменить правки' }).click();
  await role.selectOption('editor');
  await expect(delivery).not.toBeChecked();
});

test('@UX03.03 до записи роли видны последствия для открытых форм', async ({ page }) => {
  let writes = 0;
  await page.route(api, (r) => {
    if (r.request().method() === 'PUT') writes++;
    return r.fulfill({ headers, json: { ...admin, role: 'editor', permissions: [] } });
  });
  await page.goto('/users/' + admin.id);
  const role = page.getByLabel(/^Роль/);
  const warning = page.getByText(/несохранённые правки/i);
  await role.selectOption('viewer');
  await expect(role).toHaveAccessibleDescription(/редактировать отчёты.*несохранённые правки/i);
  await expect(warning).toBeVisible();
  await role.selectOption('editor');
  await expect(warning).toHaveCount(0);
  await role.selectOption('admin');
  await expect(warning).toHaveCount(0);
  expect(writes).toBe(0);
});
