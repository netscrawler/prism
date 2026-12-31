import { ownerRights, readerRights } from './report-rights';
import { colors, expectIndicator } from './indicator';
import { accountLink, avatar } from './account-menu';
import { readFileSync } from 'node:fs';
import { test, expect } from '@playwright/test';

const me = {
  id: 'viewer',
  login: 'anna',
  display_name: 'Анна Волкова',
  email: '',
  role: 'viewer',
  source: 'local',
  permissions: [],
  groups: ['Север'],
  group_details: [{ id: '00000000-0000-0000-0000-000000000001', name: 'Север', description: '' }],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};
const items = Array.from({ length: 90 }, (_, i) => ({
  id: String(i + 1),
  revision: 1,
  period_presets: ['today'],
  name: 'sales_' + (i + 1),
  title: 'Продажи ' + (i + 1),
  active: true,
  ...readerRights,
  uses_period: true,
}));
const outputs = ['pdf', 'z', 'a'].map((node_id) => ({
  node_id,
  title: 'Сводка',
  formats: [node_id === 'pdf' ? 'pdf' : 'html'],
  dashboard: node_id !== 'pdf',
}));
const ready = {
  status: 'ready',
  revision: 1,
  no_data: true,
  generated_at: '2026-12-27T03:00:00Z',
  cached: false,
};
test.beforeEach(async ({ page }) => {
  await page.route('**/outputs/*/view', (r) => r.fulfill({ json: ready }));
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
});

test('@UX02.04 единственный выход не повторяет длинный заголовок и не вытесняет команды', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 800 });
  const parameters = Array.from({ length: 5 }, (_, i) => ({
    name: 'field' + i,
    title: 'Поле ' + i,
    type: 'string',
    default: 'Москва',
  }));
  const title = 'Продажи по регионам за период ' + 'Север'.repeat(10);
  await page.route('**/api/v1/reports/1', (r) =>
    r.fulfill({ json: { ...items[0], title, parameters, outputs: [{ ...outputs[1], title }] } }),
  );
  await page.goto('/reports/1');
  const main = page.getByRole('main');
  const heading = main.getByRole('heading', { name: title });
  await expect(heading).toBeVisible();
  await expect(main.getByRole('navigation', { name: 'Выходы отчёта' })).toHaveCount(0);
  await expect(main.getByText(title, { exact: true })).toHaveCount(1);
  await expect(main.getByLabel('Период', { exact: true })).toBeVisible();
  for (const name of ['Скачать', 'Отправить себе'])
    await expect(main.getByRole('button', { name, exact: true })).toBeInViewport({ ratio: 1 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  await main.getByRole('button', { name: 'Скачать', exact: true }).press('Tab');
  await expect(main.getByRole('button', { name: 'Отправить себе' })).toBeFocused();
  const name = main.getByText('sales_1', { exact: true });
  await expect(name).toBeHidden();
  await main.getByText('Об отчёте').click();
  await expect(name).toBeVisible();
});

test('@UX02.01 быстрый поиск по отчётам сохраняет запрос и не мешает вводу', async ({ page }) => {
  await page.route('**/api/v1/reports**', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports');
  const search = page.getByRole('searchbox');
  await expect(search).toBeVisible();
  await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: 'К содержимому' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('main')).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(search).toBeFocused();
  await avatar(page).press('Alt+s');
  await expect(search).toBeFocused();
  await expect(search).toHaveAccessibleName('Поиск по отчётам');
  await expect(search).toHaveAttribute('aria-keyshortcuts', 'Alt+S');
  await expect(page.getByText('Alt+S')).toBeVisible();
  await search.fill('Продажи');
  const group = page.getByLabel('Группы', { exact: true });
  await group.press('Alt+s');
  await expect(group).toBeFocused();
  await page.getByRole('button', { name: 'Сбросить' }).press('Alt+s');
  await expect(search).toBeFocused();
  await expect(search).toHaveValue('Продажи');
});

