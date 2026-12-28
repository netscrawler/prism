import { accountAction } from './account-menu';
import { contracts, openEditor } from './contracts';
import { expect, test, type Page } from '@playwright/test';
import { button, open } from './graph-fixture';
test('@F20 независимые таблицы, общий вход, цикл и отмена с клавиатуры', async ({ page }) => {
  await open(page);
  await button(page, 'Выбрать sql').press('Enter');
  await expect(page.getByText(/конфликт/i)).toHaveCount(0);
  const input = page.getByLabel('Добавить вход', { exact: true });
  await input.selectOption('b');
  await expect(page.getByRole('alert')).toContainText(/orders/);
  await expect(page.getByRole('alert')).toContainText('a');
  await expect(page.getByRole('alert')).toContainText('b');
  await input.selectOption('end');
  await expect(page.getByRole('alert')).toContainText(/цикл/i);
  await button(page, 'Удалить вход a').press('Enter');
  await button(page, 'Отменить').press('Enter');
  await expect(button(page, 'Удалить вход a')).toBeVisible();
  await button(page, 'Удалить узел').press('Enter');
  await expect(page.getByRole('dialog')).toContainText('end');
  await button(page, 'Удалить').press('Enter');
  await expect(button(page, 'Выбрать sql')).toHaveCount(0);
  await page.keyboard.press('Control+z');
  await expect(button(page, 'Выбрать sql')).toBeVisible();
  await button(page, 'Повторить').click();
  await expect(button(page, 'Выбрать sql')).toHaveCount(0);
});
test('@F20 панорама и выделение не правят DSL, x-ui ограничен байтами', async ({ page }) => {
  await open(page, { 'x-ui': { note: 'я'.repeat(131060) } });
  await button(page, 'Выбрать a').click();
  const pane = page.locator('.react-flow__pane');
  await pane.dragTo(pane, { sourcePosition: { x: 85, y: 18 }, targetPosition: { x: 157, y: 53 } });
  await expect(button(page, 'Отменить')).toBeDisabled();
  await button(page, 'Свернуть узел').click();
  await expect(page.getByRole('alert')).toContainText('256');
  await expect(button(page, 'Отменить')).toBeDisabled();
});

