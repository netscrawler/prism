import { readerRights } from './report-rights';
import { expect, test, type Locator, type Page } from '@playwright/test';
import { accountAction } from './account-menu';
import { id, session } from './lua-fixture';

const path = '/dashboards/' + id;
const api = '**/api/v1' + path + '/view';
const result = {
  version: 1,
  name: 'Темп продаж',
  items: [{ panel: 'orders' }, { group: { id: 'errors', collapsed: true, panels: ['pending'] } }],
  tabs: [
    { id: 'today', items: [{ group: { id: 'totals', panels: ['summary'] } }] },
    { id: 'month', items: [{ panel: 'trend' }] },
  ],
  panels: {
    trend: {
      visualization: {
        kind: 'line',
        label: 'Продажи',
        points: [
          { x: 'Январь', position: 0, y: 1 },
          { x: 'Февраль', position: 1, y: 5 },
        ],
      },
    },
    summary: {},
    pending: { error: 'Не удалось получить данные панели.' },
    orders: { visualization: { kind: 'table', columns: ['Заказ'], rows: [['Поставка деталей']] } },
  },
  options: {},
  option_warnings: {},
};

async function visibility(page: Page, hidden: boolean) {
  await page.evaluate((hidden) => {
    Object.defineProperties(document, {
      hidden: { configurable: true, value: hidden },
      visibilityState: { configurable: true, value: hidden ? 'hidden' : 'visible' },
    });
    document.dispatchEvent(new Event('visibilitychange'));
  }, hidden);
}

test.beforeEach(async ({ page }) => {
  await session(page, 'viewer');
  await page.route(api, (r) => {
    expect(r.request().method()).toBe('POST');
    const { panels }: { panels: string[] } = r.request().postDataJSON();
    return r.fulfill({
      json: {
        ...result,
        panels: Object.fromEntries(
          Object.entries(result.panels).filter(([id]) => panels.includes(id)),
        ),
      },
    });
  });
});

test('Оповещение открывает панель на другой вкладке и создание правила с клавиатуры', async ({
  page,
}) => {
  await session(page, 'admin');
  const layout = {
    ...result,
    items: [{ panel: 'note' }],
    tabs: [
      result.tabs[0],
      { id: 'month', items: [{ group: { id: 'charts', collapsed: true, panels: ['trend'] } }] },
    ],
    panels: {
      note: { static: { kind: 'text', content: 'Прогноз' } },
      trend: {
        ...result.panels.trend,
        data: { columns: [{ name: 'Продажи', type: 'number' }], rows: [[1], [5]] },
      },
    },
  };
  await page.route(api, (r) => r.fulfill({ json: layout }));
  const menu = page.getByRole('button', { name: 'Меню панели trend' });
  const action = page.getByRole('menuitem', { name: 'Создать оповещение' });
  await page.goto(path + '?panel=trend');
  await expect(page.getByRole('tab', { name: 'month', selected: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'trend' })).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(menu).toBeFocused();
  await checkThemes(page, menu, '04031');
  await menu.press('Enter');
  await action.press('Enter');
  await expect(page).toHaveURL('/alert-rules/new?dashboard=' + id + '&panel=trend');
  const token = 'x'.repeat(43);
  await page.route('**/api/v1/public/dashboards/' + token + '/view', (r) =>
    r.fulfill({ json: { ...layout, items: [{ panel: 'trend' }], tabs: [] } }),
  );
  await page.goto('/shared/dashboards/' + token);
  await expect(page.getByRole('img', { name: /Линейный график/ })).toBeVisible();
  await menu.click();
  await expect(action).toHaveCount(0);
  await session(page, 'viewer');
  await page.goto(path + '?panel=trend');
  await expect(page.getByRole('img', { name: /Линейный график/ })).toBeVisible();
  await menu.click();
  await expect(action).toHaveCount(0);
  await page.route(api, (r) => r.fulfill({ status: 403, json: {} }));
  await page.reload();
  await expect(page.getByText('Недостаточно прав для этого действия.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Повторить загрузку' })).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'trend' })).toHaveCount(0);
});

test('Порядок, группы, вкладки и режимы показа доступны с клавиатуры', async ({ page }) => {
  await page.goto(path);
  const panels = page.getByRole('heading', { level: 3 });
  await expect(panels).toHaveText(['orders', 'summary']);
  await page.getByText('totals', { exact: true }).press('Enter');
  await page.getByText('errors', { exact: true }).press('Enter');
  await expect(page.getByRole('alert')).toHaveText(result.panels.pending.error);
  await page.getByRole('tab', { name: 'today' }).press('ArrowRight');
  await expect(page.getByRole('tab', { name: 'month', selected: true })).toBeVisible();
  await expect(panels).toHaveText(['orders', 'pending', 'trend']);
  await page.getByRole('tab', { name: 'month' }).press('ArrowLeft');
  await expect(page.getByText('totals', { exact: true })).toBeVisible();
  await expect(panels).toHaveText(['orders', 'pending']);
  await page.getByRole('tab', { name: 'today' }).press('ArrowRight');
  await page.getByRole('button', { name: 'На весь экран' }).click();
  await expect.poll(() => page.evaluate(() => !!document.fullscreenElement)).toBe(true);
  await page.getByRole('button', { name: 'Выйти из полноэкранного режима' }).click();
  await expect.poll(() => page.evaluate(() => !!document.fullscreenElement)).toBe(false);
  const tv = page.getByRole('button', { name: 'Режим телевизора' });
  await tv.press('Enter');
  await expect(page.getByRole('banner')).toBeHidden();
  await expect(page.getByText('Поставка деталей')).toBeVisible();
  const refreshed = page.waitForResponse(api);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await refreshed;
  await expect(page.getByRole('button', { name: 'Выйти из режима телевизора' })).toBeVisible();
  await expect(panels).toHaveText(['orders', 'pending', 'trend']);
  await page.keyboard.press('Escape');
  await expect(tv).toBeFocused();
  await tv.click();
  await page.getByRole('button', { name: 'Выйти из режима телевизора' }).click();
  await accountAction(page, 'Светлая');
  await page.setViewportSize({ width: 390, height: 810 });
  await expect(panels).toHaveText(['orders', 'pending', 'trend']);
  await expect(page.getByRole('img', { name: /Линейный график/ })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
});

test('Просмотр без вкладок и отказ после перезагрузки', async ({ page }) => {
  await page.route(api, (r) =>
    r.fulfill({
      json: {
        ...result,
        tabs: [],
        items: [{ panel: 'orders' }, { panel: 'trend' }, { panel: 'pending' }],
      },
    }),
  );
  await page.goto(path);
  await expect(page.getByRole('heading', { level: 3 })).toHaveText(['orders', 'trend', 'pending']);
  await expect(page.getByRole('tablist')).toHaveCount(0);
  await page.route(api, (r) => r.fulfill({ status: 403, json: {} }));
  await page.reload();
  await expect(page.getByText('Недостаточно прав для этого действия.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Повторить загрузку' })).toHaveCount(0);
  await expect(page.getByText(result.name, { exact: true })).toHaveCount(0);
  await expect(page.getByText('Поставка деталей')).toHaveCount(0);
});

test('Видимые панели обновляются вместе, отдельно и по своим интервалам', async ({ page }) => {
  await page.clock.install();
  const calls: string[][] = [];
  page.on('request', (req) => {
    if (req.url().endsWith(api.slice(2))) calls.push(req.postDataJSON().panels.sort());
  });
  await page.goto(path);
  const orders = page.getByText('Поставка деталей');
  await expect(orders).toBeVisible();
  expect(calls).toEqual([[], ['orders', 'summary']]);
  const global = page.getByLabel('Автообновление', { exact: true });
  await global.selectOption('5');
  await panelCommand(page, 'orders', '1 мин');
  await page.clock.fastForward(61000);
  await expect.poll(() => calls.at(-1)).toEqual(['orders']);
  await panelCommand(page, 'orders', 'Выкл.');
  await page.clock.fastForward(300000);
  await expect.poll(() => calls.slice(2)).toEqual([['orders'], ['summary']]);
  await global.selectOption('0');
  await panelCommand(page, 'orders', 'Обновить');
  await expect.poll(() => calls.length).toBe(5);
  await page.getByRole('button', { name: 'Обновить текущие данные', exact: true }).click();
  await expect.poll(() => calls.slice(4)).toEqual([['orders'], ['orders', 'summary']]);
  await page.getByText('errors', { exact: true }).click();
  await expect(page.getByRole('alert')).toHaveText(result.panels.pending.error);
  expect(calls.at(-1)).toEqual(['pending']);
  await expect(
    page.getByRole('article').filter({ hasText: 'pending' }).locator('time'),
  ).toHaveCount(0);
  await panelCommand(page, 'orders', 'Общий');
  await global.selectOption('1');
  await visibility(page, true);
  await page.clock.fastForward(600000);
  expect(calls).toHaveLength(7);
  await visibility(page, false);
  await expect.poll(() => calls.at(-1)).toEqual(['orders', 'pending', 'summary']);
  await expect(global).toHaveValue('1');
});

