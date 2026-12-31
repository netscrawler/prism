import { readFile } from 'node:fs/promises';
import { expect, test, type Page, type Route } from '@playwright/test';
import { id, session } from './lua-fixture';
import { accountAction } from './account-menu';

const draft = '**/api/v1/exploration-draft';
const sessions = '**/api/v1/exploration-sessions';
const raw =
  '{"name":"result","columns":[{"name":"Заказ","type":"integer"},{"name":"Дата","type":"string"}],"rows":[[9007199254740993,null]]}';

async function checkThemes(page: Page, prefix: string, dialog?: () => Promise<void>) {
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    await dialog?.();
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
        await page.screenshot({
          path: (process.env.TMPDIR ?? '/tmp') + '/' + prefix + theme + width + '.png',
          fullPage: true,
        });
    }
    if (dialog) await page.keyboard.press('Escape');
  }
}

async function transformedSales(page: Page) {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  const source = {
    name: 'sales',
    columns: [{ name: 'Продажи', type: 'string' }],
    rows: [['12000'], ['9300'], ['8400'], ['6700']],
    row_limit: 100000,
    completeness: 'complete',
  };
  const reads: unknown[] = [];
  await page.route(sessions + '/' + id + '/execute', (r) => {
    reads.push(r.request().postDataJSON().exploration_id);
    return r.fulfill({ json: source });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('orders');
  await button('Выполнить').click();
  await button('6700').click();
  await button('Исключить').click();
  await button('Колонка Продажи').click();
  await page.getByRole('combobox', { name: 'Действие', exact: true }).selectOption('cast');
  await page.getByLabel('Тип данных').selectOption('number');
  await button('Применить').click();
  return { button, source, reads };
}

test('@UX05.06 X05 · сохранение описания оставляет обработанные строки во вкладке', async ({
  page,
}) => {
  const { button, reads } = await transformedSales(page);
  const api = '**/api/v1/explorations';
  const headers = { ETag: '"1"' };
  const saved = { id, owner_id: id, level: 'manage', version: 1, document: {} };
  const creating = new Promise<Route>((resolve) => {
    void page.route(api, (route) => resolve(route));
  });
  await page.route(api + '/' + id, (route) => route.fulfill({ headers, json: saved }));
  await page.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
  await page.route(sessions + '/' + id + '/resume?export=true&exploration_id=' + id, (r) =>
    r.fulfill({ json: { id } }),
  );
  await button('Текущий результат').click();
  await expect(page.getByText('Продажи не равно 6700')).toBeVisible();
  await expect(page.getByText('Сохраняем…', { exact: true })).toHaveCount(0);
  await button('Развернуть меню').click();
  await page.getByRole('link', { name: 'Исследование', exact: true }).click();
  await expect(page.getByText('Продажи не равно 6700')).toBeVisible();
  await button('Сохранить как…').click();
  const name = page.getByLabel('Название исследования');
  await name.fill('Продажи');
  await page.route(
    api,
    (route) => route.fulfill({ status: 400, json: { error: 'invalid_document' } }),
    { times: 1 },
  );
  await button('Сохранить исследование').click();
  await expect(
    page.getByRole('region', { name: 'Документ исследования' }).getByRole('alert'),
  ).toBeVisible();
  await expect(name).toHaveValue('Продажи');
  await expect(page.getByText('Продажи не равно 6700')).toBeVisible();
  await button('Сохранить исследование').click();
  const post = await creating;
  saved.document = post.request().postDataJSON();
  await name.fill('Продажи за месяц');
  await post.fulfill({ status: 201, headers, json: saved });
  await expect(page).toHaveURL('/exploration?id=' + id);
  await expect(name).toBeFocused();
  await expect(name).toHaveValue('Продажи за месяц');
  await expect(page.getByText(/Есть изменения относительно версии 1/)).toBeVisible();
  await name.fill('Продажи');
  await expect(button('Сохранить версию')).toBeDisabled();
  await expect(page.getByText('Продажи не равно 6700')).toBeVisible();
  await expect(
    page.getByText(/Перед закрытием скачайте.*повторите локальные преобразования/),
  ).toBeVisible();
  expect(JSON.stringify(saved.document)).not.toMatch(/6700|12000|cast/);
  const pending = page.waitForEvent('download');
  await button('Скачать JSON').click();
  expect(JSON.parse(await readFile(await (await pending).path(), 'utf8'))).toEqual({
    columns: [{ name: 'Продажи', type: 'number' }],
    rows: [[12000], [9300], [8400]],
  });
  expect(reads).toEqual([undefined]);
  await button('Выполнить').click();
  await expect.poll(() => reads).toEqual([undefined, id]);
  await expect(page.getByText('Строк в файле · 4')).toBeVisible();
  const copy = { ...saved, id: '00000000-0000-4000-8000-000000000003' };
  await page.route(api + '/' + id + '/copy', (r) => r.fulfill({ status: 201, json: copy }));
  await page.route(api + '/' + copy.id, (r) => r.fulfill({ headers, json: copy }));
  await button('Создать копию').click();
  await expect(page).toHaveURL('/exploration?id=' + copy.id);
  await expect(page.getByText('Версия 1 · Управление')).toBeVisible();
  await expect(page.locator('section[aria-label="Результат"] time')).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL('/exploration?id=' + id);
  await expect(page.getByText('Версия 1 · Управление')).toBeVisible();
  await expect(page.locator('section[aria-label="Результат"] time')).toHaveCount(0);
  await expect(page.getByText('Продажи не равно 6700')).toHaveCount(0);
  expect(reads).toHaveLength(2);
});

test('@UX05.06 C01 · новая правка SQL во время записи версии и после ответа', async ({ page }) => {
  await session(page);
  const api = '**/api/v1/explorations/' + id;
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const document = {
    schema_version: 2,
    name: 'Заказы',
    tabs: [
      {
        id: 'tab1',
        state: { sql: true, sqlStep: 'q' },
        steps: [{ id: 'q', mode: 'sql', execution: 'duckdb', query: 'select 1' }],
      },
    ],
  };
  const saved = { id, owner_id: id, level: 'manage', version: 2, document };
  const pending = new Promise<Route>((resolve) =>
    page.route(api, (r) => {
      if (r.request().method() === 'GET')
        return r.fulfill({ headers: { ETag: '"2"' }, json: saved });
      if (r.request().headers()['if-match'] === '"2"') return resolve(r);
      expect(r.request().headers()['if-match']).toBe('"3"');
      expect(r.request().postDataJSON().tabs[0].steps[0].query).toBe('select 1400');
      return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
    }),
  );
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/sql', (r) =>
    r.fulfill({
      json: { name: 'orders', columns: [{ name: 'Заказы', type: 'integer' }], rows: [[14]] },
    }),
  );
  await page.goto('/exploration?id=' + id);
  const sql = page.getByRole('textbox', { name: 'SQL-запрос', exact: true });
  await sql.fill('select 14');
  await button('Выполнить').click();
  await expect(button('14')).toBeVisible();
  await button('Сохранить версию').click();
  const route = await pending;
  const sent = route.request().postDataJSON();
  expect(sent.tabs[0].steps[0].query).toBe('select 14');
  await sql.fill('select 140');
  await route.fulfill({ headers: { ETag: '"3"' }, json: { ...saved, version: 3, document: sent } });
  await expect(page.getByText('Версия 3 · Управление')).toBeVisible();
  await expect(sql).toHaveValue('select 140');
  const changed = page.getByText(/Есть изменения относительно версии 3/);
  await expect(changed).toBeVisible();
  await expect(page.getByText('Сохранена версия 3')).toHaveCount(0);
  await sql.fill('select 14');
  await expect(changed).toHaveCount(0);
  await sql.fill('select 1400');
  await expect(changed).toBeVisible();
  await expect(page.getByText(/Ответ устарел/)).toBeVisible();
  await expect(button('14')).toBeVisible();
  await button('Скопировать ссылку').click();
  await expect(page.getByText(/По ссылке откроется сохранённая версия/)).toBeVisible();
  await checkThemes(page, 'ux506');
  await button('Сохранить версию').click();
  await expect(page.getByText(/Исследование изменено/)).toBeVisible();
  await expect(sql).toHaveValue('select 1400');
  await expect(changed).toBeVisible();
});

test('@UX05.04 X04 · исходный JSON и текущие строки после преобразований', async ({ page }) => {
  const { button, source } = await transformedSales(page);
  await page.route(sessions + '/' + id + '/resume?export=true', (r) => r.fulfill({ json: { id } }));
  await button('Исходный JSON').click();
  await expect(page.getByText(/Получено 4/)).toBeVisible();
  expect(JSON.parse(await page.locator('pre').innerText())).toEqual(source);
  await button('Текущий результат').click();
  await expect(page.getByText('Продажи не равно 6700')).toBeVisible();
  await expect(page.getByText('Строк в файле · 3')).toBeVisible();
  const current = await page.locator('pre').innerText();
  expect(JSON.parse(current)).toEqual({
    columns: [{ name: 'Продажи', type: 'number' }],
    rows: [[12000], [9300], [8400]],
  });
  const pending = page.waitForEvent('download');
  await button('Скачать JSON').click();
  expect(await readFile(await (await pending).path(), 'utf8')).toBe(current);
  await checkThemes(page, 'ux504x');
});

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
  await page
    .getByRole('dialog')
    .getByRole('button', { name: 'Исходный JSON', exact: true })
    .click();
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
  await expect(button('Исходный JSON')).toHaveAttribute('aria-pressed', 'true');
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
  await page.getByRole('button', { name: 'Статистика', exact: true }).click();
  await expect(page.getByText(/нет строк/i)).toBeVisible();
  await run.click();
  await expect(page.getByRole('region', { name: 'Результат' }).getByRole('alert')).toBeVisible();
  await expect(page.getByRole('table')).toHaveCount(0);
});

test('Ячейки, связанные заказы и сводка диапазона без повторного чтения', async ({ page }) => {
  await session(page, 'viewer');
  await page.context().grantPermissions(['clipboard-write', 'clipboard-read']);
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  let reads = 0;
  await page.route(sessions + '/' + id + '/execute', (r) => {
    reads++;
    return r.fulfill({
      json: {
        name: 'orders',
        columns: [
          { name: 'Заказ', type: 'integer' },
          { name: 'Клиент', type: 'string' },
          { name: 'Цена', type: 'number' },
          { name: 'Город', type: 'string' },
        ],
        rows: [
          ['9007199254740993', 'Алина', 2, 'Пермь'],
          [102, 'Алиса', 6, null],
          ...Array.from({ length: 48 }, (_, i) => [103 + i, 'Иван', 10, 'Омск']),
          [151, 'Алина', 20, 'Тула'],
        ],
      },
    });
  });
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('orders');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const table = page.getByRole('table', { name: 'orders' });
  const cell = (name: string) => table.getByRole('button', { name, exact: true });
  const clipboard = () => page.evaluate(() => navigator.clipboard.readText());
  await button('Выполнить').click();
  await cell('9007199254740993').press('Enter');
  await button('Копировать').click();
  await expect.poll(clipboard).toBe('9007199254740993');
  await button('Карточка записи').click();
  const card = page.getByRole('dialog');
  await expect(card).toContainText('Пермь');
  await card.getByLabel('Поле связи').selectOption({ label: 'Клиент' });
  const linked = card.getByRole('table', { name: 'Связанные записи' });
  await expect(linked).toContainText('Тула');
  await expect(linked).not.toContainText('Пермь');
  await card.getByLabel('Поле связи').selectOption({ label: 'Заказ' });
  await expect(card).toContainText('Связанных записей нет.');
  await page.keyboard.press('Escape');
  await cell('Алина').click();
  await button('Оставить').click();
  await expect(table.locator('tbody tr')).toHaveCount(2);
  await expect(cell('Тула')).toBeVisible();
  await button('Отменить шаг').click();
  await expect(cell('Алиса')).toBeVisible();
  await button('Повторить шаг').click();
  await cell('Тула').click();
  await button('Исключить').click();
  await expect(table.locator('tbody tr')).toHaveCount(1);
  await button('Отменить шаг').click();
  await button('Отменить шаг').click();
  await cell('Алиса').click();
  await button('Найти похожие').click();
  await page.getByLabel('Фрагмент').fill('Али');
  await button('Применить').click();
  await expect(table.locator('tbody tr')).toHaveCount(3);
  await button('На весь экран').click();
  await expect(table.locator('tbody tr')).toHaveCount(3);
  await cell('2').press('Enter');
  await button('Карточка записи').click();
  await page.keyboard.press('Escape');
  await expect(button('Выйти из полноэкранного режима')).toBeVisible();
  await cell('2').press('Shift+ArrowDown');
  await expect(cell('6')).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Escape');
  await cell('2').click();
  await button('Диапазон').click();
  await cell('NULL').click();
  await expect(page.getByText('Сумма 8 · Среднее 4 · Минимум 2 · Максимум 6')).toBeVisible();
  await button('Копировать').click();
  await expect.poll(clipboard).toBe('2\tПермь\n6\tNULL');
  await checkThemes(page, 'cells');
  expect((await cell('2').boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }));
  await button('Копировать').click();
  await expect(page.getByRole('region', { name: 'Результат' }).getByRole('alert')).toBeVisible();
  expect(reads).toBe(1);
});

