import { expect, test } from '@playwright/test';
import { button, captureSample, mock, open } from './graph-fixture';
test('@F26 выборка, устаревание и срок', async ({ page }) => {
  await page.clock.install();
  const requests = await mock(page, {
    tables: [
      { name: '_params', columns: [], row_count: 0, rows: [] },
      {
        name: 'orders',
        columns: [{ name: 'order_no', type: 'string' }],
        row_count: 150,
        rows: Array.from({ length: 100 }, (_, i) => [i === 0 ? null : i === 1 ? '' : 'N' + i]),
      },
    ],
  });
  await open(page, { uses_period: false });
  await button(page, 'Предпросмотр узла').click({ timeout: 3000 });
  await expect(page.getByText(/100 из 150/)).toBeVisible();
  await expect(page.getByRole('cell')).toHaveCount(100);
  await expect(page.getByText('_params')).toHaveCount(0);
  await expect(page.getByRole('cell').first()).toHaveText('null');
  await expect(page.getByRole('cell').nth(1)).toHaveText('""');
  await button(page, 'Выбрать sql').click();
  await expect(page.getByText(/устарел/)).toBeVisible();
  await page.clock.fastForward(3601000);
  await expect(page.getByText(/Срок.*истёк/)).toBeVisible();
  await expect(page.getByRole('cell')).toHaveCount(0);
  expect(requests).toEqual([expect.stringMatching(/runs\/preview$/)]);
});

test('@F26 @UX19.01 ручной параметр, повтор исходного снимка и правка до ответа', async ({
  page,
}) => {
  const requests = await mock(page, { tables: [] });
  const sent: { body: string | null; key: string }[] = [];
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/v1/runs/preview', async (route) => {
    const r = route.request();
    sent.push({ body: r.postData(), key: r.headers()['idempotency-key']! });
    if (sent.length === 1) return route.abort();
    await wait;
    await route.fallback();
  });
  await open(page, {
    default_period: 'yesterday',
    parameters: [
      {
        name: 'price',
        title: 'Цена',
        required: true,
        type: 'integer',
        options_from: { node: 'external', field: 'n' },
      },
    ],
  });
  const start = button(page, 'Предпросмотр узла');
  await expect(start).toBeDisabled();
  await button(page, 'Параметры').click();
  await page.getByLabel('Цена').fill('9007199254740993');
  await start.click();
  await expect(start).toBeDisabled();
  await expect(
    page.getByRole('alert').getByRole('link', { name: 'Открыть журнал' }),
  ).toHaveAttribute('href', '/runs');
  await button(page, 'Проверить исходный запрос').press('Enter');
  await expect(start).toBeDisabled();
  await button(page, 'Опустить узел').click();
  release();
  await expect(page.getByText(/Готово.*устарел/)).toBeVisible();
  expect(sent).toHaveLength(2);
  expect(sent[1]).toEqual(sent[0]);
  expect(sent[0]?.key).toBeTruthy();
  expect(sent[0]?.body).toContain('"price":9007199254740993');
  expect(sent[0]?.body).toContain('"period":{"preset":"yesterday"}');
  expect(requests).toHaveLength(2);
  await button(page, 'Свойства').click();
  await button(page, 'Схема').click();
  await expect(page.getByText(/устарел/)).toBeVisible();
  await button(page, 'Параметры').click();
  await expect(page.getByLabel('Цена')).toHaveValue('9007199254740993');
});

test('@F26 незавершённое ограничение не ломает схему', async ({ page }) => {
  await open(page, { parameters: [{ name: 'n', type: 'integer', default: 1, minimum: 'x' }] });
  await expect(button(page, 'Предпросмотр узла')).toBeDisabled();
  await expect(page.getByText('Проверьте параметры отчёта в свойствах.')).toBeVisible();
  await button(page, 'JSON').click();
  await expect(button(page, 'Схема')).toBeVisible();
});

test('@F26 локальная отмена в параметрах и очистка результата при выходе', async ({ page }) => {
  await mock(page, { tables: [{ name: 'private_data', columns: [], rows: [], row_count: 0 }] });
  await open(page, {
    uses_period: false,
    parameters: [{ name: 'city', type: 'string', title: 'Город' }],
  });
  await button(page, 'Выбрать a').click();
  await button(page, 'Опустить узел').click();
  await button(page, 'Параметры').click();
  const city = page.getByLabel('Город');
  await city.pressSequentially('test');
  await city.press('Control+z');
  await expect(city).toHaveValue('');
  await expect(button(page, 'Отменить')).toBeEnabled();
  await button(page, 'Предпросмотр узла').click();
  await expect(page.getByText('private_data · Нет строк · 0')).toBeVisible();
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 401 }));
  await page.evaluate(() => {
    const ch = new BroadcastChannel('prism-session');
    ch.postMessage('ended');
    ch.close();
  });
  await expect(button(page, 'Войти')).toBeVisible();
  await expect(page.getByText(/private_data/)).toHaveCount(0);
});

