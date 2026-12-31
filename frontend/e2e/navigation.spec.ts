import { expect, test } from '@playwright/test';
import { contracts } from './contracts';
import { readerRights } from './report-rights';
import { accountAction, accountLink, avatar } from './account-menu';
import type { Me } from '../src/shared/api';

const editor: Me = {
  id: 'editor',
  login: 'editor',
  display_name: 'Анна Волкова',
  email: '',
  source: 'local',
  role: 'editor',
  permissions: [],
  groups: ['Аналитика'],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: editor }));
  await page.route(/\/auth\/(sessions|tokens).*$/, (route) =>
    route.fulfill({ json: { items: [], total: 0 } }),
  );
});

test('@F06 @G05 № 005 клавиатура и меню поверх формы на телефоне', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto('/password');
  const current = page.getByLabel('Текущий пароль', { exact: true });
  await current.fill('черновик');
  const menu = page.getByRole('button', { name: 'Открыть меню' });
  await expect(menu).toBeVisible();
  await menu.focus();
  await page.keyboard.press('Enter');
  const reports = page.getByRole('link', { name: 'В рабочую область', exact: true });
  await expect(reports).toBeFocused();
  await expect(reports).toHaveCSS('outline-width', '2px');
  expect((await reports.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await expect(page.getByRole('link', { name: 'Пароль' })).toHaveAttribute('aria-current', 'page');
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  await page.keyboard.press('Escape');
  await expect(menu).toBeFocused();
  await accountAction(page, 'Светлая');
  await page.setViewportSize({ width: 1280, height: 720 });
  await expect(reports).toBeVisible();
  await page.getByRole('button', { name: 'Свернуть меню' }).click();
  await expect(reports).toBeHidden();
  await expect(current).toHaveValue('черновик');
  await page.setViewportSize({ width: 360, height: 800 });
  await menu.press('Space');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/reports$/);
  await expect(page.getByRole('dialog')).toBeHidden();
});

test('@UX01.05 после входа прямая ссылка открывает пустую историю выхода', async ({ page }) => {
  const path = '/reports/42/dashboards/sla/versions';
  await page.route(
    '**/api/v1/auth/me',
    (route) => route.fulfill({ status: 401, json: { error: 'unauthorized' } }),
    { times: 1 },
  );
  await page.route('**/api/v1/auth/login', (route) => route.fulfill({ json: editor }));
  await page.route('**/api/v1/reports/42', (route) =>
    route.fulfill({
      json: {
        ...readerRights,
        id: '42',
        revision: 1,
        name: 'sla',
        title: 'Сроки',
        active: true,
        outputs: [{ node_id: 'sla', title: 'Сводка', formats: ['html'], dashboard: true }],
      },
    }),
  );
  await page.route('**/api/v1' + path, (route) => route.fulfill({ json: [] }));
  expect((await page.goto(path))?.status()).toBe(200);
  await page.getByLabel('Логин', { exact: true }).fill(editor.login);
  await page.getByLabel('Пароль', { exact: true }).fill('test-password');
  await page.getByRole('button', { name: 'Войти', exact: true }).click();
  await expect(page.getByText(/Нет сохранённых версий/)).toBeVisible();
  await expect(page).toHaveURL(path);
});

test('@F06 сетевой адрес из истории не становится целью входа', async ({ page, baseURL }) => {
  const external: string[] = [];
  await page.route('https://outside.test/**', (route) => {
    external.push(route.request().url());
    return route.abort();
  });
  await page.addInitScript(() =>
    history.replaceState({ usr: { returnTo: '//outside.test/password' } }, ''),
  );
  await page.goto('/login');
  await expect(page).toHaveURL(new URL('/', baseURL).href);
  expect(external).toEqual([]);
});

const flags: Me['permissions'][] = [
  [],
  ['publish_reports'],
  ['manage_delivery'],
  ['publish_reports', 'manage_delivery'],
];
for (const permissions of flags) {
  test(`@F06 редактор с правами ${permissions.join(', ') || 'без флагов'}`, async ({ page }) => {
    await page.route('**/api/v1/auth/me', (route) =>
      route.fulfill({ json: { ...editor, permissions } }),
    );
    await page.goto('/profile');
    await expect(page.getByText('Редактор', { exact: true })).toBeVisible();
    const rights = page.getByText('Полномочия', { exact: true }).locator('+ dd');
    for (const [flag, label] of [
      ['publish_reports', 'Публикация отчётов'],
      ['manage_delivery', 'Управление доставкой'],
    ] as const) {
      if (permissions.includes(flag)) await expect(rights).toContainText(label);
      else await expect(rights).not.toContainText(label);
    }
    await page.goto('/users');
    await expect(page).toHaveURL(/\/reports$/);
    await expect(page.locator('a[href="/users"]')).toHaveCount(0);
  });
}