test('@G05 № 009 @F07 @R04 поиск, сброс, возврат к строке и выбор HTML', async ({ page }) => {
  const reads: string[] = [];
  await page.route('**/api/v1/reports**', (r) => {
    const url = new URL(r.request().url());
    if (url.pathname.endsWith('/view')) return r.fallback();
    expect(r.request().method()).toBe('GET');
    if (url.pathname === '/api/v1/reports/85') {
      reads.push(url.pathname);
      return r.fulfill({ json: { ...items[84], outputs } });
    }
    const q = url.searchParams;
    expect(q.get('limit')).toBe('50');
    const offset = Number(q.get('offset'));
    const rows = items.filter((row) => row.title.includes(q.get('q') ?? ''));
    return r.fulfill({ json: { items: rows.slice(offset, offset + 50), total: rows.length } });
  });
  await page.goto('/reports');
  const search = page.getByRole('searchbox');
  await expect(search).toBeVisible();
  const next = page.getByRole('button', { name: 'Далее' });
  await next.click();
  const link = page.getByRole('link', { name: /Продажи 85/ });
  await expect(link).toBeVisible();
  await search.fill('нет совпадений');
  await expect(page.getByText(/Ничего не найдено/)).toBeVisible();
  await page.getByRole('button', { name: 'Сбросить' }).click();
  await expect(page.getByRole('link', { name: /Продажи 10/ })).toBeVisible();
  await search.fill('Продажи');
  await page.waitForResponse((r) => new URL(r.url()).searchParams.get('q') === 'Продажи');
  await next.click();
  await link.focus();
  const y = await page.evaluate(() => scrollY);
  expect(y).toBeGreaterThan(0);
  expect(reads).toEqual([]);
  await link.press('Enter');
  await expect(page).toHaveURL('/reports/85');
  await expect(
    page.locator('main [aria-label="Выходы отчёта"] [aria-current="page"]'),
  ).toContainText('z');
  await expect(page.locator('header').first()).toContainText('Продажи 85');
  await page.goBack();
  await expect(link).toBeFocused();
  await expect(search).toHaveValue('Продажи');
  await expect.poll(() => page.evaluate(() => scrollY)).toBe(y);
  expect(page.url()).toMatch(/\/reports$/);
  await page.goForward();
  await expect(
    page.locator('main [aria-label="Выходы отчёта"] [aria-current="page"]'),
  ).toContainText('z');
  expect(reads).toHaveLength(2);
  await page.route(/\/auth\/(sessions|tokens)/, (r) =>
    r.fulfill({ json: { items: [], total: 0 } }),
  );
  await page.getByRole('link', { name: /Сводка pdf/ }).click();
  await page.getByRole('button', { name: 'Отправить себе' }).click();
  await page.getByRole('link', { name: 'Привязать Telegram в профиле' }).click();
  await page.getByRole('link', { name: 'Вернуться к отчёту' }).click();
  await expect(page.getByRole('button', { name: 'Редактировать' })).toHaveCount(0);
  await page.getByRole('link', { name: 'К каталогу' }).click();
  await expect(link).toBeFocused();
  await expect(search).toHaveValue('Продажи');
  await expect.poll(() => page.evaluate(() => scrollY)).toBe(y);
});

