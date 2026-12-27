import { expect, test } from '@playwright/test';
import { accountAction } from './account-menu';
import { contracts } from './contracts';
import { id, session } from './lua-fixture';
import { readerRights } from './report-rights';

const home = '**/api/v1/home';
const empty = { pinned: [], recent: [] };
const report = { report_id: id, title: 'Продажи', pinned: false };
const dashboard = { ...report, title: 'Итоги', node_id: 'north', report_title: report.title };

const me = {
  id,
  login: 'anna',
  display_name: 'Анна',
  email: '',
  role: 'viewer',
  source: 'local',
  permissions: [],
  groups: [],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};

test('@G16 личные закрепления, повторный вход и отзыв доступа', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  await page.route('**/api/v1/auth/logout', (r) => r.fulfill({ status: 204 }));
  await page.route('**/api/v1/auth/login', (r) => r.fulfill({ json: me }));
  let pinned = false;
  let visible = true;
  const unexpected: string[] = [];
  page.on('request', (req) => {
    const path = new URL(req.url()).pathname;
    if (
      path.startsWith('/api/') &&
      ![
        '/api/v1/auth/me',
        '/api/v1/auth/login',
        '/api/v1/auth/logout',
        '/api/v1/home',
        '/api/v1/home/pin',
      ].includes(path)
    )
      unexpected.push(path);
  });
  await page.route(home, (r) => {
    const item = { ...dashboard, pinned };
    return r.fulfill({
      json: visible
        ? {
            pinned: pinned ? [item] : [],
            recent: [item, { ...dashboard, node_id: 'south' }, report],
          }
        : empty,
    });
  });
  await page.route(home + '/pin', (r) => {
    expect(r.request().method()).toBe('PUT');
    expect(r.request().headers()['x-csrf-token']).toBe('csrf');
    expect(r.request().postDataJSON()).toEqual({
      report_id: id,
      node_id: 'north',
      pinned: !pinned,
    });
    pinned = !pinned;
    return r.fulfill({ status: 204 });
  });
  await page.goto('/login');
  await expect(page).toHaveURL('/');
  const pins = page.getByRole('region', { name: 'Закреплённые' });
  const recent = page.getByRole('region', { name: 'Недавние' });
  await expect(recent.getByRole('listitem')).toHaveCount(3);
  await expect(recent.getByRole('link', { name: /north/ })).toHaveAttribute(
    'href',
    '/reports/' + id + '/dashboards/north',
  );
  await expect(recent.locator('a[href="/reports/' + id + '"]')).toContainText('Продажи');
  await recent.getByRole('button', { name: /Закрепить .*north/ }).press('Enter');
  await expect(pins.getByRole('link')).toContainText('north');
  await accountAction(page, 'Выйти');
  await page.getByLabel('Логин', { exact: true }).fill(me.login);
  await page.getByLabel('Пароль', { exact: true }).fill('test-password');
  await page.getByRole('button', { name: 'Войти', exact: true }).click();
  await pins.getByRole('button', { name: /Открепить .*north/ }).click();
  await expect(pins.getByRole('listitem')).toHaveCount(0);
  await recent.getByRole('button', { name: /Закрепить .*north/ }).click();
  await expect(pins.getByRole('listitem')).toHaveCount(1);
  visible = false;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(recent).toContainText('Откройте отчёт');
  await expect(pins).toContainText('Закрепите отчёт');
  await expect(page.getByText(/Итоги|Продажи/)).toHaveCount(0);
  expect(unexpected).toEqual([]);
});

test('@G16 ошибка чтения, повтор и ошибка закрепления', async ({ page }) => {
  await session(page);
  await page.route(home, (r) => r.fulfill({ json: { ...empty, recent: [report] } }));
  await page.route(home, (r) => r.fulfill({ status: 500, json: { error: 'internal' } }), {
    times: 1,
  });
  await page.route(home + '/pin', (r) => r.fulfill({ status: 500, json: { error: 'internal' } }));
  await page.goto('/');
  await expect(page.getByRole('alert')).toBeVisible();
  await page.getByRole('button', { name: /Повторить/ }).click();
  await page.getByRole('button', { name: /Закрепить Продажи/ }).click();
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.getByRole('button', { name: /Открепить/ })).toHaveCount(0);
});

test('@G16 поздний ответ предыдущей учётки не открывает её ссылки', async ({ page }) => {
  await session(page);
  let release!: () => void;
  const delay = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(home, (r) => r.fulfill({ json: empty }));
  await page.route(
    home,
    async (r) => {
      await delay;
      await r.fulfill({ json: { ...empty, recent: [report] } });
    },
    { times: 1 },
  );
  const first = page.waitForRequest(home);
  await page.goto('/');
  const request = await first;
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        ...me,
        id: 'second',
        login: 'second',
        display_name: 'Борис',
        csrf_token: 'next',
      },
    }),
  );
  const next = page.waitForResponse(home);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await next;
  release();
  await request.response();
  await expect(page.getByRole('region', { name: 'Недавние' })).toBeVisible();
  await expect(page.getByText(/Продажи/)).toHaveCount(0);
});

test('@G16 ссылка Prism из рабочих разделов сохраняет черновик', async ({ page }) => {
  await session(page, 'admin');
  await contracts(page);
  await page.route(home, (r) => r.fulfill({ json: { ...empty, recent: [report] } }));
  await page.route('**/api/v1/home/visits', (r) => r.fulfill({ status: 204 }));
  await page.route('**/api/v1/reports/' + id, (r) =>
    r.fulfill({
      json: { ...readerRights, id, title: 'Продажи', name: 'sales', active: true, outputs: [] },
    }),
  );
  await page.route(/\/auth\/(sessions|tokens)|\/users\?/, (r) =>
    r.fulfill({ json: { items: [], total: 0 } }),
  );
  const prism = page.getByRole('link', { name: 'Prism', exact: true });
  for (const path of ['/profile', '/users', '/reports/new']) {
    await page.goto(path);
    if (path === '/reports/new') {
      await page.getByRole('button', { name: 'JSON', exact: true }).click();
      await page.getByLabel('JSON отчёта').fill('{');
    }
    await prism.press('Enter');
    await expect(page).toHaveTitle('Главная — Prism');
    await expect(page.getByRole('link', { name: 'Главная', exact: true })).toHaveAttribute(
      'aria-current',
      'page',
    );
  }
  await page.goBack();
  await expect(page.getByLabel('JSON отчёта')).toHaveValue('{');
  await page.goto('/');
  await page.getByRole('link', { name: /Продажи/ }).click();
  await expect(page).toHaveURL('/reports/' + id);
  await expect(page.locator('header').first()).toContainText('Продажи');
  await prism.click();
  await expect(page).toHaveTitle('Главная — Prism');
});