test('@F06 назад восстанавливает фокус, смена доступа сбрасывает сохранённую позицию', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 480 });
  await page.goto('/profile');
  await expect(page.getByText('Аналитика')).toBeVisible();
  const change = avatar(page);
  await change.click();
  const password = page.getByRole('link', { name: 'Пароль', exact: true });
  await password.focus();
  await page.evaluate(() => window.scrollTo(0, 35));
  await password.press('Enter');
  await expect(page.getByRole('heading', { name: 'Смена пароля' })).toBeVisible();
  await page.goBack();
  await expect(change).toBeFocused();
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(35);

  await page.goForward();
  await expect(page.getByRole('heading', { name: 'Смена пароля' })).toBeVisible();
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/v1/auth/me', async (route) => {
    await wait;
    await route.fulfill({ json: { ...editor, groups: [], role: 'viewer' } });
  });
  await page.evaluate(() => {
    const observer = new MutationObserver((records) => {
      if (
        records.some((record) =>
          Array.from(record.addedNodes).some((node) => node.textContent?.includes('Аналитика')),
        )
      ) {
        document.body.dataset.stale = 'true';
      }
    });
    observer.observe(document.body, { childList: true, subtree: true });
  });
  await page.goBack();
  await expect(page.getByText('Проверяем сессию…')).toBeVisible();
  await expect(page.locator('body')).not.toHaveAttribute('data-stale', 'true');
  release();
  await expect(page.getByText('Зритель', { exact: true })).toBeVisible();
  await expect(page.getByText('Аналитика')).toHaveCount(0);
  await expect(change).not.toBeFocused();
});

test('@F06 @R02 закладка пароля учитывает источник учётки', async ({ page }) => {
  await page.addInitScript(() => history.replaceState({ usr: { returnTo: '/password' } }, ''));
  await page.goto('/login');
  await expect(page.getByRole('heading', { name: 'Смена пароля' })).toBeVisible();
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { ...editor, source: 'ldap' } }),
  );
  await page.goto('/login');
  await expect(page).toHaveURL('/password');
  await expect(page.getByText(/корпоративн/i)).toBeVisible();
  await expect(page.locator('input[type=password]')).toHaveCount(0);
});

test('@F06 при потере модуля страницы остаётся доступно обновление', async ({ page }) => {
  await page.route(/\/assets\/profile-[^/]+\.js$/, (route) => route.abort());
  await page.goto('/profile');
  await expect(page.getByRole('button', { name: 'Обновить страницу' })).toBeVisible();
});

test('@F06 модуль профиля не нужен для ввода пароля', async ({ page }) => {
  const profileRequests: string[] = [];
  await page.route(/\/assets\/profile-[^/]+\.js$/, (route) => {
    profileRequests.push(route.request().url());
    return route.abort();
  });
  await page.goto('/password');
  const current = page.getByLabel('Текущий пароль', { exact: true });
  await current.fill('черновик');
  await accountAction(page, 'Светлая');
  await expect(current).toHaveValue('черновик');
  expect(profileRequests).toEqual([]);
});