test('@C09 № 068 @G07 № 067 свёрнутый отбор и возврат из выключенного отчёта', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  const rows = items.slice(0, 8).map(({ id, name, title }) => ({
    id,
    name,
    title,
    active: id !== '1',
    archived: false,
    all: true,
    groups: [],
    ...ownerRights,
    updated_at: '2026-12-01T10:00:00Z',
  }));
  await page.route('**/api/v1/reports**', (r) => {
    const url = new URL(r.request().url());
    if (url.pathname === '/api/v1/reports/1')
      return r.fulfill({
        json: {
          ...ownerRights,
          id: '1',
          active: false,
          archived: false,
          dsl: { ...rows[0], nodes: [] },
        },
      });
    const active = url.searchParams.get('active');
    const filtered = rows.filter((row) => !active || String(row.active) === active);
    return r.fulfill({ json: { items: filtered, total: filtered.length } });
  });
  await page.goto('/reports');
  const toggle = page.getByRole('button', { name: /Фильтры/ });
  const reports = page.getByRole('list', { name: 'Список отчётов' }).getByRole('listitem');
  await expect(reports).toHaveCount(8);
  await toggle.click();
  await page.getByLabel('Активность').selectOption('false');
  await expect(reports).toHaveCount(1);
  await toggle.click();
  await expect(toggle).toHaveAccessibleName('Фильтры (1)');
  await expectIndicator(reports, 'Выключен', 'circle-pause', colors.dark.bad);
  await expect(reports.locator('details[open]')).toHaveCount(0);
  await expect(reports.getByRole('link', { name: 'Редактировать sales_1' })).toBeVisible();
  await expect(reports.getByRole('button', { name: 'Действия' })).toBeVisible();
  const link = page.getByRole('link', { name: /Продажи 1/ });
  await link.click();
  await page.getByRole('link', { name: 'К каталогу' }).click();
  await expect(link).toBeFocused();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(toggle).toHaveAccessibleName('Фильтры (1)');
  await expect(page.getByText('Всего: 1')).toBeVisible();
  await expect(page).toHaveURL('/reports');
  await page.getByRole('button', { name: 'Убрать Выключенные' }).press('Enter');
  await expect(reports).toHaveCount(8);
  await expect(toggle).toBeFocused();
  await toggle.click();
  await page.getByLabel('Активность').selectOption('false');
  await expect(reports).toHaveCount(1);
  await toggle.click();
  await page.getByRole('button', { name: 'Сбросить' }).press('Enter');
  await expect(reports).toHaveCount(8);
  await expect(toggle).toHaveAccessibleName('Фильтры');
});

test('@G07 № 019 @R11 выбор групп, возврат к строке, снятие и сброс', async ({ page }) => {
  const north = me.group_details[0]!;
  const south = { ...north, id: '00000000-0000-0000-0000-000000000002', name: 'Южный' };
  const groups = [north, south];
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({ json: { ...me, groups: groups.map((g) => g.name), group_details: groups } }),
  );
  await page.route('**/api/v1/reports**', (r) => {
    const url = new URL(r.request().url());
    if (url.pathname === '/api/v1/reports/1')
      return r.fulfill({ json: { ...items[0], outputs: [] } });
    const ids = url.searchParams.getAll('group_id');
    const total = ids.length ? ids.length + 1 : 4;
    return r.fulfill({ json: { items: items.slice(0, total), total } });
  });
  await page.goto('/reports');
  const field = page.getByLabel('Группы', { exact: true });
  await field.fill('ЕВЕ');
  await expect(page.getByRole('option', { name: south.name })).toHaveCount(0);
  await field.press('ArrowDown');
  await field.press('Enter');
  await expect(page.getByText('Всего: 2')).toBeVisible();
  await field.fill('жн');
  const request = page.waitForRequest(
    (r) => new URL(r.url()).searchParams.getAll('group_id').length === 2,
  );
  await page.getByRole('option', { name: south.name }).click();
  expect(new URL((await request).url()).searchParams.getAll('group_id')).toEqual([
    north.id,
    south.id,
  ]);
  await field.press('Escape');
  await expect(page.getByText('Всего: 3')).toBeVisible();
  const link = page.getByRole('link', { name: /Продажи 1/ });
  await link.click();
  await expect(page).toHaveURL('/reports/1');
  await page.goBack();
  await expect(link).toBeFocused();
  await expect(page.getByText('Всего: 3')).toBeVisible();
  await page.getByRole('button', { name: 'Убрать Север' }).click();
  await expect(page.getByRole('button', { name: 'Убрать Южный' })).toBeVisible();
  await expect(page.getByText('Всего: 2')).toBeVisible();
  await field.fill('ещё');
  await page.getByRole('button', { name: 'Сбросить' }).click();
  await expect(field).toHaveValue('');
  await expect(page.getByRole('button', { name: 'Убрать Южный' })).toHaveCount(0);
  await expect(page.getByText('Всего: 4')).toBeVisible();
});

