import charts from '../../internal/export/layout/testdata/valid/charts.json' with { type: 'json' };
import { ownerRights } from './report-rights';
import { expect, test, type Page, type Route } from '@playwright/test';
import { contracts } from './contracts';
import { button, mock } from './graph-fixture';

const path = '**/api/v1/reports/42';
const me = {
  id: 'editor',
  login: 'anna',
  display_name: 'Анна Волкова',
  email: '',
  role: 'editor',
  source: 'local',
  permissions: [],
  groups: [],
  must_change_password: false,
  telegram_linked: false,
  personal_delivery: { email: null, telegram: null },
  csrf_token: 'csrf',
  report_timezone: 'Europe/Moscow',
};
const source = {
  id: 'src_postgres',
  component: 'src.postgres',
  connection: 'db',
  output: 'orders',
  properties: { query: 'select 1 as total' },
};
const output = {
  id: 'snk_report',
  component: 'snk.report',
  inputs: [source.id],
  properties: {
    title: 'Итоги',
    formats: ['html'],
    layout: {
      page: { orientation: 'portrait' },
      rows: [{ blocks: [{ id: 'sales', type: 'table', table: 'orders', w: 12 }] }],
    },
  },
};
const report = {
  schema_version: 2,
  name: 'Sales',
  title: 'Продажи',
  active: false,
  nodes: [source, output],
};
const field = (page: Page, name: string) => page.getByLabel(name, { exact: true });

function respond(route: Route, dsl: object, revision = 1, version = revision) {
  return route.fulfill({
    status: route.request().method() === 'POST' ? 201 : 200,
    headers: { ETag: '"report:42:' + revision + '"' },
    json: {
      id: '42',
      version,
      revision,
      active: 'active' in dsl && dsl.active,
      archived: false,
      ...ownerRights,
      dsl,
      access: { all: false, groups: [] },
    },
  });
}

async function save(page: Page) {
  await button(page, 'Сохранить').click();
  await button(page, 'Сохранить версию').click();
}

test.beforeEach(async ({ page }) => {
  await contracts(page);
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  await page.route(path, (r) => respond(r, report));
  await page.route('**/api/v1/reports/**/validate', (r) => r.fulfill({ json: { valid: true } }));
});

test('@F27 задержка PUT сохраняет новую правку и обновляет ETag', async ({ page }) => {
  let finish!: () => void;
  const wait = new Promise<void>((resolve) => {
    finish = resolve;
  });
  const matches: string[] = [];
  let server = report;
  await page.route(path, async (r) => {
    const req = r.request();
    if (req.method() === 'PUT') {
      matches.push(req.headers()['if-match']!);
      expect(req.headers()['x-csrf-token']).toBe('csrf');
      await wait;
      server = req.postDataJSON().dsl;
    }
    await respond(r, server, matches.length + 1);
  });
  await page.goto('/reports/42/edit');
  const title = field(page, 'Заголовок');
  await title.fill('Отправлено');
  await expect(button(page, 'Сохранить')).toBeEnabled();
  await save(page);
  await expect.poll(() => matches).toEqual(['"report:42:1"']);
  await title.fill('Новая правка');
  await button(page, 'Схема').click();
  await button(page, 'Добавить').click();
  await expect(button(page, 'Создать подключение')).toBeDisabled();
  await button(page, 'Свойства').click();
  finish();
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(server.title).toBe('Отправлено');
  await expect(title).toHaveValue('Новая правка');
  await expect(page.getByText('Несохранённые изменения')).toBeVisible();
  expect(matches).toHaveLength(1);
  await button(page, 'Схема').click();
  await button(page, 'Добавить').click();
  await button(page, 'Создать подключение').click();
  await expect(
    page
      .locator('header')
      .getByRole('button', { name: 'Сохранить', exact: true, includeHidden: true }),
  ).toBeDisabled();
  await page.getByRole('dialog').getByRole('button', { name: 'Закрыть', exact: true }).click();
  await save(page);
  await expect(page.getByText('Без изменений')).toBeVisible();
  expect(matches).toEqual(['"report:42:1"', '"report:42:2"']);
  expect(server.title).toBe('Новая правка');
});

test('@F27 @R03 создание без JSON, комментарий и повторное открытие', async ({ page }) => {
  let checked: object | undefined;
  let created: object | undefined;
  await page.route('**/api/v1/reports/validate', (r) => {
    checked = r.request().postDataJSON().dsl;
    return r.fulfill({ json: { valid: true } });
  });
  await page.route('**/api/v1/reports', (r) => {
    const request = r.request();
    expect(request.method()).toBe('POST');
    expect(request.headers()['if-match']).toBeUndefined();
    expect(request.postDataJSON()).toEqual({ dsl: checked, comment: 'Первая версия' });
    created = request.postDataJSON().dsl;
    return respond(r, created!);
  });
  await page.route(path, (r) => respond(r, created!));
  await page.goto('/reports/new');
  await field(page, 'Имя').fill(report.name);
  await field(page, 'Условие доставки (CEL)').fill('true');
  await field(page, 'Заголовок').fill(report.title);
  await button(page, 'Схема').click();
  await button(page, 'Добавить').click();
  await button(page, 'Добавить db · postgres · Личное').click();
  await expect(field(page, 'Подключение')).toHaveValue(source.connection);
  await field(page, 'Выходная таблица').fill(source.output);
  await field(page, 'SQL').fill(source.properties.query);
  await button(page, 'Добавить').click();
  await button(page, 'Добавить snk.report').click();
  await field(page, 'Добавить вход').selectOption(source.id);
  await field(page, 'Заголовок').fill(output.properties.title);
  await field(page, 'HTML').check();
  await button(page, 'Макет').click();
  await button(page, 'Добавить · Текст').click();
  await field(page, 'Текст блока').fill('Всего заказов');
  await button(page, 'Сохранить').click();
  await field(page, 'Комментарий').fill('Первая версия');
  await button(page, 'Сохранить версию').click();
  await expect(page).toHaveURL(/\/reports\/42\/edit$/);
  expect(created).toMatchObject({
    ...report,
    nodes: [
      source,
      {
        ...output,
        properties: {
          ...output.properties,
          layout: { rows: [{ blocks: [{ type: 'text', text: 'Всего заказов' }] }] },
        },
      },
    ],
  });
  await page.reload();
  await expect(page.getByText('Версия 1 · Ревизия 1')).toBeVisible();
  await expect(field(page, 'Имя')).toHaveJSProperty('readOnly', true);
  await expect(field(page, 'Активен')).toBeVisible();
  await expect(field(page, 'Активен')).not.toBeChecked();
  await button(page, 'Схема').click();
  await button(page, 'Выбрать ' + source.id).click();
  await expect(field(page, 'Подключение')).toHaveValue(source.connection);
  await button(page, 'Макет').click();
  await page.getByRole('button', { name: /^Блок / }).click();
  await expect(field(page, 'Текст блока')).toHaveValue('Всего заказов');
});

for (const [status, error] of [
  [409, 'version_conflict'],
  [428, 'if_match_required'],
  [500, 'internal_error'],
] as const)
  test('@G03 № 148 № 162 @F27 свежая база и ручной перенос после ' + status, async ({ page }) => {
    const matches: string[] = [];
    let server: object = report;
    await page.route(path, async (r) => {
      const req = r.request();
      if (req.method() === 'GET') return respond(r, server, matches.length + 1);
      matches.push(req.headers()['if-match']!);
      if (matches.length === 1) {
        server = { ...report, title: 'На сервере', dedup: true };
        return r.fulfill({ status, json: { error, revision: 2, etag: '"report:42:2"' } });
      }
      server = req.postDataJSON().dsl;
      return respond(r, server, 3);
    });
    await page.goto('/reports/42/edit');
    const title = field(page, 'Заголовок');
    await title.fill('Моя правка');
    await save(page);
    await expect(page.getByText(/Отчёт на сервере изменился/)).toBeVisible();
    await expect(title).toHaveValue('Моя правка');
    await button(page, 'Перенести правки').click();
    const merged = field(page, 'Вариант · title');
    await expect(button(page, 'Применить перенос')).toBeDisabled();
    await merged.selectOption('local');
    if (status === 409) {
      const checked = page.waitForResponse('**/api/v1/auth/me');
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
      await checked;
      await expect(merged).toHaveValue('local');
    }
    await button(page, 'Применить перенос').click();
    await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
    expect(matches).toEqual(['"report:42:1"']);
    await save(page);
    await expect(page.getByText('Версия 3 · Ревизия 3')).toBeVisible();
    expect(matches).toEqual(['"report:42:1"', '"report:42:2"']);
    expect(server).toMatchObject({ title: 'Моя правка', dedup: true });
  });

test('@R04 @F27 потеря подключения между проверкой и записью оставляет ввод', async ({ page }) => {
  await page.goto('/reports/42/edit');
  const title = field(page, 'Заголовок');
  await title.fill('Заказы');
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.getByRole('button', { name: 'Развернуть меню' }).click();
  await page
    .getByRole('navigation', { name: 'Навигация кабинета' })
    .getByRole('link', { name: 'Отчёты', exact: true })
    .click();
  await page.getByRole('link', { name: 'Создать отчёт' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('button', { name: 'Остаться' })).toBeFocused();
  await dialog.getByRole('button', { name: 'Сохранить' }).click();
  await expect(button(page, 'Сохранить версию')).toBeEnabled();
  await page.route(path, (r) =>
    r.fulfill({
      status: 422,
      json: {
        error: 'validation_failed',
        fields: [
          { path: '/nodes/0/connection', code: 'not_found', message: 'Подключение db удалено' },
        ],
      },
    }),
  );
  await button(page, 'Сохранить версию').click();
  await expect(page.getByText(/Подключение не найдено/).first()).toBeVisible();
  await expect(page).toHaveURL(/\/reports\/42\/edit$/);
  await expect(title).toHaveValue('Заказы');
  await expect(page.getByText('Версия 1 · Ревизия 1')).toBeVisible();
});

test('@F27 включение и выключение с подтверждением до полной записи', async ({ page }) => {
  const initial = { ...report, recipients: ['team'], crons: ['daily'] };
  const writes: object[] = [];
  await page.route(path, (r) => {
    if (r.request().method() === 'PUT') writes.push(r.request().postDataJSON().dsl);
    return respond(r, writes.at(-1) ?? initial, writes.length + 1);
  });
  await page.goto('/reports/42/edit');
  for (const active of [true, false]) {
    await field(page, 'Активен').setChecked(active);
    await button(page, 'Сохранить').click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByRole('table')).toContainText('active');
    await expect(dialog).toContainText('team');
    await expect(dialog).toContainText('daily');
    await expect(dialog).toContainText(/снимок/);
    await button(page, 'Отмена').click();
    expect(writes).toHaveLength(active ? 0 : 1);
    await save(page);
    await expect(page.getByText('Без изменений')).toBeVisible();
    expect(writes.at(-1)).toEqual({ ...initial, active });
  }
  expect(writes).toHaveLength(2);
});

test('@F27 неподдерживаемый формат не позволяет записать документ', async ({ page }) => {
  await page.goto('/reports/42/edit');
  await button(page, 'Макет').click();
  await field(page, 'TEXT').check();
  await button(page, 'Сохранить').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText(/TEXT — нет поддерживаемых блоков/);
  await expect(button(page, 'Сохранить версию')).toBeDisabled();
});

test('@F27 занятое имя оставляет документ и комментарий после POST', async ({ page }) => {
  await page.route('**/api/v1/reports/validate', (r) => r.fulfill({ json: { valid: true } }));
  await page.route('**/api/v1/reports', (r) =>
    r.fulfill({ status: 409, json: { error: 'report_name_conflict' } }),
  );
  await page.goto('/reports/new');
  await button(page, 'JSON').click();
  const raw = JSON.stringify(report);
  await field(page, 'JSON отчёта').fill(raw);
  await button(page, 'Применить').click();
  await button(page, 'Сохранить').click();
  await field(page, 'Комментарий').fill('Сохранить после переименования');
  await button(page, 'Сохранить версию').click();
  await expect(page.getByText(/Имя занято/)).toBeVisible();
  await expect(field(page, 'JSON отчёта')).toHaveValue(JSON.stringify(report, null, 2));
  await button(page, 'Сохранить').click();
  await expect(field(page, 'Комментарий')).toHaveValue('Сохранить после переименования');
});

test('@F27 возврат владельца проверяет ревизию, при смене учётки ввод удаляется', async ({
  page,
}) => {
  await page.goto('/reports/42/edit');
  const title = field(page, 'Заголовок');
  await title.fill('Не опубликовано');
  let owner = '';
  await page.route('**/api/v1/auth/me', (r) =>
    owner ? r.fulfill({ json: { ...me, id: owner } }) : r.fulfill({ status: 401 }),
  );
  const focus = () => page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await focus();
  await expect(button(page, 'Войти')).toBeVisible();
  await expect(title).toHaveCount(0);
  await page.route(path, (r) => respond(r, report, 2, 1));
  owner = me.id;
  await focus();
  await expect(page.getByText(/Отчёт на сервере изменился/)).toBeVisible();
  await expect(title).toHaveValue('Не опубликовано');
  owner = 'other';
  await focus();
  await expect(title).toHaveValue(report.title);
  await expect(button(page, 'Перенести правки')).toHaveCount(0);
});

test('@F27 ошибка старой записи не помечает новое значение поля', async ({ page }) => {
  await page.goto('/reports/42/edit');
  let intercept!: (request: Route) => void;
  const pending = new Promise<Route>((resolve) => {
    intercept = resolve;
  });
  const title = field(page, 'Заголовок');
  await title.fill('Отправлено');
  await page.route(path, intercept);
  await save(page);
  const request = await pending;
  await title.fill('Исправлено');
  await request.fulfill({
    status: 422,
    json: {
      error: 'validation_failed',
      fields: [{ path: '/title', code: 'invalid', message: 'Старая ошибка' }],
    },
  });
  await expect(page.getByText('Не удалось сохранить предыдущую правку.')).toBeVisible();
  await expect(page.getByText(/Старая ошибка/)).toHaveCount(0);
  await expect(title).toHaveValue('Исправлено');
});

test('@F27 правка до ответа validate требует нового подтверждения', async ({ page }) => {
  let finish!: () => void;
  const gate = new Promise<void>((resolve) => {
    finish = resolve;
  });
  await page.route('**/api/v1/reports/42/validate', async (route) => {
    await gate;
    await route.fulfill({ json: { valid: true } });
  });
  const methods: string[] = [];
  page.on('request', (request) => methods.push(request.method()));
  await page.goto('/reports/42/edit');
  const title = field(page, 'Заголовок');
  await title.fill('Первый');
  const sent = page.waitForRequest('**/api/v1/reports/42/validate');
  await save(page);
  await sent;
  await title.fill('Другой');
  finish();
  await expect(page.getByText(/Подтвердите запись снова/)).toBeVisible();
  expect(methods).not.toContain('PUT');
});

