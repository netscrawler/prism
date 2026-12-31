import { expect, test, type Page } from '@playwright/test';
import type { Me } from '../src/shared/api';

const me: Me = {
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
  csrf_token: 'csrf-profile',
  report_timezone: 'Europe/Moscow',
};
const tokens = '**/api/v1/auth/tokens';
const telegram = '**/api/v1/auth/telegram-link';
const token = {
  id: '00000000-0000-0000-0000-000000000002',
  name: 'Интеграция',
  prefix: 'sbt_1234567',
  created_at: '2026-12-19T10:00:00Z',
  expires_at: '2035-03-19T10:00:00Z',
  last_used_at: null,
};
const secret = token.prefix + 'secret-value-for-test';
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: me }));
  await page.route('**/api/v1/auth/sessions', (route) => route.fulfill({ json: { items: [] } }));
  await page.route(tokens, (route) => route.fulfill({ json: { items: [], total: 0 } }));
});

test('@F05 @UX09.02 разовая выдача и отзыв по ID', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  let active = false;
  await page.route(tokens, (route) => {
    const request = route.request();
    if (request.method() === 'GET') {
      return route.fulfill({ json: { items: active ? [token] : [], total: Number(active) } });
    }
    expect(request.headers()['x-csrf-token']).toBe(me.csrf_token);
    expect(request.postDataJSON()).toEqual({ name: token.name, ttl_days: 90 });
    active = true;
    return route.fulfill({ status: 201, json: { ...token, token: secret } });
  });
  await page.route(tokens + '/' + token.id, (route) => {
    expect(route.request().method()).toBe('DELETE');
    active = false;
    return route.fulfill({ status: 204 });
  });
  await page.goto('/profile/tokens');
  await button(page, 'Создать токен').click();
  await page.getByLabel('Имя токена').fill(token.name);
  await button(page, 'Выпустить').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText(secret);
  await page.context().grantPermissions(['clipboard-write', 'clipboard-read']);
  await button(page, 'Скопировать токен').click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(secret);
  expect(
    await page.evaluate(() =>
      JSON.stringify([location.href, localStorage, sessionStorage, history.state]),
    ),
  ).not.toContain(secret);
  const verified = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await verified;
  await expect(page.getByText('Скопировано.')).toBeVisible();
  await button(page, 'Закрыть').click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText(secret);
  await page.reload();
  await expect(page.getByText(token.prefix, { exact: true })).toBeVisible();
  await expect(page.locator('body')).not.toContainText(secret);
  await button(page, token.name).click();
  await expect(page.locator('td[colspan]')).toHaveAttribute('colspan', '3');
  await page.getByRole('button', { name: /Отозвать токен/ }).click();
  await expect(button(page, 'Отмена')).toBeFocused();
  await button(page, 'Отозвать').click();
  await expect(page.getByText(token.prefix, { exact: true })).toHaveCount(0);
});

test('@F05 замена и истечение кода, проверка и отвязка', async ({ page }) => {
  let linked = false;
  let issued = 0;
  await page.clock.install();
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { ...me, telegram_linked: linked } }),
  );
  await page.route(telegram, async (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe(me.csrf_token);
    if (route.request().method() === 'DELETE') {
      linked = false;
      return route.fulfill({ status: 204 });
    }
    const now = await page.evaluate(() => Date.now());
    return route.fulfill({
      status: 201,
      json: {
        code: 'abcdefghijklmnopqrstu' + ++issued,
        bot_available: true,
        expires_at: new Date(now + 600000).toISOString(),
      },
    });
  });
  await page.goto('/profile');
  await button(page, 'Привязать Telegram').click();
  await expect(page.getByText('/link abcdefghijklmnopqrstu1')).toBeVisible();
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }));
  await button(page, 'Скопировать команду').click();
  await expect(page.getByText(/вручную/)).toBeVisible();
  await button(page, 'Новый код').click();
  await expect(page.getByText('/link abcdefghijklmnopqrstu2')).toBeVisible();
  await expect(page.getByText('/link abcdefghijklmnopqrstu1')).toHaveCount(0);
  await page.clock.fastForward(601000);
  await expect(page.getByText('/link abcdefghijklmnopqrstu2')).toHaveCount(0);
  await expect(page.getByText(/Срок действия кода истёк/)).toBeVisible();
  await button(page, 'Проверить привязку').click();
  await expect(page.getByText(/Ещё не привязано/)).toBeVisible();
  await expect(page.getByText(/после отправки команды/)).toHaveCount(0);
  await button(page, 'Новый код').click();
  linked = true;
  await button(page, 'Проверить привязку').click();
  await expect(page.getByText('Привязка найдена.')).toBeVisible();
  await expect(page.getByText(/Осталось|^\/link /)).toHaveCount(0);
  expect(issued).toBe(3);
  await button(page, 'Отвязать Telegram').click();
  await expect(page.getByRole('dialog')).toContainText(/достав/);
  await expect(button(page, 'Отмена')).toBeFocused();
  await button(page, 'Отвязать').click();
  await expect(page.getByText('Telegram отвязан.')).toBeVisible();
  await expect(button(page, 'Привязать Telegram')).toBeVisible();
});