test('@G16 @F07 визиты только при открытии отчёта и существующего выхода', async ({ page }) => {
  const visits: unknown[] = [];
  await page.route('**/api/v1/home/visits', (r) => {
    expect(r.request().headers()['x-csrf-token']).toBe(me.csrf_token);
    visits.push(r.request().postDataJSON());
    return r.fulfill({ status: 204 });
  });
  await page.route('**/api/v1/reports/1/dashboards/*/versions', (r) => r.fulfill({ json: [] }));
  let current = outputs;
  await page.route('**/api/v1/reports/1', (r) =>
    r.fulfill({ json: { ...items[0], outputs: current } }),
  );
  await page.goto('/reports/1');
  await expect.poll(() => visits).toEqual([{ report_id: '1' }]);
  const output = page.getByRole('link', { name: /Сводка a/ });
  await output.hover();
  const checked = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await checked;
  await output.press('Enter');
  await expect(page).toHaveURL(/\/reports\/1\/dashboards\/a$/);
  await expect(
    page.locator('main [aria-label="Выходы отчёта"] [aria-current="page"]'),
  ).toBeFocused();
  await expect(
    page.locator('main [aria-label="Выходы отчёта"] [aria-current="page"]'),
  ).toContainText('a');
  await expect.poll(() => visits).toEqual([{ report_id: '1' }, { report_id: '1', node_id: 'a' }]);
  current = outputs.slice(0, 2);
  await page.reload();
  await expect(page.getByText(/Выбранный выход недоступен/)).toBeVisible();
  await expect(page.locator('main [aria-label="Выходы отчёта"] [aria-current="page"]')).toHaveCount(
    0,
  );
  expect(visits).toHaveLength(2);
});

test('@F07 зритель не запрашивает архив и не видит лишние поля', async ({ page }) => {
  const requests: string[] = [];
  await page.route('**/api/v1/reports**', (r) => {
    const url = new URL(r.request().url());
    requests.push(url.searchParams.get('archived') ?? 'false');
    return r.fulfill({
      json: {
        total: 1,
        items: [{ ...items[0], groups: ['Секретная группа'], last_run_status: 'failed' }],
      },
    });
  });
  await page.goto('/reports?archived=true');
  await expect(page.getByRole('link', { name: /Продажи 1/ })).toBeVisible();
  await expect(page).toHaveURL(/\/reports$/);
  await expect(page.getByText(/Секретная группа|failed|Архив/)).toHaveCount(0);
  expect(requests).toEqual(['false']);
});

for (const role of ['editor', 'admin']) {
  test('@UX02.01 @F07 ' + role + ' видит архив и порядок выходов DSL', async ({ page }) => {
    await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role } }));
    const row = {
      id: '1',
      title: 'Динамика',
      name: 'sales',
      active: false,
      archived: true,
      all: false,
      groups: ['Север'],
      ...ownerRights,
      group_names: ['Север'],
      updated_at: '2026-12-01T10:00:00Z',
      last_run_status: 'partial',
    };
    await page.route('**/api/v1/reports**', (r) => {
      const url = new URL(r.request().url());
      if (url.pathname === '/api/v1/reports/1/outputs/z/view')
        return r.fulfill({ json: { ...ready, revision: 1, cached: true } });
      expect(r.request().method()).toBe('GET');
      if (url.pathname === '/api/v1/reports/1') {
        const nodes = outputs.map(({ node_id, title, formats }) => ({
          id: node_id,
          component: 'snk.report',
          properties: { title, formats },
        }));
        return r.fulfill({
          json: {
            id: '1',
            active: false,
            archived: true,
            revision: 2,
            ...ownerRights,
            dsl: { name: row.name, title: row.title, active: false, nodes },
          },
        });
      }
      expect(url.searchParams.get('archived')).toBe('true');
      return r.fulfill({ json: { items: [row], total: 1 } });
    });
    await page.goto('/reports?archived=true');
    const search = page.getByRole('searchbox', { name: 'Поиск в архиве отчётов' });
    await expect(search).toBeVisible();
    await page.keyboard.press('Alt+s');
    await expect(search).toBeFocused();
    const list = page.getByLabel('Список отчётов');
    await expect(list).not.toContainText('Север');
    await expect(list).toContainText('В архиве');
    await expect(list).toContainText('Частично');
    await page.getByRole('link', { name: /Динамика/ }).click();
    await expect(page.getByText('Предыдущая версия')).toBeVisible();
    await expect(page.locator('time:visible')).toHaveAttribute('datetime', ready.generated_at);
    await expect(
      page.locator('main [aria-label="Выходы отчёта"] [aria-current="page"]'),
    ).toContainText('z');
  });
}