test('@F27 после отказа CSRF автор повторяет запись вручную', async ({ page }) => {
  await page.goto('/reports/42/edit');
  const title = field(page, 'Заголовок');
  await title.fill('Правка при смене CSRF');
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, csrf_token: 'next' } }));
  let attempts = 0;
  await page.route(path, (r) => {
    const req = r.request();
    if (req.method() !== 'PUT') return respond(r, report);
    if (++attempts === 1) return r.fulfill({ status: 403, json: { error: 'csrf_failed' } });
    expect(req.headers()['x-csrf-token']).toBe('next');
    return respond(r, req.postDataJSON().dsl, 2);
  });
  await save(page);
  await expect(page.getByText(/повторите действие вручную/).first()).toBeVisible();
  await expect(title).toHaveValue('Правка при смене CSRF');
  expect(attempts).toBe(1);
  await save(page);
  await expect(page.getByText('Без изменений')).toBeVisible();
  expect(attempts).toBe(2);
});

test('@F27 подтверждённая потеря отчёта закрывает документ', async ({ page }) => {
  await page.goto('/reports/42/edit');
  const title = field(page, 'Заголовок');
  await title.fill('Скрыть');
  await page.route(path, (r) => r.fulfill({ status: 404, json: { error: 'not_found' } }));
  const read = page.waitForRequest((r) => r.method() === 'GET' && r.url().endsWith('/reports/42'));
  await save(page);
  await read;
  await expect(title).toHaveCount(0);
});

test('@R21 размеры всех типов сохраняются с клавиатуры и читаются после открытия', async ({
  page,
}) => {
  const blocks = [
    { type: 'table', table: 'orders' },
    { type: 'metric', table: 'orders', field: 'total' },
    { type: 'chart', table: 'orders', kind: 'gauge', value: 'total', height: 's' },
    { type: 'text', text: 'Заказы' },
    { type: 'heading', text: 'Итоги' },
    { type: 'divider' },
  ].map((block) => ({ ...block, id: block.type, w: 12 }));
  const layout = {
    page: output.properties.layout.page,
    rows: blocks.map((block) => ({ blocks: [block] })),
  };
  const original = {
    ...report,
    nodes: [source, { ...output, properties: { ...output.properties, layout } }],
  };
  let saved: object | undefined;
  await page.route(path, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postDataJSON().dsl;
    return respond(r, saved ?? original, saved ? 2 : 1);
  });
  await page.goto('/reports/42/edit');
  await button(page, 'Макет').click();
  await expect(button(page, 'Отменить')).toBeDisabled();
  await expect(page.getByText('Без изменений')).toBeVisible();
  const width = field(page, 'Ширина блока');
  const height = field(page, 'Высота блока, пикс.');
  const resized = blocks.map((b, i) => ({ ...b, w: i + 3, height_px: 200 + i * 20 }));
  for (const block of resized) {
    await page.getByRole('button', { name: new RegExp('^Блок ' + block.id + ' ·') }).press('Enter');
    await width.fill(String(block.w));
    await width.press('Tab');
    await expect(height).toBeFocused();
    await height.fill(String(block.height_px));
    await height.press('Tab');
  }
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  await page.reload();
  await button(page, 'JSON').click();
  const dsl = JSON.parse(await field(page, 'JSON отчёта').inputValue());
  expect(dsl.nodes[1].properties.layout).toEqual({
    ...layout,
    rows: resized.map((block) => ({ blocks: [block] })),
  });
  await button(page, 'Макет').click();
  await expect(button(page, 'Отменить')).toBeDisabled();
});

test('@G03 № 143 ширина блока Orders видна без раскрытия nodes', async ({ page }) => {
  const orders = { ...report, name: 'Orders', active: true };
  await page.route(path, (r) => respond(r, orders));
  await page.goto('/reports/42/edit');
  await button(page, 'Макет').click();
  await page.getByRole('button', { name: /^Блок sales ·/ }).click();
  await field(page, 'Ширина блока').fill('8');
  await field(page, 'Ширина блока').press('Tab');
  await button(page, 'Сохранить').click();
  const dialog = page.getByRole('dialog');
  const row = dialog.getByRole('row').filter({ hasText: 'snk_report' });
  await expect(row).toContainText(/sales.*w/);
  await expect(row.getByRole('cell')).toHaveText(['12', '8']);
  await expect(dialog.getByText(/select 1 as total/).first()).toBeHidden();
  await dialog.getByText('Полный JSON').click();
  await expect(dialog.getByText(/select 1 as total/).first()).toBeVisible();
});

test('@G03 № 148 активность и заголовок, пустой выбор, отмена и повторный конфликт', async ({
  page,
}) => {
  let writes = 0;
  await page.route(path, (r) => {
    if (r.request().method() === 'GET')
      return respond(r, { ...report, active: writes === 1 }, writes + 1);
    writes++;
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await page.goto('/reports/42/edit');
  const title = field(page, 'Заголовок');
  await title.fill('Мой заголовок');
  await save(page);
  await button(page, 'Перенести правки').click();
  const pick = field(page, 'Вариант · title');
  const apply = button(page, 'Применить перенос');
  await expect(apply).toBeDisabled();
  await pick.selectOption('local');
  await expect(apply).toBeEnabled();
  await pick.selectOption('server');
  await expect(apply).toBeDisabled();
  await button(page, 'Отмена').click();
  await expect(title).toHaveValue('Мой заголовок');
  await expect(button(page, 'Отменить')).toBeEnabled();
  await button(page, 'Перенести правки').click();
  await pick.selectOption('local');
  await apply.click();
  await expect(field(page, 'Активен')).toBeChecked();
  await expect(title).toHaveValue('Мой заголовок');
  expect(writes).toBe(1);
  await save(page);
  await button(page, 'Перенести правки').click();
  await expect(page.getByRole('dialog')).toContainText('Мой заголовок');
  await button(page, 'Отказаться от своих правок').click();
  await expect(button(page, 'Отмена')).toBeFocused();
  await button(page, 'Подтвердить отказ').click();
  await expect(title).toHaveValue(report.title);
  expect(writes).toBe(2);
});

test('@B07 № 109 проверка описания и подтверждение перечитывают ограничения доставки', async ({
  page,
}) => {
  const name = 'Дежурная смена · Демо';
  const cron = 'Смена в 09:00';
  const dsl = { ...report, recipients: [name], crons: [cron] };
  const actions = { use: true, view: false };
  let saved: object | undefined;
  await page.route(path, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postDataJSON().dsl;
    return respond(r, saved ?? dsl, saved ? 2 : 1);
  });
  let disabled = true;
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [
          {
            name,
            actions,
            type: 'tg',
            available: false,
            delivery_issue: { reason: 'unavailable' },
          },
        ],
      },
    }),
  );
  await page.route('**/api/v1/crons?*', (r) =>
    r.fulfill({ json: { total: 1, items: [{ name: cron, actions, enabled: !disabled }] } }),
  );
  await page.goto('/reports/42/edit');
  await field(page, 'Заголовок').fill('Новая смена');
  await button(page, 'Проверить').click();
  const result = page.getByRole('status').filter({ hasText: 'Проверка пройдена' });
  await expect(result).toContainText('не гарантирует доставку');
  await expect(result).toContainText(/Дежурная смена · Демо.*даже при ручном запуске/);
  await expect(result).toContainText(/Смена в 09:00.*не запустит отчёт автоматически/);
  const dialog = page.getByRole('dialog');
  await button(page, 'Сохранить').click();
  await expect(dialog).toContainText('даже при ручном запуске');
  await expect(dialog).toContainText('не запустит отчёт автоматически');
  await button(page, 'Отмена').click();
  disabled = false;
  await page.route(
    '**/api/v1/recipients?*',
    (r) => r.fulfill({ status: 500, json: { error: 'internal_error' } }),
    { times: 1 },
  );
  await button(page, 'Сохранить').click();
  await expect(dialog).toContainText('Не удалось проверить');
  await button(page, 'Отмена').click();
  await button(page, 'Сохранить').click();
  await expect(dialog).toContainText('даже при ручном запуске');
  await expect(dialog).not.toContainText('не запустит отчёт автоматически');
  disabled = true;
  await button(page, 'Сохранить версию').click();
  await expect(dialog).toContainText('Условия доставки изменились');
  await expect(dialog).toContainText('не запустит отчёт автоматически');
  expect(saved).toBeUndefined();
  await button(page, 'Сохранить версию').click();
  await expect.poll(() => saved).toEqual({ ...dsl, title: 'Новая смена' });
});

test('@E03 №031, 032 замена всех ролей 14 видов, запись и повторное открытие', async ({ page }) => {
  test.setTimeout(120000);
  const names = ['day', 'region', 'country', 'revenue', 'orders'];
  const columns = names.map((name, i) => ({
    name,
    type: i === 0 ? 'date' : i < 3 ? 'string' : 'integer',
  }));
  const transform = {
    id: 'calc',
    component: 'xf.lua',
    inputs: [source.id],
    properties: {
      script_name: 'sales',
      outputs: ['data', 'single'].map((name) => ({ name, columns })),
    },
  };
  const nodes = [source, transform, { ...output, inputs: ['calc'], properties: charts }];
  let saved: object | undefined;
  await page.route(path, (r) => {
    if (r.request().method() === 'PUT') saved = r.request().postDataJSON().dsl;
    return respond(r, saved ?? { ...report, nodes }, saved ? 2 : 1);
  });
  await page.goto('/reports/42/edit');
  await button(page, 'Макет').click();
  await expect(button(page, 'Отменить')).toBeDisabled();
  for (const { blocks } of charts.layout.rows)
    for (const chart of blocks) {
      await page.getByRole('button', { name: new RegExp('^Блок ' + chart.id + ' ·') }).click();
      const fields = page.locator('input[role=combobox][name]:not([name=kind], [name$="/color"])');
      expect(await fields.count()).toBeGreaterThan(0);
      for (const input of await fields.all()) {
        const original = (await input.inputValue()) || 'region';
        const position = names.indexOf(original);
        expect(position).toBeGreaterThanOrEqual(0);
        await input.fill('old');
        await input.press('ArrowDown');
        await expect(page.getByRole('listbox')).toBeVisible();
        for (let i = 0; i <= position; i++) await input.press('ArrowDown');
        await input.press('Enter');
        await expect(input).toHaveValue(original);
      }
    }
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  await page.reload();
  await button(page, 'JSON').click();
  const expected = structuredClone(charts);
  Object.assign(expected.layout.rows[2]!.blocks[0]!, { split_by: 'region' });
  expect(JSON.parse(await field(page, 'JSON отчёта').inputValue()).nodes.at(-1).properties).toEqual(
    expected,
  );
  await button(page, 'Макет').click();
  await expect(button(page, 'Отменить')).toBeDisabled();
});

test('@D11.01.1 № 037 порядок полей после сохранения и открытия схемы', async ({ page }) => {
  const operation = {
    id: 'selection',
    component: 'xf.project',
    inputs: ['prepare'],
    output: 'orders',
    properties: { table: 'raw', fields: ['paid'] },
  };
  let server = {
    ...report,
    nodes: [
      { ...source, output: 'raw', properties: { query: 'select 1 as id, true as paid' } },
      {
        id: 'prepare',
        component: 'xf.lua',
        inputs: [source.id],
        properties: {
          script: 'return {raw = inputs.raw}',
          outputs: [
            {
              name: 'raw',
              columns: [
                { name: 'id', type: 'integer' },
                { name: 'paid', type: 'boolean' },
              ],
            },
          ],
        },
      },
      operation,
      { ...output, inputs: [operation.id] },
    ],
  };
  let revision = 1;
  await page.route(path, async (route) => {
    if (route.request().method() === 'PUT') {
      server = route.request().postDataJSON().dsl;
      revision++;
    }
    await respond(route, server, revision);
  });
  async function selectOperation() {
    await page.goto('/reports/42/edit');
    await button(page, 'Схема').click();
    await button(page, 'Выбрать selection').click();
  }
  await selectOperation();
  await button(page, 'Добавить поле').click();
  await expect(field(page, 'Поле 2')).toBeFocused();
  const suggestions = await field(page, 'Поле 2').evaluate((input: HTMLInputElement) =>
    Array.from(input.list!.options, (option) => option.value),
  );
  expect(suggestions).toEqual(['id', 'paid']);
  await field(page, 'Поле 1').fill('id');
  await field(page, 'Поле 2').fill(suggestions[1]!);
  await button(page, 'Переместить поле 2 вверх').press('Enter');
  await expect(field(page, 'Поле 1')).toHaveValue('paid');
  await expect(button(page, 'Переместить поле 1 вверх')).toBeFocused();
  await button(page, 'Добавить поле').press('Enter');
  await button(page, 'Удалить поле 3').press('Enter');
  await expect(button(page, 'Удалить поле 2')).toBeFocused();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(server.nodes[2]).toEqual({
    ...operation,
    properties: { table: 'raw', fields: ['paid', 'id'] },
  });
  await selectOperation();
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(field(page, 'Поле 1')).toHaveValue('paid');
  await expect(field(page, 'Поле 2')).toHaveValue('id');
  await expect(field(page, 'Выходная таблица')).toHaveValue('orders');
});

async function fieldOperation(
  page: Page,
  operation: { id: string },
  second?: typeof source,
  query = 'select 1 as id, 2 as amount',
) {
  let server = {
    evaluation: 'true',
    ...report,
    nodes: [
      { ...source, output: 'raw', properties: { query } },
      operation,
      ...(second ? [second] : []),
      { ...output, inputs: [operation.id] },
    ],
  };
  let revision = 1;
  await page.route(path, async (route) => {
    if (route.request().method() === 'PUT') {
      server = route.request().postDataJSON().dsl;
      revision++;
    }
    await respond(route, server, revision);
  });
  async function selectOperation() {
    await page.goto('/reports/42/edit');
    await button(page, 'Схема').click();
    await button(page, 'Выбрать ' + operation.id).click();
  }
  await selectOperation();
  return { selectOperation, saved: () => server.nodes[1] };
}

test('@D11.01.2 № 037 разовый импорт пар переименования', async ({ page }) => {
  const operation = {
    id: 'rename',
    component: 'xf.rename',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', mapping: [{ from: 'id', to: 'order_id' }] },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  await button(page, 'Добавить пару').press('Enter');
  await expect(field(page, 'Исходное имя 2')).toBeFocused();
  await button(page, 'Удалить пару 2').press('Enter');
  await expect(button(page, 'Удалить пару 1')).toBeFocused();
  const requests: string[] = [];
  page.on('request', (request) => requests.push(request.url(), request.postData() ?? ''));
  const file = page.locator('input[type=file]');
  await file.setInputFiles({
    name: 'private-names.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from('from,to\nid,ignored_private_name\namount,sum'),
  });
  await expect(field(page, 'Новое имя 2')).toHaveValue('sum');
  await expect(file).toHaveValue('');
  await field(page, 'Новое имя 2').fill('total');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: {
      table: 'raw',
      mapping: [
        { from: 'id', to: 'order_id' },
        { from: 'amount', to: 'total' },
      ],
    },
  });
  expect(requests.join(' ')).not.toMatch(/private-names|ignored_private_name|data:text\/csv/);
  await selectOperation();
  await expect(field(page, 'Новое имя 1')).toHaveValue('order_id');
  await expect(field(page, 'Новое имя 2')).toHaveValue('total');
  await expect(file).toHaveValue('');

  await file.setInputFiles({
    name: 'pairs.yaml',
    mimeType: 'application/yaml',
    buffer: Buffer.from('paid: status\t# private-comment'),
  });
  await expect(field(page, 'Новое имя 3')).toHaveValue('status');
  await button(page, 'Удалить пару 3').click();

  // Задерживаем только чтение следующего файла до ручной правки.
  await page.evaluate(() => {
    const read = File.prototype.arrayBuffer;
    File.prototype.arrayBuffer = async function () {
      await new Promise<void>((resolve) =>
        window.addEventListener('finish-import', () => resolve(), { once: true }),
      );
      return read.call(this);
    };
  });
  await file.setInputFiles({
    name: 'delayed.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from('paid,status'),
  });
  await field(page, 'Новое имя 1').fill('edited');
  await page.evaluate(() => window.dispatchEvent(new Event('finish-import')));
  await expect(button(page, 'Импортировать пары')).toBeEnabled();
  await expect(field(page, 'Новое имя 1')).toHaveValue('edited');
  await expect(field(page, 'Новое имя 3')).toHaveCount(0);
});

