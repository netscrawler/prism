import { contracts } from './contracts';
import { accountAction, accountLink, avatar } from './account-menu';
import { expect, test, type Page, type Route } from '@playwright/test';
import type { Me } from '../src/shared/api';

const firstAccount: Me = {
  id: '00000000-0000-0000-0000-000000000001',
  login: 'first-editor',
  display_name: 'Первый редактор',
  email: 'first@example.test',
  source: 'local',
  role: 'editor',
  permissions: ['publish_reports'],
  groups: [],
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf-first',
  must_change_password: false,
  report_timezone: 'Europe/Moscow',
};

const mePath = '**/api/v1/auth/me';
const sessionsPath = /\/api\/v1\/auth\/sessions(?:\?.*)?$/;
const reportsPath = /\/api\/v1\/reports(?:\?.*)?$/;
const initialPassword = 'temporary-password';

test.beforeEach(async ({ context }) => {
  await context.route('**/api/v1/auth/tokens', (route) =>
    route.fulfill({ json: { items: [], total: 0 } }),
  );
});

test('@F04 прямая ссылка защищена до обязательной смены пароля', async ({ page }) => {
  const restricted: Me = { ...firstAccount, must_change_password: true };
  const changed: Me = { ...firstAccount, csrf_token: 'csrf-after-change' };
  const newPassword = ' новый пароль ';
  const earlyRequests: string[] = [];
  let current = restricted;

  page.on('request', (request) => {
    if (
      current === restricted &&
      (sessionsPath.test(request.url()) ||
        reportsPath.test(request.url()) ||
        request.url().includes('/api/v1/home'))
    ) {
      earlyRequests.push(request.url());
    }
  });
  await page.route(mePath, (route) => route.fulfill({ json: current }));
  await page.route(sessionsPath, (route) => route.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/auth/password', (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe(restricted.csrf_token);
    expect(route.request().postDataJSON()).toEqual({
      current_password: initialPassword,
      new_password: newPassword,
    });
    current = changed;
    return route.fulfill({ json: changed });
  });

  expect((await page.goto('/reports/42'))?.status()).toBe(200);
  await expect(page.getByLabel('Текущий пароль', { exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Prism' })).toHaveCount(0);
  expect(earlyRequests).toEqual([]);

  expect((await page.goto('/profile'))?.status()).toBe(200);
  await page.getByLabel('Текущий пароль', { exact: true }).fill(initialPassword);
  await expect(page.getByText(firstAccount.email, { exact: true })).toHaveCount(0);
  await page.getByLabel('Новый пароль', { exact: true }).fill(newPassword);
  await page.getByLabel('Подтверждение пароля', { exact: true }).fill(newPassword);
  expect(earlyRequests).toEqual([]);
  await page.getByRole('button', { name: 'Сменить пароль', exact: true }).click();
  await expect(page).toHaveURL(/\/profile$/);
  await expect(page.getByText(changed.email, { exact: true })).toBeVisible();
  expect(earlyRequests).toEqual([]);

  const sessions = page.waitForResponse(
    (response) => sessionsPath.test(response.url()) && response.request().method() === 'GET',
  );
  expect((await page.reload())?.status()).toBe(200);
  expect((await sessions).status()).toBe(200);
  await expect(page.getByText(changed.email, { exact: true })).toBeVisible();
});

function keepNextSessionResponse() {
  const fetch = window.fetch.bind(window);
  let firstMe = true;
  window.fetch = (input, init) => {
    const url = new URL(input instanceof Request ? input.url : input, location.href);
    if (firstMe && url.pathname === '/api/v1/auth/me') {
      firstMe = false;
      // Доставляем запоздалый ответ даже после отмены чтения приложением.
      return fetch(input, { ...init, signal: null });
    }
    return fetch(input, init);
  };
}

test('@F04 запоздалый профиль не меняет права и CSRF другой учётки', async ({ context, page }) => {
  const secondAccount: Me = {
    ...firstAccount,
    id: '00000000-0000-0000-0000-000000000002',
    login: 'second-editor',
    display_name: 'Второй редактор',
    email: 'second@example.test',
    permissions: ['manage_delivery'],
    csrf_token: 'csrf-second',
  };
  let active: Me | undefined;
  let oldMeStarted = false;
  let releaseOldMe!: () => void;
  const oldMeDelayed = new Promise<void>((resolve) => {
    releaseOldMe = resolve;
  });

  await page.addInitScript(keepNextSessionResponse);
  await context.route(mePath, async (route) => {
    if (!oldMeStarted && route.request().frame().page() === page) {
      oldMeStarted = true;
      await oldMeDelayed;
      return route.fulfill({ json: firstAccount, headers: { 'x-test-account': 'first' } });
    }
    return active
      ? route.fulfill({ json: active })
      : route.fulfill({ status: 401, json: { error: 'unauthorized' } });
  });
  await context.route(sessionsPath, (route) => route.fulfill({ json: { items: [], total: 0 } }));
  await context.route('**/api/v1/auth/login', (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().postDataJSON()).toEqual({
      login: secondAccount.login,
      password: initialPassword,
    });
    active = secondAccount;
    return route.fulfill({ json: secondAccount });
  });
  await context.route('**/api/v1/auth/logout', (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers()['x-csrf-token']).toBe(secondAccount.csrf_token);
    active = undefined;
    return route.fulfill({ status: 204 });
  });

  try {
    expect((await page.goto('/profile'))?.status()).toBe(200);
    await expect
      .poll(() => oldMeStarted, { message: 'При открытии кабинета начинается проверка auth/me' })
      .toBe(true);
    const loginTab = await context.newPage();
    await loginTab.goto('/login');
    await loginTab.getByLabel('Логин', { exact: true }).fill(secondAccount.login);
    await loginTab.getByLabel('Пароль', { exact: true }).fill(initialPassword);
    await loginTab.getByRole('button', { name: 'Войти', exact: true }).click();
    const secondProfile = page.getByText(secondAccount.email, { exact: true });
    await expect(secondProfile).toBeVisible();

    const oldResponse = page.waitForResponse(
      (response) => response.headers()['x-test-account'] === 'first',
    );
    releaseOldMe();
    expect(await (await oldResponse).finished()).toBeNull();

    await expect(secondProfile).toBeVisible();
    await expect(page.getByText(firstAccount.email, { exact: true })).toHaveCount(0);
    await expect(page.getByText('Управление доставкой', { exact: true })).toBeVisible();
    await expect(page.getByText('Публикация отчётов', { exact: true })).toHaveCount(0);
    await accountAction(page, 'Выйти');
    await expect(page.getByRole('button', { name: 'Войти', exact: true })).toBeVisible();
    await expect(secondProfile).toHaveCount(0);
  } finally {
    releaseOldMe();
  }
});