test('@F20 порты, перетаскивание и повторное открытие DSL', async ({ page }) => {
  await open(page, {
    nodes: [
      { id: 'a', component: 'src.http' },
      { id: 'sql', component: 'xf.sql', inputs: [] },
    ],
  });
  const a = page.locator('.react-flow__node[data-id="a"]');
  const sql = page.locator('.react-flow__node[data-id="sql"]');
  await expect(a).toBeVisible();
  await a.locator('.source').dragTo(sql.locator('.target'));
  await expect(page.locator('.react-flow__edge')).toHaveCount(1);
  const box = await a.boundingBox();
  if (!box) throw Error('Не виден источник');
  await page.mouse.move(box.x + 22, box.y + 30);
  await page.mouse.down();
  await page.mouse.move(box.x + 65, box.y + 88, { steps: 10 });
  await page.mouse.up();
  await button(page, 'JSON').click();
  const source = page.getByLabel('JSON отчёта');
  await expect(source).toHaveValue(/"x-ui"/);
  const text = await source.inputValue();
  await button(page, 'Отменить').click();
  await expect(source).not.toHaveValue(/"x-ui"/);
  await expect(source).toHaveValue(/"inputs":\s*\[\s*"a"/);
  await source.fill(text);
  await button(page, 'Применить').click();
  await button(page, 'Схема').click();
  const pos = JSON.parse(text)['x-ui'].graph.a;
  await expect(a).toHaveCSS('transform', `matrix(1, 0, 0, 1, ${pos.x}, ${pos.y})`);
  await button(page, 'Свернуть узел').click();
  await button(page, 'JSON').click();
  await button(page, 'Схема').click();
  await expect(button(page, 'Развернуть узел')).toBeVisible();
});

test('@F20 каталог, поиск, переименование и защита буфера', async ({ page }) => {
  await open(page);
  await button(page, 'Добавить').click();
  const search = page.getByLabel('Найти узел или компонент');
  await search.fill('snk');
  await button(page, 'Добавить snk.report').press('Enter');
  await expect(page.getByLabel('ID узла', { exact: true })).toBeFocused();
  await search.press('s');
  await search.press('Control+z');
  await expect(search).toHaveValue('');
  await expect(button(page, 'Отменить')).toBeEnabled();
  await page.getByLabel('Добавить вход', { exact: true }).selectOption('sql');
  await button(page, 'Выбрать sql').click();
  await page.getByLabel('ID узла', { exact: true }).fill('weekly');
  await button(page, 'Переименовать').click();
  await expect(page.getByRole('dialog')).toContainText('end');
  await expect(button(page, 'Отмена')).toBeFocused();
  await page.keyboard.press('Control+z');
  await expect(page.getByRole('dialog')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(button(page, 'Переименовать')).toBeFocused();
  await button(page, 'Переименовать').click();
  await page.getByRole('dialog').getByText('Переименовать', { exact: true }).click();
  await expect(button(page, 'Выбрать weekly')).toBeVisible();
  await button(page, 'JSON').click();
  const source = page.getByLabel('JSON отчёта');
  expect(JSON.parse(await source.inputValue()).nodes.at(-1).inputs).toEqual(['weekly']);
  await source.fill('{');
  await button(page, 'Схема').click();
  await expect(button(page, 'Дублировать')).toBeDisabled();
  await button(page, 'JSON').click();
  await expect(source).toHaveValue('{');
});

test('@F20 в архиве доступны просмотр и поиск без изменения графа', async ({ page }) => {
  await open(page, {}, true);
  await expect(button(page, 'Добавить')).toBeDisabled();
  await button(page, 'Выбрать sql').click();
  await expect(button(page, 'Удалить узел')).toBeDisabled();
  await expect(page.getByLabel('Добавить вход', { exact: true })).toBeDisabled();
  await expect(button(page, 'Отменить')).toHaveCount(0);
});
test('@F20 ошибка каталога, повтор и пустая схема', async ({ page }) => {
  await open(page, { nodes: [] });
  await expect(button(page, 'Выбрать компонент')).toBeVisible();
  let resume!: () => void;
  const wait = new Promise<void>((resolve) => {
    resume = resolve;
  });
  await page.reload();
  await expect(button(page, 'Добавить параметр')).toBeVisible();
  await page.route(
    '**/api/v1/components',
    async (r) => {
      await wait;
      await r.fulfill({ status: 500, json: { error: 'internal_error' } });
    },
    { times: 1 },
  );
  await button(page, 'Схема').click();
  await expect(page.getByText('Загружаем каталог компонентов…')).toBeVisible();
  resume();
  await page.getByRole('alert').getByRole('button', { name: 'Повторить' }).click();
  await button(page, 'Выбрать компонент').click();
  await button(page, 'Добавить api · http · Личное').click();
  await expect(page.locator('.react-flow__node')).toHaveCount(1);
});

test('@R01 выбранный узел сохраняется после повторного чтения', async ({ page }) => {
  await open(page);
  const selected = button(page, 'Выбрать sql');
  await selected.click();
  const read = page.waitForResponse('**/api/v1/reports/42');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await read;
  await expect(selected).toHaveAttribute('aria-pressed', 'true');
  await expect(button(page, 'Отменить')).toBeDisabled();
});

async function picker(
  page: Page,
  connections: { name: string; kind: string }[],
  nodes: unknown[] = [],
) {
  await contracts(page);
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({ json: { connections, secrets: [], http_secrets: {} } }),
  );
  await openEditor(page, nodes);
  await button(page, 'Схема').click();
  await button(page, 'Добавить').click();
}

test('@R03 поиск по имени и добавление выбранного PostgreSQL за один шаг', async ({ page }) => {
  await picker(page, [
    { name: 'Заказы', kind: 'postgres' },
    { name: 'Продажи', kind: 'postgres' },
  ]);
  const group = page.locator('details').filter({ hasText: 'Пользовательские' });
  await expect(group.locator('summary')).toHaveText('Пользовательские2');
  await expect(group.getByRole('button')).toHaveText([
    'Заказы · postgres · Личное',
    'Продажи · postgres · Личное',
  ]);
  const search = page.getByLabel('Найти узел или компонент');
  await search.fill('PostgreSQL');
  await expect(button(page, 'Добавить src.postgres')).toBeVisible();
  await expect(group.getByRole('button')).toHaveCount(2);
  await search.fill('прод');
  await expect(group.getByRole('button')).toHaveText(['Продажи · postgres · Личное']);
  await button(page, 'Добавить Продажи · postgres · Личное').press('Enter');
  await expect(page.getByLabel('ID узла', { exact: true })).toBeFocused();
  await expect(page.getByLabel('Подключение', { exact: true })).toHaveValue('Продажи');
  await button(page, 'Отменить').click();
  await expect(button(page, 'Выбрать компонент')).toBeVisible();
  await button(page, 'Повторить').click();
  await button(page, 'JSON').click();
  expect(JSON.parse(await page.getByLabel('JSON отчёта').inputValue()).nodes).toEqual([
    { id: 'src_postgres', component: 'src.postgres', connection: 'Продажи', properties: {} },
  ]);
});

test('@R03 различает одноимённые подключения разных видов', async ({ page }) => {
  await picker(page, [
    { name: 'main', kind: 'postgres' },
    { name: 'main', kind: 'grafana' },
    { name: 'main · grafana', kind: 'postgres' },
  ]);
  await expect(button(page, 'Добавить main · grafana · postgres · Личное')).toBeVisible();
  await expect(button(page, 'Добавить main · postgres · Личное')).toBeVisible();
  await button(page, 'Добавить main · grafana · Личное').click();
  await expect(page.getByLabel('Подключение', { exact: true })).toHaveValue('main');
  await expect(button(page, 'Выбрать src_grafana_alerts')).toBeVisible();
});

test('@R03 пустой список, прежняя ссылка и прямой URL', async ({ page }) => {
  const prior = { id: 'old', component: 'src.postgres', connection: 'gone' };
  await picker(page, [], [prior]);
  await expect(page.getByText('Нет доступных подключений')).toBeVisible();
  await expect(button(page, 'Добавить src.grafana_alerts')).toBeVisible();
  for (const name of ['xf.sql', 'qa.assert', 'snk.report'])
    await expect(button(page, 'Добавить ' + name)).toBeVisible();
  await button(page, 'К узлам').click();
  await button(page, 'Выбрать old').click();
  await expect(page.getByLabel('Подключение', { exact: true })).toHaveValue('gone');
  await expect(page.getByText(/неподходящий вид/)).toBeVisible();
  await button(page, 'Добавить').click();
  await button(page, 'Указать прямой URL').click();
  await page.getByLabel('Прямой URL', { exact: true }).fill('https://example.test/items');
  await button(page, 'JSON').click();
  expect(JSON.parse(await page.getByLabel('JSON отчёта').inputValue()).nodes).toEqual([
    prior,
    {
      id: 'src_http',
      component: 'src.http',
      properties: { card_uuid: 'https://example.test/items' },
    },
  ]);
});

test('@R16 ошибки схемы ведут к полю вложенного столбца, подключению и коду', async ({ page }) => {
  await contracts(page);
  const fields = [
    { path: '/dsl/nodes/1/properties/outputs/0/columns/1/name', message: 'Укажите имя столбца' },
    { path: '/nodes/0/connection', message: 'Выберите подключение' },
    { path: '/nodes/0/properties/params/a~1b~0c', message: 'Ошибка CEL line 1, column 3' },
    { path: '/nodes/1/properties/script', message: 'Проверьте Lua' },
    { path: '/nodes/2/properties/formats', message: 'Укажите форматы' },
    { path: '/nodes/2/properties/formats/0', message: 'Проверьте PDF' },
    { path: '/nodes/1/properties/unknown', message: 'Неизвестный путь' },
  ];
  await page.route('**/api/v1/reports/42/validate', (r) =>
    r.fulfill({ status: 422, json: { fields: fields.map((f) => ({ ...f, code: 'invalid' })) } }),
  );
  await openEditor(page, [
    { id: 'src', component: 'src.jira', properties: { params: { 'a/b~c': '=true' } } },
    {
      id: 'calc',
      component: 'xf.lua',
      inputs: ['src'],
      properties: {
        script: 'return {}',
        outputs: [{ name: 'data', columns: [{ name: 'id', type: 'integer' }, { type: 'string' }] }],
      },
    },
    {
      id: 'out',
      component: 'snk.report',
      inputs: ['calc'],
      properties: { formats: ['pdf', 'csv'] },
    },
  ]);
  await button(page, 'Проверить').click();
  const issues = page.locator('ol li button');
  await issues.nth(0).press('Enter');
  const column = page.getByLabel('Имя столбца', { exact: true }).nth(1);
  await expect(column).toBeFocused();
  await expect(column).toHaveAccessibleDescription('Проверьте значение и повторите проверку.');
  await expect(column).toBeInViewport();
  await issues.nth(1).press('Enter');
  await expect(page.getByLabel('Подключение', { exact: true })).toBeFocused();
  await issues.nth(2).press('Enter');
  const dialog = page.getByRole('dialog');
  const code = dialog.getByLabel('Значение a/b~c', { exact: true });
  await expect(code).toBeFocused();
  await expect(code).toHaveJSProperty('selectionStart', 2);
  await expect(code).toHaveAccessibleDescription(
    'Ошибка синтаксиса CEL, строка 1, столбец 3. Проверьте код.',
  );
  await code.press('Escape');
  await expect(
    page
      .getByRole('region', { name: 'Свойства компонента' })
      .getByText('Ошибка синтаксиса CEL, строка 1, столбец 3. Проверьте код.'),
  ).toHaveCount(1);
  await button(page, 'Выбрать calc').click();
  await button(page, 'Выбрать src').click();
  await expect(dialog).toHaveCount(0);
  await issues.nth(3).press('Enter');
  await expect(dialog.getByLabel('Lua', { exact: true })).toBeFocused();
  await page.keyboard.press('Escape');
  await issues.nth(4).press('Enter');
  await expect(page.getByRole('checkbox', { name: 'CSV' })).toBeFocused();
  await issues.nth(5).press('Enter');
  await expect(page.getByRole('checkbox', { name: 'PDF' })).toBeFocused();
  await issues.nth(6).press('Enter');
  await expect(page.getByLabel('JSON отчёта')).toBeFocused();
  await expect(button(page, 'Отменить')).toBeDisabled();
});

test('@R16 конфликт адресов HTTP ведёт к способу подключения', async ({ page }) => {
  await contracts(page);
  const fields = [
    {
      path: '/nodes/0/connection',
      code: 'connection_choice',
      message: 'Выберите способ подключения',
    },
  ];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }));
  await openEditor(page, [
    {
      id: 'orders',
      component: 'src.http',
      connection: 'data',
      properties: { card_uuid: 'https://example.test/data' },
    },
  ]);
  await button(page, 'Проверить').click();
  await page.getByRole('button', { name: /Укажите подключение или прямой адрес/ }).press('Enter');
  const mode = page.getByLabel('Способ подключения', { exact: true });
  await expect(mode).toBeFocused();
  await expect(mode).toHaveAccessibleDescription('Укажите подключение или прямой адрес.');
});

