import { accountAction, accountLink, avatar } from './account-menu';
import { expect, test } from '@playwright/test';
import type { Me } from '../src/shared/api';

test.beforeEach(async ({ context }) => {
  await context.route('**/api/v1/auth/tokens', (route) =>
    route.fulfill({ json: { items: [], total: 0 } }),
  );
});

test('@UX09.01 @F04 @R02 начальный администратор исправляет текущий пароль и получает новую сессию', async ({
  page,
}) => {
  const admin: Me = {
    id: '00000000-0000-0000-0000-000000000003',
    login: 'admin',
    display_name: 'Начальный администратор',
    email: 'admin@example.test',
    source: 'local',
    role: 'admin',
    permissions: [],
    groups: [],
    telegram_linked: false,
    personal_delivery: { email: null, telegram: null },
    csrf_token: 'csrf-initial',
    must_change_password: true,
    report_timezone: 'Europe/Moscow',
  };
  const updated: Me = { ...admin, must_change_password: false, csrf_token: 'csrf-updated' };
  const initialPassword = 'temporary-password';
  const newPassword = ' новый 𐐷 пароль ';
  const autofilledPassword = ' другой e\u0301𐐷 пароль ';
  let session: Me | undefined;
  let changes = 0;

  await page.route('**/api/v1/auth/me', (route) =>
    session
      ? route.fulfill({ json: session })
      : route.fulfill({ status: 401, json: { error: 'unauthorized' } }),
  );
  await page.route('**/api/v1/auth/login', (route) => {
    expect(route.request().postDataJSON()).toEqual({
      login: admin.login,
      password: initialPassword,
    });
    session = admin;
    return route.fulfill({ json: admin });
  });
  await page.route('**/api/v1/auth/password', (route) => {
    changes += 1;
    expect(route.request().headers()['x-csrf-token']).toBe(admin.csrf_token);
    const body = route.request().postDataJSON();
    expect(body).toEqual({
      current_password: changes === 1 ? 'incorrect-password' : initialPassword,
      new_password: changes === 1 ? newPassword : autofilledPassword,
    });
    if (changes === 1) {
      return route.fulfill({
        status: 401,
        json: { error: 'invalid_credentials', request_id: 'password-test' },
      });
    }
    session = updated;
    return route.fulfill({ json: updated });
  });
  await page.route(/\/api\/v1\/auth\/sessions(?:\?.*)?$/, (route) =>
    route.fulfill({ json: { items: [], total: 0 } }),
  );
  await page.route('**/api/v1/auth/logout', (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe(updated.csrf_token);
    session = undefined;
    return route.fulfill({ status: 204 });
  });

  expect((await page.goto('/profile'))?.status()).toBe(200);
  await page.getByLabel('Логин', { exact: true }).fill(admin.login);
  await page.getByLabel('Пароль', { exact: true }).fill(initialPassword);
  await page.getByRole('button', { name: 'Войти', exact: true }).click();
  const notice = page.getByText('После смены пароля остальные сеансы завершатся.', { exact: true });
  await expect(notice).toBeVisible();
  await expect(page.getByText(admin.email, { exact: true })).toHaveCount(0);

  const current = page.getByLabel('Текущий пароль', { exact: true });
  const next = page.getByLabel('Новый пароль', { exact: true });
  const confirmation = page.getByLabel('Подтверждение пароля', { exact: true });
  const submit = page.getByRole('button', { name: 'Сменить пароль', exact: true });
  await next.fill('abc');
  await confirmation.fill('xyz');
  await submit.click();
  await expect(current).toBeFocused();
  await page.getByRole('link', { name: 'Новый пароль', exact: true }).click();
  await expect(next).toBeFocused();
  await expect(page.getByText(/512 байт/)).toHaveCount(1);
  await expect(next).toHaveAccessibleDescription(/12.*128.*512/);
  await expect(confirmation).toHaveAccessibleDescription(/Пароли не совпадают/);
  await expect(page.getByText(/Пароли не совпадают/)).toHaveCount(1);
  expect(changes).toBe(0);
  await current.fill('incorrect-password');
  await next.fill(newPassword);
  await confirmation.fill(newPassword.trim());
  await page.getByRole('button', { name: 'Показать новый пароль' }).click();
  await avatar(page).click();
  await expect(page.getByRole('link')).toHaveCount(0);
  await expect(page.getByText('Администрирование')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Выйти', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Тема Тёмная' }).click();
  await page.getByRole('button', { name: 'Светлая', exact: true }).click();
  await expect(next).toHaveValue(newPassword);
  await expect(next).toHaveAttribute('type', 'text');
  await expect(current).toHaveAttribute('type', 'password');
  await expect(confirmation).toHaveAttribute('type', 'password');
  await page.getByRole('button', { name: 'Скрыть новый пароль' }).click();
  await confirmation.press('Enter');
  await expect(confirmation).toBeFocused();
  await expect(confirmation).toHaveAttribute('aria-invalid', 'true');
  expect(changes).toBe(0);

  await confirmation.fill(newPassword);
  await submit.click();
  await expect(page.getByText('Текущий пароль неверен.', { exact: true })).toBeVisible();
  await expect(page.getByText('password-test', { exact: true })).toHaveCount(0);
  await expect(current).toBeFocused();
  await expect(next).toHaveValue(newPassword);
  await expect(confirmation).toHaveValue(newPassword);
  expect(changes).toBe(1);

  await current.fill(initialPassword);
  // Менеджер паролей может обновить DOM без событий ввода.
  await next.evaluate((input, value) => {
    (input as HTMLInputElement).value = value;
  }, autofilledPassword);
  await page.getByRole('button', { name: 'Показать новый пароль' }).click();
  await accountAction(page, 'Тёмная');
  await expect(next).toHaveValue(autofilledPassword);
  await current.press('Enter');
  await expect(confirmation).toBeFocused();
  await expect(confirmation).toHaveAttribute('aria-invalid', 'true');
  expect(changes).toBe(1);

  await confirmation.evaluate((input, value) => {
    const field = input as HTMLInputElement;
    field.value = value;
    field.form?.requestSubmit();
    field.form?.requestSubmit();
  }, autofilledPassword);
  await expect(page).toHaveURL(/\/profile$/);
  await expect(page.getByText(admin.email, { exact: true })).toBeVisible();
  await accountLink(page, 'Пароль');
  await expect(notice).toBeVisible();
  await accountAction(page, 'Выйти');
  await expect(page.getByRole('button', { name: 'Войти', exact: true })).toBeVisible();
  expect(changes).toBe(2);
});

test('@R02 AD открывает пояснение без формы и запроса на смену пароля', async ({ page }) => {
  let changes = 0;
  let restricted = false;
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        id: '1',
        login: 'anna',
        display_name: 'Анна',
        source: 'ldap',
        role: 'viewer',
        email: '',
        groups: [],
        permissions: [],
        csrf_token: 'csrf',
        telegram_linked: false,
        personal_delivery: { email: null, telegram: null },
        must_change_password: restricted,
        report_timezone: 'UTC',
      },
    }),
  );
  await page.route('**/api/v1/auth/password', (r) => {
    changes++;
    return r.fulfill({ status: 403 });
  });
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports');
  await accountLink(page, 'Пароль');
  await expect(page).toHaveURL('/password');
  await expect(page.getByText(/корпоративн/i)).toBeVisible();
  await expect(page.locator('form')).toHaveCount(0);
  restricted = true;
  await page.reload();
  await expect(page.getByText(/корпоративн/i)).toBeVisible();
  await expect(page.locator('form')).toHaveCount(0);
  expect(changes).toBe(0);
});