test('@F04 при возврате фокуса скрывает профиль и применяет снижение полномочий', async ({
  page,
}) => {
  let delayed: Route | undefined;
  await page.route(mePath, (route) => route.fulfill({ json: firstAccount }));
  await page.route(sessionsPath, (route) => route.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/profile');
  await expect(page.getByText('Публикация отчётов', { exact: true })).toBeVisible();
  await page.route(mePath, (route) => {
    delayed = route;
  });

  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText(firstAccount.email, { exact: true })).toHaveCount(0);
  await expect.poll(() => Boolean(delayed)).toBe(true);
  await delayed!.fulfill({ json: { ...firstAccount, role: 'viewer', permissions: [] } });

  await expect(page.getByText('Зритель', { exact: true })).toBeVisible();
  await expect(page.getByText('Публикация отчётов', { exact: true })).toHaveCount(0);
});

test('@F04 сохраняет ввод после перепроверки прежней сессии, но очищает при её смене', async ({
  page,
}) => {
  let active: Me = { ...firstAccount, must_change_password: true };
  await page.route(mePath, (route) => route.fulfill({ json: active }));
  await page.goto('/password');
  const field = page.getByLabel('Новый пароль', { exact: true });
  await field.fill(' неисправленный пароль ');

  const verified = page.waitForResponse((response) => response.url().endsWith('/auth/me'));
  await page.evaluate(() =>
    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true })),
  );
  await verified;
  await expect(field).toBeVisible();
  await expect(field).toHaveValue(' неисправленный пароль ');

  await page.route('**/api/v1/auth/password', (route) =>
    route.fulfill({
      status: 500,
      json: { error: 'internal', request_id: 'uncertain-password-change' },
    }),
  );
  await page.getByLabel('Текущий пароль', { exact: true }).fill(initialPassword);
  await page.getByLabel('Подтверждение пароля', { exact: true }).fill(' неисправленный пароль ');
  await page.getByRole('button', { name: 'Сменить пароль', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('Не удалось подтвердить смену пароля.');
  await expect(page.getByText('uncertain-password-change', { exact: true })).toHaveCount(0);
  await expect(field).toHaveValue(' неисправленный пароль ');

  active = {
    ...active,
    id: '00000000-0000-0000-0000-000000000003',
    csrf_token: 'csrf-other-session',
  };
  const changed = page.waitForResponse((response) => response.url().endsWith('/auth/me'));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await changed;
  await expect(field).toHaveValue('');
});