test('@D11.02.1 № 037 смена типа, округление и ошибки после открытия схемы', async ({ page }) => {
  const onError = page.getByRole('combobox', { name: 'При ошибке', exact: true });
  const operation = {
    id: 'cast',
    component: 'xf.cast',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', casts: [{ column: 'id', target_type: 'int64' }] },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  await expect(onError).toHaveValue('null');
  await expect(field(page, 'Округление 1')).toHaveValue('half_away');
  await onError.selectOption('fail');
  await button(page, 'Добавить правило').press('Enter');
  await expect(field(page, 'Поле 2')).toBeFocused();
  await field(page, 'Поле 2').fill('amount');
  await field(page, 'Тип 2').selectOption('date');
  await field(page, 'Формат даты 2').fill('%d/%m/%Y');
  await field(page, 'Тип 2').selectOption('decimal');
  await expect(field(page, 'Формат даты 2')).toHaveCount(0);
  await field(page, 'Округление 2').selectOption('half_even');
  await field(page, 'При ошибке 2').selectOption('null');
  await field(page, 'Округление 1').selectOption('floor');
  await field(page, 'Тип 1').selectOption('timestamp');
  await expect(field(page, 'Округление 1')).toHaveCount(0);
  await field(page, 'Формат даты 1').fill('%Y%m%d');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: {
      table: 'raw',
      on_error: 'fail',
      casts: [
        { column: 'id', target_type: 'timestamp', format: '%Y%m%d' },
        { column: 'amount', target_type: 'decimal', rounding: 'half_even', on_error: 'null' },
      ],
    },
  });
  await selectOperation();
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(field(page, 'Выходная таблица')).toHaveValue('orders');
  await expect(onError).toHaveValue('fail');
  await expect(field(page, 'При ошибке 1')).toHaveValue('');
  await expect(field(page, 'Формат даты 1')).toHaveValue('%Y%m%d');
  await expect(field(page, 'Тип 2')).toHaveValue('decimal');
  await expect(field(page, 'Округление 2')).toHaveValue('half_even');
  await expect(field(page, 'При ошибке 2')).toHaveValue('null');
  await button(page, 'Удалить правило 2').press('Enter');
  await expect(button(page, 'Удалить правило 1')).toBeFocused();
});

test('@D11.02.2 № 037 вложенное выражение и точная константа после сохранения', async ({
  page,
}) => {
  const operation = {
    id: 'calc',
    component: 'xf.addcol',
    inputs: [source.id],
    output: 'orders',
    properties: {
      table: 'raw',
      column: 'total',
      target_type: 'decimal',
      expression: { column: 'amount' },
    },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  await field(page, 'Выражение').selectOption('mul');
  await field(page, 'Выражение 1').selectOption('add');
  await expect(field(page, 'Поле 1.1')).toHaveValue('amount');
  await field(page, 'Выражение 1.2').selectOption('constant');
  await page
    .getByRole('combobox', { name: 'Тип константы 1.2', exact: true })
    .selectOption('decimal');
  const value = '9007199254740993.12345';
  await page.getByRole('textbox', { name: 'Константа 1.2', exact: true }).fill(value);
  await field(page, 'Поле 2').fill('id');
  await field(page, 'Входная таблица').fill('raw2');
  await expect(field(page, 'Поле 2')).toHaveValue('id');
  await field(page, 'Входная таблица').fill('raw');
  await page
    .getByRole('combobox', { name: 'Округление до 4 знаков', exact: true })
    .selectOption('floor');
  await page.getByRole('combobox', { name: 'Тип результата', exact: true }).selectOption('string');
  await expect(
    page.getByRole('combobox', { name: 'Округление до 4 знаков', exact: true }),
  ).toHaveCount(0);
  await page.getByRole('combobox', { name: 'Тип результата', exact: true }).selectOption('decimal');
  await expect(
    page.getByRole('combobox', { name: 'Округление до 4 знаков', exact: true }),
  ).toHaveValue('half_away');
  await page
    .getByRole('combobox', { name: 'Округление до 4 знаков', exact: true })
    .selectOption('half_even');
  await page.getByRole('combobox', { name: 'При ошибке', exact: true }).selectOption('fail');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: {
      ...operation.properties,
      rounding: 'half_even',
      on_error: 'fail',
      expression: {
        op: 'mul',
        left: { op: 'add', left: { column: 'amount' }, right: { type: 'decimal', value } },
        right: { column: 'id' },
      },
    },
  });
  await selectOperation();
  await expect(page.getByRole('textbox', { name: 'Константа 1.2', exact: true })).toHaveValue(
    value,
  );
  await expect(field(page, 'Выражение 1')).toHaveValue('add');
  await expect(
    page.getByRole('combobox', { name: 'Округление до 4 знаков', exact: true }),
  ).toHaveValue('half_even');
});

test('@D11.02.2 № 037 порядок заполнения NULL с клавиатуры', async ({ page }) => {
  const operation = {
    id: 'fill',
    component: 'xf.coalesce',
    inputs: [source.id],
    output: 'orders',
    properties: {
      table: 'raw',
      column: 'filled',
      target_type: 'string',
      values: [{ column: 'id' }, { column: 'amount' }],
    },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  await button(page, 'Добавить значение').press('Enter');
  await expect(field(page, 'Источник 3')).toBeFocused();
  await field(page, 'Источник 3').selectOption('constant');
  await page
    .getByRole('textbox', { name: 'Константа 3', exact: true })
    .fill('Нет данных\nПроверьте источник');
  await button(page, 'Переместить значение 2 вверх').press('Enter');
  await expect(button(page, 'Переместить значение 1 вверх')).toBeFocused();
  await button(page, 'Удалить значение 2').press('Enter');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: {
      ...operation.properties,
      values: [{ column: 'amount' }, { type: 'string', value: 'Нет данных\nПроверьте источник' }],
    },
  });
  await selectOperation();
  await expect(field(page, 'Поле 1')).toHaveValue('amount');
  await expect(page.getByRole('textbox', { name: 'Константа 2', exact: true })).toHaveValue(
    'Нет данных\nПроверьте источник',
  );
});

test('@D11.02.3 № 037 сравнение полей с клавиатуры и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'compare',
    component: 'xf.compare',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', left: 'id', right: 'amount', column: 'same' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const op = page.getByRole('combobox', { name: 'Сравнение', exact: true });
  await expect(op).toHaveValue('eq');
  const left = field(page, 'Левое поле');
  const right = field(page, 'Правое поле');
  const suggestions = (input: HTMLInputElement) => input.list?.id;
  const list = await left.evaluate(suggestions);
  expect(list).toBeTruthy();
  expect(await right.evaluate(suggestions)).toBe(list);
  await left.fill('amount');
  await left.press('Tab');
  await expect(op).toBeFocused();
  await op.press('End');
  await expect(op).toHaveValue('ge');
  await op.press('Tab');
  await expect(right).toBeFocused();
  await right.fill('id');
  await field(page, 'Новое поле').fill('enough');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: { table: 'raw', left: 'amount', op: 'ge', right: 'id', column: 'enough' },
  });
  await selectOperation();
  await expect(left).toHaveValue('amount');
  await expect(op).toHaveValue('ge');
  await expect(right).toHaveValue('id');
  await expect(field(page, 'Новое поле')).toHaveValue('enough');
});

test('@D11.03.1 № 037 фильтр строк с клавиатуры и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'filtered',
    component: 'xf.filter',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', conditions: [{ column: 'amount', op: 'eq', values: ['1'] }] },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const choice = (name: string) => page.getByRole('combobox', { name, exact: true });
  const literal = (name: string) => page.getByRole('textbox', { name, exact: true });
  const mode = choice('Оставить строки');
  const match = choice('Должны выполняться');
  await mode.press('End');
  await mode.press('Tab');
  await expect(match).toBeFocused();
  await match.press('End');
  await choice('Оператор 1').selectOption('between');
  await literal('До 1').fill('12');
  const add = button(page, 'Добавить условие');
  await add.press('Enter');
  const second = field(page, 'Поле 2');
  await expect(second).toBeFocused();
  await second.fill('id');
  await choice('Оператор 2').selectOption('in');
  await literal('Значение 2.1').fill('2');
  await button(page, 'Добавить значение').press('Enter');
  await expect(literal('Значение 2.2')).toBeFocused();
  await literal('Значение 2.2').fill('3\n');
  await button(page, 'Добавить значение').press('Enter');
  await button(page, 'Удалить значение 2.3').press('Enter');
  await add.press('Enter');
  await button(page, 'Удалить условие 3').press('Enter');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: {
      table: 'raw',
      mode: 'reject',
      match: 'any',
      conditions: [
        { column: 'amount', op: 'between', values: ['1', '12'] },
        { column: 'id', op: 'in', values: ['2', '3\n'] },
      ],
    },
  });
  await selectOperation();
  await expect(mode).toHaveValue('reject');
  await expect(match).toHaveValue('any');
  await expect(choice('Оператор 1')).toHaveValue('between');
  await expect(literal('До 1')).toHaveValue('12');
  await expect(second).toHaveValue('id');
  await expect(choice('Оператор 2')).toHaveValue('in');
  await expect(literal('Значение 2.2')).toHaveValue('3\n');
});

test('@D11.03.2 № 037 уникальные строки с клавиатуры и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'unique',
    component: 'xf.distinct',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const addOrder = button(page, 'Добавить поле порядка');
  const first = field(page, 'Поле порядка 1');
  await addOrder.press('Enter');
  await expect(first).toBeFocused();
  await first.fill('id');
  const error = page.getByText('Для порядка выбора добавьте ключевое поле.');
  await expect(error).toBeVisible();

  const key = field(page, 'Ключевое поле 1');
  await button(page, 'Добавить ключевое поле').press('Enter');
  await expect(key).toBeFocused();
  await key.fill('id');
  await expect(error).toHaveCount(0);
  await addOrder.press('Enter');
  const second = field(page, 'Поле порядка 2');
  await second.fill('amount');
  await button(page, 'Переместить поле порядка 2 вверх').press('Enter');
  await expect(button(page, 'Переместить поле порядка 1 вверх')).toBeFocused();
  await button(page, 'Добавить ключевое поле').press('Enter');
  await button(page, 'Удалить ключевое поле 2').press('Enter');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: { table: 'raw', columns: ['id'], order_by: ['amount', 'id'] },
  });
  await selectOperation();
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(field(page, 'Выходная таблица')).toHaveValue('orders');
  await expect(key).toHaveValue('id');
  await expect(first).toHaveValue('amount');
  await expect(second).toHaveValue('id');
});