test('@R05 Тест нового документа скрывает чужие файлы и очищает просмотр при выходе', async ({
  page,
}) => {
  await open(page);
  await page.goto('/reports/new');
  await button(page, 'JSON').click();
  await page.getByLabel('JSON отчёта').fill(
    JSON.stringify({
      schema_version: 2,
      name: 'SLA',
      title: 'Приватный расчёт',
      uses_period: false,
      nodes: [{ id: 'a', component: 'snk.report', properties: { formats: ['csv'] } }],
    }),
  );
  await button(page, 'Применить').click();
  const id = '00000000-0000-4000-8000-000000000001';
  const path = '/api/v1/runs/' + id;
  const url = path + '/artifacts/' + id;
  let owner = 'other';
  let reads = 0;
  await page.route('**/api/v1/runs/test', (route) =>
    route.fulfill({ status: 202, json: { run_id: id, status_url: path } }),
  );
  await page.route('**' + path, (route) =>
    route.fulfill({
      json: {
        id,
        actor_id: owner,
        report_id: null,
        type: 'test',
        mode: 'test',
        state: 'succeeded',
        created_at: new Date(),
        nodes: [],
        deliveries: [],
        artifacts: [
          {
            id,
            export_node: 'a',
            format: 'html',
            name: 'private.html',
            size_bytes: 64,
            expires_at: new Date(Date.now() + 3600000),
            download_url: url,
          },
        ],
      },
    }),
  );
  await page.route('**' + url, (route) => {
    reads++;
    return route.fulfill({ contentType: 'text/html', body: '<p>Приватный расчёт</p>' });
  });
  await button(page, 'Тестовый запуск').click();
  await expect(page.getByRole('dialog')).toContainText('Результат недоступен.');
  await expect(page.getByRole('button', { name: /^Скачать/ })).toHaveCount(0);
  expect(reads).toBe(0);
  await button(page, 'К редактору').click();
  owner = 'editor';
  await button(page, 'Тестовый запуск').click();
  await expect(
    page.frameLocator('iframe').frameLocator('iframe').getByText('Приватный расчёт'),
  ).toBeVisible();
  await expect(button(page, 'Скачать private.html · выход a')).toBeVisible();
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 401 }));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(button(page, 'Войти')).toBeVisible();
  await expect(page.locator('iframe')).toHaveCount(0);
  await expect(page.getByText('private.html')).toHaveCount(0);
});

test('@R17 верхняя граница панели меняет высоту без потери выборки и параметров', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  const requests = await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [{ name: 'id', type: 'integer' }],
        rows: Array.from({ length: 50 }, (_, i) => [i]),
        row_count: 50,
      },
    ],
  });
  await open(page, {
    nodes: [
      { id: 'b', component: 'src.http' },
      { id: 'a', component: 'src.http' },
    ],
    uses_period: false,
    parameters: [{ name: 'city', type: 'string', title: 'Город' }],
  });
  await button(page, 'Выбрать a').click();
  await button(page, 'Параметры').click();
  const city = page.getByLabel('Город');
  await city.fill('Омск');
  const start = button(page, 'Предпросмотр узла');
  await start.click();
  const cells = page.getByRole('cell');
  await expect(cells).toHaveCount(50);
  const handle = page.getByRole('separator', { name: 'Высота панели данных' });
  await expect(handle).toHaveCSS('cursor', 'ns-resize');
  const canvas = page.locator('.react-flow');
  const canvasHeight = () => canvas.evaluate((el) => el.clientHeight);
  const value = () => handle.getAttribute('aria-valuenow');
  async function drag(y: number) {
    await handle.hover();
    await page.mouse.down();
    await page.mouse.move(640, y, { steps: 5 });
    await page.mouse.up();
    expect(await canvas.evaluate((el) => el.getBoundingClientRect().bottom)).toBeLessThanOrEqual(
      await handle.evaluate((el) => el.getBoundingClientRect().top),
    );
    await expect(start).toBeInViewport();
  }
  await expect(cells.nth(7)).not.toBeInViewport();
  for (const tab of ['Результат', 'Поля', 'Параметры']) {
    const current = button(page, tab);
    if (tab !== 'Результат') await current.click();
    await drag(0);
    expect(await value()).toBe(await handle.getAttribute('aria-valuemax'));
    if (tab === 'Результат') await expect(cells.nth(7)).toBeInViewport({ ratio: 1 });
    const small = await canvasHeight();
    expect(small).toBeGreaterThan(0);
    await drag(719);
    expect(await value()).toBe(await handle.getAttribute('aria-valuemin'));
    const before = await canvasHeight();
    expect(before).toBeGreaterThan(small);
    await handle.press('ArrowUp');
    await expect(handle).toHaveCSS('outline-style', 'solid');
    expect(await canvasHeight()).toBeLessThan(before);
    await handle.press('ArrowDown');
    expect(await canvasHeight()).toBe(before);
    await expect(current).toHaveAttribute('aria-expanded', 'true');
    await expect(start).toBeEnabled();
  }
  await expect(city).toHaveValue('Омск');
  await button(page, 'Свернуть данные').click();
  await expect(handle).toHaveCount(0);
  await button(page, 'Развернуть данные').click();
  await expect(cells).toHaveCount(50);
  await expect(button(page, 'Выбрать a')).toHaveAttribute('aria-pressed', 'true');
  await expect(button(page, 'Отменить')).toBeDisabled();
  expect(requests).toHaveLength(1);
});

