import { readFile } from 'node:fs/promises';
import { expect, test, type Page } from '@playwright/test';
import { accountAction } from './account-menu';
import { id, session } from './lua-fixture';

const path = '/dashboards/' + id;
const layout = {
  version: 3,
  name: 'Поступления',
  allow_export: true,
  export_panels: ['orders', 'region'],
  titles: { orders: 'Заказы', region: 'Выручка' },
  items: [{ panel: 'orders' }, { panel: 'note' }],
  tabs: [
    {
      id: 'week',
      items: [{ group: { id: 'cities', collapsed: true, panels: ['region'], repeat: 'city' } }],
    },
  ],
  panels: {
    orders: { visualization: { kind: 'table', columns: ['Заказ'], rows: [] } },
    note: { static: { kind: 'text', content: 'Описание' } },
  },
  filters: [{ id: 'city', scope: 'dashboard', type: 'multi' }],
  options: { city: ['Москва', 'Самара', 'Казань'] },
  option_warnings: {},
};

function dashboardMenu(page: Page) {
  return page.getByRole('button', { name: 'Меню дашборда' });
}

async function openAction(page: Page, name = 'Скачать') {
  const action = page.getByRole('button', { name, exact: true });
  if (await dashboardMenu(page).isVisible()) {
    if (!(await action.isVisible())) await dashboardMenu(page).press('Enter');
    await action.click();
  } else await action.press('Enter');
}

async function compare(page: Page, screen: string) {
  const dialog = page.getByRole('dialog', { name: 'Скачать данные' });
  for (const [width, height] of [
    [1920, 1080],
    [1280, 720],
    [768, 1024],
    [360, 800],
  ] as const) {
    await page.setViewportSize({ width, height });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    expect(await dialog.evaluate((el) => el.scrollWidth === el.clientWidth)).toBe(true);
    if (process.env.PRISM_SCREENSHOTS)
      await page.screenshot({ path: '/tmp/04029' + screen + width + '.png' });
  }
}

test('XLSX учитывает фильтры, порядок выбора и повторы в свёрнутой группе', async ({ page }) => {
  await session(page, 'viewer');
  const api = '**/api/v1' + path;
  await page.route(api + '/view', (r) => r.fulfill({ json: layout }));
  const values = { city: ['Самара', 'Казань'] };
  let attempt = 0;
  await page.route(api + '/export', (r) => {
    expect(r.request().postDataJSON()).toEqual({
      version: 3,
      format: 'xlsx',
      values,
      panels: ['Казань', 'Самара'].map((value) => ({
        id: 'region',
        repeat: { id: 'city', value },
      })),
    });
    if (!attempt++) return r.fulfill({ status: 422, json: {} });
    return r.fulfill({
      body: 'book',
      contentType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    });
  });
  await page.goto(path + '?' + new URLSearchParams({ filters: JSON.stringify(values) }));
  const dialog = page.getByRole('dialog', { name: 'Скачать данные' });
  await expect(page.getByText('cities · Самара')).toBeVisible();
  await expect(page.getByRole('button', { name: 'По расписанию' })).toHaveCount(0);
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    await openAction(page);
    await expect(dialog.getByRole('checkbox')).toHaveCount(3);
    await expect(dialog.getByLabel('Что скачать')).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(dialog.getByRole('checkbox').first()).toBeFocused();
    await compare(page, 'cabinet' + theme);
    await page.keyboard.press('Tab');
    await expect(dialog.getByRole('checkbox').nth(1)).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(dashboardMenu(page)).toBeFocused();
  }
  await openAction(page);
  const csv = dialog.getByText('Скачать CSV');
  await dialog.getByLabel(/Казань/).press('Space');
  await expect(csv).toBeEnabled();
  await dialog.getByLabel(/Самара/).check();
  await expect(csv).toBeDisabled();
  const xlsx = dialog.getByText('Скачать XLSX');
  await xlsx.click();
  await expect(dialog.getByRole('alert')).toContainText('доступность выбранных панелей');
  const file = page.waitForEvent('download');
  await xlsx.click();
  expect((await file).suggestedFilename()).toBe('Поступления.xlsx');
  await expect(dialog).toBeHidden();
});

