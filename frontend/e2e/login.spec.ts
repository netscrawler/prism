import { expect, test } from '@playwright/test';
import type { Me } from '../src/shared/api';

const loginPath = '**/api/v1/auth/login';
const password = ' пароль без обрезки ';
const local: Me = {
  id: '00000000-0000-0000-0000-000000000001',
  login: 'viewer',
  display_name: '',
  email: '',
  source: 'local',
  role: 'viewer',
  permissions: [],
  groups: [],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf-login',
  report_timezone: 'Europe/Moscow',
};

test.beforeEach(async ({ context }) => {
  await context.route('**/api/v1/auth/tokens', (route) =>
    route.fulfill({ json: { items: [], total: 0 } }),
  );
  await context.route('**/api/v1/auth/sessions', (route) =>
    route.fulfill({ json: { items: [], total: 0 } }),
  );
  await context.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ status: 401, json: { error: 'unauthorized' } }),
  );
});

for (const source of ['local', 'ldap']) {
  test(`@F04 вход ${source} с клавиатуры принимает вставленный пароль без преобразований`, async ({
    page,
  }) => {
    await page.route(loginPath, (route) => {
      expect(route.request().method()).toBe('POST');
      expect(route.request().postDataJSON()).toEqual({ login: local.login, password });
      expect(route.request().headers()).not.toHaveProperty('authorization');
      expect(route.request().headers()).not.toHaveProperty('x-csrf-token');
      return route.fulfill({ json: { ...local, source } });
    });
    await page.route('**/api/v1/reports/42', (r) =>
      r.fulfill({ status: 404, json: { error: 'not_found' } }),
    );
    expect((await page.goto('/reports/42'))?.status()).toBe(200);
    const login = page.getByLabel('Логин', { exact: true });
    const secret = page.getByLabel('Пароль', { exact: true });
    await expect(login).toHaveAttribute('autocomplete', 'username');
    await expect(secret).toHaveAttribute('autocomplete', 'current-password');
    await page.getByRole('button', { name: 'Тема Тёмная' }).focus();
    await page.keyboard.press('Tab');
    await expect(login).toBeFocused();
    await page.keyboard.type(`${local.login}-draft`);
    await page.keyboard.press('Tab');
    await expect(secret).toBeFocused();
    await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
    await page.evaluate((text) => navigator.clipboard.writeText(text), password);
    await page.keyboard.press('Control+V');
    await expect(secret).toHaveValue(password);
    await page.keyboard.press('Tab');
    await expect(page.getByRole('button', { name: 'Показать пароль' })).toBeFocused();
    await page.keyboard.press('Space');
    await expect(secret).toHaveAttribute('type', 'text');
    await expect(page.getByRole('button', { name: 'Скрыть пароль' })).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(secret).toHaveAttribute('type', 'password');
    await page.getByRole('button', { name: 'Тема Тёмная' }).click();
    await page.getByRole('button', { name: 'Светлая', exact: true }).click();
    await expect(login).toHaveValue(`${local.login}-draft`);
    await expect(secret).toHaveValue(password);
    await login.evaluate((input, value) => {
      (input as HTMLInputElement).value = value;
    }, local.login);
    await secret.press('Enter');
    await expect(page.getByText('Объект недоступен.')).toBeVisible();
    await expect(page).toHaveURL(/\/reports\/42$/);
  });
}

test('@G01 № 001 @F04 вход одинаково сообщает об ошибке пароля, неизвестной, заблокированной и отключённой учётке', async ({
  page,
}) => {
  await page.route(loginPath, (route) =>
    route.fulfill({
      status: 401,
      json: {
        error: 'invalid_credentials',
        message: route.request().postDataJSON().login,
        request_id: 'login-request',
      },
    }),
  );
  await page.goto('/login');
  const login = page.getByLabel('Логин', { exact: true });
  const secret = page.getByLabel('Пароль', { exact: true });
  await secret.fill(password);
  for (const reason of ['wrong-password', 'unknown-login', 'locked', 'disabled']) {
    await login.fill(reason);
    const response = page.waitForResponse((response) => response.url().endsWith('/auth/login'));
    await page.getByRole('button', { name: 'Войти', exact: true }).click();
    expect((await response).status()).toBe(401);
    await expect(page.getByRole('alert')).toContainText('Неверный логин или пароль.');
    await expect(page.getByRole('alert')).not.toContainText(reason);
    await expect(secret).toHaveValue(password);
  }
  const form = page.getByRole('form');
  await expect(form.locator('input[type=password], [role=alert], button[type=submit]')).toHaveText([
    '',
    'Неверный логин или пароль.',
    'Войти',
  ]);
  await expect(form).not.toContainText('login-request');
  await secret.fill('changed');
  await page.route(loginPath, (route) => route.fulfill({ json: local }));
  await secret.press('Enter');
  await expect(page).toHaveURL('/');
});