test('@F05 @UX09.02 потеря ответа не повторяет выпуск даже при ошибке сверки', async ({ page }) => {
  let posts = 0;
  let reads = 0;
  await page.route(tokens, (route) => {
    if (route.request().method() === 'POST') {
      posts++;
      return route.abort();
    }
    if (posts && !reads++) return route.fulfill({ status: 500, json: { error: 'internal' } });
    return route.fulfill({ json: { items: posts ? [token] : [], total: posts } });
  });
  await page.goto('/profile/tokens');
  await button(page, 'Создать токен').click();
  await page.getByLabel('Имя токена').fill(token.name);
  await button(page, 'Выпустить').dblclick();
  await expect(page.getByText(/отозвать|отзовите/i).first()).toBeVisible();
  await button(page, 'Обновить список токенов').click();
  await expect(page.getByText(token.prefix, { exact: true })).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: token.prefix })).toContainText(
    'Сверьте выпуск',
  );
  expect(posts).toBe(1);
});

test('@F05 @A05 № 158 проверка полей, лимит и серверная ошибка сохраняют ввод', async ({
  page,
}) => {
  let posts = 0;
  await page.route(tokens, (route) => {
    if (route.request().method() === 'GET') return route.fallback();
    return ++posts === 1
      ? route.fulfill({
          status: 422,
          json: { error: 'validation_failed', fields: [{ field: 'name', code: 'length' }] },
        })
      : route.fulfill({ status: 409, json: { error: 'credential_limit' } });
  });
  await page.goto('/profile/tokens');
  await button(page, 'Создать токен').click();
  const name = page.getByLabel('Имя токена');
  const days = page.getByLabel('Срок действия, дней');
  const summary = page.getByRole('dialog').getByRole('alert');
  await expect(name).toHaveAccessibleDescription(/Обязательно.*1–100/);
  await expect(days).toHaveAccessibleDescription(/1–365/);
  await expect(days).toHaveValue('90');
  await days.fill('-1');
  await button(page, 'Выпустить').click();
  await expect(summary.getByRole('button')).toHaveCount(2);
  await summary.getByText('Имя токена').click();
  await name.pressSequentially('Demo');
  await expect(name).toBeFocused();
  await expect(name).toHaveValue('Demo');
  await expect(name).toHaveAttribute('aria-invalid', 'false');
  await expect(days).toHaveAttribute('aria-invalid', 'true');
  await expect(summary.getByRole('button')).toHaveCount(1);
  await days.fill('365');
  await expect(days).toHaveAttribute('aria-invalid', 'false');
  await expect(summary).toHaveCount(0);
  for (const value of ['0', '1.5', '366']) {
    await days.fill(value);
    await button(page, 'Выпустить').click();
    await expect(days).toHaveAttribute('aria-invalid', 'true');
  }
  expect(posts).toBe(0);
  await days.fill('1');
  await button(page, 'Выпустить').click();
  await expect(name).toHaveAttribute('aria-invalid', 'true');
  await expect(name).toHaveValue('Demo');
  await days.fill('2');
  await expect(name).toHaveAttribute('aria-invalid', 'true');
  await name.fill('Работа');
  await expect(summary).toHaveCount(0);
  await days.fill('365');
  await button(page, 'Выпустить').click();
  await expect(page.getByText(/20 действующих токенов/)).toBeVisible();
  expect(posts).toBe(2);
});

