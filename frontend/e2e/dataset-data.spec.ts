import { expect, test, type Route } from '@playwright/test';
import { id, session } from './lua-fixture';

const path = '/datasets/' + id + '/data';
const api = '**/api/v1/datasets/' + id;
const card = { id, name: 'Заказы', level: 'use', published: true };
const source = { version: 4, tables: ['items', 'summary'], parameters: [] };
const result = {
  version: 4,
  table: 'summary',
  columns: [
    { name: 'Город', type: 'string' },
    { name: 'Заказы', type: 'integer' },
  ],
  rows: [
    ['Орёл', 10],
    ['ОМСК', 2],
    ['Тула', 100],
  ],
  warning: 'Использован последний успешный результат.',
};

test.beforeEach(async ({ page }) => {
  await session(page, 'viewer');
  await page.route(api, (r) => r.fulfill({ json: card }));
  await page.route(api + '/source', (r) => r.fulfill({ json: source }));
});

test('Использование публикации, типы, точные числа и локальная обработка', async ({ page }) => {
  const requests: string[] = [];
  page.on('request', (req) => {
    if (req.url().includes('/datasets/' + id + '/draft')) requests.push('draft');
  });
  const parameters = ['string', 'integer', 'boolean', 'number', 'date', 'datetime'].map((type) => ({
    name: type,
    type,
    required: true,
    has_default: type === 'datetime',
  }));
  await page.route(api + '/source', (r) => r.fulfill({ json: { ...source, parameters } }));
  await page.route(api + '/query', (r) => {
    requests.push(r.request().postData()!);
    return r.fulfill({
      contentType: 'application/json',
      body: JSON.stringify(result).replace('100', '9007199254740993'),
    });
  });
  await page.goto(path);
  const show = page.getByRole('button', { name: 'Показать данные' });
  await expect(show).toBeDisabled();
  await page.getByLabel('Таблица').selectOption('summary');
  await page.getByLabel(/^string/).fill('Сибирь');
  await page.getByLabel(/^boolean/).selectOption('false');
  await page.getByLabel(/^number/).fill('0.5');
  await page.getByLabel(/^date ·/).fill('2026-01-02');
  await page.getByLabel(/^integer/).fill('1.5');
  await expect(show).toBeDisabled();
  await page.getByLabel(/^integer/).fill('9007199254740993');
  await show.click();
  await expect(page.getByRole('cell', { name: '9007199254740993' })).toBeVisible();
  const sort = page.getByRole('button', { name: 'Заказы', exact: true });
  const cities = page.locator('tbody td:first-child');
  await sort.click();
  await expect(cities).toHaveText(['ОМСК', 'Орёл', 'Тула']);
  await page.getByLabel('Фильтр по строкам').fill('о');
  await sort.click();
  await expect(cities).toHaveText(['Орёл', 'ОМСК']);
  await expect(page.getByText(result.warning)).toBeVisible();
  expect(requests).toHaveLength(1);
  expect(requests[0]).toContain('"integer":9007199254740993');
  expect(JSON.parse(requests[0]!.replace('9007199254740993', '1'))).toEqual({
    version: 4,
    table: 'summary',
    params: { string: 'Сибирь', integer: 1, boolean: false, number: 0.5, date: '2026-01-02' },
  });
  const checked = page.waitForResponse((r) => r.url().endsWith('/source'));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await checked;
  await expect(page.getByLabel('Таблица')).toHaveValue('summary');
  await expect(page.getByLabel(/^integer/)).toHaveValue('9007199254740993');
  await expect(page.getByRole('table')).toHaveCount(0);
  expect(requests).toHaveLength(1);
  await show.click();
  await expect(page.getByText(result.warning)).toBeVisible();
  await page.getByLabel(/^string/).fill('Урал');
  await expect(page.getByRole('table')).toHaveCount(0);
  await expect(page.getByText(result.warning)).toHaveCount(0);
});

test('Смена таблицы исключает поздний ответ, отказ и пустая выдача различимы', async ({ page }) => {
  let hold!: (r: Route) => void;
  const pending = new Promise<Route>((resolve) => {
    hold = resolve;
  });
  await page.route(api + '/query', (r) => r.fulfill({ json: result }));
  await page.route(api + '/query', hold, { times: 1 });
  await page.goto(path);
  const show = page.getByRole('button', { name: 'Показать данные' });
  await show.click();
  await expect(page.getByText('Загружаем данные…')).toBeVisible();
  await page.getByLabel('Таблица').selectOption('summary');
  await show.click();
  await expect(page.getByText(result.warning)).toBeVisible();
  await (await pending).fulfill({ json: { ...result, table: 'items', rows: [] } });
  await expect(page.getByRole('table', { name: 'summary' })).toBeVisible();
  await page.route(api + '/query', (r) => r.fulfill({ status: 422, json: {} }), { times: 1 });
  await show.click();
  await expect(page.getByText('Проверьте введённые данные.')).toBeVisible();
  await expect(page.getByRole('table')).toHaveCount(0);
  await expect(page.getByText(result.warning)).toHaveCount(0);
  await page.route(api + '/query', (r) =>
    r.fulfill({ json: { ...result, rows: [], warning: undefined } }),
  );
  await show.click();
  await expect(page.getByText('В таблице нет строк.')).toBeVisible();
  await page.route(api, (r) => r.fulfill({ status: 404, json: {} }));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByRole('table')).toHaveCount(0);
  await expect(page).toHaveTitle(/Объект недоступен/);
});

test('Без публикации не читаем источник', async ({ page }) => {
  let read = false;
  await page.route(api, (r) => r.fulfill({ json: { ...card, published: false } }));
  await page.route(api + '/source', (r) => {
    read = true;
    return r.abort();
  });
  await page.goto(path);
  await expect(page.getByText('Набор ещё не опубликован.')).toBeVisible();
  expect(read).toBe(false);
});