test('@F07 @R04 без HTML открывается представление, после отзыва доступа нет старых данных', async ({
  page,
}) => {
  let count = 0;
  await page.route('**/api/v1/reports/**', (r) => {
    if (r.request().url().endsWith('/outputs/pdf/view')) return r.fallback();
    expect(r.request().method()).toBe('GET');
    if (++count === 1) return r.fulfill({ json: { ...items[0], outputs: outputs.slice(0, 1) } });
    return r.fulfill({ status: 404, json: { error: 'not_found', message: 'Продажи 1' } });
  });
  await page.route('**/api/v1/reports?*', (r) =>
    r.fulfill({ json: { items: items.slice(0, 1), total: 1 } }),
  );
  await page.goto('/reports');
  await page.getByRole('link', { name: /Продажи 1/ }).click();
  await expect(page).toHaveURL('/reports/1');
  await expect(page.getByText('Нет данных')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Скачать', exact: true })).toBeVisible();
  await accountLink(page, 'Профиль');
  await page.goBack();
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page.getByText(/Продажи 1|Сводка/)).toHaveCount(0);
  expect(count).toBe(2);
});

test('@G07 № 019 @F07 @R11 опустевшая страница и фильтр без совпадений на телефоне', async ({
  page,
}) => {
  const offsets: string[] = [];
  const group = '00000000-0000-0000-0000-000000000001';
  await page.route('**/api/v1/reports**', (r) => {
    const q = new URL(r.request().url()).searchParams;
    if (q.has('group_id')) {
      expect(q.get('group_id')).toBe(group);
      return r.fulfill({ json: { total: 0, items: [] } });
    }
    const offset = q.get('offset')!;
    offsets.push(offset);
    return r.fulfill({
      json: {
        total: offsets.length === 1 ? 51 : 1,
        items: offset === '50' ? [] : items.slice(0, 1),
      },
    });
  });
  await page.goto('/reports');
  await page.getByRole('button', { name: 'Далее' }).click();
  await expect(page.getByText('Всего: 1', { exact: true })).toBeVisible();
  expect(offsets).toEqual(['0', '50', '0']);
  await expect(page.getByRole('searchbox')).toBeFocused();
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect.poll(() => offsets.slice(3)).toEqual(['0']);
  await page.setViewportSize({ width: 360, height: 800 });
  await page.getByText('Подробности').click();
  await expect(page.getByText('Используется')).toBeVisible();
  await page.getByRole('button', { name: 'Фильтры' }).click();
  const field = page.getByLabel('Группы', { exact: true });
  await field.fill('еве');
  const toggle = page.getByRole('button', { name: /Фильтры/ });
  await expect(toggle).toHaveAccessibleName('Фильтры');
  await page.getByRole('option', { name: 'Север' }).click();
  await expect(page.getByText('Всего: 0')).toBeVisible();
  await expect(page.getByText(/Продажи/)).toHaveCount(0);
  await page.getByRole('searchbox').fill('Продажи');
  await expect(toggle).toHaveAccessibleName('Фильтры (2)');
  await toggle.click();
  await expect(toggle).toHaveAccessibleName('Фильтры (2)');
  await expect(field).toBeHidden();
  await page.getByRole('button', { name: 'Убрать Север' }).click();
  await expect(toggle).toBeFocused();
  await expect(toggle).toHaveAccessibleName('Фильтры (1)');
  await expect(page.getByRole('searchbox')).toHaveValue('Продажи');
  await expect(page.getByText('Всего: 1')).toBeVisible();
  expect(page.url()).toMatch(/\/reports$/);
});

test('@F07 поздний ответ редактора после понижения не раскрывает название', async ({ page }) => {
  let editor = true;
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({ json: { ...me, role: editor ? 'editor' : 'viewer' } }),
  );
  let reads = 0;
  await page.route('**/api/v1/reports/1', async (r) => {
    if (++reads === 1) {
      await wait;
      return r.fulfill({
        json: {
          id: '1',
          active: false,
          archived: false,
          dsl: { name: 'hidden', title: 'Закрытый отчёт', nodes: [] },
        },
      });
    }
    return r.fulfill({ status: 404, json: { error: 'not_found' } });
  });
  await page.goto('/reports/1');
  await expect.poll(() => reads).toBe(1);
  editor = false;
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  release();
  await expect(page.getByText(/Закрытый отчёт/)).toHaveCount(0);
  expect(reads).toBe(2);
});