test('@F05 Telegram при обрыве, лимите и конфликте привязки', async ({ page }) => {
  let issued = 0;
  await page.clock.install();
  await page.route(telegram, (route) => {
    switch (++issued) {
      case 1:
        return route.fulfill({
          status: 201,
          json: {
            code: 'abcdefghijklmnopqrstuv',
            bot_available: true,
            expires_at: new Date(Date.now() + 600000).toISOString(),
          },
        });
      case 2:
        return route.abort();
      case 3:
        return route.fulfill({
          status: 429,
          headers: { 'Retry-After': '60' },
          json: { error: 'rate_limited' },
        });
      default:
        return route.fulfill({ status: 409, json: { error: 'telegram_already_linked' } });
    }
  });
  await page.goto('/profile');
  await button(page, 'Привязать Telegram').click();
  await expect(page.getByText('/link abcdefghijklmnopqrstuv')).toBeVisible();
  const renew = page.getByRole('button', { name: /^(Новый код|Привязать Telegram)$/ });
  await renew.click();
  await expect(page.getByText(/Не удалось подтвердить выдачу/)).toBeVisible();
  await expect(page.getByText('/link abcdefghijklmnopqrstuv')).toHaveCount(0);
  await renew.click();
  await expect(page.getByText(/5 кодов в час/)).toBeVisible();
  await expect(renew).toBeDisabled();
  await page.clock.fastForward(61000);
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { ...me, telegram_linked: true } }),
  );
  await renew.click();
  await button(page, 'Отвязать Telegram').click();
  await page.keyboard.press('Escape');
  await expect(button(page, 'Отвязать Telegram')).toBeFocused();
  expect(issued).toBe(4);
});

for (const kind of ['токен', 'код']) {
  test(`@F05 выдача скрыта до сверки и очищается при смене сессии — ${kind}`, async ({ page }) => {
    const isCode = kind === 'код';
    const code = 'abcdefghijklmnopqrstuv';
    await page.route(telegram, (route) =>
      route.fulfill({
        status: 201,
        json: {
          code,
          bot_available: true,
          expires_at: new Date(Date.now() + 600000).toISOString(),
        },
      }),
    );
    await page.route(tokens, (route) =>
      route.request().method() === 'GET'
        ? route.fallback()
        : route.fulfill({ status: 201, json: { ...token, token: secret } }),
    );
    await page.goto(isCode ? '/profile' : '/profile/tokens');
    if (isCode) {
      await button(page, 'Привязать Telegram').click();
      await expect(page.getByText('/link ' + code)).toBeVisible();
    } else {
      await button(page, 'Создать токен').click();
      await page.getByLabel('Имя токена').fill(token.name);
      await button(page, 'Выпустить').click();
      await expect(page.getByRole('dialog')).toContainText(secret);
    }
    const value = isCode ? code : secret;
    for (const csrf of [me.csrf_token, 'changed']) {
      let release!: () => void;
      const wait = new Promise<void>((resolve) => {
        release = resolve;
      });
      await page.route('**/api/v1/auth/me', async (route) => {
        await wait;
        await route.fulfill({ json: { ...me, csrf_token: csrf } });
      });
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await expect(page.getByText(/Проверяем сессию/)).toBeVisible();
      await expect(page.locator('body')).not.toContainText(value);
      release();
      await expect(page.getByRole('main').getByRole('link', { name: 'Основное' })).toBeVisible();
      if (csrf === me.csrf_token) {
        await expect(page.locator('body')).toContainText(value);
      } else {
        await expect(page.locator('body')).not.toContainText(value);
      }
    }
  });
}

