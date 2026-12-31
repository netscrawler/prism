import { accountAction } from './account-menu';
import { expect, test, type BrowserContext } from '@playwright/test';
import type { Me, SessionInfo } from '../src/shared/api';

const me: Me = {
  id: '00000000-0000-0000-0000-000000000001',
  login: 'profile-editor',
  display_name: 'Редактор отчётов',
  email: 'profile@example.test',
  source: 'local',
  role: 'editor',
  permissions: ['publish_reports'],
  groups: ['Отчётность'],
  telegram_linked: true,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf-profile',
  must_change_password: false,
  report_timezone: 'Europe/Moscow',
};

const createSession = (id: string, userAgent: string): SessionInfo => ({
  id,
  created_at: '2026-12-11T09:30:00Z',
  last_request_at: '2026-12-12T10:00:00Z',
  user_agent: userAgent,
  ip: '192.0.2.1',
  current: false,
});
const first = createSession('00000000-0000-0000-0000-000000000101', 'Firefox/147.0');
const second = {
  ...createSession('00000000-0000-0000-0000-000000000102', 'Other-browser/'.repeat(20)),
  ip: '192.0.2.2',
};
const foreign = createSession('00000000-0000-0000-0000-000000000103', 'Expired-browser');
const mePath = '**/api/v1/auth/me';
const sessionsPath = '**/api/v1/auth/sessions';
const sessionPath = '**/api/v1/auth/sessions/*';
const revoke = 'Завершить сеанс';

test.use({ viewport: { width: 360, height: 800 }, timezoneId: 'Europe/Moscow' });

test.beforeEach(async ({ context }) => {
  await context.route('**/api/v1/auth/tokens', (route) =>
    route.fulfill({ json: { items: [], total: 0 } }),
  );
});