test('@F04 истечение сессии при закрытом запросе возвращает к входу', async ({ page }) => {
  let expired = false;
  await page.route(mePath, (route) =>
    expired
      ? route.fulfill({ status: 401, json: { error: 'unauthorized' } })
      : route.fulfill({ json: firstAccount }),
  );
  await page.route(sessionsPath, (route) => {
    expired = true;
    return route.fulfill({ status: 401, json: { error: 'unauthorized' } });
  });
  await page.goto('/profile');
  await expect(page.getByRole('button', { name: 'Войти', exact: true })).toBeVisible();
  await expect(page.getByText(firstAccount.email, { exact: true })).toHaveCount(0);
});

test('@F04 password_change_required скрывает профиль и ограничивает доступ сменой пароля', async ({
  page,
}) => {
  let restricted = false;
  let requests = 0;
  await page.route(mePath, (route) =>
    route.fulfill({ json: { ...firstAccount, must_change_password: restricted } }),
  );
  await page.route(sessionsPath, (route) => {
    requests += 1;
    restricted = true;
    return route.fulfill({ status: 403, json: { error: 'password_change_required' } });
  });
  await page.goto('/profile');
  await expect(page.getByLabel('Текущий пароль', { exact: true })).toBeVisible();
  await expect(page.getByText(firstAccount.email, { exact: true })).toHaveCount(0);
  expect(requests).toBe(1);
});

for (const { status, cached } of [
  { status: 401, cached: false },
  { status: 403, cached: false },
  { status: 403, cached: true },
]) {
  test(`@F04 ${status} списка сеансов ${cached ? 'с загруженными данными' : 'при открытии'} ждёт ручного обновления`, async ({
    page,
  }) => {
    let checks = 0;
    let reads = 0;
    let manual = false;
    const deniedRead = cached ? 2 : 1;
    await page.route(mePath, (route) => {
      checks += 1;
      return route.fulfill({ json: firstAccount });
    });
    await page.route(sessionsPath, (route) => {
      reads += 1;
      if (reads === deniedRead)
        return route.fulfill({
          status,
          json: {
            error: status === 401 ? 'unauthorized' : 'permission_denied',
            request_id: 'sessions-denied',
          },
        });
      if (reads > deniedRead)
        expect(manual, 'список не запрашивается повторно без действия пользователя').toBe(true);
      return route.fulfill({ json: { items: [], total: 0 } });
    });
    await page.goto('/profile');
    if (cached) {
      await expect(page.getByText('Активных сеансов нет.')).toBeVisible();
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
    }
    await expect.poll(() => checks).toBe(cached ? 3 : 2);
    const retry = page.getByRole('button', { name: 'Обновить список сеансов' });
    const requestId = page.getByText('sessions-denied', { exact: true });
    await expect(retry).toBeVisible();
    await expect(page.getByRole('alert')).toHaveCount(1);
    await expect(requestId).toHaveCount(0);
    expect(reads).toBe(deniedRead);

    manual = true;
    await retry.click();
    await expect(page.getByText('Активных сеансов нет.')).toBeVisible();
    await expect(page.getByRole('alert')).toHaveCount(0);
    await expect(requestId).toHaveCount(0);
    expect(reads).toBe(deniedRead + 1);
  });
}