test('@F05 ручной повтор убирает отказ, повреждённый код скрыт, ошибка me не выдаёт ID', async ({
  page,
}) => {
  let tries = 0;
  await page.route(telegram, (route) =>
    ++tries === 1
      ? route.fulfill({ status: 403, json: { error: 'csrf_failed' } })
      : route.fulfill({
          status: 201,
          json: { bot_available: true, code: 'short', expires_at: '2035-01-01T10:00:00Z' },
        }),
  );
  await page.goto('/profile');
  await button(page, 'Привязать Telegram').click();
  await expect(page.getByText(/Обновите профиль/)).toBeVisible();
  await button(page, 'Привязать Telegram').click();
  await expect(page.getByText(/Обновите профиль/)).toHaveCount(0);
  await expect(page.getByText(/Не удалось подтвердить выдачу/)).toBeVisible();
  await expect(page.getByText('/link short')).toHaveCount(0);
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ status: 500, json: { request_id: 'check-123' } }),
  );
  await button(page, 'Проверить привязку').click();
  await expect(page.getByText(/Не удалось проверить привязку/)).toBeVisible();
  await expect(page.getByText('check-123')).toHaveCount(0);
});

for (const outcome of [404, 'offline'] as const) {
  test(`@F05 одноимённые токены, отмена и сверка отзыва при ${outcome}`, async ({ page }) => {
    const other = { ...token, id: '00000000-0000-0000-0000-000000000003', prefix: 'api_12345678' };
    let removed = false;
    await page.route(tokens, (route) => {
      const items = removed ? [other] : [other, token];
      return route.fulfill({ json: { items, total: items.length } });
    });
    await page.route(tokens + '/' + token.id, (route) => {
      removed = true;
      return outcome === 'offline'
        ? route.abort()
        : route.fulfill({ status: outcome, json: { error: 'not_found' } });
    });
    await page.goto('/profile/tokens');
    const row = page.getByRole('row').filter({ hasText: token.prefix });
    await expect(row).toContainText('Не использовался');
    await expect(row).toContainText(/GMT|UTC/);
    const revoke = row.getByRole('button', { name: /Отозвать токен/ });
    await revoke.click();
    await expect(page.getByRole('dialog')).toContainText(token.prefix);
    await button(page, 'Отмена').click();
    await expect(revoke).toBeFocused();
    expect(removed).toBe(false);
    await revoke.click();
    await button(page, 'Отозвать').click();
    await expect(page.getByRole('alert')).toHaveText(
      outcome === 404 ? /недоступен/ : /подтвердить отзыв/,
    );
    await expect(row).toHaveCount(0);
    await expect(page.getByText(other.prefix, { exact: true })).toBeVisible();
  });
}

test('@F05 после обрыва отвязки перечитывает me', async ({ page }) => {
  let linked = true;
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { ...me, telegram_linked: linked } }),
  );
  await page.route(telegram, (route) => {
    linked = false;
    return route.abort();
  });
  await page.goto('/profile');
  await button(page, 'Отвязать Telegram').click();
  await button(page, 'Отвязать').click();
  await expect(page.getByText(/Не удалось подтвердить отвязку/)).toBeVisible();
  await expect(button(page, 'Привязать Telegram')).toBeVisible();
});

for (const kind of ['токен', 'код']) {
  test(`@F05 проверка сессии прервала выпуск — ${kind}`, async ({ page }) => {
    const code = 'abcdefghijklmnopqrstuv';
    await page.route(telegram, (route) =>
      route.fulfill({
        status: 201,
        json: {
          code,
          bot_available: true,
          expires_at: new Date(Date.now() + 600000).toISOString(),
        },
      }),
    );
    await page.goto(kind === 'код' ? '/profile' : '/profile/tokens');
    const endpoint = kind === 'код' ? telegram : tokens;
    if (kind === 'код') {
      await button(page, 'Привязать Telegram').click();
      await expect(page.getByText('/link ' + code)).toBeVisible();
    } else {
      await button(page, 'Создать токен').click();
      await page.getByLabel('Имя токена').fill(token.name);
    }
    const started = page.waitForRequest(
      (request) => request.method() === 'POST' && request.url().endsWith(endpoint.slice(2)),
    );
    await page.route(endpoint, (route) => {
      if (route.request().method() === 'GET') return route.fallback();
    });
    await button(page, kind === 'код' ? 'Новый код' : 'Выпустить').click();
    await started;
    await page.evaluate(() => window.dispatchEvent(new Event('focus')));
    await expect(page.getByRole('alert')).toContainText(
      kind === 'код' ? /подтвердить выдачу/ : /отзовите/,
    );
    await expect(page.getByText('/link ' + code)).toHaveCount(0);
  });
}