test('@UX03.04 @F04 профиль и завершение обоих собственных сеансов', async ({
  browser,
  context,
  page,
  baseURL,
}) => {
  const active = new Set([first.id, second.id]);
  const own = await browser.newContext({ baseURL });
  await own.route('**/api/v1/auth/tokens', (route) =>
    route.fulfill({ json: { items: [], total: 0 } }),
  );
  const bind = async (client: BrowserContext, current: SessionInfo) => {
    await client.route(mePath, (route) =>
      active.has(current.id)
        ? route.fulfill({ json: me })
        : route.fulfill({ status: 401, json: { error: 'unauthorized' } }),
    );
    await client.route(sessionsPath, (route) =>
      route.fulfill({
        json: {
          total: active.size,
          items: [first, second]
            .filter(({ id }) => active.has(id))
            .map((item) => ({
              ...item,
              current: item.id === current.id,
            })),
        },
      }),
    );
    await client.route(sessionPath, (route) => {
      expect(route.request().method()).toBe('DELETE');
      expect(route.request().headers()['x-csrf-token']).toBe(me.csrf_token);
      const id = new URL(route.request().url()).pathname.split('/').at(-1);
      expect(id && active.delete(id)).toBe(true);
      return route.fulfill({ status: 204 });
    });
  };

  try {
    await bind(context, first);
    await bind(own, second);
    await page.goto('/profile');
    const other = await own.newPage();
    await other.goto('/profile');
    await expect(other.getByText(me.email, { exact: true })).toBeVisible();
    await expect(page.getByText(me.email, { exact: true })).toBeVisible();
    await expect(page.getByText('Публикация отчётов', { exact: true })).toBeVisible();
    await expect(page.getByText('Отчётность', { exact: true })).toBeVisible();
    await expect(page.getByText('Привязан', { exact: true })).toBeVisible();
    await expect(page.getByRole('main').locator('a[href="/password"]')).toHaveCount(0);
    await expect(page.getByText('Текущий сеанс', { exact: true })).toHaveCount(1);
    await expect(page.locator('time[datetime="2026-12-11T09:30:00Z"]').first()).toHaveText(
      /11\.12\.2026.*12:30.*GMT\+3/,
    );
    const client = page.getByRole('button', { name: 'Неизвестный клиент' });
    await expect(client).toHaveAttribute('aria-expanded', 'false');
    await client.focus();
    await page.keyboard.press('Enter');
    await expect(client).toHaveAttribute('aria-expanded', 'true');
    const details = page.getByRole('cell', { name: /^Клиент / });
    await expect(details.getByText(second.user_agent, { exact: true })).toBeVisible();
    await expect(details.getByText(second.ip!, { exact: true })).toBeVisible();
    await expect(details.locator('time')).toHaveText(/11\.12\.2026.*12:30.*GMT\+3/);
    await accountAction(page, 'Светлая');
    await expect(details).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);

    const otherButton = page.getByRole('button', { name: `${revoke}: другой сеанс` });
    const box = await otherButton.boundingBox();
    expect(box?.width).toBeGreaterThanOrEqual(44);
    expect(box?.height).toBeGreaterThanOrEqual(44);
    await otherButton.focus();
    await page.keyboard.press('Enter');
    const confirmation = page.getByRole('dialog');
    await expect(confirmation.getByRole('button', { name: 'Отмена' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(confirmation).toBeHidden();
    await expect(otherButton).toBeFocused();
    expect(active.size).toBe(2);

    await otherButton.click();
    await confirmation.getByRole('button', { name: revoke, exact: true }).click();
    await expect(otherButton).toHaveCount(0);
    await expect(page.getByText('Текущий сеанс', { exact: true })).toBeVisible();
    await other.reload();
    await expect(other.getByText(/Сеанс завершён.*Войдите снова/)).toBeVisible();
    await expect(other.getByRole('button', { name: 'Войти', exact: true })).toBeVisible();
    await expect(other.getByText(me.email, { exact: true })).toHaveCount(0);

    await other.route('**/api/v1/auth/login', (route) => {
      active.add(second.id);
      return route.fulfill({ json: me });
    });
    await other.getByLabel('Логин', { exact: true }).fill(me.login);
    await other.getByLabel('Пароль', { exact: true }).fill('test');
    await other.getByRole('button', { name: 'Войти' }).click();
    await expect(other.getByText(me.email, { exact: true })).toBeVisible();
    await expect(other).toHaveURL('/profile');

    await page.locator('main dialog').evaluate((dialog) => {
      dialog.addEventListener(
        'focusin',
        () => {
          dialog.dataset.initialTitle = dialog.querySelector('h3')?.textContent ?? '';
        },
        { once: true },
      );
    });
    await page.getByRole('button', { name: `${revoke}: текущий сеанс` }).click();
    await expect(confirmation).toHaveAttribute('data-initial-title', 'Завершить текущий сеанс?');
    await confirmation.getByRole('button', { name: revoke, exact: true }).click();
    await expect(page.getByRole('button', { name: 'Войти', exact: true })).toBeVisible();
    await expect(page.getByText(me.email, { exact: true })).toHaveCount(0);
    await expect(page.getByText(/Сеанс завершён/)).toHaveCount(0);
  } finally {
    await own.close();
  }
});

test('@F04 подтверждённый отказ завершения не раскрывает владельца', async ({ page }) => {
  await page.route(mePath, (route) => route.fulfill({ json: { ...me, source: 'ldap' } }));
  await page.route(sessionsPath, (route) =>
    route.fulfill({ json: { total: 1, items: [foreign] } }),
  );
  await page.route(sessionPath, (route) => {
    expect(route.request().url()).toMatch(new RegExp(`${foreign.id}$`));
    return route.fulfill({
      status: 404,
      json: {
        error: 'not_found',
        message: 'another-owner@example.test',
        request_id: 'revoke-request',
      },
    });
  });
  await page.goto('/profile');
  await expect(page.getByText(me.email, { exact: true })).toBeVisible();
  await expect(page.getByText(/корпоративной/)).toBeVisible();
  await expect(page.getByRole('link', { name: 'Сменить пароль' })).toHaveCount(0);
  await page.getByRole('button', { name: `${revoke}: другой сеанс` }).click();
  await page.getByRole('dialog').getByRole('button', { name: revoke, exact: true }).click();
  await expect(page.getByRole('alert')).toHaveText('Объект недоступен.');
  await expect(page.getByText('another-owner@example.test')).toHaveCount(0);
  await expect(page.getByText(me.email, { exact: true })).toBeVisible();
  await expect(page.getByText('revoke-request', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Скопировать код запроса' })).toHaveCount(0);
});

test('@F04 ошибка списка скрывает X-Request-ID', async ({ page }) => {
  await page.route(mePath, (route) => route.fulfill({ json: me }));
  await page.route(sessionsPath, (route) =>
    route.fulfill({
      status: 500,
      json: { error: 'internal_error', message: 'internal response details' },
      headers: { 'X-Request-ID': 'list-request' },
    }),
  );
  await page.goto('/profile');
  await expect(page.getByRole('alert')).toHaveText(
    'Не удалось получить ответ. Проверьте состояние перед повтором.',
  );
  await expect(page.getByText('internal response details')).toHaveCount(0);
  await expect(page.getByText('list-request', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Скопировать код запроса' })).toHaveCount(0);
});

test('@F04 при обрыве связи перепроверяет сеансы и ждёт ручного повтора', async ({ page }) => {
  let attempts = 0;
  let active = true;
  let releaseRefresh!: () => void;
  const refresh = new Promise<void>((resolve) => {
    releaseRefresh = resolve;
  });
  await page.route(mePath, (route) => route.fulfill({ json: me }));
  await page.route(sessionsPath, async (route) => {
    if (attempts === 1) await refresh;
    const items = active ? [second] : [];
    await route.fulfill({ json: { total: items.length, items } });
  });
  await page.route(sessionPath, (route) => {
    if (++attempts === 1) return route.abort('failed');
    active = false;
    return route.fulfill({ status: 204 });
  });
  try {
    await page.goto('/profile');
    const action = page.getByRole('button', { name: `${revoke}: другой сеанс` });
    const submit = page.getByRole('dialog').getByRole('button', { name: revoke, exact: true });
    await action.click();
    await submit.click();
    await expect(page.getByRole('alert')).toHaveText(/Не удалось подтвердить завершение сеанса/);
    await expect(action).toHaveCount(0);
    expect(attempts).toBe(1);
    releaseRefresh();
    await expect(action).toBeVisible();
    await expect(page.getByRole('alert')).toHaveText(/Не удалось подтвердить завершение сеанса/);
    expect(attempts).toBe(1);
    await action.click();
    await submit.click();
    await expect(page.getByText('Активных сеансов нет.')).toBeVisible();
    expect(attempts).toBe(2);
  } finally {
    releaseRefresh();
  }
});

for (const theme of ['dark', 'light']) {
  test(`@A05 № 076 раскрытие устройства сохраняет размеры строки, ${theme}`, async ({ page }) => {
    await page.addInitScript((value) => localStorage.setItem('prism.theme', value), theme);
    await page.route(mePath, (route) => route.fulfill({ json: me }));
    await page.route(sessionsPath, (route) =>
      route.fulfill({ json: { items: [{ ...second, current: true }] } }),
    );
    await page.goto('/profile');
    const table = page.getByRole('table', { name: 'Активные сеансы' });
    const row = table.getByRole('row').filter({ hasText: 'Текущий сеанс' });
    const toggle = row.getByRole('button').first();
    await toggle.focus();
    await page.evaluate(() => document.fonts.ready);
    const geometry = () =>
      row.evaluate((tr) => {
        const activity = tr.closest('table')!.querySelector('th:nth-last-child(2)')!;
        const time = tr.querySelector('td:nth-last-child(2) time')!;
        const end = tr.querySelector('td:last-child button')!;
        const rect = (element: Element) => {
          const { x, y, width, height } = element.getBoundingClientRect();
          return { x, y: y - tr.getBoundingClientRect().y, width, height };
        };
        return { row: rect(tr), activity: rect(activity), time: rect(time), action: rect(end) };
      });
    const before = await geometry();
    expect(before.activity.width).toBeGreaterThan(100);
    expect(before.time.height).toBeLessThan(40);
    await toggle.press('Enter');
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
    expect(await geometry()).toEqual(before);
    const details = table.locator('td[colspan]');
    await expect(details).toHaveAttribute('colspan', '3');
    expect((await details.boundingBox())?.width).toBe(before.row.width);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
    await page.setViewportSize({ width: 768, height: 1024 });
    await expect(details).toHaveAttribute('colspan', '5');
    await page.setViewportSize({ width: 360, height: 800 });
    await expect(details).toHaveAttribute('colspan', '3');
    await toggle.press('Enter');
    await expect(details).toHaveCount(0);
    expect(await geometry()).toEqual(before);
  });
}

test('@A05 № 077 краткие подписи устройств, полный клиент только в подробностях', async ({
  page,
}) => {
  const clients: [string, string][] = [
    ['Mozilla/5.0 (X11; Linux x86_64) Chrome/147.0 Safari/537.36', 'Chrome, Linux'],
    [
      'Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) Version/18.5 Mobile/15E148 Safari/604.1',
      'Safari, iOS',
    ],
    [
      'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:147.0) Gecko/20100101 Firefox/147.0',
      'Firefox, Windows',
    ],
    ['Mozilla/5.0 (Linux; Android 15) Chrome/148.0 Safari/537.36 EdgA/148.0', 'Edge, Android'],
    ['custom', 'Неизвестный клиент'],
    ['', 'Не указан'],
    [second.user_agent, 'Неизвестный клиент'],
  ];
  const items = clients.map(([agent], index) => createSession(String(index), agent));
  await page.route(mePath, (route) => route.fulfill({ json: me }));
  await page.route(sessionsPath, (route) => route.fulfill({ json: { items } }));
  await page.goto('/profile');
  const groups = page.locator('tbody');
  for (const [index, [agent, label]] of clients.entries()) {
    const group = groups.nth(index);
    const toggle = group.getByRole('button').first();
    await expect(toggle).toHaveText(label);
    if (agent) await expect(group).not.toContainText(agent);
    await toggle.press('Enter');
    await expect(group.locator('dd').first()).toHaveText(agent || 'Не указан');
    await toggle.press('Enter');
  }
});