test('@G01 № 002 вход скрывает код запроса во всех сообщениях', async ({ page }) => {
  await page.goto('/login');
  await page.getByLabel('Логин', { exact: true }).fill('viewer');
  const secret = page.getByLabel('Пароль', { exact: true });
  await secret.fill(password);
  for (const [status, message] of [
    [400, 'Проверьте введённые данные'],
    [401, 'Неверный логин или пароль'],
    [403, 'Недостаточно прав'],
    [422, 'Проверьте введённые данные'],
    [429, 'Слишком много попыток входа'],
    [503, 'Служба AD недоступна'],
    [0, 'Не удалось связаться с сервером'],
  ] as const) {
    await page.route(
      loginPath,
      (route) =>
        status
          ? route.fulfill({
              status,
              json: {
                request_id: 'login-trace',
                error: status === 503 ? 'ldap_unavailable' : 'invalid',
              },
            })
          : route.abort('failed'),
      { times: 1 },
    );
    await secret.press('Enter');
    await expect(page.getByRole('alert')).toContainText(message);
    const hidden = /login-trace|код запроса/i;
    await expect(page.locator('body')).not.toContainText(hidden);
    expect(await page.locator('body').ariaSnapshot()).not.toMatch(hidden);
  }
});

test('@UX09.01 @F04 вход поясняет отсутствие роли, недоступность AD и паузу Retry-After', async ({
  page,
}) => {
  await page.clock.install();
  let attempts = 0;
  await page.route(loginPath, (route) => {
    attempts += 1;
    if (attempts === 1) return route.fulfill({ status: 401, json: { error: 'no_role' } });
    if (attempts === 2) return route.fulfill({ status: 503, json: { error: 'ldap_unavailable' } });
    return route.fulfill({
      status: 429,
      json: { error: 'rate_limited' },
      headers: { 'Retry-After': '8' },
    });
  });
  await page.goto('/login');
  await page.getByLabel('Логин', { exact: true }).fill('ad-user');
  const secret = page.getByLabel('Пароль', { exact: true });
  await secret.fill(password);
  const submit = page.getByRole('button', { name: 'Войти', exact: true });
  const error = page.getByRole('alert');
  await submit.click();
  await expect(error).toContainText('Обратитесь к администратору за доступом.');
  await submit.click();
  await expect(error).toContainText('Служба AD недоступна.');
  await submit.click();
  await expect(page.getByText('Повторите через 8 с.')).toBeVisible();
  const announcements = await page.getByRole('status').evaluateHandle((node) => {
    const messages: string[] = [];
    new MutationObserver(() => {
      if (node.textContent) messages.push(node.textContent);
    }).observe(node, { childList: true, subtree: true, characterData: true });
    return messages;
  });
  await page.clock.fastForward(1100);
  await expect(page.getByText('Повторите через 7 с.')).toBeVisible();
  await page.clock.setSystemTime(new Date((await page.evaluate(() => Date.now())) + 2000));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Повторите через 5 с.')).toBeVisible();
  await expect(submit).toBeDisabled();
  await secret.press('Enter');
  expect(attempts).toBe(3);
  await page.clock.setSystemTime(new Date((await page.evaluate(() => Date.now())) + 6000));
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(page.getByRole('status')).toHaveText('Можно повторить вход.');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  expect(await announcements.jsonValue()).toEqual(['Можно повторить вход.']);
  await expect(submit).toBeEnabled();
  await expect(secret).toHaveValue(password);
  expect(attempts).toBe(3);
});