test('@D11.03.3 № 037 порядок ключей и нулевое количество после сохранения', async ({ page }) => {
  const operation = {
    id: 'ranked',
    component: 'xf.topn',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', count: 5 },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const count = field(page, 'Количество строк');
  const first = field(page, 'Поле сортировки 1');
  const second = field(page, 'Поле сортировки 2');
  const add = button(page, 'Добавить ключ');
  const choice = (name: string) => page.getByRole('combobox', { name, exact: true });
  await count.fill('0');
  await add.press('Enter');
  await expect(first).toBeFocused();
  await first.fill('id');
  await add.press('Enter');
  await second.fill('amount');
  await choice('Направление 2').selectOption('desc');
  await choice('Положение NULL 2').selectOption('first');
  await button(page, 'Поднять ключ 2').press('Enter');
  await expect(button(page, 'Поднять ключ 1')).toBeFocused();
  await add.press('Enter');
  await button(page, 'Удалить ключ 3').press('Enter');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toMatchObject({
    ...operation,
    properties: {
      table: 'raw',
      count: 0,
      order_by: [{ column: 'amount', direction: 'desc', nulls: 'first' }, { column: 'id' }],
    },
  });
  await selectOperation();
  await expect(count).toHaveValue('0');
  await expect(first).toHaveValue('amount');
  await expect(choice('Направление 1')).toHaveValue('desc');
  await expect(choice('Положение NULL 1')).toHaveValue('first');
  await expect(second).toHaveValue('id');
});

test('@D11.04 № 037 подсчёт всех строк после сохранения', async ({ page }) => {
  const operation = {
    id: 'total',
    component: 'xf.count',
    inputs: [source.id],
    output: 'orders',
    properties: { table: '' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  await expect(page.getByText(/row_count/)).toBeVisible();
  await field(page, 'Входная таблица').fill('raw');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toMatchObject({ ...operation, properties: { table: 'raw' } });
  await selectOperation();
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(field(page, 'Выходная таблица')).toHaveValue('orders');
});

test('@D11.04 № 037 порядок показателей и два вида подсчёта после сохранения', async ({ page }) => {
  const operation = {
    id: 'grouped',
    component: 'xf.groupby',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', aggregations: [{ func: 'count', output: 'rows' }] },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const key = field(page, 'Ключ 1');
  const add = button(page, 'Добавить показатель');
  const fn = (n: number) => page.getByRole('combobox', { name: 'Функция ' + n, exact: true });
  await button(page, 'Добавить ключ').press('Enter');
  await expect(key).toBeFocused();
  await key.fill('id');
  await add.press('Enter');
  await fn(1).selectOption('sum');
  await field(page, 'Поле 1').fill('amount');
  await fn(1).selectOption('count');
  await expect(field(page, 'Поле 1')).toHaveCount(0);
  await fn(2).selectOption('count_values');
  await field(page, 'Поле 2').fill('amount');
  await field(page, 'Имя результата 2').fill('filled');
  await button(page, 'Переместить показатель 2 вверх').press('Enter');
  await add.press('Enter');
  await button(page, 'Удалить показатель 3').press('Enter');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: {
      table: 'raw',
      group_by: ['id'],
      aggregations: [
        { func: 'count', column: 'amount', output: 'filled' },
        { func: 'count', output: 'rows' },
      ],
    },
  });
  await selectOperation();
  await expect(key).toHaveValue('id');
  await expect(fn(1)).toHaveValue('count_values');
  await expect(field(page, 'Поле 1')).toHaveValue('amount');
  await expect(field(page, 'Имя результата 1')).toHaveValue('filled');
  await expect(fn(2)).toHaveValue('count');
  await expect(field(page, 'Поле 2')).toHaveCount(0);
});

for (const component of ['xf.join', 'xf.lookup', 'xf.semi', 'xf.anti']) {
  test('@D11.05 № 037 · стороны и ключи после сохранения ' + component, async ({ page }) => {
    const second = {
      ...source,
      id: 'clients',
      output: 'directory',
      properties: { query: 'select 1 as client' },
    };
    const operation = {
      id: 'joined',
      component,
      inputs: [second.id, source.id],
      output: 'orders',
      properties: {},
    };
    const { selectOperation, saved } = await fieldOperation(page, operation, second);
    const left = field(page, 'Левая таблица');
    const right = field(page, 'Правая таблица');
    const kind = page.getByRole('combobox', { name: 'Вид соединения', exact: true });
    const key = field(page, 'Левое поле 1');
    const other = field(page, 'Правое поле 1');
    await left.fill('raw');
    await right.fill('directory');
    if (component === 'xf.join') await kind.selectOption('full');
    else await expect(kind).toHaveCount(0);
    const add = button(page, 'Добавить пару');
    await add.press('Enter');
    await expect(key).toBeFocused();
    await key.fill('id');
    await other.fill('client');
    await add.press('Enter');
    await button(page, 'Удалить пару 2').press('Enter');
    await save(page);
    await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
    expect(saved()).toEqual({
      ...operation,
      properties: {
        left_table: 'raw',
        right_table: 'directory',
        keys: [{ left: 'id', right: 'client' }],
        ...(component === 'xf.join' && { join_type: 'full' }),
      },
    });
    await selectOperation();
    await expect(left).toHaveValue('raw');
    await expect(right).toHaveValue('directory');
    await expect(key).toHaveValue('id');
    await expect(other).toHaveValue('client');
    if (component === 'xf.join') await expect(kind).toHaveValue('full');
  });
}

for (const component of ['xf.union', 'xf.unionall', 'xf.intersect', 'xf.except']) {
  test(
    '@D11.06 № 037 · порядок таблиц и сопоставление после сохранения ' + component,
    async ({ page }) => {
      const second = {
        ...source,
        id: 'archive',
        output: 'old',
        properties: { query: 'select 1 as id, 2 as amount' },
      };
      const operation = {
        id: 'combined',
        component,
        inputs: [second.id, source.id],
        output: 'orders',
        properties: {},
      };
      const { selectOperation, saved } = await fieldOperation(page, operation, second);
      const first = field(page, 'Таблица 1');
      const next = field(page, 'Таблица 2');
      const mode = page.getByRole('combobox', { name: 'Сопоставление столбцов', exact: true });
      await expect(mode).toHaveValue('name');
      await first.fill('old');
      await next.fill('raw');
      await button(page, 'Переместить таблицу 2 вверх').press('Enter');
      await expect(button(page, 'Переместить таблицу 1 вверх')).toBeFocused();
      await button(page, 'Добавить таблицу').press('Enter');
      await expect(field(page, 'Таблица 3')).toBeFocused();
      await button(page, 'Удалить таблицу 3').press('Enter');
      await mode.selectOption('position');
      await save(page);
      await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
      expect(saved()).toEqual({
        ...operation,
        properties: { tables: ['raw', 'old'], match_by: 'position' },
      });
      await selectOperation();
      await expect(first).toHaveValue('raw');
      await expect(next).toHaveValue('old');
      await expect(mode).toHaveValue('position');
    },
  );
}

test('@D11.07 № 037 · справочник, ключи и порядок одноимённых полей после сохранения', async ({
  page,
}) => {
  const second = {
    ...source,
    id: 'clients',
    output: 'directory',
    properties: { query: 'select 1 as id' },
  };
  const operation = {
    id: 'mapped',
    component: 'xf.map',
    inputs: [second.id, source.id],
    output: 'orders',
    properties: {},
  };
  const { selectOperation, saved } = await fieldOperation(page, operation, second);
  await field(page, 'Основная таблица').fill('raw');
  const add = button(page, 'Добавить справочник');
  await add.press('Enter');
  await expect(field(page, 'Справочник 1')).toBeFocused();
  await field(page, 'Справочник 1').fill('directory');
  const kind = page.getByRole('combobox', { name: 'Вид соединения 1', exact: true });
  await expect(kind).toHaveValue('left');
  await kind.selectOption('inner');
  await field(page, 'Основное поле 1.1').fill('id');
  await field(page, 'Поле справочника 1.1').fill('id');
  await button(page, 'Добавить пару в справочник 1').press('Enter');
  await expect(field(page, 'Основное поле 1.2')).toBeFocused();
  await button(page, 'Переместить пару 1.2 вверх').press('Enter');
  await expect(button(page, 'Переместить пару 1.1 вверх')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(field(page, 'Основное поле 1.2')).toHaveValue('id');
  await button(page, 'Удалить пару 1.1').press('Enter');
  await add.press('Enter');
  await button(page, 'Переместить справочник 1 вниз').press('Enter');
  await expect(button(page, 'Переместить справочник 2 вниз')).toBeFocused();
  await expect(field(page, 'Справочник 2')).toHaveValue('directory');
  await expect(page.getByRole('combobox', { name: 'Вид соединения 2', exact: true })).toHaveValue(
    'inner',
  );
  await add.press('Enter');
  await expect(add).toBeDisabled();
  const fields = [
    {
      path: '/nodes/1/properties/lookups',
      code: 'input_count',
      message: 'Проверьте число справочников.',
    },
  ];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Справочники' }).press('Enter');
  await expect(button(page, 'Удалить справочник 3')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(add).toBeEnabled();
  await button(page, 'Удалить справочник 1').press('Enter');
  for (const [index, table] of ['raw', 'directory', 'raw'].entries()) {
    const n = index + 1;
    await button(page, 'Добавить поле').press('Enter');
    await expect(field(page, 'Таблица поля ' + n)).toBeFocused();
    await field(page, 'Таблица поля ' + n).fill(table);
    await field(page, 'Исходное поле ' + n).fill('id');
    await field(page, 'Имя результата ' + n).fill(table + '_id');
  }
  await button(page, 'Удалить поле 3').press('Enter');
  await button(page, 'Переместить поле 2 вверх').press('Enter');
  await expect(button(page, 'Переместить поле 1 вверх')).toBeFocused();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: {
      main_table: 'raw',
      lookups: [{ table: 'directory', join_type: 'inner', keys: [{ left: 'id', right: 'id' }] }],
      fields: [
        { table: 'directory', field: 'id', name: 'directory_id' },
        { table: 'raw', field: 'id', name: 'raw_id' },
      ],
    },
  });
  await selectOperation();
  await expect(kind).toHaveValue('inner');
  await expect(field(page, 'Поле справочника 1.1')).toHaveValue('id');
  await expect(field(page, 'Имя результата 1')).toHaveValue('directory_id');
  await expect(field(page, 'Таблица поля 2')).toHaveValue('raw');
});

test('@D11.08.1 № 037 · имя UUID с клавиатуры и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'tagged',
    component: 'xf.uuid',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'row_id' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const column = field(page, 'Новое поле');
  await field(page, 'Входная таблица').press('Tab');
  await expect(column).toBeFocused();
  await column.press('ControlOrMeta+a');
  await column.press('Backspace');
  const error = page.getByText('Укажите имя нового поля.');
  await expect(error).toBeVisible();
  await column.pressSequentially('event_id');
  await expect(error).toHaveCount(0);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({ ...operation, properties: { table: 'raw', column: 'event_id' } });
  await selectOperation();
  await expect(column).toHaveValue('event_id');
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(field(page, 'Выходная таблица')).toHaveValue('orders');
});

test('@D11.08.2 № 037 · режим и порядок полей ключа после сохранения', async ({ page }) => {
  const operation = {
    id: 'tagged',
    component: 'xf.surrogatekey',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'surrogate_key', fields: ['id'] },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const mode = page.getByRole('combobox', { name: 'Тип ключа', exact: true });
  await expect(mode).toHaveValue('hash');
  await field(page, 'Новое поле').fill('sk');
  await mode.press('ArrowDown');
  await expect(mode).toHaveValue('sequence');
  await button(page, 'Добавить поле').press('Enter');
  await expect(field(page, 'Поле 2')).toBeFocused();
  await page.keyboard.type('amount');
  await button(page, 'Переместить поле 2 вверх').press('Enter');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: { table: 'raw', column: 'sk', mode: 'sequence', fields: ['amount', 'id'] },
  });
  await selectOperation();
  await expect(mode).toHaveValue('sequence');
  await expect(field(page, 'Поле 1')).toHaveValue('amount');
  await expect(field(page, 'Поле 2')).toHaveValue('id');
  await expect(field(page, 'Новое поле')).toHaveValue('sk');
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(field(page, 'Выходная таблица')).toHaveValue('orders');
});

test('@D11.09.1 № 037 · выборка сохраняет нулевые размер и зерно', async ({ page }) => {
  const operation = {
    id: 'picked',
    component: 'xf.sample',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', count: 2, seed: 42 },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const count = field(page, 'Количество строк');
  const seed = field(page, 'Зерно выборки');
  await count.fill('0');
  await count.press('Tab');
  await expect(seed).toBeFocused();
  await seed.fill('1.5');
  await expect(seed).toHaveValue('1.5');
  await seed.fill('0');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({ ...operation, properties: { table: 'raw', count: 0, seed: 0 } });
  await selectOperation();
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(field(page, 'Выходная таблица')).toHaveValue('orders');
  await expect(count).toHaveValue('0');
  await expect(seed).toHaveValue('0');
});

test('@D11.09.2 № 037 · отбор по группе сохраняет порядок и условия', async ({ page }) => {
  const operation = {
    id: 'ranked',
    component: 'xf.rank.filter',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', count: 10, order_by: [{ column: 'id' }] },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const count = field(page, 'Количество строк');
  const group = field(page, 'Ключ 1');
  const choice = (name: string) => page.getByRole('combobox', { name, exact: true });
  await expect(choice('Направление 1')).toHaveValue('asc');
  await button(page, 'Добавить ключ').press('Enter');
  await expect(group).toBeFocused();
  await group.fill('id');
  await count.fill('0');
  await expect(count).not.toHaveJSProperty('validationMessage', '');
  await count.fill('2');
  await button(page, 'Добавить ключ сортировки').press('Enter');
  await field(page, 'Поле сортировки 2').fill('amount');
  await choice('Направление 2').selectOption('desc');
  await choice('Положение NULL 2').selectOption('first');
  await button(page, 'Поднять ключ сортировки 2').press('Enter');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: {
      table: 'raw',
      count: 2,
      group_by: ['id'],
      order_by: [{ column: 'amount', direction: 'desc', nulls: 'first' }, { column: 'id' }],
    },
  });
  await selectOperation();
  await expect(group).toHaveValue('id');
  await expect(count).toHaveValue('2');
  await expect(field(page, 'Поле сортировки 1')).toHaveValue('amount');
  await expect(choice('Направление 1')).toHaveValue('desc');
  await expect(choice('Положение NULL 1')).toHaveValue('first');
  await expect(field(page, 'Поле сортировки 2')).toHaveValue('id');
});

for (const component of ['xf.fill_forward', 'xf.fill_backward']) {
  test('@D11.09.3 № 037 · заполнение в группе ' + component, async ({ page }) => {
    const operation = {
      id: 'filled',
      component,
      inputs: [source.id],
      output: 'orders',
      properties: { table: 'raw', column: 'amount', order_by: [{ column: 'id' }] },
    };
    const { selectOperation, saved } = await fieldOperation(page, operation);
    await button(page, 'Добавить ключ').press('Enter');
    const group = field(page, 'Ключ 1');
    await expect(group).toBeFocused();
    await group.fill('id');
    await button(page, 'Удалить ключ сортировки 1').press('Enter');
    await expect(page.getByText('Добавьте хотя бы один ключ сортировки.')).toBeVisible();
    await button(page, 'Добавить ключ сортировки').press('Enter');
    await field(page, 'Поле сортировки 1').fill('amount');
    const choice = (name: string) => page.getByRole('combobox', { name, exact: true });
    await choice('Направление 1').selectOption('desc');
    await choice('Положение NULL 1').selectOption('first');
    await save(page);
    await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
    expect(saved()).toEqual({
      ...operation,
      properties: {
        ...operation.properties,
        group_by: ['id'],
        order_by: [{ column: 'amount', direction: 'desc', nulls: 'first' }],
      },
    });
    await selectOperation();
    await expect(group).toHaveValue('id');
    await expect(field(page, 'Заполняемое поле')).toHaveValue('amount');
    await expect(choice('Направление 1')).toHaveValue('desc');
    await expect(choice('Положение NULL 1')).toHaveValue('first');
  });
}