test('CSV по ссылке передаёт пароль в теле, запрет убирает действие', async ({ page }) => {
  const token = 'x'.repeat(43);
  const api = '**/api/v1/public/dashboards/' + token;
  const password = 'public-secret';
  let allow = true;
  await page.route(api + '/view', (r) => {
    if (allow && !r.request().postDataJSON().password) return r.fulfill({ status: 401, json: {} });
    return r.fulfill({
      json: { ...layout, allow_export: allow, export_panels: ['orders'], tabs: [], filters: [] },
    });
  });
  await page.route(api + '/export', (r) => {
    expect(r.request().postDataJSON()).toEqual({
      version: 3,
      format: 'csv',
      values: {},
      panels: [{ id: 'orders' }],
      password,
    });
    return r.fulfill({ body: 'id\n1', contentType: 'text/csv' });
  });
  await page.goto('/shared/dashboards/' + token);
  const field = page.getByLabel('Пароль ссылки', { exact: true });
  await field.fill(password);
  await field.press('Enter');
  for (const theme of ['Тёмная', 'Светлая']) {
    await page.getByRole('button', { name: /^Тема / }).click();
    await page.getByRole('button', { name: theme, exact: true }).click();
    await openAction(page);
    await expect(page.getByRole('checkbox')).toBeChecked();
    await expect(page.getByRole('dialog')).toContainText('Действуют условия ссылки');
    await expect(page.getByRole('dialog')).toContainText('Строк в просмотре: неизвестно');
    await compare(page, 'guest' + theme);
    if (theme === 'Тёмная') await page.keyboard.press('Escape');
  }
  const file = page.waitForEvent('download');
  await page.getByText('Скачать CSV').click();
  const name = (await file).suggestedFilename();
  expect(name).toContain('Заказы');
  expect(name).not.toContain(password);
  expect(name).not.toContain(token);
  allow = false;
  await page.reload();
  await expect(page.getByText('Описание')).toBeVisible();
  await dashboardMenu(page).click();
  await expect(page.getByRole('button', { name: 'Скачать', exact: true })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await page
    .getByRole('button', { name: /Меню панели/ })
    .first()
    .click();
  await expect(page.getByRole('menuitem', { name: 'Обновить' })).toBeVisible();
  await expect(page.getByRole('menuitem', { name: 'Скачать данные' })).toHaveCount(0);
});

test('Снимок учитывает устройство, тему, повторы и выбор вкладок', async ({ page }) => {
  await session(page, 'viewer');
  const api = '**/api/v1' + path;
  const tabs = [...layout.tabs, { id: 'notes', items: [{ panel: 'note' }] }];
  await page.route(api + '/view', (r) =>
    r.fulfill({
      json: {
        ...layout,
        tabs,
        items: [{ panel: 'orders' }],
        responsive: { orders: { phone: { hidden: true } } },
      },
    }),
  );
  const bodies: unknown[] = [];
  await page.route(api + '/export', async (r) => {
    bodies.push(r.request().postDataJSON());
    if (bodies.length === 1) {
      await expect(page.getByText('Готовим файл…')).toBeVisible();
      await expect(page.getByText('Скачать PNG')).toBeDisabled();
      return r.fulfill({
        status: 422,
        json: { fields: [{ field: 'format', code: 'snapshot_too_large' }] },
      });
    }
    return r.fulfill({ body: 'snapshot' });
  });
  const values = { city: ['Самара', 'Казань'] };
  await page.goto(path + '?' + new URLSearchParams({ filters: JSON.stringify(values) }));
  await expect(page.getByText('cities · Самара')).toBeVisible();
  const dialog = page.getByRole('dialog', { name: 'Скачать данные' });
  const scope = dialog.getByLabel('Что скачать');
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    await openAction(page);
    await scope.selectOption('panel');
    await expect(dialog.getByRole('radio', { name: 'note' })).toBeVisible();
    await dialog.getByLabel(/Самара/).press('Space');
    await compare(page, 'snapshots' + theme);
    await expect(dialog.getByLabel(/Заказы/)).toHaveCount(0);
    if (theme === 'Тёмная') await page.keyboard.press('Escape');
  }
  async function save(format: string) {
    const file = page.waitForEvent('download');
    await dialog.getByText('Скачать ' + format).click();
    expect((await file).suggestedFilename()).toBe('Поступления.' + format.toLowerCase());
    await expect(dialog).toBeHidden();
  }
  await dialog.getByText('Скачать PNG').click();
  await expect(dialog.getByRole('alert')).toContainText('Снимок не помещается');
  await expect(dialog.getByLabel(/Самара/)).toBeChecked();
  await save('PNG');
  const base = { version: 3, values, theme: 'light', device: 'phone' };
  const panel = {
    ...base,
    format: 'png',
    panels: [{ id: 'region', repeat: { id: 'city', value: 'Самара' } }],
  };
  await openAction(page);
  await scope.selectOption('tabs');
  await expect(dialog.getByText('Скачать PDF')).toBeDisabled();
  await dialog.getByLabel('week').check();
  await save('PDF');
  for (const format of ['PNG', 'PDF', 'HTML']) {
    await openAction(page);
    await scope.selectOption('all');
    await save(format);
  }
  expect(bodies).toEqual([
    panel,
    panel,
    { ...base, format: 'pdf', tabs: ['week'] },
    ...['png', 'pdf', 'html'].map((format) => ({ ...base, format })),
  ]);
});

