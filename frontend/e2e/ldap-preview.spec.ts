import { expect, test, type Route } from '@playwright/test';
import { id, session } from './lua-fixture';

const api = '**/api/v1/ldap-mappings';
const empty = { ad_groups: [], role: 'none', groups: [], permissions: [] };

test.beforeEach(async ({ page }) => {
  await session(page, 'admin');
  await page.route('**/api/v1/system/status', (r) =>
    r.fulfill({ json: { ldap: { configured: true } } }),
  );
  await page.route('**/api/v1/groups', (route) => route.fulfill({ json: { items: [] } }));
  await page.route(api + '?*', (route) => route.fulfill({ json: { items: [], total: 0 } }));
});

test('@F41 Enter проверяет только логин, сохраняя ввод в карточке', async ({ page }) => {
  const posts: string[] = [];
  page.on('request', (request) => {
    if (request.method() === 'POST') posts.push(new URL(request.url()).pathname);
  });
  await page.route(api + '/preview', (route) => {
    expect(route.request().postDataJSON()).toEqual({ login: 'elena' });
    return route.fulfill({ json: { ...empty, role: 'admin', groups: [id] } });
  });
  await page.goto('/ldap-mappings/new');
  const field = page.getByLabel(/GUID группы AD/);
  await field.fill(id);
  const login = page.getByLabel('Логин AD');
  await login.fill('elena');
  await login.press('Enter');
  const result = page.getByRole('region', { name: 'Результат проверки' });
  await expect(result).toContainText('Администратор');
  await expect(result).toContainText(id);
  await expect(page.getByText(/несохранённые правки/i)).toBeVisible();
  await expect(field).toHaveValue(id);
  expect(posts).toEqual(['/api/v1/ldap-mappings/preview']);
});

test('@F41 нет роли, логин не найден и поздний ответ различимы', async ({ page }) => {
  let pending!: Route;
  const calls: string[] = [];
  await page.route(api + '/preview', (route) => {
    const { login } = route.request().postDataJSON();
    calls.push(login);
    if (login === 'late') {
      pending = route;
      return;
    }
    if (login === 'missing')
      return route.fulfill({ status: 404, json: { error: 'not_found', request_id: 'missing-41' } });
    return route.fulfill({ json: empty });
  });
  await page.goto('/ldap-mappings');
  const login = page.getByLabel('Логин AD');
  const check = async (value: string) => {
    await login.fill(value);
    await login.press('Enter');
  };
  await check('я'.repeat(257));
  await expect(page.getByRole('alert')).toContainText('256');
  await check('missing');
  await expect(page.getByRole('alert')).toContainText('Логин не найден');
  await expect(page.getByText('missing-41')).toHaveCount(0);
  await check('late');
  await expect.poll(() => calls).toEqual(['missing', 'late']);
  await expect(page.getByRole('button', { name: 'Проверить логин' })).toBeDisabled();
  await check('none');
  const result = page.getByRole('region', { name: 'Результат проверки' });
  await expect(result).toContainText('Роль не назначена');
  await pending.fulfill({ json: { ...empty, role: 'admin' } });
  await expect(result).toContainText('Роль не назначена');
  await login.fill('next');
  await expect(result).toHaveCount(0);
  expect(calls).toEqual(['missing', 'late', 'none']);
});

const status = '**/api/v1/system/status';

test('@A04 до ответа и при отключённом AD проба заблокирована', async ({ page }) => {
  let pending!: Route;
  let calls = 0;
  await page.route(status, (r) => {
    pending = r;
  });
  await page.route(api + '/preview', (r) => {
    calls++;
    return r.fulfill({ json: empty });
  });
  await page.goto('/ldap-mappings');
  const check = page.getByRole('button', { name: 'Проверить логин' });
  await expect(page.getByText('Проверяем настройку AD…')).toBeVisible();
  await expect(check).toBeDisabled();
  await pending.fulfill({ json: { ldap: { configured: false } } });
  await expect(page.getByText(/Настройте подключение к AD/)).toBeVisible();
  const login = page.getByLabel('Логин AD');
  await expect(login).toBeDisabled();
  await expect(check).toBeDisabled();
  await login.evaluate((input: HTMLInputElement) => input.form!.requestSubmit());
  await page.route(status, (r) => r.fulfill({ json: { ldap: { configured: true } } }));
  await page.getByRole('button', { name: 'Обновить статус AD' }).click();
  await login.fill('anna');
  expect(calls).toBe(0);
  await login.press('Enter');
  await expect(page.getByText('Роль не назначена')).toBeVisible();
  expect(calls).toBe(1);
});

test('@A04 неизвестная настройка, отключение после открытия и повтор после сбоя', async ({
  page,
}) => {
  let configured: unknown = 'false';
  let calls = 0;
  await page.route(status, (r) =>
    configured === null ? r.abort() : r.fulfill({ json: { ldap: { configured } } }),
  );
  await page.route(api + '/preview', (r) => {
    calls++;
    if (calls === 4) return r.fulfill({ status: 404, json: { error: 'not_found' } });
    if (calls === 5) return r.fulfill({ json: empty });
    return r.fulfill({ status: 503, json: { error: 'ldap_unavailable' } });
  });
  await page.goto('/ldap-mappings/new');
  const guid = page.getByLabel('GUID группы AD');
  await guid.fill(id);
  const login = page.getByLabel('Логин AD');
  const refresh = page.getByRole('button', { name: 'Обновить статус AD' });
  await expect(page.getByText(/Настройка AD неизвестна/)).toBeVisible();
  await login.fill('anna');
  configured = true;
  await refresh.click();
  await expect(login).toBeEnabled();
  await expect(refresh).toHaveCount(0);
  configured = null;
  await login.press('Enter');
  await expect(page.getByText(/Настройка AD неизвестна/)).toBeVisible();
  configured = false;
  await login.press('Enter');
  await expect(page.getByText(/Настройте подключение к AD/)).toBeVisible();
  await expect(login).toBeDisabled();
  await expect(login).toHaveValue('anna');
  configured = true;
  await refresh.click();
  await expect(login).toBeEnabled();
  await login.press('Enter');
  await expect(page.getByRole('alert')).toContainText('временно недоступен');
  expect(calls).toBe(3);
  await login.press('Enter');
  await expect(page.getByRole('alert')).toContainText('Логин не найден');
  await login.press('Enter');
  await expect(page.getByText('Роль не назначена')).toBeVisible();
  await expect(guid).toHaveValue(id);
  expect(calls).toBe(5);
});