test('@D11.09.3 № 037 · константа сохраняет пустую строку и пробелы', async ({ page }) => {
  const operation = {
    id: 'filled',
    component: 'xf.fill_constant',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'amount' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  await button(page, 'Использовать пустую строку').press('Enter');
  const constant = page.getByRole('textbox', { name: 'Константа', exact: true });
  for (const [revision, value] of [
    [2, ''],
    [3, '  0007  '],
  ] as const) {
    if (value) await constant.fill(value);
    await save(page);
    await expect(page.getByText('Версия ' + revision + ' · Ревизия ' + revision)).toBeVisible();
    expect(saved()).toEqual({ ...operation, properties: { ...operation.properties, value } });
    await selectOperation();
    await expect(constant).toHaveValue(value);
  }
});

for (const component of ['xf.rollup', 'xf.cube']) {
  test(
    '@D11.10.1 № 037 · порядок ключей в пробе и после сохранения ' + component,
    async ({ page }) => {
      const operation = {
        id: 'totals',
        component,
        inputs: [source.id],
        output: 'orders',
        properties: {
          table: 'raw',
          group_by: ['amount'],
          aggregations: [{ func: 'count', output: 'rows' }],
        },
      };
      const { selectOperation, saved } = await fieldOperation(page, operation);
      await button(page, 'Удалить ключ 1').press('Enter');
      const add = button(page, 'Добавить ключ');
      await expect(add).toBeFocused();
      const hint = page.getByText('Добавьте хотя бы один ключ группировки.');
      await expect(hint).toBeVisible();
      for (const [i, key] of ['amount', 'id'].entries()) {
        await add.press('Enter');
        const input = field(page, 'Ключ ' + (i + 1));
        await expect(input).toBeFocused();
        await input.fill(key);
      }
      await expect(hint).toHaveCount(0);
      await button(page, 'Переместить ключ 2 вверх').press('Enter');
      const expected = {
        ...operation,
        properties: { ...operation.properties, group_by: ['id', 'amount'] },
      };
      await mock(page, {
        tables: [
          {
            name: 'orders',
            columns: ['id', 'amount', 'rows', 'grouping_id'].map((name) => ({
              name,
              type: 'integer',
            })),
            row_count: 1,
            rows: [[null, null, 1, 3]],
          },
        ],
      });
      const preview = page.waitForRequest('**/api/v1/runs/preview');
      await button(page, 'Предпросмотр узла').click();
      expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
      await expect(page.getByRole('cell').last()).toHaveText('3');
      await save(page);
      await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
      expect(saved()).toEqual(expected);
      await selectOperation();
      await expect(field(page, 'Ключ 1')).toHaveValue('id');
      await expect(field(page, 'Ключ 2')).toHaveValue('amount');
      await expect(field(page, 'Имя результата 1')).toHaveValue('rows');
    },
  );
}

for (const component of ['xf.aggwin', 'xf.cumulative']) {
  test(
    '@D11.10.2 № 037 · свойства окна в пробе и после сохранения ' + component,
    async ({ page }) => {
      const operation = {
        id: 'win',
        component,
        inputs: [source.id],
        output: 'orders',
        properties: {
          table: 'raw',
          func: 'sum',
          column: 'amount',
          output_column: 'total',
          order_by: [{ column: 'id' }],
        },
      };
      const { selectOperation, saved } = await fieldOperation(page, operation);
      await button(page, 'Удалить ключ сортировки 1').press('Enter');
      const add = button(page, 'Добавить ключ сортировки');
      await expect(add).toBeFocused();
      const hint = page.getByText('Добавьте хотя бы один ключ сортировки.');
      await expect(hint).toHaveCount(component === 'xf.cumulative' ? 1 : 0);
      await add.press('Enter');
      await field(page, 'Поле сортировки 1').fill('id');
      await expect(hint).toHaveCount(0);
      const choice = (name: string) => page.getByRole('combobox', { name, exact: true });
      await choice('Направление 1').selectOption('desc');
      await choice('Положение NULL 1').selectOption('first');
      await button(page, 'Добавить ключ').press('Enter');
      await field(page, 'Ключ 1').fill('id');
      await choice('Функция').selectOption('count');
      await field(page, 'Имя результата').fill('n');
      const expected = {
        ...operation,
        properties: {
          ...operation.properties,
          func: 'count',
          output_column: 'n',
          group_by: ['id'],
          order_by: [{ column: 'id', direction: 'desc', nulls: 'first' }],
        },
      };
      await mock(page, {
        tables: [
          {
            name: 'orders',
            columns: ['id', 'amount', 'n'].map((name) => ({ name, type: 'integer' })),
            rows: [[1, 2, 1]],
            row_count: 1,
          },
        ],
      });
      const preview = page.waitForRequest('**/api/v1/runs/preview');
      await button(page, 'Предпросмотр узла').click();
      expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
      await expect(page.getByRole('cell').last()).toHaveText('1');
      await save(page);
      await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
      expect(saved()).toEqual(expected);
      await selectOperation();
      await expect(choice('Функция')).toHaveValue('count');
      await expect(field(page, 'Поле')).toHaveValue('amount');
      await expect(field(page, 'Имя результата')).toHaveValue('n');
      await expect(field(page, 'Ключ 1')).toHaveValue('id');
      await expect(choice('Направление 1')).toHaveValue('desc');
      await expect(choice('Положение NULL 1')).toHaveValue('first');
    },
  );
}

test('@D11.10.3 № 037 · приближённый квантиль в пробе и после сохранения', async ({ page }) => {
  const operation = {
    id: 'estimate',
    component: 'xf.approx.quantile',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', quantile: 0.5, output_column: 'estimate' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const level = field(page, 'Уровень квантиля');
  await level.fill('95');
  expect(await level.evaluate((e: HTMLInputElement) => e.validity.rangeOverflow)).toBe(true);
  await level.clear();
  await level.pressSequentially('0.105');
  await expect(level).toHaveValue('0.105');
  await field(page, 'Поле').fill('amount');
  await button(page, 'Добавить ключ').press('Enter');
  await expect(field(page, 'Ключ 1')).toBeFocused();
  await field(page, 'Ключ 1').fill('id');
  const properties = {
    ...operation.properties,
    column: 'amount',
    quantile: 0.105,
    group_by: ['id'],
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'id', type: 'integer' },
          { name: 'estimate', type: 'number' },
        ],
        rows: [[1, 2]],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual({ ...operation, properties });
  await expect(page.getByRole('cell').last()).toHaveText('2');
  const estimate = page.locator('footer').getByText(/Приближённый результат/);
  await expect(estimate).toBeInViewport();
  await button(page, 'Выбрать ' + source.id).click();
  await expect(estimate).toContainText('Результат устарел');
  await button(page, 'Выбрать ' + operation.id).click();
  await level.fill('0');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({ ...operation, properties: { ...properties, quantile: 0 } });
  await selectOperation();
  await expect(level).toHaveValue('0');
  await expect(field(page, 'Ключ 1')).toHaveValue('id');
  await expect(field(page, 'Поле')).toHaveValue('amount');
  await expect(field(page, 'Имя результата')).toHaveValue('estimate');
});

test('@D11.11 № 037 · все пары строк без ключей после сохранения', async ({ page }) => {
  const second = {
    ...source,
    id: 'days',
    output: 'days',
    properties: { query: 'select 1 as day_no' },
  };
  const operation = {
    id: 'pairs',
    component: 'xf.join.cross',
    inputs: [second.id, source.id],
    output: 'orders',
    properties: {},
  };
  const { selectOperation, saved } = await fieldOperation(page, operation, second);
  const left = field(page, 'Левая таблица');
  const right = field(page, 'Правая таблица');
  await left.fill('raw');
  await left.press('Tab');
  await expect(right).toBeFocused();
  await right.pressSequentially('days');
  await expect(field(page, 'Вид соединения')).toHaveCount(0);
  await expect(button(page, 'Добавить пару')).toHaveCount(0);
  await expect(page.getByText(/100 000 строк/)).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({ ...operation, properties: { left_table: 'raw', right_table: 'days' } });
  await selectOperation();
  await expect(left).toHaveValue('raw');
  await expect(right).toHaveValue('days');
  await expect(field(page, 'Выходная таблица')).toHaveValue('orders');

  const message = 'Число пар (101 × 1000) превышает 100 000 строк. Сократите входные таблицы.';
  await mock(
    page,
    {},
    {
      node_id: operation.id,
      component: operation.component,
      duration_ms: 2,
      state: 'failed',
      code: 'cross_join_limit',
      message,
    },
  );
  await button(page, 'Предпросмотр узла').click();
  await expect(page.locator('footer')).toContainText(message);
});

test('@D11.12.1 № 037 · нулевое смещение в пробе и после повторного открытия', async ({ page }) => {
  const operation = {
    id: 'prev',
    component: 'xf.lag',
    inputs: [source.id],
    output: 'orders',
    properties: {
      table: 'raw',
      column: 'amount',
      output_column: 'previous',
      offset: 1,
      order_by: [{ column: 'id' }],
    },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const offset = field(page, 'Смещение');
  await offset.fill('0.5');
  expect(await offset.evaluate((e: HTMLInputElement) => e.validity.stepMismatch)).toBe(true);
  await offset.fill('0');
  await button(page, 'Добавить ключ сортировки').press('Enter');
  await expect(field(page, 'Поле сортировки 2')).toBeFocused();
  await field(page, 'Поле сортировки 2').fill('amount');
  const expected = {
    ...operation,
    properties: {
      ...operation.properties,
      offset: 0,
      order_by: [{ column: 'id' }, { column: 'amount' }],
    },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [{ name: 'previous', type: 'integer' }],
        rows: [[2]],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell').last()).toHaveText('2');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(offset).toHaveValue('0');
  await expect(field(page, 'Поле сортировки 1')).toHaveValue('id');
  await expect(field(page, 'Поле сортировки 2')).toHaveValue('amount');
});

test('@D11.12.2 № 037 · пауза в часах и отключённая нумерация в пробе и после открытия', async ({
  page,
}) => {
  const operation = {
    id: 'visits',
    component: 'xf.sessionize',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', time_column: 'ts', gap: 30, seq_column: 'event' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  await field(page, 'Время события').fill('created_at');
  const gap = field(page, 'Порог паузы');
  await gap.fill('0');
  expect(await gap.evaluate((e: HTMLInputElement) => e.validity.rangeUnderflow)).toBe(true);
  await gap.fill('0.5');
  await page.getByRole('combobox', { name: 'Единица времени', exact: true }).selectOption('hours');
  await field(page, 'Поле номера сессии').fill('visit');
  const emit = field(page, 'Нумеровать события в сессии');
  await expect(field(page, 'Поле номера события')).toHaveValue('event');
  await emit.press('Space');
  await expect(field(page, 'Поле номера события')).toHaveCount(0);
  await button(page, 'Добавить ключ').press('Enter');
  await expect(field(page, 'Ключ 1')).toBeFocused();
  await field(page, 'Ключ 1').fill('user_id');
  const expected = {
    ...operation,
    properties: {
      table: 'raw',
      time_column: 'created_at',
      gap: 0.5,
      gap_unit: 'hours',
      session_column: 'visit',
      emit_seq: false,
      group_by: ['user_id'],
    },
  };
  await mock(page, {
    tables: [
      { name: 'orders', columns: [{ name: 'visit', type: 'integer' }], rows: [[1]], row_count: 1 },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell').last()).toHaveText('1');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(emit).not.toBeChecked();
  await expect(field(page, 'Поле номера события')).toHaveCount(0);
  await expect(gap).toHaveValue('0.5');
  await expect(page.getByRole('combobox', { name: 'Единица времени', exact: true })).toHaveValue(
    'hours',
  );
  await expect(field(page, 'Ключ 1')).toHaveValue('user_id');
});

test('@D11.13.1 № 037 · пробелы в разделителе и замена поля в пробе и после открытия', async ({
  page,
}) => {
  const operation = {
    id: 'parts',
    component: 'xf.split',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', separator: '|', output_column: 'items' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const column = field(page, 'Поле');
  const separator = page.getByRole('textbox', { name: 'Разделитель', exact: true });
  const result = field(page, 'Имя результата');
  await column.fill('tags');
  await column.press('Tab');
  await expect(separator).toBeFocused();
  await separator.fill('  ');
  await separator.press('Tab');
  await expect(result).toBeFocused();
  await result.clear();
  const expected = {
    ...operation,
    properties: { table: 'raw', column: 'tags', separator: '  ' },
  };
  const list = '["чай","кофе"]';
  await mock(page, {
    tables: [
      { name: 'orders', columns: [{ name: 'tags', type: 'string' }], rows: [[list]], row_count: 1 },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell').last()).toHaveText(list);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(column).toHaveValue('tags');
  await expect(separator).toHaveValue('  ');
  await expect(result).toHaveValue('');
});

test('@D11.13.2 № 037 · подстрока отличает ноль от пропущенной длины в пробе и после открытия', async ({
  page,
}) => {
  const operation = {
    id: 'part',
    component: 'xf.substring',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', output_column: 'part_id' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const start = field(page, 'Начальная позиция');
  const length = field(page, 'Длина');
  await start.fill('2');
  await start.press('Tab');
  await expect(length).toBeFocused();
  await length.fill('0');
  await field(page, 'Имя результата').clear();
  const expected = {
    ...operation,
    properties: { table: 'raw', column: 'id', start: 2, length: 0 },
  };
  await mock(page, {
    tables: [
      { name: 'orders', columns: [{ name: 'id', type: 'string' }], rows: [['']], row_count: 1 },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(start).toHaveValue('2');
  await expect(length).toHaveValue('0');
  await length.clear();
  await save(page);
  await expect(page.getByText('Версия 3 · Ревизия 3')).toBeVisible();
  expect(saved()).toEqual({ ...operation, properties: { table: 'raw', column: 'id', start: 2 } });
  await selectOperation();
  await expect(length).toHaveValue('');
});

test('@D11.13.3 № 037 · шаблон в пробе и после повторного открытия', async ({ page }) => {
  const operation = {
    id: 'label',
    component: 'xf.format',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', output_column: 'label' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const input = page.getByRole('textbox', { name: 'Шаблон', exact: true });
  const pattern = ' Заказ № %04d\n100% done ';
  await input.fill(pattern);
  await input.press('Tab');
  const result = field(page, 'Имя результата');
  await expect(result).toBeFocused();
  await result.clear();
  const expected = { ...operation, properties: { table: 'raw', column: 'id', pattern } };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [{ name: 'id', type: 'string' }],
        rows: [[' Заказ № 0001\n100% done ']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(input).toHaveValue(pattern);
  await expect(result).toHaveValue('');
});

test('@D11.13.4 № 037 · алгоритм и имя хеша в пробе и после повторного открытия', async ({
  page,
}) => {
  const operation = {
    id: 'key',
    component: 'xf.hash',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', output_column: 'key' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const algorithm = page.getByRole('combobox', { name: 'Алгоритм', exact: true });
  await expect(algorithm).toHaveValue('md5');
  await expect(algorithm.locator('option')).toHaveText(['MD5', 'SHA-1', 'SHA-256', 'DuckDB hash']);
  await algorithm.selectOption('hash');
  await expect(algorithm).toHaveAccessibleDescription(/десятичное.*NULL/);
  await algorithm.press('Tab');
  const result = field(page, 'Имя результата');
  await expect(result).toBeFocused();
  await result.clear();
  await expect(result).toHaveAttribute('placeholder', 'id_hash');
  const expected = { ...operation, properties: { table: 'raw', column: 'id', algorithm: 'hash' } };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'id', type: 'integer' },
          { name: 'id_hash', type: 'string' },
        ],
        rows: [[1, '15512189757048957329']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: '15512189757048957329' })).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(algorithm).toHaveValue('hash');
  await expect(result).toHaveValue('');
});

test('@D11.14.1 № 037 · поиск сохраняет режим, пробелы и переносы в пробе и отчёте', async ({
  page,
}) => {
  const operation = {
    id: 'check',
    component: 'xf.text.match',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', needle: '.', output_column: 'found' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const mode = page.getByRole('combobox', { name: 'Где искать', exact: true });
  const input = page.getByRole('textbox', { name: 'Что искать', exact: true });
  const result = field(page, 'Имя результата');
  await expect(mode).toHaveValue('contains');
  await expect(mode.locator('option')).toHaveText(['Содержит', 'Начинается с', 'Заканчивается на']);
  await mode.selectOption('ends_with');
  await mode.press('Tab');
  await expect(input).toBeFocused();
  await input.clear();
  await expect(input).toHaveAttribute('aria-invalid', 'true');
  const needle = ' .%🌐\n ';
  await input.fill(needle);
  await input.press('Tab');
  await expect(result).toBeFocused();
  await result.clear();
  await expect(result).toHaveAttribute('placeholder', 'id_ends_with');
  const expected = {
    ...operation,
    properties: { table: 'raw', column: 'id', mode: 'ends_with', needle },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'id', type: 'integer' },
          { name: 'id_ends_with', type: 'boolean' },
        ],
        rows: [[1, false]],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell').last()).toHaveText('false');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(mode).toHaveValue('ends_with');
  await expect(input).toHaveValue(needle);
  await expect(result).toHaveValue('');
});

test('@D11.14.2 № 037 · замена сохраняет переносы и пробелы, пустая строка удаляет совпадения', async ({
  page,
}) => {
  const operation = {
    id: 'clean',
    component: 'xf.text.replace',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', search: '1', output_column: 'clean_id' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const input = page.getByRole('textbox', { name: 'Что искать', exact: true });
  const substitute = page.getByRole('textbox', { name: 'Чем заменить', exact: true });
  await expect(input).toHaveAccessibleDescription(/Буквальный поиск/);
  await expect(substitute).toHaveAccessibleDescription(/удалить/);
  await input.clear();
  await expect(input).toHaveAttribute('aria-invalid', 'true');
  const search = ' .%🌐\n ';
  const replacement = ' $1\n ';
  await input.fill(search);
  await input.press('Tab');
  await expect(substitute).toBeFocused();
  await substitute.fill(replacement);
  await field(page, 'Имя результата').clear();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual({
    ...operation,
    properties: { table: 'raw', column: 'id', search, replacement },
  });
  await selectOperation();
  await expect(input).toHaveValue(search);
  await expect(substitute).toHaveValue(replacement);
  await input.fill('1');
  await substitute.clear();
  await expect(substitute).toHaveAttribute('aria-invalid', 'false');
  await mock(page, {
    tables: [
      { name: 'orders', columns: [{ name: 'id', type: 'string' }], rows: [['']], row_count: 1 },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual({
    ...operation,
    properties: { table: 'raw', column: 'id', search: '1', replacement: '' },
  });
});

test('@D11.14.3 № 037 · проба и повторное открытие сохраняют регулярное выражение', async ({
  page,
}) => {
  const operation = {
    id: 'check',
    component: 'xf.regex.match',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', pattern: '^1$', output_column: 'found' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const input = page.getByRole('textbox', { name: 'Регулярное выражение', exact: true });
  await expect(input).toHaveAccessibleDescription(/в любой части строки с учётом регистра/);
  await input.clear();
  await expect(input).toHaveAttribute('aria-invalid', 'true');
  const pattern = ' \\d+%\n ';
  await input.fill(pattern);
  await input.press('Tab');
  const result = field(page, 'Имя результата');
  await expect(result).toBeFocused();
  await result.clear();
  const updated = { ...operation, properties: { table: 'raw', column: 'id', pattern } };
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(updated);
  await selectOperation();
  await expect(input).toHaveValue(pattern);
  await expect(result).toHaveValue('');
  await mock(page, { tables: [] });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(updated);
});

test('@D11.14.4 № 037 · именованные группы в пробе и возврат к одной группе', async ({ page }) => {
  const operation = {
    id: 'part',
    component: 'xf.regex.extract',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', pattern: '^1$', output_column: 'parts' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const input = page.getByRole('textbox', { name: 'Регулярное выражение', exact: true });
  const index = page.getByRole('spinbutton', { name: 'Номер группы', exact: true });
  const names = page.getByRole('textbox', { name: 'Имена групп', exact: true });
  const result = field(page, 'Имя результата');
  const pattern = ' ([A-Z])-(\\d+)\n ';
  await input.fill(pattern);
  await input.press('Tab');
  await expect(index).toBeFocused();
  await expect(index).toHaveAccessibleDescription(/0 — первое совпадение целиком/);
  await index.fill('3');
  const fields = [{ path: '/nodes/1/properties/group_index', code: 'invalid_schema' }];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Номер группы' }).press('Enter');
  await expect(index).toBeFocused();
  await expect(index).toHaveAttribute('aria-invalid', 'true');
  await index.fill('2');
  await index.press('Tab');
  await expect(names).toBeFocused();
  await expect(names).toHaveAccessibleDescription(/номер не учитывается/);
  await names.fill('kind, num');
  const scalar = { table: 'raw', column: 'id', pattern, group_index: 2 };
  const named = {
    ...operation,
    properties: { ...scalar, output_column: 'parts', group_names: 'kind, num' },
  };
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(named);
  await selectOperation();
  await expect(input).toHaveValue(pattern);
  await expect(index).toHaveValue('2');
  await expect(names).toHaveValue('kind, num');
  await mock(page, { tables: [] });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(named);
  await names.clear();
  await result.clear();
  await save(page);
  await expect(page.getByText('Версия 3 · Ревизия 3')).toBeVisible();
  expect(saved()).toEqual({ ...operation, properties: scalar });
});

test('@D11.14.5 № 037 · замена проверяет группы и сохраняет подстановки в пробе и отчёте', async ({
  page,
}) => {
  const operation = {
    id: 'code',
    component: 'xf.regex',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', pattern: '(1)', output_column: 'clean' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const input = page.getByRole('textbox', { name: 'Регулярное выражение', exact: true });
  const substitute = page.getByRole('textbox', { name: 'Чем заменить', exact: true });
  const pattern = ' ([A-Z])-(\\d+)\n ';
  const replacement = ' \\2/\\1\n ';
  await input.fill(pattern);
  await input.press('Tab');
  await expect(substitute).toBeFocused();
  await expect(substitute).toHaveAccessibleDescription(/\\1.*удалить.*1 МиБ/);
  await substitute.fill('\\3');
  const fields = [{ path: '/nodes/1/properties/replacement', code: 'invalid_schema' }];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Чем заменить' }).press('Enter');
  await expect(substitute).toBeFocused();
  await expect(substitute).toHaveAttribute('aria-invalid', 'true');
  await substitute.fill(replacement);
  await field(page, 'Имя результата').clear();
  const updated = {
    ...operation,
    properties: { table: 'raw', column: 'id', pattern, replacement },
  };
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(updated);
  await selectOperation();
  await expect(input).toHaveValue(pattern);
  await expect(substitute).toHaveValue(replacement);
  await mock(page, { tables: [] });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(updated);
});

test('@D11.15.1 № 037 · выбор части URL, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'address',
    component: 'xf.url.parse',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', output_column: 'page' },
  };
  const { selectOperation, saved } = await fieldOperation(page, operation);
  const kind = page.getByRole('combobox', { name: 'Часть URL', exact: true });
  await expect(kind).toHaveValue('host');
  await expect(kind.locator('option')).toHaveText([
    'Хост',
    'Схема',
    'Порт',
    'Путь',
    'Строка запроса',
    'Фрагмент',
  ]);
  await expect(kind).toHaveAccessibleDescription(/example.org.*без хоста/);
  const fields = [{ path: '/nodes/1/properties/kind', code: 'invalid_schema' }];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Часть URL' }).press('Enter');
  await expect(kind).toBeFocused();
  await expect(kind).toHaveAttribute('aria-invalid', 'true');
  await kind.selectOption('path');
  await kind.press('Tab');
  const result = field(page, 'Имя результата');
  await expect(result).toBeFocused();
  await result.clear();
  await expect(result).toHaveAttribute('placeholder', 'id_path');
  const expected = { ...operation, properties: { table: 'raw', column: 'id', kind: 'path' } };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'id', type: 'integer' },
          { name: 'id_path', type: 'string' },
        ],
        rows: [[1, '']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('columnheader', { name: /id_path/ })).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(kind).toHaveValue('path');
  await expect(result).toHaveValue('');
});

test('@D11.15.2 № 037 сходство строк, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'similarity',
    component: 'xf.text.similarity',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', left_column: 'a', right_column: 'a', output_column: 'score' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select 'ааб' as a, 'а' as b",
  );
  const left = page.getByRole('combobox', { name: 'Левое поле', exact: true });
  const right = page.getByRole('combobox', { name: 'Правое поле', exact: true });
  const list = await left.getAttribute('list');
  expect(list).toBeTruthy();
  await expect(right).toHaveAttribute('list', list!);
  const algorithm = page.getByRole('combobox', { name: 'Алгоритм', exact: true });
  await expect(algorithm).toHaveValue('levenshtein');
  await expect(algorithm.locator('option')).toHaveText([
    'Левенштейн',
    'Дамерау — Левенштейн',
    'Жаккар',
    'Джаро — Винклер',
  ]);
  await expect(algorithm).toHaveAccessibleDescription(/меньше расстояние.*1024/);
  const fields = [{ path: '/nodes/1/properties/right_column', code: 'invalid_schema' }];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Правое поле' }).press('Enter');
  await expect(right).toBeFocused();
  await expect(right).toHaveAttribute('aria-invalid', 'true');
  await right.fill('b');
  await right.press('Tab');
  await expect(algorithm).toBeFocused();
  await algorithm.selectOption('jaccard');
  await expect(algorithm).toHaveAccessibleDescription(/от 0 до 1/);
  await algorithm.press('Tab');
  const result = field(page, 'Имя результата');
  await expect(result).toBeFocused();
  await result.clear();
  await expect(result).toHaveAttribute('placeholder', 'a_b_jaccard_score');
  const expected = {
    ...operation,
    properties: { table: 'raw', left_column: 'a', right_column: 'b', algorithm: 'jaccard' },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'a', type: 'string' },
          { name: 'b', type: 'string' },
          { name: 'a_b_jaccard_score', type: 'number' },
        ],
        rows: [['ааб', 'а', 0.5]],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('columnheader', { name: /a_b_jaccard_score/ })).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(left).toHaveValue('a');
  await expect(right).toHaveValue('b');
  await expect(algorithm).toHaveValue('jaccard');
  await expect(result).toHaveValue('');
});

test('@D11.15.3 № 037 Base64, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'decode_body',
    component: 'xf.text.base64',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'body', output_column: 'original' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select 'я' as body, '0Y8=' as encoded",
  );
  const column = page.getByRole('combobox', { name: 'Поле', exact: true });
  const mode = page.getByRole('combobox', { name: 'Режим', exact: true });
  await expect(mode).toHaveValue('encode');
  await expect(mode).toHaveAccessibleDescription(/UTF-8.*0Y8=/);
  await column.fill('encoded');
  await column.press('Tab');
  await expect(mode).toBeFocused();
  const fields = [{ path: '/nodes/1/properties/mode', code: 'invalid_schema' }];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Режим' }).press('Enter');
  await expect(mode).toBeFocused();
  await expect(mode).toHaveAttribute('aria-invalid', 'true');
  await mode.selectOption('decode');
  await expect(mode).toHaveAccessibleDescription(/Base64.*UTF-8.*остановится/);
  await mode.press('Tab');
  const result = field(page, 'Имя результата');
  await expect(result).toBeFocused();
  await result.clear();
  await expect(result).toHaveAttribute('placeholder', 'encoded_decode');
  const expected = {
    ...operation,
    properties: { table: 'raw', column: 'encoded', mode: 'decode' },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'body', type: 'string' },
          { name: 'encoded', type: 'string' },
          { name: 'encoded_decode', type: 'string' },
        ],
        rows: [['я', '0Y8=', 'я']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('columnheader', { name: /encoded_decode/ })).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(mode).toHaveValue('decode');
  await expect(column).toHaveValue('encoded');
  await expect(result).toHaveValue('');
});

test('@D11.15.4 № 037 дополнение строки, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'pad',
    component: 'xf.text.padding',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', length: 10, output_column: 'padded' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select 1 as id, 'я🌐' as code",
  );
  const column = page.getByRole('combobox', { name: 'Поле', exact: true });
  const length = page.getByRole('spinbutton', { name: 'Длина', exact: true });
  const side = page.getByRole('combobox', { name: 'Сторона', exact: true });
  const fill = page.getByRole('textbox', { name: 'Заполнитель', exact: true });
  const result = field(page, 'Имя результата');
  await column.fill('code');
  await column.press('Tab');
  await expect(length).toBeFocused();
  await expect(length).toHaveAccessibleDescription(/1 до 1024.*обрезается с конца/);
  await length.fill('1025');
  const fields = [{ path: '/nodes/1/properties/length', code: 'invalid_schema' }];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Длина' }).press('Enter');
  await expect(length).toBeFocused();
  await expect(length).toHaveAttribute('aria-invalid', 'true');
  await length.fill('5');
  await length.press('Tab');
  await expect(side).toBeFocused();
  await side.selectOption('right');
  await side.press('Tab');
  await expect(fill).toBeFocused();
  await expect(fill).toHaveAccessibleDescription(/пробелами/);
  await fill.fill(' а ');
  await fill.press('Tab');
  await expect(result).toBeFocused();
  await result.clear();
  const expected = {
    ...operation,
    properties: { table: 'raw', column: 'code', length: 5, side: 'right', fill: ' а ' },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'id', type: 'integer' },
          { name: 'code', type: 'string' },
        ],
        rows: [[1, 'я🌐 а ']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell').last()).toHaveText('я🌐 а');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(column).toHaveValue('code');
  await expect(length).toHaveValue('5');
  await expect(side).toHaveValue('right');
  await expect(fill).toHaveValue(' а ');
  await expect(result).toHaveValue('');
});

for (const [title, operationID, input, expectedText] of [
  ['@D11.15.5 № 037 разворот строки', 'reverse', 'я👩‍💻', '👩‍💻я'],
  ['@D11.15.7 № 037 преобразование в slug', 'slug', 'Отчёт за 2026', 'otchet-za-2026'],
  [
    '@D11.15.8 № 037 удаление HTML-тегов',
    'strip_html',
    '<p>А &amp; Б</p><p>В<br>Г</p>',
    'А & Б В Г',
  ],
] as const) {
  test(`${title}, замена поля и повторное открытие`, async ({ page }) => {
    const operation = {
      id: operationID,
      component: `xf.text.${operationID}`,
      inputs: [source.id],
      output: 'orders',
      properties: { table: 'raw', column: 'id', output_column: 'transformed' },
    };
    const { selectOperation, saved } = await fieldOperation(
      page,
      operation,
      undefined,
      `select 1 as id, '${input}' as code`,
    );
    const column = page.getByRole('combobox', { name: 'Поле', exact: true });
    const result = page.getByRole('textbox', { name: 'Имя результата', exact: true });
    await column.fill('code');
    await column.press('Tab');
    await expect(result).toBeFocused();
    await expect(result).toHaveAccessibleDescription(/Без имени он заменит/);
    await result.fill(' ');
    const fields = [{ path: '/nodes/1/properties/output_column', code: 'invalid_schema' }];
    await page.route(
      '**/reports/42/validate',
      (r) => r.fulfill({ status: 422, json: { fields } }),
      {
        times: 1,
      },
    );
    await button(page, 'Проверить').click();
    await page.locator('ol button').filter({ hasText: 'Имя результата' }).press('Enter');
    await expect(result).toBeFocused();
    await expect(result).toHaveAttribute('aria-invalid', 'true');
    await result.clear();
    const expected = { ...operation, properties: { table: 'raw', column: 'code' } };
    await mock(page, {
      tables: [
        {
          name: 'orders',
          columns: [
            { name: 'id', type: 'integer' },
            { name: 'code', type: 'string' },
          ],
          rows: [[1, expectedText]],
          row_count: 1,
        },
      ],
    });
    const preview = page.waitForRequest('**/api/v1/runs/preview');
    await button(page, 'Предпросмотр узла').click();
    expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
    await expect(page.getByRole('cell').last()).toHaveText(expectedText);
    await save(page);
    await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
    expect(saved()).toEqual(expected);
    await selectOperation();
    await expect(column).toHaveValue('code');
    await expect(result).toHaveValue('');
  });
}

test('@D11.15.6 № 037 ноль повторов, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'repeat',
    component: 'xf.text.repeat',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', output_column: 'repeated' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select 1 as id, 'я🌐' as code",
  );
  const column = page.getByRole('combobox', { name: 'Поле', exact: true });
  const count = page.getByRole('spinbutton', { name: 'Число повторов', exact: true });
  const result = field(page, 'Имя результата');
  await column.fill('code');
  await column.press('Tab');
  await expect(count).toBeFocused();
  await expect(count).toHaveAccessibleDescription(/По умолчанию 2.*1 048 576 байт UTF-8/);
  await count.fill('1048577');
  const fields = [{ path: '/nodes/1/properties/count', code: 'invalid_schema' }];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Число повторов' }).press('Enter');
  await expect(count).toBeFocused();
  await expect(count).toHaveAttribute('aria-invalid', 'true');
  await count.fill('0');
  await count.press('Tab');
  await expect(result).toBeFocused();
  await result.clear();
  const expected = { ...operation, properties: { table: 'raw', column: 'code', count: 0 } };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'id', type: 'integer' },
          { name: 'code', type: 'string' },
        ],
        rows: [[1, '']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('columnheader', { name: /code/ })).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(column).toHaveValue('code');
  await expect(count).toHaveValue('0');
  await expect(result).toHaveValue('');
});

test('@D11.15.9 № 037 разбиение на поля, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'parts',
    component: 'xf.text.tocolumns',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'id', delimiter: '|', output_columns: 'x, y' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select 1 as id, '31.21  30.24' as coords",
  );
  const column = page.getByRole('combobox', { name: 'Поле', exact: true });
  const delimiter = page.getByRole('textbox', { name: 'Разделитель', exact: true });
  const names = page.getByRole('textbox', { name: 'Имена полей', exact: true });
  const drop = page.getByRole('checkbox', { name: 'Удалить исходное поле', exact: true });
  await expect(drop).not.toBeChecked();
  await column.fill('coords');
  await column.press('Tab');
  await expect(delimiter).toBeFocused();
  await delimiter.fill('  ');
  await delimiter.press('Tab');
  await expect(names).toBeFocused();
  await names.fill('lat, LAT');
  const fields = [{ path: '/nodes/1/properties/output_columns', code: 'invalid_schema' }];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Имена полей' }).press('Enter');
  await expect(names).toBeFocused();
  await expect(names).toHaveAttribute('aria-invalid', 'true');
  await names.fill('lat, lon');
  await names.press('Tab');
  await expect(drop).toBeFocused();
  await drop.press('Space');
  const expected = {
    ...operation,
    properties: {
      table: 'raw',
      column: 'coords',
      delimiter: '  ',
      output_columns: 'lat, lon',
      drop_source: true,
    },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'id', type: 'integer' },
          { name: 'lat', type: 'string' },
          { name: 'lon', type: 'string' },
        ],
        rows: [[1, '31.21', '30.24']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell').last()).toHaveText('30.24');
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(column).toHaveValue('coords');
  await expect(delimiter).toHaveValue('  ');
  await expect(names).toHaveValue('lat, lon');
  await expect(drop).toBeChecked();
});

test('@D11.16.1 № 037 · исправление формата, проба момента и повторное открытие', async ({
  page,
}) => {
  const operation = {
    id: 'parsed',
    component: 'xf.dt.parse',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'code', format: '%Q' },
  };
  const raw = '2026-12-28T00:15:00+03:00';
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    `select '${raw}' as code`,
  );
  const format = page.getByRole('combobox', { name: 'Формат', exact: true });
  await expect(format).toHaveValue('%Q');
  const fields = [{ path: '/nodes/1/properties/format', code: 'invalid_schema' }];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Формат' }).press('Enter');
  await expect(format).toBeFocused();
  await expect(format).toHaveAttribute('aria-invalid', 'true');
  await format.selectOption({ label: raw });
  await expect(format).toHaveAccessibleDescription(/смещение.*NULL/);
  await format.press('Tab');
  const result = field(page, 'Имя результата');
  await expect(result).toBeFocused();
  await result.fill('moment');
  const expected = {
    ...operation,
    properties: { ...operation.properties, format: '%Y-%m-%dT%H:%M:%S%z', output_column: 'moment' },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'code', type: 'string' },
          { name: 'moment', type: 'datetime' },
        ],
        rows: [[raw, '2026-12-27T21:15:00Z']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: raw, exact: true })).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(format).toHaveValue(expected.properties.format);
  await expect(result).toHaveValue('moment');
});

