import { readFileSync } from 'node:fs';
import { expect, test, type Page } from '@playwright/test';
import { contracts, openEditor } from './contracts';
import { button, captureSample, mock } from './graph-fixture';

const render = '**/api/v1/runs/11111111-1111-4111-8111-111111111111/preview/render';
const table = {
  id: 'sales',
  type: 'table',
  w: 12,
  table: 'data',
  title: 'Итоги',
  columns: [{ field: 'region' }, { field: 'amount' }],
};
const chart = {
  id: 'trend',
  type: 'chart',
  w: 6,
  table: 'data',
  kind: 'bar',
  x: 'region',
  series: [{ field: 'amount' }],
};
const baseRows = [{ blocks: [table] }, { blocks: [chart] }];
const orders = [
  { id: 'value', type: 'metric', w: 4, table: 'data', field: 'paid' },
  { id: 'count', type: 'metric', w: 4, table: 'data', field: 'amount' },
  { id: 'region', type: 'metric', w: 4, table: 'data', field: 'region' },
];
const css = readFileSync(
  new URL('../../internal/export/render/html/report.css', import.meta.url),
  'utf8',
);
const metric = (id: string) =>
  section(id, '<div class="metric-label">Оплачено</div><div class="metric-value">125</div>');
const section = (id: string, content: string) =>
  `<section class="blk" data-block-id="${id}">${content}</section>`;
function report(title: string, reversed = false, empty = false) {
  const values = reversed ? ['125', 'Север'] : ['Север', '125'];
  const cells = empty ? '' : '<tr><td>' + values.join('</td><td>') + '</td></tr>';
  return {
    html:
      `<style>${css}</style>` +
      section(
        'sales',
        `<h2>${title}</h2><table><tr><th scope="col">Продажи</th></tr>${cells}</table>`,
      ) +
      section(
        'trend',
        '<h2>По регионам</h2><div data-chart><div data-chart-canvas style="height:320px"></div></div>',
      ),
    script_hashes: [],
    blocks: [table, chart].map(({ id }) => ({ id, status: 'ok' })),
  };
}
const frame = (page: Page, id = 'sales') =>
  page.frameLocator(`iframe[title="Блок отчёта ${id}"]`).frameLocator('iframe');

async function open(
  page: Page,
  { tabs = false, empty = false, parameters = false, sampled = false, withOrders = false } = {},
) {
  const rows = withOrders ? [{ blocks: orders }, ...baseRows] : baseRows;
  const initial = report(table.title, false, empty);
  if (withOrders) initial.html += orders.map(({ id }) => metric(id)).join('');
  const requests = await mock(page, {
    ...(sampled && { sampled }),
    tables: [
      {
        name: 'data',
        input_node_id: 'data',
        columns: [
          { name: 'region', type: 'string' },
          { name: 'amount', type: 'integer' },
          ...(withOrders ? [{ name: 'paid', type: 'integer' }] : []),
        ],
        row_count: empty ? 0 : 1,
        rows: empty ? [] : [['Север', 125, ...(withOrders ? [125] : [])]],
      },
    ],
    html: initial.html,
    script_hashes: [],
  });
  const title = withOrders ? 'Orders' : 'Продажи по регионам';
  const layout = {
    page: { orientation: 'portrait' },
    ...(tabs ? { tabs: [{ id: 'sales', title, rows }] } : { rows }),
  };
  await contracts(page);
  await openEditor(
    page,
    [
      { id: 'data', component: 'src.http', properties: { card_uuid: 'https://example.test/data' } },
      ...(sampled ? [{ id: 'other', component: 'src.http' }] : []),
      {
        id: 'a',
        component: 'snk.report',
        inputs: ['data'],
        properties: { title, formats: ['html'], layout },
      },
    ],
    false,
    {
      title,
      uses_period: false,
      parameters: parameters
        ? [{ name: 'city', title: 'Город', type: 'string', required: true }]
        : [],
    },
  );
  if (sampled) await button(page, 'Схема').click();
  const links = sampled ? await captureSample(page, 'data') : undefined;
  await button(page, 'Макет').click();
  const start = button(page, 'Получить выборку');
  if (parameters) {
    await expect(start).toBeDisabled();
    await page.getByLabel('Город').fill('Москва');
  }
  await expect(page.getByRole('button', { name: /^Блок sales ·/ })).toContainText(
    'region · amount',
  );
  const sent = page.waitForRequest('**/api/v1/runs/preview');
  await start.click();
  expect((await sent).postDataJSON()).toMatchObject({
    node_id: 'a',
    ...links,
    ...(parameters && { params: { city: 'Москва' } }),
  });
  await expect(frame(page).getByRole('heading')).toHaveText('Итоги');
  await page.getByRole('button', { name: /^Блок sales ·/ }).press('Enter');
  return requests;
}