test('@R16 исправление подключения снимает ошибку и локальную подсказку', async ({ page }) => {
  await contracts(page);
  const fields = [
    { path: '/nodes/0/connection', code: 'required', message: 'Укажите подключение' },
  ];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }));
  await openEditor(page, [
    { id: 'orders', component: 'src.postgres', properties: { query: 'select 1' } },
  ]);
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Подключение' }).press('Enter');
  const input = page.getByLabel('Подключение', { exact: true });
  await expect(input).toHaveAttribute('aria-invalid', 'true');
  await input.selectOption('db');
  await expect(input).toHaveAttribute('aria-invalid', 'false');
  await expect(input).not.toHaveAttribute('aria-describedby');
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Подключение' }).press('Enter');
  await input.selectOption('');
  await expect(input).toHaveAttribute('aria-invalid', 'true');
  await expect(input).not.toHaveAttribute('aria-describedby');
});

test('@R17 заголовок дерева остаётся в одну строку до минимальной ширины', async ({ page }) => {
  await open(page);
  const add = button(page, 'Добавить');
  const tree = page.locator('aside').filter({ has: add });
  const plus = add.locator('svg');
  await expect(add).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  const top = await plus.evaluate((icon) => icon.getBoundingClientRect().top);
  for (const width of [242, 220, 195, 1, 195, 242, 1]) {
    await tree.evaluate((el, width) => (el.style.width = width + 'px'), width);
    const actual = await tree.evaluate((el) => el.getBoundingClientRect().width);
    if (width === 1) expect(actual).toBeLessThan(195);
    else expect(actual).toBe(width);
    expect(await plus.evaluate((icon) => icon.getBoundingClientRect().top)).toBe(top);
    await expect(add).toHaveJSProperty('offsetHeight', 30);
    expect(await tree.locator('header').evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
      true,
    );
    if (width === 242) await expect(add.getByText('Добавить')).toBeVisible();
    if (width <= 195) await expect(add.getByText('Добавить')).toBeHidden();
  }
  await expect(add).toHaveAttribute('title', 'Добавить');
  await add.click();
  const back = button(page, 'К узлам');
  await expect(back).toHaveAttribute('title', 'К узлам');
  await back.press('Enter');
  await expect(add).toBeFocused();
  await expect(add).toHaveCSS('outline-style', 'solid');
  await add.press('Enter');
  await button(page, 'Добавить snk.report').press('Enter');
  await expect(page.getByLabel('ID узла', { exact: true })).toBeFocused();
});