const postgres = {
  id: 'a',
  component: 'src.postgres',
  connection: 'db',
  properties: { query: 'SELECT 1 AS value' },
};

test('@R18 выполнение текущего SQL с параметрами без сохранения', async ({ page }) => {
  const table = {
    name: 'a',
    columns: [{ name: 'value', type: 'integer' }],
    rows: [[1]],
    row_count: 1,
  };
  const requests = await mock(page, { tables: [table] });
  const writes: string[] = [];
  page.on('request', (r) => {
    if (['PUT', 'PATCH'].includes(r.method())) writes.push(r.url());
  });
  await open(page, {
    nodes: [postgres, { id: 'unfinished', component: 'src.http' }],
    default_period: 'yesterday',
    parameters: [{ name: 'price', title: 'Цена', required: true, type: 'integer' }],
  });
  const dialog = page.getByRole('dialog', { name: 'SQL' });
  const run = dialog.getByRole('button', { name: 'Выполнить запрос' });
  await button(page, 'Развернуть SQL').click();
  await expect(run).toBeDisabled();
  await expect(dialog.getByText(/параметр/i)).toBeVisible();
  await button(page, 'Свернуть').click();
  await button(page, 'Параметры').click();
  await page.getByLabel('Цена').fill('42');
  await button(page, 'Развернуть SQL').click();
  const sql = dialog.getByRole('textbox');
  for (const value of [1, 2, 0]) {
    const query = value ? 'SELECT ' + value + ' AS value' : 'SELECT 1 AS value WHERE false';
    await sql.fill(query);
    await expect(dialog.getByRole('table')).toHaveCount(0);
    table.rows = value ? [[value]] : [];
    table.row_count = table.rows.length;
    const sent = page.waitForRequest('**/api/v1/runs/preview');
    await run.click();
    expect((await sent).postDataJSON()).toMatchObject({
      scope: 'branch',
      mode: 'preview',
      node_id: 'a',
      period: { preset: 'yesterday' },
      params: { price: 42 },
      dsl: { nodes: [{ ...postgres, properties: { query } }, { id: 'unfinished' }] },
    });
    await expect(dialog.getByRole('columnheader')).toContainText('value');
    if (value) await expect(dialog.getByRole('cell')).toHaveText(String(value));
    else await expect(dialog.getByText(/Нет строк · 0/)).toBeVisible();
  }
  await page.route(/\/api\/v1\/runs\/[0-9a-f-]+$/, (r) =>
    r.fulfill({
      json: {
        id: r.request().url().split('/').pop(),
        mode: 'preview',
        type: 'preview',
        state: 'failed',
        created_at: new Date(),
        nodes: [
          {
            node_id: 'a',
            component: 'src.postgres',
            state: 'failed',
            duration_ms: 1,
            code: 'source_failed',
          },
        ],
        deliveries: [],
        artifacts: [],
        error: { code: 'postgres_syntax_error' },
      },
    }),
  );
  await sql.fill('SELEC 2 AS value');
  await run.click();
  await expect(dialog.getByRole('alert')).toContainText(
    'Синтаксическая ошибка в запросе PostgreSQL',
  );
  await expect(dialog.getByRole('table')).toHaveCount(0);
  await expect(dialog.getByText('Повторить чтение')).toHaveCount(0);
  await expect(sql).toHaveValue('SELEC 2 AS value');
  await expect(sql).toBeEditable();
  expect(writes).toEqual([]);
  expect(requests).toEqual(Array(4).fill(expect.stringMatching(/runs\/preview$/)));
});

test('@R18 правка во время запроса, смена подключения и выход', async ({ page }) => {
  await page.route('**/api/v1/editor/postgres/completions', (route) => {
    const { cursor } = route.request().postDataJSON();
    return route.fulfill({ json: { from: cursor, to: cursor, items: [] } });
  });
  const requests = await mock(page, {
    tables: [
      {
        name: 'a',
        columns: [{ name: 'value', type: 'string' }],
        row_count: 150,
        rows: Array.from({ length: 150 }, (_, i) => [
          i === 0 ? null : i === 1 ? '' : 'private_value',
        ]),
      },
    ],
  });
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    '**/api/v1/runs/preview',
    async (r) => {
      await wait;
      await r.fallback();
    },
    { times: 1 },
  );
  await open(page, { nodes: [postgres], uses_period: false });
  const dialog = page.getByRole('dialog', { name: 'SQL' });
  const run = dialog.getByRole('button', { name: 'Выполнить запрос' });
  const expand = button(page, 'Развернуть SQL');
  await expand.click();
  await run.click();
  await expect(run).toBeDisabled();
  await dialog.getByRole('textbox').fill('SELECT value FROM orders');
  release();
  await expect(run).toBeEnabled();
  await expect(dialog.getByRole('table')).toHaveCount(0);
  await run.click();
  const cells = dialog.getByRole('cell');
  await expect(cells).toHaveCount(100);
  await expect(dialog.getByText(/100 из 150/)).toBeVisible();
  await expect(cells.first()).toHaveText('null');
  await expect(cells.nth(1)).toHaveText('""');
  await button(page, 'Свернуть').click();
  const connection = page.getByLabel('Подключение', { exact: true });
  await connection.selectOption('');
  await expand.click();
  await expect(dialog.getByRole('table')).toHaveCount(0);
  await button(page, 'Свернуть').click();
  await connection.selectOption('db');
  await expand.click();
  await run.click();
  await expect(cells).toHaveCount(100);
  expect(requests).toHaveLength(3);
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 401 }));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(button(page, 'Войти')).toBeVisible();
  await expect(page.getByText('private_value')).toHaveCount(0);
});