for (const tabs of [false, true]) {
  test(
    '@R20 одна выборка для таблицы и соседнего графика · ' + (tabs ? 'tabs' : 'rows'),
    async ({ page }) => {
      const rendered: unknown[] = [];
      await page.route(render, (route) => {
        const body = route.request().postDataJSON();
        const lines = tabs ? body.layout.tabs[0].rows : body.layout.rows;
        rendered.push(lines);
        expect(body).toEqual({
          node_id: 'a',
          title: 'Продажи по регионам',
          layout: expect.any(Object),
        });
        const current = lines[0].blocks[0];
        return route.fulfill({
          json: report(current.title, current.columns[0].field === 'amount'),
        });
      });
      const requests = await open(page, { tabs });
      const sales = frame(page);
      await expect(sales.getByRole('cell')).toHaveText(['Север', '125']);
      await expect(sales.locator('[data-block-id="trend"]')).toHaveCount(0);
      const title = page.getByLabel('Заголовок таблицы');
      await title.fill('Выручка');
      await expect(sales.getByRole('heading')).toHaveText('Выручка');
      await expect(title).toBeFocused();
      await page.getByText('Столбец 2 · amount').click();
      await button(page, 'Столбец 2 выше').click();
      await expect(sales.getByRole('cell')).toHaveText(['125', 'Север']);
      const width = page.getByLabel('Ширина блока');
      await width.fill('6');
      await width.press('Tab');
      const changed = { ...table, title: 'Выручка', columns: [...table.columns].reverse(), w: 6 };
      await expect
        .poll(() => rendered.at(-1))
        .toEqual([{ blocks: [changed] }, { blocks: [chart] }]);
      await page.getByRole('button', { name: /^Блок trend ·/ }).click();
      await page.getByLabel('Разместить после').selectOption('sales');
      await expect.poll(() => rendered.at(-1)).toEqual([{ blocks: [changed, chart] }]);
      await expect(frame(page, 'trend').getByRole('heading')).toHaveText('По регионам');
      await expect(sales.getByRole('cell')).toHaveText(['125', 'Север']);
      await button(page, 'Отменить').click();
      await expect
        .poll(() => rendered.at(-1))
        .toEqual([{ blocks: [changed] }, { blocks: [chart] }]);
      expect(requests.filter((url) => !url.endsWith('/preview/render'))).toEqual([
        expect.stringMatching(/runs\/preview$/),
      ]);
    },
  );
}

test('@E03 №134 @R20 пустая выборка, ошибка, исправление и отзыв прав', async ({ page }) => {
  const requests = await open(page, { empty: true });
  const column = page.getByRole('combobox', { name: 'Поле столбца' }).first();
  await expect(column).toHaveValue('region');
  await expect(page.getByText(/Нет строк/).first()).toBeVisible();
  await expect(frame(page).getByRole('columnheader')).toHaveText('Продажи');
  const title = page.getByLabel('Заголовок таблицы');
  await page.route(render, (route) => {
    const name = route.request().postDataJSON().layout.rows[0].blocks[0].title;
    if (name === 'Исправлено') return route.fulfill({ json: report(name, false, true) });
    return route.fulfill({
      status: name === 'Отзыв' ? 403 : 422,
      json: { error: name === 'Отзыв' ? 'forbidden' : 'render_failed', message: 'private' },
    });
  });
  await title.fill('Ошибка');
  await expect(page.getByText(/Не удалось отобразить макет/)).toBeVisible();
  await expect(page.locator('iframe[title^="Блок отчёта"]')).toHaveCount(0);
  await title.fill('Исправлено');
  await expect(frame(page).getByRole('heading')).toHaveText('Исправлено');
  await title.fill('Отзыв');
  await expect(page.getByRole('alert').filter({ hasText: 'Недостаточно прав' })).toBeVisible();
  await expect(page.locator('iframe[title^="Блок отчёта"]')).toHaveCount(0);
  await expect(title).toHaveValue('Отзыв');
  await expect(column).toHaveCount(0);
  expect(requests.filter((url) => url.endsWith('/runs/preview'))).toHaveLength(1);
});