test('По ссылке со статической панелью доступны только снимки', async ({ page }) => {
  const token = 'y'.repeat(43);
  const api = '**/api/v1/public/dashboards/' + token;
  await page.route(api + '/view', (r) =>
    r.fulfill({
      json: {
        ...layout,
        items: [{ panel: 'note' }],
        tabs: [],
        export_panels: undefined,
        responsive: { note: { phone: { hidden: true } } },
        filters: [],
      },
    }),
  );
  await page.route(api + '/export', (r) => {
    expect(r.request().postDataJSON()).toEqual({
      format: 'html',
      version: 3,
      theme: 'dark',
      device: 'desktop',
      values: {},
    });
    return r.fulfill({ body: 'snapshot' });
  });
  await page.goto('/shared/dashboards/' + token);
  await page.getByRole('button', { name: 'Скачать', exact: true }).click();
  await expect(page.getByText('Скачать CSV')).toHaveCount(0);
  await expect(
    page.getByRole('button', { name: 'По расписанию', includeHidden: true }),
  ).toHaveCount(0);
  await page.setViewportSize({ width: 360, height: 800 });
  await expect(page.getByText('Нет доступных панелей.')).toBeVisible();
  await expect(page.getByText('Скачать HTML')).toBeDisabled();
  await page.setViewportSize({ width: 1280, height: 720 });
  await expect(page.getByText('Скачать HTML')).toBeEnabled();
  const file = page.waitForEvent('download');
  await page.getByText('Скачать HTML').click();
  expect((await file).suggestedFilename()).toBe('Поступления.html');
});