for (const mode of ['test', 'preview']) {
  test(
    '@G01 № 053 ошибки параметров ' + mode + ' относятся только к отправленным значениям',
    async ({ page }) => {
      const preview = mode === 'preview';
      await page.route('**/api/v1/runs/' + mode, (route) =>
        route.fulfill({
          status: 422,
          json: {
            error: 'validation_failed',
            truncated: true,
            fields: [
              { path: '/params/region', code: 'param_pattern' },
              { path: '/params/count', code: 'param_range' },
              { path: preview ? '/period' : '/params/foreign', code: 'param_type' },
              { path: '/dsl/nodes/0/properties/script', code: 'lua_compile' },
            ],
          },
        }),
      );
      const report = {
        uses_period: false,
        parameters: [
          { name: 'region', title: 'Регион', type: 'string', required: true },
          { name: 'count', title: 'Количество', type: 'integer', required: true },
        ],
      };
      await open(page, report);
      if (!preview) {
        await page.goto('/reports/new');
        await button(page, 'JSON').click();
        await page.getByLabel('JSON отчёта').fill(
          JSON.stringify({
            schema_version: 2,
            ...report,
            nodes: [{ id: 'xf_lua', component: 'xf.lua' }],
          }),
        );
        await button(page, 'Применить').click();
      }
      await button(page, preview ? 'Параметры' : 'Тестовый запуск').click();
      const area = preview ? page.locator('footer') : page.getByRole('dialog');
      const region = area.getByLabel('Регион');
      const count = area.getByLabel('Количество');
      await region.fill('abc');
      await count.fill('9007199254740993');
      await button(page, preview ? 'Предпросмотр узла' : 'Запустить тест').click();
      await expect(area.getByRole('group', { name: 'Ошибки формы' })).toBeVisible();
      await expect(region).toHaveAccessibleDescription(/не соответствует шаблону/);
      await expect(count).toHaveAccessibleDescription(/Вне диапазона/);
      await expect(area).not.toContainText(/foreign|Проверьте тип значения параметра/);
      await count.fill('9007199254740992');
      await expect(count).toHaveAccessibleDescription('');
      await expect(area).not.toContainText(/Вне диапазона/);
      await expect(region).toHaveAccessibleDescription(/не соответствует шаблону/);
      await expect(area).toContainText('Код Lua');
      await expect(area).toContainText('Показаны не все ошибки');
      await expect(area).toContainText('Проверьте состав параметров и период в свойствах отчёта.');
      if (preview) {
        await button(page, 'Выбрать sql').click();
        await expect(region).toHaveAccessibleDescription('');
        await expect(area).not.toContainText('Код Lua');
      }
    },
  );
}

const stage = { ...postgres, id: 'stage_data' };
const summary = {
  id: 'summary',
  component: 'xf.sql',
  inputs: ['stage_data'],
  properties: { sql: 'SELECT * FROM stage_data' },
};

for (const [condition, on_fail, state, expected] of [
  ['true', 'fail', 'succeeded', 'Условие выполнено.'],
  ['false', 'warn', 'warned', 'Условие не выполнено. Выполнение продолжено.'],
  ['false', 'fail', 'failed', 'Условие не выполнено. Выполнение остановлено.'],
  ['ancestor', 'fail', 'failed', 'summary · Столбец «nonexistent» не найден.'],
] as const) {
  test('@C03 проба qa.assert и предка — ' + condition + ' / ' + on_fail, async ({ page }) => {
    const ancestor = condition === 'ancestor';
    const sql = ancestor ? 'SELECT nonexistent FROM stage_data' : summary.properties.sql;
    const check = {
      id: 'check_sum',
      component: 'qa.assert',
      inputs: ['summary'],
      properties: {
        sql: `SELECT ${ancestor ? 'true' : condition} AS ok, 'Проверка суммы' AS message FROM summary`,
        on_fail,
      },
    };
    await mock(
      page,
      {
        tables: [
          {
            name: 'summary',
            columns: [{ name: 'value', type: 'integer' }],
            rows: [[1]],
            row_count: 1,
          },
        ],
      },
      {
        node_id: ancestor ? summary.id : check.id,
        component: ancestor ? summary.component : check.component,
        state,
        duration_ms: 1,
        message: 'private-row',
        code: ancestor ? 'sql_failed' : state === 'succeeded' ? undefined : 'assertion_failed',
        missing_column: ancestor ? 'nonexistent' : undefined,
      },
    );
    await page.route('**/reports/42/validate', (r) => r.fulfill({ json: { valid: true } }));
    await open(page, {
      uses_period: false,
      nodes: [
        stage,
        { ...summary, properties: { sql } },
        check,
        {
          id: 'out',
          component: 'snk.report',
          inputs: ['summary'],
          properties: { formats: ['csv'] },
        },
      ],
    });
    await button(page, 'Выбрать check_sum').click();
    await button(page, 'Предпросмотр узла').click();
    const panel = page.locator('footer');
    await expect(panel).toContainText(expected);
    if (state !== 'failed') await expect(panel.getByRole('cell')).toHaveText('1');
    await button(page, 'Проверить').click();
    await expect(page.getByText('Проверка пройдена')).toContainText('описания отчёта');
    await expect(panel).toContainText(expected);
    await expect(page.locator('body')).not.toContainText(
      /private-row|private-driver|Результат устарел/,
    );
  });
}