test('@R20 запоздалый ответ и смена параметров', async ({ page }) => {
  const requests = await open(page, { parameters: true });
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(render, async (route) => {
    const name = route.request().postDataJSON().layout.rows[0].blocks[0].title;
    if (name === 'Старое') await wait;
    await route.fulfill({ json: report(name) });
  });
  const first = page.waitForRequest(render);
  const title = page.getByLabel('Заголовок таблицы');
  await title.fill('Старое');
  await first;
  await expect(page.getByText('Обновляем макет…')).toBeVisible();
  await title.fill('Новое');
  await expect(frame(page).getByRole('heading')).toHaveText('Новое');
  release();
  await expect(frame(page).getByRole('heading')).toHaveText('Новое');
  await page.getByLabel('Город').fill('Казань');
  await expect(page.getByText(/Выборка устарела/)).toBeVisible();
  await expect(page.locator('iframe[title^="Блок отчёта"]')).toHaveCount(0);
  expect(requests.filter((url) => url.endsWith('/runs/preview'))).toHaveLength(1);
});

test('@R20 срок выборки не продлевается при отрисовке', async ({ page }) => {
  await page.clock.install();
  await open(page);
  await page.route(render, (r) => r.fulfill({ json: report('После правки') }));
  await page.clock.fastForward(1800000);
  await page.getByLabel('Заголовок таблицы').fill('После правки');
  await expect(frame(page).getByRole('heading')).toHaveText('После правки');
  await page.clock.fastForward(1801000);
  await expect(page.getByText(/Срок.*истёк/)).toBeVisible();
  await expect(page.locator('iframe[title^="Блок отчёта"]')).toHaveCount(0);
});

test('@R20 смена источника в JSON оставляет выборку устаревшей', async ({ page }) => {
  const requests = await open(page);
  await button(page, 'JSON').click();
  const input = page.getByLabel('JSON отчёта');
  await input.fill((await input.inputValue()).replace('example.test/data', 'example.test/other'));
  await button(page, 'Применить').click();
  await button(page, 'Макет').click();
  await expect(page.getByText('Выборка устарела')).toBeVisible();
  await expect(page.locator('iframe[title^="Блок отчёта"]')).toHaveCount(0);
  expect(requests).toEqual([expect.stringMatching(/runs\/preview$/)]);
});

test('@R20 выборка не переходит в новый документ и удаляется при выходе', async ({ page }) => {
  await open(page);
  const frames = page.locator('iframe[title^="Блок отчёта"]');
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await button(page, 'Развернуть меню').click();
  await page
    .getByRole('navigation', { name: 'Навигация кабинета' })
    .getByRole('link', { name: 'Отчёты', exact: true })
    .click();
  await page.getByText('Создать отчёт').click();
  await expect(page.getByLabel('Заголовок', { exact: true })).toHaveValue('');
  await expect(frames).toHaveCount(0);
  await page.goBack();
  await page.goBack();
  await button(page, 'Макет').click();
  await expect(button(page, 'Получить выборку')).toBeEnabled();
  await expect(frames).toHaveCount(0);
  await button(page, 'Получить выборку').click();
  await expect(frame(page).getByRole('heading')).toHaveText('Итоги');
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 401 }));
  await page.evaluate(() => {
    const channel = new BroadcastChannel('prism-session');
    channel.postMessage('ended');
    channel.close();
  });
  await expect(button(page, 'Войти')).toBeVisible();
  await expect(frames).toHaveCount(0);
});

