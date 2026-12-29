import { expect, test, type Page, type Route } from '@playwright/test';
import { id, session } from './lua-fixture';
import { accountAction } from './account-menu';

const draft = '**/api/v1/exploration-draft';
const sessions = '**/api/v1/exploration-sessions';
const raw =
  '{"name":"result","columns":[{"name":"Заказ","type":"integer"},{"name":"Дата","type":"string"}],"rows":[[9007199254740993,null]]}';

async function checkThemes(page: Page, prefix: string) {
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    for (const [width, height] of [
      [1280, 720],
      [1920, 1080],
      [768, 1024],
      [360, 800],
    ] as const) {
      await page.setViewportSize({ width, height });
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
        width,
      );
      if (process.env.PRISM_SCREENSHOTS)
        await page.screenshot({ path: '/tmp/' + prefix + theme + width + '.png', fullPage: true });
    }
  }
}

test('Вкладки исследования, возобновление и очистка', async ({ page }) => {
  await session(page, 'viewer');
  let saved = 'null',
    version = 0,
    reads = 0,
    resumes = 0,
    connections = 0;
  await page.route('**/api/v1/connections*', (route) => {
    connections++;
    return route.abort();
  });
  await page.route(draft, (route) => {
    const req = route.request();
    if (req.method() === 'PUT') {
      expect(req.headers()['if-match']).toBe('"' + version + '"');
      saved = req.postData()!;
      version++;
    }
    return route.fulfill({
      body: saved,
      contentType: 'application/json',
      headers: { ETag: '"' + version + '"' },
    });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume', (r) => {
    resumes++;
    return r.fulfill({ json: { id } });
  });
  await page.route(sessions + '/' + id, (r) => {
    expect(r.request().method()).toBe('DELETE');
    return r.fulfill({ status: 204 });
  });
  await page.route(sessions + '/' + id + '/execute', (r) => {
    reads++;
    expect(r.request().postDataJSON()).toEqual({
      kind: 'postgres',
      connection: 'sales',
      schema: 'public',
      table: 'orders',
    });
    return r.fulfill({ body: raw, contentType: 'application/json' });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const table = page.getByRole('textbox', { name: 'Таблица' });
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  await table.fill('orders');
  await expect(button('Открыть каталог')).toHaveCount(0);
  await button('Выполнить').click();
  await expect(page.getByRole('cell', { name: 'NULL' })).toBeVisible();
  await expect(page.getByRole('cell', { name: '9007199254740993' })).toBeVisible();
  await checkThemes(page, '667');
  await page.setViewportSize({ width: 1280, height: 800 });
  await button('На весь экран').click();
  await page.getByRole('dialog').getByText('JSON').click();
  await expect(page.locator('pre')).toHaveText(raw);
  await page.keyboard.press('Escape');
  await expect(button('На весь экран')).toBeFocused();
  await button('Новая вкладка').click();
  await expect(table).toHaveValue('');
  await expect(page.locator('pre')).toHaveCount(0);
  await table.fill('products');
  await button('Вкладка 1').click();
  await expect(page.locator('pre')).toHaveText(raw);
  await page.getByLabel('Ширина каталога').press('ArrowRight');
  await page.getByLabel('Высота результата').press('ArrowDown');
  await button('Источники').click();
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  expect(saved).not.toContain('9007199254740993');
  expect(saved).not.toContain(id);
  await page.reload();
  await expect(table).toHaveValue('orders');
  await expect(button('JSON')).toHaveAttribute('aria-pressed', 'true');
  await expect(button('Источники')).toHaveAttribute('aria-expanded', 'false');
  await button('Источники').click();
  await expect(page.getByLabel('Ширина каталога')).toHaveValue('250');
  await expect(page.getByLabel('Высота результата')).toHaveAttribute('aria-valuenow', '440');
  await expect.poll(() => resumes).toBeGreaterThan(0);
  expect(reads).toBe(1);
  await button('Выполнить').click();
  await expect(page.locator('pre')).toHaveText(raw);
  await button('Завершить сессию').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Завершить сессию' }).click();
  await expect(page.getByText(/Сессия завершена/)).toBeVisible();
  await expect(page.locator('pre')).toHaveCount(0);
  await button('Вкладка 2').click();
  await expect(table).toHaveValue('products');
  expect(connections).toBe(0);
});

test('Правка во время записи и конфликт ревизии', async ({ page }) => {
  await session(page);
  await page.route('**/api/v1/connections*', (r) =>
    r.fulfill({ json: { items: [{ kind: 'postgres', name: 'sales' }], total: 1 } }),
  );
  let hold!: (route: Route) => void;
  const first = new Promise<Route>((resolve) => {
    hold = resolve;
  });
  let writes = 0;
  await page.route(draft, (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({ body: 'null', headers: { ETag: '"1"' } });
    if (++writes === 1) return hold(r);
    expect(r.request().headers()['if-match']).toBe('"2"');
    expect(r.request().postData()).toContain('orders');
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await page.goto('/exploration');
  await page.getByRole('button', { name: 'sales' }).click();
  const write = await first;
  const field = page.getByRole('textbox', { name: 'Таблица' });
  await field.fill('orders');
  await write.fulfill({ json: write.request().postDataJSON(), headers: { ETag: '"2"' } });
  await expect(page.getByText(/Черновик изменён/)).toBeVisible();
  await page.getByRole('link', { name: 'Prism' }).click();
  await page.getByRole('button', { name: 'Остаться' }).click();
  await expect(field).toHaveValue('orders');
  expect(writes).toBe(2);
});

test('Загрузка, пустая таблица и отказ при повторном чтении', async ({ page }) => {
  await session(page, 'viewer');
  const doc = {
    schema_version: 2,
    tabs: [
      {
        id: 'tab1',
        sources: [{ id: 'pg', kind: 'postgres', settings: { connection: 'db', table: 'empty' } }],
      },
    ],
  };
  await page.route(draft, (r) => r.fulfill({ json: doc, headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  let finish!: (r: Route) => void;
  const reading = new Promise<Route>((resolve) => {
    finish = resolve;
  });
  const path = sessions + '/' + id + '/execute';
  await page.route(path, (r) =>
    r.fulfill({ status: 503, json: { error: 'executor_unavailable' } }),
  );
  await page.route(path, finish, { times: 1 });
  await page.goto('/exploration');
  const run = page.getByRole('button', { name: 'Выполнить' });
  await run.click();
  await expect(page.getByText('Читаем таблицу…')).toBeVisible();
  await (await reading).fulfill({ json: { ...JSON.parse(raw), rows: [] } });
  await expect(page.getByText('В таблице нет строк.')).toBeVisible();
  await run.click();
  await expect(page.getByRole('region', { name: 'Результат' }).getByRole('alert')).toBeVisible();
  await expect(page.getByRole('table')).toHaveCount(0);
});

test('Навигатор редактора, SELECT и отзыв доступа', async ({ page }) => {
  await session(page);
  const name = 'Заказы."архив"';
  const schema = 'отдел продаж';
  const column = 'сумма "₽"';
  const object = {
    name,
    schema,
    kind: 'materialized_view',
    description: 'Закрытые сделки',
    columns: [
      { name: 'id', type: 'integer' },
      { name: column, type: 'numeric(12,2)', description: 'Выручка' },
    ],
  };
  const catalog = '**/api/v1/exploration-catalog?connection=sales';
  let saved = 'null';
  let forbidden = 0;
  await page.route('**/api/v1/connections*', (r) =>
    r.fulfill({ json: { items: [{ kind: 'postgres', name: 'sales' }], total: 1 } }),
  );
  await page.route(sessions, (route) => {
    forbidden++;
    return route.abort();
  });
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(catalog, (r) =>
    r.fulfill({
      json: {
        database: 'warehouse',
        objects: [
          object,
          { ...object, name: 'other', kind: 'table', columns: [{ name: 'id', type: 'integer' }] },
        ],
      },
    }),
  );
  await page.route(
    catalog,
    async (route) => {
      await expect(page.getByText('Загружаем каталог…')).toBeVisible();
      await route.fallback();
    },
    { times: 1 },
  );
  await page.goto('/exploration');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const search = page.getByRole('searchbox');
  const filter = page.getByLabel('Показать объекты');
  const sql = page.getByLabel('SELECT по выбранным колонкам');
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  await button('Открыть каталог').click();
  await search.fill('ВЫРУЧКА');
  await expect(button('other')).toHaveCount(0);
  await button(name).focus();
  await page.keyboard.press('Enter');
  await expect(page.getByLabel('Схема', { exact: true })).toHaveValue(schema);
  await expect(page.getByLabel('Таблица', { exact: true })).toHaveValue(name);
  await button('Добавить в избранное ' + name).click();
  await page.getByRole('checkbox', { name: column, exact: true }).check();
  await expect(sql).toHaveValue(
    /SELECT "сумма ""₽"""\s+FROM "отдел продаж"\."Заказы\.""архив""";?$/,
  );
  await filter.selectOption({ label: 'Избранное' });
  await expect(sql).toBeVisible();
  await search.clear();
  await filter.selectOption({ label: 'Все' });
  await expect(sql).toBeVisible();
  await checkThemes(page, '668');
  await expect(sql).toBeVisible();
  await button('Новая вкладка').click();
  await expect(sql).toHaveCount(0);
  await expect(page.getByLabel('Таблица', { exact: true })).toHaveValue('');
  await button('Вкладка 1').click();
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  await page.reload();
  await button('Открыть каталог').click();
  await search.fill('архив');
  for (const label of ['Недавние', 'Избранное']) {
    await filter.selectOption({ label });
    await expect(button(name)).toBeVisible();
  }
  await button('Убрать из избранного ' + name).click();
  await expect(button(name)).toHaveCount(0);
  await filter.selectOption({ label: 'Все' });
  await button(name).click();
  await page.getByRole('checkbox', { name: 'id', exact: true }).check();
  await expect(sql).toBeVisible();
  await search.clear();
  await button('other').click();
  await expect(sql).toHaveCount(0);
  await button(name).click();
  await expect(sql).toHaveCount(0);
  await page.getByRole('checkbox', { name: 'id', exact: true }).check();
  await expect(sql).toBeVisible();
  await page.route(catalog, (r) => r.fulfill({ status: 404, json: { error: 'not_found' } }), {
    times: 1,
  });
  await button('Обновить каталог').click();
  await expect(page.locator('aside').getByRole('alert')).toBeVisible();
  await expect(button(name)).toHaveCount(0);
  await expect(sql).toHaveCount(0);
  await page.route(catalog, (r) => r.fulfill({ json: { database: 'warehouse', objects: [] } }));
  await button('Повторить').click();
  await expect(page.getByText('Нет доступных объектов.')).toBeVisible();
  await expect(button(name)).toHaveCount(0);
  expect(forbidden).toBe(0);
});