test('Доставка сохраняет период и фильтры, показывает настройку и останавливается', async ({
  page,
}) => {
  await session(page);
  const api = '**/api/v1' + path;
  await page.route(api + '/view', (r) =>
    r.fulfill({
      json: {
        ...layout,
        filters: [...layout.filters, { id: 'period', type: 'period', scope: 'dashboard' }],
      },
    }),
  );
  const actions = { use: true };
  const person = '00000000-0000-4000-8000-000000000003';
  await page.route('**/api/v1/crons?*', (r) =>
    r.fulfill({
      json: { total: 1, items: [{ id, name: 'Утром по будням', actions, enabled: true }] },
    }),
  );
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [{ id: person, name: 'Бухгалтерия', actions, type: 'email', available: true }],
      },
    }),
  );
  const values = { city: ['Самара'], period: ['2026-12-01', '2026-12-28'] };
  const dialog = page.getByRole('dialog', { name: 'Доставка по расписанию' });
  let saved: unknown = null;
  let attempt = 0;
  await page.route(api + '/delivery', async (r) => {
    if (r.request().method() === 'GET') {
      await expect(dialog.getByText('Загружаем настройку…')).toBeVisible();
      return r.fulfill({ contentType: 'application/json', body: JSON.stringify(saved) });
    }
    if (r.request().method() === 'PUT') {
      if (!attempt++)
        return r.fulfill({
          status: 422,
          json: { fields: [{ field: 'recipient_id', code: 'invalid_recipient' }] },
        });
      saved = r.request().postDataJSON();
    } else if (r.request().method() === 'DELETE') saved = null;
    return r.fulfill({ status: 204 });
  });
  await page.goto(path + '?' + new URLSearchParams({ filters: JSON.stringify(values) }));
  await openAction(page, 'По расписанию');
  await expect(dialog.getByLabel('Что отправлять')).toBeFocused();
  await expect(dialog.getByText('Доставка не настроена.')).toBeVisible();
  const submit = dialog.getByText('Сохранить доставку');
  await expect(submit).toBeDisabled();
  await dialog.getByLabel('Расписание').selectOption(id);
  await dialog.getByLabel('Получатель').selectOption(person);
  await dialog.getByLabel('Формат').selectOption('html');
  await submit.click();
  await expect(dialog.getByRole('alert')).toContainText('без автоматического удаления');
  await submit.click();
  await expect(dialog).toBeHidden();
  expect(saved).toMatchObject({
    cron_id: id,
    recipient_id: person,
    snapshot: { version: 3, format: 'html', values },
  });
  await page.goto(path);
  for (const theme of ['Тёмная', 'Светлая'] as const) {
    await accountAction(page, theme);
    await openAction(page, 'По расписанию');
    await expect(dialog.getByText(/Сохранено · HTML/)).toContainText(
      'Самара · period — 2026-12-01, 2026-12-28',
    );
    await expect(dialog.getByText('Текущие параметры · Без фильтров')).toBeVisible();
    await expect(dialog.getByLabel('Расписание')).toHaveValue(id);
    await expect(dialog.getByLabel('Получатель')).toHaveValue(person);
    await expect(dialog.getByLabel('Формат')).toHaveValue('html');
    await page.keyboard.press('Tab');
    await expect(dialog.getByLabel('Расписание')).toBeFocused();
    for (const width of [1920, 1280, 768, 360]) {
      await page.setViewportSize({ width, height: 800 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      expect(await dialog.evaluate((el) => el.scrollWidth === el.clientWidth)).toBe(true);
      if (process.env.PRISM_SCREENSHOTS)
        await page.screenshot({ path: '/tmp/04030' + theme + width + '.png' });
    }
    if (theme === 'Тёмная') {
      await page.keyboard.press('Escape');
      await expect(dashboardMenu(page)).toBeFocused();
    }
  }
  await dialog.getByLabel('Что отправлять').selectOption('panel');
  await dialog.getByRole('radio', { name: /Заказы/ }).check();
  await dialog.getByText('Заменить настройку').click();
  await expect(dialog).toBeHidden();
  expect(saved).toMatchObject({
    snapshot: { format: 'png', panels: [{ id: 'orders' }], values: {} },
  });
  await openAction(page, 'По расписанию');
  await expect(dialog.getByText(/Сохранено · PNG · orders/)).toBeVisible();
  await dialog.getByText('Остановить').click();
  const confirm = page.getByRole('dialog', { name: 'Остановить доставку?' });
  await expect(confirm.getByText('Отмена')).toBeFocused();
  await confirm.getByRole('button', { name: 'Остановить доставку' }).click();
  await expect(dialog).toBeHidden();
  expect(saved).toBeNull();
});