test('@R21 выборка меняет размер до отпускания, жест занимает один шаг', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 960 });
  const requests = await open(page, { tabs: true });
  await page.route(render, (r) => r.fulfill({ json: report(table.title) }));
  const width = page.getByLabel('Ширина блока');
  const height = page.getByLabel('Высота блока, пикс.');
  async function drag(edge: string, dx: number, dy: number) {
    const grip = page.getByTitle('Изменить ' + edge, { exact: true });
    await grip.scrollIntoViewIfNeeded();
    const box = (await grip.boundingBox())!;
    const x = box.x + box.width / 2,
      y = box.y + box.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + dx, y + dy, { steps: 5 });
  }
  const sales = page.locator('iframe[title="Блок отчёта sales"]');
  await expect(sales).toHaveJSProperty(
    'offsetHeight',
    await frame(page)
      .locator('[data-block-id]')
      .evaluate((el) => Math.round(el.getBoundingClientRect().height)),
  );
  const full = (await sales.boundingBox())!.width;
  const resized = (await sales.boundingBox())!.height + 50;
  await drag('ширину и высоту', -full / 2, 50);
  await expect(sales).toHaveJSProperty('offsetHeight', resized);
  await expect.poll(async () => (await sales.boundingBox())!.width).toBeLessThan(full * 0.55);
  await expect(frame(page).getByRole('cell')).toHaveText(['Север', '125']);
  await page.keyboard.press('Escape');
  await page.mouse.up();
  await expect(button(page, 'Отменить')).toBeDisabled();
  await expect(width).toHaveValue('12');
  await drag('ширину и высоту', -full / 2, 50);
  await page.mouse.up();
  await expect(width).toHaveValue('6');
  await expect(height).toHaveValue(String(resized));
  await button(page, 'Отменить').click();
  await expect(width).toHaveValue('12');
  await expect(height).toHaveValue('');
  await button(page, 'Повторить').click();
  await expect(width).toHaveValue('6');
  await expect(height).toHaveValue(String(resized));
  await page.getByRole('button', { name: /^Блок trend ·/ }).click();
  const canvas = frame(page, 'trend').locator('[data-chart-canvas]');
  await expect(canvas).toBeVisible();
  await drag('ширину', full / 2, 0);
  await expect.poll(async () => (await canvas.boundingBox())!.width).toBeGreaterThan(full * 0.9);
  await page.mouse.up();
  await expect(width).toHaveValue('12');
  await expect(height).toHaveValue('');
  await expect(canvas).toBeVisible();
  const before = (await canvas.boundingBox())!.height;
  await drag('высоту', 0, 40);
  await expect.poll(async () => (await canvas.boundingBox())!.height).toBe(before + 40);
  await page.mouse.up();
  await expect(width).toHaveValue('12');
  await expect(height).toHaveValue('360');
  expect(requests.filter((url) => url.endsWith('/runs/preview'))).toHaveLength(1);
});

test('@R21 минимальная высота не скрывает содержимое выборки', async ({ page }) => {
  await open(page);
  await page.route(render, (r) => r.fulfill({ json: report('После изменения') }));
  const height = page.getByLabel('Высота блока, пикс.');
  await height.fill('24');
  await height.press('Tab');
  await expect(frame(page).getByRole('heading')).toHaveText('После изменения');
  const cell = frame(page).getByRole('cell').first();
  await expect
    .poll(() => cell.evaluate((el) => el.getBoundingClientRect().bottom <= window.innerHeight))
    .toBe(true);
  await expect(height).toHaveValue('24');
});

test('@D08 № 051/2 макет по выборке обновляет только оформление', async ({ page }) => {
  await page.clock.install();
  await page.route(render, (r) => r.fulfill({ json: report('Новый заголовок') }));
  const requests = await open(page, { sampled: true });
  await expect(page.getByText(/На выборке/)).toBeVisible();
  await page.getByLabel('Заголовок таблицы').fill('Новый заголовок');
  await expect(frame(page).getByRole('heading')).toHaveText('Новый заголовок');
  await page.clock.fastForward(301000);
  await expect(button(page, 'Получить выборку')).toBeDisabled();
  await expect(page.getByText(/На выборке.*Обновите выборку источника «data»/)).toBeVisible();
  await expect(frame(page).getByRole('heading')).toHaveText('Новый заголовок');
  expect(requests.filter((url) => url.endsWith('/runs/preview'))).toHaveLength(2);
});

