import { expect, test, type Page } from '@playwright/test';
import { accountAction } from './account-menu';
import { id, session } from './lua-fixture';

const path = '/dashboards/' + id;
const api = '**/api/v1/dashboards/*/view';
const fields = [
  { id: 'region', type: 'single', scope: 'dashboard', exclude: ['total'] },
  { id: 'city', type: 'multi', scope: 'panel', target: 'orders', depends_on: ['region'] },
  ...['text', 'number', 'range', 'date', 'period', 'toggle'].map((type) => ({
    id: type,
    type,
    scope: 'dashboard',
  })),
];
const layout = {
  name: 'Заявки',
  version: 1,
  items: [{ panel: 'orders' }],
  tabs: [],
  filters: fields,
  panels: {},
  options: {},
  option_warnings: {},
};
const values = {
  region: 'Запад',
  city: ['А', 'Б'],
  text: 'чай & кофе',
  number: 0,
  range: [-1, 2],
  date: '2026-12-01',
  period: ['2026-12-01', '2026-12-29'],
  toggle: false,
};

async function openFilters(page: Page) {
  await page.getByRole('button', { name: /^Фильтры/, expanded: false }).click();
}

test.beforeEach(async ({ page }) => {
  await session(page, 'viewer');
  await page.route(api, (route) => {
    const { panels, options_only, values } = route.request().postDataJSON();
    if (options_only) {
      expect(panels).toEqual([]);
      return route.fulfill({
        json: {
          ...layout,
          options: {
            region: ['Запад', 'Восток'],
            city: values.region === 'Восток' ? ['В'] : ['А', 'Б'],
          },
        },
      });
    }
    const visualization = { kind: 'table', columns: ['Отбор'], rows: [[JSON.stringify(values)]] };
    return route.fulfill({
      json: { ...layout, panels: panels.length ? { orders: { visualization } } : {} },
    });
  });
});

test('Отбор, обновление, ссылка и личные наборы', async ({ page }) => {
  await page.clock.install();
  await page.goto(path + '?keep=1');
  await openFilters(page);
  const field = (name: string) => page.getByLabel(name, { exact: true });
  await field('region').selectOption('Запад');
  await field('city').selectOption(['А', 'Б']);
  await field('text').fill(values.text);
  await field('number').fill('0');
  await field('range от').fill('-1');
  await field('range до').fill('2');
  await field('date').fill(values.date);
  await field('period от').fill(values.period[0]!);
  await field('period до').fill(values.period[1]!);
  await field('toggle').selectOption('false');
  await field('Автообновление').selectOption('5');
  await page.getByRole('button', { name: 'Применить' }).click();
  const result = page.getByText(JSON.stringify(values), { exact: true });
  await expect(result).toBeVisible();
  await expect(field('Автообновление')).toHaveValue('5');
  const received = page.locator('article time');
  const previous = await received.getAttribute('datetime');
  const refreshed = page.waitForRequest(
    (r) => r.url().endsWith(path + '/view') && r.postDataJSON().panels.length > 0,
  );
  await page.getByRole('button', { name: 'Обновить текущие данные', exact: true }).click();
  expect((await refreshed).postDataJSON().values).toEqual(values);
  const automatic = page.waitForRequest(
    (r) => r.url().endsWith(path + '/view') && r.postDataJSON().panels.length > 0,
  );
  await expect(received).not.toHaveAttribute('datetime', previous!);
  await page.getByRole('button', { name: 'Меню панели orders' }).click();
  await expect(page.getByRole('menuitem', { name: 'Обновить' })).toBeEnabled();
  await page.keyboard.press('Escape');
  await page.clock.fastForward(301000);
  expect((await automatic).postDataJSON().values).toEqual(values);
  const url = new URL(page.url());
  expect(url.searchParams.get('keep')).toBe('1');
  expect(JSON.parse(url.searchParams.get('filters')!)).toEqual(values);
  await page.reload();
  await openFilters(page);
  await expect(result).toBeVisible();
  await expect(field('city')).toHaveValues(['А', 'Б']);
  await expect(field('toggle')).toHaveValue('false');
  const sets = page.getByText('Личные наборы');
  await sets.click();
  await field('Название').fill('За  неделю');
  await page.getByText('Сохранить применённые фильтры').click();
  await expect(page.getByText('Набор сохранён.')).toBeVisible();
  await page.getByText('Сбросить фильтры').click();
  await expect(page.getByText('{}', { exact: true })).toBeVisible();
  await expect(result).toHaveCount(0);
  await page.reload();
  await openFilters(page);
  await sets.click();
  await field('Набор').selectOption({ value: 'За  неделю' });
  await expect(result).toBeVisible();
  await page.goto(path.replace(/2$/, '3'));
  await openFilters(page);
  await sets.click();
  await expect(field('Набор')).toHaveCount(0);
  await page.route('**/api/v1/auth/me', async (route) => {
    await route.fulfill({
      json: {
        id: 'other',
        role: 'viewer',
        login: 'test',
        groups: [],
        permissions: [],
        csrf_token: 'csrf',
        must_change_password: false,
        display_name: 'Борис',
        source: 'local',
        telegram_linked: false,
        email: '',
        personal_delivery: { email: null, telegram: null },
        report_timezone: 'Europe/Moscow',
      },
    });
  });
  await page.goto(path);
  await openFilters(page);
  await sets.click();
  await expect(field('Набор')).toHaveCount(0);
});