test('@D07 автоматическая выборка ждёт параметр и читает источник один раз', async ({ page }) => {
  const requests = await mock(page, {
    tables: [
      { name: 'events', columns: [{ name: 'n', type: 'integer' }], rows: [[1]], row_count: 501 },
    ],
    sample: { row_count: 500, truncated: true, expires_at: new Date(Date.now() + 300000) },
  });
  const a = {
    id: 'a',
    component: 'src.zabbix',
    connection: 'monitor',
    properties: { query: '{"method":"host.get"}' },
  };
  await open(page, {
    nodes: [a, { ...a, id: 'b' }, { id: 'unfinished', component: 'src.http' }],
    uses_period: false,
    parameters: [{ name: 'price', title: 'Цена', required: true, type: 'integer' }],
  });
  await button(page, 'Параметры').click();
  await expect(button(page, 'Предпросмотр узла')).toBeDisabled();
  expect(requests).toHaveLength(0);
  const sent = page.waitForRequest('**/api/v1/runs/preview');
  await page.getByLabel('Цена').fill('42');
  expect((await sent).postDataJSON()).toMatchObject({
    sample: 'auto',
    sample_draft_id: expect.stringMatching(/^[\da-f-]{36}$/),
    node_id: 'a',
    params: { price: 42 },
  });
  await button(page, 'Результат').click();
  await expect(page.getByText(/Выборка.*500.*усечена/)).toBeVisible();
  await button(page, 'Сдвинуть вправо').click();
  await button(page, 'Свойства').click();
  await button(page, 'Схема').click();
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(page.getByRole('cell')).toHaveText('1');
  expect(requests).toHaveLength(1);
  await page.route(
    /\/api\/v1\/runs\/[0-9a-f-]+$/,
    (route) =>
      route.fulfill({
        json: {
          id: route.request().url().split('/').pop(),
          mode: 'preview',
          type: 'preview',
          state: 'failed',
          created_at: new Date(),
          nodes: [],
          deliveries: [],
          artifacts: [],
          error: { code: 'sample_memory_limit' },
        },
      }),
    { times: 1 },
  );
  await button(page, 'Выбрать b').click();
  await expect(page.getByRole('alert')).toContainText('Недостаточно памяти для выборки');
  await button(page, 'Выбрать a').click();
  await expect(page.getByRole('cell')).toHaveText('1');
  expect(requests).toHaveLength(2);
});

test('@D07 полный сброс прекращает ожидание пробы несохранённого qa.assert', async ({ page }) => {
  const source = { id: 'a', component: 'src.http' };
  const check = {
    id: 'qa_assert',
    component: 'qa.assert',
    inputs: ['a'],
    properties: { sql: 'SELECT true AS ok' },
  };
  const requests = await mock(
    page,
    { tables: [] },
    { node_id: 'qa_assert', component: 'qa.assert', state: 'succeeded', duration_ms: 1 },
  );
  await open(page, { nodes: [source], uses_period: false });
  await button(page, 'JSON').click();
  const field = page.getByLabel('JSON отчёта');
  await field.fill(
    JSON.stringify({ ...JSON.parse(await field.inputValue()), nodes: [source, check] }),
  );
  await button(page, 'Применить').click();
  await button(page, 'Схема').click();
  await button(page, 'Выбрать qa_assert').click();
  const run = button(page, 'Предпросмотр узла');
  await run.click();
  await expect(page.getByText('Условие выполнено.')).toBeVisible();
  const reset = button(page, 'Сбросить изменения отчёта');
  await reset.click();
  await page.keyboard.press('Escape');
  await expect(page.getByText('Условие выполнено.')).toBeVisible();
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/v1/runs/preview', async (route) => {
    await wait;
    await route.fallback();
  });
  await run.click();
  await expect(run).toBeDisabled();
  await reset.click();
  const dialog = page.getByRole('dialog');
  await dialog.getByText('Сбросить изменения', { exact: true }).click();
  release();
  await expect(page.getByText(/Последнее выполнение/)).toHaveCount(0);
  await expect(page.getByText(/qa_assert/)).toHaveCount(0);
  await expect(button(page, 'Отменить')).toBeDisabled();
  expect(requests).toHaveLength(2);
});

