import { expect, test } from '@playwright/test';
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
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: editor }));
  await page.route(/\/auth\/(sessions|tokens).*$/, (route) =>
    route.fulfill({ json: { items: [], total: 0 } }),
  );
});

test('@F06 клавиатура и меню поверх формы на телефоне', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto('/password');
  const current = page.getByLabel('Текущий пароль', { exact: true });
  await current.fill('черновик');
  const menu = page.getByRole('button', { name: 'Открыть меню' });
  await expect(menu).toBeVisible();
  await menu.focus();
  await page.keyboard.press('Enter');
  const profile = page.getByRole('link', { name: 'Профиль', exact: true });
  await expect(profile).toBeFocused();
  await expect(profile).toHaveCSS('outline-width', '2px');
  expect((await profile.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await expect(page.getByRole('link', { name: 'Пароль' })).toHaveAttribute('aria-current', 'page');
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  await page.keyboard.press('Escape');
  await expect(menu).toBeFocused();
  await page.getByRole('button', { name: 'Светлая тема' }).click();
  await page.setViewportSize({ width: 1280, height: 720 });
  await expect(profile).toBeVisible();
  await page.getByRole('button', { name: 'Свернуть меню' }).click();
  await expect(profile).toBeHidden();
  await expect(current).toHaveValue('черновик');
  await page.setViewportSize({ width: 360, height: 800 });
  await menu.press('Space');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/profile$/);
  await expect(page.getByRole('dialog')).toBeHidden();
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
  await expect(page).toHaveURL(new URL('/reports', baseURL).href);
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
  const change = page.getByRole('link', { name: 'Сменить пароль' });
  await change.focus();
  await page.evaluate(() => window.scrollTo(0, 35));
  await change.press('Enter');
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

test('@F06 разрешённая цель входа открывается только с актуальными правами', async ({ page }) => {
  await page.addInitScript(() => history.replaceState({ usr: { returnTo: '/password' } }, ''));
  await page.goto('/login');
  await expect(page.getByRole('heading', { name: 'Смена пароля' })).toBeVisible();
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { ...editor, source: 'ldap' } }),
  );
  await page.goto('/login');
  await expect(page).toHaveURL(/\/reports$/);
  await expect(page.getByRole('link', { name: 'Пароль' })).toHaveCount(0);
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
  await page.getByRole('button', { name: 'Светлая тема' }).click();
  await expect(current).toHaveValue('черновик');
  expect(profileRequests).toEqual([]);
});

test('@R01 возврат фокуса и клики вне команд сохраняют раздел', async ({ page }) => {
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
      const expand = page.getByRole('button', { name: 'Развернуть меню' });
      if (await expand.isVisible()) await expand.click();
      await page.locator('nav a[href="/' + path + '"]').click();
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
        await page.getByRole('button', { name: 'Выйти', exact: true }).click();
        await page.getByRole('button', { name: 'Отмена', exact: true }).dblclick();
        await expect(page.getByRole('dialog')).toHaveCount(0);
      }
      await expect(page).toHaveURL(new RegExp('/' + path + '$'));
      await page.goBack();
      await expect(json).toHaveAttribute('aria-pressed', 'true');
      if (dirty) await expect(source).toHaveValue('{');
    }
  }
});