test('@R01 @G02 № 042 возврат фокуса и клики вне команд сохраняют раздел', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...editor, role: 'admin' } }));
  await page.setViewportSize({ width: 1338, height: 1040 });
  const id = '00000000-0000-4000-8000-000000000002';
  const connection = { id, name: 'monitor', kind: 'grafana', revision: 1, source: 'db' };
  const run = {
    id,
    report_title: 'Продажи',
    report_id: '42',
    type: 'manual',
    mode: 'manual',
    artifacts: [],
    state: 'succeeded',
    created_at: '2026-12-01T10:00:00Z',
  };
  for (const [path, item] of Object.entries({ connections: connection, runs: run }))
    await page.route('**/api/v1/' + path + '*', (r) =>
      r.fulfill({ json: { items: [item], total: 1, limit: 50, offset: 0 } }),
    );
  await contracts(page);
  await page.goto('/reports/new');
  const json = page.getByRole('button', { name: 'JSON', exact: true });
  await json.click();
  const source = page.getByLabel('JSON отчёта');
  for (const dirty of [false, true]) {
    if (dirty) await source.fill('{');
    for (const [path, text] of [
      ['connections', 'monitor'],
      ['runs', 'Продажи'],
    ] as const) {
      if (path === 'connections') {
        await accountLink(page, 'Подключения');
      } else {
        const expand = page.getByRole('button', { name: 'Развернуть меню' });
        if (await expand.isVisible()) await expand.click();
        await page.locator('nav a[href="/runs"]').click();
      }
      const row = page.getByText(text, { exact: true }).first();
      await expect(row).toBeVisible();
      const check = page.waitForResponse('**/api/v1/auth/me');
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await check;
      await expect(row).toBeVisible();
      await expect(page.getByText('Вернуться к черновику')).toHaveCount(0);
      await page.mouse.click(850, 760);
      await page.mouse.dblclick(850, 760);
      if (dirty) {
        await accountAction(page, 'Выйти');
        const dialog = page.getByRole('dialog', { name: 'Уйти без сохранения?' });
        await expect(dialog).toHaveAccessibleDescription('Несохранённые изменения будут потеряны.');
        await dialog.getByRole('button', { name: 'Остаться' }).dblclick();
        await expect(page.getByRole('dialog')).toHaveCount(0);
      }
      await expect(page).toHaveURL(new RegExp('/' + path + '$'));
      await page.goBack();
      await expect(json).toHaveAttribute('aria-pressed', 'true');
      if (dirty) await expect(source).toHaveValue('{');
    }
  }
});

test('@R02 аватар раскрывает меню без перехода, Escape возвращает фокус', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto('/password');
  await expect(page.getByLabel('Текущий пароль', { exact: true })).toBeVisible();
  const menu = avatar(page);
  await menu.press('Enter');
  await expect(page).toHaveURL('/password');
  await expect(menu).toHaveAttribute('aria-expanded', 'true');
  const profile = page.getByRole('link', { name: 'Профиль', exact: true });
  await expect(profile).toBeFocused();
  await expect(profile).toHaveCSS('outline-width', '2px');
  await page.keyboard.press('Tab');
  const password = page.getByRole('link', { name: 'Пароль', exact: true });
  await expect(password).toBeFocused();
  await expect(password).toHaveAttribute('aria-current', 'page');
  for (const item of [
    menu,
    profile,
    password,
    page.getByRole('button', { name: 'Тема Тёмная' }),
    page.getByRole('button', { name: 'Выйти' }),
  ]) {
    const box = await item.boundingBox();
    expect(box!.height).toBeGreaterThanOrEqual(44);
    expect(box!.width).toBeGreaterThanOrEqual(44);
  }
  await page.keyboard.press('Escape');
  await expect(menu).toBeFocused();
  await expect(menu).toHaveAttribute('aria-expanded', 'false');
  await menu.press('Enter');
  await expect(profile).toBeFocused();
  await profile.press('Shift+Tab');
  await expect(menu).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(menu).toHaveAttribute('aria-expanded', 'false');
  await menu.press('Enter');
  await expect(profile).toBeFocused();
  await page.getByRole('button', { name: 'Выйти' }).press('Tab');
  await expect(menu).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByLabel('Текущий пароль', { exact: true })).toBeFocused();
  await accountLink(page, 'Профиль');
  await expect(page).toHaveURL('/profile');
  await expect(page.getByRole('link', { name: 'Сменить пароль' })).toHaveCount(0);
  await accountLink(page, 'Пароль');
  await expect(page.getByLabel('Текущий пароль', { exact: true })).toBeVisible();
});