test('@D07 смена выхода во время чтения отбрасывает запоздалый результат', async ({ page }) => {
  const table = {
    name: 'fresh',
    columns: [{ name: 'event', type: 'string' }],
    rows: [['current']],
    row_count: 1,
  };
  const requests = await mock(page, { tables: [table] });
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    '**/artifacts/*',
    async (route) => {
      await wait;
      await route.fulfill({ json: { tables: [{ ...table, name: 'a', rows: [['obsolete']] }] } });
    },
    { times: 1 },
  );
  const first = page.waitForRequest('**/artifacts/*');
  await open(page, {
    uses_period: false,
    nodes: [
      {
        id: 'a',
        component: 'src.zabbix',
        connection: 'monitor',
        properties: { query: '{"method":"host.get"}' },
      },
    ],
  });
  await first;
  await page.getByLabel('Выходная таблица').fill('fresh');
  const second = page.waitForRequest('**/api/v1/runs/preview');
  release();
  expect((await second).postDataJSON().dsl.nodes[0].output).toBe('fresh');
  await expect(page.getByRole('cell')).toHaveText('current');
  await expect(page.getByText('obsolete')).toHaveCount(0);
  expect(requests).toHaveLength(2);
});

test('@D07 @UX19.01 проверка сеанса до 202 не дублирует отправку', async ({ page }) => {
  const requests = await mock(page, { tables: [] });
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/v1/runs/preview', async (route) => {
    await wait;
    await route.fallback();
  });
  const first = page.waitForRequest('**/api/v1/runs/preview');
  await open(page, {
    uses_period: false,
    nodes: [
      {
        id: 'a',
        component: 'src.zabbix',
        connection: 'monitor',
        properties: { query: '{"method":"host.get"}' },
      },
    ],
  });
  await first;
  const session = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await session;
  release();
  await expect(page.getByText(/Результат отправки неизвестен/)).toBeVisible();
  await expect(
    page.getByRole('alert').getByRole('link', { name: 'Открыть журнал' }),
  ).toHaveAttribute('href', '/runs');
  await expect(button(page, 'Проверить исходный запрос')).toHaveCount(0);
  expect(requests).toHaveLength(1);
});

test('@D08 № 051/2 повтор SQL использует выборку и показывает пустой типизированный вход', async ({
  page,
}) => {
  const requests = await mock(page, {
    sampled: true,
    tables: [
      {
        name: 'stage_data',
        input_node_id: 'stage_data',
        columns: [{ name: 'amount', type: 'integer' }],
        rows: [],
        row_count: 0,
      },
    ],
  });
  await open(page, { uses_period: false, nodes: [stage, summary] });
  const links = await captureSample(page, 'stage_data');
  await button(page, 'Выбрать summary').click();
  for (const sql of [summary.properties.sql, 'SELECT amount FROM stage_data']) {
    if (sql !== summary.properties.sql) {
      await button(page, 'Развернуть SQL').click();
      await page.getByRole('dialog').getByRole('textbox').fill(sql);
      await button(page, 'Свернуть').click();
    }
    const sent = page.waitForRequest('**/api/v1/runs/preview');
    await button(page, 'Предпросмотр узла').click();
    expect((await sent).postDataJSON()).toMatchObject({
      ...links,
      node_id: 'summary',
      dsl: { nodes: [stage, { properties: { sql } }] },
    });
    await expect(page.locator('footer')).toContainText('На выборке');
    await button(page, 'Поля').click();
    await expect(page.locator('footer caption')).toContainText('Вход от stage_data');
    await expect(page.locator('footer th')).toContainText('amount integer');
  }
  expect(requests).toHaveLength(3);
});

test('@D08 № 051/2 неполная и истёкшая выборка не разрешают полное чтение', async ({ page }) => {
  await page.clock.install();
  const requests = await mock(page, { tables: [] });
  await open(page, {
    uses_period: false,
    nodes: [stage, postgres, { ...summary, inputs: ['a', 'stage_data'] }],
  });
  await captureSample(page, 'stage_data');
  await button(page, 'Выбрать summary').click();
  const run = button(page, 'Предпросмотр узла');
  await expect(run).toBeDisabled();
  await expect(page.locator('footer')).toContainText('Обновите выборку источника «a»');
  await page.clock.fastForward(60000);
  await captureSample(page, 'a');
  await button(page, 'Выбрать summary').click();
  await expect(run).toBeEnabled();
  await page.clock.fastForward(241000);
  await expect(run).toBeDisabled();
  await expect(page.locator('footer')).toContainText('Обновите выборку источника «stage_data»');
  await captureSample(page, 'stage_data');
  await button(page, 'Выбрать summary').click();
  await expect(run).toBeEnabled();
  expect(requests).toHaveLength(3);
});

test('@D08 № 051/2 запоздалый результат не показывает строки другого входа', async ({ page }) => {
  const requests = await mock(page, {
    sampled: true,
    tables: [
      {
        name: 'stage_data',
        input_node_id: 'stage_data',
        columns: [{ name: 'old_field', type: 'string' }],
        rows: [['old_result']],
        row_count: 1,
      },
    ],
  });
  await open(page, { uses_period: false, nodes: [stage, summary, postgres] });
  await captureSample(page, 'stage_data');
  await button(page, 'Выбрать summary').click();
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    '**/artifacts/*',
    async (route) => {
      await wait;
      await route.fallback();
    },
    { times: 1 },
  );
  const pending = page.waitForRequest('**/artifacts/*');
  const run = button(page, 'Предпросмотр узла');
  await run.click();
  await pending;
  await button(page, 'Выбрать a').click();
  release();
  await expect(run).toBeEnabled();
  await expect(page.locator('footer')).not.toContainText(/old_field|old_result/);
  expect(requests).toHaveLength(2);
});