test('Запрос нижней панели отложен до прокрутки', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 660 });
  const items = Array.from({ length: 20 }, (_, i) => ({ panel: 'p' + i }));
  const loaded = new Set<string>();
  await page.route(api, (r) => {
    const ids: string[] = r.request().postDataJSON().panels;
    ids.forEach((id) => loaded.add(id));
    return r.fulfill({
      json: { ...result, items, tabs: [], panels: Object.fromEntries(ids.map((id) => [id, {}])) },
    });
  });
  await page.goto(path);
  await expect.poll(() => loaded.has('p0')).toBe(true);
  expect(loaded.has('p19')).toBe(false);
  await page.getByRole('heading', { name: 'p19' }).scrollIntoViewIfNeeded();
  await expect.poll(() => loaded.has('p19')).toBe(true);
});

async function delayOrders(page: Page) {
  let release!: () => void;
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    api,
    async (r) => {
      await pending;
      await r.fulfill({ json: result });
    },
    { times: 1 },
  );
  const started = page.waitForRequest(api);
  await panelCommand(page, 'orders', 'Обновить');
  const request = await started;
  return async () => {
    release();
    expect(await request.response()).toBeNull();
  };
}

test('@UX01.01 Ошибка сохраняет время и данные до успеха, смены публикации или отказа', async ({
  page,
}) => {
  await page.clock.install();
  await page.goto(path);
  const orders = page.getByRole('article').filter({ hasText: 'orders' });
  const data = orders.getByText('Поставка деталей');
  await expect(data).toBeVisible();
  const time = orders.locator('time');
  const first = await page.locator('time').getAttribute('datetime');
  expect(first).toBeTruthy();
  await page.getByLabel('Автообновление', { exact: true }).selectOption('1');
  await visibility(page, true);
  await page.clock.fastForward(61000);
  const refresh = page.getByRole('button', { name: 'Обновить текущие данные', exact: true });
  const failure = {
    ...result,
    panels: { orders: result.panels.pending, summary: result.panels.trend },
  };
  await page.route(
    api,
    (r) => (r.request().postDataJSON().panels.length ? r.fulfill({ json: failure }) : r.fallback()),
    { times: 2 },
  );
  await visibility(page, false);
  await expect(orders.getByRole('alert')).toContainText(result.panels.pending.error);
  await expect(data).toBeVisible();
  await expect(time).toHaveAttribute('datetime', first!);
  await expect(page.getByRole('img', { name: /Линейный график/ })).toBeVisible();
  await refresh.click();
  await expect(orders.getByRole('alert')).toHaveCount(0);
  await expect(page.locator('time')).not.toHaveAttribute('datetime', first!);
  const finish = await delayOrders(page);
  await page.route(api, (r) =>
    r.fulfill({ json: { ...failure, version: 2, name: 'Новая публикация' } }),
  );
  await refresh.click();
  await expect(page.getByRole('heading', { name: 'Новая публикация' })).toBeVisible();
  await expect(orders.getByRole('alert')).toBeVisible();
  await finish();
  await expect(time).toHaveCount(0);
  await expect(data).toHaveCount(0);
  await page.route(api, (r) => r.fulfill({ status: 403, json: {} }));
  await refresh.click();
  await expect(page.getByText('Недостаточно прав для этого действия.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Повторить загрузку' })).toHaveCount(0);
  await expect(page.getByRole('article')).toHaveCount(0);
});

test('@UX01.01 @UX03.03 После отзыва прав запоздалый результат не возвращается при новом открытии', async ({
  page,
}) => {
  await page.goto(path);
  const old = page.getByText('Поставка деталей');
  await expect(old).toBeVisible();
  const finish = await delayOrders(page);
  await page.route(api, (r) => r.fulfill({ status: 403, json: {} }), { times: 1 });
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Недостаточно прав для этого действия.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'К дашбордам' })).toBeVisible();
  await finish();
  await page.route(api, (r) =>
    r.fulfill({ json: { ...result, panels: { orders: result.panels.pending, summary: {} } } }),
  );
  await page.reload();
  const orders = page.getByRole('article').filter({ hasText: 'orders' });
  await expect(orders.getByRole('alert')).toBeVisible();
  await expect(old).toHaveCount(0);
  await expect(orders.locator('time')).toHaveCount(0);
});