test('@D11.16.2 № 037 · вывод момента в UTC, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'formatted',
    component: 'xf.dt.format',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'created' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select TIMESTAMPTZ '2026-12-28 00:15:00+03' as created",
  );
  const format = page.getByRole('combobox', { name: 'Формат', exact: true });
  await expect(format).toHaveValue('%Y-%m-%d');
  await format.selectOption({ label: '2026-12-28T00:15:00+00:00' });
  await expect(format).toHaveAccessibleDescription(/UTC.*только для моментов/);
  await format.press('Tab');
  const result = field(page, 'Имя результата');
  await expect(result).toBeFocused();
  await result.fill('label');
  const expected = {
    ...operation,
    properties: { ...operation.properties, format: '%Y-%m-%dT%H:%M:%S%z', output_column: 'label' },
  };
  const text = '2026-12-27T21:15:00+00:00';
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'created', type: 'datetime' },
          { name: 'label', type: 'string' },
        ],
        rows: [['2026-12-27T21:15:00Z', text]],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: text, exact: true })).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(format).toHaveValue(expected.properties.format);
  await expect(result).toHaveValue('label');
});

test('@D11.16.3 № 037 · день недели ISO, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'part',
    component: 'xf.dt.extract',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'created' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select TIMESTAMPTZ '2026-12-28 00:15:00+03' as created",
  );
  const unit = page.getByRole('combobox', { name: 'Часть даты', exact: true });
  await expect(unit).toHaveValue('day');
  await expect(unit).toHaveAccessibleDescription(/UTC/);
  await unit.selectOption({ label: 'День недели ISO (вс = 7)' });
  await unit.press('Tab');
  const result = field(page, 'Имя результата');
  await expect(result).toBeFocused();
  await result.fill('weekday');
  const expected = {
    ...operation,
    properties: { ...operation.properties, unit: 'isodow', output_column: 'weekday' },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'created', type: 'datetime' },
          { name: 'weekday', type: 'integer' },
        ],
        rows: [['2026-12-27T21:15:00Z', 7]],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: '7', exact: true })).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(unit).toHaveValue('isodow');
  await expect(result).toHaveValue('weekday');
});