test('@F04 csrf_failed обновляет профиль и ждёт ручного повтора отзыва', async ({ page }) => {
  let csrf = 'csrf-first';
  let attempts = 0;
  const id = '00000000-0000-0000-0000-000000000101';
  await page.route(mePath, (route) =>
    route.fulfill({ json: { ...firstAccount, csrf_token: csrf } }),
  );
  await page.route(sessionsPath, (route) =>
    route.fulfill({
      json: {
        items:
          attempts > 1
            ? []
            : [
                {
                  id,
                  ip: null,
                  user_agent: 'Второй клиент',
                  current: false,
                  created_at: '2026-12-18T10:00:00Z',
                  last_request_at: '2026-12-18T10:05:00Z',
                },
              ],
        total: attempts > 1 ? 0 : 1,
      },
    }),
  );
  await page.route(`**/api/v1/auth/sessions/${id}`, (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe(csrf);
    attempts += 1;
    if (attempts === 1) {
      csrf = 'csrf-refreshed';
      return route.fulfill({ status: 403, json: { error: 'csrf_failed' } });
    }
    return route.fulfill({ status: 204 });
  });
  await page.goto('/profile');
  const open = page.getByRole('button', { name: 'Завершить сеанс: другой сеанс' });
  const confirm = page
    .getByRole('dialog')
    .getByRole('button', { name: 'Завершить сеанс', exact: true });
  await open.click();
  await confirm.click();
  await expect(page.getByRole('alert')).toHaveText(
    'Обновите профиль и повторите действие вручную.',
  );
  await expect(open).toBeVisible();
  expect(attempts).toBe(1);

  await open.click();
  await confirm.click();
  await expect(open).toHaveCount(0);
  expect(attempts).toBe(2);
});

test('@F04 @R02 при ошибке выхода скрывает данные до проверки, ждёт ручного выхода и проверяет историю', async ({
  page,
}) => {
  let active = true;
  let attempts = 0;
  let checkAfterError: Route | undefined;
  await page.route(mePath, (route) => {
    if (attempts === 1 && !checkAfterError) {
      checkAfterError = route;
      return;
    }
    return active
      ? route.fulfill({ json: firstAccount })
      : route.fulfill({ status: 401, json: { error: 'unauthorized' } });
  });
  await page.route(sessionsPath, (route) => route.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/auth/logout', (route) => {
    attempts += 1;
    if (attempts === 1)
      return route.fulfill({
        status: 500,
        json: { error: 'internal', request_id: 'uncertain-logout' },
      });
    active = false;
    return route.fulfill({ status: 204 });
  });
  await page.goto('/profile');
  const email = page.getByText(firstAccount.email, { exact: true });
  await accountLink(page, 'Пароль');
  await expect(page).toHaveURL('/password');
  await page.goBack();
  await expect(email).toBeVisible();

  await accountAction(page, 'Выйти');
  await expect(email).toHaveCount(0);
  await expect.poll(() => Boolean(checkAfterError)).toBe(true);
  expect(attempts).toBe(1);
  await checkAfterError!.fulfill({ json: firstAccount });
  await expect(page.getByRole('alert')).toContainText('Не удалось подтвердить выход.');
  await expect(page.getByText('uncertain-logout', { exact: true })).toHaveCount(0);
  await expect(email).toBeVisible();
  await accountAction(page, 'Выйти');
  await expect(page).toHaveURL(/\/login$/);
  await page.goForward();
  await expect(page).toHaveURL(/\/password$/);
  await expect(email).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Войти', exact: true })).toBeVisible();
  expect(attempts).toBe(2);
});

test('@F04 сообщение о неподтверждённом отзыве исчезает при смене учётки', async ({ page }) => {
  let active = firstAccount;
  const sessionId = '00000000-0000-0000-0000-000000000101';
  await page.route(mePath, (route) => route.fulfill({ json: active }));
  await page.route(sessionsPath, (route) =>
    route.fulfill({
      json: {
        items: [
          {
            id: sessionId,
            current: true,
            ip: null,
            user_agent: 'Текущий клиент',
            created_at: '2026-12-18T10:00:00Z',
            last_request_at: '2026-12-18T10:05:00Z',
          },
        ],
        total: 1,
      },
    }),
  );
  await page.route(`**/api/v1/auth/sessions/${sessionId}`, (route) =>
    route.fulfill({
      status: 500,
      json: { error: 'internal', request_id: 'uncertain-current-revoke' },
    }),
  );
  await page.goto('/profile');
  await page.getByRole('button', { name: 'Завершить сеанс: текущий сеанс' }).click();
  await page
    .getByRole('dialog')
    .getByRole('button', { name: 'Завершить сеанс', exact: true })
    .click();
  const notice = page
    .getByRole('alert')
    .filter({ hasText: 'Не удалось подтвердить завершение сеанса.' });
  const requestId = page.getByText('uncertain-current-revoke', { exact: true });
  await expect(notice).toBeVisible();
  await expect(requestId).toHaveCount(0);

  active = {
    ...firstAccount,
    id: '00000000-0000-0000-0000-000000000002',
    email: 'new@example.test',
    csrf_token: 'csrf-new',
  };
  await page.evaluate(() => {
    const channel = new BroadcastChannel('prism-session');
    channel.postMessage('changed');
    channel.close();
  });
  await expect(page.getByText(active.email, { exact: true })).toBeVisible();
  await expect(notice).toHaveCount(0);
  await expect(requestId).toHaveCount(0);
});