test('Поздние варианты при свёрнутых панелях не заменяют текущие', async ({ page }) => {
  let finish!: () => void;
  const wait = new Promise<void>((resolve) => {
    finish = resolve;
  });
  await page.route(api, async (route) => {
    const { panels, options_only, values } = route.request().postDataJSON();
    expect(panels).toEqual([]);
    if (options_only) {
      if (values.region === 'Запад') await wait;
      return route.fallback();
    }
    await route.fulfill({
      json: { ...layout, items: [{ group: { id: 'sales', panels: ['orders'], collapsed: true } }] },
    });
  });
  await page.goto(path);
  await openFilters(page);
  const region = page.getByLabel('region', { exact: true });
  const city = page.getByLabel('city', { exact: true });
  await city.selectOption(['А']);
  const requested = page.waitForRequest(
    (r) => r.url().endsWith(path + '/view') && r.postDataJSON().values?.region === 'Запад',
  );
  await region.selectOption('Запад');
  await requested;
  await expect(city).toBeDisabled();
  await region.selectOption('Восток');
  await expect(city).toBeEnabled();
  await expect(city).toHaveValues([]);
  await city.selectOption(['В']);
  finish();
  await expect(city).toHaveValues(['В']);
});

test('Ошибки ссылки, недоступного хранилища и отказа сервера', async ({ page }) => {
  await page.addInitScript(() =>
    Object.defineProperty(window, 'localStorage', {
      get() {
        throw new Error();
      },
    }),
  );
  await page.goto(path + '?filters=broken');
  const reset = page.getByText('Сбросить фильтры');
  await expect(page.getByRole('alert')).toContainText('Фильтры');
  await reset.click();
  await openFilters(page);
  await page.getByText('Личные наборы').click();
  await expect(page.getByText('Хранилище наборов недоступно.')).toBeVisible();
  await page.route(api, (route) =>
    route.request().postDataJSON().values?.city
      ? route.fulfill({ status: 422, json: {} })
      : route.fallback(),
  );
  await page.goto(path + '?filters=' + encodeURIComponent(JSON.stringify({ city: ['X'] })));
  await expect(page.getByText('Фильтры не подходят для этой публикации.')).toBeVisible();
  await reset.click();
  await expect(page.getByText('{}', { exact: true })).toBeVisible();
});

test('Поля с клавиатуры в обеих темах на широком экране и телефоне', async ({ page }) => {
  await page.goto(path);
  await openFilters(page);
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    for (const [width, height] of [
      [1280, 720],
      [1920, 1080],
      [768, 1024],
      [390, 840],
      [360, 800],
    ] as const) {
      await page.setViewportSize({ width, height });
      const field = page.getByLabel('region', { exact: true });
      await field.focus();
      await page.keyboard.press('Tab');
      await expect(page.getByLabel('city', { exact: true })).toBeFocused();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    }
  }
});