test('@F07 перепроверка сессии сохраняет ввод до смены прав', async ({ page }) => {
  let role = 'viewer';
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role } }));
  await page.route('**/api/v1/reports**', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports');
  const search = page.getByRole('searchbox');
  const group = page.getByLabel('Группы', { exact: true });
  await search.fill('📊'.repeat(201));
  await group.fill('123');
  async function checkSession() {
    const response = page.waitForResponse('**/api/v1/auth/me');
    await page.evaluate(() => window.dispatchEvent(new Event('focus')));
    await response;
  }
  await checkSession();
  await expect(search).toHaveValue('📊'.repeat(200));
  await expect(group).toHaveValue('123');
  role = 'editor';
  await checkSession();
  await expect(page.getByLabel('Активность')).toBeVisible();
  await expect(search).toHaveValue('');
  await expect(group).toHaveValue('');
});

test('@F43 зритель видит подпись как текст, после смены учётки данные исчезают', async ({
  page,
  baseURL,
}) => {
  const marker = 'private-f43';
  const title = `<img src="/${marker}">`;
  const events: string[] = [];
  const api: string[] = [];
  const scripts = new Set<string>();
  page.on('console', (message) => events.push(message.text()));
  page.on('pageerror', (error) => events.push(error.message));
  page.on('request', (request) => {
    const url = new URL(request.url());
    events.push(url.href);
    if (request.resourceType() === 'script') scripts.add(url.pathname.slice(1));
    if (url.pathname.startsWith('/api/v1/')) api.push(url.pathname);
  });
  const external: string[] = [];
  await page.route('**/*', (route) => {
    const url = new URL(route.request().url());
    if (url.origin === new URL(baseURL!).origin) return route.fallback();
    external.push(url.origin);
    return route.abort();
  });
  let switched = false;
  await page.route('**/api/v1/reports?*', (route) =>
    route.fulfill({
      json: switched ? { items: [], total: 0 } : { items: [{ ...items[0], title }], total: 1 },
    }),
  );
  await page.goto('/reports');
  await expect(page.getByRole('link', { name: title })).toBeVisible();
  expect(api).toEqual(['/api/v1/auth/me', '/api/v1/reports']);
  switched = true;
  await page.route('**/api/v1/auth/me', (route) =>
    route.fulfill({
      json: {
        ...me,
        id: 'second',
        login: 'second',
        display_name: 'Второй зритель',
        csrf_token: 'next',
      },
    }),
  );
  const refreshed = page.waitForResponse('**/api/v1/reports?*');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await refreshed;
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
  await expect(page.getByText(title)).toHaveCount(0);
  expect(external).toEqual([]);
  expect(events.join('\n')).not.toContain(marker);
  expect(events.join('\n')).not.toMatch(
    /\/(Graph-|Json-|Settings-|monaco-editor|report-editor\/)/i,
  );
  if ([...scripts].some((path) => path.startsWith('assets/'))) {
    const manifest: Record<string, { file: string; dynamicImports?: string[] }> = JSON.parse(
      readFileSync('../internal/web/dist/site/.vite/manifest.json', 'utf8'),
    );
    expect(scripts.has(manifest['index.html']!.file)).toBe(true);
    const editor = Object.values(manifest).find((chunk) =>
      chunk.dynamicImports?.includes('src/pages/report-editor/ui/Graph.tsx'),
    );
    expect(editor).toBeDefined();
    expect(scripts.has(editor!.file)).toBe(false);
    expect(scripts.has(manifest['src/shared/ui/code-editor/tokens.ts']!.file)).toBe(false);
  }
  const stored = await page.evaluate(async () => ({
    local: { ...localStorage },
    session: { ...sessionStorage },
    state: history.state,
    url: location.href,
    databases: await indexedDB.databases(),
    caches: await caches.keys(),
  }));
  expect(stored.databases).toEqual([]);
  expect(stored.caches).toEqual([]);
  expect(JSON.stringify(stored)).not.toContain(marker);
});