test('@D08 № 051/2 поздний ответ макета не попадает в панель другого узла', async ({ page }) => {
  await open(page, { sampled: true });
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
  await button(page, 'Получить выборку').click();
  await pending;
  await button(page, 'Схема').click();
  await button(page, 'Выбрать other').click();
  release();
  await expect(button(page, 'Предпросмотр узла')).toBeEnabled();
  await expect(page.locator('footer')).not.toContainText(/Север|amount|HTML/);
});

test('@E01 № 133 Orders · ошибка метрики сохраняет четыре соседних блока', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  const requests = await open(page, { withOrders: true });
  await mockOrders(page);
  const field = page.getByLabel('Поле метрики');
  await expect(field).toHaveValue('paid');
  await field.fill('incorrect');
  const error = page.getByRole('alert').filter({ hasText: 'В таблице нет выбранного поля' });
  await expect(error).toBeInViewport();
  await expect(page.locator('iframe[title^="Блок отчёта"]')).toHaveCount(4);
  for (const id of ['count', 'region', 'sales', 'trend'])
    await expect(frame(page, id).locator('[data-block-id]')).toBeVisible();
  await page.getByRole('button', { name: /^Блок count ·/ }).click();
  await error.getByRole('button').press('Enter');
  await expect(field).toBeFocused();
  await expect(field).toHaveValue('incorrect');
  await expect(field).toHaveAttribute('aria-invalid', 'true');
  await field.fill('paid');
  await expect(error).toHaveCount(0);
  await expect(frame(page, 'value').getByText('125')).toBeVisible();
  expect(requests.filter((url) => url.endsWith('/runs/preview'))).toHaveLength(1);
});

for (const [action, id, path] of [
  ['Добавить серию', 'trend', '/series/1/field'],
  ['Добавить столбец', 'sales', '/columns/2/field'],
  ['Добавить шкалу', 'sales', '/conditional/0/scale/field'],
] as const) {
  test('@E01 № 133 вкладки · ' + action, async ({ page }) => {
    const requests = await open(page, { tabs: true });
    const message = 'Заполните поле';
    await page.route(render, (route) => {
      const current = route.request().postDataJSON().layout.tabs[0].rows[id === 'trend' ? 1 : 0]
        .blocks[0];
      const result = report(table.title);
      let value = current;
      for (const key of path.slice(1).split('/')) value = value[key];
      if (value) return route.fulfill({ json: result });
      const blocks = result.blocks.map((block) =>
        block.id === id ? { id, status: 'error', error: { code: 'schema', path, message } } : block,
      );
      return route.fulfill({ json: { ...result, blocks } });
    });
    if (id === 'trend') await page.getByRole('button', { name: /^Блок trend ·/ }).click();
    await button(page, action).click();
    const error = page.getByRole('alert').filter({ hasText: message });
    await error.getByRole('button').click();
    const input = page.locator(`[name="${path.slice(1)}"]`);
    await expect(input).toBeFocused();
    await expect(input).toHaveAttribute('aria-invalid', 'true');
    await expect(
      frame(page, id === 'trend' ? 'sales' : 'trend').getByRole('heading'),
    ).toBeVisible();
    await input.fill('amount');
    await expect(error).toHaveCount(0);
    await expect(frame(page, id).getByRole('heading')).toBeVisible();
    expect(requests.filter((url) => url.endsWith('/runs/preview'))).toHaveLength(1);
  });
}

async function mockOrders(page: Page) {
  const message = 'В таблице нет выбранного поля';
  await page.route(render, (route) => {
    const current = route.request().postDataJSON().layout.rows[0].blocks as typeof orders;
    const result = report(table.title);
    const blocks = current.map(({ id, field }) => {
      if (field === 'incorrect')
        return { id, status: 'error', error: { code: 'render_failed', path: '/field', message } };
      result.html += metric(id);
      return { id, status: 'ok' };
    });
    return route.fulfill({ json: { ...result, blocks: [...blocks, ...result.blocks] } });
  });
  await page.getByRole('button', { name: /^Блок value ·/ }).click();
}