test('Пустой список, предупреждение и смена публикации при загрузке вариантов', async ({
  page,
}) => {
  let changed = false;
  await page.route(api, (route) => {
    const { options_only } = route.request().postDataJSON();
    if (changed) return route.fulfill({ json: { ...layout, version: 2, filters: [] } });
    if (!options_only) return route.fallback();
    return route.fulfill({
      json: {
        ...layout,
        options: { region: ['Запад'], city: [] },
        option_warnings: { city: 'Данные устарели' },
      },
    });
  });
  await page.goto(path + '?filters=' + encodeURIComponent(JSON.stringify({ text: 'отбор' })));
  await openFilters(page);
  await expect(page.getByText('Данные устарели')).toBeVisible();
  await expect(page.getByLabel('city', { exact: true })).toHaveText('Нет вариантов');
  changed = true;
  await page.getByLabel('region', { exact: true }).selectOption('Запад');
  await expect(page.getByText('Фильтры не подходят для этой публикации.')).toBeVisible();
  await page.getByText('Сбросить фильтры').click();
  await expect(page.getByRole('heading', { name: 'orders' })).toBeVisible();
  await expect(page.getByText('Данные устарели')).toHaveCount(0);
});

test('Замена панели в публикации сохраняет корректный отбор', async ({ page }) => {
  let changed = false;
  await page.route(api, (route) => {
    const { panels, values } = route.request().postDataJSON();
    if (panels.includes('orders')) {
      changed = true;
      return route.fulfill({
        status: 422,
        json: { fields: [{ code: 'invalid_panel', field: 'panels' }] },
      });
    }
    if (!changed) return route.fallback();
    if (panels.length) expect(values).toEqual({ text: 'Заказ' });
    return route.fulfill({
      json: {
        ...layout,
        version: 2,
        items: [{ panel: 'new' }],
        panels: panels.length ? { new: {} } : {},
      },
    });
  });
  await page.goto(path + '?filters=' + encodeURIComponent(JSON.stringify({ text: 'Заказ' })));
  await openFilters(page);
  await expect(page.getByRole('heading', { name: 'new' })).toBeVisible();
  await expect(page.getByLabel('text', { exact: true })).toHaveValue('Заказ');
});

test('Проверка сессии восстанавливает незавершённый ввод отдельно от применённых значений', async ({
  page,
}) => {
  await page.goto(path);
  await openFilters(page);
  const from = page.getByLabel('range от', { exact: true });
  await from.fill('23');
  await page.getByText('Личные наборы').click();
  const name = page.getByLabel('Название', { exact: true });
  await name.fill('Мой набор');
  const response = page.waitForResponse(api);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await response;
  await expect(name).toBeVisible();
  await expect(name).toHaveValue('Мой набор');
  await expect(from).toHaveValue('23');
  await expect(page.getByText('{}', { exact: true })).toBeVisible();
});

test('@UX01.01 Правки не меняют условия обновления до применения', async ({ page }) => {
  await page.goto(
    path + '?' + new URLSearchParams({ filters: JSON.stringify({ text: 'Рязань' }) }),
  );
  await openFilters(page);
  const field = page.getByLabel('text', { exact: true });
  const refresh = page.getByRole('button', { name: 'Обновить текущие данные' });
  const apply = page.getByRole('button', { name: 'Применить изменения' });
  await expect(page.locator('article')).toContainText('Рязань');
  const accent = await refresh.evaluate((el) => getComputedStyle(el).backgroundColor);
  await field.fill('Москва');
  await expect(page.locator('form')).toContainText('Рязань');
  await expect(apply).toHaveCSS('background-color', accent);
  await expect(refresh).not.toHaveCSS('background-color', accent);
  const request = page.waitForRequest(
    (r) => r.url().endsWith(path + '/view') && r.postDataJSON().panels.length > 0,
  );
  await refresh.click();
  expect((await request).postDataJSON().values).toEqual({ text: 'Рязань' });
  await expect(field).toHaveValue('Москва');
  await field.fill('Рязань');
  await expect(refresh).toHaveCSS('background-color', accent);
  await field.fill('Москва');
  await apply.click();
  await expect(page.locator('article')).toContainText('Москва');
  await expect(refresh).toHaveCSS('background-color', accent);
});

