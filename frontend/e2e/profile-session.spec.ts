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
const first = createSession('00000000-0000-0000-0000-000000000101', 'Current-browser');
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

test('@F04 профиль и завершение обоих собственных сеансов', async ({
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
    await expect(page.getByRole('link', { name: 'Сменить пароль' })).toHaveAttribute(
      'href',
      '/password',
    );
    await expect(page.getByText('Текущий сеанс', { exact: true })).toHaveCount(1);
    await expect(page.locator('time[datetime="2026-12-11T09:30:00Z"]').first()).toHaveText(
      /11\.12\.2026.*12:30.*GMT\+3/,
    );
    const client = page.getByRole('button', { name: second.user_agent });
    await expect(client).toHaveAttribute('aria-expanded', 'false');
    await client.focus();
    await page.keyboard.press('Enter');
    await expect(client).toHaveAttribute('aria-expanded', 'true');
    const details = page.getByRole('cell').filter({ hasText: 'Клиент' });
    await expect(details.getByText(second.user_agent, { exact: true })).toBeVisible();
    await expect(details.getByText(second.ip!, { exact: true })).toBeVisible();
    await expect(details.locator('time')).toHaveText(/11\.12\.2026.*12:30.*GMT\+3/);
    await page.getByRole('button', { name: 'Светлая тема' }).click();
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
    await expect(other.getByRole('button', { name: 'Войти', exact: true })).toBeVisible();
    await expect(other.getByText(me.email, { exact: true })).toHaveCount(0);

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
  } finally {
    await own.close();
  }
});

test('@F04 подтверждённый отказ завершения не раскрывает владельца', async ({ context, page }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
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
  await expect(page.getByText('revoke-request', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Скопировать код запроса' }).click();
  await expect
    .poll(() => page.evaluate(() => navigator.clipboard.readText()))
    .toBe('revoke-request');
});

test('@F04 ошибка списка сохраняет копируемый код из X-Request-ID', async ({ context, page }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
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
  await expect(page.getByText('list-request', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Скопировать код запроса' }).click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe('list-request');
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