test('@UX09.01 @F04 вход отправляет один запрос при повторе Enter и сохраняет ввод после обрыва', async ({
  page,
}) => {
  let attempts = 0;
  let release!: () => void;
  const delayed = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(loginPath, async (route) => {
    attempts += 1;
    await delayed;
    await route.abort('failed');
  });
  await page.goto('/login');
  const login = page.getByLabel('Логин', { exact: true });
  const secret = page.getByLabel('Пароль', { exact: true });
  const submit = page.getByRole('button', { name: 'Войти', exact: true });

  await page.setViewportSize({ width: 320, height: 480 });
  await submit.click();
  await expect(page.getByRole('alert')).toContainText('Заполните обязательные поля.');
  await expect(submit).toBeInViewport({ ratio: 1 });
  await expect(login).toBeFocused();
  await page.getByRole('button', { name: 'Заполните обязательные поля.' }).press('Enter');
  await expect(login).toBeFocused();
  expect(attempts).toBe(0);

  await login.fill('ad-user');
  await secret.fill(password);
  try {
    await secret.press('Enter');
    await expect(submit).toBeDisabled();
    await secret.press('Enter');
    await expect.poll(() => attempts).toBe(1);
  } finally {
    release();
  }
  await expect(page.getByRole('alert')).toContainText('Не удалось связаться с сервером.');
  await expect(submit).toBeDisabled();
  await page.getByRole('button', { name: 'Проверить сессию' }).click();
  await expect(page.getByRole('alert')).toContainText('Сессия ещё не открыта.');
  await expect(submit).toBeEnabled();
  await expect(login).toHaveValue('ad-user');
  await expect(secret).toHaveValue(password);
  expect(attempts).toBe(1);
});

test('@F04 вход проверяет сессию после 5xx без повторной отправки пароля', async ({ page }) => {
  let attempts = 0;
  await page.route('**/api/v1/auth/me', (route) =>
    attempts === 0 ? route.fallback() : route.fulfill({ json: local }),
  );
  await page.route(loginPath, (route) => {
    attempts += 1;
    return route.fulfill({ status: 500, json: { error: 'internal' } });
  });
  await page.goto('/login');
  await page.getByLabel('Логин', { exact: true }).fill(local.login);
  await page.getByLabel('Пароль', { exact: true }).fill(password);
  const submit = page.getByRole('button', { name: 'Войти', exact: true });
  await submit.click();
  await expect(submit).toBeDisabled();
  await page.getByRole('button', { name: 'Проверить сессию' }).click();
  await expect(page).toHaveURL('/');
  expect(attempts).toBe(1);
});

test('@G04 003 до входа доступны три режима и возврат фокуса', async ({ page }) => {
  await page.goto('/');
  const theme = page.getByRole('button', { name: /^Тема / });
  await expect(theme).toHaveAccessibleName('Тема Тёмная');
  await theme.press('Enter');
  const system = page.getByRole('button', { name: 'Системная', exact: true });
  await system.press('Escape');
  await expect(theme).toBeFocused();
  await expect(system).toBeHidden();
  await theme.press('Space');
  await system.press('Enter');
  await expect(theme).toBeFocused();
  await expect(theme).toHaveAccessibleName('Тема Системная');
});