test('@UX01.01 Поздний ответ прежнего среза не возвращает данные и время', async ({ page }) => {
  await page.goto(
    path + '?' + new URLSearchParams({ filters: JSON.stringify({ text: 'Рязань' }) }),
  );
  await openFilters(page);
  const panel = page.locator('article');
  await expect(panel).toContainText('Рязань');
  await expect(panel.locator('time')).toBeVisible();
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(api, async (route) => {
    const { panels, values } = route.request().postDataJSON();
    if (!panels.length) return route.fallback();
    if (values.text === 'Москва')
      return route.fulfill({ json: { ...layout, panels: { orders: { error: 'Нет ответа' } } } });
    await wait;
    await route.fallback();
  });
  const started = page.waitForRequest(
    (r) => r.url().endsWith(path + '/view') && r.postDataJSON().panels.length > 0,
  );
  await page.getByRole('button', { name: 'Меню панели orders' }).click();
  await page.getByRole('menuitem', { name: 'Обновить' }).click();
  const old = await started;
  await page.getByLabel('text', { exact: true }).fill('Москва');
  await page.getByRole('button', { name: 'Применить изменения' }).click();
  await expect(panel.getByRole('alert')).toHaveText('Нет ответа');
  release();
  expect(await old.response()).toBeNull();
  await expect(panel).not.toContainText('Рязань');
  await expect(panel.locator('time')).toHaveCount(0);
});

test('@UX01.08 исключение подписано у итога всей сети до сброса города', async ({ page }) => {
  await page.route(api, (route) => {
    const { panels, values } = route.request().postDataJSON();
    const table = (sum: number) => ({
      visualization: { kind: 'table', columns: ['Выручка'], rows: [[sum]] },
    });
    return route.fulfill({
      json: {
        ...layout,
        items: [{ panel: 'orders' }, { panel: 'details' }],
        titles: { orders: 'Продажи', details: 'Вся сеть' },
        filters: [{ id: 'city', type: 'text', scope: 'dashboard', exclude: ['details'] }],
        panels: {
          orders: panels.includes('orders')
            ? table(values.city === 'Рязань' ? 780 : 4680)
            : undefined,
          details: panels.includes('details') ? table(4680) : undefined,
        },
      },
    });
  });
  await page.goto(path);
  const city = page.getByLabel('city', { exact: true });
  const sales = page.locator('[data-panel="orders"]');
  const total = page.locator('[data-panel="details"]');
  const note = total.getByText('Без фильтра «city»');
  await expect(sales).toContainText('4680');
  await city.fill('Рязань');
  await expect(note).toHaveCount(0);
  await page.getByText('Применить изменения').click();
  await expect(sales).toContainText('780');
  await expect(total).toContainText('4680');
  await expect(page.getByRole('group', { name: 'Фильтр city' })).toContainText('кроме «Вся сеть»');
  await expect(note).toBeVisible();
  await expect(sales).not.toContainText('Без фильтра');
  await city.fill('Москва');
  await expect(note).toBeVisible();
  await page.getByText('Сбросить фильтры').click();
  await expect(sales).toContainText('4680');
  await expect(note).toHaveCount(0);
});

test('@UX02.02 Короткий отбор рядом с периодом и обновлением', async ({ page }) => {
  await page.route(api, (r) =>
    r.fulfill({
      json: { ...layout, filters: fields.filter((f) => ['period', 'text'].includes(f.id)) },
    }),
  );
  await page.goto(path);
  const city = page.getByLabel('text', { exact: true });
  await expect(city).toBeVisible();
  for (const field of [
    page.getByLabel('period от'),
    page.getByRole('button', { name: 'Сбросить фильтры' }),
    page.getByRole('button', { name: 'Обновить текущие данные' }),
  ]) {
    const { y, height } = (await field.boundingBox())!;
    const box = (await city.boundingBox())!;
    expect(Math.abs(y + height / 2 - box.y - box.height / 2)).toBeLessThan(20);
  }
});