const support = { id: me.id, name: 'Поддержка', description: 'Сводки обращений' };
const analytics = { id: token.id, name: 'Аналитика', description: '' };

test('@R08 доступ занимает всю ширину, сведения своих групп открываются мышью и клавиатурой', async ({
  page,
}) => {
  const requests: string[] = [];
  page.on('request', (request) => {
    if (request.url().includes('/api/v1/groups')) requests.push(request.url());
  });
  const account = {
    ...me,
    role: 'editor',
    permissions: ['publish_reports'],
    groups: [support.name, analytics.name],
    group_details: [support, analytics],
  };
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: account }));
  await page.goto('/profile');
  const access = page
    .locator('section')
    .filter({ has: page.getByRole('heading', { name: 'Доступ', exact: true }) });
  await expect(access).toContainText('Редактор');
  await expect(access).toContainText('Публикация отчётов');
  expect(await access.evaluate((el) => el.clientWidth)).toBe(
    await page
      .locator('header')
      .filter({ has: page.getByRole('heading', { name: /Профиль/ }) })
      .evaluate((el) => el.clientWidth),
  );
  const first = button(page, support.name);
  const second = button(page, analytics.name);
  await first.hover();
  await expect(first).toHaveAccessibleDescription(support.description);
  await expect(access).toContainText(support.description);
  await second.hover();
  await expect(access).not.toContainText(support.description);
  await expect(second).toHaveAccessibleDescription('Нет описания');
  await first.focus();
  await expect(first).toHaveAccessibleDescription(support.description);
  await page.keyboard.press('Tab');
  await expect(second).toBeFocused();
  await expect(second).toHaveAccessibleDescription('Нет описания');
  await page.keyboard.press('Escape');
  await expect(second).toBeFocused();
  await page.getByText('Роль', { exact: true }).hover();
  await expect(access).not.toContainText('Нет описания');
  await page.keyboard.press('Enter');
  await expect(access).toContainText('Нет описания');
  expect(requests).toEqual([]);
});

test('@R08 пустой профиль и прежний ответ с именами групп', async ({ page }) => {
  await page.goto('/profile');
  await expect(page.getByText('Нет групп')).toBeVisible();
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({ json: { ...me, groups: [support.name] } }),
  );
  await page.reload();
  await expect(page.getByText(support.name)).toBeVisible();
  await expect(page.getByText('Нет групп')).toHaveCount(0);
});

test.describe('Профиль на телефоне', () => {
  test.use({ hasTouch: true, viewport: { width: 360, height: 800 } });
  test('@R08 касание раскрывает свою группу, текст переносится, касание вне плашки закрывает', async ({
    page,
  }) => {
    const group = { ...support, name: 'Я'.repeat(128), description: 'д'.repeat(240) };
    await page.route('**/api/v1/auth/me', (r) =>
      r.fulfill({ json: { ...me, groups: [group.name], group_details: [group] } }),
    );
    await page.goto('/profile');
    const chip = button(page, group.name);
    await chip.tap();
    await expect(page.getByText(group.description)).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
    await page.getByText('Роль', { exact: true }).tap();
    await expect(page.getByText(group.description)).toHaveCount(0);
  });
});