test('@R17 полотно без подписи сохраняет масштабирование и вписывание', async ({ page }) => {
  await open(page);
  const node = button(page, 'Узел a, src.http');
  const width = () => node.evaluate((el) => el.getBoundingClientRect().width);
  const sides = page.getByRole('region', { name: 'Схема отчёта' }).locator('aside');
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    await expect(node).toBeVisible();
    await expect(sides).toHaveCount(2);
    await expect(page.locator('.react-flow__attribution')).toHaveCount(0);
    const size = theme === 'Тёмная' ? 350 : 290;
    for (const side of await sides.all()) {
      await side.evaluate((el, size) => (el.style.width = size + 'px'), size);
      await expect(side).toHaveJSProperty('offsetWidth', size);
    }
    await button(page, 'Вписать граф').click();
    // React Flow применяет fitView в следующем обновлении узлов.
    await node.hover({ trial: true });
    const fit = await width();
    await button(page, 'Увеличить').click();
    await expect.poll(width).toBeGreaterThan(fit);
    await button(page, 'Вписать граф').click();
    await expect.poll(width).toBeCloseTo(fit);
    await button(page, 'Уменьшить').click();
    await expect.poll(width).toBeLessThan(fit);
    await expect(page.locator('.react-flow__attribution')).toHaveCount(0);
    await expect(button(page, 'Отменить')).toBeDisabled();
  }
});