test('@UX02.02 Свёрнутые условия и черновик разделены', async ({ page }) => {
  await page.goto(
    path +
      '?' +
      new URLSearchParams({
        filters: JSON.stringify({ text: 'Рязань', number: 0, toggle: false }),
      }),
  );
  const toggle = page.getByRole('button', { name: /^Фильтры/ });
  await expect(toggle).toContainText('Рязань');
  await expect(toggle).toContainText('+2');
  await toggle.click();
  const field = page.getByLabel('text', { exact: true });
  await field.fill('Москва');
  await toggle.click();
  await expect(field).toBeHidden();
  await expect(toggle).toContainText('Рязань');
  await expect(page.getByText(/Изменения не применены/)).toBeVisible();
  await page.getByRole('button', { name: 'Обновить текущие данные' }).click();
  await expect(page.locator('article')).toContainText('Рязань');
  await toggle.click();
  await expect(field).toHaveValue('Москва');
});

test('@UX02.02 Город виден после восстановления и поворота', async ({ page }) => {
  await page.route(api, (r) =>
    r.request().postDataJSON().options_only
      ? r.fulfill({
          json: {
            ...layout,
            options: { region: ['Запад'], city: ['Москва', 'Рязань', 'Казань', 'Самара'] },
          },
        })
      : r.fallback(),
  );
  const toggle = page.getByRole('button', { name: /^Фильтры/ });
  const list = page.getByLabel('city', { exact: true });
  for (const city of [['Москва'], ['Самара'], ['Москва', 'Самара']]) {
    await page.setViewportSize({ width: 360, height: 800 });
    await page.goto(path);
    await toggle.click();
    await list.selectOption(city);
    await page.getByRole('button', { name: 'Применить изменения' }).click();
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect(toggle).toContainText(city.join(', '));
    await page.reload();
    await expect(page.locator('article')).toContainText(JSON.stringify(city));
    await expect(toggle).toContainText(city.join(', '));
    await toggle.click();
    for (const width of [360, 800]) {
      await page.setViewportSize({ width, height: width === 360 ? 800 : 360 });
      await expect(list).toHaveValues(city);
      await expect(list).toHaveAccessibleDescription(new RegExp(city.join('.*')));
      await expect
        .poll(() =>
          list.evaluate((el: HTMLSelectElement) => {
            const option =
              el.selectedOptions[el.selectedOptions.length - 1]!.getBoundingClientRect();
            const box = el.getBoundingClientRect();
            return option.top >= box.top && option.bottom <= box.bottom;
          }),
        )
        .toBe(true);
      await toggle.click();
      await expect(list).toBeHidden();
      await toggle.click();
    }
  }
});

for (const [width, height, count] of [
  [1280, 720, 200],
  [360, 800, 20],
] as const) {
  test('@UX02.03 Срез и столбец у последнего заказа при ширине ' + width, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await page.route(api, (r) =>
      r.fulfill({
        json: {
          ...layout,
          filters: [{ id: 'city', type: 'text', scope: 'dashboard' }],
          titles: { orders: 'Заказы' },
          panels: {
            orders: {
              visualization: {
                kind: 'table',
                columns: ['Номер', 'Сумма'],
                rows: Array.from({ length: count }, (_, i) => [String(i + 1), '780']),
              },
            },
          },
        },
      }),
    );
    await page.goto(
      path + '?' + new URLSearchParams({ filters: JSON.stringify({ city: 'Рязань' }) }),
    );
    if (width === 1280) await page.getByLabel('city', { exact: true }).fill('Москва');
    const panel = page.getByRole('article');
    const table = panel.getByRole('table');
    const scroll = table.locator('..');
    await scroll.press('End');
    await expect
      .poll(() => scroll.evaluate((el) => el.scrollTop), { timeout: 3000 })
      .toBeGreaterThan(0);
    const header = table.getByRole('columnheader', { name: 'Номер' });
    const last = table.getByRole('cell', { name: String(count), exact: true });
    const slice = panel.getByText('city — Рязань', { exact: true });
    for (const element of [panel.getByRole('heading', { name: 'Заказы' }), slice, header, last])
      await expect(element).toBeInViewport({ ratio: 1 });
    const column = (await header.boundingBox())!;
    const bottom = (await last.boundingBox())!;
    expect(column.x).toBeCloseTo(bottom.x);
    expect(column.y + column.height).toBeLessThanOrEqual(bottom.y);
    expect((await slice.boundingBox())!.y).toBeLessThan(column.y);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