test('@R01 сбой проверки скрывает буфер, смена владельца удаляет его', async ({ page }) => {
  await contracts(page);
  let current = firstAccount;
  await page.route(mePath, (r) => r.fulfill({ json: current }));
  await page.goto('/reports/new');
  await page.getByText('JSON', { exact: true }).click();
  const source = page.getByLabel('JSON отчёта');
  await source.fill('private-draft');
  await page.route(mePath, (r) => r.fulfill({ status: 503 }), { times: 1 });
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  const retry = page.getByText('Повторить проверку');
  await expect(retry).toBeVisible();
  await expect(source).toHaveCount(0);
  await retry.click();
  await expect(source).toHaveValue('private-draft');
  current = { ...firstAccount, id: 'other' };
  await page.route(
    mePath,
    async (route) => {
      await page.evaluate(() => {
        const check = () => {
          if (document.querySelector('textarea')?.value === 'private-draft')
            document.body.dataset.leaked = 'yes';
          requestAnimationFrame(check);
        };
        requestAnimationFrame(check);
      });
      await route.fulfill({ json: current });
    },
    { times: 1 },
  );
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByLabel('Заголовок', { exact: true })).toHaveValue('');
  await page.getByText('JSON', { exact: true }).click();
  await expect(source).not.toHaveValue('private-draft');
  expect(await page.locator('body').getAttribute('data-leaked')).toBeNull();
});

test('@R02 ошибка выхода видна и на неизвестной странице', async ({ page }) => {
  await page.route(mePath, (r) =>
    r.fulfill({ json: { ...firstAccount, must_change_password: true } }),
  );
  await page.route('**/api/v1/auth/logout', (r) => r.fulfill({ status: 503 }));
  await page.goto('/ldap-tombstones');
  await expect(page.getByRole('heading', { name: 'Страница не найдена' })).toBeVisible();
  await accountAction(page, 'Выйти');
  await expect(page.getByRole('alert')).toContainText('Не удалось подтвердить выход.');
});

