import { expect, test, type Route } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/datasets/' + id;
const api = '**/api/v1/datasets';
const item = { id, name: 'Продажи по регионам', description: 'Оплаченные заказы', level: 'view' };
const detail = {
  ...item,
  published: true,
  size_bytes: 4096,
  last_updated_at: '2026-12-28T07:15:00Z',
  refresh_failed: true,
  graph: {
    schema_version: 2,
    nodes: [],
    outputs: [],
    parameters: [{ name: 'region', type: 'string', required: true }],
  },
};

test('Наборы данных — переходы по вкладкам и возврат на вторую страницу', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(api + '?*', (route) => {
    const query = new URL(route.request().url()).searchParams;
    expect(query.get('limit')).toBe('50');
    const second = query.get('offset') === '50';
    const items = [second ? item : { ...item, id: id.slice(0, -1) + '1', name: 'Заказы' }];
    return route.fulfill({ json: { items, total: 51 } });
  });
  await page.route(api + '/' + id, (route) => route.fulfill({ json: detail }));
  await page.goto('/datasets');
  await expect(page.getByRole('link', { name: 'Наборы данных', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Далее' }).click();
  const link = page.getByRole('link', { name: item.name, exact: true });
  await link.focus();
  const checked = page.waitForResponse((response) => response.url().includes('/datasets?'));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await checked;
  await expect(link).toBeFocused();
  await link.click();
  await expect(page.getByRole('link', { name: 'Обзор' })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByText(item.description)).toBeVisible();
  await expect(page.getByText('Опубликован')).toBeVisible();
  await expect(page.getByText('4 096 Б')).toBeVisible();
  await expect(page.locator('time')).toHaveAttribute('datetime', detail.last_updated_at);
  await expect(page.getByText(/Ошибка обновления данных/)).toBeVisible();
  await page.getByRole('link', { name: 'Параметры' }).click();
  await expect(page).toHaveURL(path + '/parameters');
  await expect(page.getByText('region')).toBeVisible();
  await page.getByRole('link', { name: 'К наборам данных' }).click();
  await expect(link).toBeFocused();
});

test('Наборы данных — загрузка, ошибка и повтор с пустым результатом', async ({ page }) => {
  await session(page);
  let hold!: (route: Route) => void;
  const pending = new Promise<Route>((resolve) => {
    hold = resolve;
  });
  await page.route(api + '?*', (r) => r.fulfill({ json: { total: 0, items: [] } }));
  await page.route(api + '?*', hold, { times: 1 });
  await page.goto('/datasets');
  await expect(page.getByText(/Загружаем наборы данных/)).toBeVisible();
  await (await pending).fulfill({ status: 500, json: {} });
  await expect(page).toHaveTitle('Ошибка загрузки — Prism');
  await page.getByRole('button', { name: 'Повторить загрузку' }).click();
  await expect(page.getByText('Нет доступных наборов данных.')).toBeVisible();
  await expect(page).toHaveTitle('Наборы данных — Prism');
});

test('Наборы данных — при отзыве прав исчезают параметры, затем и имя набора', async ({ page }) => {
  await session(page, 'viewer');
  const card = api + '/' + id;
  await page.route(card, (r) => r.fulfill({ json: detail }));
  await page.goto(path + '/parameters');
  await expect(page.getByText('region')).toBeVisible();
  await page.route(card, (r) => r.fulfill({ json: { ...item, level: 'use', published: true } }));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page).toHaveURL(path);
  await expect(page.getByText('region')).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Параметры' })).toHaveCount(0);
  await page.goto(path + '/parameters');
  await expect(page).toHaveURL(path);
  await expect(page.getByText(/Нет сохранённых данных/).first()).toBeVisible();
  await page.route(card, (r) => r.fulfill({ status: 404, json: {} }));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page).toHaveTitle(/Объект недоступен/);
  await expect(page.locator('body')).not.toContainText(item.name);
});

test('Наборы данных — предупреждение владельца и неизвестный размер', async ({ page }) => {
  await session(page);
  await page.route(api + '/' + id, (r) =>
    r.fulfill({
      json: { ...detail, level: 'manage', connection_warning: true, size_bytes: undefined },
    }),
  );
  await page.goto(path);
  await expect(page.getByText(/Нет доступа к подключению/)).toBeVisible();
  await expect(page.getByText('Размер неизвестен')).toBeVisible();
});

test('Наборы данных — черновик без результатов и параметров', async ({ page }) => {
  await session(page);
  await page.route(api + '/' + id, (r) =>
    r.fulfill({ json: { ...item, published: false, graph: { ...detail.graph, parameters: [] } } }),
  );
  await page.goto(path);
  await expect(page.getByText('Черновик', { exact: true })).toBeVisible();
  await expect(page.getByText('Нет сохранённых данных')).toBeVisible();
  await page.getByRole('link', { name: 'Параметры' }).press('Enter');
  await expect(page.getByText('Параметры не заданы.')).toBeVisible();
});

test('@UX03.03 ссылка на права набора открывает доступный обзор', async ({ page }) => {
  await session(page, 'viewer');
  let grants = 0;
  await page.route(api + '/' + id, (r) => r.fulfill({ json: detail }));
  await page.route(api + '/' + id + '/access', (r) => {
    grants++;
    return r.fulfill({ json: {} });
  });
  await page.goto(path + '/access');
  await expect(page).toHaveURL(path);
  await expect(page.getByText(item.description)).toBeVisible();
  await expect(
    page.getByText('Открыли обзор. У вас нет права менять доступ к набору.'),
  ).toBeVisible();
  await expect(page.getByRole('link', { name: 'Доступ', exact: true })).toHaveCount(0);
  expect(grants).toBe(0);
  await page.route(api + '/' + id, (r) => r.fulfill({ status: 404, json: {} }));
  await page.reload();
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page.getByRole('button', { name: /Повторить/ })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'К наборам данных' })).toBeVisible();
});