test('@R02 @R03 @G05 № 005 после снижения роли открытое меню не даёт перейти к администрированию', async ({
  page,
}) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...editor, role: 'admin' } }), {
    times: 1,
  });
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  const requests: string[] = [];
  page.on('request', (req) => {
    if (/\/api\/v1\/(users|connections)/.test(req.url())) requests.push(req.url());
  });
  await page.goto('/profile');
  await avatar(page).click();
  const users = page.getByRole('link', { name: 'Учётные записи' });
  const connections = page.getByRole('link', { name: 'Подключения' });
  await expect(connections).toHaveCount(2);
  await expect(users).toHaveCount(2);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Редактор', { exact: true })).toBeVisible();
  await expect(avatar(page)).toHaveAttribute('aria-expanded', 'false');
  await avatar(page).click();
  await expect(users).toHaveCount(0);
  await expect(connections).toHaveCount(0);
  await page.goto('/users');
  await expect(page).toHaveURL('/reports');
  expect(requests).toEqual([]);
});

for (const role of ['viewer', 'editor', 'admin']) {
  test(
    '@R02 только системный режим следует теме ОС, ввод сохраняется · ' + role,
    async ({ page }) => {
      await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...editor, role } }));
      await page.emulateMedia({ colorScheme: 'light' });
      await page.goto('/password');
      const current = page.getByLabel('Текущий пароль', { exact: true });
      await current.fill('черновик');
      const scheme = (value: string) =>
        expect(page.locator('html')).toHaveAttribute('data-mantine-color-scheme', value);
      await scheme('dark');
      await accountAction(page, 'Системная');
      await scheme('light');
      await page.emulateMedia({ colorScheme: 'dark' });
      await scheme('dark');
      await page.emulateMedia({ colorScheme: 'light' });
      await scheme('light');
      await accountAction(page, 'Тёмная');
      await scheme('dark');
      await page.emulateMedia({ colorScheme: 'dark' });
      await page.emulateMedia({ colorScheme: 'light' });
      await scheme('dark');
      await accountAction(page, 'Светлая');
      await page.emulateMedia({ colorScheme: 'dark' });
      await scheme('light');
      await expect(current).toHaveValue('черновик');
    },
  );
}

test('@R26 путь к Lua через меню с клавиатуры', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.route('**/api/v1/scripts?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports');
  await page.getByRole('button', { name: 'Открыть меню' }).click();
  const menu = page.getByRole('navigation', { name: 'Навигация кабинета' });
  await expect(menu.getByText('Скрипты Lua')).toHaveCount(0);
  await menu.getByText('Библиотека элементов').press('Enter');
  await page.keyboard.press('Tab');
  const lua = menu.getByRole('link', { name: 'Lua', exact: true });
  await expect(lua).toBeFocused();
  await lua.press('Enter');
  await expect(page).toHaveURL('/scripts');
  await expect(page.getByRole('heading', { name: 'Lua', exact: true })).toBeVisible();
  const trail = page.getByText('Библиотека элементов / Lua', { exact: true });
  await expect(trail).toBeVisible();
  expect(
    await trail.evaluate(
      (el) => el.scrollWidth <= el.clientWidth && el.scrollHeight <= el.clientHeight,
    ),
  ).toBe(true);
  expect((await page.getByRole('banner').boundingBox())!.height).toBeLessThanOrEqual(50);
  await expect(page.getByRole('dialog')).toHaveCount(0);
});

test('@G04 003 выбор темы с клавиатуры в меню аватара', async ({ page }) => {
  await page.goto('/password');
  const menu = avatar(page);
  const theme = page.getByRole('button', { name: /^Тема / });
  const light = page.getByRole('button', { name: 'Светлая', exact: true });
  await menu.press('Enter');
  await expect(theme).toHaveAccessibleName('Тема Тёмная');
  await expect(light).toBeHidden();
  await theme.press('Space');
  await expect(theme).toHaveAttribute('aria-expanded', 'true');
  await page.keyboard.press('Tab');
  await expect(light).toBeFocused();
  await light.press('Escape');
  await expect(menu).toBeFocused();
  await menu.press('Enter');
  await expect(theme).toHaveAttribute('aria-expanded', 'false');
  await theme.press('Enter');
  await light.press('Space');
  await expect(menu).toBeFocused();
  await menu.press('Enter');
  await expect(theme).toHaveAccessibleName('Тема Светлая');
});

test('@G04 003 быстрое раскрытие темы не сбрасывается событием открытия меню', async ({ page }) => {
  await page.goto('/password');
  const menu = avatar(page);
  await menu.evaluate((trigger: HTMLButtonElement) => {
    trigger.click();
    const button = trigger.popoverTargetElement!.querySelector('button')!;
    button.focus();
    button.click();
  });
  await expect(menu).toHaveAttribute('aria-expanded', 'true');
  const theme = page.getByRole('button', { name: 'Тема Тёмная' });
  await expect(theme).toHaveAttribute('aria-expanded', 'true');
  await expect(theme).toBeFocused();
});