for (const guest of [false, true]) {
  test(
    '@UX01.01 CSV после возврата и применения фильтра ' + (guest ? 'по ссылке' : 'в кабинете'),
    async ({ page }) => {
      const token = 'x'.repeat(43);
      const api = '**/api/v1' + (guest ? '/public/dashboards/' + token : path);
      if (!guest) await session(page, 'viewer');
      const rows: Record<string, number> = { Рязань: 780, Москва: 1250 };
      await page.route(api + '/view', (r) => {
        const city = r.request().postDataJSON().values?.city;
        const visualization = {
          kind: 'table',
          columns: ['Город', 'Выручка'],
          rows: city ? [[city, rows[city]]] : [],
        };
        return r.fulfill({
          json: {
            ...layout,
            items: [{ panel: 'orders' }],
            tabs: [],
            filters: [{ id: 'city', type: 'text', scope: 'dashboard' }],
            export_panels: ['orders'],
            panels: { orders: { visualization } },
          },
        });
      });
      const requests: string[] = [];
      const files: string[] = [];
      page.on('download', (file) => files.push(file.suggestedFilename()));
      await page.route(api + '/export', (r) => {
        const body = r.request().postDataJSON();
        expect(body.format).toBe('csv');
        const city = body.values.city;
        requests.push(city);
        return r.fulfill({
          body: 'Город,Выручка\n' + city + ',' + rows[city],
          contentType: 'text/csv',
        });
      });
      await page.goto(guest ? '/shared/dashboards/' + token : path);
      const city = page.getByLabel('city', { exact: true });
      await city.fill('Рязань');
      await page.getByRole('button', { name: 'Применить' }).click();
      const panel = page.locator('article');
      await expect(panel).toContainText('Рязань');
      const dialog = page.getByRole('dialog');
      for (const [action, expected] of [
        ['Вернуть', 'Рязань'],
        ['Применить изменения', 'Москва'],
      ] as const) {
        if (!guest) await accountAction(page, action === 'Вернуть' ? 'Тёмная' : 'Светлая');
        if (page.viewportSize()?.width === 360)
          await page.getByRole('button', { name: /^Фильтры/ }).click();
        await city.fill('Москва');
        if (process.env.PRISM_SCREENSHOTS && !guest) {
          await page.getByText('Применить изменения').focus();
          await page.screenshot({ path: '/tmp/ux-filter-' + action + '.png' });
        }
        await openAction(page);
        await expect(dialog).toContainText('Рязань');
        await expect(dialog).toContainText('Москва');
        const csv = dialog.getByText('Скачать CSV');
        await expect(csv).toBeDisabled();
        if (!guest) await compare(page, 'ux01' + action);
        expect(requests).toEqual(action === 'Вернуть' ? [] : ['Рязань']);
        expect(files).toHaveLength(requests.length);
        await dialog.getByRole('button', { name: new RegExp(action) }).click();
        await expect(dialog.getByLabel('Что скачать')).toBeFocused();
        await expect(city).toHaveValue(expected);
        await expect(panel).toContainText(expected);
        await expect(dialog).toContainText(expected);
        const file = page.waitForEvent('download');
        await csv.click();
        expect(await readFile(await (await file).path(), 'utf8')).toBe(
          'Город,Выручка\n' + expected + ',' + rows[expected],
        );
        await expect(dialog).toBeHidden();
      }
      expect(requests).toEqual(['Рязань', 'Москва']);
      expect(files).toHaveLength(2);
    },
  );
}