test('Колонки результата, сводка и возврат к отобранным заказам', async ({ page }) => {
  await session(page, 'viewer');
  await page.context().grantPermissions(['clipboard-write', 'clipboard-read']);
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  let reads = 0;
  await page.route(sessions + '/' + id + '/execute', (r) => {
    reads++;
    return r.fulfill({
      json: {
        name: 'orders',
        columns: [
          { name: 'Заказ', type: 'integer' },
          { name: 'Город', type: 'string' },
          { name: 'Цена', type: 'number' },
          { name: 'Комментарий', type: 'string' },
        ],
        rows: [
          [1, 'Омск', 2, ' А-12 '],
          ...Array.from({ length: 49 }, (_, i) => [
            i + 2,
            'Тула',
            1,
            'Доставить до конца рабочего дня',
          ]),
          [51, 'Омск', 6, ' Б-16 '],
        ],
      },
    });
  });
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('orders');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const table = page.getByRole('table', { name: 'orders' });
  const dialog = page.getByRole('dialog', { name: 'Действия с колонкой' });
  async function action(column: string, op: string) {
    await button('Колонка ' + column).press('Enter');
    await dialog.getByRole('combobox', { name: 'Действие', exact: true }).selectOption(op);
  }
  const apply = () => dialog.getByRole('button', { name: 'Применить' }).click();
  await button('Выполнить').click();
  await action('Цена', 'desc');
  await apply();
  await expect(table.locator('tbody td').first()).toHaveText('51');
  await action('Город', 'pin');
  await apply();
  await checkThemes(page, 'columns');
  const scroll = page.getByRole('region', { name: 'Строки результата' });
  const city = button('Колонка Город');
  const left = (await city.boundingBox())!.x;
  expect(
    await scroll.evaluate((el) => {
      el.scrollLeft = 200;
      return el.scrollLeft;
    }),
  ).toBeGreaterThan(0);
  expect((await city.boundingBox())!.x).toBeCloseTo(left, 0);
  await action('Заказ', 'hide');
  await apply();
  await expect(button('Колонка Заказ')).toHaveCount(0);
  await table.getByRole('button', { name: 'Омск' }).first().click();
  await button('Оставить').click();
  await table.getByRole('button', { name: 'Омск' }).first().press('Shift+ArrowRight');
  await button('Копировать').click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe('Омск\t6');
  await action('Комментарий', 'cast');
  await expect(dialog.getByRole('button', { name: 'Применить' })).toBeDisabled();
  await expect(dialog.getByRole('alert')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await action('Город', 'group');
  await dialog.getByLabel('Показатель').selectOption({ label: 'Цена' });
  await dialog.getByLabel('Агрегат').selectOption('sum');
  await apply();
  await expect(table.locator('tbody td')).toHaveText(['Омск', '8']);
  await button('Отменить шаг').click();
  await expect(table.locator('tbody tr')).toHaveCount(2);
  await expect(table.locator('tbody td').nth(1)).toHaveText('6');
  await button('Повторить шаг').click();
  await button('Город равно Омск').click();
  await dialog.getByLabel('Условие').selectOption('exclude');
  await apply();
  await expect(table.locator('tbody td')).toHaveText(['Тула', '49']);
  expect(reads).toBe(1);
});

test('@UX05.01 Статистика по выборке и по всем полученным строкам с учётом фильтра', async ({
  page,
}) => {
  await session(page, 'viewer');
  let saved = 'null';
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  let reads = 0;
  await page.route(sessions + '/' + id + '/execute', (r) => {
    reads++;
    return r.fulfill({
      json: {
        name: 'orders',
        warning: 'Достигнут лимит источника',
        row_limit: 501,
        completeness: 'unknown',
        columns: [
          { name: 'Заказ', type: 'integer' },
          { name: 'Цена', type: 'number' },
          { name: 'Город', type: 'string' },
        ],
        rows: Array.from({ length: 501 }, (_, i) => [
          i + 1,
          1735689600 + (i % 5),
          i % 500 ? 'Тула' : 'Омск',
        ]),
      },
    });
  });
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('orders');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await button('Выполнить').click();
  await button('Статистика').press('Enter');
  await expect(button('Статистика')).toBeFocused();
  const sample = page.getByText('500 из 501');
  await expect(sample).toBeVisible();
  await expect(page.getByText('Достигнут лимит источника')).toBeVisible();
  await checkThemes(page, 'profile');
  await button('На весь экран').click();
  const dialog = page.getByRole('dialog');
  await dialog.getByText('Гистограмма').scrollIntoViewIfNeeded();
  if (process.env.PRISM_SCREENSHOTS)
    await page.screenshot({ path: (process.env.TMPDIR ?? '/tmp') + '/profile-full.png' });
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await button('Цена').click();
  await expect(page.getByText(/1\s735\s689\s600,4/).first()).toBeVisible();
  await button('Анализ всех строк таблицы').press('Enter');
  await expect(page.getByText('501 из 501')).toBeVisible();
  await button('Город').click();
  await expect(page.getByText('"Омск"', { exact: true }).locator('..')).toHaveText('"Омск"2');
  await expect(page.getByText('Гистограмма')).toHaveCount(0);
  await expect.poll(() => saved).toContain('"resultView":"statistics"');
  expect(saved).not.toContain('Омск');
  await button('Таблица').click();
  await button('Омск').click();
  await button('Оставить').click();
  await button('Статистика').click();
  await button('На весь экран').click();
  await expect(dialog.getByText('2 из 2')).toBeVisible();
  await expect(dialog.getByText('Полнота неизвестна · Получено 501 · Лимит 501')).toBeVisible();
  await dialog.getByText('Исходный JSON', { exact: true }).click();
  await expect(dialog.locator('pre')).toContainText('Тула');
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await button('Таблица').click();
  await button('Отменить шаг').click();
  await button('Статистика').click();
  await expect(sample).toBeVisible();
  expect(reads).toBe(1);
  await button('Анализ всех строк таблицы').click();
  await button('Выполнить').click();
  await expect(sample).toBeVisible();
  expect(reads).toBe(2);
  await page.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  await page.reload();
  await expect(button('Статистика')).toHaveAttribute('aria-pressed', 'true');
  await expect(sample).toHaveCount(0);
  expect(reads).toBe(2);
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

test('SQL, выделение, параметры и серия запросов в DuckDB', async ({ page }) => {
  await session(page);
  let saved = 'null';
  const sent: { sql: string; params: Record<string, string> }[] = [];
  await page.route('**/api/v1/connections*', (route) =>
    route.fulfill({ json: { items: [{ kind: 'postgres', name: 'sales' }], total: 1 } }),
  );
  await page.route('**/api/v1/exploration-catalog?connection=sales', (route) =>
    route.fulfill({
      json: {
        database: 'sales',
        objects: [
          {
            schema: 'public',
            name: 'orders',
            kind: 'table',
            columns: [{ name: 'price', type: 'numeric', description: 'Сумма заказа' }],
          },
        ],
      },
    }),
  );
  await page.route(draft, (route) => {
    if (route.request().method() === 'PUT') saved = route.request().postData()!;
    return route.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
  const path = sessions + '/' + id + '/sql';
  await page.route(path, (route) => {
    const body = route.request().postDataJSON();
    sent.push(body);
    if (body.sql === 'select fail')
      return route.fulfill({ status: 400, json: { error: 'bad_request' } });
    return route.fulfill({
      json: {
        name: 'result_' + sent.length,
        duration_ms: 17,
        columns: [{ name: 'price', type: 'number' }],
        rows: body.sql === 'select 0' ? [] : [[sent.length]],
      },
    });
  });
  await page.goto('/exploration');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await button('sales').click();
  await button('SQL').click();
  const field = page.getByRole('textbox', { name: 'SQL-запрос', exact: true });
  await expect(page.getByText('sales', { exact: true }).last()).toBeVisible();
  await field.fill('select o from orders o');
  await field.press('Home');
  for (let i = 0; i < 8; i++) await field.press('ArrowRight');
  await field.press('.');
  await expect(page.getByRole('option', { name: 'price · numeric · Сумма заказа' })).toBeVisible();
  await field.press('Enter');
  await expect(field).toHaveValue('select o."price" from orders o');
  await field.fill("select @value::text; select ';'");
  await page.getByLabel('@value', { exact: true }).fill('Пример');
  await button('Форматировать').click();
  await expect(field).toHaveValue("SELECT @value::text; SELECT ';'");
  await expect(page.locator('[data-language=postgres] [data-token=keyword]').first()).toBeVisible();
  await field.fill('SELECT @value::text; SELECT @secret_token');
  await button('Выполнить').click();
  await expect(page.getByRole('alert')).toContainText('secret_token');
  await field.focus();
  await field.evaluate((input: HTMLTextAreaElement) => input.setSelectionRange(0, 19));
  await field.press('Control+Enter');
  await expect(page.getByText('17 мс')).toBeVisible();
  expect(sent).toEqual([
    {
      kind: 'postgres',
      connection: 'sales',
      sql: 'SELECT @value::text',
      params: { value: 'Пример' },
    },
  ]);
  await page.getByLabel('Место выполнения').selectOption('duckdb');
  await field.fill('select * from res');
  await page.getByRole('option', { name: 'result_1' }).click();
  await expect(field).toHaveValue('select * from "result_1"');
  await field.fill('select * from "result_1"; select $value::varchar');
  await button('Выполнить').click();
  await expect(page.getByRole('cell', { name: '3' })).toBeVisible();
  await page.getByRole('cell', { name: '3' }).getByRole('button').click();
  await expect(button('Карточка записи')).toBeVisible();
  await button('Колонка price').click();
  await page.getByRole('combobox', { name: 'Действие', exact: true }).selectOption('rename');
  await page.getByLabel('Новое имя').fill('Цена');
  await page.getByRole('dialog').getByRole('button', { name: 'Применить' }).click();
  await button('Запрос 1').click();
  await expect(button('Колонка price')).toBeVisible();
  await button('Запрос 2').click();
  await expect(button('Колонка Цена')).toBeVisible();
  await button('График').click();
  const kind = page.getByLabel('Вид графика');
  await kind.selectOption('stat');
  await button('Запрос 1').click();
  await expect(kind).toHaveValue('kpi');
  await button('Запрос 2').click();
  await expect(kind).toHaveValue('stat');
  await button('Таблица').click();
  await button('Запрос 1').click();
  await expect(page.getByRole('cell', { name: '2' })).toBeVisible();
  await expect(button('Карточка записи')).toHaveCount(0);
  await expect(page.locator('[data-language=duckdb] [data-token=keyword]').first()).toBeVisible();
  await field.focus();
  await expect(field).toBeFocused();
  await checkThemes(page, '669');
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  await page.reload();
  await expect(field).toHaveValue('select * from "result_1"; select $value::varchar');
  await expect(page.getByLabel('$value', { exact: true })).toHaveValue('Пример');
  expect(sent).toHaveLength(3);
  await field.fill('select $api_key::varchar, $value::varchar');
  const secret = page.getByLabel('$api_key', { exact: false });
  await expect(secret).toHaveAttribute('type', 'password');
  await secret.fill('private-test-value');
  await page.getByLabel('$value', { exact: true }).fill('публичное');
  await expect.poll(() => saved).toContain('публичное');
  expect(saved).not.toContain('private-test-value');
  await button('Выполнить').click();
  await expect.poll(() => sent.at(-1)?.params.api_key).toBe('private-test-value');
  await expect(button('Скачать')).toBeVisible();
  await button('Новая вкладка').click();
  await button('Вкладка 1').click();
  await expect(secret).toHaveValue('');
  await expect(page.getByText(/Ответ устарел/)).toBeVisible();
  await expect(button('Скачать')).toHaveCount(0);
  await field.fill('select fail');
  await button('Выполнить').click();
  await expect(page.getByRole('region', { name: 'Результат' }).getByRole('alert')).toBeVisible();
  await field.fill('select 0');
  await button('Выполнить').click();
  await expect(page.getByText('В таблице нет строк.')).toBeVisible();
  let hold!: (route: Route) => void;
  const waiting = new Promise<Route>((resolve) => {
    hold = resolve;
  });
  await page.route(path, hold, { times: 1 });
  await button('Выполнить').click();
  await expect(page.getByText('Выполняем запрос…')).toBeVisible();
  await button('Отменить').click();
  await expect(page.getByText('Выполнение отменено.')).toBeVisible();
  await (await waiting).abort();
});

function holdRequest(page: Page, path: string) {
  return new Promise<Route>((resolve) => {
    void page.route(path, resolve, { times: 1 });
  });
}

test('Личная библиотека SQL и повтор без снимка', async ({ page }) => {
  await session(page, 'viewer');
  const library: unknown[] = [];
  const sent: unknown[] = [];
  let saved = 'null';
  await page.route(draft, (route) => {
    if (route.request().method() === 'PUT') saved = route.request().postData()!;
    return route.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route('**/api/v1/exploration-sql-library', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: library });
    const entry = route.request().postDataJSON();
    library.push(entry);
    return route.fulfill({ status: 201, json: entry });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
  await page.route(sessions + '/' + id + '/sql', (route) => {
    sent.push(route.request().postDataJSON());
    return route.fulfill({ status: 404, json: { error: 'not_found' } });
  });
  const sql = 'select @amount::int';
  const query = { kind: 'postgres', connection: 'sales', sql, params: { amount: '42' } };
  const item = {
    ...query,
    id,
    exploration_id: id,
    schema: '',
    table: '',
    row_limit: 100,
    started_at: '2026-12-29T11:00:00Z',
    duration_ms: 19,
    rows: 1,
    bytes: 64,
    status: 'success',
    error_code: '',
    available: false,
  };
  const history = '**/api/v1/exploration-history*';
  await page.route(history, (route) => {
    const q = new URL(route.request().url()).searchParams.get('q');
    if (q === 'token') return route.fulfill({ json: [{ ...item, sql: 'select @token, @amount' }] });
    return route.fulfill({ json: q === 'amount' ? [item] : [] });
  });
  const pending = holdRequest(page, history);
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const field = page.getByRole('textbox', { name: 'SQL-запрос', exact: true });
  const name = page.getByLabel('Название', { exact: true });
  await page.goto('/exploration');
  await button('SQL').click();
  await button('Чтение таблицы').click();
  await button('SQL').click();
  await page.getByLabel('Место выполнения').selectOption('duckdb');
  await field.fill('select $n, $token');
  await page.getByLabel('$n', { exact: true }).fill('7');
  await page.getByLabel('$token').fill('private-test-value');
  await field.evaluate((input: HTMLTextAreaElement) => input.setSelectionRange(7, 9));
  await button('Библиотека SQL').click();
  await expect(page.getByText('Библиотека пуста.')).toBeVisible();
  await name.fill('Параметр');
  await button('Сохранить фрагмент').click();
  await expect(button('Вставить')).toBeVisible();
  await name.fill('Сводка');
  await button('Сохранить запрос').click();
  await expect(button('Открыть')).toBeVisible();
  expect(library).toEqual([
    { name: 'Параметр', type: 'snippet', sql: '$n' },
    { name: 'Сводка', type: 'query', kind: 'duckdb', sql: 'select $n, $token', params: { n: '7' } },
  ]);
  await checkThemes(page, '6610lib');
  await field.fill('select 1 + 2');
  await field.evaluate((input: HTMLTextAreaElement) => input.setSelectionRange(7, 8));
  await button('Вставить').click();
  await expect(field).toHaveValue('select $n + 2');
  await button('Библиотека SQL').click();
  await button('Открыть').click();
  await expect(field).toHaveValue('select $n, $token');
  await expect(page.getByLabel('$n', { exact: true })).toHaveValue('7');
  await expect(page.getByLabel('$token')).toHaveValue('');
  expect(sent).toHaveLength(0);
  await button('История').click();
  await expect(page.getByText('Загружаем историю…')).toBeVisible();
  await (await pending).fulfill({ json: [] });
  await expect(page.getByText('Нет выполнений.')).toBeVisible();
  const search = page.getByLabel('Поиск в истории');
  await search.fill('amount');
  await expect(button('Повторить запуск')).toBeVisible();
  await search.press('Tab');
  await expect(button('Повторить запуск')).toBeFocused();
  await checkThemes(page, '6610');
  await button('Повторить запуск').click();
  await expect(page.getByRole('region', { name: 'Результат' }).getByRole('alert')).toBeVisible();
  expect(sent).toEqual([{ ...query, exploration_id: id }]);
  await button('История').click();
  await search.fill('token');
  await expect(page.getByText('select @token, @amount')).toBeVisible();
  await button('Повторить запуск').click();
  await expect(field).toHaveValue('select @token, @amount');
  expect(sent).toHaveLength(1);
  await page.getByLabel('@token').fill('new-test-value');
  await button('Выполнить').click();
  await expect
    .poll(() => sent.at(-1))
    .toEqual({
      ...query,
      exploration_id: id,
      sql: 'select @token, @amount',
      params: { amount: '42', token: 'new-test-value' },
    });
  await expect.poll(() => saved).toContain('select @token, @amount');
  expect(saved).not.toContain('test-value');
});

test('Запоздалый ответ библиотеки не попадает в другую учётную запись', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  const path = '**/api/v1/exploration-sql-library';
  await page.route(path, (r) => r.fulfill({ json: [] }));
  const pending = holdRequest(page, path);
  const open = async () => {
    await page.getByRole('button', { name: 'SQL', exact: true }).click();
    await page.getByRole('button', { name: 'Библиотека SQL' }).click();
  };
  const profile = page.waitForResponse('**/api/v1/auth/me');
  await page.goto('/exploration');
  await open();
  const first = await pending;
  const me = await (await profile).json();
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        ...me,
        id: '00000000-0000-4000-8000-000000000003',
        login: 'other',
        csrf_token: 'other',
      },
    }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByRole('button', { name: 'Чтение таблицы' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await open();
  await expect(page.getByText('Библиотека пуста.')).toBeVisible();
  await first.fulfill({ json: [{ type: 'snippet', name: 'Чужой запрос', sql: 'select 42' }] });
  await expect(page.getByText('Чужой запрос')).toHaveCount(0);
});

test('Набор с параметрами и итоговая таблица конкретного запуска', async ({ page }) => {
  await session(page, 'viewer');
  const older = '10000000-0000-4000-8000-000000000001';
  const recent = '20000000-0000-4000-8000-000000000001';
  let saved = 'null';
  const sent: string[] = [];
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
  await page.route(sessions + '/' + id + '/execute', (r) => {
    sent.push(r.request().postData()!);
    if (sent.length === 1)
      return r.fulfill({
        body: raw.replace('{', '{"warning":"Использован последний успешный результат.",'),
        contentType: 'application/json',
      });
    if (sent.length === 3) return r.fulfill({ status: 410, json: { error: 'result_expired' } });
    if (sent.length === 4) return r.fulfill({ status: 404, json: { error: 'not_found' } });
    return r.fulfill({ body: raw, contentType: 'application/json' });
  });
  const catalog = '**/api/v1/datasets?*';
  await page.route(catalog, (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [{ id, name: 'Продажи', published: true, level: 'use' }],
      },
    }),
  );
  const pending = holdRequest(page, catalog);
  const dataset = {
    version: 3,
    tables: ['summary', 'details'],
    parameters: [
      { name: 'amount', type: 'integer', required: true, has_default: false },
      { name: 'active', type: 'boolean', required: true, has_default: false },
      { name: 'area', type: 'string', required: true, has_default: true },
      { name: 'token', type: 'string', required: true, has_default: false },
    ],
  };
  await page.route('**/api/v1/datasets/' + id + '/source*', (r) => r.fulfill({ json: dataset }));
  const run = { report_title: 'Сводка заказов', mode: 'file', state: 'succeeded', artifacts: [] };
  const tables = [
    { id: older, name: 'summary', export_node: 'out' },
    { id, name: 'details', export_node: 'out' },
  ];
  await page.route('**/api/v1/runs?*', (r) =>
    r.fulfill({
      json: {
        total: 2,
        items: [
          { ...run, id: recent, created_at: '2026-12-29T11:00:00Z' },
          { ...run, id: older, created_at: '2026-12-28T11:00:00Z', result_tables: tables },
        ],
      },
    }),
  );
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const field = (name: string) => page.getByRole('combobox', { name });
  const result = page.getByRole('region', { name: 'Результат', exact: true });
  const cell = result.getByRole('cell', { name: '9007199254740993' });
  await page.goto('/exploration');
  await button('Набор данных').click();
  await expect(page.getByText('Загружаем наборы…')).toBeVisible();
  await (await pending).fallback();
  await field('Набор данных').selectOption(id);
  await field('Таблица · версия 3').selectOption('details');
  await page.getByLabel('amount ·').fill('9007199254740993');
  await field('active ·').selectOption('false');
  await page.getByLabel('token ·').fill('private-input');
  await page.getByLabel('token ·').press('Tab');
  await expect(button('Выполнить')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(cell).toBeVisible();
  await expect(result.getByText('Использован последний успешный результат.')).toBeVisible();
  expect(sent[0]).toContain('"amount":9007199254740993');
  expect(JSON.parse(sent[0]!)).toEqual({
    kind: 'dataset',
    dataset_id: id,
    version: 3,
    table: 'details',
    dataset_params: {
      amount: Number('9007199254740993'),
      active: false,
      token: 'private-input',
    },
  });
  await expect.poll(() => saved).toContain('9007199254740993');
  expect(saved).not.toContain('private-input');
  await checkThemes(page, '6611dataset');
  await button('Новая вкладка').click();
  await button('Запуск отчёта').click();
  await field('Запуск отчёта').selectOption(recent);
  await expect(page.getByText('В этом запуске нет доступных итоговых таблиц.')).toBeVisible();
  await field('Запуск отчёта').selectOption(older);
  await field('Итоговая таблица').selectOption(id);
  await field('Итоговая таблица').press('Tab');
  await expect(button('Выполнить')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(cell).toBeVisible();
  expect(JSON.parse(sent[1]!)).toEqual({
    kind: 'run',
    run_id: older,
    artifact_id: id,
    table: 'details',
  });
  await checkThemes(page, '6611run');
  await button('Выполнить').click();
  await expect(result.getByRole('alert')).toContainText('истёк');
  await expect(cell).toHaveCount(0);
  await button('Выполнить').click();
  await expect(result.getByRole('alert')).toContainText('недоступен');
  await expect(cell).toHaveCount(0);
  await button('Вкладка 1').click();
  await expect(page.getByLabel('amount ·')).toHaveValue('9007199254740993');
  await expect(page.getByLabel('token ·')).toHaveValue('');
  await expect(cell).toBeVisible();
  await page.route('**/api/v1/datasets/' + id + '/source*', (r) =>
    r.fulfill({ status: 404, json: { error: 'not_found' } }),
  );
  await button('Вкладка 2').click();
  await button('Вкладка 1').click();
  await expect(page.getByRole('alert').filter({ hasText: 'Объект недоступен.' })).toBeVisible();
  await expect(cell).toHaveCount(0);
});

test('Смена пользователя отклоняет запоздалый каталог запусков', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  const path = '**/api/v1/runs?*';
  await page.route(path, (r) => r.fulfill({ json: { total: 0, items: [] } }));
  const pending = holdRequest(page, path);
  const profile = page.waitForResponse('**/api/v1/auth/me').then((r) => r.json());
  await page.goto('/exploration');
  const open = page.getByRole('button', { name: 'Запуск отчёта' });
  await open.click();
  const first = await pending;
  const me = await profile;
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
        ...me,
        id: '00000000-0000-4000-8000-000000000003',
        login: 'other',
        csrf_token: 'other',
      },
    }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(open).toHaveAttribute('aria-pressed', 'false');
  await open.click();
  await expect(page.getByText('Нет доступных запусков отчётов.')).toBeVisible();
  await first.fulfill({
    json: {
      total: 1,
      items: [
        {
          id,
          report_title: 'Чужой отчёт',
          created_at: '2026-12-28T11:00:00Z',
          mode: 'file',
          state: 'succeeded',
          artifacts: [],
        },
      ],
    },
  });
  await expect(page.getByText('Чужой отчёт', { exact: false })).toHaveCount(0);
});

test('Панель из каталога и действие второго повтора сохраняют фильтры и вкладки', async ({
  page,
}) => {
  await session(page, 'viewer');
  const name = 'Заказы по регионам';
  const board = {
    version: 1,
    name,
    items: [{ group: { id: 'g', repeat: 'region', panels: ['orders'] } }, { panel: 'note' }],
    tabs: [],
    titles: { orders: 'Заказы' },
    data_panels: ['orders'],
    filters: [
      { id: 'region', type: 'multi', scope: 'dashboard', depends_on: ['product'] },
      { id: 'product', type: 'text', scope: 'dashboard' },
    ],
    options: { region: ['Запад', 'Восток'] },
    option_warnings: {},
  };
  const sent: unknown[] = [];
  let saved = JSON.stringify({ schema_version: 2, tabs: [{ id: 'tab1', title: 'Мой запрос' }] });
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
  await page.route(sessions + '/' + id + '/execute', (r) => {
    sent.push(r.request().postDataJSON());
    if (sent.length === 2) return r.fulfill({ status: 404, json: { error: 'not_found' } });
    return r.fulfill({ body: raw, contentType: 'application/json' });
  });
  const catalog = '**/api/v1/dashboards*';
  await page.route(catalog, (r) => {
    expect(new URL(r.request().url()).searchParams.get('published')).toBe('true');
    return r.fulfill({ json: { items: [{ id, name, level: 'view', description: '' }], total: 1 } });
  });
  let start!: (r: Route) => void;
  const loading = new Promise<Route>((resolve) => {
    start = resolve;
  });
  await page.route(catalog, start, { times: 1 });
  const path = '/dashboards/' + id;
  await page.route('**/api/v1' + path + '/view', (r) => {
    const { repeat, panels } = r.request().postDataJSON();
    const rows = [['Открыть ' + repeat?.value]];
    const orders = {
      visualization: { kind: 'table', columns: ['Регион'], rows },
      data: { columns: [{ name: 'Регион', type: 'string' }], rows },
      actions: [{ kind: 'explore', column: 'Регион' }],
    };
    return r.fulfill({ json: { ...board, panels: panels.includes('orders') ? { orders } : {} } });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const cell = page.getByRole('cell', { name: '9007199254740993' });
  await page.goto('/exploration');
  await button('Панель дашборда').click();
  await expect(page.getByText('Загружаем дашборды…')).toBeVisible();
  await (await loading).fulfill({ json: { items: [], total: 0 } });
  await expect(page.getByText('Нет доступных дашбордов.')).toBeVisible();
  await button('Набор данных').click();
  await button('Панель дашборда').click();
  await page.getByRole('combobox', { name: 'Дашборд' }).selectOption(id);
  const panel = page.getByRole('combobox', { name: 'Панель · версия 1' });
  await panel.selectOption({ label: 'Заказы · Восток' });
  await expect(panel.getByRole('option', { name: 'note' })).toHaveCount(0);
  const product = page.getByLabel('product', { exact: true });
  const changing = new Promise<Route>((resolve) => {
    start = resolve;
  });
  await page.route('**/api/v1' + path + '/view', start, { times: 1 });
  await product.pressSequentially('ч');
  const pending = await changing;
  await expect(panel.getByRole('option', { name: 'Заказы · Восток' })).toHaveCount(0);
  await product.pressSequentially('ай');
  await pending.fallback();
  await expect(button('Выполнить')).toBeEnabled();
  await button('Выполнить').press('Enter');
  await expect(cell).toBeVisible();
  const selection = {
    kind: 'dashboard',
    dashboard_id: id,
    version: 1,
    panel_id: 'orders',
    filters: { product: 'чай' },
    repeat: { id: 'region', value: 'Восток' },
  };
  expect(sent).toEqual([selection]);
  await checkThemes(page, '6612panel');
  await page.setViewportSize({ width: 1280, height: 800 });
  await button('Выполнить').click();
  await expect(cell).toHaveCount(0);
  await expect.poll(() => sent.length).toBe(2);
  await expect(
    page.getByRole('region', { name: 'Результат', exact: true }).getByRole('alert'),
  ).toBeVisible();
  await page.goto(path + '?filters=' + encodeURIComponent(JSON.stringify(selection.filters)));
  await button('Открыть Восток').press('Enter');
  await expect(page).toHaveURL('/exploration');
  await expect(cell).toBeVisible();
  await expect(button('Мой запрос')).toBeVisible();
  expect(sent).toEqual([selection, selection, selection]);
});

for (const source of [
  {
    name: 'Prometheus',
    fields: { PromQL: 'up{job="${job}"}', Параметры: 'job=api\nstart=100\nend=200\nstep=15' },
    table: 'up{job="${job}"}',
    params: { job: 'api', start: '100', end: '200', step: '15' },
  },
  {
    name: 'Grafana',
    fields: { Оповещения: 'history', Параметры: 'limit=10' },
    table: 'history',
    params: { limit: '10' },
  },
  {
    name: 'Zabbix',
    fields: {
      'Запрос Zabbix': '{"method":"problem.get","params":{"limit":"${n}"}}',
      Параметры: 'n=5',
    },
    table: '{"method":"problem.get","params":{"limit":"${n}"}}',
    params: { n: '5' },
  },
  {
    name: 'HTTP',
    fields: { 'Путь GET': '/v1/orders', Параметры: 'page=1' },
    table: '/v1/orders',
    params: { page: '1' },
  },
  {
    name: 'Jira',
    fields: { JQL: 'project = SLA', Параметры: 'fields=summary,status\nstartAt=10' },
    table: 'project = SLA',
    params: { fields: 'summary,status', startAt: '10' },
  },
  {
    name: 'Metabase',
    fields: { 'UUID карточки': id, Параметры: 'region=Восток' },
    table: id,
    params: { region: 'Восток' },
  },
  {
    name: 'AppMetrica',
    fields: {
      'ID приложений': '17',
      Метрики: 'ym:s:users',
      'Начало периода': '2026-12-01',
      'Конец периода': '2026-12-25',
      Параметры: 'dimensions=ym:s:date',
    },
    table: 'data',
    params: {
      ids: '17',
      metrics: 'ym:s:users',
      date1: '2026-12-01',
      date2: '2026-12-25',
      dimensions: 'ym:s:date',
    },
  },
]) {
  test(source.name + ' без SQL и повтор после удаления снимка', async ({ page }) => {
    await session(page, 'editor');
    let saved = 'null';
    await page.route(draft, (r) => {
      if (r.request().method() === 'PUT') {
        saved = r.request().postData()!;
        expect(saved).not.toContain('private-input');
      }
      return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
    });
    await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
    await page.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
    const { name, table, params } = source;
    const query = { kind: name.toLowerCase(), connection: 'sales', table, params };
    const replay = name === 'Metabase' ? { ...query, params: { 'a=b': 'A\nzone=B' } } : query;
    let expected: typeof replay = query;
    const items = [
      { kind: query.kind, name: query.connection },
      { kind: 'postgres', name: 'warehouse' },
    ];
    await page.route('**/api/v1/connections*', (r) =>
      r.fulfill({ json: { items, total: items.length } }),
    );
    const execute = sessions + '/' + id + '/execute';
    await page.route(execute, (r) => {
      expect(r.request().postDataJSON()).toEqual(expected);
      return r.fulfill({ body: raw, contentType: 'application/json' });
    });
    await page.route('**/api/v1/exploration-history*', (r) =>
      r.fulfill({
        json: [
          {
            ...replay,
            id,
            schema: '',
            row_limit: 100,
            started_at: '2026-12-29T11:00:00Z',
            duration_ms: 20,
            rows: 1,
            bytes: 64,
            status: 'success',
            error_code: '',
            available: false,
          },
        ],
      }),
    );
    const button = (name: string) => page.getByRole('button', { name, exact: true });
    const field = (name: string) => page.getByLabel(name);
    const cell = page.getByRole('cell', { name: '9007199254740993' });
    await page.goto('/exploration');
    await button(name).press('Enter');
    await button(query.connection).press('Enter');
    await expect(button('warehouse')).toHaveCount(0);
    await expect(field('Подключение')).toHaveValue(query.connection);
    if (name === 'HTTP') {
      await field('Путь GET').fill('https://example.test/?token=private-input');
      await expect(button('Выполнить')).toBeDisabled();
    }
    for (const [label, value] of Object.entries(source.fields)) {
      if (label === 'Оповещения') await field(label).selectOption(value);
      else await field(label).fill(value);
    }
    if (name === 'Prometheus') {
      await button('Grafana').click();
      await expect(field('Подключение')).toHaveValue('');
      await expect(field('Параметры')).toHaveValue('');
      await expect(field('Оповещения')).toHaveValue('active');
      await button(name).click();
      await expect(field('Параметры')).toHaveValue(source.fields.Параметры);
    }
    await field('Параметры').fill('token=private-input');
    await expect(button('Выполнить')).toBeDisabled();
    await expect(page.getByText('Сохраняем…')).toHaveCount(0);
    await field('Параметры').fill(source.fields.Параметры);
    const pending = holdRequest(page, execute);
    await field('Параметры').press('Tab');
    await expect(button('Выполнить')).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.getByText('Читаем таблицу…')).toBeVisible();
    await (await pending).fulfill({ json: { ...JSON.parse(raw), rows: [] } });
    await expect(page.getByText('В таблице нет строк.')).toBeVisible();
    await button('Выполнить').click();
    await expect(cell).toBeVisible();
    await checkThemes(
      page,
      (['Jira', 'Metabase', 'AppMetrica'].includes(name) ? '6613' : '6614') + name,
    );
    await button('На весь экран').click();
    await page.keyboard.press('Escape');
    await expect(button('На весь экран')).toBeFocused();
    await button('История').click();
    expected = replay;
    await button('Повторить запуск').press('Enter');
    await expect(cell).toBeVisible();
    await page.route(execute, (r) => {
      expect(r.request().postDataJSON()).toEqual(replay);
      return r.fulfill({ status: 404, json: { error: 'not_found' } });
    });
    await button('Выполнить').click();
    await expect(page.getByRole('region', { name: 'Результат' }).getByRole('alert')).toBeVisible();
    await expect(cell).toHaveCount(0);
    await button('Вкладка 1').click();
    await expect(cell).toHaveCount(0);

    for (const [label, value] of Object.entries(source.fields))
      await expect(field(label)).toHaveValue(value);
  });
}

test('Файл и вставка из Excel, очистка и повтор с новым вводом', async ({ page }) => {
  await session(page, 'viewer');
  let saved = 'null';
  const sent: string[] = [];
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    expect(saved).not.toMatch(/private|9007199254740993/);
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id, (r) => r.fulfill({ status: 204 }));
  await page.route('**/api/v1/exploration-history*', (r) =>
    r.fulfill({
      json: [
        {
          id,
          kind: 'file',
          table: 'tsv',
          exploration_id: id,
          started_at: '2026-12-29T11:00:00Z',
          rows: 1,
          bytes: 50,
          duration_ms: 2,
          status: 'success',
          error_code: '',
          available: true,
        },
      ],
    }),
  );
  const path = sessions + '/' + id + '/files?*';
  await page.route(path, (r) => {
    const req = r.request();
    expect(req.headers()['content-type']).toBe('application/octet-stream');
    const query = new URL(req.url()).search;
    sent.push(query, req.postDataBuffer()!.toString());
    if (query === '?format=csv') return r.fulfill({ json: { ...JSON.parse(raw), rows: [] } });
    return r.fulfill({ body: raw, contentType: 'application/json' });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const upload = button('Загрузить');
  const input = page.getByLabel('Выберите файл CSV');
  const paste = page.getByLabel('Вставьте таблицу из Excel');
  const cell = page.getByRole('cell', { name: '9007199254740993' });
  await page.goto('/exploration');
  await button('Файл или вставка').press('Enter');
  await expect(upload).toBeDisabled();
  for (const format of ['csv', 'xlsx', 'json', 'parquet']) {
    const data = 'private-' + format;
    await input.setInputFiles({
      name: 'private.' + format.toUpperCase(),
      mimeType: 'application/octet-stream',
      buffer: Buffer.from(data),
    });
    await input.press('Tab');
    await expect(upload).toBeFocused();
    await upload.press('Enter');
    if (format === 'csv') await expect(page.getByText('В таблице нет строк.')).toBeVisible();
    else await expect(cell).toBeVisible();
    await expect(upload).toBeDisabled();
    expect(sent.splice(0)).toEqual(['?format=' + format, data]);
  }
  await checkThemes(page, '6615file');
  await page.getByLabel('Способ загрузки').selectOption('tsv');
  const text = 'Группа\tЗаказ\nprivate\t23';
  await paste.fill(text);
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  expect(saved).toContain('"format":"tsv"');
  const pending = holdRequest(page, path);
  await upload.click();
  await expect(page.getByText('Читаем таблицу…')).toBeVisible();
  await (await pending).fulfill({ status: 413, json: { error: 'body_too_large' } });
  await expect(page.getByText(/превышает допустимый размер/)).toBeVisible();
  await paste.fill(text);
  await upload.click();
  await expect(cell).toBeVisible();
  expect(sent.splice(0)).toEqual(['?format=tsv', text]);
  await checkThemes(page, '6615paste');
  await button('Завершить сессию').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Завершить сессию' }).click();
  await expect(page.getByText(/Сессия завершена/)).toBeVisible();
  await expect(paste).toHaveValue('');
  await button('История').click();
  await button('Повторить запуск').press('Enter');
  await expect(paste).toHaveValue('');
  await expect(upload).toBeDisabled();
  await expect(cell).toHaveCount(0);
  await paste.fill(text + '4');
  await upload.click();
  await expect(cell).toBeVisible();
  expect(sent).toEqual(['?format=tsv&exploration_id=' + id, text + '4']);
});

test('Конструктор продолжает результат SQL, сохраняет шаги и историю вкладки', async ({ page }) => {
  await session(page, 'viewer');
  let saved = 'null';
  const sent: { kind: string; sql: string }[] = [];
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
  await page.route(sessions + '/' + id, (r) => r.fulfill({ status: 204 }));
  let release: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(sessions + '/' + id + '/sql', async (r) => {
    sent.push(r.request().postDataJSON());
    const n = sent.length;
    if (n === 3) await wait;
    if (n === 5) return r.fulfill({ status: 400, json: { error: 'bad_request' } });
    return r.fulfill({
      json: {
        name: 'result_' + n,
        columns: [{ name: 'price', type: 'integer' }],
        rows: n === 3 ? [] : [[n]],
      },
    });
  });
  await page.goto('/exploration');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const combo = (name: string) => page.getByRole('combobox', { name, exact: true });
  await button('SQL').click();
  await combo('Место выполнения').selectOption('duckdb');
  const original = 'select 1 as price; select 2 as price';
  await field('SQL-запрос').fill(original);
  await button('Выполнить').click();
  await expect(page.getByRole('cell', { name: '2' })).toBeVisible();
  await button('Конструктор').press('Enter');
  await combo('Результат').selectOption('result_1');
  await button('Применить источник').click();
  await combo('Новый шаг').selectOption('filter');
  await button('Добавить шаг').click();
  await field('Значение').fill('1');
  await button('Добавить группу').click();
  await field('Значение').last().fill('2');
  await button('Применить шаг').click();
  await combo('Новый шаг').selectOption('limit');
  await button('Добавить шаг').click();
  await field('Число строк').fill('5');
  await button('Применить шаг').click();
  await button('Изменить шаг 2').click();
  await field('Число строк').fill('7');
  await button('Применить шаг').click();
  await page.getByText('Показать SQL').click();
  const code = page.locator('details pre');
  await expect(code).toContainText('LIMIT 7');
  await button('Отменить').click();
  await expect(code).toContainText('LIMIT 5');
  await button('Новая вкладка').click();
  await button('Конструктор').click();
  await expect(button('Применить источник')).toBeVisible();
  await button('Вкладка 1').click();
  await button('Повторить').click();
  await page.getByText('Показать SQL').click();
  await expect(code).toContainText('LIMIT 7');
  await button('Предпросмотр шага 1 · Фильтр').click();
  await expect(page.getByText('Выполняем запрос…')).toBeVisible();
  release!();
  await expect(page.getByText('В таблице нет строк.')).toBeVisible();
  expect(sent[2]).toMatchObject({ kind: 'duckdb', params: { p1: '1', p2: '2' } });
  expect(sent[2]!.sql).toContain('"result_1"');
  expect(sent[2]!.sql).not.toContain('LIMIT');
  await button('Открыть в SQL').press('Enter');
  await expect(field('SQL-запрос')).toHaveValue(/LIMIT 7/);
  await expect(field('$p1')).toHaveValue('1');
  await field('SQL-запрос').fill('select 99');
  await button('Вкладка 1').click();
  await expect(page.getByText('В таблице нет строк.')).toBeVisible();
  await button('Выполнить').click();
  await expect(page.getByRole('cell', { name: '4' })).toBeVisible();
  expect(sent[3]!.sql).toContain('LIMIT 7');
  await checkThemes(page, '6616builder');
  await button('Выполнить').click();
  await expect(page.getByRole('alert')).toBeVisible();
  await button('SQL').click();
  await expect(field('SQL-запрос')).toHaveValue(original);
  await button('Конструктор').click();
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  await page.reload();
  await button('Выполнить').click();
  await expect(page.getByRole('cell', { name: '6' })).toBeVisible();
  expect(sent[5]).toEqual(sent[3]);
  await button('Завершить сессию').click();
  await page.getByRole('dialog').getByText('Завершить сессию', { exact: true }).click();
  await expect(page.getByText(/Результат недоступен/)).toBeVisible();
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  expect(saved).not.toContain('"rows"');
  await page.reload();
  await expect(button('Изменить шаг 2')).toBeVisible();
  await expect(button('Выполнить')).toBeDisabled();
  expect(sent).toHaveLength(6);
});

test('Конструктор выполняет запрос в PostgreSQL и не сохраняет секреты фильтров', async ({
  page,
}) => {
  await session(page, 'viewer');
  let saved = 'null';
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route('**/api/v1/exploration-catalog?connection=sales', (r) =>
    r.fulfill({
      json: {
        database: 'sales',
        objects: [
          {
            schema: 'public',
            name: 'orders',
            kind: 'table',
            columns: [{ name: 'api_token', type: 'text' }],
          },
        ],
      },
    }),
  );
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/sql', (r) => {
    expect(r.request().postDataJSON()).toEqual({
      kind: 'postgres',
      connection: 'sales',
      params: { secret_p1: 'private-value' },
      sql: 'SELECT * FROM "public"."orders"\nWHERE ("api_token" = @secret_p1)',
    });
    return r.fulfill({ body: raw, contentType: 'application/json' });
  });
  await page.goto('/exploration');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await button('Конструктор').click();
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  await page.getByLabel('Таблица', { exact: true }).fill('orders');
  await button('Применить источник').click();
  await page.getByRole('combobox', { name: 'Новый шаг' }).selectOption('filter');
  await button('Добавить шаг').click();
  await page.getByLabel('Колонка', { exact: true }).fill('api_token');
  await page.getByLabel(/^Значение/).fill('private-value');
  await button('Применить шаг').click();
  await button('Выполнить').click();
  await expect(page.getByRole('cell', { name: 'NULL' })).toBeVisible();
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  expect(saved).toContain('api_token');
  expect(saved).not.toContain('private-value');

  await button('Открыть в SQL').click();
  await expect(page.getByLabel('Подключение', { exact: true })).toHaveValue('sales');
  await expect(page.getByLabel('@secret_p1')).toHaveValue('');
  await button('Вкладка 1').click();
  await button('Удалить шаг 1').click();
  const add = async (kind: string) => {
    await page.getByRole('combobox', { name: 'Новый шаг' }).selectOption(kind);
    await button('Добавить шаг').click();
  };
  await add('join');
  await page.getByLabel('Таблица справа').fill('clients');
  await page.getByLabel('Ключ слева').fill('client_id');
  await page.getByLabel('Ключ справа').fill('id');
  await page.getByLabel('Колонка справа 1').fill('api_key');
  await page.getByLabel('Имя результата 1').fill('client_key');
  await button('Применить шаг').click();
  await add('filter');
  await page.getByLabel('Колонка', { exact: true }).fill('client_key');
  const secret = page.getByLabel(/^Значение/);
  await expect(secret).toHaveAttribute('type', 'password');
  await secret.fill('private-value');
  await button('Применить шаг').click();
  const pending = holdRequest(page, sessions + '/' + id + '/sql');
  await button('Выполнить').click();
  const request = await pending;
  expect(request.request().postDataJSON()).toMatchObject({
    kind: 'postgres',
    connection: 'sales',
    params: { secret_p1: 'private-value' },
    sql: expect.stringContaining('INNER JOIN "public"."clients"'),
  });
  await request.fulfill({ body: raw, contentType: 'application/json' });
  await button('Удалить шаг 1').click();
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  expect(saved).not.toContain('private-value');
  expect(saved).not.toContain('clients');
});

test('Конструктор соединяет задачи Jira и справочник Excel в DuckDB', async ({ page }) => {
  await session(page, 'editor');
  let saved = 'null';
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  const path = sessions + '/' + id;
  await page.route(path + '/resume', (r) => r.fulfill({ json: { id } }));
  await page.route('**/api/v1/connections*', (r) =>
    r.fulfill({ json: { items: [{ kind: 'jira', name: 'support' }], total: 1 } }),
  );
  await page.route(path + '/execute', (r) =>
    r.fulfill({
      json: {
        name: 'issues',
        columns: [
          { name: 'team', type: 'string' },
          { name: 'duedate', type: 'string' },
        ],
        rows: [
          ['A', '2026-12-10'],
          ['A', '2026-12-11'],
          ['B', '2026-12-30'],
        ],
      },
    }),
  );
  await page.route(path + '/files?*', (r) =>
    r.fulfill({
      json: {
        name: 'teams',
        columns: [
          { name: 'code', type: 'string' },
          { name: 'title', type: 'string' },
        ],
        rows: [
          ['A', 'Сервис'],
          ['B', 'Ops'],
        ],
      },
    }),
  );
  const sent: { kind: string; sql: string }[] = [];
  await page.route(path + '/sql', (r) => {
    sent.push(r.request().postDataJSON());
    if (sent.at(-1)!.sql.startsWith('WITH input AS'))
      return r.fulfill({
        json: {
          name: 'summary',
          columns: [
            { name: 'department', type: 'string' },
            { name: 'overdue', type: 'integer' },
          ],
          rows: [
            ['Ops', 0],
            ['Сервис', 2],
          ],
        },
      });
    return r.fulfill({ body: raw, contentType: 'application/json' });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const add = async (kind: string) => {
    await page.getByRole('combobox', { name: 'Новый шаг', exact: true }).selectOption(kind);
    await button('Добавить шаг').press('Enter');
  };
  await page.goto('/exploration');
  await button('Jira').click();
  await button('support').click();
  await field('JQL').fill('project = SLA');
  await button('Выполнить').click();
  await expect(page.getByRole('cell', { name: 'A', exact: true })).toHaveCount(2);
  await button('Файл или вставка').click();
  await page.getByRole('combobox', { name: 'Способ загрузки', exact: true }).selectOption('tsv');
  await page.getByLabel('Вставьте таблицу из Excel').fill('code\ttitle\nA\tСервис\nB\tOps');
  await button('Загрузить').click();
  await expect(page.getByRole('cell', { name: 'Сервис' })).toBeVisible();
  await button('Конструктор').click();
  await page.getByRole('combobox', { name: 'Результат', exact: true }).selectOption('issues');
  await button('Применить источник').click();
  await add('join');
  await page.getByRole('combobox', { name: 'Тип соединения', exact: true }).selectOption('LEFT');
  await page.getByRole('combobox', { name: 'Результат справа', exact: true }).selectOption('teams');
  await field('Ключ слева').fill('team');
  await field('Ключ справа').fill('code');
  await field('Колонка справа 1').fill('title');
  await field('Имя результата 1').fill('team');
  await expect(button('Применить шаг')).toBeDisabled();
  await field('Имя результата 1').fill('department');
  await checkThemes(page, '6617join');
  await button('Применить шаг').click();
  await add('window');
  await page.getByRole('combobox', { name: 'Функция', exact: true }).selectOption('RANK');
  await field('Разбить по').fill('department');
  await field('Сортировать по').fill('team');
  await field('Имя результата').fill('position');
  await button('Применить шаг').click();
  for (const [kind, label] of [
    ['subquery', 'Имя подзапроса'],
    ['cte', 'Имя CTE'],
  ] as const) {
    await add(kind);
    await field(label).fill(kind + '_data');
    await button('Применить шаг').click();
  }
  await button('Изменить шаг 4').click();
  await field('Имя CTE').fill('changed');
  await button('Применить шаг').click();
  await button('Отменить').click();
  await page.getByText('Показать SQL').click();
  const code = page.locator('details pre');
  await expect(code).toContainText('WITH "cte_data"');
  await expect(code).toContainText('"subquery_data"');
  await page.getByRole('button', { name: /Предпросмотр шага 1/ }).click();
  await expect(page.getByRole('cell', { name: 'NULL' })).toBeVisible();
  expect(sent[0]!.kind).toBe('duckdb');
  expect(sent[0]!.sql).toContain('LEFT JOIN "teams"');
  expect(sent[0]!.sql).not.toContain('RANK');
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  await page.reload();
  await button('Выполнить').click();
  await expect(page.getByRole('cell', { name: 'NULL' })).toBeVisible();
  expect(sent[1]!.sql).toContain('RANK() OVER');
  expect(sent[1]!.sql).toContain('WITH "cte_data"');
  await button('Открыть в пайплайне').press('Enter');
  const sql = page.getByRole('textbox', { name: 'SQL шага' });
  await expect(sql).toHaveValue(sent[1]!.sql);
  await button('Добавить шаг').click();
  const summary =
    "SELECT department, count(*) FILTER (WHERE duedate < '2026-12-29') AS overdue FROM input GROUP BY department ORDER BY department";
  await sql.fill(summary);
  await button('Удалить шаг').click();
  await button('Отменить').click();
  await expect(button('Шаг 2 · DuckDB')).toBeVisible();
  await button('Повторить').click();
  await expect(button('Шаг 2 · DuckDB')).toHaveCount(0);
  await button('Отменить').click();
  await button('Шаг 2 · DuckDB').click();
  await expect(sql).toHaveValue(summary);
  await checkThemes(page, '6618pipeline');
  await button('Шаг 1 · DuckDB').click();
  const first = holdRequest(page, path + '/sql');
  await button('Выполнить до шага').click();
  const pending = await first;
  await expect(page.getByText('Выполняем запрос…')).toBeVisible();
  await pending.fulfill({ json: { name: 'preview', columns: [], rows: [] } });
  await expect(page.getByText('В таблице нет строк.')).toBeVisible();
  await button('Выполнить пайплайн').click();
  await expect(button('Запрос 2')).toBeVisible();
  await expect(page.getByRole('row', { name: 'Сервис 2' })).toBeVisible();
  await expect(page.getByRole('row', { name: 'Ops 0' })).toBeVisible();
  expect(sent[2]!.sql).toEqual(sent[1]!.sql);
  expect(sent[3]!.sql).toContain('WITH input AS (SELECT * FROM "result")');
  expect(sent[3]!.sql).toContain(summary);
  const failure = holdRequest(page, path + '/sql');
  await button('Выполнить пайплайн').click();
  await (await failure).fulfill({ status: 400, json: {} });
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  await page.reload();
  await button('Шаг 2 · DuckDB').click();
  await expect(sql).toHaveValue(summary);
  expect(sent).toHaveLength(4);
  await button('Вкладка 1').click();
  await button('Изменить шаг 1').click();
  await field('Имя результата 1').fill('TEAM');
  await expect(button('Применить шаг')).toBeDisabled();
});

test('@UX05.04 Пайплайн передаёт результат PostgreSQL в DuckDB', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  const sent: { kind: string; sql: string }[] = [];
  await page.route(sessions + '/' + id + '/sql', (r) => {
    sent.push(r.request().postDataJSON());
    return r.fulfill({
      json: {
        name: 'stage_' + sent.length,
        columns: [{ name: 'n', type: 'integer' }],
        rows: sent.length === 1 ? Array.from({ length: 55 }, () => [1]) : [[2]],
      },
    });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.goto('/exploration');
  await button('Пайплайн').press('Enter');
  await button('Добавить шаг').click();
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  const sql = page.getByRole('textbox', { name: 'SQL шага' });
  await sql.fill('select 1 as n');
  await button('Добавить шаг').click();
  await sql.fill('select n + 1 as n from input');
  await button('Выполнить пайплайн').click();
  await expect(page.getByRole('cell', { name: '2' })).toBeVisible();
  expect(sent[0]).toMatchObject({ kind: 'postgres', connection: 'sales', sql: 'select 1 as n' });
  expect(sent[1]).toMatchObject({ kind: 'duckdb', sql: expect.stringContaining('FROM "stage_1"') });
  await button('Шаг 1 · PostgreSQL').click();
  await button('Далее').click();
  await button('Исходный JSON').click();
  await button('Таблица').click();
  await expect(button('Назад')).toBeEnabled();
  await button('Шаг 2 · DuckDB').click();
  await expect(page.getByRole('cell', { name: '2' })).toBeVisible();
  await button('Шаг 1 · PostgreSQL').click();
  await button('Удалить шаг').click();
  await button('Выполнить пайплайн').click();
  await expect(page.getByRole('alert')).toContainText('новый источник');
  expect(sent).toHaveLength(2);
});

test('@UX02.09 Графики одного результата сохраняют поля и выбор без строк', async ({ page }) => {
  await session(page, 'viewer');
  let saved = 'null',
    reads = 0;
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
  await page.route(sessions + '/' + id + '/execute', (r) => {
    reads++;
    return r.fulfill({
      json: {
        name: 'tmp_chart_42',
        columns: [
          { name: 'Город', type: 'string' },
          { name: 'Заказы', type: 'integer' },
          { name: reads === 3 ? 'Сумма' : 'Цена', type: 'number' },
        ],
        rows: [
          ['Омск', 4, 90],
          ['Тула', 2, 80],
        ],
      },
    });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const kind = page.getByLabel('Вид графика');
  const metric = page.getByRole('combobox', { name: 'Показатель', exact: true });
  const variant = page.getByRole('combobox', { name: 'Представление', exact: true });
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('orders');
  await button('Выполнить').click();
  await button('График').press('Enter');
  await expect(button('График')).toBeFocused();
  await kind.selectOption('bar');
  await metric.selectOption('Заказы');
  await page.emulateMedia({ forcedColors: 'active' });
  const values = page.locator('details').filter({ hasText: 'Значения графика' });
  await values.locator('summary').press('Enter');
  await expect(values.getByRole('row', { name: 'Омск 4' })).toBeVisible();
  await expect(values.getByRole('button')).toHaveCount(0);
  await page.emulateMedia({ forcedColors: 'none' });
  await button('Добавить график').click();
  await kind.selectOption('histogram');
  await metric.selectOption('Цена');
  await button('На весь экран').click();
  await expect(page.getByRole('dialog').getByRole('img', { name: /Гистограмма/ })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await checkThemes(page, '6622');
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  expect(saved).not.toMatch(/Омск|tmp_chart_42/);
  await button('Новая вкладка').click();
  await expect(button('Таблица')).toHaveAttribute('aria-pressed', 'true');
  await button('Вкладка 1').click();
  await expect(variant).toHaveValue('1');
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  await page.reload();
  await expect(button('График')).toHaveAttribute('aria-pressed', 'true');
  expect(reads).toBe(1);
  await button('Выполнить').click();
  await expect(variant).toHaveValue('1');
  await expect(kind).toHaveValue('histogram');
  await expect(metric).toHaveValue('Цена');
  await button('Выполнить').click();
  await expect(page.getByText(/График недоступен/)).toBeVisible();
  await metric.selectOption('Сумма');
  await expect(page.getByRole('img', { name: /Гистограмма/ })).toBeVisible();
  await variant.selectOption('0');
  await expect(kind).toHaveValue('bar');
  await expect(metric).toHaveValue('Заказы');
  await button('Удалить график').click();
  await expect(kind).toHaveValue('histogram');
  await button('Таблица').click();
  await expect(button('Колонка Город')).toBeVisible();
  expect(reads).toBe(3);
});

async function comparisonHistory(page: Page, rows = 2) {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  let runs = 0;
  await page.route(sessions + '**', (r) => {
    runs++;
    return r.abort();
  });
  const history = '**/api/v1/exploration-history';
  const entries = ['База', 'Итог', 'Отозвано', 'Истекло'].map((connection, i) => ({
    id: id.slice(0, -1) + i,
    connection,
    kind: 'postgres',
    sql: 'select private_column',
    started_at: '2026-03-0' + (i + 1) + 'T10:00:00Z',
    status: 'success',
    rows,
    bytes: 88,
    duration_ms: 2,
    available: i !== 3,
    error_code: '',
  }));
  await page.route(history + '*', (r) => {
    const q = new URL(r.request().url()).searchParams.get('q') ?? '';
    return r.fulfill({ json: entries.filter((e) => e.connection.includes(q)) });
  });
  return { history, entries, runs: () => runs };
}

test('@UX05.03 Точные суммы и повтор города в ключе', async ({ page }) => {
  const { history, entries } = await comparisonHistory(page, 4);
  const columns = [
    { name: 'Город', type: 'string' },
    { name: 'Отдел', type: 'string' },
    { name: 'Сумма', type: 'number' },
  ];
  const base = [
    ['Казань', 'А', '100000000.01'],
    ['Казань', 'Б', '0.00'],
    ['Москва', 'А', 100],
    ['Омск', 'А', '123456789012345.68'],
  ];
  const target = [
    ['Омск', 'А', '123456789012345.69'],
    ['Москва', 'А', 125],
    ['Казань', 'Б', '1.00'],
    ['Казань', 'А', '100000000.99'],
  ];
  await page.route(history + '/*/result', (r) =>
    r.fulfill({
      json: { columns, rows: r.request().url().includes(entries[0]!.id) ? base : target },
    }),
  );
  await page.goto('/exploration');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await button('История').click();
  await button('Выбрать базой').first().click();
  await page.getByLabel('Поиск в истории').fill('Итог');
  await button('Сравнить').click();
  const key = page.getByLabel('Добавить в ключ');
  await key.selectOption('Город');
  const conflicts = page.getByRole('table', { name: 'Повторяющиеся строки' });
  await expect(conflicts.getByRole('row')).toHaveCount(5);
  await expect(conflicts).not.toContainText('Москва');
  await expect(conflicts).toContainText('Казань');
  await expect(page.getByText(/удаление и добавление/)).toBeVisible();
  const rows = page.getByRole('table', { name: 'Различия строк' });
  await expect(rows).toHaveCount(0);
  await checkThemes(page, 'ux503conflict');
  await button('Сравнить суммы по ключу').press('Enter');
  await expect(rows.getByRole('row').filter({ hasText: 'Москва' })).toContainText('25 %');
  await expect(rows).toContainText('1,98');
  const pending = page.waitForEvent('download');
  await button('Скачать различия JSON').click();
  const file = JSON.parse(await readFile(await (await pending).path(), 'utf8'));
  expect(file.aggregation).toBe('sum');
  expect(file.rows).toContainEqual(expect.objectContaining({ key: ['Казань'], delta: '1.98' }));
  expect(file.rows).toContainEqual(
    expect.objectContaining({
      key: ['Омск'],
      before: { Город: 'Омск', Сумма: '123456789012345.68' },
      after: { Город: 'Омск', Сумма: '123456789012345.69' },
      delta: '0.01',
    }),
  );
  await button('Сравнить отдельные строки').click();
  await expect(conflicts).toBeVisible();
  await button('Сравнить суммы по ключу').click();
  await key.selectOption('Отдел');
  await expect(button('Сравнить отдельные строки')).toHaveCount(0);
  const changed = rows.getByRole('row').filter({ hasText: '100 000 000,01' });
  await expect(changed).toContainText('100 000 000,99');
  await expect(changed).toContainText('0,98');
  await expect(changed).toContainText('≈');
  await expect(
    rows.getByRole('row').filter({ hasText: 'Сумма = 0,00' }).getByRole('cell').nth(3),
  ).toHaveText('—');
  await changed.scrollIntoViewIfNeeded();
  await checkThemes(page, 'ux503');
  await key.selectOption('Сумма');
  await expect(page.getByText(/Сумма.*входит в ключ/)).toBeVisible();
  await expect(rows).not.toContainText('Изменена');
});

test('@UX05.01 Сравнение снимков истории, периодов и экспорт различий', async ({ page }) => {
  const { history, entries, runs } = await comparisonHistory(page);
  const columns = [
    { name: 'Город', type: 'string' },
    { name: 'Дата', type: 'string' },
    { name: 'Цена', type: 'integer' },
    { name: ' Сумма ', type: 'integer' },
  ];
  const a = {
    row_limit: 2,
    completeness: 'truncated',
    columns,
    rows: [
      ['Омск', '2026-01-01', 80, 0],
      ['Пермь', '2026-01-02', 40, 0],
    ],
  };
  const b = {
    columns: [...columns, { name: 'Скидка', type: 'number' }],
    rows: [
      ['Омск', '2026-02-01', 60, 1000000000001, 1],
      ['Тула', '2026-02-02', 50, 0, 2],
    ],
  };
  await page.route(history + '/*/result', (r) => {
    const url = r.request().url();
    if (url.includes(entries[2]!.id))
      return r.fulfill({ status: 404, json: { error: 'not_found' } });
    return r.fulfill({ json: url.includes(entries[0]!.id) ? a : b });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.goto('/exploration');
  await button('История').click();
  await expect(button('Выбрать базой')).toHaveCount(3);
  await button('Выбрать базой').first().press('Enter');
  const search = page.getByLabel('Поиск в истории');
  await search.fill('Итог');
  const held = holdRequest(page, history + '/' + entries[1]!.id + '/result');
  await button('Сравнить').click();
  await expect(page.getByText('Загружаем снимки…')).toBeVisible();
  await (await held).fulfill({ json: b });
  await expect(page.getByText('Скидка', { exact: true })).toBeVisible();
  const comparison = page.getByRole('region', { name: 'Сравнение выполнений' });
  await expect(comparison).toContainText('База · Результат усечён · Получено 2 · Лимит 2');
  await expect(comparison).toContainText('Сравнение · Полнота неизвестна · Получено 2');
  const key = page.getByLabel('Добавить в ключ');
  await key.selectOption('Город');
  const rows = page.getByRole('table', { name: 'Различия строк' });
  await expect(rows).toContainText('-25 %');
  const metric = page.getByRole('combobox', { name: 'Показатель', exact: true });
  await metric.selectOption(' Сумма ');
  await expect(rows).toContainText('1 000 000 000 001');
  await metric.selectOption('Цена');
  await key.selectOption('Дата');
  await expect(rows).not.toContainText('Изменена');
  await button('Убрать из ключа Дата').click();
  await page.getByLabel('Сравнить периоды').selectOption('Дата');
  await expect(page.getByRole('img', { name: /База, Сравнение/ })).toBeVisible();
  await expect(page.getByRole('table', { name: 'Сравнение периодов' })).toContainText('25 %');
  const save = button('Скачать различия JSON');
  await save.focus();
  await expect(save).toBeFocused();
  const pending = page.waitForEvent('download');
  await save.press('Enter');
  const download = await pending;
  expect(download.suggestedFilename()).toBe('comparison-truncated.json');
  const file = await readFile(await download.path(), 'utf8');
  expect(file).not.toContain('private_column');
  expect(JSON.parse(file)).toMatchObject({
    keys: ['Город'],
    schema: [{ name: 'Скидка' }],
    rows: [{ kind: 'changed', delta: -20, percent: -25 }, { kind: 'removed' }, { kind: 'added' }],
    periods: [
      { before: 80, after: 60 },
      { before: 40, after: 50 },
    ],
  });
  await checkThemes(page, '6623');
  await search.fill('Отозвано');
  await button('Сравнить').click();
  await expect(page.getByText(/Не удалось прочитать оба снимка/)).toBeVisible();
  await expect(save).toHaveCount(0);
  await expect(rows).toHaveCount(0);
  await button('Сбросить выбор').click();
  await search.fill('Другой');
  await expect(page.getByText('Нет выполнений.')).toBeVisible();
  expect(runs()).toBe(0);
});

test('Детализация обращений без SQL до записи и смена направления', async ({ page }) => {
  await session(page, 'viewer');
  let saved = 'null',
    reads = 0;
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  const path = sessions + '/' + id + '/execute';
  const data = {
    name: 'Обращения',
    warning: 'Показаны первые четыре строки',
    columns: ['Подразделение', 'Сотрудник', 'Статус', 'Приоритет', 'Дата', 'Минуты', 'Номер'].map(
      (name) => ({ name, type: name === 'Минуты' ? 'integer' : 'string' }),
    ),
    rows: [
      ['Техническая поддержка', 'Анна', 'Просрочено', 'Высокий', '2026-12-01', 15, 'INC-42'],
      ['Техническая поддержка', 'Анна', 'Закрыто', 'Низкий', '2026-12-02', 5, 'INC-43'],
      ['Техническая поддержка', 'Иван', 'Закрыто', 'Низкий', '2026-12-02', 10, 'INC-44'],
      ['Продажи', 'Анна', 'Просрочено', 'Средний', '2026-12-02', 40, 'INC-45'],
    ],
  };
  await page.route(path, (r) =>
    ++reads === 1
      ? r.fulfill({ json: data })
      : r.fulfill({ status: 403, json: { error: 'forbidden' } }),
  );
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const dimension = page.getByRole('combobox', { name: 'Измерение' });
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('tickets');
  await button('Выполнить').click();
  await button('Детализация').press('Enter');
  await expect(page.getByText(data.warning)).toBeVisible();
  await expect(page.getByText('Итого 4', { exact: true })).toBeVisible();
  await page
    .getByRole('combobox', { name: 'Показатель', exact: true })
    .selectOption({ label: '≈ Сумма · Минуты' });
  await expect(page.getByText('Итого 70')).toBeVisible();
  await dimension.selectOption({ label: 'Подразделение' });
  await button('Техническая поддержка').press('Enter');
  await expect(page.getByText('Итого 30')).toBeVisible();
  await expect(dimension).toBeFocused();
  await checkThemes(page, 'drill');
  await button('Статистика').click();
  await button('Приоритет').click();
  await button('Детализация').click();
  await expect(page.getByText('Итого 30')).toBeVisible();
  await button('На весь экран').click();
  await expect(page.getByText('Итого 30')).toBeVisible();
  await dimension.selectOption({ label: 'Сотрудник' });
  await button('Анна').click();
  await dimension.selectOption({ label: 'Статус' });
  await button('Просрочено').click();
  await button('INC-42').click();
  const card = page.getByRole('dialog', { name: 'Карточка записи' });
  await expect(card).toContainText('INC-42');
  await expect(card).not.toContainText('INC-45');
  await page.keyboard.press('Escape');
  await button('Выйти из полноэкранного режима').click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByText('Итого 15')).toBeVisible();
  await button('Статистика').click();
  await expect(button('Приоритет')).toHaveAttribute('aria-pressed', 'true');
  await button('Детализация').click();
  await button('Подразделение · Техническая поддержка').press('Enter');
  await dimension.selectOption({ label: 'Приоритет' });
  await expect(button('Средний')).toHaveCount(0);
  await button('Низкий').click();
  await expect(button('INC-43')).toBeVisible();
  await expect(button('INC-44')).toBeVisible();
  await button('Все записи').press('Enter');
  await expect(page.getByText('Итого 70')).toBeVisible();
  await expect.poll(() => saved).toContain('drilldown');
  expect(saved).not.toMatch(/Техническая поддержка|Анна|INC-42/);
  expect(reads).toBe(1);
  await button('Продажи').click();
  const pending = holdRequest(page, path);
  await button('Выполнить').click();
  await expect(page.getByText('Читаем таблицу…')).toBeVisible();
  await (await pending).fulfill({ json: { ...data, rows: [] } });
  await expect(page.getByText('В таблице нет строк.')).toBeVisible();
  await button('Выполнить').click();
  await expect(page.getByRole('region', { name: 'Результат' }).getByRole('alert')).toBeVisible();
  await expect(page.getByText(/Продажи|INC-45/)).toHaveCount(0);
});

test('Общее исследование, ссылка, копия и собственные права на запуск', async ({
  page,
  context,
}) => {
  await session(page, 'viewer');
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  const other = '00000000-0000-4000-8000-000000000003';
  const api = '**/api/v1/explorations';
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const item = { id: other, owner_id: other, version: 2, level: 'view', name: 'Заказы' };
  const document = {
    schema_version: 2,
    name: item.name,
    tabs: [
      {
        id: 'tab1',
        sources: [
          {
            id: 'pg',
            kind: 'postgres',
            settings: { connection: 'sales', schema: 'public', table: 'orders' },
          },
        ],
      },
    ],
  };
  const headers = { ETag: '"2"' };
  let reads = 0,
    drafts = 0;
  await page.route(draft, (r) => {
    drafts++;
    return r.fulfill({ headers, json: null });
  });
  let empty = true;
  await page.route(api + '?*', (r) =>
    r.fulfill({ json: empty ? { items: [], total: 0 } : { items: [item], total: 1 } }),
  );
  await page.route(api + '/' + other, (r) => r.fulfill({ headers, json: { ...item, document } }));
  await page.route(api + '/' + other + '/copy', (r) =>
    r.fulfill({ status: 201, headers, json: { ...item, id, document } }),
  );
  await page.route(api + '/' + id, (r) =>
    r.fulfill({ headers, json: { id, owner_id: id, version: 1, level: 'manage', document } }),
  );
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
  await page.route(sessions + '/' + id + '/execute', (r) => {
    reads++;
    expect(r.request().postDataJSON().exploration_id).toBe(other);
    return r.fulfill({ status: 404, json: { error: 'not_found' } });
  });
  await page.goto('/exploration');
  await button('Каталог исследований').focus();
  await page.keyboard.press('Enter');
  await expect(page.getByText('Пока нет сохранённых исследований.')).toBeVisible();
  empty = false;
  await button('Каталог исследований').click();
  await button('Каталог исследований').click();
  await page.getByRole('link', { name: item.name }).click();
  await expect(button('Выполнить')).toBeDisabled();
  await expect(button('Доступ')).toHaveCount(0);
  await expect(button('Сохранить версию')).toHaveCount(0);
  await button('Скопировать ссылку').click();
  await expect(page.getByText(/Ссылка скопирована/)).toBeVisible();
  const url = await page.evaluate(() => navigator.clipboard.readText());
  expect(url).toBe(page.url());
  await button('Создать копию').click();
  await expect(button('Доступ')).toBeVisible();
  item.level = 'execute';
  await page.goto(url);
  await expect(button('Выполнить')).toBeEnabled();
  expect(reads).toBe(0);
  await button('Выполнить').click();
  await expect(
    page.getByRole('region', { name: 'Результат' }).getByText(/собственные права на источник/),
  ).toBeVisible();
  expect(reads).toBe(1);
  expect(drafts).toBe(1);
});

test('Сохранение, доступ, комментарии, версии и конфликт исследования', async ({ page }) => {
  await session(page, 'viewer');
  const api = '**/api/v1/explorations';
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const initial = {
    schema_version: 2,
    tabs: [
      {
        id: 'a',
        steps: [{ id: 'q', mode: 'sql', execution: 'duckdb', query: { sql: 'select 1' } }],
      },
    ],
  };
  let saved = {
    id,
    owner_id: id,
    version: 1,
    level: 'manage',
    document: { ...initial, name: 'Заказы' },
  };
  let revision = 1;
  const headers = () => ({ ETag: '"' + revision + '"' });
  await page.route(draft, (r) =>
    r.fulfill({ headers: headers(), json: r.request().postDataJSON() ?? initial }),
  );
  await page.route(api, (r) => {
    expect(r.request().postDataJSON()).toEqual(saved.document);
    return r.fulfill({ status: 201, headers: headers(), json: saved });
  });
  const doc = api + '/' + id;
  await page.route(doc, (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe(headers().ETag);
      if (saved.version === 2)
        return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
      revision++;
      saved = { ...saved, version: 2, document: r.request().postDataJSON() };
    }
    return r.fulfill({ headers: headers(), json: saved });
  });
  let grants = { users: [], groups: [] };
  await page.route(doc + '/access', (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe(headers().ETag);
      grants = r.request().postDataJSON();
      revision++;
    }
    return r.fulfill({ headers: headers(), json: grants });
  });
  const comments: unknown[] = [];
  await page.route(doc + '/versions/2/comments*', (r) => {
    if (r.request().method() === 'POST') {
      const comment = {
        ...r.request().postDataJSON(),
        id: String(comments.length),
        author_id: id,
        created_at: new Date().toISOString(),
      };
      comments.push(comment);
      return r.fulfill({ status: 201, json: comment });
    }
    return r.fulfill({ json: { items: comments, total: comments.length } });
  });
  await page.route(doc + '/versions?*', (r) =>
    r.fulfill({
      json: {
        items: [{ version: 1, author_id: id, created_at: new Date().toISOString() }],
        total: 1,
      },
    }),
  );
  await page.route(doc + '/versions/1', (r) =>
    r.fulfill({ json: { ...saved, version: 1, document: { ...initial, name: 'Первая' } } }),
  );
  await page.goto('/exploration');
  await button('Сохранить как…').click();
  await page.getByLabel('Название исследования').fill('Заказы');
  await button('Сохранить исследование').click();
  await button('Доступ').click();
  await button('Добавить группу').click();
  await expect(button('Версии')).toBeDisabled();
  await page.getByLabel('UUID группы 1').fill(id);
  await page.getByRole('combobox', { name: 'Права группы 1' }).selectOption('execute');
  await button('Сохранить права').click();
  await expect.poll(() => grants.groups).toEqual([{ id, level: 'execute' }]);
  await expect(button('Сохранить права')).toHaveCount(0);
  await button('Описание и заметки').click();
  await page.getByRole('textbox', { name: 'Заметки', exact: true }).fill('Проверить срок');
  await button('Сохранить версию').click();
  await expect(page.getByText('Сохранена версия 2')).toBeVisible();
  expect(saved.document).toEqual({ ...initial, name: 'Заказы', notes: 'Проверить срок' });
  await button('Обсуждение').click();
  for (const [step, text] of [
    ['q', 'Шаг проверен'],
    ['', 'Итог проверен'],
  ] as const) {
    await page.getByLabel('К чему относится').selectOption(step);
    await page.getByRole('textbox', { name: 'Комментарий' }).fill(text);
    await button('Отправить комментарий').click();
    await expect(page.getByText(text, { exact: true })).toBeVisible();
  }
  expect(comments).toMatchObject([{ tab_id: 'a', step_id: 'q' }, { tab_id: 'a' }]);
  await checkThemes(page, '6625');
  await button('Версии').click();
  await page.getByRole('link', { name: 'Версия 1' }).click();
  await expect(page.getByText('Первая', { exact: true })).toBeVisible();
  await expect(button('Сохранить версию')).toHaveCount(0);
  await page.getByRole('link', { name: 'Текущая версия' }).click();
  await button('Описание и заметки').click();
  const notes = page.getByRole('textbox', { name: 'Заметки', exact: true });
  await notes.fill('Не потерять');
  await button('Сохранить версию').click();
  await expect(page.getByText(/Исследование изменено/)).toBeVisible();
  await expect(notes).toHaveValue('Не потерять');
});

test('Управляющий снимает собственное назначение, остаётся просмотр группы', async ({ page }) => {
  await session(page, 'viewer');
  const other = '00000000-0000-4000-8000-000000000003';
  const api = '**/api/v1/explorations/' + other;
  let level = 'manage';
  let document = { schema_version: 2, name: 'Сроки', tabs: [{ id: 'a' }] };
  let version = 1;
  const headers = { ETag: '"1"' };
  await page.route(api, (r) => {
    if (r.request().method() === 'PUT') {
      version++;
      document = r.request().postDataJSON();
      headers.ETag = '"2"';
    }
    return r.fulfill({ headers, json: { id: other, owner_id: other, level, version, document } });
  });
  await page.route(api + '/access', (r) => {
    if (r.request().method() === 'PUT') {
      level = 'view';
      headers.ETag = '"3"';
      return r.fulfill({ headers, json: r.request().postDataJSON() });
    }
    return r.fulfill({
      headers,
      json: { users: [{ id, level }], groups: [{ id: other, level: 'view' }] },
    });
  });
  await page.goto('/exploration?id=' + other);
  const rights = page.getByRole('button', { name: 'Доступ', exact: true });
  await page.getByRole('button', { name: 'Описание и заметки' }).click();
  await page.getByRole('textbox', { name: 'Заметки' }).fill('Проверить');
  await expect(rights).toBeDisabled();
  await page.getByRole('button', { name: 'Сохранить версию' }).click();
  await rights.click();
  await expect(page.getByRole('group', { name: 'Вкладки исследования' })).toHaveJSProperty(
    'inert',
    true,
  );
  await page.getByRole('button', { name: 'Снять права пользователя 1' }).click();
  await page.getByRole('button', { name: 'Сохранить права' }).click();
  await expect(page.getByText('Версия 2 · Просмотр')).toBeVisible();
  await expect(rights).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Сохранить версию' })).toHaveCount(0);
});

test('Экспорт выборки и графика проверяет доступ перед скачиванием', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  let status = 200;
  let checks = 0;
  let hold = false;
  let release!: () => void;
  const waiting = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(sessions + '/' + id + '/resume?export=true', async (r) => {
    checks++;
    expect(r.request().postData()).toBeNull();
    if (hold) await waiting;
    await r.fulfill({ status, json: status === 200 ? { id } : {} });
  });
  const rows = Array.from({ length: 55 }, (_, i) => ['Омск', i, i, 'лишнее']);
  await page.route(sessions + '/' + id + '/execute', (r) =>
    r.fulfill({
      json: {
        name: 'orders',
        columns: [
          { name: 'Город', type: 'string' },
          { name: 'Цена', type: 'integer' },
          { name: 'Тариф', type: 'integer' },
          { name: 'Примечание', type: 'string' },
        ],
        rows,
      },
    }),
  );
  await page.goto('/exploration');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('orders');
  await button('Выполнить').click();
  for (const [field, action] of [
    ['Примечание', 'hide'],
    ['Цена', 'desc'],
  ] as const) {
    await button('Колонка ' + field).click();
    await page.getByRole('combobox', { name: 'Действие', exact: true }).selectOption(action);
    await button('Применить').click();
  }
  let count = 0;
  page.on('download', () => count++);
  async function file(format: string) {
    await page.getByLabel('Формат файла').selectOption({ label: format });
    const pending = page.waitForEvent('download');
    await button('Скачать').press('Enter');
    const item = await pending;
    expect(item.suggestedFilename()).toBe(
      (['PNG', 'PDF'].includes(format) ? 'chart' : 'result') + '-unknown.' + format.toLowerCase(),
    );
    if (process.env.PRISM_SCREENSHOTS)
      await item.saveAs(process.env.TMPDIR + '/result26.' + format.toLowerCase());
    return readFile(await item.path());
  }
  const json = JSON.parse((await file('JSON')).toString());
  expect(json.rows).toEqual(rows.map(([, i]) => ['Омск', i, i]).reverse());
  expect(json.columns.map((c: { name: string }) => c.name)).toEqual(['Город', 'Цена', 'Тариф']);
  expect((await file('CSV')).toString()).toContain('Город;Цена;Тариф\r\nОмск;54;54');
  expect((await file('XLSX')).toString('ascii', 0, 2)).toBe('PK');
  expect((await file('PARQUET')).toString('ascii', 0, 4)).toBe('PAR1');
  await button('График').click();
  await button('Добавить график').click();
  await page.getByLabel('Вид графика').selectOption('histogram');
  await button('На весь экран').click();
  await expect(page.getByRole('img', { name: /Гистограмма/ })).toBeVisible();
  const first = await file('PNG');
  await page.getByRole('combobox', { name: 'Показатель', exact: true }).selectOption('Тариф');
  await expect(page.getByText('Гистограмма · Тариф')).toBeVisible();
  const png = await file('PNG');
  expect(png.equals(first)).toBe(false);
  expect(png.toString('ascii', 1, 4)).toBe('PNG');
  expect(png.length).toBeGreaterThan(5000);
  expect((await file('PDF')).toString('ascii', 0, 4)).toBe('%PDF');
  expect(checks).toBe(7);
  await page.keyboard.press('Escape');
  await checkThemes(page, 'export26');
  status = 500;
  await button('Скачать').click();
  await expect(page.getByText(/Не удалось подтвердить доступ/)).toBeVisible();
  await expect(button('Скачать')).toBeEnabled();
  status = 200;
  hold = true;
  await button('Скачать').click();
  await expect.poll(() => checks).toBe(9);
  await expect(button('Готовим файл…')).toBeDisabled();
  await button('Таблица').click();
  release();
  await expect(button('Скачать')).toBeEnabled();
  status = 404;
  await button('Скачать').click();
  await expect(page.getByText(/Не удалось подтвердить доступ/)).toBeVisible();
  await expect(button('Скачать')).toHaveCount(0);
  expect(count).toBe(7);
});

async function pipelineCharts(page: Page, role = 'editor') {
  await session(page, role);
  await page.route('**/api/v1/connections*', (r) => r.fulfill({ json: { items: [] } }));
  await page.route(draft, (r) =>
    r.fulfill({ body: r.request().postData() ?? 'null', headers: { ETag: '"1"' } }),
  );
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume?export=true', (r) => r.fulfill({ json: { id } }));
  let step = 0;
  await page.route(sessions + '/' + id + '/sql', (r) =>
    r.fulfill({
      json: {
        name: 'private_stage_' + ++step,
        columns: [
          { name: 'city', type: 'string' },
          { name: 'total', type: 'integer' },
        ],
        rows: [
          ['Омск', 98765],
          ['Тула', 100],
        ],
      },
    }),
  );
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const open = button('Создать из результата');
  await page.goto('/exploration');
  await button('Пайплайн').press('Enter');
  await button('Добавить шаг').click();
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  const sql = page.getByRole('textbox', { name: 'SQL шага' });
  await sql.fill('select city, total from orders');
  await button('Добавить шаг').click();
  await sql.fill('select city, total + 1 as total from input');
  await expect(open).toHaveCount(0);
  await button('Выполнить пайплайн').click();
  await expect(page.getByRole('cell', { name: '98765' })).toBeVisible();
  await button('График').click();
  await page.getByLabel('Вид графика').selectOption('bar');
  await button('Добавить график').click();
  await page.getByLabel('Вид графика').selectOption('pie');
  return { button, open, sql };
}

test('Перенос пайплайна в набор и отчёт сохраняет шаги без временных данных', async ({ page }) => {
  let release!: () => void;
  const waiting = new Promise<void>((resolve) => {
    release = resolve;
  });
  const created: string[] = [];
  for (const resource of ['datasets', 'reports']) {
    await page.route('**/api/v1/' + resource, async (r) => {
      if (r.request().method() !== 'POST') return r.fulfill({ json: [] });
      const body = r.request().postData()!;
      expect(body).not.toMatch(/private_stage|98765|Омск/);
      const { definition, dsl } = JSON.parse(body);
      const graph = resource === 'datasets' ? definition : dsl;
      expect(graph.nodes.map((node: { component: string }) => node.component)).toEqual(
        resource === 'datasets'
          ? ['src.postgres', 'xf.sql']
          : ['src.postgres', 'xf.sql', 'snk.report'],
      );
      created.push(resource);
      if (created.length === 1) {
        await waiting;
        return r.fulfill({ status: 403, json: { error: 'permission_denied' } });
      }
      await r.fulfill({ status: 201, json: { id } });
    });
  }
  const { button, open, sql } = await pipelineCharts(page);
  await checkThemes(page, '6627', async () => {
    await open.press('Enter');
    await expect(page.getByRole('dialog')).toBeVisible();
  });
  await open.press('Enter');
  const name = page.getByRole('textbox', { name: 'Название', exact: true });
  await name.fill('sales');
  const submit = button('Создать');
  await submit.press('Enter');
  await expect(button('Создаём…')).toBeDisabled();
  release();
  await expect(page.getByRole('dialog').getByRole('alert')).toBeVisible();
  await expect(name).toHaveValue('sales');
  await expect(page.getByRole('link', { name: 'Открыть набор' })).toHaveCount(0);
  await submit.click();
  await expect(page.getByRole('link', { name: 'Открыть набор' })).toHaveAttribute(
    'href',
    '/datasets/' + id + '/edit',
  );
  const target = page.getByLabel('Создать объект');
  await target.selectOption({ label: 'Отчёт' });
  await name.fill('sales');
  await submit.click();
  await expect(page.getByRole('link', { name: 'Открыть отчёт' })).toHaveAttribute(
    'href',
    '/reports/' + id + '/edit',
  );
  expect(created).toEqual(['datasets', 'datasets', 'reports']);
  await page.keyboard.press('Escape');
  await expect(sql).toHaveValue('select city, total + 1 as total from input');
  await sql.fill('select * from input');
  await expect(open).toHaveCount(0);
});

test('Дашборды из исследования сохраняют привязки и проверяют ревизию перед записью', async ({
  page,
}) => {
  const api = '**/api/v1/dashboards';
  const { button, open } = await pipelineCharts(page, 'admin');
  const dialog = page.getByRole('dialog');
  const target = dialog.getByLabel('Создать объект');
  const name = dialog.getByLabel('Название', { exact: true });
  const submit = button('Создать');
  const link = dialog.getByRole('link', { name: 'Открыть дашборд' });
  let panel = '',
    creates = 0,
    writes = 0,
    publishes = 0;
  await page.route(api, (r) => {
    const raw = r.request().postData()!;
    expect(raw).not.toMatch(/private_stage|98765|Омск/);
    const { nodes, panels } = JSON.parse(raw).definition;
    expect(nodes).toHaveLength(2);
    panel = panels[0].id;
    expect(panels[0].source).toEqual({ scope: 'shared', node: 'step2', table: 'step2' });
    if (!creates++) {
      expect(panels).toHaveLength(2);
      expect(panels[0].visualization).toMatchObject({
        kind: 'bar',
        x: 'city',
        series: [{ field: 'total' }],
      });
      expect(panels[1].visualization).toEqual({ kind: 'pie', x: 'city', y: 'total' });
    } else expect(panels).toHaveLength(1);
    return r.fulfill({ status: 201, json: { id }, headers: { ETag: '"1"' } });
  });
  await page.route(api + '?*', (r) =>
    r.fulfill({
      json: {
        total: 2,
        items: [
          { id: 'hidden', name: 'Просмотр', level: 'view' },
          { id, name: 'Продажи', level: 'edit' },
        ],
      },
    }),
  );
  await page.route(api + '/' + id + '/draft', (r) => {
    if (r.request().method() === 'GET')
      return r.fulfill({
        headers: { ETag: '"7"' },
        body: '{"name":"Продажи","definition":{"schema_version":2,"nodes":[{"properties":{"n":9007199254740993}}],"panels":[{"id":"note","static":{"kind":"divider"}}],"items":[{"panel":"note"}]}}',
      });
    expect(r.request().headers()['if-match']).toBe('"7"');
    expect(r.request().postData()).toContain('9007199254740993');
    const { panels } = r.request().postDataJSON().definition;
    expect(panels).toHaveLength(2);
    expect(panels[1]).toMatchObject({
      source: { scope: 'local', node: 'step2' },
      visualization: { kind: 'pie' },
    });
    return ++writes === 1
      ? r.fulfill({ status: 412, json: { error: 'revision_conflict' } })
      : r.fulfill({ status: 204 });
  });
  await page.route('**/api/v1/library-panels', (r) => {
    const { panel } = r.request().postDataJSON();
    expect(panel.nodes).toHaveLength(2);
    expect(panel).toMatchObject({
      source: { scope: 'local', node: 'step2' },
      visualization: { kind: 'bar' },
    });
    return r.fulfill({ status: 201, json: { id } });
  });
  await page.route(api + '/' + id + '/publish', (r) => {
    expect(r.request().headers()['if-match']).toBe('"1"');
    return ++publishes === 1
      ? r.fulfill({ status: 403, json: { error: 'permission_denied' } })
      : r.fulfill({ status: 204 });
  });
  await checkThemes(page, '6628', async () => {
    await open.press('Enter');
    await target.selectOption({ label: 'Панель в дашборде' });
    const board = dialog.getByRole('combobox', { name: 'Дашборд', exact: true });
    await board.selectOption(id);
    await expect(board.locator('option:checked')).toHaveText('Продажи · ' + id.slice(0, 8));
    await expect(board.locator('option[value=hidden]')).toHaveCount(0);
    await name.fill('Итого');
  });
  await open.press('Enter');
  await target.selectOption({ label: 'Новый дашборд' });
  await name.fill('Итого');
  await submit.press('Enter');
  await expect(link).toHaveAttribute('href', '/dashboards/' + id + '?edit=1');
  await target.selectOption({ label: 'Панель в дашборде' });
  await dialog.getByRole('combobox', { name: 'Дашборд', exact: true }).selectOption(id);
  await dialog.getByLabel('Представление').selectOption('1');
  await submit.click();
  await expect(dialog.getByRole('alert')).toBeVisible();
  await expect(name).toHaveValue('Итого');
  await submit.click();
  await expect(link).toBeVisible();
  await target.selectOption({ label: 'Панель в библиотеке' });
  await dialog.getByLabel('Представление').selectOption('0');
  await submit.click();
  await expect(dialog.getByText('Панель добавлена в библиотеку.')).toBeVisible();
  expect(publishes).toBe(0);
  await target.selectOption({ label: 'Оповещение' });
  const publish = button('Создать и опубликовать');
  await publish.click();
  await expect(dialog.getByRole('alert')).toBeVisible();
  await expect(link).toBeVisible();
  const configure = dialog.getByRole('link', { name: 'Настроить оповещение' });
  await expect(configure).toHaveCount(0);
  expect(creates).toBe(2);
  await name.fill('Новое правило');
  await publish.click();
  await expect(configure).toHaveAttribute(
    'href',
    '/alert-rules/new?dashboard=' + id + '&panel=' + panel,
  );
  expect(publishes).toBe(2);
});

test('Перенос без права на оповещения и с изменившимся списком дашбордов', async ({ page }) => {
  const { open, button } = await pipelineCharts(page);
  await page.getByLabel('Вид графика').selectOption('gauge');
  let release!: () => void;
  const waiting = new Promise<void>((resolve) => {
    release = resolve;
  });
  let reads = 0;
  await page.route('**/api/v1/dashboards?*', async (r) => {
    if (!reads++) {
      await waiting;
      return r.fulfill({ json: { total: 500, items: [] } });
    }
    return r.fulfill({ json: { total: 0, items: [] } });
  });
  await open.press('Enter');
  const dialog = page.getByRole('dialog');
  const target = dialog.getByLabel('Создать объект');
  await expect(target.locator('option[value=alert]')).toHaveCount(0);
  await target.selectOption({ label: 'Панель в дашборде' });
  await expect(dialog.getByText('Загружаем дашборды…')).toBeVisible();
  release();
  await expect(dialog.getByText(/Шкала на дашборде/)).toBeVisible();
  await dialog.getByRole('button', { name: 'Далее' }).click();
  await expect.poll(() => reads).toBe(3);
  await expect(dialog.getByText('Нет доступных для редактирования дашбордов.')).toBeVisible();
  await expect(button('Создать')).toBeDisabled();
});

test.describe('Детализация на телефоне', () => {
  test.use({ hasTouch: true, viewport: { width: 360, height: 800 } });

  test('@UX02.08 Соседние заказы и возврат из карточки записи', async ({ page }) => {
    await session(page, 'viewer');
    await page.route(draft, (r) => r.fulfill({ json: null, headers: { ETag: '"1"' } }));
    await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
    const fields = Array.from({ length: 24 }, (_, i) => 'Поле ' + i);
    await page.route(sessions + '/' + id + '/execute', (r) =>
      r.fulfill({
        json: {
          name: 'Заказы',
          columns: ['id', 'day', 'city', 'status', ...fields, 'plan'].map((name, i) => ({
            name,
            type: ['integer', 'date'][i] ?? 'string',
          })),
          rows: [
            [104, '2026-03-01T00:00:00Z', 'Омск', 'Оплачен', ...fields, 'Про'],
            [105, '2026-03-02T00:00:00Z', 'Омск', 'Оплачен', ...fields, 'Базовый'],
            ['9223372036854775807', '2026-03-03T00:00:00Z', 'Омск', 'Оплачен', ...fields, 'Другое'],
          ],
        },
      }),
    );
    const button = (name: string) => page.getByRole('button', { name, exact: true });
    await page.goto('/exploration');
    await page.getByLabel('Подключение', { exact: true }).fill('sales');
    await page.getByRole('textbox', { name: 'Таблица' }).fill('orders');
    await button('Выполнить').tap();
    await button('Детализация').tap();
    await button('На весь экран').tap();
    await page.getByRole('combobox', { name: 'Измерение' }).selectOption({ label: 'city' });
    await button('Омск').tap();
    const grid = page.getByRole('region', { name: 'Строки результата' });
    await button('9223372036854775807').scrollIntoViewIfNeeded();
    const cells = grid.locator('tbody td:nth-child(-n+3) button');
    await expect(cells).toHaveCount(9);
    for (const cell of await cells.all()) {
      await expect(cell).toBeInViewport({ ratio: 0.99 });
      const lines = await cell.evaluate((el) => {
        const range = document.createRange();
        range.selectNodeContents(el);
        return range.getClientRects().length;
      });
      expect(lines).toBe(1);
    }
    await grid.evaluate((el) => {
      el.scrollLeft = el.scrollWidth;
    });
    await expect(button('104')).toBeInViewport({ ratio: 0.99 });
    await expect(button('Про')).toBeInViewport({ ratio: 0.99 });
    await button('Про').tap();
    const card = page.getByRole('dialog', { name: 'Карточка записи' });
    await card.getByLabel('Поле связи').scrollIntoViewIfNeeded();
    await expect(card.getByRole('button', { name: 'Закрыть' })).toBeInViewport();
    await card.getByRole('button', { name: 'Закрыть' }).tap();
    await expect(button('Про')).toBeFocused();
    await expect(button('Про')).toBeInViewport({ ratio: 0.99 });
    await button('Про').press('Enter');
    await expect(card).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(button('Про')).toBeFocused();
    await expect(page.getByText('city · Омск')).toBeVisible();
    for (let i = 0; i < 4; i++) {
      await page.keyboard.press('ArrowLeft');
      const key = await button('104').boundingBox();
      const focused = await grid.locator(':focus').boundingBox();
      expect(focused!.x).toBeGreaterThanOrEqual(key!.x + key!.width - 1);
    }
  });
});

test('@UX03.06 Повтор проверки набора и отзыв доступа при выгрузке в двух вкладках', async ({
  page,
  context,
}) => {
  const other = '00000000-0000-4000-8000-000000000003';
  const catalog = '**/api/v1/datasets?*';
  const source = '**/api/v1/datasets/' + id + '/source*';
  const settings = { dataset_id: id, version: 3, table: 'details' };
  const document = {
    schema_version: 2,
    name: 'Заказы',
    tabs: [
      {
        id: 'tab1',
        state: { source: 'dataset' },
        sources: [{ id: 'sales', kind: 'dataset', settings }],
      },
    ],
  };
  let allowed = false;
  const denied = { status: 404, json: { error: 'not_found' } };
  await session(page, 'viewer');
  await context.route('**/api/v1/explorations/' + other, (r) =>
    r.fulfill({
      headers: { ETag: '"2"' },
      json: { id: other, owner_id: other, version: 2, level: 'execute', document },
    }),
  );
  await context.route(catalog, (r) => {
    const items = allowed ? [{ id, name: 'Продажи', published: true, level: 'use' }] : [];
    return r.fulfill({ json: { items, total: items.length } });
  });
  await context.route(source, (r) =>
    r.fulfill(allowed ? { json: { version: 3, tables: ['details'], parameters: [] } } : denied),
  );
  let reads = 0;
  let checks = 0;
  let downloads = 0;
  await context.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await context.route(sessions + '/' + id + '/resume', (r) => r.fulfill({ json: { id } }));
  await context.route(sessions + '/' + id + '/execute', (r) => {
    reads++;
    expect(r.request().postDataJSON()).toMatchObject({
      kind: 'dataset',
      ...settings,
      exploration_id: other,
    });
    return r.fulfill(allowed ? { body: raw, contentType: 'application/json' } : denied);
  });
  await context.route(sessions + '/' + id + '/resume?*', (r) => {
    checks++;
    expect(r.request().method()).toBe('POST');
    expect(Object.fromEntries(new URL(r.request().url()).searchParams)).toEqual({
      export: 'true',
      exploration_id: other,
    });
    return r.fulfill(allowed ? { json: { id } } : denied);
  });

  const url = '/exploration?id=' + other;
  const button = (tab: Page, name: string) => tab.getByRole('button', { name, exact: true });
  const row = (tab: Page) => tab.getByRole('cell', { name: '9007199254740993' });
  async function closed(tab: Page) {
    await expect(tab.getByRole('main')).not.toContainText(/Продажи|details|9007199254740993/);
    await expect(button(tab, 'Выполнить')).toHaveCount(0);
    await expect(button(tab, 'Скачать')).toHaveCount(0);
  }
  async function read(tab: Page) {
    await expect(
      tab.getByRole('combobox', { name: 'Набор данных' }).locator('option:checked'),
    ).toHaveText('Продажи');
    await expect(tab.getByRole('combobox', { name: 'Таблица · версия 3' })).toHaveValue('details');
    await expect(row(tab)).toHaveCount(0);
    await button(tab, 'Выполнить').press('Enter');
    await expect(row(tab)).toBeVisible();
  }
  await page.goto(url);
  const retry = button(page, 'Повторить');
  await expect(retry).toBeVisible();
  await closed(page);
  allowed = true;
  const pending = holdRequest(page, catalog);
  const described = page.waitForResponse(source);
  await retry.press('Enter');
  await described;
  await expect(page.getByText(/Проверяем доступ к набору/)).toBeVisible();
  await closed(page);
  await (await pending).fulfill({ json: { items: [], total: 0 } });
  await expect(retry).toBeVisible();
  await closed(page);
  const details = holdRequest(page, source);
  const listed = page.waitForResponse(catalog);
  await retry.press('Enter');
  await listed;
  await closed(page);
  await (await details).fallback();
  await read(page);
  const second = await context.newPage();
  await session(second, 'viewer');
  await second.goto(url);
  await read(second);
  await expect(row(page)).toBeVisible();
  second.on('download', () => downloads++);
  allowed = false;
  await button(second, 'Скачать').click();
  await expect(second.getByText(/Не удалось подтвердить доступ/)).toBeVisible();
  for (const tab of [second, page]) {
    await expect(button(tab, 'Повторить')).toBeVisible();
    await closed(tab);
  }
  expect(checks).toBe(1);
  expect(downloads).toBe(0);
  allowed = true;
  await button(second, 'Повторить').press('Enter');
  await read(second);
  const download = second.waitForEvent('download');
  await button(second, 'Скачать').click();
  const csv = await readFile(await (await download).path(), 'utf8');
  expect(csv.trim()).toBe('Заказ;Дата\r\n9007199254740993;');
  expect(reads).toBe(3);
  expect(checks).toBe(2);
  expect(downloads).toBe(1);

  const history = '**/api/v1/exploration-history';
  await second.route(history, (r) =>
    r.fulfill({
      json: allowed
        ? [id, other].map((execution) => ({
            id: execution,
            kind: 'dataset',
            dataset_id: id,
            table: 'details',
            status: 'success',
            started_at: '2026-03-01T10:00:00Z',
            available: true,
          }))
        : [],
    }),
  );
  await second.route(history + '/*/result', (r) =>
    r.fulfill(allowed ? { body: raw, contentType: 'application/json' } : denied),
  );
  await button(second, 'История').click();
  await button(second, 'Выбрать базой').first().click();
  await button(second, 'Сравнить').click();
  const comparison = button(second, 'Скачать различия JSON');
  await expect(comparison).toBeVisible();

  // Вкладка без собственных результатов тоже должна сообщить об отзыве.
  allowed = false;
  await retry.press('Enter');
  await expect(retry).toBeVisible();
  await expect(comparison).toHaveCount(0);
  await button(second, 'История').click();
  await expect(button(second, 'Повторить')).toBeVisible();
  await closed(second);
});

test('@UX05.01 полнота ответа, анализ доступных строк и CSV', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume?export=true', (r) => r.fulfill({ json: { id } }));
  await page.route(sessions + '/' + id + '/sql', (r) => {
    const { kind, sql } = r.request().postDataJSON();
    expect(kind).toBe('duckdb');
    const size = Number(sql.match(/range\((\d+)\)/)[1]);
    const limit = size > 4 ? 100000 : 3;
    return r.fulfill({
      json: {
        name: 'orders',
        duration_ms: 20,
        columns: [{ name: 'amount', type: 'integer' }],
        rows: Array.from({ length: Math.min(size, limit) }, () => [1]),
        row_limit: limit,
        completeness: size > limit ? 'truncated' : 'complete',
      },
    });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.goto('/exploration');
  await button('SQL').click();
  await page.getByLabel('Место выполнения').selectOption('duckdb');
  const field = page.getByRole('textbox', { name: 'SQL-запрос', exact: true });
  for (const size of [2, 3, 4, 100001]) {
    await field.fill(
      `select case when i=100000 then 900001 else 1 end as amount from range(${size}) as t(i) order by i`,
    );
    await button('Выполнить').click();
    const limit = size > 4 ? 100000 : 3;
    const label = size > limit ? 'Результат усечён' : 'Результат полный';
    await expect(
      page.getByText(label + ' · Получено ' + Math.min(size, limit) + ' · Лимит ' + limit),
    ).toBeVisible();
  }
  await expect(page.getByText('Строк в файле · 100000')).toBeVisible();
  const file = page.waitForEvent('download');
  await button('Скачать').press('Enter');
  const csv = await file;
  expect(csv.suggestedFilename()).toBe('result-truncated.csv');
  const lines = (await readFile(await csv.path(), 'utf8')).trim().split('\r\n');
  expect(lines.shift()).toBe('amount');
  expect(lines).toHaveLength(100000);
  expect(lines.every((value) => value === '1')).toBe(true);
  await button('Статистика').click();
  await expect(page.getByText('500 из 100000')).toBeVisible();
  await button('Анализ всех строк таблицы').click();
  await expect(page.getByText('100000 из 100000')).toBeVisible();
  await expect(page.getByText('Результат усечён')).toBeVisible();
  await checkThemes(page, 'ux501');
});

test('@UX05.02 соседние сотые DuckDB в копии, файлах и статистике', async ({ page }) => {
  await session(page, 'viewer');
  await page.context().grantPermissions(['clipboard-write', 'clipboard-read']);
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume?export=true', (r) => r.fulfill({ json: { id } }));
  const amounts = ['123456789012345.67', '123456789012345.68', '123456789012345.69'] as const;
  const [low, middle, high] = amounts;
  await page.route(sessions + '/' + id + '/sql', (r) =>
    r.fulfill({
      json: {
        name: 'orders',
        duration_ms: 1,
        row_limit: 100000,
        completeness: 'complete',
        columns: [{ name: 'amount', type: 'number' }],
        rows: [[high], [low], [middle], ['0.00'], [null]],
      },
    }),
  );
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.goto('/exploration');
  await button('SQL').click();
  await page.getByLabel('Место выполнения').selectOption('duckdb');
  await page
    .getByRole('textbox', { name: 'SQL-запрос', exact: true })
    .fill(
      'select * from (values (123456789012345.69),(123456789012345.67),(123456789012345.68),(0.00),(null)) t(amount)',
    );
  await button('Выполнить').click();
  await button('Колонка amount').click();
  await page.getByRole('combobox', { name: 'Действие', exact: true }).selectOption('asc');
  await button('Применить').click();
  const clipboard = () => page.evaluate(() => navigator.clipboard.readText());
  await button(middle).press('Enter');
  await button('Копировать').click();
  await expect.poll(clipboard).toBe(middle);
  await button(middle).press('Shift+ArrowUp');
  await expect(page.getByText('Минимум ' + low + ' · Максимум ' + middle)).toBeVisible();
  await button(low).click();
  await button('Диапазон').click();
  await button(high).click();
  await button('Копировать').click();
  await expect.poll(clipboard).toBe(amounts.join('\n'));
  await expect(page.getByText('Минимум ' + low + ' · Максимум ' + high)).toBeVisible();
  for (const format of ['CSV', 'JSON']) {
    await page.getByLabel('Формат файла').selectOption({ label: format });
    const pending = page.waitForEvent('download');
    await button('Скачать').press('Enter');
    const contents = await readFile(await (await pending).path(), 'utf8');
    if (format === 'CSV')
      expect(contents.trim()).toBe(['amount', '0.00', ...amounts, '""'].join('\r\n'));
    else
      expect(JSON.parse(contents).rows).toEqual(['0.00', ...amounts, null].map((value) => [value]));
  }
  await button('Статистика').click();
  const region = page.getByRole('region', { name: 'Статистика результата' });
  await expect(region.getByText('Минимум').locator('+ dd')).toHaveText('0.00');
  await expect(region.getByText('Максимум').locator('+ dd')).toHaveText(high);
  await region.getByText('Максимум').scrollIntoViewIfNeeded();
  await checkThemes(page, 'ux502');
});

test('@UX05.04 Шаг и CSV после возврата на вкладку', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(draft, (r) =>
    r.fulfill({ body: r.request().postData() ?? 'null', headers: { ETag: '"1"' } }),
  );
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/resume?export=true', (r) => r.fulfill({ json: { id } }));
  const sent: string[] = [];
  await page.route(sessions + '/' + id + '/sql', (r) => {
    sent.push(r.request().postDataJSON().sql);
    return r.fulfill({
      json: {
        name: 'stage_' + sent.length,
        columns: [{ name: 'sum', type: 'integer' }],
        rows: sent.length === 1 ? [[125], [203]] : [[328]],
      },
    });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  async function csv() {
    const file = page.waitForEvent('download');
    await button('Скачать').click();
    return (await readFile(await (await file).path(), 'utf8')).trim().split(/\r?\n/);
  }
  await page.goto('/exploration');
  await button('Пайплайн').press('Enter');
  await button('Добавить шаг').click();
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  const sql = page.getByRole('textbox', { name: 'SQL шага' });
  await sql.fill('select amount as sum from sales where id > 90');
  await button('Добавить шаг').click();
  await sql.fill('select sum(sum) as sum from input');
  await button('Выполнить пайплайн').click();
  await expect(page.getByRole('cell', { name: '328' })).toBeVisible();
  await button('Запрос 1').click();
  await button('Новая вкладка').click();
  await button('Вкладка 1').click();
  expect(await csv()).toEqual(['sum', '125', '203']);
  await expect(sql).toHaveValue(/id > 90/);
  await button('Шаг 2 · DuckDB').click();
  expect(await csv()).toEqual(['sum', '328']);
  await button('Шаг 1 · PostgreSQL').click();
  await expect(button('Запрос 1')).toHaveAttribute('aria-pressed', 'true');
  await page.getByLabel('Подключение', { exact: true }).fill('other');
  await button('Шаг 2 · DuckDB').click();
  await expect(page.getByText(/Ответ устарел/)).toBeVisible();
  await expect(button('Скачать')).toHaveCount(0);
  expect(sent).toHaveLength(2);
  await checkThemes(page, 'ux504');
});

test('@UX05.04 Поздний ответ и отмена правки SQL', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(draft, (r) =>
    r.fulfill({ body: r.request().postData() ?? 'null', headers: { ETag: '"1"' } }),
  );
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  let reads = 0;
  const pending = new Promise<Route>((resolve) =>
    page.route(sessions + '/' + id + '/sql', (r) => {
      reads++;
      resolve(r);
    }),
  );
  await page.goto('/exploration');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await button('SQL').click();
  const db = page.getByLabel('Подключение', { exact: true });
  await db.fill('sales');
  const sql = page.getByRole('textbox', { name: 'SQL-запрос', exact: true });
  await sql.fill('select city from cities where id > @id');
  const param = page.getByLabel('@id', { exact: true });
  await param.fill('90');
  await button('Выполнить').click();
  const route = await pending;
  await sql.press('End');
  await sql.press('Space');
  await route.fulfill({
    json: {
      name: 'cities',
      columns: [{ name: 'city', type: 'string' }],
      rows: [['Казань'], ['Москва'], ['Рязань']],
    },
  });
  const stale = page.getByText(/Ответ устарел/);
  await expect(stale).toBeVisible();
  await expect(page.getByRole('cell', { name: 'Казань' })).toBeVisible();
  const time = page.locator('section[aria-label="Результат"] time');
  const stamp = await time.innerText();
  await sql.press('Control+z');
  await expect(stale).toHaveCount(0);
  await expect(button('Скачать')).toBeVisible();
  await param.fill('91');
  await expect(stale).toBeVisible();
  await db.fill('other');
  await param.fill('90');
  await expect(stale).toBeVisible();
  await db.fill('sales');
  await expect(stale).toHaveCount(0);
  await expect(time).toHaveText(stamp);
  await page.getByLabel('Место выполнения').selectOption('duckdb');
  await expect(stale).toBeVisible();
  await page.getByLabel('Место выполнения').selectOption('postgres');
  await expect(stale).toHaveCount(0);
  expect(reads).toBe(1);
});

test('@UX05.04 Предпросмотр id > 90 до итога конструктора', async ({ page }) => {
  await session(page, 'viewer');
  const query = {
    source: { kind: 'postgres', connection: 'sales', schema: 'public', table: 'orders' },
    steps: [
      {
        kind: 'filter',
        condition: { logic: 'AND', conditions: [{ column: 'id', op: '>', value: '90' }] },
      },
      { kind: 'group', columns: [], aggregates: [{ fn: 'COUNT', column: '', alias: 'total' }] },
    ],
  };
  const tab = {
    id: 'tab1',
    state: { builder: true, builderStep: 'b' },
    steps: [{ id: 'b', mode: 'builder', execution: 'source', query }],
  };
  await page.route(draft, (r) =>
    r.fulfill({ json: { schema_version: 2, tabs: [tab] }, headers: { ETag: '"1"' } }),
  );
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.goto('/exploration');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const request = holdRequest(page, sessions + '/' + id + '/sql');
  await button('Предпросмотр шага 1 · Фильтр').click();
  const route = await request;
  const body = route.request().postDataJSON();
  expect(body.params).toEqual({ p1: '90' });
  expect(body.sql).toContain('"id" > @p1');
  expect(body.sql).not.toContain('COUNT');
  await route.fulfill({
    json: { name: 'filtered', columns: [{ name: 'id', type: 'integer' }], rows: [[91], [92]] },
  });
  await expect(page.getByRole('cell', { name: '91' })).toBeVisible();
  await button('Удалить шаг 2').click();
  await button('Отменить').click();
  await expect(page.getByText(/Шаг 1 · Ответ/)).toBeVisible();
  await expect(page.getByText(/Ответ устарел/)).toBeVisible();
  await expect(button('Скачать')).toHaveCount(0);
});

test('@UX05.05 Группировка и условие остаются у своего шага и вкладки', async ({ page }) => {
  await session(page, 'viewer');
  const query = {
    source: { kind: 'postgres', connection: 'sales', schema: 'public', table: 'orders' },
    steps: [
      {
        kind: 'filter',
        condition: { logic: 'AND', conditions: [{ column: 'id', op: '>', value: '90' }] },
      },
      { kind: 'limit', count: 10 },
    ],
  };
  const tabs = ['tab1', 'tab2'].map((id) => ({
    id,
    state: { builder: true, builderStep: 'b' },
    steps: [{ id: 'b', mode: 'builder', execution: 'source', query }],
  }));
  let saved = JSON.stringify({ schema_version: 2, tabs });
  await page.route(draft, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postData()!;
    return r.fulfill({ body: saved, headers: { ETag: '"1"' } });
  });
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  let runs = 0;
  await page.route(sessions + '/' + id + '/sql', (r) => {
    runs++;
    return r.fulfill({
      json: { name: 'orders', columns: [{ name: 'id', type: 'integer' }], rows: [[91]] },
    });
  });
  await page.goto('/exploration');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const field = (name: string) => page.getByLabel(name, { exact: true });
  await button('Выполнить').click();
  await expect(page.getByRole('cell', { name: '91' })).toBeVisible();
  await page.getByLabel('Новый шаг').selectOption('group');
  await button('Добавить шаг').click();
  await field('Группировать по 1').fill('city');
  await page.getByLabel('Агрегация').selectOption('SUM');
  await field('Колонка для расчёта').fill('amount');
  const alias = field('Имя результата');
  const title = 'Суммарные продажи по городу';
  await alias.fill(title);
  await alias.press('ArrowLeft');
  await button('Вкладка 2').click();
  await button('Изменить шаг 1').click();
  await field('Значение').fill('1234');
  await button('Вкладка 1').click();
  await expect(alias).toHaveValue(title);
  await expect(alias).toBeFocused();
  await expect(alias).toHaveJSProperty('selectionStart', title.length - 1);
  await expect(page.getByLabel('Агрегация')).toHaveValue('SUM');
  await expect(field('Колонка для расчёта')).toHaveValue('amount');
  await expect(page.getByText('Шаг не применён', { exact: true }).first()).toBeVisible();
  await expect(page.getByRole('cell', { name: '91' })).toBeVisible();
  await expect(button('Скачать')).toBeVisible();
  expect(runs).toBe(1);
  await checkThemes(page, 'q505');
  await button('Отменить правку').click();
  await button('Вкладка 2').click();
  await expect(field('Значение')).toHaveValue('1234');
  await button('SQL').click();
  await button('Конструктор').click();
  await expect(field('Значение')).toHaveValue('1234');
  await expect(field('Значение')).toBeFocused();
  await button('Изменить шаг 2').click();
  await field('Число строк').fill('');
  await expect(button('Применить шаг')).toBeDisabled();
  await button('Изменить шаг 1').click();
  await expect(field('Значение')).toHaveValue('1234');
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  expect(saved).not.toContain(title);
  expect(saved).not.toContain('1234');
  await button('Применить шаг').click();
  await expect.poll(() => saved).toContain('1234');
  const applied = JSON.parse(saved).tabs;
  expect(applied[0].steps[0].query).toEqual(query);
  expect(applied[1].steps[0].query.steps[1]).toEqual(query.steps[1]);
  await expect(field('Число строк')).toHaveValue('');
  await expect(button('Применить шаг')).toBeDisabled();
  await expect(page.getByText('Укажите положительный лимит строк.')).toBeVisible();
  await button('Закрыть текущую вкладку').click();
  await button('Новая вкладка').click();
  await button('Конструктор').click();
  await expect(button('Применить источник')).toBeVisible();
  await button('Применить источник').click();
  await expect(field('Число строк')).toHaveCount(0);
  expect(runs).toBe(1);
});

test('@UX05.05 Источник восстанавливается, секрет фильтра запрашивается заново', async ({
  page,
}) => {
  await session(page, 'viewer');
  const writes: string[] = [];
  await page.route(draft, (r) => {
    const body = r.request().postData() ?? 'null';
    if (r.request().method() === 'PUT') writes.push(body);
    return r.fulfill({ body, headers: { ETag: '"1"' } });
  });
  await page.goto('/exploration');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await button('Конструктор').click();
  await page.getByLabel('Подключение', { exact: true }).fill('sales');
  const table = page.getByLabel('Таблица', { exact: true });
  await table.fill('orders');
  await button('Новая вкладка').click();
  await button('Вкладка 1').click();
  await expect(table).toHaveValue('orders');
  await expect(table).toBeFocused();
  await button('Применить источник').click();
  await page.getByLabel('Новый шаг').selectOption('filter');
  await button('Добавить шаг').click();
  await page.getByLabel('Колонка', { exact: true }).fill('api_token');
  const secret = page.getByLabel(/^Значение/);
  await secret.fill('private-value');
  await button('Вкладка 2').click();
  await button('Вкладка 1').click();
  await expect(secret).toHaveAttribute('type', 'password');
  await expect(secret).toHaveValue('');
  await expect(button('Применить шаг')).toBeDisabled();
  await expect(page.getByText('Сохраняем…')).toHaveCount(0);
  expect(writes.join('')).not.toContain('private-value');
});

test('@UX05.07 D02 · отбор по числовому коду совпадает с детализацией', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/execute', (r) =>
    r.fulfill({
      json: {
        name: 'orders',
        columns: [
          { name: 'code', type: 'string' },
          { name: 'amount', type: 'integer' },
        ],
        rows: [
          ['001', 100],
          ['1', 150],
          ['01', 250],
          ['2', 100],
        ],
      },
    }),
  );
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('db');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('orders');
  await button('Выполнить').click();
  const records = page.getByRole('table', { name: 'orders' }).locator('tbody tr');
  await button('001').click();
  await button('Оставить').click();
  await expect(records).toHaveCount(1);
  await button('Отменить шаг').click();
  const cast = async () => {
    await button('Колонка code').click();
    await page.getByRole('combobox', { name: 'Действие', exact: true }).selectOption('cast');
  };
  await cast();
  await expect(page.getByRole('dialog')).toContainText('001');
  await button('Отмена').click();
  await expect(button('Колонка code')).toContainText('Текст');
  await checkThemes(page, 'ux507', cast);
  await cast();
  await button('Применить').click();
  await expect(button('Колонка code')).toContainText('Число');
  await button('Детализация').click();
  await page.getByRole('combobox', { name: 'Показатель', exact: true }).selectOption('1');
  await page.getByRole('combobox', { name: 'Измерение' }).selectOption('0');
  await button('001').click();
  await expect(page.getByText('Итого 500', { exact: true })).toBeVisible();
  await button('Таблица').click();
  await button('001').click();
  await button('Оставить').click();
  await expect(records).toHaveCount(3);
  await expect(records.locator('td:last-child')).toHaveText(['100', '150', '250']);
});

test('@UX05.07 X02 · типы до загрузки и ошибка в числовой колонке', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  const rows = [...Array.from({ length: 100 }, () => ['001', '100']), ['1', 'ошибка']];
  const tsv = ['code\tпродажи', ...rows.map((row) => row.join('\t'))].join('\n');
  await page.route(sessions + '/' + id + '/files?*', (r) => {
    expect(r.request().postDataBuffer()?.toString()).toBe(tsv);
    return r.fulfill({
      json: {
        name: 'orders',
        columns: [
          { name: 'code', type: 'string' },
          { name: 'продажи', type: 'string' },
        ],
        rows,
      },
    });
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.goto('/exploration');
  await button('Файл или вставка').click();
  await page.getByLabel('Выберите файл CSV').setInputFiles({
    name: 'sample.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from('old_code,amount\n001,50'),
  });
  await expect(page.getByText(/old_code/)).toBeVisible();
  await page.getByLabel('Способ загрузки').selectOption('tsv');
  await page.getByLabel('Вставьте таблицу из Excel').fill(tsv);
  await expect(page.getByText(/old_code/)).toHaveCount(0);
  await expect(page.getByText(/продажи/).first()).toBeVisible();
  await button('Загрузить').click();
  await expect(button('Колонка продажи')).toContainText('Текст');
  await button('График').click();
  await expect(page.locator('p[role=status]').filter({ hasText: 'продажи' })).toContainText(
    'Число',
  );
  await button('Таблица').click();
  await button('Колонка продажи').click();
  await page.getByRole('combobox', { name: 'Действие', exact: true }).selectOption('cast');
  await expect(page.getByRole('dialog')).toContainText('ошибка');
  await expect(button('Применить')).toBeDisabled();
  await page.keyboard.press('Escape');
  await expect(button('Колонка продажи')).toContainText('Текст');
  await expect(button('Отменить шаг')).toHaveCount(0);
});

test('@UX05.08 D01 · все операции графика раскрываются по партнёру без пересечений', async ({
  page,
}) => {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/execute', (r) =>
    r.fulfill({
      json: {
        name: 'orders',
        columns: [
          { name: 'id', type: 'integer' },
          { name: 'partner', type: 'string' },
          { name: 'amount', type: 'integer' },
        ],
        rows: [
          [1, null, 100],
          [2, null, 300],
          [3, '', 100],
          [4, 'NULL', 0],
          [5, 'X', null],
        ],
      },
    }),
  );
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const metric = page.getByRole('combobox', { name: 'Показатель', exact: true });
  const ids = page.getByRole('table', { name: 'orders' }).locator('tbody td:first-child');
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('db');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('orders');
  await button('Выполнить').click();
  await expect(ids).toHaveText(['1', '2', '3', '4', '5']);
  await button('График').press('Enter');
  await page.getByLabel('Вид графика').selectOption('bar');
  await metric.selectOption('amount');
  const values = page.locator('details').filter({ hasText: 'Значения графика' });
  await values.locator('summary').press('Enter');
  await expect(values.locator('tbody td')).toHaveText([
    'Пропуск · 1',
    '100',
    'Пропуск · 2',
    '300',
    'Пустая строка',
    '100',
    'Текст «NULL»',
    '0',
    'X',
    '—',
  ]);
  await checkThemes(page, 'ux508');
  await button('Детализация').press('Enter');
  await metric.selectOption({ label: '≈ Сумма · amount' });
  const dimension = page.getByRole('combobox', { name: 'Измерение' });
  await dimension.selectOption({ label: 'partner' });
  await expect(page.getByText('Итого 500', { exact: true })).toBeVisible();
  await checkThemes(page, 'ux508groups');
  for (const [name, total, records] of [
    ['Пропуск', '400', ['1', '2']],
    ['Пустая строка', '100', ['3']],
    ['Текст «NULL»', '0', ['4']],
    ['X', '—', ['5']],
  ] as const) {
    await button(name).press('Enter');
    await expect(dimension).toBeFocused();
    await expect(page.getByRole('navigation', { name: 'Путь детализации' })).toContainText(
      'partner · ' + name,
    );
    await expect(page.getByText('Итого ' + total, { exact: true })).toBeVisible();
    await expect(ids).toHaveText([...records]);
    await button('Все записи').press('Enter');
  }
  await dimension.selectOption({ label: 'amount' });
  await button('0').press('Enter');
  await expect(ids).toHaveText(['4']);
  await button('Статистика').press('Enter');
  await button('partner').press('Enter');
  const top = page.getByRole('region', { name: 'Статистика результата' });
  await expect(top.locator('dt')).toHaveText(['Пропуск', 'Пустая строка', 'Текст «NULL»', '"X"']);
});

test('@UX05.09 Расчёт 505 заказов сохраняется между столбцами, кругом и тепловой картой', async ({
  page,
}) => {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  const rows = [
    ['А', 'Омск', 1, 63760.5],
    ['Б', 'Омск', 2, 31752],
    ['А', 'Москва', 3, 63504],
    ['Б', 'Москва', 4, 32130],
    ...Array.from({ length: 501 }, (_, i) => ['А', 'Омск', i + 5, 1]),
  ];
  await page.route(sessions + '/' + id + '/execute', (r) =>
    r.fulfill({
      json: {
        name: 'orders',
        columns: [
          { name: 'shop', type: 'string' },
          { name: 'city', type: 'string' },
          { name: 'id', type: 'integer' },
          { name: 'total', type: 'number' },
        ],
        rows,
        completeness: 'truncated',
        row_limit: 505,
      },
    }),
  );
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('db');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('orders');
  await page.getByRole('button', { name: 'Выполнить', exact: true }).click();
  await page.getByRole('button', { name: 'График', exact: true }).press('Enter');
  const kind = page.getByLabel('Вид графика');
  const calculation = page.getByRole('combobox', { name: 'Расчёт', exact: true });
  await kind.selectOption('bar');
  await page.getByRole('combobox', { name: 'Ось X', exact: true }).selectOption('city');
  await page.getByRole('combobox', { name: 'Показатель', exact: true }).selectOption('total');
  await expect(calculation).toHaveValue('rows');
  await calculation.selectOption('sum');
  await kind.selectOption('pie');
  await expect(calculation).toHaveValue('sum');
  await expect(page.getByText('Результат усечён · Получено 505 · Лимит 505')).toBeVisible();
  const values = page.locator('details').filter({ hasText: 'Значения графика' });
  await values.locator('summary').press('Enter');
  await expect(values.locator('tbody td')).toHaveText(['Омск', '96013.5', 'Москва', '95634']);
  await expect(page.getByRole('list', { name: 'Серии графика' }).locator('li')).toHaveCount(2);
  await calculation.focus();
  await expect(calculation).toBeFocused();
  await checkThemes(page, 'ux509');
  await kind.selectOption('heatmap');
  await values.locator('summary').press('Enter');
  await expect(values.locator('tbody td')).toHaveText([
    'Омск',
    'А',
    '64261.5',
    'Омск',
    'Б',
    '31752',
    'Москва',
    'А',
    '63504',
    'Москва',
    'Б',
    '32130',
  ]);
  await kind.selectOption('pie');
  await calculation.selectOption('rows');
  await expect(page.getByText(/Много секторов \(505\)/)).toBeVisible();
  await kind.selectOption('heatmap');
  await expect(values).toHaveCount(0);
  await page.getByRole('button', { name: 'Суммировать' }).press('Enter');
  await expect(values).toBeVisible();
});

test('@UX05.10 Продажи по городам и явная сумма за каждый день', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(draft, (r) => r.fulfill({ body: 'null', headers: { ETag: '"1"' } }));
  await page.route(sessions, (r) => r.fulfill({ status: 201, json: { id } }));
  await page.route(sessions + '/' + id + '/execute', (r) =>
    r.fulfill({
      json: {
        name: 'sales',
        columns: [
          { name: 'day', type: 'date' },
          { name: 'city', type: 'string' },
          { name: 'sales', type: 'number' },
        ],
        rows: [
          ['2026-12-29', 'Казань', 8400],
          ['2026-12-28T00:00:00Z', 'Пермь', 12000],
          ['2026-12-28T00:00:00Z', 'Казань', 9300],
        ],
        completeness: 'complete',
        row_limit: 100000,
      },
    }),
  );
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.goto('/exploration');
  await page.getByLabel('Подключение', { exact: true }).fill('db');
  await page.getByRole('textbox', { name: 'Таблица' }).fill('sales');
  await button('Выполнить').click();
  await button('График').press('Enter');
  await expect(page.getByLabel('Вид графика')).toHaveValue('line');
  const values = page.locator('details').filter({ hasText: 'Значения графика' });
  await expect(values).toHaveCount(0);
  const split = page.getByRole('combobox', { name: 'Разбить по', exact: true });
  await split.selectOption('city');
  await values.locator('summary').press('Enter');
  await expect(values.locator('thead th')).toHaveText(['Точка', 'Казань', 'Пермь']);
  await expect(values.locator('tbody td')).toHaveText([
    '28.12.2026',
    '9300',
    '12000',
    '29.12.2026',
    '8400',
    '—',
  ]);
  await checkThemes(page, 'ux510', async () => {
    await button('На весь экран').press('Enter');
    await expect(
      page.getByRole('dialog').getByRole('list', { name: 'Серии графика' }),
    ).toContainText('Пермь');
  });
  await split.selectOption('');
  await expect(values).toHaveCount(0);
  await page.getByRole('combobox', { name: 'Расчёт', exact: true }).selectOption('sum');
  await values.locator('summary').press('Enter');
  await expect(values.locator('tbody td')).toHaveText([
    '28.12.2026',
    '21300',
    '29.12.2026',
    '8400',
  ]);
});