async function openSecretDraft(page: Page) {
  const context = page.context();
  const admin: Me = { ...firstAccount, role: 'admin' };
  const session: { current: Me | null; logouts: number } = { current: admin, logouts: 0 };
  await context.route(mePath, (r) =>
    session.current
      ? r.fulfill({ json: session.current })
      : r.fulfill({ status: 401, json: { error: 'unauthorized' } }),
  );
  await context.route(reportsPath, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await context.route('**/api/v1/auth/logout', (r) => {
    expect(r.request().method()).toBe('POST');
    session.logouts++;
    session.current = null;
    return r.fulfill({ status: 204 });
  });
  const draft = await context.newPage();
  await draft.route('**/api/v1/secrets?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await draft.goto('/secrets');
  await draft.getByRole('link', { name: 'Создать секрет' }).click();
  const secret = draft.getByLabel('Значение *', { exact: true });
  await secret.fill('private-draft');
  await page.goto('/reports');
  return { draft, secret, session, admin };
}

test('@UX03.02 выход из чистой вкладки предупреждает о потере секрета в другой', async ({
  page,
}) => {
  const { draft, secret, session, admin } = await openSecretDraft(page);
  await accountAction(page, 'Выйти');
  const dialog = page.getByRole('dialog', { name: 'Уйти без сохранения?' });
  const stay = dialog.getByRole('button', { name: 'Остаться' });
  await expect(stay).toBeFocused();
  await expect(dialog).toContainText(/других вкладках/i);
  await page.keyboard.press('Escape');
  await expect(avatar(page)).toBeFocused();
  await expect(page).toHaveURL('/reports');
  await expect(draft).toHaveURL('/secrets/new');
  await expect(secret).toHaveValue('private-draft');
  expect(session.logouts).toBe(0);

  await contracts(page);
  await page.goto('/reports/new');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Показатели команды за декабрь');
  await accountAction(page, 'Выйти');
  await expect(dialog).toContainText(/других вкладках/i);
  await stay.click();
  await expect(avatar(page)).toBeFocused();
  await expect(title).toHaveValue('Показатели команды за декабрь');
  await expect(secret).toHaveValue('private-draft');
  await accountAction(page, 'Выйти');
  await expect(stay).toBeFocused();
  expect(session.logouts).toBe(0);

  let delayed: Route | undefined;
  await draft.route(
    mePath,
    (r) => {
      delayed = r;
    },
    { times: 1 },
  );
  await draft.evaluate(keepNextSessionResponse);
  await draft.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect.poll(() => Boolean(delayed)).toBe(true);
  await dialog.getByRole('button', { name: 'Уйти без сохранения' }).click();
  const login = draft.getByRole('button', { name: 'Войти', exact: true });
  await expect(login).toBeVisible();
  await expect(page).toHaveURL('/login');
  expect(session.logouts).toBe(1);
  await expect(secret).toHaveCount(0);
  await expect(title).toHaveCount(0);
  const old = draft.waitForResponse(mePath);
  await delayed!.fulfill({ json: admin });
  await (await old).finished();
  await expect(login).toBeVisible();
  await draft.goBack();
  await expect(draft).toHaveURL('/secrets');
  await expect(login).toBeVisible();
  await draft.goForward();
  await expect(login).toBeVisible();
  const next = {
    ...admin,
    id: '00000000-0000-0000-0000-000000000002',
    login: 'next',
    csrf_token: 'next-csrf',
  };
  await draft.route('**/api/v1/auth/login', (r) => {
    session.current = next;
    return r.fulfill({ json: next });
  });
  await draft.getByLabel('Логин', { exact: true }).fill(next.login);
  await draft.getByLabel('Пароль', { exact: true }).fill(initialPassword);
  await login.click();
  await expect(secret).toHaveValue('');
  expect(session.logouts).toBe(1);
});

test('@UX03.02 закрытая вкладка не мешает выходу', async ({ page }) => {
  const { draft, session } = await openSecretDraft(page);
  await draft.close();
  await accountAction(page, 'Выйти');
  await expect(page).toHaveURL('/login');
  expect(session.logouts).toBe(1);
});

test('@UX03.02 отзыв сессии закрывает диалог и форму без подтверждения', async ({ page }) => {
  const { draft, session, secret } = await openSecretDraft(page);
  await accountAction(page, 'Выйти');
  const dialog = page.getByRole('dialog', { name: 'Уйти без сохранения?' });
  await expect(dialog).toBeVisible();
  session.current = null;
  for (const tab of [page, draft]) {
    await tab.evaluate(() => window.dispatchEvent(new Event('focus')));
    await expect(tab.getByRole('button', { name: 'Войти', exact: true })).toBeVisible();
  }
  await expect(dialog).toHaveCount(0);
  await expect(secret).toHaveCount(0);
  expect(session.logouts).toBe(0);
});

test('@UX03.02 задержка регистрации правок не разрешает выход', async ({ page }) => {
  await page.context().addInitScript(() => {
    if (location.pathname === '/secrets')
      Object.defineProperty(navigator.locks, 'request', { value: () => new Promise(() => {}) });
  });
  const { session } = await openSecretDraft(page);
  await accountAction(page, 'Выйти');
  await expect(page.getByRole('button', { name: 'Остаться' })).toBeFocused();
  expect(session.logouts).toBe(0);
});

test('@UX03.03 сообщение об отзыве не переходит к другой учётной записи', async ({ page }) => {
  let current = firstAccount;
  await contracts(page);
  await page.route(mePath, (r) => r.fulfill({ json: current }));
  await page.route(reportsPath, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/new');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Чужая правка');
  current = { ...firstAccount, role: 'viewer', permissions: [] };
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page).toHaveURL('/reports');
  const notice = page.getByText(/Изменения не сохранены/);
  await expect(notice).toBeVisible();
  current = { ...firstAccount, id: 'other', display_name: 'Другой автор' };
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await page.getByText('Создать отчёт').click();
  await expect(title).toHaveValue('');
  await expect(notice).toHaveCount(0);
});