test('@B04 создание локального HTTP, одноимённый личный и отказ от изменений', async ({ page }) => {
  await contracts(page);
  const id = '22222222-2222-4222-8222-222222222222';
  const ref = '@report:' + id;
  let draft = '';
  await page.route('**/api/v1/dictionaries', (r) => {
    const local = draft && r.request().headers()['x-report-draft'] === draft;
    return r.fulfill({
      json: {
        connections: [
          { name: 'api', kind: 'http', scope: 'personal' },
          ...(local ? [{ name: ref, kind: 'http', scope: 'report', display_name: 'api', id }] : []),
        ],
        connection_schemas: {
          http: {
            type: 'object',
            properties: { base_url: { type: 'string' } },
            required: ['base_url'],
          },
        },
        secrets: [],
        http_secrets: {},
        secret_ids: {},
      },
    });
  });
  await page.route('**/api/v1/connections', (r) => {
    draft = r.request().headers()['x-report-draft'] ?? '';
    expect(r.request().headers()['x-report-id']).toBe('42');
    expect(r.request().postDataJSON().secrets.token).toBe('private-token');
    return r.fulfill({ status: 201, json: { id, name: 'api', kind: 'http' } });
  });
  let attempts = 0;
  await page.route('**/api/v1/connections/draft', (r) =>
    r.fulfill({ status: attempts++ ? 204 : 503 }),
  );
  await openEditor(page, []);
  await button(page, 'Схема').click();
  await button(page, 'Добавить').click();
  await button(page, 'Создать подключение').click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Область подключения').selectOption('report');
  await dialog.getByLabel('Вид', { exact: true }).selectOption('http');
  await dialog.getByLabel('Имя', { exact: true }).fill('api');
  await dialog.locator('[name=base_url]').fill('https://private.test');
  await dialog.locator('[name=auth]').selectOption('bearer');
  await expect(dialog.locator('option[value=create]')).toHaveCount(0);
  await dialog.locator('[name=token]').fill('private-token');
  await dialog.getByRole('button', { name: 'Сохранить', exact: true }).click();
  const selected = page.getByLabel('Подключение', { exact: true });
  await expect(selected).toHaveValue(ref);
  await expect(selected.locator('option')).toContainText([
    'api · http · Личное',
    'api · http · Только этот отчёт',
  ]);
  expect(draft).toMatch(/^[a-f0-9-]{36}$/);
  await button(page, 'JSON').click();
  const json = await page.getByLabel('JSON отчёта').inputValue();
  expect(JSON.parse(json).nodes).toEqual([
    { id: 'src_http', component: 'src.http', properties: {}, connection: ref },
  ]);
  for (const secret of ['private-token', 'private.test', draft]) expect(json).not.toContain(secret);
  await button(page, 'Схема').click();
  await expect(selected).toHaveValue(ref);
  expect(attempts).toBe(0);
  const discarded = page.waitForRequest('**/api/v1/connections/draft');
  await button(page, 'Сбросить изменения отчёта').click();
  await button(page, 'Сбросить изменения').click();
  expect((await discarded).headers()).toMatchObject({
    'x-report-id': '42',
    'x-report-draft': draft,
  });
  const retry = page.waitForRequest('**/api/v1/connections/draft');
  await button(page, 'Повторить удаление').click();
  expect((await retry).headers()['x-report-draft']).toBe(draft);
});