test('@R10 Telegram занимает отдельную строку между доступом и сеансами', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { ...me, email: 'a'.repeat(65) + '@example.org' } }),
  );
  await page.goto('/profile');
  const accounts = page.getByRole('region', { name: 'Привязанные аккаунты' });
  await expect(accounts).toBeVisible();
  await expect(accounts.getByRole('button', { name: 'Привязать Telegram' })).toBeVisible();
  await expect(accounts).toContainText('Не привязан');
  const facts = page.locator('dl').first();
  await expect(facts).not.toContainText('Telegram');
  expect(await accounts.evaluate((node) => node.clientWidth)).toBe(
    await facts.evaluate((node) => node.clientWidth),
  );
  for (const [label, value] of [
    [facts.locator('dt').first(), facts.locator('dd').first()],
    [accounts.getByText('Telegram', { exact: true }), accounts.getByText('Не привязан')],
  ] as const) {
    const top = await label.evaluate((node) => node.getBoundingClientRect().top);
    expect(await value.evaluate((node) => node.getBoundingClientRect().top)).toBeCloseTo(top, 0);
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
});

for (const clipboard of [true, false]) {
  for (const popup of [true, false]) {
    test(`@R10 одна выдача, буфер ${clipboard}, окно ${popup}`, async ({ page, context }) => {
      const code = 'abcdefghijklmnopqrstuv';
      const chat = 'https://t.me/Prism_test_bot';
      let posts = 0;
      const urls: string[] = [];
      await context.route('https://t.me/**', (route) => {
        urls.push(route.request().url());
        return route.fulfill({ body: 'Чат' });
      });
      await page.route(telegram, (route) => {
        expect(route.request().method()).toBe('POST');
        posts++;
        return route.fulfill({
          status: 201,
          json: {
            code,
            bot_username: 'Prism_test_bot',
            bot_available: true,
            expires_at: new Date(Date.now() + 600000).toISOString(),
          },
        });
      });
      await page.goto('/profile');
      await page.evaluate(
        ({ clipboard, popup }) => {
          if (!popup) window.open = () => null;
          Object.defineProperty(navigator, 'clipboard', {
            value: {
              writeText: async (value: string) => {
                if (!clipboard) throw new Error('denied');
                document.body.dataset.copied = value;
              },
            },
          });
        },
        { clipboard, popup },
      );
      await button(page, 'Привязать Telegram').dblclick();
      const link = page.getByRole('link', { name: 'Открыть чат' });
      await expect(link).toHaveAttribute('href', chat);
      await expect(page.getByText('/link ' + code)).toBeVisible();
      if (clipboard)
        await expect(page.locator('body')).toHaveAttribute('data-copied', '/link ' + code);
      else await expect(page.getByText(/вручную/)).toBeVisible();
      if (!popup) await link.click();
      await expect.poll(() => urls).toEqual([chat]);
      expect(posts).toBe(1);
      expect(
        await page.evaluate(() =>
          JSON.stringify([location.href, history.state, localStorage, sessionStorage]),
        ),
      ).not.toContain(code);
    });
  }
}