test('@G05 № 005 вложенная форма и смена пароля по прямой ссылке', async ({ page }) => {
  const admin = { ...editor, role: 'admin' };
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: admin }));
  await page.goto('/groups/new');
  const menu = page.getByRole('navigation', { name: 'Навигация кабинета' });
  await expect(menu.getByRole('heading')).toHaveText(['Личное', 'Администрирование']);
  await expect(menu.getByRole('link', { name: 'Группы доступа' })).toHaveAttribute(
    'aria-current',
    'page',
  );
  await menu.getByRole('link', { name: 'В рабочую область' }).click();
  await expect(menu.getByRole('heading')).toHaveText(['Работа', 'Ресурсы', 'Доставка']);
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { ...admin, must_change_password: true } }),
  );
  await page.goto('/users/new');
  await expect(page.getByLabel('Текущий пароль', { exact: true })).toBeVisible();
  await expect(menu).toHaveCount(0);
  await avatar(page).click();
  await expect(page.getByRole('banner').getByRole('link')).toHaveCount(0);
});

test('@G05 № 050 заголовок вкладки следует за страницей и не раскрывает адрес', async ({
  page,
}) => {
  await page.route('**/api/v1/runs?*', (route) => route.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/runs?report_id=123');
  await expect(page).toHaveTitle('Запуски — Prism');
  await accountLink(page, 'Профиль');
  await expect(page).toHaveTitle('Профиль — Prism');
  await page.goBack();
  await expect(page).toHaveTitle('Запуски — Prism');
  await page.goto('/unknown?secret=hidden');
  await expect(page).toHaveTitle('Страница не найдена — Prism');
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ status: 401, json: { error: 'unauthorized' } }),
  );
  await page.goto('/login');
  await expect(page).toHaveTitle('Вход — Prism');
  await page.route('**/api/v1/auth/me', (route) => route.abort());
  await page.goto('/profile');
  await expect(page).toHaveTitle('Ошибка проверки сессии — Prism');
});

test('@G05 № 050 недоступный объект, ошибка загрузки и успешный повтор', async ({ page }) => {
  const id = '00000000-0000-4000-8000-000000000002';
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...editor, role: 'admin' } }));
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({ status: 404, json: { error: 'not_found' } }),
  );
  for (const suffix of ['', '/edit', '/versions', '/access']) {
    await page.goto('/reports/42' + suffix);
    await expect(page).toHaveTitle('Объект недоступен — Prism');
  }
  await page.route('**/api/v1/runs/' + id, (r) =>
    r.fulfill({ status: 403, json: { error: 'forbidden' } }),
  );
  await page.goto('/runs/' + id);
  await expect(page).toHaveTitle('Объект недоступен — Prism');
  await accountLink(page, 'Профиль');
  await expect(page).toHaveTitle('Профиль — Prism');
  let status = 500;
  await page.route('**/api/v1/groups/' + id, (r) =>
    r.fulfill(
      status === 500
        ? { status, json: { error: 'internal_error' } }
        : {
            headers: { ETag: '"v1"' },
            json: { id, name: 'Север', revision: 1, created_at: '2026-01-01T10:00:00Z' },
          },
    ),
  );
  await page.goto('/groups/' + id);
  await expect(page).toHaveTitle('Ошибка загрузки — Prism');
  status = 200;
  await page.getByRole('button', { name: /Повторить/ }).click();
  await expect(page.getByLabel('Имя группы')).toHaveValue('Север');
  await expect(page).toHaveTitle('Группа доступа — Prism');
});