test('@E01 № 133 перестановка и удаление блока до ответа', async ({ page }) => {
  await open(page, { withOrders: true });
  await mockOrders(page);
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    render,
    async (route) => {
      await wait;
      await route.fallback();
    },
    { times: 1 },
  );
  const sent = page.waitForRequest(render);
  await page.getByLabel('Поле метрики').fill('incorrect');
  await sent;
  await button(page, 'Переместить блок позже').click();
  await button(page, 'Исправить блок value').click();
  await expect(page.getByLabel('Поле метрики')).toHaveValue('incorrect');
  await button(page, 'Удалить блок').click();
  await button(page, 'Удалить').click();
  await expect(frame(page, 'count').getByText('125')).toBeVisible();
  release();
  await expect(frame(page, 'region').getByText('125')).toBeVisible();
  await expect(page.getByText('В таблице нет выбранного поля')).toHaveCount(0);
  await expect(page.locator('iframe[title^="Блок отчёта"]')).toHaveCount(4);
});

test('@E02 № 135, 141 Orders · высота HTML и максимум ширины', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  const requests = await open(page, { withOrders: true });
  await mockOrders(page);
  const width = page.getByLabel('Ширина блока');
  await width.fill('8');
  await width.press('Tab');
  await expect(width).toHaveValue('4');
  await expect(page.getByRole('alert')).toContainText(/максимум.*4/i);
  const height = page.getByLabel('Высота блока, пикс.');
  await height.fill('48');
  await height.press('Tab');
  await expect(height).toHaveValue('48');
  for (const id of ['value', 'region', 'count', 'trend']) {
    const block = frame(page, id).locator('[data-block-id]');
    await expect(block).toBeVisible();
    const actual = await block.evaluate((el) => Math.round(el.getBoundingClientRect().height));
    if (id !== 'trend') expect(actual).toBeLessThan(160);
    await expect(page.locator(`iframe[title="Блок отчёта ${id}"]`)).toHaveJSProperty(
      'offsetHeight',
      actual,
    );
  }
  await height.fill('200');
  await height.press('Tab');
  await expect(frame(page, 'value').locator('[data-block-id]')).toHaveCSS('height', '200px');
  await height.fill('48');
  await height.press('Tab');
  await expect(page.locator('iframe[title="Блок отчёта value"]')).toHaveJSProperty(
    'offsetHeight',
    96,
  );
  expect(requests.filter((url) => url.endsWith('/runs/preview'))).toHaveLength(1);
});

test('@E02 № 029 перенос из палитры в центр выбранного блока выборки', async ({ page }) => {
  await open(page, { withOrders: true });
  await mockOrders(page);
  const target = page.locator('iframe[title="Блок отчёта value"]');
  await expect(target).toHaveJSProperty('offsetHeight', 96);
  await target.scrollIntoViewIfNeeded();
  const box = (await target.boundingBox())!;
  await button(page, 'Добавить · Текст').hover();
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 10 });
  await page.mouse.up();
  await expect(button(page, 'Разместить ниже')).toBeVisible();
});

for (const inputs of [[], ['src_http'], ['src_http', 'summary']]) {
  test('@E03 №146 вход до запроса · ' + inputs.length, async ({ page }) => {
    await contracts(page);
    const layout = {
      page: { orientation: 'portrait' },
      ...(inputs.length === 2
        ? { tabs: [{ id: 'one', title: 'Первая', rows: [] }] }
        : { rows: [] }),
    };
    await openEditor(page, [
      ...inputs.map((id) => ({ id, component: 'src.http' })),
      {
        id: 'out',
        component: 'snk.report',
        inputs,
        properties: { title: 'Orders', formats: ['html'], layout },
      },
    ]);
    await button(page, 'Макет').click();
    await button(page, 'Добавить · Таблица').click();
    await expect(page.getByLabel('Входная таблица')).toHaveValue(
      inputs.length === 1 ? 'src_http' : '',
    );
    if (inputs.length !== 1) {
      await expect(page.getByLabel('Входная таблица')).toHaveAttribute('aria-invalid', 'true');
      await expect(button(page, 'Получить выборку')).toBeDisabled();
      await expect(
        page
          .getByRole('status')
          .filter({ hasText: inputs.length ? 'Выберите таблицу' : 'Подключите вход' }),
      ).toBeVisible();
    }
    await button(page, 'Отменить').click();
    await expect(page.getByLabel('Входная таблица')).toHaveCount(0);
  });
}