test('@R11 сбой справочника и повторное чтение', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  await page.route('**/api/v1/reports**', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  let attempts = 0;
  let removed = false;
  await page.route('**/api/v1/groups', (r) =>
    ++attempts === 1
      ? r.fulfill({
          status: 500,
          headers: { 'X-Request-ID': 'groups-500' },
          json: { error: 'internal_error' },
        })
      : r.fulfill({ json: { items: removed ? [] : me.group_details } }),
  );
  await page.goto('/reports');
  const field = page.getByLabel('Группы', { exact: true });
  await field.click();
  const retry = page.getByRole('button', { name: 'Повторить загрузку групп' });
  await expect(retry).toBeVisible();
  await expect(page.getByText('groups-500')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Скопировать код запроса' })).toHaveCount(0);
  await field.press('Escape');
  await retry.click();
  await expect(retry).toHaveCount(0);
  await field.click();
  await expect(page.getByRole('option', { name: 'Север' })).toBeVisible();
  await field.press('Escape');
  removed = true;
  await field.click();
  await expect(page.getByText('Нет совпадений.')).toBeVisible();
  await expect(page.getByRole('option', { name: 'Север' })).toHaveCount(0);
});

test('@G04 168 каталог сохраняет положение и подробности при возврате во вкладку', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.route('**/api/v1/reports?*', (r) =>
    r.fulfill({ json: { items: items.slice(0, 30), total: 30 } }),
  );
  await page.goto('/reports');
  const details = page.getByText('Подробности').last();
  await details.click();
  const position = await page.evaluate(() => scrollY);
  expect(position).toBeGreaterThan(0);
  const refreshed = page.waitForResponse('**/api/v1/reports?*');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await refreshed;
  await expect(page.locator('details[open] summary', { hasText: 'Подробности' })).toHaveCount(1);
  expect(await page.evaluate(() => scrollY)).toBe(position);
});

test('@G10 редактор с просмотром видит результат и доступные группы в карточке без запуска и исходников', async ({
  page,
}) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  const report = {
    ...items[0],
    actions: { view: true, use: false, edit: false, manage: false },
    group_names: ['Логистика'],
    groups_partial: true,
  };
  const row = {
    ...report,
    uses_period: undefined,
    archived: false,
    all: true,
    groups: [me.group_details[0]!.id],
    updated_at: '2026-12-01T10:00:00Z',
  };
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { total: 1, items: [row] } }));
  await page.route('**/api/v1/reports/1', (r) =>
    r.fulfill({ json: { ...report, outputs, live_enabled: true, cache_ttl_minutes: 10 } }),
  );
  await page.route('**/api/v1/reports/1/outputs/z/view', (r) =>
    r.fulfill({ json: { status: 'unavailable' } }),
  );
  await page.goto('/reports');
  const main = page.getByRole('main');
  const list = main.getByLabel('Список отчётов');
  await expect(list.getByRole('columnheader')).toHaveText([
    'Отчёт',
    'Состояние',
    'Последний запуск',
  ]);
  await expect(list.getByRole('cell')).toHaveCount(3);
  await expect(list).not.toContainText('Логистика');
  await expect(main.getByRole('button', { name: 'Действия' })).toHaveCount(0);
  await expect(main.getByRole('link', { name: 'Редактировать' })).toHaveCount(0);
  await main.getByRole('link', { name: /Продажи 1/ }).click();
  await expect(main.getByText(/Готовый результат недоступен/)).toBeVisible();
  await main.getByText('Об отчёте').click();
  await expect(main.getByText('Ваш доступ')).toBeVisible();
  await expect(main).toContainText('Логистика');
  await expect(main).toContainText('Часть групп скрыта');
  await expect(main).not.toContainText(me.group_details[0]!.id);
  await expect(main.getByRole('button', { name: 'Редактировать' })).toHaveCount(0);
  await expect(main.getByRole('link', { name: 'Сейчас' })).toHaveCount(0);
  await expect(main.getByRole('radio')).toHaveCount(0);
  await page.goto('/reports/1/edit');
  await expect(main.getByText('Объект недоступен.')).toBeVisible();
  await expect(main).not.toContainText('Продажи 1');
});