test('@D11.16.4 № 037 · разность дат в минутах, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'diff',
    component: 'xf.dt.diff',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', start_column: 'opened', end_column: 'opened' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select TIMESTAMPTZ '2024-02-01 00:30:00+03' as opened, DATE '2024-02-01' as closed",
  );
  const start = page.getByRole('combobox', { name: 'Начальное поле', exact: true });
  const end = page.getByRole('combobox', { name: 'Конечное поле', exact: true });
  const list = await start.getAttribute('list');
  expect(list).toBeTruthy();
  await expect(end).toHaveAttribute('list', list!);
  const fields = [{ path: '/nodes/1/properties/end_column', code: 'invalid_schema' }];
  await page.route('**/reports/42/validate', (r) => r.fulfill({ status: 422, json: { fields } }), {
    times: 1,
  });
  await button(page, 'Проверить').click();
  await page.locator('ol button').filter({ hasText: 'Конечное поле' }).press('Enter');
  await expect(end).toBeFocused();
  await end.fill('closed');
  await end.press('Tab');
  const unit = page.getByRole('combobox', { name: 'Единица времени', exact: true });
  await expect(unit).toBeFocused();
  await expect(unit).toHaveAccessibleDescription(/UTC/);
  await unit.selectOption({ label: 'Минуты' });
  const result = field(page, 'Имя результата');
  await expect(result).toHaveAttribute('placeholder', 'date_diff');
  await result.fill('minutes');
  const expected = {
    ...operation,
    properties: {
      ...operation.properties,
      end_column: 'closed',
      unit: 'minute',
      output_column: 'minutes',
    },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'opened', type: 'datetime' },
          { name: 'closed', type: 'date' },
          { name: 'minutes', type: 'integer' },
        ],
        rows: [['2024-01-31T21:30:00Z', '2024-02-01', 150]],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: '150', exact: true })).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(start).toHaveValue('opened');
  await expect(end).toHaveValue('closed');
  await expect(unit).toHaveValue('minute');
  await expect(result).toHaveValue('minutes');
});

test('@D11.16.5 № 037 · сдвиг на неделю назад, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'shift',
    component: 'xf.dt.add',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'due' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select DATE '2024-03-07' as due",
  );
  const amount = page.getByRole('spinbutton', { name: 'Количество', exact: true });
  const unit = page.getByRole('combobox', { name: 'Единица времени', exact: true });
  const result = field(page, 'Имя результата');
  await amount.fill('-1');
  await amount.press('Tab');
  await expect(unit).toBeFocused();
  await unit.selectOption({ label: 'Недели' });
  await result.fill('reminder');
  const expected = {
    ...operation,
    properties: { ...operation.properties, amount: -1, unit: 'week', output_column: 'reminder' },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'due', type: 'date' },
          { name: 'reminder', type: 'datetime' },
        ],
        rows: [['2024-03-07', '2024-02-29T00:00:00Z']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: /2024-02-29|29\.02\.2024/ })).toBeVisible();
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(amount).toHaveValue('-1');
  await expect(unit).toHaveValue('week');
  await expect(result).toHaveValue('reminder');
});

test('@D11.16.6 № 037 · начало недели, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'period',
    component: 'xf.dt.trunc',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'due' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select DATE '2024-03-07' as due",
  );
  const column = field(page, 'Поле');
  const unit = page.getByRole('combobox', { name: 'Период', exact: true });
  const result = field(page, 'Имя результата');
  await expect(unit).toHaveValue('day');
  await column.press('Tab');
  await expect(unit).toBeFocused();
  await unit.selectOption({ label: 'Неделя' });
  await result.fill('monday');
  const expected = {
    ...operation,
    properties: { ...operation.properties, unit: 'week', output_column: 'monday' },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'due', type: 'date' },
          { name: 'monday', type: 'datetime' },
        ],
        rows: [['2024-03-07', '2024-03-04T00:00:00Z']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: /2024-03-04|04\.03\.2024/ })).toBeVisible();
  expect(saved()).toEqual(operation);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(column).toHaveValue('due');
  await expect(unit).toHaveValue('week');
  await expect(result).toHaveValue('monday');
});

test('@D11.16.7 № 037 · местное время заказа, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'local',
    component: 'xf.dt.tz',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'sold', timezone: 'UTC' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select TIMESTAMPTZ '2024-01-01 01:00:00+00' as sold",
  );
  const column = field(page, 'Поле');
  const zone = field(page, 'Часовой пояс');
  const result = field(page, 'Имя результата');
  await expect(zone).toHaveValue('UTC');
  await column.press('Tab');
  await expect(zone).toBeFocused();
  await zone.fill('America/New_York');
  await result.fill('local_time');
  const expected = {
    ...operation,
    properties: {
      ...operation.properties,
      timezone: 'America/New_York',
      output_column: 'local_time',
    },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'sold', type: 'datetime' },
          { name: 'local_time', type: 'datetime' },
        ],
        rows: [['2024-01-01T01:00:00Z', '2023-12-31T20:00:00Z']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: /2023-12-31|31\.12\.2023/ })).toBeVisible();
  expect(saved()).toEqual(operation);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(column).toHaveValue('sold');
  await expect(zone).toHaveValue('America/New_York');
  await expect(result).toHaveValue('local_time');
});

test('@D11.16.8 № 037 · интервал в семь часов, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'bin',
    component: 'xf.dt.bin',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'sold' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    "select DATE '1970-01-02' as sold",
  );
  const count = field(page, 'Размер интервала');
  const unit = page.getByRole('combobox', { name: 'Единица времени', exact: true });
  const result = field(page, 'Имя результата');
  await expect(count).toHaveAttribute('placeholder', '5');
  await expect(unit).toHaveValue('minute');
  await count.fill('7');
  await count.press('Tab');
  await expect(unit).toBeFocused();
  await unit.selectOption({ label: 'Часы' });
  await result.fill('slot');
  const expected = {
    ...operation,
    properties: { ...operation.properties, count: 7, unit: 'hour', output_column: 'slot' },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'sold', type: 'date' },
          { name: 'slot', type: 'datetime' },
        ],
        rows: [['1970-01-02', '1970-01-01T21:00:00Z']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: /1970-01-01|01\.01\.1970/ })).toBeVisible();
  expect(saved()).toEqual(operation);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(field(page, 'Поле')).toHaveValue('sold');
  await expect(count).toHaveValue('7');
  await expect(unit).toHaveValue('hour');
  await expect(result).toHaveValue('slot');
});

test('@D11.16.9 № 037 · момент расчёта, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'stamped',
    component: 'xf.dt.now',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'loaded_at' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    'select 1 as id',
  );
  const column = field(page, 'Новое поле');
  await field(page, 'Входная таблица').press('Tab');
  await expect(column).toBeFocused();
  await column.fill('');
  await expect(page.getByText('Укажите имя нового поля.')).toBeVisible();
  await column.pressSequentially('processed_at');
  const expected = { ...operation, properties: { table: 'raw', column: 'processed_at' } };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'id', type: 'integer' },
          { name: 'processed_at', type: 'datetime' },
        ],
        rows: [[1, '2026-12-29T12:15:00Z']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: /2026-12-29|29\.12\.2026/ })).toBeVisible();
  expect(saved()).toEqual(operation);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(column).toHaveValue('processed_at');
  await expect(field(page, 'Входная таблица')).toHaveValue('raw');
  await expect(field(page, 'Выходная таблица')).toHaveValue('orders');
});

test('@D11.16.10 № 037 · из секунд Unix в дату, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'epoch',
    component: 'xf.dt.epoch',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'sec' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    'select -0.125 as sec',
  );
  const mode = page.getByRole('combobox', { name: 'Направление', exact: true });
  const result = field(page, 'Имя результата');
  await expect(mode).toHaveValue('to');
  await expect(mode).toHaveAccessibleDescription(/UTC/);
  await mode.selectOption({ label: 'Из секунд Unix' });
  await expect(mode).toHaveAccessibleDescription(/микросекунды/);
  await mode.press('Tab');
  await expect(result).toBeFocused();
  await result.fill('ts');
  const expected = {
    ...operation,
    properties: { ...operation.properties, mode: 'from', output_column: 'ts' },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'sec', type: 'number' },
          { name: 'ts', type: 'datetime' },
        ],
        rows: [[-0.125, '1969-12-31T23:59:59.875Z']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: /1969|1970/ })).toBeVisible();
  expect(saved()).toEqual(operation);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(mode).toHaveValue('from');
  await expect(result).toHaveValue('ts');
});

test('@D11.17.1 № 037 · округление до сотен, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'round',
    component: 'xf.num.round',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'amount' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    'select 150 as amount',
  );
  const decimals = page.getByRole('spinbutton', { name: 'Точность', exact: true });
  const result = field(page, 'Имя результата');
  await expect(decimals).toHaveAttribute('placeholder', '0');
  await expect(decimals).toHaveAccessibleDescription(/до десятков/);
  await decimals.fill('-2');
  await decimals.press('Tab');
  await expect(result).toBeFocused();
  await result.fill('rounded');
  const expected = {
    ...operation,
    properties: { ...operation.properties, decimals: -2, output_column: 'rounded' },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'amount', type: 'integer' },
          { name: 'rounded', type: 'integer' },
        ],
        rows: [[150, 200]],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: '200', exact: true })).toBeVisible();
  expect(saved()).toEqual(operation);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(decimals).toHaveValue('-2');
  await expect(result).toHaveValue('rounded');
});