test('@UX01.09 CSV одной панели по Рязани и всей сети, исключение из отбора', async ({ page }) => {
  await session(page, 'viewer');
  const api = '**/api/v1' + path;
  const rows = [
    ['Рязань', 780],
    ['Москва', 1250],
    ['Самара', 1300],
    ['Казань', 1350],
  ];
  function panel(rows: (string | number)[][]) {
    return {
      visualization: { kind: 'table', columns: ['Город', 'Сумма'], rows },
      data: {
        columns: [
          { name: 'Город', type: 'string' },
          { name: 'Сумма', type: 'number' },
        ],
        rows,
      },
    };
  }
  await page.route(api + '/view', (r) =>
    r.fulfill({
      json: {
        ...layout,
        name: 'Динамика продаж',
        items: [{ panel: 'region' }, { panel: 'orders' }],
        tabs: [],
        filters: [{ id: 'city', type: 'text', scope: 'dashboard', exclude: ['orders'] }],
        panels: {
          region: panel(r.request().postDataJSON().values?.city ? rows.slice(0, 1) : rows),
          orders: panel(rows),
        },
      },
    }),
  );
  function csv(count: number) {
    return (
      'Город;Сумма\n' +
      rows
        .slice(0, count)
        .map((row) => row.join(';'))
        .join('\n')
    );
  }
  const requests: unknown[] = [];
  await page.route(api + '/export', (r) => {
    const body = r.request().postDataJSON();
    requests.push(body);
    return r.fulfill({
      contentType: 'text/csv',
      body: csv(body.values.city && body.panels[0].id === 'region' ? 1 : 4),
    });
  });
  const city = { city: 'Рязань' };
  await page.goto(path + '?' + new URLSearchParams({ filters: JSON.stringify(city) }));
  const open = page.getByRole('button', { name: 'Меню панели Выручка' });
  const dialog = page.getByRole('dialog');
  async function fromPanel() {
    await open.press('Enter');
    await page.getByRole('menuitem', { name: 'Скачать данные' }).press('Enter');
    await expect(dialog.getByRole('checkbox', { checked: true })).toHaveCount(1);
    await expect(dialog.getByLabel(/Выручка/)).toBeChecked();
  }
  async function download(count: number) {
    await expect(dialog).toContainText('Динамика продаж');
    await expect(dialog).toContainText('Исходные значения');
    await expect(dialog).toContainText('Строк в просмотре: ' + count);
    const summary = await dialog.innerText();
    const file = page.waitForEvent('download');
    await dialog.getByText('Скачать CSV').click();
    const saved = await file;
    expect(await readFile(await saved.path(), 'utf8')).toBe(csv(count));
    await expect(dialog).toBeHidden();
    expect(summary).toContain(saved.suggestedFilename());
    return saved.suggestedFilename();
  }
  await page.getByLabel('city', { exact: true }).fill('Москва');
  await fromPanel();
  await expect(dialog.getByText('Скачать CSV')).toBeDisabled();
  await dialog.getByRole('button', { name: /Вернуть/ }).click();
  await expect(dialog).toContainText('Рязань');
  const filtered = await download(1);
  expect(filtered).toContain('Выручка');
  expect(filtered).toContain('с отбором');
  expect(filtered).not.toMatch(/Рязань|Москва/);
  await expect(open).toBeFocused();
  await page.getByRole('button', { name: 'Скачать', exact: true }).click();
  await dialog.getByLabel(/Заказы/).check();
  await expect(dialog).toContainText('Без фильтра «city»');
  expect(await download(4)).toContain('Заказы');
  await page.goto(path);
  await fromPanel();
  const all = await download(4);
  expect(all).toContain('Выручка');
  expect(all).toContain('без отбора');
  expect(all).not.toBe(filtered);
  expect(requests).toEqual(
    ['region', 'orders', 'region'].map((id, i) => ({
      version: 3,
      format: 'csv',
      panels: [{ id }],
      values: i === 2 ? {} : city,
    })),
  );
});

test('@UX01.09 выгрузка из повтора не раскрывает его значение в имени', async ({ page }) => {
  await session(page, 'viewer');
  const api = '**/api/v1' + path;
  await page.route(api + '/view', (r) =>
    r.fulfill({
      json: { ...layout, tabs: [], repeat: { orders: 'city' }, export_panels: ['orders'] },
    }),
  );
  await page.route(api + '/export', (r) => {
    expect(r.request().postDataJSON().panels).toEqual([
      { id: 'orders', repeat: { id: 'city', value: 'Самара' } },
    ]);
    return r.fulfill({ body: 'city\nСамара', contentType: 'text/csv' });
  });
  await page.goto(path);
  await page.getByRole('button', { name: 'Меню панели Заказы · Самара' }).click();
  await page.getByRole('menuitem', { name: 'Скачать данные' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('checkbox', { checked: true })).toHaveCount(1);
  await expect(dialog.getByRole('checkbox', { name: /Самара/ })).toBeChecked();
  const file = page.waitForEvent('download');
  await dialog.getByText('Скачать CSV').click();
  const saved = await file;
  expect(saved.suggestedFilename()).not.toContain('Самара');
  expect(await readFile(await saved.path(), 'utf8')).toBe('city\nСамара');
});