test('@A05 № 006 вкладка токенов открывается по закладке после входа и обязательной смены пароля', async ({
  page,
}) => {
  let reads = 0;
  await page.route('**/api/v1/auth/tokens', (route) => {
    reads++;
    return route.fallback();
  });
  await page.route(
    '**/api/v1/auth/me',
    (route) => route.fulfill({ status: 401, json: { error: 'unauthorized' } }),
    { times: 1 },
  );
  await page.route('**/api/v1/auth/login', (route) =>
    route.fulfill({ json: { ...editor, must_change_password: true } }),
  );
  await page.route('**/api/v1/auth/password', (route) =>
    route.fulfill({ json: { ...editor, csrf_token: 'updated' } }),
  );
  expect((await page.goto('/profile/tokens'))?.status()).toBe(200);
  await page.getByLabel('Логин', { exact: true }).fill(editor.login);
  expect(reads).toBe(0);
  await page.getByLabel('Пароль', { exact: true }).fill('test-password');
  await page.getByRole('button', { name: 'Войти', exact: true }).click();
  await page.getByLabel('Текущий пароль', { exact: true }).fill('test-password');
  expect(reads).toBe(0);
  await page.getByLabel('Новый пароль', { exact: true }).fill('new-test-password');
  await page.getByLabel('Подтверждение пароля', { exact: true }).fill('new-test-password');
  await page.getByRole('button', { name: 'Сменить пароль', exact: true }).click();
  await expect(page.getByText('Действующих токенов нет.')).toBeVisible();
  await expect(page).toHaveTitle('Токены доступа — Prism');
  await accountLink(page, 'Профиль');
  await expect(page).toHaveTitle('Профиль — Prism');
  await expect(page.getByRole('main').getByRole('link', { name: 'Основное' })).toHaveAttribute(
    'aria-current',
    'page',
  );
  await page.goBack();
  await expect(page.getByRole('link', { name: 'Токены доступа' })).toHaveAttribute(
    'aria-current',
    'page',
  );
});