test('@R10 некорректное имя бота не создаёт ссылку', async ({ page }) => {
  await page.route(telegram, (route) =>
    route.fulfill({
      status: 201,
      json: {
        code: 'abcdefghijklmnopqrstuv',
        bot_username: 'bot?start=bad',
        bot_available: true,
        expires_at: new Date(Date.now() + 600000).toISOString(),
      },
    }),
  );
  await page.goto('/profile');
  await button(page, 'Привязать Telegram').press('Enter');
  await expect(button(page, 'Скопировать команду')).toBeVisible();
  await expect(page.getByText(/Имя бота неизвестно/)).toBeVisible();
  await expect(page.getByText('Ожидаем привязку')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Открыть чат' })).toHaveCount(0);
});

test('@A05 № 006 профиль не запрашивает токены, уход с вкладки уничтожает выдачу', async ({
  page,
}) => {
  let reads = 0;
  await page.route(tokens, (route) => {
    if (route.request().method() === 'POST')
      return route.fulfill({ status: 201, json: { ...token, token: secret } });
    reads++;
    return route.fallback();
  });
  await page.goto('/profile');
  await expect(page.getByRole('heading', { name: 'Активные сеансы' })).toBeVisible();
  await expect(button(page, 'Создать токен')).toHaveCount(0);
  expect(reads).toBe(0);
  await page.setViewportSize({ width: 360, height: 800 });
  const tabs = page.getByRole('navigation', { name: 'Разделы профиля' }).getByRole('link');
  await expect(tabs).toHaveCount(2);
  for (const tab of await tabs.all())
    expect((await tab.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await page.getByRole('link', { name: 'Токены доступа' }).click();
  await button(page, 'Создать токен').click();
  await page.getByLabel('Имя токена').fill(token.name);
  await button(page, 'Выпустить').click();
  await expect(page.getByRole('dialog')).toContainText(secret);
  await page.goBack();
  await expect(page.getByRole('heading', { name: 'Активные сеансы' })).toBeVisible();
  await page.goForward();
  await expect(button(page, 'Создать токен')).toBeVisible();
  await expect(page.locator('body')).not.toContainText(secret);
});

test('@A06 № 062 отключённый бот не получает команду даже при наличии имени', async ({ page }) => {
  await page.route(telegram, (route) =>
    route.fulfill({
      status: 201,
      json: {
        bot_available: false,
        bot_username: 'Old_bot',
        code: 'abcdefghijklmnopqrstuv',
        expires_at: new Date(Date.now() + 600000).toISOString(),
      },
    }),
  );
  await page.goto('/profile');
  await page.evaluate(() => {
    window.open = () => {
      document.body.dataset.opened = 'yes';
      return null;
    };
    Object.defineProperty(navigator, 'clipboard', {
      value: {
        writeText: async () => {
          document.body.dataset.copied = 'yes';
        },
      },
    });
  });
  await button(page, 'Привязать Telegram').click();
  await expect(page.getByText(/Бот Telegram недоступен/)).toBeVisible();
  await expect(page.getByText(/Открыть чат|^\/link |отправьте команду/i)).toHaveCount(0);
  await expect(page.locator('body[data-opened], body[data-copied]')).toHaveCount(0);
});

test('@A06 № 078 проверка после ошибки и закрытия не выпускает новый код', async ({ page }) => {
  let posts = 0;
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(telegram, async (route) => {
    posts++;
    await wait;
    await route.fulfill({
      status: 201,
      json: {
        bot_available: true,
        code: 'abcdefghijklmnopqrstuv',
        expires_at: new Date(Date.now() + 600000).toISOString(),
      },
    });
  });
  await page.goto('/profile');
  const issue = button(page, 'Привязать Telegram');
  const check = button(page, 'Проверить привязку');
  await expect(issue).toBeVisible();
  await expect(page.getByText(/Код действует|Telegram ID/)).toHaveCount(0);
  await issue.click();
  await expect(issue).toBeDisabled();
  await expect(check).toBeDisabled();
  await expect(page.getByText(/Код действует/)).toHaveCount(0);
  release();
  await expect(page.getByText(/Имя бота неизвестно/)).toBeVisible();
  await expect(page.getByText('Ожидаем привязку')).toBeVisible();
  await expect(page.getByText(/Код действует 10 минут/)).toBeVisible();
  await page.route('**/api/v1/auth/me', (route) => route.abort(), { times: 1 });
  await check.click();
  await expect(page.getByText(/Не удалось проверить привязку/)).toBeVisible();
  await check.click();
  await expect(page.getByText(/Ещё не привязано/)).toBeVisible();
  await expect(page.getByText(/^\/link /)).toBeVisible();
  await button(page, 'Закрыть команду').press('Enter');
  await expect(page.getByText(/Осталось|^\/link |Код действует/)).toHaveCount(0);
  await page.route('**/api/v1/auth/me', (route) => route.abort(), { times: 1 });
  await check.click();
  await expect(page.getByText(/Не удалось проверить привязку/)).toBeVisible();
  await expect(page.getByText('Статус неизвестен')).toBeVisible();
  await expect(page.getByText('Не привязан', { exact: true })).toHaveCount(0);
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({ json: { ...me, telegram_linked: true } }),
  );
  await check.click();
  await expect(page.getByText('Привязка найдена.')).toBeVisible();
  expect(posts).toBe(1);
});

for (const [role, label, rights] of [
  ['viewer', 'Зритель', 'Дополнительных полномочий нет'],
  ['editor', 'Редактор', 'Публикация отчётов'],
  ['admin', 'Администратор', 'Полный доступ'],
] as const) {
  test(`@UX09.02 права до выпуска — ${role}`, async ({ page }) => {
    const permissions = role === 'editor' ? ['publish_reports'] : [];
    await page.route('**/api/v1/auth/me', (route) =>
      route.fulfill({ json: { ...me, login: 'user42', role, permissions } }),
    );
    await page.goto('/profile/tokens');
    await button(page, 'Создать токен').click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('spinbutton').fill('7');
    for (const text of [
      'user42',
      label,
      rights,
      'групп',
      'объект',
      'парол',
      'Telegram',
      'сеанс',
      'отозвать',
      'один раз',
    ]) {
      await expect(dialog).toContainText(text);
    }
    await expect(dialog.getByRole('spinbutton')).toHaveValue('7');
  });
}

for (const outcome of ['вручную', 'отзыв', 'обрыв']) {
  test(`@UX09.02 закрытие без копирования — ${outcome}`, async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    await page.addInitScript(() =>
      Object.defineProperty(navigator, 'clipboard', { value: undefined }),
    );
    const other = { ...token, id: me.id, prefix: 'api_12345678' };
    let posts = 0;
    let deletes = 0;
    let release!: () => void;
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(tokens, async (route) => {
      if (route.request().method() === 'POST') {
        posts++;
        return route.fulfill({ status: 201, json: { ...token, token: secret } });
      }
      if (!posts && outcome === 'отзыв')
        return route.fulfill({ status: 500, json: { error: 'internal' } });
      const items = posts && (!deletes || outcome === 'обрыв') ? [other, token] : [other];
      if (posts && !deletes) await pending;
      return route.fulfill({ json: { items, total: items.length } });
    });
    await page.route(tokens + '/' + token.id, (route) => {
      expect(route.request().method()).toBe('DELETE');
      deletes++;
      return outcome === 'обрыв' ? route.abort() : route.fulfill({ status: 204 });
    });
    await page.goto('/profile/tokens');
    await button(page, 'Создать токен').click();
    await page.getByLabel('Имя токена').fill(token.name);
    await button(page, 'Выпустить').click();
    await button(page, 'Скопировать токен').click();
    await expect(page.getByText(/Выделите и скопируйте/)).toBeVisible();
    if (outcome === 'вручную') await page.keyboard.press('Escape');
    else await button(page, 'Закрыть').click();
    const back = button(page, 'Вернуться к значению');
    await expect(back).toBeFocused();
    if (outcome === 'вручную') await page.keyboard.press('Escape');
    else await back.click();
    await expect(page.getByRole('dialog')).toContainText(secret);
    await button(page, 'Закрыть').click();
    await expect(page.getByRole('dialog').filter({ has: back })).toContainText(token.prefix);
    if (outcome === 'вручную') {
      await button(page, 'Я сохранил вручную').click();
      await expect(
        page.getByRole('heading', { name: 'Токены доступа', exact: true }).last(),
      ).toBeFocused();
      release();
      await expect(page.getByText(token.prefix, { exact: true })).toBeVisible();
    } else {
      await button(page, 'Отозвать токен').click();
      await expect(
        page.getByText(outcome === 'обрыв' ? /Не удалось подтвердить отзыв/ : 'Токен отозван.'),
      ).toBeVisible();
      release();
      if (outcome === 'обрыв') {
        const marked = page.getByRole('row').filter({ hasText: 'Сверьте отзыв' });
        await expect(marked).toContainText(token.prefix);
      }
    }
    await expect(page.getByText(other.prefix, { exact: true })).toBeVisible();
    await expect(page.locator('body')).not.toContainText(secret);
    expect(posts).toBe(1);
    if (outcome === 'отзыв')
      await expect(page.getByText(token.prefix, { exact: true })).toHaveCount(0);
    expect(deletes).toBe(outcome === 'вручную' ? 0 : 1);
  });
}