test('@D11.17.2 № 037 · точный делитель, проба и повторное открытие', async ({ page }) => {
  const operation = {
    id: 'mod',
    component: 'xf.num.mod',
    inputs: [source.id],
    output: 'orders',
    properties: { table: 'raw', column: 'amount', divisor: '2' },
  };
  const { selectOperation, saved } = await fieldOperation(
    page,
    operation,
    undefined,
    'select 7 as amount',
  );
  const divisor = field(page, 'Делитель');
  const mode = page.getByRole('combobox', { name: 'При нехватке точности', exact: true });
  const result = field(page, 'Имя результата');
  await expect(divisor).toHaveAccessibleDescription(/через точку/);
  await expect(mode).toHaveValue('stop');
  await divisor.fill('-0.00');
  await expect(divisor).toHaveAttribute('aria-invalid', 'true');
  const value = '-9007199254740993.25';
  await divisor.fill(value);
  await expect(divisor).toHaveAttribute('aria-invalid', 'false');
  await divisor.press('Tab');
  await expect(mode).toBeFocused();
  await mode.selectOption('round');
  await mode.press('Tab');
  await expect(result).toBeFocused();
  await result.fill('rest');
  const expected = {
    ...operation,
    properties: {
      ...operation.properties,
      divisor: value,
      on_precision_loss: 'round',
      output_column: 'rest',
    },
  };
  await mock(page, {
    tables: [
      {
        name: 'orders',
        columns: [
          { name: 'amount', type: 'integer' },
          { name: 'rest', type: 'string' },
        ],
        rows: [[7, '7.00']],
        row_count: 1,
      },
    ],
  });
  const preview = page.waitForRequest('**/api/v1/runs/preview');
  await button(page, 'Предпросмотр узла').click();
  expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
  await expect(page.getByRole('cell', { name: '7.00', exact: true })).toBeVisible();
  expect(saved()).toEqual(operation);
  await save(page);
  await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
  expect(saved()).toEqual(expected);
  await selectOperation();
  await expect(divisor).toHaveValue(value);
  await expect(mode).toHaveValue('round');
  await expect(result).toHaveValue('rest');
});

for (const { title, id, input, name, outputTable, value, answer } of [
  {
    title: '@D11.17.3 № 037 · модуль числа',
    id: 'abs',
    input: 'delta',
    name: 'magnitude',
    outputTable: 'totals',
    value: -5,
    answer: '5',
  },
  {
    title: '@D11.17.6 № 037 · квадратный корень',
    id: 'sqrt',
    input: 'area',
    name: 'side',
    outputTable: 'sizes',
    value: 9,
    answer: 3,
  },
]) {
  test(title + ', проба и повторное открытие', async ({ page }) => {
    const operation = {
      id,
      component: 'xf.num.' + id,
      inputs: [source.id],
      output: 'orders',
      properties: { table: 'raw', column: 'id' },
    };
    const { selectOperation, saved } = await fieldOperation(
      page,
      operation,
      undefined,
      `select 1 as id, ${value} as ${input}`,
    );
    const column = field(page, 'Поле');
    const result = field(page, 'Имя результата');
    const table = field(page, 'Выходная таблица');
    await column.fill(input);
    await column.press('Tab');
    await expect(result).toBeFocused();
    await result.fill(name);
    await table.fill(outputTable);
    const expected = {
      ...operation,
      output: outputTable,
      properties: { table: 'raw', column: input, output_column: name },
    };
    await mock(page, {
      tables: [
        {
          name: outputTable,
          columns: [
            { name: 'id', type: 'integer' },
            { name: input, type: 'integer' },
            { name, type: typeof answer },
          ],
          rows: [[1, value, answer]],
          row_count: 1,
        },
      ],
    });
    const preview = page.waitForRequest('**/api/v1/runs/preview');
    await button(page, 'Предпросмотр узла').click();
    expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
    await expect(page.getByRole('cell', { name: String(answer), exact: true })).toBeVisible();
    expect(saved()).toEqual(operation);
    await save(page);
    await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
    expect(saved()).toEqual(expected);
    await selectOperation();
    await expect(column).toHaveValue(input);
    await expect(result).toHaveValue(name);
    await expect(table).toHaveValue(outputTable);
  });
}

for (const { title, component, property, label, row } of [
  {
    title: '@D11.17.4 № 037 · основание логарифма',
    component: 'xf.num.log',
    property: 'base',
    label: 'Основание',
    row: [1.0000000000000002, 1],
  },
  {
    title: '@D11.17.5 № 037 · показатель степени',
    component: 'xf.num.power',
    property: 'exponent',
    label: 'Показатель степени',
    row: [-4, null],
  },
]) {
  test(title + ' в пробе и после открытия', async ({ page }) => {
    const operation = {
      id: property,
      component,
      inputs: [source.id],
      output: 'orders',
      properties: { table: 'raw', column: 'amount' },
    };
    const { selectOperation, saved } = await fieldOperation(
      page,
      operation,
      undefined,
      `select ${row[0]}::double as amount`,
    );
    const input = field(page, label);
    const result = field(page, 'Имя результата');
    const table = field(page, 'Выходная таблица');
    await expect(input).toHaveValue('');
    if (property === 'base') {
      await input.fill('1.00000000000000001');
      await input.press('Tab');
      await expect(input).toHaveValue('1.00000000000000001');
      await expect(input).toHaveAttribute('aria-invalid', 'true');
      await input.clear();
      await input.pressSequentially('1e-');
      await expect(input).toHaveAttribute('aria-invalid', 'true');
      await input.pressSequentially('20');
      await expect(input).toHaveAttribute('aria-invalid', 'false');
    } else {
      await input.fill('1e-400');
      await input.press('Tab');
      await expect(input).toHaveAttribute('aria-invalid', 'true');
      await expect(input).toHaveValue('1e-400');
      await input.clear();
      await input.pressSequentially('-5e-');
      await expect(input).toHaveAttribute('aria-invalid', 'true');
      await input.pressSequentially('1');
      await input.press('Tab');
      await expect(input).toHaveValue('-0.5');
    }
    await input.clear();
    await expect(input).toHaveValue('');
    await input.pressSequentially('1.0000000000000002');
    await input.press('Tab');
    await expect(result).toBeFocused();
    await result.fill('score');
    await table.fill('totals');
    const expected = {
      ...operation,
      output: 'totals',
      properties: {
        ...operation.properties,
        [property]: 1.0000000000000002,
        output_column: 'score',
      },
    };
    await mock(page, {
      tables: [
        {
          name: 'totals',
          columns: [
            { name: 'amount', type: 'number' },
            { name: 'score', type: 'number' },
          ],
          rows: [row],
          row_count: 1,
        },
      ],
    });
    const preview = page.waitForRequest('**/api/v1/runs/preview');
    await button(page, 'Предпросмотр узла').click();
    expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
    await expect(page.getByRole('columnheader', { name: 'score' })).toBeVisible();
    expect(saved()).toEqual(operation);
    await save(page);
    await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
    expect(saved()).toEqual(expected);
    await selectOperation();
    await expect(input).toHaveValue('1.0000000000000002');
    await expect(result).toHaveValue('score');
    await expect(table).toHaveValue('totals');
  });
}

for (const manual of [false, true]) {
  test(
    '@D11.17.7 № 037 · проба и сохранение ' + (manual ? 'ручных порогов' : 'равных интервалов'),
    async ({ page }) => {
      const operation = {
        id: 'bucketize',
        component: 'xf.num.bucketize',
        inputs: [source.id],
        output: 'orders',
        properties: { table: 'raw', column: 'age' },
      };
      const { selectOperation, saved } = await fieldOperation(
        page,
        operation,
        undefined,
        'select 65 as age',
      );
      const mode = page.getByRole('combobox', { name: 'Разбиение', exact: true });
      const result = field(page, 'Имя результата');
      const table = field(page, 'Выходная таблица');
      const count = field(page, 'Число интервалов');
      await field(page, 'Поле').press('Tab');
      await expect(mode).toBeFocused();
      await result.fill('group_name');
      await table.fill('groups');
      await count.pressSequentially('1e-');
      await count.press('Tab');
      await expect(count).toHaveValue('1e-');
      await expect(count).toHaveAttribute('aria-invalid', 'true');
      await count.clear();
      await expect(count).toHaveValue('');
      await expect(count).toHaveAttribute('aria-invalid', 'false');
      await count.fill('2');
      await mode.selectOption('manual');
      await field(page, 'Пороги').fill('18, 65');
      await field(page, 'Подписи').fill('Дети, Взрослые, Старшие');
      if (!manual) {
        await mode.selectOption('equal');
        await field(page, 'Нижняя граница').fill('-0.5');
        await field(page, 'Верхняя граница').fill('65');
        await count.fill('4');
      }
      const settings = manual
        ? { bounds: '18, 65', labels: 'Дети, Взрослые, Старшие' }
        : { low: -0.5, high: 65, buckets: 4 };
      const expected = {
        ...operation,
        output: 'groups',
        properties: { ...operation.properties, output_column: 'group_name', ...settings },
      };
      const answer = manual ? 'Старшие' : 5;
      await mock(page, {
        tables: [
          {
            name: 'groups',
            columns: [
              { name: 'age', type: 'integer' },
              { name: 'group_name', type: typeof answer },
            ],
            rows: [[65, answer]],
            row_count: 1,
          },
        ],
      });
      const preview = page.waitForRequest('**/api/v1/runs/preview');
      await button(page, 'Предпросмотр узла').click();
      expect((await preview).postDataJSON().dsl.nodes[1]).toEqual(expected);
      await expect(page.getByRole('cell', { name: String(answer), exact: true })).toBeVisible();
      expect(saved()).toEqual(operation);
      await save(page);
      await expect(page.getByText('Версия 2 · Ревизия 2')).toBeVisible();
      expect(saved()).toEqual(expected);
      await selectOperation();
      await expect(mode).toHaveValue(manual ? 'manual' : 'equal');
      await expect(result).toHaveValue('group_name');
      await expect(table).toHaveValue('groups');
      for (const [key, value] of Object.entries(settings)) {
        await expect(page.locator('[name="/properties/' + key + '"]')).toHaveValue(String(value));
      }
    },
  );
}

for (const stage of ['validate', 'denied', 'pending', 'saved'] as const) {
  test('@UX03.03 отзыв редактирования · ' + stage, async ({ page }) => {
    let viewer = false;
    let writes = 0;
    let reads = 0;
    let pending: Route | undefined;
    const deny = (r: Route) => {
      viewer = true;
      return r.fulfill({ status: 403, json: { error: 'permission_denied' } });
    };
    await page.route('**/api/v1/auth/me', (r) =>
      r.fulfill({ json: viewer ? { ...me, role: 'viewer' } : me }),
    );
    await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
    if (stage === 'validate') await page.route(path + '/validate', deny);
    await page.route(path, (r) => {
      if (r.request().method() === 'GET') {
        reads++;
        return respond(r, report);
      }
      writes++;
      if (stage === 'denied') return deny(r);
      if (stage === 'saved') return respond(r, r.request().postDataJSON().dsl, 2);
      pending = r;
    });
    await page.goto('/reports/42/edit');
    const title = field(page, 'Заголовок');
    await title.fill('Закрытая правка');
    await save(page);
    if (stage === 'pending' || stage === 'saved') {
      await expect.poll(() => writes).toBe(1);
      if (stage === 'saved') await expect(page.getByText('Без изменений')).toBeVisible();
      viewer = true;
      await page.evaluate(() => window.dispatchEvent(new Event('focus')));
    }
    await expect(page).toHaveURL('/reports');
    if (pending) await respond(pending, report, 2);
    await expect(title).toHaveCount(0);
    await expect(page.locator('body')).not.toContainText(/Продажи|Закрытая правка/);
    const outcome =
      stage === 'pending'
        ? 'Неизвестно, сохранились ли изменения'
        : stage === 'saved'
          ? 'Сервер подтвердил сохранение'
          : 'Изменения не сохранены';
    await expect(page.getByText(outcome, { exact: false })).toBeVisible();
    expect(writes).toBe(stage === 'validate' ? 0 : 1);
    expect(reads).toBe(1);
  });
}

test('@UX03.03 отказ записи закрывает объект до нового перехода с проверкой прав', async ({
  page,
}) => {
  let reads = 0;
  let writes = 0;
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route(path, (r) => {
    if (r.request().method() === 'GET') {
      reads++;
      return respond(r, report);
    }
    writes++;
    return r.fulfill({ status: 403, json: { error: 'permission_denied' } });
  });
  await page.goto('/reports/42/edit');
  const title = field(page, 'Заголовок');
  await title.fill('Закрытая правка');
  await save(page);
  await expect(page.getByText(/Объект недоступен.*Изменения не сохранены/)).toBeVisible();
  await expect(title).toHaveCount(0);
  expect(reads).toBe(1);
  await page.getByText('К каталогу', { exact: true }).click();
  await expect(page).toHaveURL('/reports');
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
  expect(reads).toBe(1);
  await page.goBack();
  await expect(title).toHaveValue(report.title);
  expect(reads).toBe(2);
  expect(writes).toBe(1);
});

test('@UX03.03 отказ создания не блокирует чтение каталога', async ({ page }) => {
  await page.route('**/api/v1/reports/validate', (r) => r.fulfill({ json: { valid: true } }));
  await page.route('**/api/v1/reports', (r) =>
    r.fulfill({ status: 403, json: { error: 'permission_denied' } }),
  );
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/new');
  await button(page, 'JSON').click();
  await field(page, 'JSON отчёта').fill(JSON.stringify(report));
  await button(page, 'Применить').click();
  await save(page);
  await expect(page.getByText(/Изменения не сохранены/)).toBeVisible();
  await page.getByText('К каталогу', { exact: true }).click();
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
});

for (const changed of [true, false]) {
  test(
    '@UX07.01 сброс JSON после отката ' +
      (changed ? 'с изменением документа' : 'без изменения документа'),
    async ({ page }) => {
      await page.route(path, (r) => respond(r, report, 7));
      await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
      await page.goto('/reports/42/edit');
      if (changed) await field(page, 'Заголовок').fill('Локальный');
      await button(page, 'JSON').click();
      await field(page, 'JSON отчёта').fill('{');
      await page.getByRole('link', { name: 'К каталогу' }).click();
      await expect(page).toHaveURL(/\/reports(\?|$)/);
      await page.route(path, (r) => respond(r, { ...report, title: 'После отката' }, 8));
      await page.goBack();
      await button(page, 'Сбросить изменения JSON').click();
      await button(page, 'Сбросить изменения').click();
      if (changed) {
        await expect(button(page, 'Перенести правки')).toBeVisible();
        await expect(field(page, 'JSON отчёта')).toHaveValue(/Локальный/);
        await button(page, 'Отменить').click();
        await button(page, 'Открыть текущую версию').click();
      }
      await expect(field(page, 'JSON отчёта')).toHaveValue(/После отката/);
      await expect(page.getByRole('dialog')).toHaveCount(0);
      await expect(page.getByText(/Отчёт на сервере изменился/)).toHaveCount(0);
    },
  );
}