test('@D08 № 051/2 смена ревизии требует обновить только затронутый источник', async ({ page }) => {
  const requests = await mock(page, { sampled: true, tables: [] });
  await open(page, {
    uses_period: false,
    nodes: [stage, postgres, { ...summary, inputs: ['a', 'stage_data'] }],
  });
  const first = await captureSample(page, 'stage_data');
  await captureSample(page, 'a');
  await button(page, 'Выбрать summary').click();
  await page.route(
    /\/api\/v1\/runs\/[0-9a-f-]+$/,
    (route) =>
      route.fulfill({
        json: {
          id: route.request().url().split('/').pop(),
          mode: 'preview',
          type: 'preview',
          state: 'failed',
          created_at: new Date(),
          nodes: [
            {
              node_id: 'a',
              component: 'src.postgres',
              state: 'failed',
              code: 'sample_unavailable',
              duration_ms: 1,
            },
          ],
          deliveries: [],
          artifacts: [],
          error: { code: 'sample_unavailable' },
        },
      }),
    { times: 1 },
  );
  const run = button(page, 'Предпросмотр узла');
  await run.click();
  const panel = page.locator('footer');
  await expect(panel).toContainText('Обновите выборку источника «a»');
  await expect(run).toBeDisabled();
  let reads = 0;
  page.on('request', (r) => {
    if (r.url().includes('/artifacts/')) reads++;
  });
  await button(page, 'Выбрать a').click();
  await expect(panel).toContainText('Обновите выборку источника «a»');
  expect(reads).toBe(0);
  const updated = await captureSample(page, 'a');
  await button(page, 'Выбрать summary').click();
  const sent = page.waitForRequest('**/api/v1/runs/preview');
  await run.click();
  expect((await sent).postDataJSON().sample_runs).toEqual({
    ...first.sample_runs,
    ...updated.sample_runs,
  });
  await expect(panel).toContainText('На выборке');
  expect(requests).toHaveLength(5);
});

test('@D09 № 051, 052 от автоматической выборки через SQL к Lua', async ({ page }) => {
  const calls = await mock(page, {
    sampled: true,
    tables: [
      { name: 'summary', columns: [{ name: 'total', type: 'integer' }], rows: [], row_count: 0 },
    ],
  });
  await page.route(
    '**/artifacts/*',
    (r) =>
      r.fulfill({
        json: {
          tables: [
            {
              name: 'src_http',
              columns: [{ name: 'amount', type: 'integer' }],
              rows: [[1234567]],
              row_count: 1,
            },
          ],
          sample: { row_count: 1, truncated: false, expires_at: new Date(Date.now() + 300000) },
        },
      }),
    { times: 1 },
  );
  await page.route('**/api/v1/editor/lua', (r) => {
    const { code, cursor, ...extra } = r.request().postDataJSON();
    expect(extra).toEqual({});
    expect(code).not.toContain('1234567');
    if (cursor !== undefined) expect(cursor).toBeLessThanOrEqual(code.length);
    return r.fulfill({ json: { from: 0, to: 0, items: [] } });
  });
  const external: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('postgres/completions')) external.push(r.url());
  });
  await open(page, {
    default_period: 'yesterday',
    nodes: [
      {
        id: 'monitoring',
        output: 'src_http',
        component: 'src.zabbix',
        connection: 'monitor',
        properties: { query: '{"method":"host.get"}' },
      },
      { ...summary, inputs: ['monitoring'] },
      {
        id: 'convert',
        component: 'xf.lua',
        inputs: ['summary'],
        properties: { script: 'return {}', outputs: [{ name: 'result' }] },
      },
      stage,
    ],
  });
  await expect(page.getByText(/Выборка для обработки/)).toBeVisible();
  await button(page, 'Выбрать summary').click();
  const sql = page.getByLabel('SQL', { exact: true });
  await sql.fill('SELECT * FROM ');
  const options = page.getByRole('listbox', { name: 'Подсказки SQL' }).getByRole('option');
  await expect(options).toContainText(['src_http']);
  await sql.press('Enter');
  await expect(sql).toHaveValue('SELECT * FROM src_http');
  await button(page, 'Развернуть SQL').click();
  const large = page.getByRole('dialog').getByRole('textbox');
  await large.fill('SELECT src_http.am');
  await expect(options).toHaveText(['amount']);
  await options.click();
  await expect(large).toHaveValue('SELECT src_http.amount');
  await large.press('Control+z');
  await expect(large).toHaveValue('SELECT src_http.am');
  await button(page, 'Свернуть').click();
  await expect(page.locator('dialog[aria-label="SQL"]')).toHaveCount(0);
  await expect(sql).toHaveValue('SELECT src_http.am');
  await sql.fill('SELECT amount AS total FROM src_http');
  const sent = page.waitForRequest('**/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await sent).postDataJSON().sample_runs).toEqual({ monitoring: expect.any(String) });
  await expect(page.locator('footer')).toContainText('На выборке');
  await button(page, 'Выбрать convert').click();
  const lua = page.getByLabel('Lua', { exact: true });
  const verified = page.waitForResponse('**/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await verified;
  await lua.fill('return inputs.summary.records[1].');
  const fields = page.getByRole('listbox', { name: 'Подсказки Lua' }).getByRole('option');
  await expect(fields).toHaveText(['total']);
  await lua.press('Enter');
  await expect(lua).toHaveValue('return inputs.summary.records[1].total');
  await button(page, 'Параметры').click();
  await page.getByLabel('Период', { exact: true }).selectOption('today');
  await button(page, 'Результат').click();
  await expect(page.getByText(/Обновите выборку источника/).first()).toBeVisible();
  await expect(page.getByText(/Поля · inputs.summary/)).toHaveCount(0);
  await button(page, 'Удалить вход summary').click();
  await page.getByLabel('Добавить вход', { exact: true }).selectOption('stage_data');
  await lua.fill('return inputs.');
  await expect(fields).toHaveText(['stage_data']);
  await lua.press('Escape');
  await expect(fields).toHaveCount(0);
  expect(calls.filter((url) => url.endsWith('/runs/preview'))).toHaveLength(2);
  expect(external).toEqual([]);
});