test('@G04 168 вход сохраняет ввод и фокус при смене режима в другой вкладке', async ({
  page,
  context,
}) => {
  const other = await context.newPage();
  await page.goto('/');
  await other.goto('/');
  const secret = page.getByLabel('Пароль', { exact: true });
  await secret.fill(password);
  await other.getByRole('button', { name: 'Тема Тёмная' }).click();
  await other.getByRole('button', { name: 'Светлая', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Тема Светлая' })).toBeVisible();
  await expect(secret).toBeFocused();
  await expect(secret).toHaveValue(password);
  expect(await page.evaluate(() => ({ ...localStorage }))).toEqual({ 'prism.theme': 'light' });
  await page.reload();
  await expect(page.getByRole('button', { name: 'Тема Светлая' })).toBeVisible();
});

test('@G04 168 неизвестный режим и отказ записи не мешают выбору', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('prism.theme', 'unknown');
    Storage.prototype.setItem = () => {
      throw new DOMException('Denied');
    };
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Тема Тёмная' }).click();
  await page.getByRole('button', { name: 'Светлая', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'light');
});

test('@UX09.01 @G04 003 ответ проверки сессии сохраняет открытый список до входа', async ({
  page,
}) => {
  let release!: () => void;
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/v1/auth/me', async (route) => {
    await pending;
    await route.fulfill({ status: 401, json: { error: 'unauthorized' } });
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Тема Тёмная' }).press('Enter');
  const light = page.getByRole('button', { name: 'Светлая', exact: true });
  await expect(light).toBeFocused();
  await expect(page.getByRole('status')).toHaveText('Проверяем сессию…');
  await expect(page.locator('input')).toHaveCount(0);
  const mark = page.locator('main img');
  await expect(mark).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  const position = await mark.boundingBox();
  release();
  await expect(page.getByLabel('Логин', { exact: true })).toBeVisible();
  await expect(light).toBeFocused();
  expect(await mark.boundingBox()).toEqual(position);
});

test('@G04 168 сохранённый системный режим сразу применяет тёмную палитру ОС', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.addInitScript(() => {
    localStorage.setItem('prism.theme', 'auto');
    const observer = new MutationObserver((records) => {
      if (records.some((r) => r.oldValue === 'light'))
        document.documentElement.dataset.wasLight = 'true';
    });
    observer.observe(document, {
      subtree: true,
      attributeFilter: ['data-mantine-color-scheme'],
      attributeOldValue: true,
    });
  });
  await page.goto('/');
  await expect(page.getByRole('button', { name: 'Тема Системная' })).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', 'dark');
  await expect(page.locator('html')).not.toHaveAttribute('data-was-light', 'true');
});

test('@UX03.04 после повторного входа права определяет свежий профиль', async ({ page }) => {
  const editor = { ...local, role: 'editor' };
  let current: typeof editor | null = editor;
  await page.route('**/api/v1/auth/me', (route) =>
    current ? route.fulfill({ json: current }) : route.fulfill({ status: 401 }),
  );
  await page.route(loginPath, (route) => {
    current = { ...local, id: '00000000-0000-0000-0000-000000000002' };
    return route.fulfill({ json: editor });
  });
  await page.goto('/reports/new');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Личный черновик');
  current = null;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await page.getByLabel('Логин', { exact: true }).fill(local.login);
  await page.getByLabel('Пароль', { exact: true }).fill(password);
  await page.getByRole('button', { name: 'Войти' }).click();
  await expect(page).toHaveURL('/');
  await expect(title).toHaveCount(0);
  await expect(page.locator('input[value="Личный черновик"]')).toHaveCount(0);
});

test('@UX03.04 смена пароля сохраняет адрес панели и заново проверяет доступ', async ({ page }) => {
  const path = '/dashboards/' + local.id + '?panel=orders';
  let current: Me | null = local;
  let reads = 0;
  await page.route('**/api/v1/auth/me', (route) =>
    current ? route.fulfill({ json: current }) : route.fulfill({ status: 401 }),
  );
  await page.route('**/api/v1/dashboards/*/view', (route) => {
    reads++;
    if (reads > 1) return route.fulfill({ status: 404, json: { error: 'not_found' } });
    return route.fulfill({
      json: { name: 'Остатки', version: 1, items: [], tabs: [], filters: [], panels: {} },
    });
  });
  await page.route(loginPath, (route) => {
    current = { ...local, must_change_password: true };
    return route.fulfill({ json: current });
  });
  await page.route('**/api/v1/auth/password', (route) => {
    current = local;
    return route.fulfill({ json: current });
  });
  await page.goto(path);
  const name = page.getByText('Остатки', { exact: true }).first();
  await expect(name).toBeVisible();
  current = null;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await page.getByLabel('Логин', { exact: true }).fill(local.login);
  await page.getByLabel('Пароль', { exact: true }).fill(password);
  await page.getByRole('button', { name: 'Войти' }).click();
  await page.getByLabel('Текущий пароль', { exact: true }).fill(password);
  await page.getByLabel('Новый пароль', { exact: true }).fill('новый пароль 123');
  await page.getByLabel('Подтверждение пароля', { exact: true }).fill('новый пароль 123');
  expect(reads).toBe(1);
  await page.getByRole('button', { name: 'Сменить пароль', exact: true }).click();
  await expect(page).toHaveTitle(/Объект недоступен/);
  await expect(page).toHaveURL(path);
  await expect(name).toHaveCount(0);
  await page.getByRole('link', { name: 'Prism' }).click();
  await expect(page).toHaveURL('/');
});

test('@UX09.01 помощь сохраняет ввод и цель входа', async ({ page }) => {
  let attempts = 0;
  await page.route(loginPath, (r) => {
    attempts++;
    return r.fulfill({ json: local });
  });
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({ status: 404, json: { error: 'not_found' } }),
  );
  await page.goto('/reports/42');
  const login = page.getByLabel('Логин', { exact: true });
  await login.fill(local.login);
  await page.getByText('Не получается войти?').press('Enter');
  await expect(page.getByText(/локальн.*администратор/i)).toBeVisible();
  await expect(page.getByText(/корпоративн/i)).toBeVisible();
  await page.getByText('Вернуться ко входу').press('Enter');
  await expect(login).toBeFocused();
  await expect(login).toHaveValue(local.login);
  expect(attempts).toBe(0);
  await page.getByLabel('Пароль', { exact: true }).fill(password);
  await login.press('Enter');
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page).toHaveURL(/\/reports\/42$/);
  expect(attempts).toBe(1);
});
