import { expect, test, type Page } from '@playwright/test';
import type { DashboardDraft, DashboardVisualization } from '../src/shared/api';
import { accountAction } from './account-menu';
import { id, session } from './lua-fixture';

const path = '/dashboards/' + id;
const api = '**/api/v1' + path;
const card = { id, name: 'Продажи', description: '', level: 'edit' };
const saved = 'Черновик сохранён';
async function editor(page: Page) {
  await session(page);
  await page.route(api, (r) => r.fulfill({ json: card }));
  await page.route(api + '/draft', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: { name: card.name, definition: { schema_version: 2, panels: [] } },
    }),
  );
}

test('создание, ввод во время записи и конфликт без перезаписи', async ({ page }) => {
  await editor(page);
  await page.route('**/api/v1/dashboards?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1/dashboards', (r) => {
    expect(r.request().postDataJSON()).toEqual({
      name: card.name,
      definition: { schema_version: 2, panels: [] },
    });
    return r.fulfill({ status: 201, json: { id } });
  });
  await page.goto('/dashboards');
  await page.getByText('Создать дашборд').click();
  const name = page.getByLabel('Название дашборда');
  await name.fill(card.name);
  await page.getByRole('button', { name: 'Создать', exact: true }).click();
  await expect(page).toHaveURL(path + '?edit=1');
  await expect(page.getByText(saved)).toBeVisible();
  const writes: string[] = [];
  await page.route(api + '/draft', async (r) => {
    if (r.request().method() === 'GET') return r.fallback();
    writes.push(r.request().postDataJSON().name);
    expect(r.request().headers()['if-match']).toBe('"' + writes.length + '"');
    if (writes.length === 1) {
      await name.fill('За месяц');
      await expect(page.getByText(saved)).toHaveCount(0);
      return r.fulfill({ status: 204, headers: { ETag: '"2"' } });
    }
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await name.fill('За день');
  await expect(page.getByText(/изменён другим автором/)).toBeVisible();
  await expect(name).toHaveValue('За месяц');
  await name.fill('Моя правка');
  await page.getByRole('button', { name: 'Перечитать черновик' }).click();
  await page.getByText('Отмена', { exact: true }).click();
  await expect(name).toHaveValue('Моя правка');
  await page.getByRole('button', { name: 'Перечитать черновик' }).click();
  await page.getByText('Отбросить правки').click();
  await expect(name).toHaveValue(card.name);
  expect(writes).toEqual(['За день', 'За месяц']);
});

test('прямая ссылка без edit не запрашивает черновик', async ({ page }) => {
  await session(page);
  await page.route(api, (r) => r.fulfill({ json: { ...card, level: 'export' } }));
  let requests = 0;
  await page.route(api + '/draft', (r) => {
    requests++;
    return r.abort();
  });
  await page.goto(path + '?edit=1');
  await expect(page.getByText('Нет доступа к редактору.')).toBeVisible();
  expect(requests).toBe(0);
});

async function salesEditor(page: Page, visualization?: DashboardVisualization) {
  await editor(page);
  let rev = 1;
  const tag = () => '"' + rev + '"';
  let doc: DashboardDraft = {
    name: card.name,
    definition: {
      schema_version: 2,
      panels: [
        {
          id: 'sales',
          source: visualization && { scope: 'shared', node: 'orders', table: 'sales' },
          layout: { x: 0, y: 0, w: 6, h: 4 },
        },
      ],
      items: [{ panel: 'sales' }],
    },
  };
  await page.route(api + '/draft', (r) => {
    if (r.request().method() === 'PUT') {
      expect(r.request().headers()['if-match']).toBe(tag());
      doc = r.request().postDataJSON();
      rev++;
      return r.fulfill({ status: 204, headers: { ETag: tag() } });
    }
    return r.fulfill({ json: doc, headers: { ETag: tag() } });
  });
  await page.route(api + '/preview', (r) =>
    r.fulfill({
      headers: { ETag: tag() },
      json: {
        ...doc.definition,
        panels: { sales: { visualization, static: doc.definition.panels[0]!.static } },
      },
    }),
  );
  await page.goto(path + '?edit=1');
  return () => doc.definition;
}

test('сетка и предпросмотр сохранённого черновика', async ({ page }) => {
  const definition = await salesEditor(page, {
    kind: 'table',
    columns: ['Регион', 'Продажи'],
    rows: [['Восток', '123']],
  });
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const handle = button('Переместить sales');
  await handle.press('Enter');
  await page.getByLabel('Ширина', { exact: true }).fill('5');
  await expect(page.getByText(saved)).toBeVisible();
  const desktop = () => definition().panels[0]!.responsive?.desktop?.layout;
  expect(desktop()?.w).toBe(5);
  expect(definition().panels[0]!.layout?.w).toBe(6);
  const box = (await handle.boundingBox())!;
  await page.mouse.move(box.x + 6, box.y + 6);
  await page.mouse.down();
  await page.mouse.move(box.x + 125, box.y + 6, { steps: 10 });
  await page.mouse.up();
  await expect.poll(() => desktop()?.x).toBeGreaterThan(0);
  await button('Добавить вкладку').click();
  await button('Добавить группу').click();
  await button('Дашборд').click();
  await handle.click();
  await page.getByRole('combobox', { name: 'Размещение' }).selectOption('tab_1/group_1');
  await expect(page.getByText(saved)).toBeVisible();
  expect(definition()).toMatchObject({
    items: [],
    tabs: [{ id: 'tab_1', items: [{ group: { panels: ['sales'] } }] }],
  });
  await button('Предпросмотр').click();
  await expect(page.getByText('Восток').first()).toBeVisible();
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    await expect(handle).toBeVisible();
    if (process.env.PRISM_SCREENSHOTS)
      await page.screenshot({ path: '/tmp/editor411' + theme + '.png', fullPage: true });
  }
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await page.route(api + '/preview', (r) => r.fulfill({ status: 500, json: {} }), { times: 1 });
  await button('Предпросмотр').click();
  await expect(page.getByText(/Не удалось получить ответ/)).toBeVisible();
  await expect(page.getByText('Восток')).toHaveCount(0);
});

test('повтор панели и группы сохраняется в шаблонах и отключается отдельно', async ({ page }) => {
  await editor(page);
  const original: DashboardDraft = {
    name: card.name,
    definition: {
      schema_version: 2,
      panels: [{ id: 'sales' }, { id: 'orders' }, { id: 'total' }],
      items: [{ panel: 'sales' }],
      tabs: [{ id: 'today', items: [{ group: { id: 'cities', panels: ['orders', 'total'] } }] }],
      variables: [
        {
          id: 'region',
          scope: 'panel',
          target: 'sales',
          type: 'multi',
          column: 'r',
          options: ['A', 'B'],
        },
        {
          id: 'city',
          scope: 'tab',
          target: 'today',
          type: 'single',
          column: 'c',
          options: ['C'],
          exclude: ['total'],
        },
        { id: 'search', scope: 'dashboard', type: 'text', column: 'name' },
      ],
    },
  };
  let doc = original;
  let rev = 1;
  await page.route(api + '/draft', (r) => {
    if (r.request().method() === 'PUT') {
      doc = r.request().postDataJSON();
      return r.fulfill({ status: 204, headers: { ETag: '"' + ++rev + '"' } });
    }
    return r.fulfill({ json: doc, headers: { ETag: '"' + rev + '"' } });
  });
  const panel = page.getByLabel('Повторять панель sales');
  const group = page.getByLabel('Повторять группу cities');
  const today = page.getByRole('button', { name: 'today' });
  await page.goto(path + '?edit=1');
  await expect(panel.locator('option')).toHaveText(['Без повторения', 'region']);
  await panel.selectOption('region');
  await today.click();
  await expect(group.locator('option')).toHaveText(['Без повторения', 'city']);
  await group.selectOption('city');
  await expect(page.getByLabel('Повторять панель orders')).toHaveCount(0);
  await expect(page.getByText(saved)).toBeVisible();
  expect(doc.definition.panels).toEqual([
    { id: 'sales', repeat: 'region' },
    { id: 'orders' },
    { id: 'total' },
  ]);
  expect(doc.definition.tabs).toEqual([
    {
      id: 'today',
      items: [{ group: { id: 'cities', panels: ['orders', 'total'], repeat: 'city' } }],
    },
  ]);
  await page.reload();
  await expect(panel).toHaveValue('region');
  await page.getByRole('button', { name: 'Переменные', exact: true }).click();
  await expect(page.getByLabel('ID переменной')).not.toBeEditable();
  await expect(page.getByRole('button', { name: 'Удалить переменную' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Макет', exact: true }).click();
  await panel.selectOption('');
  await today.click();
  await expect(group).toHaveValue('city');
  await group.selectOption('');
  await expect(page.getByText(saved)).toBeVisible();
  expect(doc).toEqual(original);
});

test('макеты устройств сохраняются независимо, скрытые панели можно вернуть с клавиатуры', async ({
  page,
}) => {
  await editor(page);
  let doc: DashboardDraft = {
    name: card.name,
    definition: {
      schema_version: 2,
      panels: [{ id: 'sales' }, { id: 'orders' }],
      items: [{ panel: 'sales' }, { panel: 'orders' }],
    },
  };
  let rev = 1;
  await page.route(api + '/draft', (r) => {
    if (r.request().method() === 'PUT') {
      doc = r.request().postDataJSON();
      return r.fulfill({ status: 204, headers: { ETag: '"' + ++rev + '"' } });
    }
    return r.fulfill({ json: doc, headers: { ETag: '"' + rev + '"' } });
  });
  await page.goto(path + '?edit=1');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const handles = page.getByRole('button', { name: /^Переместить / });
  await button('Телефон').press('Enter');
  await page.getByLabel('Порядок', { exact: true }).fill('2');
  await expect(handles).toHaveText(['orders', 'sales']);
  await page.getByLabel('Ширина', { exact: true }).fill('8');
  await page.getByLabel('Столбец', { exact: true }).fill('3');
  await button('Планшет').press('Enter');
  await button('Скрыть sales').press('Enter');
  await button('Скрыть orders').press('Enter');
  await expect(handles).toHaveCount(0);
  await button('Показать sales').press('Enter');
  await expect(handles).toHaveText(['sales']);
  await expect(page.getByText(saved)).toBeVisible();
  expect(doc.definition.panels[0]?.responsive?.phone).toMatchObject({
    order: 2,
    layout: { x: 2, w: 8 },
  });
  await page.reload();
  await expect(handles).toHaveText(['sales', 'orders']);
  await button('Планшет').click();
  await expect(handles).toHaveText(['sales']);
  await expect(button('Показать orders')).toBeVisible();
  await button('Телефон').click();
  await expect(handles).toHaveText(['orders', 'sales']);
  await button('Переместить sales').click();
  await expect(page.getByLabel('Столбец', { exact: true })).toHaveValue('3');
  await expect(page.getByLabel('Ширина', { exact: true })).toHaveValue('8');
});

test('устаревшая ошибка валидации не мешает сохранить исправление', async ({ page }) => {
  await editor(page);
  await page.goto(path + '?edit=1');
  const name = page.getByLabel('Название дашборда');
  await expect(name).toHaveValue(card.name);
  await page.route(api + '/draft', async (r) => {
    if (r.request().postDataJSON().name === 'Неверно') {
      await name.fill('Исправлено');
      return r.fulfill({ status: 422, json: { error: 'validation_failed' } });
    }
    expect(r.request().postDataJSON().name).toBe('Исправлено');
    return r.fulfill({ status: 204, headers: { ETag: '"2"' } });
  });
  await name.fill('Неверно');
  await expect(name).toHaveValue('Исправлено');
  await expect(page.getByText(saved)).toBeVisible();
});

test('перенос после конфликта сохраняет чужое описание и требует отдельной записи', async ({
  page,
}) => {
  await editor(page);
  await page.goto(path + '?edit=1');
  const name = page.getByLabel('Название дашборда');
  await expect(name).toHaveValue(card.name);
  let writes = 0;
  let reads = 0;
  await page.route(api + '/draft', (r) => {
    if (r.request().method() === 'GET' && ++reads === 1)
      return r.fulfill({ status: 503, json: {} });
    if (r.request().method() === 'GET')
      return r.fulfill({
        headers: { ETag: '"3"' },
        json: {
          name: 'Общее',
          description: 'Изменено',
          definition: { schema_version: 2, panels: [] },
        },
      });
    if (++writes === 1) return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
    expect(r.request().headers()['if-match']).toBe('"3"');
    expect(r.request().postDataJSON()).toMatchObject({ name: 'Моё', description: 'Изменено' });
    return r.fulfill({ status: 204, headers: { ETag: '"4"' } });
  });
  await page.getByRole('button', { name: 'Добавить панель' }).click();
  await name.fill('Моё');
  await page.getByRole('button', { name: 'Повторить', exact: true }).click();
  await page.getByRole('checkbox', { name: 'Перенести definition.panels' }).check();
  await expect(page.getByText('Перенести выбранное')).toBeDisabled();
  await page.getByRole('checkbox', { name: 'Перенести definition.items' }).check();
  await page.getByRole('checkbox', { name: 'Перенести name' }).check();
  await page.getByText('Перенести выбранное').click();
  await expect(page.getByLabel('Описание')).toHaveValue('Изменено');
  expect(writes).toBe(1);
  await page.getByText('Сохранить перенесённые правки').click();
  await expect(page.getByText(saved)).toBeVisible();
  expect(writes).toBe(2);
});

test('публикация применяет сетку и перестраивает её на телефоне', async ({ page }) => {
  await session(page, 'viewer');
  await page.route(api + '/view', (r) =>
    r.fulfill({
      json: {
        name: 'Продажи',
        version: 1,
        items: [{ panel: 'right' }, { panel: 'left' }],
        tabs: [],
        panels: { left: {}, right: {} },
        layout: { left: { x: 0, y: 0, w: 4, h: 3 }, right: { x: 4, y: 0, w: 8, h: 4 } },
        options: {},
        option_warnings: {},
      },
    }),
  );
  await page.goto(path);
  const cards = page.getByRole('article');
  await expect(cards).toHaveCount(2);
  const right = cards.first(),
    left = cards.last();
  const box = (await right.boundingBox())!;
  const other = (await left.boundingBox())!;
  expect(box.x).toBeGreaterThan(other.x);
  expect(box.width).toBeGreaterThan(other.width);
  expect(box.height).toBeGreaterThan(other.height);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(async () => {
    expect((await left.boundingBox())!.y).toBeGreaterThan((await right.boundingBox())!.y);
  }).toPass({ timeout: 5000 });
});

test('после CSRF ввод остаётся для ручного повтора, 404 скрывает название и документ', async ({
  page,
}) => {
  await editor(page);
  await page.goto(path + '?edit=1');
  const name = page.getByLabel('Название дашборда');
  await expect(name).toHaveValue(card.name);
  let writes = 0;
  await page.route(api + '/draft', (r) => {
    if (r.request().method() === 'GET') return r.fallback();
    if (++writes === 1) return r.fulfill({ status: 403, json: { error: 'csrf_failed' } });
    return r.fulfill({ status: 404, json: {} });
  });
  await name.fill('Новая сводка');
  await expect(page.getByText(/Обновите профиль/).first()).toBeVisible();
  await expect(name).toHaveValue('Новая сводка');
  await page.getByRole('main').getByRole('button', { name: 'Повторить', exact: true }).click();
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(name).toHaveCount(0);
  await expect(page.getByText(/Новая сводка/)).toHaveCount(0);
});

async function editorScreenshots(page: Page, cardNumber: string) {
  if (process.env.PRISM_SCREENSHOTS) {
    for (const theme of ['Тёмная', 'Светлая'] as const) {
      await accountAction(page, theme);
      for (const [width, height] of [
        [1920, 1080],
        [1280, 720],
        [768, 1024],
        [360, 800],
      ] as const) {
        await page.setViewportSize({ width, height });
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
          width,
        );
        await page.screenshot({
          path: '/tmp/' + cardNumber + 'editor' + theme + width + '.png',
          fullPage: true,
        });
      }
    }
  }
}

test('Привязки иерархии, потока и каскада сохраняются при смене вида', async ({ page }) => {
  const definition = await salesEditor(page, {
    kind: 'waterfall',
    columns: ['stage', 'delta', 'Накопленная сумма'],
    samples: [
      ['Продажи', 5, 5],
      ['Расходы', -8, -3],
      ['Возвраты', 1, -2],
    ],
  });
  const settings = () => definition().panels[0]!.visualization;
  await page.getByRole('button', { name: 'Переместить sales' }).press('Enter');
  const kind = page.getByLabel('Визуализация', { exact: true });
  await kind.selectOption('treemap');
  await kind.press('Tab');
  await expect(page.getByLabel('Группа', { exact: true })).toBeFocused();
  await page.keyboard.type('region');
  await page.keyboard.press('Tab');
  await expect(page.getByLabel('Элемент', { exact: true })).toBeFocused();
  await page.keyboard.type('city');
  await page.getByLabel('Вес', { exact: true }).fill('total');
  await expect.poll(settings).toEqual({ kind: 'treemap', x: 'region', y: 'city', value: 'total' });
  await kind.selectOption('sankey');
  await page.getByLabel('Источник потока').fill('source');
  await page.getByLabel('Приёмник потока').fill('target');
  await expect.poll(settings).toEqual({ kind: 'sankey', x: 'source', y: 'target', value: 'total' });
  await kind.selectOption('waterfall');
  await page.getByLabel('Этап', { exact: true }).fill('stage');
  await page.getByLabel('Изменение', { exact: true }).fill('delta');
  await expect.poll(settings).toEqual({ kind: 'waterfall', x: 'stage', y: 'delta' });
  await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
  await expect(page.getByRole('img', { name: /Каскадная диаграмма/ }).first()).toBeVisible();
  await editorScreenshots(page, '04019');
});

test('Привязки распределений и интервалы гистограммы сохраняются при редактировании', async ({
  page,
}) => {
  const definition = await salesEditor(page, {
    kind: 'histogram',
    columns: ['От', 'До', 'Частота'],
    samples: [
      [-2, 0, 1],
      [0, 2, 3],
    ],
  });
  const settings = () => definition().panels[0]!.visualization;
  await page.getByRole('button', { name: 'Переместить sales' }).press('Enter');
  const kind = page.getByLabel('Визуализация', { exact: true });
  await kind.selectOption('scatter');
  await kind.press('Tab');
  await expect(page.getByLabel('Ось X')).toBeFocused();
  await page.keyboard.type('price');
  await page.keyboard.press('Tab');
  await page.keyboard.type('total');
  const axes = { x: 'price', y: 'total' };
  await expect.poll(settings).toEqual({ kind: 'scatter', ...axes });
  await kind.selectOption('bubble');
  await page.getByLabel('Размер пузыря').fill('count');
  await expect.poll(settings).toEqual({ kind: 'bubble', ...axes, size: 'count' });
  await kind.selectOption('heatmap');
  await page.getByLabel('Значение ячейки').fill('sales');
  await expect.poll(settings).toEqual({ kind: 'heatmap', ...axes, value: 'sales' });
  await kind.selectOption('boxplot');
  await page.getByLabel('Колонка группировки').fill('city');
  await expect.poll(settings).toEqual({ kind: 'boxplot', x: 'city', y: 'total' });
  await kind.selectOption('histogram');
  await expect(page.getByLabel('Предупреждение от')).toHaveCount(0);
  await page.getByLabel('Число интервалов').fill('2');
  await expect.poll(settings).toEqual({ kind: 'histogram', y: 'total', bins: 2 });
  await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
  await expect(page.getByRole('img', { name: /Гистограмма/ }).first()).toBeVisible();
  await editorScreenshots(page, '04018');
});

test('Серии графика сохраняются при смене вида и видны в предпросмотре', async ({ page }) => {
  const definition = await salesEditor(page, {
    kind: 'combo',
    series: [
      {
        label: 'План',
        as: 'line',
        points: [
          { x: 'Май', position: 0, y: 80 },
          { x: 'Июнь', position: 1, y: 90 },
        ],
      },
      {
        label: 'Факт',
        as: 'bar',
        points: [
          { x: 'Май', position: 0, y: 75 },
          { x: 'Июнь', position: 1, y: 95 },
        ],
      },
    ],
  });
  const settings = () => definition().panels[0]!.visualization;
  await page.getByRole('button', { name: 'Переместить sales' }).press('Enter');
  const kind = page.getByLabel('Визуализация', { exact: true });
  await kind.selectOption('bar');
  await kind.press('Tab');
  await expect(page.getByLabel('Ось X')).toBeFocused();
  await page.keyboard.type('month');
  await page.getByLabel('Колонка серии 1').fill('План');
  await page.getByRole('button', { name: 'Добавить серию' }).press('Enter');
  await page.getByLabel('Колонка серии 2').fill('Факт');
  await kind.selectOption('combo');
  await page.getByLabel('Вид серии 1').selectOption('line');
  await page.getByLabel('Вид серии 2').selectOption('bar');
  await expect.poll(settings).toEqual({
    kind: 'combo',
    x: 'month',
    series: [
      { field: 'План', as: 'line' },
      { field: 'Факт', as: 'bar' },
    ],
  });
  await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
  for (const name of ['План', 'Факт']) {
    await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  }
  await page.setViewportSize({ width: 360, height: 900 });
  await page.getByRole('article').filter({ hasText: 'sales' }).scrollIntoViewIfNeeded();
  const legend = page.getByRole('list', { name: 'Серии графика' });
  await expect(legend).toBeInViewport({ ratio: 1 });
  await editorScreenshots(page, '04017');
  await kind.selectOption('area');
  await page.getByRole('button', { name: 'Удалить серию 1' }).click();
  await expect.poll(settings).toEqual({ kind: 'area', x: 'month', series: [{ field: 'Факт' }] });
  for (const type of ['pie', 'doughnut']) {
    await kind.selectOption(type);
    await expect.poll(settings).toEqual({ kind: type, x: 'month', y: 'Факт' });
  }
});

test('Настройки показателя сохраняются и попадают в предпросмотр', async ({ page }) => {
  const definition = await salesEditor(page, {
    kind: 'gauge',
    label: 'total',
    min: -10,
    max: 50,
    value: 0,
    warning: 0,
    critical: 10,
  });
  await page.getByRole('button', { name: 'Переместить sales' }).press('Enter');
  const kind = page.getByLabel('Визуализация', { exact: true });
  await kind.selectOption('gauge');
  await kind.press('Tab');
  await expect(page.getByLabel('Колонка', { exact: true })).toBeFocused();
  await page.keyboard.type('total');
  await page.getByLabel('Минимум').fill('-10');
  await page.getByLabel('Максимум').fill('50');
  await page.getByLabel('Предупреждение от').fill('0');
  await page.getByLabel('Критический порог').fill('10');
  const settings = () => definition().panels[0]!.visualization;
  await expect
    .poll(settings)
    .toEqual({ kind: 'gauge', y: 'total', min: -10, max: 50, warning: 0, critical: 10 });
  await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
  await expect(page.getByRole('meter').first()).toBeVisible();
  await kind.selectOption('stat');
  await expect(page.getByLabel('Минимум')).toHaveCount(0);
  await expect.poll(settings).toEqual({ kind: 'stat', y: 'total', warning: 0, critical: 10 });
});

test('Автор настраивает сводную таблицу и пороги колонки', async ({ page }) => {
  const definition = await salesEditor(page, {
    kind: 'conditional_table',
    columns: ['Регион', 'Заказы'],
    rows: [['Восток', '10']],
    column: 1,
    statuses: ['critical'],
    warning: 0,
    critical: 10,
  });
  const settings = () => definition().panels[0]!.visualization;
  await page.getByRole('button', { name: 'Переместить sales' }).press('Enter');
  const kind = page.getByLabel('Визуализация', { exact: true });
  await kind.selectOption('pivot');
  await kind.press('Tab');
  await expect(page.getByLabel('Строки', { exact: true })).toBeFocused();
  await page.keyboard.type('region');
  await page.getByLabel('Столбцы', { exact: true }).fill('month');
  await page.getByLabel('Значение ячейки').fill('total');
  await expect.poll(settings).toEqual({ kind: 'pivot', x: 'region', y: 'month', value: 'total' });
  await kind.selectOption('conditional_table');
  await page.getByLabel('Колонка', { exact: true }).fill('total');
  await page.getByLabel('Предупреждение от').fill('0');
  await page.getByLabel('Критический порог').fill('10');
  await expect
    .poll(settings)
    .toEqual({ kind: 'conditional_table', y: 'total', warning: 0, critical: 10 });
  await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
  await expect(page.getByRole('cell', { name: /Критично/ }).first()).toBeVisible();
  await editorScreenshots(page, '04020');
  await page.setViewportSize({ width: 360, height: 800 });
  const scroll = page.getByRole('table').first().locator('..');
  await scroll.press('ArrowRight');
  await expect.poll(() => scroll.evaluate((el) => el.scrollLeft)).toBeGreaterThan(0);
  await expect(page.getByRole('cell', { name: /Критично/ }).first()).toBeInViewport({ ratio: 1 });
});

test('Автор меняет временные панели с клавиатуры', async ({ page }) => {
  const definition = await salesEditor(page, {
    kind: 'state_history',
    time_zone: 'UTC',
    intervals: [
      {
        label: 'Почта',
        state: 'Обслуживание',
        start: Date.UTC(2026, 11, 29, 9),
        end: Date.UTC(2026, 11, 29, 11),
      },
    ],
  });
  const settings = () => definition().panels[0]!.visualization;
  await page.getByRole('button', { name: 'Переместить sales' }).press('Enter');
  const kind = page.getByLabel('Визуализация', { exact: true });
  await kind.selectOption('timeline');
  const bindings = { x: 'started', y: 'finished', value: 'service' };
  await kind.focus();
  for (const [label, field] of [
    ['Начало', 'started'],
    ['Окончание', 'finished'],
    ['Событие', 'service'],
  ] as const) {
    await page.keyboard.press('Tab');
    await expect(page.getByLabel(label, { exact: true })).toBeFocused();
    await page.keyboard.type(field);
  }
  for (const name of ['timeline', 'gantt', 'calendar']) {
    await kind.selectOption(name);
    await expect.poll(settings).toEqual({ kind: name, ...bindings });
  }
  await kind.selectOption('state_history');
  await page.getByLabel('Состояние', { exact: true }).fill('status');
  await expect.poll(settings).toEqual({ kind: 'state_history', ...bindings, state: 'status' });
  await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
  await expect(page.getByRole('region', { name: 'История состояний' }).first()).toContainText(
    'Обслуживание',
  );
  await editorScreenshots(page, '04021');
  await page.setViewportSize({ width: 360, height: 800 });
  const preview = page.getByRole('region', { name: 'История состояний' }).first();
  await preview.press('ArrowRight');
  await expect.poll(() => preview.evaluate((el) => el.scrollLeft)).toBeGreaterThan(0);
  await kind.selectOption('gantt');
  await expect.poll(settings).toEqual({ kind: 'gantt', ...bindings });
});

test('Автор меняет географические панели с клавиатуры', async ({ page }) => {
  const definition = await salesEditor(page, {
    kind: 'geo_regions',
    columns: ['country', 'total'],
    samples: [
      ['BR', 0],
      ['AU', 45],
      ['CA', 90],
    ],
  });
  const settings = () => definition().panels[0]!.visualization;
  await page.getByRole('button', { name: 'Переместить sales' }).press('Enter');
  const kind = page.getByLabel('Визуализация', { exact: true });
  await kind.selectOption('map');
  await kind.focus();
  for (const [label, field] of [
    ['Долгота', 'lon'],
    ['Широта', 'lat'],
    ['Подпись места', 'city'],
  ] as const) {
    await page.keyboard.press('Tab');
    await expect(page.getByLabel(label, { exact: true })).toBeFocused();
    await page.keyboard.type(field);
  }
  const axes = { x: 'lon', y: 'lat' };
  await expect.poll(settings).toEqual({ kind: 'map', ...axes, value: 'city' });
  await kind.press('ArrowDown');
  await page.getByLabel('Значение точки').fill('total');
  await expect.poll(settings).toEqual({ kind: 'geo_points', ...axes, value: 'total' });
  await kind.press('ArrowDown');
  await expect(page.getByLabel('Широта')).toHaveCount(0);
  await page.getByLabel('Код страны (ISO alpha-2)').fill('country');
  await expect.poll(settings).toEqual({ kind: 'geo_regions', x: 'country', value: 'total' });
  await page.getByRole('button', { name: 'Предпросмотр', exact: true }).press('Enter');
  await expect(page.getByRole('img', { name: /Регионы/ }).first()).toBeVisible();
  await editorScreenshots(page, '04022');
});

test('Статическая панель без таблицы сохраняет текст при смене разметки', async ({ page }) => {
  const definition = await salesEditor(page);
  const settings = () => definition().panels[0]!.static;
  const kind = page.getByLabel('Содержимое панели');
  await kind.focus();
  await kind.press('ArrowDown');
  await page.keyboard.press('Tab');
  const field = page.getByLabel('Текст панели');
  await expect(field).toBeFocused();
  const content = '# Продажи\nДанные за **декабрь**';
  await field.fill(content);
  await expect.poll(settings).toEqual({ kind: 'text', content });
  await kind.press('ArrowDown');
  await expect.poll(settings).toEqual({ kind: 'markdown', content });
  const preview = page.getByRole('button', { name: 'Предпросмотр', exact: true });
  await preview.press('Enter');
  await expect(page.locator('article strong').filter({ hasText: 'декабрь' }).first()).toBeVisible();
  await editorScreenshots(page, '04023');
  await kind.selectOption('image');
  await page.getByLabel('Альтернативный текст').fill('Логотип');
  const png =
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=';
  await page
    .getByLabel(/PNG до/)
    .setInputFiles({ name: 'logo.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') });
  await expect
    .poll(settings)
    .toEqual({ kind: 'image', content: 'data:image/png;base64,' + png, label: 'Логотип' });
  await kind.selectOption('link');
  await page.getByLabel('Адрес ссылки').fill('https://example.org/');
  await page.getByLabel('Подпись ссылки').fill('Условия');
  await expect
    .poll(settings)
    .toEqual({ kind: 'link', content: 'https://example.org/', label: 'Условия' });
  await kind.selectOption('divider');
  await expect.poll(settings).toEqual({ kind: 'divider' });
  expect(definition().panels[0]).not.toHaveProperty('source');
});

test('Копия и связанная статическая панель сохраняют содержимое без таблицы', async ({ page }) => {
  const definition = await salesEditor(page);
  const library = '**/api/v1/library-panels';
  const summary = { id, name: 'Условия', version: 1, revision: 1, level: 'manage' };
  const panel = { static: { kind: 'text', content: 'Суммы без НДС' } };
  await page.route(library + '?*', (r) => r.fulfill({ json: { items: [summary], total: 1 } }));
  await page.route(library + '/' + id, (r) =>
    r.fulfill({ headers: { ETag: '"1"' }, json: { ...summary, panel } }),
  );
  for (const action of ['Добавить копию', 'Добавить связанную панель']) {
    await page.getByRole('button', { name: 'Из библиотеки' }).click();
    await page.getByLabel('Панель из библиотеки').selectOption(id);
    const add = page.getByRole('button', { name: action });
    await expect(add).toBeEnabled();
    await expect(page.getByLabel('Общая таблица')).toHaveCount(0);
    await add.click();
    await expect(page.getByText(saved)).toBeVisible();
    expect(definition().panels.at(-1)).toMatchObject(panel);
    expect(definition().panels.at(-1)).not.toHaveProperty('source');
  }
  expect(definition().panels[1]).not.toHaveProperty('library');
  expect(definition().panels[2]?.library).toEqual({ id, version: 1 });
});

test('Специализированные панели сохраняют только привязки выбранного вида', async ({ page }) => {
  const definition = await salesEditor(page, {
    kind: 'logs',
    columns: ['ts', 'level', 'msg'],
    rows: [['12:30', 'INFO', 'Загрузка завершена']],
  });
  const settings = () => definition().panels[0]!.visualization;
  await page.getByRole('button', { name: 'Переместить sales' }).press('Enter');
  const kind = page.getByLabel('Визуализация', { exact: true });
  await kind.selectOption('logs');
  await kind.focus();
  for (const [label, field] of [
    ['Время', 'ts'],
    ['Уровень', 'level'],
    ['Сообщение', 'msg'],
  ] as const) {
    await page.keyboard.press('Tab');
    await expect(page.getByLabel(label, { exact: true })).toBeFocused();
    await page.keyboard.type(field);
  }
  await expect.poll(settings).toEqual({ kind: 'logs', x: 'ts', y: 'level', value: 'msg' });
  await page.getByRole('button', { name: 'Предпросмотр', exact: true }).press('Enter');
  await expect(page.getByText('Загрузка завершена').first()).toBeVisible();
  await editorScreenshots(page, '04024');
  await kind.press('ArrowDown');
  await expect.poll(settings).toEqual({ kind: 'json', value: 'msg' });
  await kind.press('ArrowDown');
  await page.getByLabel('Время', { exact: true }).fill('ts');
  await expect.poll(settings).toEqual({ kind: 'events', x: 'ts', value: 'msg' });
  await kind.press('ArrowDown');
  await page.getByLabel('Сервис', { exact: true }).fill('name');
  await expect.poll(settings).toEqual({ kind: 'service_status', x: 'name', value: 'msg' });
});

test('Действия по клику на столбец, график и серию сохраняются в черновике', async ({ page }) => {
  const definition = await salesEditor(page, {
    kind: 'bar',
    series: [{ label: 'Продажи', as: 'bar', points: [{ x: 'Май', position: 0, y: 75 }] }],
  });
  const actions = () => definition().panels[0]!.actions;
  const add = page.getByRole('button', { name: 'Добавить действие', exact: true });
  await add.press('Enter');
  await page.getByLabel('Столбец таблицы').fill('Регион');
  await expect.poll(actions).toEqual([{ column: 'Регион', kind: 'details' }]);
  await page.getByLabel('Действие 1', { exact: true }).selectOption('url');
  await page.getByLabel('Адрес ссылки').fill('https://example.org/');
  await expect
    .poll(actions)
    .toEqual([{ column: 'Регион', kind: 'url', url: 'https://example.org/' }]);
  await page.getByRole('button', { name: 'Удалить действие 1' }).click();
  await expect.poll(actions).toBeUndefined();

  await page.getByLabel('Визуализация', { exact: true }).selectOption('bar');
  await page.getByLabel('Ось X').fill('month');
  await page.getByLabel('Колонка серии 1').fill('Продажи');
  await add.click();
  await add.click();
  await page.getByLabel('Действие 2', { exact: true }).selectOption('report');
  await page.getByLabel('ID отчёта').fill(id);
  await page.getByLabel('Имя параметра').fill('month');
  await page.getByRole('button', { name: 'Добавить параметр' }).click();
  await page.getByLabel('Имя параметра').last().fill('month');
  await expect(page.getByText('Это имя параметра уже используется.')).toBeVisible();
  await page.getByLabel('Имя параметра').last().fill('total');
  await page.getByLabel('Поле точки').last().selectOption('y');
  await expect
    .poll(actions)
    .toEqual([
      { kind: 'details' },
      { kind: 'report', series: 'Продажи', target: id, params: { month: 'x', total: 'y' } },
    ]);
  await page.reload();
  await expect(page.getByLabel('Действие 2', { exact: true })).toHaveValue('report');
  await page.getByRole('button', { name: 'Предпросмотр', exact: true }).click();
  await expect(page.getByRole('list', { name: 'Серии графика' })).toBeVisible();
  await editorScreenshots(page, '04025');
});