test('@D10 № 114 Shift проверяет поле и тип на пустой выборке после ручного ввода', async ({
  page,
}) => {
  const requests = await mock(page, {
    sample: { row_count: 0, truncated: false, expires_at: new Date(Date.now() + 300000) },
    tables: [
      {
        name: 'data',
        columns: [
          { name: 'id', type: 'integer' },
          { name: 'region', type: 'string' },
        ],
        rows: [],
        row_count: 0,
      },
    ],
  });
  await open(page, {
    name: 'Shift',
    uses_period: false,
    nodes: [{ id: 'data', component: 'src.http' }],
    parameters: [
      {
        name: 'region',
        title: 'Регион',
        type: 'string',
        required: true,
        options_from: { node: 'data', field: 'unknown_column' },
      },
    ],
  });
  await button(page, 'Параметры').click();
  await page.getByLabel('Регион').fill('Север');
  await button(page, 'Предпросмотр узла').click();
  await expect(page.getByText(/Готово/).first()).toBeVisible();
  await button(page, 'Свойства').click();
  await expect(page.getByText(/data\.unknown_column.*нет такого поля/)).toBeVisible();
  const field = page.getByLabel('Поле', { exact: true });
  await field.fill('id');
  await expect(page.getByText(/data\.id.*Целое число.*Строка/)).toBeVisible();
  await field.fill('region');
  await expect(page.getByText(/data\.region.*совместим/)).toBeVisible();
  expect(requests).toHaveLength(1);
});

test('@D10 № 114 поздняя проба не подтверждает список после смены типа', async ({ page }) => {
  const requests = await mock(page, {
    sample: { row_count: 0, truncated: false, expires_at: new Date(Date.now() + 300000) },
    tables: [{ name: 'data', columns: [{ name: 'id', type: 'integer' }], rows: [], row_count: 0 }],
  });
  let release!: () => void;
  const reply = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/artifacts/*', async (r) => {
    await reply;
    await r.fallback();
  });
  await open(page, {
    uses_period: false,
    nodes: [{ id: 'data', component: 'src.http' }],
    parameters: [
      {
        name: 'region',
        title: 'Регион',
        type: 'string',
        options_from: { node: 'data', field: 'id' },
      },
    ],
  });
  const pending = page.waitForRequest('**/artifacts/*');
  await button(page, 'Предпросмотр узла').click();
  await pending;
  await button(page, 'Свойства').click();
  const status = page.getByText(/Источник вариантов не проверен/);
  await expect(status).toBeVisible();
  await page.getByRole('combobox', { name: 'Тип параметра', exact: true }).selectOption('integer');
  const response = page.waitForResponse('**/artifacts/*');
  release();
  await (await response).finished();
  await button(page, 'Схема').click();
  await expect(page.getByText(/Готово/).first()).toBeVisible();
  await button(page, 'Свойства').click();
  await expect(status).toBeVisible();
  expect(requests).toHaveLength(1);
});

test('@UX19.01 через сутки возможен новый предпросмотр без автоповтора', async ({ page }) => {
  await page.clock.install();
  await mock(page, { tables: [] });
  const keys: string[] = [];
  await page.route('**/api/v1/runs/preview', (route) => {
    keys.push(route.request().headers()['idempotency-key']!);
    return route.abort();
  });
  await open(page, { uses_period: false });
  const start = button(page, 'Предпросмотр узла');
  await start.click();
  await expect(button(page, 'Проверить исходный запрос')).toBeVisible();
  await page.clock.fastForward(86400000);
  await expect(start).toBeEnabled();
  expect(keys).toHaveLength(1);
  await start.click();
  await expect.poll(() => new Set(keys).size).toBe(2);
});