for (const width of [360, 1280]) {
  for (const section of ['reports', 'dashboards']) {
    test(`@UX02.01 прямое чтение ${section} на ${width} px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      const id = '00000000-0000-4000-8000-000000000002';
      const path = '/' + section + '/' + id;
      const title = 'Продажи по городам';
      await page.route('**/api/v1/auth/me', (route) =>
        route.fulfill({
          json: { ...editor, role: 'viewer', display_name: 'Борис Соколов' },
        }),
      );
      await page.route('**/api/v1' + path + (section === 'reports' ? '' : '/view'), (route) =>
        route.fulfill({
          json:
            section === 'reports'
              ? {
                  ...readerRights,
                  id,
                  revision: 1,
                  title,
                  name: 'sales',
                  active: true,
                  outputs: [{ node_id: 'sales', title: 'Итоги', formats: ['csv'] }],
                }
              : {
                  name: title,
                  version: 1,
                  items: [{ panel: 'sales' }],
                  panels: { sales: {} },
                  tabs: [],
                  options: {},
                  option_warnings: {},
                },
        }),
      );
      await page.goto(path);
      const header = page.getByRole('banner');
      await expect(header).toContainText(title);
      await expect(header).toHaveCSS('height', '48px');
      await expect(page.getByRole('navigation', { name: 'Навигация кабинета' })).toBeHidden();
      await page.keyboard.press('Tab');
      await expect(page.getByRole('link', { name: 'К содержимому' })).toBeFocused();
      await page.keyboard.press('Enter');
      await expect(page.getByRole('main')).toBeFocused();
      await expect(page).toHaveURL(path);
      await page.keyboard.press('Tab');
      await expect(page.locator('main :focus')).toHaveCount(1);
      const profile = page.getByRole('button', {
        name: 'Меню пользователя, Борис Соколов',
        exact: true,
      });
      await profile.press('Enter');
      await expect(profile).toHaveAttribute('aria-expanded', 'true');
      await page.keyboard.press('Escape');
      await expect(profile).toBeFocused();
      await expect(profile).toHaveAttribute('aria-expanded', 'false');
      if (width === 360) {
        const menu = header.getByRole('button', { name: 'Открыть меню' });
        await menu.press('Enter');
        await expect(page.getByRole('dialog')).toBeVisible();
        await page.keyboard.press('Escape');
        await expect(menu).toBeFocused();
      }
    });
  }
}

const recipientModule =
  /\/(assets\/(?:retry-\d+\/)?recipients-[^/]+\.js|src\/pages\/recipients\/index\.ts)(\?.*)?$/;

for (const revoke of [false, true]) {
  test(
    '@UX03.01 сбой перехода из отчёта и ' + (revoke ? 'отзыв доступа' : 'возврат после повтора'),
    async ({ page }) => {
      const id = '00000000-0000-4000-8000-000000000002';
      const person = {
        id,
        name: 'Склад',
        available: true,
        type: 'email',
        revision: 1,
        actions: { view: true, use: true },
      };
      await contracts(page);
      await page.route('**/api/v1/recipients?*', (r) =>
        r.fulfill({ json: { items: [person], total: 1 } }),
      );
      await page.route('**/api/v1/recipients/' + id, (r) =>
        r.fulfill({ headers: { ETag: '"1"' }, json: person }),
      );
      await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
      const writes: string[] = [];
      page.on('request', (r) => {
        if (r.method() !== 'GET') writes.push(r.method());
      });
      await page.goto('/reports');
      await page.getByRole('link', { name: 'Создать отчёт' }).click();
      const field = page.getByLabel('Заголовок', { exact: true });
      const title = 'Работа до потери соединения';
      await field.fill(title);
      const target = page.getByRole('link', { name: 'Открыть получателя Склад' });
      await page.route(recipientModule, (r) => r.abort());
      await target.click();
      const dialog = page.getByRole('dialog', { name: 'Не удалось открыть раздел' });
      const retry = dialog.getByRole('button', { name: 'Повторить переход' });
      await expect(dialog).toBeVisible();
      await expect(page).toHaveURL('/reports/new');
      await expect(field).toHaveValue(title);
      await expect(dialog.getByRole('button', { name: 'Отмена' })).toBeFocused();
      await page.keyboard.press('Escape');
      await expect(target).toBeFocused();
      await target.press('Enter');
      await retry.click();
      await expect(dialog).toBeVisible();
      const checked = page.waitForResponse('**/api/v1/auth/me');
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await checked;
      await expect(dialog).toBeVisible();
      await page.unroute(recipientModule);
      if (revoke) {
        await page.route('**/api/v1/auth/me', (r) =>
          r.fulfill({ json: { ...editor, role: 'viewer' } }),
        );
        const request = page.waitForRequest(recipientModule);
        let release!: () => void;
        const pending = new Promise<void>((resolve) => {
          release = resolve;
        });
        await page.route(recipientModule, async (r) => {
          await pending;
          await r.continue();
        });
        await retry.click();
        await request;
        await page.evaluate(() => window.dispatchEvent(new Event('focus')));
        await expect(page).toHaveURL('/reports');
        const loaded = page.waitForResponse(recipientModule);
        release();
        await loaded;
        await page.goBack();
        await expect(page).toHaveURL('/reports');
        await expect(field).toHaveCount(0);
        await expect(dialog).toHaveCount(0);
      } else {
        await retry.click();
        await expect(page).toHaveURL('/recipients/' + id);
        await expect(page.getByRole('heading', { name: 'Склад' })).toBeVisible();
        await page.goBack();
        await expect(page).toHaveURL('/reports/new');
        await expect(field).toHaveValue(title);
      }
      expect(writes).toEqual([]);
    },
  );
}

test('@UX03.01 при прямом входе недоступный модуль не означает новую версию', async ({ page }) => {
  await page.route(recipientModule, (r) => r.abort());
  await page.goto('/recipients');
  await expect(page.getByRole('alert')).toContainText('несохранённые изменения пропадут');
  await expect(page.getByText('Доступна новая версия кабинета')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Обновить страницу' })).toBeVisible();
});

for (const kind of ['script', 'stylesheet']) {
  test('@UX03.01 повтор после обрыва зависимости каталога ' + kind, async ({ page }) => {
    await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
    await page.route('**/api/v1/groups*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
    await page.goto('/password');
    const field = page.getByLabel('Текущий пароль', { exact: true });
    await field.fill('черновик');
    const asset =
      kind === 'script'
        ? /\/assets\/(?:retry-\d+\/)?RunStatus-.*\.js$/
        : /\/assets\/report-catalog-.*\.css$/;
    await page.route(asset, (r) =>
      r.request().resourceType() === kind ? r.abort() : r.continue(),
    );
    await page.getByRole('link', { name: 'В рабочую область' }).click();
    const retry = page.getByRole('button', { name: 'Повторить переход' });
    await expect(retry).toBeVisible();
    await expect(field).toHaveValue('черновик');
    await retry.click();
    await expect(retry).toBeVisible();
    await page.unroute(asset);
    await retry.click();
    await expect(page).toHaveURL('/reports');
    await expect(page.locator('main [class*="_filters_"]').first()).toHaveCSS('display', 'flex');
  });
}