test('смена устройства сохраняет вкладку и не запрашивает скрытые панели', async ({ page }) => {
  const loaded = new Set<string>();
  const responsive = {
    orders: {
      phone: { hidden: true },
      tablet: { layout: { x: 0, y: 0, w: 8, h: 4 } },
      desktop: { order: 1 },
    },
    pending: { tablet: { hidden: true } },
  };
  await page.route(api, (r) => {
    const ids: string[] = r.request().postDataJSON().panels;
    ids.forEach((id) => loaded.add(id));
    return r.fulfill({
      json: {
        ...result,
        items: [{ panel: 'orders' }, { panel: 'pending' }],
        responsive,
        panels: Object.fromEntries(ids.map((id) => [id, {}])),
      },
    });
  });
  const resize = (width: number) => page.setViewportSize({ width, height: 960 });
  const headings = page.getByRole('heading', { level: 3 });
  await resize(767);
  await page.goto(path);
  await expect(headings).toHaveText(['pending', 'summary']);
  await expect.poll(() => loaded.has('pending')).toBe(true);
  await page.getByRole('tab', { name: 'month' }).click();
  await expect.poll(() => loaded.has('trend')).toBe(true);
  expect(loaded.has('orders')).toBe(false);
  await resize(768);
  await expect(headings).toHaveText(['orders', 'trend']);
  await expect.poll(() => loaded.has('orders')).toBe(true);
  const cell = page.locator('[data-panel="orders"]').locator('..');
  await expect(cell).toHaveCSS('grid-column-end', 'span 8');
  // Явная сетка в корне не меняет автоматическую ширину панели вкладки.
  const trend = page.locator('[data-panel="trend"]');
  await expect
    .poll(() =>
      trend.evaluate(
        (el) => el.clientWidth / el.closest<HTMLElement>('[role=tabpanel]')!.clientWidth,
      ),
    )
    .toBeGreaterThan(0.9);
  loaded.clear();
  await page.getByRole('button', { name: 'Обновить текущие данные', exact: true }).click();
  await expect.poll(() => loaded.has('orders')).toBe(true);
  expect(loaded.has('pending')).toBe(false);
  await resize(1051);
  await expect(headings).toHaveText(['pending', 'orders', 'trend']);
  await resize(390);
  await expect(headings).toHaveText(['pending', 'trend']);
  await expect(page.getByRole('tab', { name: 'month', selected: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
});

test('Повтор панели и группы учитывает выбор, видимость и новые варианты', async ({ page }) => {
  let regions = ['Запад', 'Восток'];
  const loads: string[] = [];
  await page.route(api, (r) => {
    const { panels, values, repeat } = r.request().postDataJSON();
    const data = panels.map((id: string) => {
      expect(repeat.id).toBe('region');
      const text = id + ' / ' + repeat.value + ' / ' + values.text;
      loads.push(text);
      return [id, { visualization: { kind: 'table', columns: ['Отбор'], rows: [[text]] } }];
    });
    return r.fulfill({
      json: {
        ...result,
        repeat: { orders: 'region' },
        tabs: [
          {
            id: 'tab',
            items: [{ group: { id: 'g', repeat: 'region', collapsed: true, panels: ['a', 'b'] } }],
          },
        ],
        items: [{ panel: 'orders' }],
        filters: [
          { id: 'region', type: 'multi', scope: 'dashboard' },
          { id: 'text', type: 'text', scope: 'dashboard' },
        ],
        options: { region: regions },
        panels: Object.fromEntries(data),
      },
    });
  });
  await page.goto(path + '?filters=' + encodeURIComponent(JSON.stringify({ text: 'чай' })));
  await expect(page.getByText('orders / Запад / чай')).toBeVisible();
  await expect(page.getByText('orders / Восток / чай')).toBeVisible();
  expect(loads.every((s) => s.startsWith('orders'))).toBe(true);
  await page.getByText('g · Запад').press('Enter');
  for (const id of ['a', 'b']) await expect(page.getByText(id + ' / Запад / чай')).toBeVisible();
  expect(loads).not.toContain('a / Восток / чай');
  regions = ['Север', 'Запад'];
  await page.getByRole('button', { name: 'Обновить текущие данные', exact: true }).click();
  await expect(page.getByText('orders / Север / чай')).toBeVisible();
  await expect(page.getByText('orders / Восток / чай')).toHaveCount(0);
  await expect(page.getByText('a / Запад / чай')).toBeVisible();
  await page.getByRole('button', { name: /^Фильтры/ }).click();
  await page.getByLabel('region', { exact: true }).selectOption(['Север']);
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(page.getByRole('heading', { level: 3 })).toHaveText(['orders · Север']);
  await expect(page.getByText('orders / Север / чай')).toBeVisible();
  await page.goto(path + '?panel=b');
  await expect(page.getByRole('heading', { name: 'b · Север' })).toBeFocused();
});

test('Автообновление заново загружает вернувшийся вариант', async ({ page }) => {
  await page.clock.install();
  let city = 'Омск',
    count = 0;
  await page.route(api, (r) => {
    const { repeat } = r.request().postDataJSON();
    const panels = repeat
      ? {
          orders: {
            visualization: {
              kind: 'table',
              columns: ['Город'],
              rows: [[repeat.value + ' ' + ++count]],
            },
          },
        }
      : {};
    return r.fulfill({
      json: {
        ...result,
        items: [{ panel: 'orders' }],
        tabs: [],
        repeat: { orders: 'city' },
        filters: [{ id: 'city', type: 'single', scope: 'dashboard' }],
        options: { city: [city] },
        panels,
      },
    });
  });
  await page.goto(path);
  await expect(page.getByText('Омск 1')).toBeVisible();
  await panelCommand(page, 'orders · Омск', 'Выкл.');
  await page.getByLabel('Автообновление', { exact: true }).selectOption('1');
  city = 'Пермь';
  await page.clock.fastForward(61000);
  await expect(page.getByText('Пермь 2')).toBeVisible();
  await panelCommand(page, 'orders · Пермь', 'Выкл.');
  city = 'Омск';
  await page.clock.fastForward(61000);
  await expect(page.getByText('Омск 3')).toBeVisible();
});

function showViews(page: Page, views: Record<string, unknown>) {
  return showPanels(
    page,
    Object.fromEntries(Object.entries(views).map(([id, visualization]) => [id, { visualization }])),
  );
}

async function showPanels(page: Page, views: Record<string, unknown>) {
  await page.route(api, (route) => {
    const { panels }: { panels: string[] } = route.request().postDataJSON();
    return route.fulfill({
      json: {
        ...result,
        tabs: [],
        items: Object.keys(views).map((panel) => ({ panel })),
        panels: Object.fromEntries(Object.entries(views).filter(([id]) => panels.includes(id))),
      },
    });
  });
  await page.goto(path);
}

test('Показатели различают пороги, ноль и отсутствие данных', async ({ page }) => {
  const limits = { label: 'Продажи', warning: 0, critical: 10 };
  const views = {
    stat: { ...limits, kind: 'stat', value: -1 },
    kpi: { ...limits, kind: 'kpi', value: 0, delta: -5 },
    gauge: { ...limits, kind: 'gauge', value: 10, min: 0, max: 100 },
    bar: { ...limits, kind: 'bar_gauge', value: 20, min: -10, max: 10 },
    trend: { ...limits, kind: 'sparkline', value: 0, values: [5, null, 0, null] },
    empty: { ...limits, kind: 'stat', value: null },
  };
  await showViews(page, views);
  const panel = (key: keyof typeof views) => page.locator('[data-panel="' + key + '"]');
  await expect(panel('stat').getByText('В норме')).toBeVisible();
  await expect(panel('kpi').getByText('Предупреждение', { exact: true })).toBeVisible();
  await expect(panel('kpi')).toContainText('Изменение −5');
  await expect(panel('gauge').getByText('Критично', { exact: true })).toBeVisible();
  await expect(panel('gauge')).toContainText('Критично ≥ 10');
  await expect(panel('bar').getByRole('meter')).toHaveAttribute('aria-valuenow', '10');
  await expect(panel('bar').getByText('20', { exact: true })).toBeVisible();
  await panel('trend').scrollIntoViewIfNeeded();
  await expect(panel('trend').getByRole('img')).toBeVisible();
  await expect(panel('empty')).toContainText('Нет данных');
  await expect(panel('empty')).not.toContainText('Предупреждение');
  await accountAction(page, 'Светлая');
  await page.setViewportSize({ width: 360, height: 800 });
  await expect(panel('gauge').getByRole('meter')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
});

test('Графики сохраняют легенду и доступ к значениям в обеих темах', async ({ page }) => {
  const points = [
    { x: 'Восток', position: 0, y: 1 },
    { x: 'Запад', position: 1, y: 3 },
  ];
  const series = [
    { as: 'bar', label: 'Факт', points },
    { as: 'line', label: 'План', points: points.map((p) => ({ ...p, y: 2 })) },
  ];
  await showViews(page, {
    combo: { kind: 'combo', series },
    doughnut: { kind: 'doughnut', label: 'Продажи', points },
    area: { kind: 'area', series: series.map((s) => ({ ...s, as: 'area' })) },
    bar: { kind: 'bar', series: series.map((s) => ({ ...s, as: 'bar' })) },
    pie: { kind: 'pie', label: 'Продажи', points },
  });
  const combo = page.locator('[data-panel="combo"]');
  await expect(combo.getByRole('listitem')).toHaveText([/Факт/, /План/]);
  await expect(page.locator('[data-panel="doughnut"]').getByRole('listitem')).toHaveText([
    /Сектор.*Восток/,
    /Сектор.*Запад/,
  ]);
  await expect(page.locator('[data-panel] canvas')).toHaveCount(5);
  await checkThemes(page, combo.getByRole('list'), '04017');
  await combo.locator('summary').press('Enter');
  await expect(combo.getByRole('cell')).toHaveText(['Восток', '1', '2', 'Запад', '3', '2']);
});

test('Иерархия, потоки и каскад доступны в опубликованном дашборде', async ({ page }) => {
  const errors: Error[] = [];
  page.on('pageerror', (error) => errors.push(error));
  await showViews(page, {
    treemap: {
      kind: 'treemap',
      columns: ['Регион', 'Канал', 'Заказы'],
      samples: [
        ['Восток', 'Доставка', 5],
        ['Восток', 'Самовывоз', 3],
        ['Запад', 'Доставка', 4],
      ],
    },
    sankey: {
      kind: 'sankey',
      columns: ['Откуда', 'Куда', 'Заказы'],
      samples: [
        ['Сайт', 'Склад', 8],
        ['Магазин', 'Склад', 4],
        ['Склад', 'Доставка', 9],
        ['Склад', 'Самовывоз', 3],
      ],
    },
    waterfall: {
      kind: 'waterfall',
      columns: ['Этап', 'Изменение', 'Накопленная сумма'],
      samples: [
        ['Продажи', 5, 5],
        ['Расходы', -8, -3],
        ['Возвраты', 1, -2],
      ],
    },
  });
  await expect(page.locator('[data-panel] canvas')).toHaveCount(3);
  const waterfall = page.locator('[data-panel="waterfall"]');
  await checkThemes(page, waterfall.getByRole('img'), '04019');
  await waterfall.locator('summary').press('Enter');
  await expect(waterfall.getByRole('cell')).toHaveText([
    'Продажи',
    '5',
    '5',
    'Расходы',
    '-8',
    '-3',
    'Возвраты',
    '1',
    '-2',
  ]);
  expect(errors).toEqual([]);
});

test('Распределения показывают интервалы и значения без наведения', async ({ page }) => {
  const errors: Error[] = [];
  page.on('pageerror', (error) => errors.push(error));
  await showViews(page, {
    histogram: {
      kind: 'histogram',
      columns: ['От', 'До', 'Частота'],
      samples: [
        [-2, 0, 1],
        [0, 2, 3],
      ],
    },
    scatter: {
      kind: 'scatter',
      columns: ['Дни', 'Заказы'],
      samples: [
        [0, 2],
        [1, 5],
        [10, 4],
      ],
    },
    bubble: {
      kind: 'bubble',
      columns: ['Дни', 'Заказы', 'Сумма'],
      samples: [
        [0, 4, 0],
        [1, 2, 5],
        [10, 3, 12],
      ],
    },
    heatmap: {
      kind: 'heatmap',
      columns: ['Месяц', 'Город', 'Заказы'],
      samples: [
        ['Май', 'Омск', 0],
        ['Май', 'Пермь', 10],
        ['Июнь', 'Омск', 4],
      ],
    },
    boxplot: {
      kind: 'boxplot',
      columns: ['Город', 'Минимум', 'Q1', 'Медиана', 'Q3', 'Максимум'],
      samples: [
        ['Омск', 1, 2, 4, 5, 8],
        ['Пермь', 0, 1, 2, 4, 6],
      ],
    },
  });
  await expect(page.locator('[data-panel] canvas')).toHaveCount(5);
  const histogram = page.locator('[data-panel="histogram"]');
  await checkThemes(page, histogram.getByRole('img'), '04018');
  await histogram.locator('summary').press('Enter');
  await expect(histogram.getByRole('cell')).toHaveText(['-2', '0', '1', '0', '2', '3']);
  expect(errors).toEqual([]);
});

async function checkThemes(page: Page, target: Locator, cardNumber: string) {
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    for (const [width, height] of [
      [1920, 1080],
      [1280, 720],
      [768, 1024],
      [360, 800],
    ] as const) {
      await page.setViewportSize({ width, height });
      await expect(target).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      if (process.env.PRISM_SCREENSHOTS)
        await page.screenshot({
          path: '/tmp/' + cardNumber + 'viewer' + theme + width + '.png',
          fullPage: true,
        });
    }
  }
}

test('Сводная таблица и пороги читаются в обеих темах', async ({ page }) => {
  await showViews(page, {
    pivot: {
      kind: 'pivot',
      columns: ['Регион', 'Январь', 'Февраль', 'Март', 'Итого'],
      rows: [
        ['Восток', '5', '−1', '0', '4'],
        ['Запад', '—', '4', '—', '4'],
        ['Итого', '5', '3', '0', '8'],
      ],
    },
    orders: {
      kind: 'conditional_table',
      columns: ['Регион', 'Заказы'],
      rows: [
        ['Восток', '0'],
        ['Запад', '10'],
        ['Север', '—'],
      ],
      column: 1,
      statuses: ['warning', 'critical', 'missing'],
      warning: 0,
      critical: 10,
    },
    empty: { kind: 'pivot', columns: [], rows: [] },
  });
  const pivot = page.locator('[data-panel="pivot"]');
  await expect(pivot.getByRole('row').last().locator('th, td')).toHaveText([
    'Итого',
    '5',
    '3',
    '0',
    '8',
  ]);
  await expect(page.getByRole('cell', { name: /Предупреждение/ })).toBeVisible();
  await expect(page.getByRole('cell', { name: /Критично/ })).toBeVisible();
  await expect(page.locator('[data-panel="empty"]')).toContainText('Нет данных');
  await checkThemes(page, pivot.getByRole('table'), '04020');
});

test('Пересечения временных панелей видны в обеих темах', async ({ page }) => {
  const start = Date.UTC(2026, 11, 28, 23);
  const hour = 3600000;
  const intervals = [
    { label: 'Сбор данных', start, end: start + 3 * hour },
    { label: 'Проверка', start: start + hour, end: start + 2 * hour },
  ];
  const time = { time_zone: 'UTC', intervals };
  await showViews(page, {
    timeline: { ...time, kind: 'timeline' },
    gantt: { ...time, kind: 'gantt' },
    history: {
      ...time,
      kind: 'state_history',
      intervals: intervals.map((i) => ({ ...i, label: 'Почта', state: i.label })),
    },
    calendar: {
      ...time,
      kind: 'calendar',
      intervals: intervals.map((i, n) => ({
        ...i,
        days: n ? ['2026-12-29'] : ['2026-12-28', '2026-12-29'],
      })),
    },
    empty: { kind: 'timeline', time_zone: 'UTC', intervals: [] },
  });
  const region = (name: string) => page.getByRole('region', { name });
  await expect(region('Временная шкала').locator('tbody tr')).toHaveCount(2);
  const gantt = region('Диаграмма Ганта');
  await expect(gantt).toContainText('3 ч');
  await expect(region('История состояний').getByText('Почта')).toHaveCount(2);
  const day = region('Календарь').locator('td:has(time[datetime="2026-12-29"])');
  await expect(day).toContainText('Сбор данных');
  await expect(day).toContainText('Проверка');
  await expect(page.locator('[data-panel="empty"]')).toContainText('Нет данных');
  await checkThemes(page, gantt, '04021');
  for (const name of ['Временная шкала', 'Диаграмма Ганта', 'История состояний']) {
    expect(await region(name).evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  }
  const calendar = region('Календарь');
  await calendar.press('ArrowRight');
  await expect.poll(() => calendar.evaluate((el) => el.scrollLeft)).toBeGreaterThan(0);
});

test('@UX02.09 Карта, точки и регионы читаются без наведения в обеих темах', async ({ page }) => {
  const coordinates = ['Долгота', 'Широта'];
  await showViews(page, {
    sites: {
      kind: 'map',
      columns: [...coordinates, 'Офис'],
      samples: [
        [37.62, 55.75, 'Москва'],
        [-58.38, -34.6, 'Буэнос-Айрес'],
      ],
    },
    points: {
      kind: 'geo_points',
      columns: [...coordinates, 'Заявки'],
      samples: [
        [37, 55, 0],
        [37, 55, 10],
        [-118, 34, 4],
      ],
    },
    regions: {
      kind: 'geo_regions',
      columns: ['Страна', 'Продажи'],
      samples: [
        ['DE', 0],
        ['FR', 5],
        ['BR', 60],
      ],
    },
    empty: { kind: 'geo_points', columns: [], samples: [] },
  });
  const sites = page.locator('[data-panel="sites"]');
  await expect(sites.getByRole('row').last().locator('td')).toHaveText([
    '2',
    '-58.38',
    '-34.6',
    'Буэнос-Айрес',
  ]);
  await expect(page.locator('[data-panel="points"] tbody td:last-child')).toHaveText([
    '0',
    '10',
    '4',
  ]);
  const regions = page.locator('[data-panel="regions"]');
  await expect(regions.getByRole('img', { name: 'Регионы' })).toBeVisible();
  await expect(regions.locator('tbody td:last-child')).toHaveText(['0', '5', '60']);
  await expect(page.locator('[data-panel="empty"]')).toContainText('Нет данных');
  await checkThemes(page, sites.getByRole('img'), '04022');
  await page.emulateMedia({ forcedColors: 'active', colorScheme: 'dark' });
  await expect(sites.locator('text').first()).toHaveCSS('fill', 'rgb(255, 255, 255)');
  await expect(regions.locator('[data-code="DE"]')).toHaveCSS('stroke', 'rgb(0, 0, 0)');
  async function fillCount(elements: Locator) {
    return elements.evaluateAll(
      (nodes) => new Set(nodes.map((n) => getComputedStyle(n).fill)).size,
    );
  }
  expect(
    await fillCount(
      regions.locator('[data-code="DE"], [data-code="FR"], [data-code="BR"], [data-code="US"]'),
    ),
  ).toBe(4);
  expect(await fillCount(page.locator('[data-panel="points"] svg[role="img"] circle'))).toBe(3);
  await expect(regions.locator('[data-code="US"]')).toHaveCSS('fill', 'rgb(0, 0, 0)');
});

test('Длинная таблица точек прокручивается внутри панели с клавиатуры', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await showViews(page, {
    points: {
      kind: 'geo_points',
      columns: ['Долгота', 'Широта', 'Заявки'],
      samples: Array.from({ length: 100 }, (_, i) => [i, 0, i]),
    },
  });
  const scroll = page.locator('[data-panel="points"] [tabindex="0"]:has(> table)');
  await scroll.press('End');
  await expect.poll(() => scroll.evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
});

test('Статика сохраняет переносы и безопасную разметку при ошибке соседней панели', async ({
  page,
}) => {
  const requests: string[] = [];
  await page.route('https://example.org/**', (route) => {
    requests.push(route.request().url());
    return route.abort();
  });
  await showPanels(page, {
    note: { static: { kind: 'text', content: 'План продаж\nза декабрь' } },
    summary: {
      static: {
        kind: 'markdown',
        content:
          '# Итоги\n**Важно**\n<img src="https://example.org/pixel"> [x](javascript:alert(1))',
      },
    },
    help: {
      static: { kind: 'link', label: 'Методика расчёта', content: 'https://example.org/help' },
    },
    line: { static: { kind: 'divider' } },
    logo: {
      static: {
        kind: 'image',
        label: 'Метка',
        content:
          'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=',
      },
    },
    orders: { error: 'Не удалось получить данные панели.' },
  });
  const panel = (key: string) => page.locator('[data-panel="' + key + '"]');
  await expect(panel('note').getByText('План продаж')).toHaveCSS('white-space', 'pre-wrap');
  await expect(panel('summary').locator('strong')).toHaveText('Важно');
  await expect(panel('summary').locator('img, a')).toHaveCount(0);
  await expect(panel('line').getByRole('separator')).toBeVisible();
  const image = page.getByRole('img', { name: 'Метка' });
  await panel('logo').scrollIntoViewIfNeeded();
  await expect(image).toHaveJSProperty('naturalWidth', 1);
  await panel('orders').scrollIntoViewIfNeeded();
  await expect(panel('orders')).toContainText('Не удалось получить данные панели.');
  const link = page.getByRole('link', { name: 'Методика расчёта' });
  await link.focus();
  await expect(link).toBeFocused();
  await checkThemes(page, link, '04023');
  expect(requests).toEqual([]);
});

test('Специализированные панели переносят длинные значения в обеих темах', async ({ page }) => {
  const token = 'ab90'.repeat(90) + 'конец';
  await showViews(page, {
    journal: {
      kind: 'logs',
      columns: ['ts', 'level', 'msg'],
      rows: [['12:30', 'WARN', 'Повтор запроса\n' + token]],
    },
    payload: {
      kind: 'json',
      columns: ['body'],
      rows: [[JSON.stringify({ result: [{ id: token, ok: false }] }, null, 2)]],
    },
    history: {
      kind: 'events',
      columns: ['ts', 'event'],
      rows: [
        ['12:30', 'Перезапуск'],
        ['12:30', 'Загрузка завершена'],
      ],
    },
    services: {
      kind: 'service_status',
      columns: ['name', 'state'],
      rows: [
        ['Почта', 'Задержка'],
        ['Каталог', 'Работает'],
      ],
    },
    empty: { kind: 'json', columns: ['body'], rows: [] },
  });
  const panel = (key: string) => page.locator('[data-panel="' + key + '"]');
  await expect(panel('history')).toContainText(/Перезапуск.*Загрузка завершена/s);
  await expect(panel('services')).toContainText(/Почта.*Задержка.*Каталог.*Работает/s);
  await expect(panel('empty')).toContainText('Нет данных');
  await checkThemes(page, panel('journal'), '04024');
  for (const id of ['journal', 'payload']) {
    await expect(panel(id)).toContainText(token);
    expect(await panel(id).evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  }
});

test('Действия графика и серии доступны на клавиатуре и на секторе после нулевого', async ({
  page,
}) => {
  const points = [
    { x: 'Май', position: 0, y: 0 },
    { x: 'Июнь', position: 1, y: 45 },
  ];
  const orders = {
    visualization: {
      kind: 'combo',
      series: [
        { label: 'План', as: 'line', points },
        { label: 'Факт', as: 'bar', points },
      ],
    },
    actions: [
      { kind: 'tab', target: 'month' },
      { series: 'Факт', kind: 'details' },
    ],
  };
  const summary = {
    visualization: { kind: 'pie', label: 'Сумма', points },
    actions: [{ kind: 'details' }],
  };
  await page.route(api, (r) =>
    r.fulfill({ json: { ...result, panels: { ...result.panels, orders, summary } } }),
  );
  await page.goto(path);
  const pie = page.locator('[data-panel="summary"] canvas');
  await expect(pie).toBeVisible();
  const dialog = page.getByRole('dialog');
  await expect(async () => {
    await pie.click({ timeout: 1000 });
    await expect(dialog).toContainText('Июнь', { timeout: 500 });
  }).toPass({ timeout: 5000 });
  await page.keyboard.press('Escape');
  await page.locator('[data-panel="orders"] summary').press('Enter');
  const buttons = page.getByRole('button', { name: '45', exact: true });
  await checkThemes(page, buttons.last(), '04025');
  await buttons.last().press('Enter');
  await expect(dialog).toContainText('Факт');
  await expect(dialog).toContainText('Июнь');
  await dialog.getByRole('button').press('Enter');
  await expect(buttons.last()).toBeFocused();
  await buttons.first().click();
  await expect(page.getByRole('tab', { name: 'month', selected: true })).toBeVisible();
});

test('Действия ячейки передают только выбранные параметры фильтру, дашборду и отчёту', async ({
  page,
}) => {
  const target = '00000000-0000-4000-8000-000000000003';
  const columns = ['Регион', 'Количество', 'Код', 'Сайт', 'Ошибка', 'Данные'];
  const orders = {
    visualization: {
      kind: 'table',
      columns,
      rows: [['Юг', '1 234,50', '9 007 199 254 740 990', 'Справка', 'Нет поля', 'Исследовать']],
    },
    data: {
      columns: columns.map((name, i) => ({
        name,
        type: i === 1 ? 'number' : i === 2 ? 'integer' : 'string',
      })),
      rows: [['Юг', 1234.5, 'exactInteger', 'Справка', 'Нет поля', 'Исследовать']],
    },
    actions: [
      { column: 'Регион', kind: 'filter', params: { region: 'Регион' } },
      { column: 'Количество', kind: 'dashboard', target, params: { n: 'Количество' } },
      { column: 'Код', kind: 'report', target, params: { code: 'Код' } },
      { column: 'Сайт', kind: 'url', url: 'https://example.org/' },
      { column: 'Ошибка', kind: 'filter', params: { region: 'Город' } },
      { column: 'Данные', kind: 'explore' },
    ],
  };
  const board = { ...result, items: [{ panel: 'orders' }], tabs: [], panels: { orders } };
  await page.route(api, (r) =>
    r.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({
        ...board,
        filters: ['region', 'year'].map((id) => ({ id, type: 'text', scope: 'dashboard' })),
      }).replace('"exactInteger"', '9007199254740993'),
    }),
  );
  await page.route('**/api/v1/dashboards/' + target + '/view', (r) =>
    r.fulfill({ json: { ...board, filters: [{ id: 'n', type: 'number', scope: 'dashboard' }] } }),
  );
  await page.route('**/api/v1/reports/' + target, (r) =>
    r.fulfill({
      json: {
        id: target,
        revision: 2,
        name: 'sales',
        title: 'Продажи',
        active: true,
        ...readerRights,
        uses_period: false,
        live_enabled: true,
        cache_ttl_minutes: 10,
        parameters: [
          { name: 'code', title: 'Код', type: 'integer', required: true, has_options: false },
        ],
        outputs: [{ node_id: 'sales', title: 'Сводка', formats: ['html'], dashboard: true }],
      },
    }),
  );
  await page.addInitScript(() => {
    window.open = (...args) => {
      document.title = JSON.stringify(args);
      return null;
    };
  });
  await page.goto(path + '?' + new URLSearchParams({ filters: JSON.stringify({ year: '2026' }) }));
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click();
  const filters = () => JSON.parse(new URL(page.url()).searchParams.get('filters')!);
  await click('Нет поля');
  await expect(page.getByRole('dialog')).toContainText('Действие недоступно');
  await click('Закрыть');
  await click('Справка');
  await expect(page).toHaveTitle(
    JSON.stringify(['https://example.org/', '_blank', 'noopener,noreferrer']),
  );
  await click('Юг');
  await expect.poll(filters).toEqual({ region: 'Юг', year: '2026' });
  await click('1 234,50');
  await expect(page).toHaveURL(new RegExp(target + '[?]filters'));
  expect(filters()).toEqual({ n: 1234.5 });
  await page.goBack();
  await click('9 007 199 254 740 990');
  await expect(page).toHaveURL('/reports/' + target);
  await expect(page.getByLabel('Код', { exact: false }).first()).toHaveValue('9007199254740993');
});

test('Отсутствующий вариант не меняет фильтры, сводная передаёт точную сумму', async ({ page }) => {
  const orders = {
    visualization: { kind: 'pivot', columns: ['Регион', 'Итого'], rows: [['Юг', '12,5']] },
    actions: [
      { kind: 'filter', column: 'Регион', params: { region: 'Регион' } },
      { kind: 'filter', column: 'Итого', params: { amount: 'Итого' } },
    ],
  };
  await page.route(api, (r) =>
    r.fulfill({
      json: {
        ...result,
        items: [{ panel: 'orders' }],
        tabs: [],
        panels: { orders },
        filters: [
          { id: 'region', type: 'single', scope: 'dashboard' },
          { id: 'amount', type: 'range', scope: 'dashboard' },
        ],
        options: { region: ['Север'] },
      },
    }),
  );
  await page.goto(path);
  await page.getByRole('button', { name: /^Фильтры/ }).click();
  await expect(page.getByRole('option', { name: 'Север' })).toBeAttached();
  await page.getByRole('button', { name: 'Юг' }).click();
  await expect(page.getByRole('dialog')).toContainText('Действие недоступно');
  await page.keyboard.press('Escape');
  await expect(page).toHaveURL(path);
  await page.getByRole('button', { name: '12,5' }).click();
  await expect
    .poll(() => new URL(page.url()).searchParams.get('filters'))
    .toBe('{"amount":[12.5,12.5]}');
});

test('Календарная точка передаёт день в часовом поясе графика', async ({ page }) => {
  const orders = {
    visualization: {
      kind: 'line',
      label: 'План',
      date_only: true,
      time_zone: 'Europe/Moscow',
      points: [{ x: '02.01.2026', position: Date.parse('2026-01-01T23:30:00Z'), y: 23 }],
    },
    actions: [{ kind: 'filter', params: { day: 'x' } }],
  };
  await page.route(api, (r) =>
    r.fulfill({
      json: {
        ...result,
        items: [{ panel: 'orders' }],
        tabs: [],
        panels: { orders },
        filters: [{ id: 'day', type: 'period', scope: 'dashboard' }],
      },
    }),
  );
  await page.goto(path);
  await page.locator('[data-panel="orders"] summary').press('Enter');
  await page.getByRole('button', { name: '23', exact: true }).click();
  await expect
    .poll(() => new URL(page.url()).searchParams.get('filters'))
    .toBe('{"day":["2026-01-02","2026-01-02"]}');
});

test('@UX02.02 На телефоне дополнительные команды открываются одним меню', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 320 });
  await page.route(api, (r) =>
    r.fulfill({
      json: {
        ...result,
        name: 'Выручка за квартал '.repeat(8),
        allow_export: true,
        export_panels: ['orders'],
      },
    }),
  );
  await page.goto(path);
  await expect(page.getByRole('link', { name: 'К дашбордам' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Обновить текущие данные' })).toBeVisible();
  const menu = page.getByRole('button', { name: 'Меню дашборда' });
  const tv = page.getByRole('button', { name: 'Режим телевизора' });
  await expect(tv).toBeHidden();
  await menu.press('Enter');
  await expect(tv).toBeVisible();
  await tv.focus();
  await expect(tv).toBeInViewport({ ratio: 1 });
  await expect(page.getByRole('button', { name: 'Скачать', exact: true })).toBeVisible();
  await page.getByLabel('Автообновление', { exact: true }).focus();
  await page.keyboard.press('Escape');
  await expect(menu).toBeFocused();
  await expect(tv).toBeHidden();
});

async function panelCommand(page: Page, panel: string, name: string) {
  await page.getByRole('button', { name: 'Меню панели ' + panel, exact: true }).press('Enter');
  await page.getByRole('menuitem', { name, exact: true }).press('Enter');
}

test('@UX02.03 Общее время и индивидуальные состояния шести панелей', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.clock.install();
  const names = [
    'Заказы',
    'Динамика оплаченных заказов после отмен и возвратов в этом месяце',
    'Продажи',
    'Остатки',
    'Спрос',
    'План',
  ];
  await showViews(
    page,
    Object.fromEntries(names.map((name) => [name, result.panels.trend.visualization])),
  );
  const charts = page.getByRole('img', { name: /Линейный график/ });
  await expect(charts).toHaveCount(6);
  await page.evaluate(() => document.fonts.ready);
  const tops = await charts.evaluateAll((nodes) => nodes.map((n) => n.getBoundingClientRect().top));
  expect(tops.slice(0, 3)).toEqual(Array(3).fill(tops[0]));
  expect(tops.slice(3)).toEqual(Array(3).fill(tops[3]));
  await expect(page.locator('time')).toHaveCount(1);
  await expect(page.locator('article select, article time')).toHaveCount(0);
  await page.getByLabel('Автообновление', { exact: true }).selectOption('1');
  const menu = page.getByRole('button', { name: 'Меню панели Заказы' });
  await menu.press('Enter');
  await expect(page.getByRole('menuitem', { name: 'Скачать данные' })).toHaveCount(0);
  await expect(page.getByRole('menuitem', { name: 'Общий выбрано' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(menu).toBeFocused();
  await panelCommand(page, 'Заказы', '5 мин');
  const panels = page.getByRole('article');
  await expect(panels.first()).toContainText('5 мин');
  await panelCommand(page, 'Заказы', 'Выкл.');
  await expect(panels.first()).toContainText('Выкл.');
  await panelCommand(page, 'Заказы', 'Общий');
  await expect(panels.first()).not.toContainText('Выкл.');
  await page.clock.fastForward(2000);
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(api, async (r) => {
    const [key] = r.request().postDataJSON().panels;
    if (key === names[1]) await wait;
    return r.fulfill({
      json: {
        ...result,
        panels: { [key]: key === names[2] ? result.panels.pending : result.panels.trend },
      },
    });
  });
  await panelCommand(page, names[1]!, 'Обновить');
  await expect(panels.nth(1)).toContainText('Обновляем');
  await panelCommand(page, 'Продажи', 'Обновить');
  await expect(panels.nth(2).getByRole('alert')).toBeVisible();
  const old = await panels.nth(2).locator('time').getAttribute('datetime');
  release();
  await expect(panels.nth(1)).toHaveAttribute('aria-busy', 'false');
  await expect(page.locator('article time')).toHaveCount(6);
  await expect(panels.nth(1).locator('time')).not.toHaveAttribute('datetime', old!);
});

test('@UX02.07 Разворот освобождает место и возвращает фокус на телефоне', async ({ page }) => {
  const name = 'Продажи магазинов центрального региона за декабрь по городам и направлениям';
  await page.route(api, (r) => r.fulfill({ json: { ...result, name } }));
  await page.goto(path);
  const menu = page.getByLabel('Меню дашборда');
  const panel = page.locator('[data-panel="orders"]');
  for (const width of [360, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await expect(menu).toBeVisible();
    const top = await panel.evaluate((e) => e.getBoundingClientRect().top);
    await menu.click();
    await page.getByRole('button', { name: 'На весь экран' }).click();
    const exit = page.getByRole('button', { name: 'Выйти из полноэкранного режима' });
    await expect(exit).toHaveText('Выйти');
    await expect(menu).toBeHidden();
    await expect(exit).toBeInViewport({ ratio: 1 });
    expect(await panel.evaluate((e) => e.getBoundingClientRect().top)).toBeLessThan(200);
    expect(await panel.evaluate((e) => e.getBoundingClientRect().top)).toBeLessThan(top);
    if (width === 360) await exit.click();
    else await page.keyboard.press('Escape');
    await expect(menu).toBeFocused();
    await expect(panel).toBeInViewport();
  }
});

for (const width of [1280, 1920]) {
  test('@UX02.07 Телевизор сохраняет срез и время при сбое ' + width, async ({ page }) => {
    await page.clock.install();
    await page.setViewportSize({ width, height: (width * 9) / 16 });
    const cities = ['Рязань', 'Москва', 'Казань'];
    const board = {
      ...result,
      items: [{ panel: 'total' }, { panel: 'orders' }],
      tabs: [],
      filters: [
        { id: 'city', type: 'multi', scope: 'dashboard', exclude: ['orders'] },
        { id: 'period', type: 'period', scope: 'dashboard' },
      ],
      options: { city: cities },
      panels: {
        total: { visualization: { kind: 'stat', value: 780, label: 'Выручка, ₽' } },
        orders: { visualization: { kind: 'stat', value: -1250000.4, label: 'Сумма, ₽' } },
      },
    };
    await page.route(api, (r) => r.fulfill({ json: board }));
    const open = (city: string[]) =>
      page.goto(
        path +
          '?filters=' +
          encodeURIComponent(JSON.stringify({ city, period: ['2026-12-01', '2026-12-31'] })),
      );
    await open(['Рязань']);
    const total = page.locator('[data-panel="total"]');
    const orders = page.locator('[data-panel="orders"]');
    const tv = page.getByRole('button', { name: 'Режим телевизора' });
    await expect(total.locator('strong')).toHaveText('780');
    await page.getByLabel('Автообновление', { exact: true }).selectOption('1');
    const city = page.getByLabel('city', { exact: true });
    await city.selectOption(['Москва']);
    await tv.click();
    await expect(total).toContainText('Рязань');
    await expect(total).not.toContainText('Москва');
    await expect(total).toContainText('2026-12-31');
    await expect(orders).not.toContainText('Рязань');
    expect(
      await total.locator('strong').evaluate((e) => parseFloat(getComputedStyle(e).fontSize)),
    ).toBeGreaterThan(100);
    await expect(orders.locator('strong')).toBeInViewport({ ratio: 1 });
    expect(
      await orders
        .locator('strong')
        .evaluate(
          (e) => e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight),
        ),
    ).toBeLessThan(1.1);
    const first = await page.locator('time').first().getAttribute('datetime');
    let release!: () => void;
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(
      api,
      async (r) => {
        await pending;
        await r.fulfill({
          json: { ...board, panels: { ...board.panels, total: result.panels.pending } },
        });
      },
      { times: 1 },
    );
    await page.clock.fastForward(61000);
    await expect(total).toContainText('Обновляем');
    release();
    await expect(total.getByRole('alert')).toBeVisible();
    await expect(total.locator('strong')).toHaveText('780');
    await expect(total.locator('time')).toHaveAttribute('datetime', first!);
    await page.clock.fastForward(61000);
    await expect(total.getByRole('alert')).toHaveCount(0);
    await expect(page.locator('time').first()).not.toHaveAttribute('datetime', first!);
    await page.keyboard.press('Escape');
    await expect(tv).toBeFocused();
    await expect(city).toHaveValues(['Москва']);
    await open(cities);
    await tv.click();
    await expect(total).toContainText('Рязань, Москва и ещё 1');
    await page.getByLabel('Предпросмотр телевизора').selectOption(width === 1280 ? '1920' : '1280');
    await expect(total.locator('strong')).toBeInViewport({ ratio: 1 });
  });
}

test('@UX02.07 Предпросмотр увеличивает график в сетке и сохраняет пустую панель', async ({
  page,
}) => {
  const board = {
    ...result,
    items: [{ panel: 'trend' }, { panel: 'summary' }],
    tabs: [],
    layout: { trend: { x: 0, y: 0, w: 6, h: 4 }, summary: { x: 6, y: 0, w: 6, h: 4 } },
  };
  await page.route(api, (r) => r.fulfill({ json: board }));
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto(path);
  const plot = page.getByRole('img', { name: /Линейный график/ });
  await expect(plot).toBeVisible();
  const height = () => plot.evaluate((e) => e.getBoundingClientRect().height);
  const normal = await height();
  await page.getByRole('button', { name: 'Режим телевизора' }).click();
  const preview = page.getByLabel('Предпросмотр телевизора');
  await preview.selectOption('1280');
  await expect(page.getByText('Нет данных', { exact: true })).toBeInViewport();
  const small = await height();
  expect(small).toBeGreaterThan(normal);
  await preview.selectOption('1920');
  expect(await height()).toBeGreaterThan(small);
  await expect(plot).toBeInViewport({ ratio: 1 });
});

test('@UX02.07 График вкладки растёт с окном, Escape после прокрутки возвращает к команде', async ({
  page,
}) => {
  const items = Array.from({ length: 8 }, (_, i) => ({ panel: 'line' + i }));
  const panels = Object.fromEntries(items.map(({ panel }) => [panel, result.panels.trend]));
  await page.route(api, (r) =>
    r.fulfill({
      json: {
        ...result,
        items: [],
        tabs: [
          { id: 'Обзор', items: [items[0]] },
          { id: 'Все', items },
        ],
        panels,
      },
    }),
  );
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.goto(path);
  const tv = page.getByRole('button', { name: 'Режим телевизора' });
  await tv.click();
  const plot = page.getByRole('img', { name: /Линейный график/ }).first();
  await expect(plot).toBeVisible();
  expect(await plot.evaluate((e) => e.getBoundingClientRect().height)).toBeGreaterThan(300);
  await page.getByRole('tab', { name: 'Все' }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await page.keyboard.press('Escape');
  const menu = page.getByLabel('Меню дашборда');
  await expect(menu).toBeFocused();
  await expect(menu).toBeInViewport();
  await expect(page.getByRole('tab', { name: 'Все', selected: true })).toBeVisible();
});

test.describe('@UX02.08 Касание и поворот', () => {
  test.use({ hasTouch: true, viewport: { width: 360, height: 800 } });
  const cities = ['Казань', 'Москва', 'Омск', 'Самара'];
  const sales = [1350, 1250, 980, 1300];

  test('Края цели выбирают Казань, центр соседней строки — Москву', async ({ page }) => {
    await session(page, 'editor');
    const rows = cities.map((city, i) => [city, String(sales[i])]);
    await page.route(api, (r) => {
      const chosen = r.request().postDataJSON().values?.city;
      const orders = {
        visualization: {
          kind: 'table',
          columns: ['Город', 'Сумма'],
          rows: rows.filter(([city]) => !chosen || city === chosen),
        },
        actions: [{ kind: 'filter', column: 'Город', params: { city: 'Город' } }],
      };
      return r.fulfill({
        json: {
          ...result,
          tabs: [],
          items: [{ panel: 'orders' }],
          panels: { orders },
          filters: [{ id: 'city', type: 'single', scope: 'dashboard' }],
          options: { city: cities },
        },
      });
    });
    const panel = page.locator('[data-panel="orders"]');
    await page.goto(path);
    for (const [width, height] of [
      [360, 800],
      [800, 360],
      [390, 844],
      [844, 390],
    ] as const) {
      await page.setViewportSize({ width, height });
      for (const [city, offset, sum] of [
        ['Казань', 20, '1350'],
        ['Казань', -20, '1350'],
        ['Казань', 0, '1350'],
        ['Москва', 0, '1250'],
      ] as const) {
        await expect(panel.locator('tbody tr')).toHaveCount(4);
        const button = panel.getByRole('button', { name: city });
        await button.evaluate((el) => el.scrollIntoView({ block: 'center' }));
        const box = (await button.boundingBox())!;
        if (offset === 20) {
          for (const target of [
            button,
            page.getByLabel('Меню панели orders'),
            page.getByLabel(/Меню пользователя/),
          ]) {
            const size = (await target.boundingBox())!;
            expect.soft(Math.min(size.width, size.height)).toBeGreaterThanOrEqual(44);
          }
        }
        await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2 + offset);
        await expect(panel.locator('tbody tr')).toHaveCount(1);
        await expect(panel.locator('tbody')).toHaveText(city + sum);
        await page.goBack();
      }
    }
  });

  test('Жест в деталях не сдвигает фон, после поворота виден источник', async ({ page }) => {
    const points = cities.map((x, position) => ({ x, position, y: sales[position] }));
    const chart = {
      visualization: { kind: 'combo', series: [{ label: 'Выручка', as: 'bar', points }] },
      actions: [{ kind: 'details' }],
    };
    const orders = {
      visualization: {
        kind: 'table',
        columns: ['Город', 'Описание'],
        rows: [['Самара', 'Длинная запись '.repeat(180) + 'Конец']],
      },
      actions: [{ kind: 'details', column: 'Город' }],
    };
    const panels = { first: chart, second: chart, trend: chart, orders, last: chart };
    await page.route(api, (r) =>
      r.fulfill({
        json: {
          ...result,
          tabs: [],
          items: Object.keys(panels).map((panel) => ({ panel })),
          panels,
        },
      }),
    );
    await page.goto(path);
    const canvas = page.locator('[data-panel="trend"] canvas');
    await canvas.evaluate((el) => {
      el.scrollIntoView({ block: 'start' });
      window.scrollBy(0, 50);
    });
    const top = () => page.evaluate(() => window.scrollY);
    const before = await top();
    expect(before).toBeGreaterThan(0);
    const dialog = page.getByRole('dialog');
    const touch = await page.context().newCDPSession(page);
    async function swipe(from: number, to: number) {
      const x = 180;
      await touch.send('Input.dispatchTouchEvent', {
        type: 'touchStart',
        touchPoints: [{ x, y: from }],
      });
      for (let i = 1; i <= 8; i++)
        await touch.send('Input.dispatchTouchEvent', {
          type: 'touchMove',
          touchPoints: [{ x, y: from + ((to - from) * i) / 8 }],
        });
      await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
    }
    async function openBar() {
      const box = (await canvas.boundingBox())!;
      await page.touchscreen.tap(box.x + box.width * 0.86, box.y + box.height / 2);
      await expect(dialog).toContainText('Самара', { timeout: 500 });
    }
    await expect(openBar).toPass({ timeout: 5000 });
    await expect(dialog).toContainText('1300');
    await swipe(380, 690);
    expect(await top()).toBe(before);
    await dialog.getByRole('button').tap();
    await expect(dialog).toBeHidden();
    expect(await top()).toBe(before);
    await openBar();
    await page.setViewportSize({ width: 800, height: 360 });
    await dialog.getByRole('button').tap();
    await expect(canvas).toBeInViewport();
    await page.setViewportSize({ width: 360, height: 800 });
    const city = page.getByRole('button', { name: 'Самара', exact: true });
    await city.press('Enter');
    const fields = dialog.locator('dl');
    const y = await top();
    await swipe(600, 180);
    await expect.poll(() => fields.evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
    expect(await top()).toBe(y);
    await fields.press('End');
    await expect
      .poll(() => fields.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight))
      .toBeLessThan(2);
    await expect(dialog.getByRole('button')).toBeInViewport();
    await page.keyboard.press('Escape');
    await expect(city).toBeFocused();
    await expect(city).toBeInViewport();
  });
});

async function cityChart(page: Page) {
  const cities = ['Казань', 'Омск'];
  await page.route(api, (r) => {
    const city = r.request().postDataJSON().values?.city;
    const series = cities
      .map((label, i) => ({ label, as: 'bar', points: [{ x: 'Июнь', position: 0, y: 45 + i }] }))
      .filter((s) => !city || s.label === city);
    return r.fulfill({
      json: {
        ...result,
        tabs: [],
        items: [{ panel: 'orders' }],
        filters: [{ id: 'city', type: 'single', scope: 'dashboard' }],
        options: { city: cities },
        panels: {
          orders: {
            visualization: { kind: 'bar', series },
            actions: [{ kind: 'filter', params: { city: 'series' } }],
          },
        },
      },
    });
  });
  const panel = page.locator('[data-panel="orders"]');
  const canvas = panel.locator('canvas').first();
  await page.goto(path);
  return { panel, canvas };
}

test('@UX02.09 Подписи графика следуют системной палитре', async ({ page }) => {
  await page.addInitScript(() => {
    const draw = CanvasRenderingContext2D.prototype.fillText;
    CanvasRenderingContext2D.prototype.fillText = function (text, ...args) {
      if (text === 'Июнь') this.canvas.dataset.labelColor = String(this.fillStyle);
      draw.call(this, text, ...args);
    };
  });
  const { panel, canvas } = await cityChart(page);
  await checkThemes(page, canvas, 'ux209');
  await page.setViewportSize({ width: 1280, height: 720 });
  for (const [theme, colorScheme, ink] of [
    ['Светлая', 'dark', '#ffffff'],
    ['Тёмная', 'light', '#000000'],
  ] as const) {
    await accountAction(page, theme);
    await page.emulateMedia({ forcedColors: 'active', colorScheme });
    await expect(canvas).toHaveAttribute('data-label-color', ink);
    await expect(panel.getByRole('img')).toHaveCSS(
      'background-color',
      colorScheme === 'dark' ? 'rgb(0, 0, 0)' : 'rgb(255, 255, 255)',
    );
  }
  const patterns = await panel
    .getByRole('listitem')
    .locator('b')
    .evaluateAll((marks) => marks.map((mark) => getComputedStyle(mark).backgroundImage));
  expect(new Set(patterns).size).toBe(2);
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(canvas).toHaveAttribute('data-label-color', '#ffffff');
  await page.emulateMedia({ forcedColors: 'none' });
  await expect(canvas).toHaveAttribute('data-label-color', '#929db2');
  await page.emulateMedia({ forcedColors: 'active' });
  await expect(canvas).toHaveAttribute('data-label-color', '#ffffff');
});

test('@UX02.09 Выбор города на графике и с клавиатуры даёт один отбор', async ({ page }) => {
  await page.emulateMedia({ forcedColors: 'active' });
  const { panel, canvas } = await cityChart(page);
  await expect(canvas).toBeVisible();
  const box = (await canvas.boundingBox())!;
  await canvas.click({ position: { x: box.width * 0.4, y: box.height / 2 } });
  const legend = panel.getByRole('list', { name: 'Серии графика' });
  const value = panel.getByRole('button', { name: '45', exact: true });
  async function selected() {
    await expect(legend.getByRole('listitem')).toHaveCount(1);
    await expect(legend).toContainText('Казань');
    expect(new URL(page.url()).searchParams.get('filters')).toBe('{"city":"Казань"}');
    await panel.locator('summary').press('Enter');
    await expect(value).toBeVisible();
  }
  await selected();
  await page.goto(path);
  await panel.locator('summary').press('Enter');
  await page.keyboard.press('Tab');
  await page.keyboard.press('Tab');
  await expect(value).toBeFocused();
  await expect(value).toHaveCSS('outline-style', 'solid');
  await page.keyboard.press('Enter');
  await selected();
});

test('@UX02.09 Секторы с одинаковым штрихом различаются по номеру', async ({ page }) => {
  await page.emulateMedia({ forcedColors: 'active' });
  const points = Array.from({ length: 22 }, (_, i) => ({
    x: 'Город ' + i,
    position: i,
    y: Number(i > 0),
  }));
  await showViews(page, { pie: { kind: 'pie', label: 'Выручка', points } });
  const labels = page.getByRole('list', { name: 'Серии графика' }).getByRole('listitem');
  await expect(labels.first()).toContainText('1. Город 1');
  await expect(labels.last()).toContainText('21. Город 21');
});

test('@UX05.09 Оба края столбца и клавиатура открывают одни составляющие', async ({ page }) => {
  const points = [700, 650].map((y) => ({ x: 'Казань', position: 0, y }));
  const orders = {
    visualization: { kind: 'bar', series: [{ label: 'total', as: 'bar', points }] },
    actions: [{ kind: 'details' }],
  };
  await page.route(api, (r) =>
    r.fulfill({ json: { ...result, tabs: [], items: [{ panel: 'orders' }], panels: { orders } } }),
  );
  await page.goto(path);
  const panel = page.locator('[data-panel="orders"]');
  const mode = panel.getByLabel('Расчёт');
  await panel.locator('summary').press('Enter');
  await expect(panel.locator('tbody tr')).toHaveText(['Казань · 1700', 'Казань · 2650']);
  for (const value of ['700', '650']) {
    await panel.getByRole('button', { name: value, exact: true }).press('Enter');
    await expect(page.getByRole('dialog').locator('dd')).toHaveText([
      'total',
      'Казань',
      value,
      'Казань · ' + (value === '700' ? 1 : 2),
    ]);
    await page.keyboard.press('Escape');
    await expect(page.locator('dialog')).toHaveCount(0);
  }
  await mode.selectOption('sum');
  const sum = panel.getByRole('button', { name: '1350' });
  await expect(sum).toBeVisible();
  const canvas = panel.locator('canvas');
  const dialog = page.getByRole('dialog');
  async function details() {
    await expect(dialog).toContainText('Казань');
    await expect(dialog).toContainText('1350');
    await expect(dialog).toContainText('700');
    await expect(dialog).toContainText('650');
    await page.keyboard.press('Escape');
    await expect(page.locator('dialog')).toHaveCount(0);
  }
  const { width, height } = (await canvas.boundingBox())!;
  for (const y of [height * 0.16, height / 2]) {
    const position = { x: width / 2, y };
    await canvas.hover({ position });
    await expect(panel.getByText('Казань · total · 1350', { exact: true })).toBeVisible();
    await canvas.click({ position });
    await details();
  }
  await sum.press('Enter');
  await details();
  await checkThemes(page, sum, 'ux509');
  await page.route(api, (r) =>
    r.fulfill({
      json: {
        ...result,
        tabs: [],
        items: [{ panel: 'orders' }],
        panels: { orders: { visualization: orders.visualization } },
      },
    }),
  );
  await page.reload();
  await mode.selectOption('sum');
  await panel.locator('summary').press('Enter');
  await expect(panel.locator('tbody')).toHaveText('Казань1350');
  await expect(panel.locator('tbody button')).toHaveCount(0);
  await canvas.click();
  await expect(dialog).toHaveCount(0);
});

test('@UX05.10 Временная ось показывает обе границы без повторов', async ({ page }) => {
  await page.addInitScript(() => {
    const context = CanvasRenderingContext2D.prototype;
    const clear = context.clearRect;
    context.clearRect = function (...args) {
      this.canvas.dataset.dates = '';
      this.canvas.dataset.offsets = '';
      this.canvas.dataset.positions = '';
      clear.call(this, ...args);
    };
    const draw = context.fillText;
    context.fillText = function (text, ...args) {
      if (/\d{2}\.\d{2}\.\d{4}/.test(text)) {
        this.canvas.dataset.dates = (this.canvas.dataset.dates ?? '') + text + ' ';
        this.canvas.dataset.positions += this.getTransform().e + args[0] + ',';
      }
      if (text.includes('GMT')) this.canvas.dataset.offsets += text + ' ';
      draw.call(this, text, ...args);
    };
  });
  function sales(days: number[]) {
    return {
      visualization: {
        kind: 'line',
        label: 'Продажи',
        time_zone: 'Europe/Moscow',
        date_only: true,
        points: days.map((day) => ({
          x: day + '.12.2026',
          position: Date.UTC(2026, 11, day) - 3 * 3600000,
          y: day === 28 ? 21300 : 8400,
        })),
      },
    };
  }
  const { points, time_zone, date_only } = sales([28, 29]).visualization;
  const bars = {
    visualization: {
      kind: 'bar',
      time_zone,
      date_only,
      series: [{ label: 'Продажи', as: 'bar', points }],
    },
    actions: [{ kind: 'details' }],
  };
  const dst = {
    visualization: {
      kind: 'line',
      label: 'Часы',
      time_zone: 'America/New_York',
      points: [5, 6].map((hour) => ({
        x: String(hour),
        position: Date.UTC(2026, 10, 1, hour, 30),
        y: hour,
      })),
    },
  };
  const panels = {
    orders: sales([28, 29]),
    bars,
    range: sales([28, 29, 31]),
    day: sales([28]),
    narrow: sales([1, 5]),
    dst,
  };
  const items = Object.keys(panels).map((panel) => ({ panel }));
  await page.route(api, (r) => r.fulfill({ json: { ...result, tabs: [], items, panels } }));
  for (const width of [1280, 360]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(path);
    await expect(page.locator('[data-panel="orders"] canvas')).toHaveAttribute(
      'data-dates',
      '28.12.2026 29.12.2026 ',
    );
    const canvas = page.locator('[data-panel="bars"] canvas');
    await expect(canvas).toHaveAttribute('data-dates', '28.12.2026 29.12.2026 ');
    const positions = (await canvas.getAttribute('data-positions'))!.split(',').map(Number);
    for (const [index, point] of points.entries()) {
      await canvas.click({ position: { x: positions[index]!, y: 165 } });
      await expect(page.getByRole('dialog')).toContainText(String(point.y));
      await page.keyboard.press('Escape');
    }
    await expect(page.locator('[data-panel="dst"] canvas')).toHaveAttribute(
      'data-offsets',
      /01:30 GMT-4 .*01:30 GMT-5/,
    );
    if (width === 360) {
      await page.addStyleTag({ content: '[data-panel="narrow"] [role=img]{width:250px}' });
      await expect(page.locator('[data-panel="narrow"] canvas')).toHaveAttribute('width', '250');
      await expect(page.locator('[data-panel="narrow"] canvas')).toHaveAttribute(
        'data-dates',
        /^01\.12\.2026 .*05\.12\.2026 $/,
      );
    }
    if (width === 1280)
      await expect(page.locator('[data-panel="range"] canvas')).toHaveAttribute(
        'data-dates',
        '28.12.2026 29.12.2026 30.12.2026 31.12.2026 ',
      );
    await expect(page.locator('[data-panel="day"] canvas')).toHaveAttribute(
      'data-dates',
      '28.12.2026 ',
    );
  }
});
