import { expect, test, type Route } from '@playwright/test';
import { id, session } from './lua-fixture';

const api = '**/api/v1/ldap-mappings';
const empty = { ad_groups: [], role: 'none', groups: [], permissions: [] };

test.beforeEach(async ({ page }) => {
  await session(page, 'admin');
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