test('@B04 личная Grafana и использование без просмотра из схемы', async ({ page }) => {
  await contracts(page);
  const item = {
    id: '33333333-3333-4333-8333-333333333333',
    kind: 'grafana',
    name: 'metrics',
    scope: 'personal',
  };
  const empty = { view: false, edit: false, use: false };
  let created = false;
  await page.route('**/api/v1/dictionaries', (r) =>
    r.fulfill({
      json: {
        connections: created ? [item] : [],
        connection_schemas: {
          grafana: { type: 'object', properties: { url: { type: 'string' } } },
        },
      },
    }),
  );
  await page.route('**/api/v1/connections', (r) => {
    expect(r.request().headers()['x-report-draft']).toBeUndefined();
    created = true;
    return r.fulfill({ status: 201, json: item });
  });
  const access = '**/api/v1/connections/' + item.id + '/access';
  await page.route(access, (r) =>
    r.request().method() === 'GET'
      ? r.fulfill({
          headers: { ETag: '"1"' },
          json: {
            owner_id: 'editor',
            owner: { view: true, edit: true, use: true },
            groups: empty,
            everyone: empty,
            group_ids: [],
            available_groups: [],
            available_owners: [{ id: 'editor', name: 'anna' }],
          },
        })
      : r.fulfill({ status: 204 }),
  );
  await openEditor(page, []);
  await button(page, 'Схема').click();
  await button(page, 'Добавить').click();
  await button(page, 'Создать подключение').click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Вид', { exact: true }).selectOption('grafana');
  await dialog.getByLabel('Имя', { exact: true }).fill(item.name);
  await dialog.locator('[name=url]').fill('https://metrics.test');
  await dialog.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await dialog.getByLabel('Все пользователи · Использовать').check();
  const saved = page.waitForRequest(access);
  await button(page, 'Сохранить доступ').click();
  expect((await saved).postDataJSON().everyone).toEqual({ ...empty, use: true });
  await expect(page.getByLabel('Подключение', { exact: true })).toHaveValue(item.name);
  await expect(button(page, 'Выбрать src_grafana_alerts')).toBeVisible();
});

test('@D06 № 122 проверка ID до подтверждения замены ссылок', async ({ page }) => {
  await open(page, { nodes: [{ id: 'data', component: 'src.http' }] });
  await button(page, 'Выбрать data').click();
  await button(page, 'Дублировать').click();
  const id = page.getByLabel('ID узла', { exact: true });
  const dialog = page.getByRole('dialog');
  await id.fill('Data');
  await id.press('Enter');
  await expect(dialog).toHaveCount(0);
  await id.fill('data');
  await button(page, 'Переименовать').click();
  await expect(dialog).toHaveCount(0);
  await expect(id).toBeFocused();
  await id.press('Enter');
  await expect(page.getByText('Узел data уже существует', { exact: true })).toHaveCount(1);
  await expect(id).toHaveAccessibleDescription('Узел data уже существует');
  await expect(button(page, 'Выбрать data_copy')).toBeVisible();
  await id.fill('free');
  await expect(id).toHaveAccessibleDescription('');
  await id.press('Enter');
  await expect(dialog).toContainText('free');
  await button(page, 'Отмена').click();
  await expect(button(page, 'Выбрать data_copy')).toBeVisible();
  await id.press('Enter');
  await dialog.getByRole('button', { name: 'Переименовать' }).click();
  await expect(button(page, 'Выбрать free')).toBeVisible();
});
