import { expect, test, type Page } from '@playwright/test';
import { id, session } from './lua-fixture';

const user = {
  id: id.replace(/2$/, '8'),
  login: 'pavel',
  display_name: 'Павел',
  email: 'p@example.org',
  source: 'local',
  role: 'admin',
  permissions: ['manage_delivery', 'publish_reports'],
  groups: [{ id, name: 'Коллеги' }],
  disabled: false,
  locked: true,
  telegram_linked: true,
  last_login_at: null,
  created_at: '2026-01-01T10:00:00Z',
  revision: 1,
};
const api = '**/api/v1/users/' + user.id;
const headers = { ETag: '"v1"' };
test.beforeEach(async ({ page }) => {
  await session(page, 'admin');
  await page.route('**/api/v1/groups*', (r) =>
    r.fulfill({ json: { items: user.groups, total: 1 } }),
  );
  await page.route(api, (r) => r.fulfill({ headers, json: user }));
  await page.route(api + '/tokens', (r) => r.fulfill({ json: { items: [], total: 0 } }));
});

async function act(page: Page, name: string, detail: RegExp) {
  await page.getByRole('button', { name, exact: true }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText(user.login);
  await expect(dialog).toContainText(detail);
  await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
  await dialog.getByRole('button', { name, exact: true }).click();
}

test('@F39 отключение использует сохранённые данные, конфликт не повторяет запись', async ({
  page,
}) => {
  let writes = 0;
  await page.route(api, (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({
        headers,
        json: writes ? { ...user, display_name: 'Пётр', revision: 2 } : user,
      });
    writes++;
    expect(r.request().headers()['if-match']).toBe(headers.ETag);
    expect(r.request().postDataJSON()).toEqual({
      display_name: user.display_name,
      email: user.email,
      role: 'admin',
      permissions: [],
      groups: [id],
      disabled: true,
    });
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await page.goto('/users/' + user.id);
  await act(page, 'Отключить', /публичн.*ссыл/i);
  await expect(page.getByText('Пётр', { exact: true }).first()).toBeVisible();
  await expect(page.getByText('Павел', { exact: true }).first()).toBeVisible();
  expect(writes).toBe(1);
});

test('@F39 разблокировка, отвязка по ETag и удаление', async ({ page }) => {
  const writes: string[] = [];
  await page.route(api + '**', (r) => {
    const req = r.request();
    if (req.method() === 'GET') return r.fallback();
    const path = new URL(req.url()).pathname.split(user.id)[1]!;
    expect(req.headers()['if-match']).toBe(path === '/telegram-link' ? headers.ETag : undefined);
    writes.push(req.method() + path);
    return r.fulfill({ status: 204 });
  });
  await page.route('**/api/v1/users?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/users/' + user.id);
  await act(page, 'Разблокировать', /счётчик/);
  await act(page, 'Отвязать Telegram', /код.*достав/i);
  await act(page, 'Удалить', /аудит.*запуск/i);
  await expect(page).toHaveURL(/\/users$/);
  expect(writes).toEqual(['POST/unlock', 'DELETE/telegram-link', 'DELETE']);
});

test('@F39 отзыв одного токена обновляет список', async ({ page }) => {
  const token = {
    id,
    name: 'Выгрузка',
    prefix: 'api_0123456',
    created_at: user.created_at,
    expires_at: '2027-01-01T00:00:00Z',
    last_used_at: null,
  };
  let revoked = false;
  await page.route(api + '/tokens', (r) =>
    r.fulfill({ json: { items: revoked ? [] : [token], total: revoked ? 0 : 1 } }),
  );
  await page.route(api + '/tokens/' + id, (r) => {
    expect(r.request().method()).toBe('DELETE');
    revoked = true;
    return r.fulfill({ status: 204 });
  });
  await page.goto('/users/' + user.id);
  await expect(page.getByText(token.prefix)).toBeVisible();
  await act(page, 'Отозвать', /Выгрузка/);
  await expect(page.getByText('Нет действующих токенов.')).toBeVisible();
});

test('@F39 сброс пароля очищает поле после подтверждения', async ({ page }) => {
  const password = 'local-test-only!';
  let writes = 0;
  await page.route(api + '/reset-password', (r) => {
    expect(r.request().postDataJSON()).toEqual({ new_password: password });
    writes++;
    return r.fulfill({ status: 204 });
  });
  await page.goto('/users/' + user.id);
  const field = page.getByLabel(/Новый пароль для сброса/);
  await field.fill(password);
  await act(page, 'Сбросить пароль', /сеанс.*токен.*код.*сменить пароль/i);
  await expect(field).toHaveValue('');
  expect(writes).toBe(1);
});

test('@F39 отказ чтения токенов не зацикливает проверку профиля', async ({ page }) => {
  let reads = 0;
  await page.route(api + '/tokens', (r) => {
    reads++;
    return r.fulfill({ status: 403, json: { error: 'forbidden', request_id: 'token-denied' } });
  });
  const rechecked = page.waitForResponse((r) => r.url().endsWith('/auth/me') && reads > 0);
  await page.goto('/users/' + user.id);
  await rechecked;
  await expect(page.getByRole('button', { name: 'Завершить все сеансы' })).toBeEnabled();
  await expect(page.locator('aside').getByText(/Недостаточно прав/)).toBeVisible();
  expect(reads).toBe(1);
});

test('@F39 завершение собственных сеансов закрывает кабинет', async ({ page }) => {
  const own = '**/api/v1/users/' + id;
  await page.route(own, (r) => r.fulfill({ headers, json: { ...user, id, login: 'anna' } }));
  await page.route(own + '/tokens', (r) => r.fulfill({ json: { total: 0, items: [] } }));
  await page.route(own + '/sessions', (r) => r.fulfill({ status: 204 }));
  await page.goto('/users/' + id);
  await page.getByRole('button', { name: 'Завершить все сеансы' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('Вы выйдете из кабинета.');
  await dialog.getByRole('button', { name: 'Завершить все сеансы' }).click();
  await expect(page.getByRole('button', { name: 'Войти', exact: true })).toBeVisible();
});

test('@F39 отключение ждёт первую загрузку токенов', async ({ page }) => {
  let resolve!: () => void;
  const promise = new Promise<void>((done) => {
    resolve = done;
  });
  await page.route(api + '/tokens', async (r) => {
    await promise;
    return r.fulfill({ json: { total: 0, items: [] } });
  });
  await page.goto('/users/' + user.id);
  const disable = page.getByRole('button', { name: 'Отключить', exact: true });
  await expect(disable).toBeDisabled();
  resolve();
  await expect(disable).toBeEnabled();
});

test('@F39 одновременные отказы групп и токенов ждут ручной проверки', async ({ page }) => {
  const reads = { groups: 0, tokens: 0 };
  let retry = false;
  for (const key of ['groups', 'tokens'] as const) {
    await page.route(key === 'groups' ? '**/api/v1/groups' : api + '/tokens', (r) => {
      reads[key]++;
      if (retry)
        return r.fulfill({
          json: { items: key === 'groups' ? user.groups : [], total: key === 'groups' ? 1 : 0 },
        });
      return r.fulfill({ status: 403, json: { error: 'forbidden' } });
    });
  }
  await page.goto('/users/' + user.id);
  await expect(page.getByRole('button', { name: 'Повторить загрузку групп' })).toBeVisible();
  await expect(
    page.locator('aside').getByRole('button', { name: 'Повторить', exact: true }),
  ).toBeVisible();
  const before = { ...reads };
  await page.getByLabel(/^Имя/).fill('Павел Петров');
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeDisabled();
  expect(reads).toEqual(before);
  retry = true;
  await page.getByRole('button', { name: 'Повторить загрузку групп' }).click();
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeEnabled();
  await page.locator('aside').getByRole('button', { name: 'Повторить', exact: true }).click();
  await expect(page.getByText('Нет действующих токенов.')).toBeVisible();
  await expect(page.getByLabel(/^Имя/)).toHaveValue('Павел Петров');
  expect(reads).toEqual({ groups: before.groups + 1, tokens: before.tokens + 1 });
});