test('@E03 №134, 032, 031 Orders, смена схемы и ручная замена осей', async ({ page }) => {
  const tables = [
    {
      name: 'data',
      columns: [
        { name: 'day', type: 'date' },
        ...['paid', 'sent', 'pending'].map((name) => ({ name, type: 'integer' })),
      ],
    },
    {
      name: 'summary',
      columns: [
        { name: 'paid', type: 'string' },
        { name: 'amount', type: 'integer' },
        { name: 'count', type: 'number' },
      ],
    },
  ].map((t) => ({ ...t, input_node_id: t.name, row_count: 0, rows: [] }));
  const requests = await mock(page, { tables, html: report('Orders').html, script_hashes: [] });
  await page.route(render, (r) => r.fulfill({ json: report('Orders') }));
  await contracts(page);
  await openEditor(page, [
    ...tables.map(({ name: id }) => ({ id, component: 'src.http' })),
    {
      id: 'out',
      component: 'snk.report',
      inputs: ['data', 'summary'],
      properties: {
        title: 'Orders',
        formats: ['html'],
        layout: { page: { orientation: 'portrait' }, rows: baseRows },
      },
    },
  ]);
  await button(page, 'Макет').click();
  await button(page, 'Получить выборку').click();
  await expect(page.getByText(/data · Нет строк/)).toBeVisible();
  await button(page, 'Добавить · График').click();
  const field = (name: string) => page.getByLabel(name, { exact: true });
  await page.getByRole('combobox', { name: 'Входная таблица', exact: true }).selectOption('data');
  await page.getByRole('combobox', { name: 'Вид графика', exact: true }).click();
  await page.getByRole('option', { name: 'Линейный', exact: true }).click();
  const x = field('Поле X');
  await x.click();
  const options = page.getByRole('listbox').getByRole('option');
  await expect(options).toHaveText(['day', 'paid', 'sent', 'pending']);
  await page.keyboard.press('Escape');
  await expect(x).toHaveValue('day');
  await expect(field('Поле серии')).toHaveCount(0);
  await page
    .getByRole('combobox', { name: 'Входная таблица', exact: true })
    .selectOption('summary');
  await expect(x).toHaveAttribute('aria-invalid', 'true');
  await x.click();
  await expect(options).toHaveText(['paid', 'amount', 'count']);
  await options.first().click();
  await expect(x).toHaveValue('paid');
  await button(page, 'Добавить · График').click();
  await button(page, 'Разместить ниже').click();
  await page
    .getByRole('combobox', { name: 'Входная таблица', exact: true })
    .selectOption('summary');
  await page.getByRole('combobox', { name: 'Вид графика', exact: true }).click();
  await page.getByRole('option', { name: 'Точечный', exact: true }).click();
  await expect(x).toHaveValue('amount');
  await expect(field('Поле Y')).toHaveValue('count');
  await x.click();
  await options.first().click();
  const next = page.waitForResponse('**/artifacts/*');
  await button(page, 'Получить выборку').click();
  await next;
  await expect(x).toHaveValue('paid');
  await expect(field('Поле Y')).toHaveValue('count');
  await page.getByRole('combobox', { name: 'Вид графика', exact: true }).click();
  await page.getByRole('option', { name: 'Круговой', exact: true }).click();
  await button(page, 'Сменить').click();
  await expect(x).toHaveCount(0);
  await expect(field('Поле Y')).toHaveCount(0);
  await button(page, 'Отменить').click();
  await button(page, 'JSON').click();
  const doc = JSON.parse(await field('JSON отчёта').inputValue());
  expect(
    doc.nodes.at(-1).properties.layout.rows.flatMap((r: (typeof baseRows)[number]) => r.blocks),
  ).toContainEqual(expect.objectContaining({ kind: 'scatter', x: 'paid', y: 'count' }));
  expect(requests.filter((url) => url.endsWith('/runs/preview'))).toHaveLength(2);
});
