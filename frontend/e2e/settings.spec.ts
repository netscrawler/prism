import { mockLuaAnalysis } from './lua-fixture';
import { ownerRights } from './report-rights';
import { expect, test, type Page } from '@playwright/test';
import { contracts, schema } from './contracts';

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
const field = (page: Page, name: string) => page.getByLabel(name, { exact: true });
const parameter = { name: 'city', type: 'string', required: true, pattern: '^A' };
const report = {
  schema_version: 2,
  name: 'Sales',
  title: 'Продажи',
  evaluation: 'true',
  parameters: [parameter],
  nodes: [
    {
      id: 'raw',
      component: 'src.postgres',
      connection: 'db',
      output: 'sales',
      properties: { query: 'select 1' },
    },
    {
      id: 'split',
      component: 'xf.lua',
      inputs: ['raw'],
      properties: {
        script: 'return {}',
        outputs: [{ name: 'cities' }, { name: 'areas' }],
      },
    },
    { id: 'result', component: 'snk.report', inputs: ['split'], properties: { formats: ['html'] } },
  ],
  'x-ui': { opaque: true },
};

async function open(page: Page, overrides = {}, archived = false, customSchema?: typeof schema) {
  await contracts(page);
  if (customSchema) {
    await page.route('**/api/v1/schema/report', (r) => r.fulfill({ json: customSchema }));
  }
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({
      json: {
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
      },
    }),
  );
  await page.route('**/api/v1/reports/42', (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: {
        id: '42',
        version: 1,
        revision: 1,
        active: 'active' in overrides && overrides.active,
        archived,
        ...ownerRights,
        dsl: { ...report, ...overrides },
      },
    }),
  );
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({
      json: {
        total: 2,
        items: [
          {
            id: '00000000-0000-4000-8000-000000000002',
            name: 'team',
            type: 'tg',
            actions: { view: true, use: true },
            available: true,
          },
          { name: 'mail', type: 'email', actions: { view: true, use: true }, available: true },
        ],
      },
    }),
  );
  await page.route('**/api/v1/crons?*', (r) =>
    r.fulfill({
      json: {
        total: 2,
        items: [
          {
            name: 'daily',
            actions: { view: false, use: true },
            cron: '0 10 * * *',
            enabled: true,
          },
          {
            name: 'weekly',
            actions: { view: false, use: true },
            cron: '0 10 * * 1',
            enabled: false,
          },
        ],
      },
    }),
  );
  await page.goto('/reports/42/edit');
  await button(page, 'Свойства').click();
}

test('@F22 умолчания и границы TTL', async ({ page }) => {
  await open(page);
  const ttl = field(page, 'Срок кэша, мин');
  await expect(ttl).toHaveValue('10');
  await expect(field(page, 'Живой режим')).not.toBeChecked();
  await expect(field(page, 'Хранить дней')).toHaveValue('90');
  await expect(field(page, 'Максимум версий')).toHaveValue('200');
  await button(page, 'JSON').click();
  expect(JSON.parse(await field(page, 'JSON отчёта').inputValue())).toEqual(report);
  await button(page, 'Свойства').click();
  const errors: Error[] = [];
  page.on('pageerror', (error) => errors.push(error));
  await ttl.clear();
  await expect(ttl).toHaveValue('');
  await ttl.pressSequentially('123');
  await expect(ttl).toHaveValue('123');
  await field(page, 'Живой режим').check();
  expect(errors).toEqual([]);
  for (const value of ['0', '1.5', '1', '1441', '1440']) {
    await ttl.fill(value);
    await expect
      .poll(() => ttl.evaluate((input: HTMLInputElement) => input.validity.valid))
      .toBe(value === '1' || value === '1440');
  }
});

const validate = '**/api/v1/reports/42/validate';

test('@F22 свойства, подсказки CEL, история правок и проверка DSL', async ({ page }) => {
  await page.route(validate, (r) => r.fulfill({ json: { valid: true } }));
  await open(page);
  await expect(field(page, 'Имя')).toHaveJSProperty('readOnly', true);
  await field(page, 'Заголовок').fill('Отгрузки');
  await field(page, 'Активен').check();
  const period = page.getByRole('combobox', { name: 'Период по умолчанию', exact: true });
  await expect(period).toHaveValue('today');
  await period.selectOption('week');
  const usePeriod = field(page, 'Использовать период');
  await expect(usePeriod).toBeChecked();
  await usePeriod.uncheck();
  await button(page, 'Развернуть Условие доставки (CEL)').click();
  const hints = page.getByRole('group', { name: 'Подсказки' });
  await expect(hints).toContainText(/params.*city/);
  await expect(hints).toContainText(/report.*cities/);
  await button(page, 'Свернуть').click();
  await expect(page.locator('dialog')).toHaveCount(0);
  await expect(button(page, 'Развернуть Условие доставки (CEL)')).toBeFocused();
  const evaluation = 'params.city == "Athens"';
  await field(page, 'Условие доставки (CEL)').fill(evaluation);
  await field(page, 'Хранить дней').fill('3650');
  await field(page, 'Максимум версий').fill('10000');
  const dedup = field(page, 'Пропускать повторную доставку');
  await dedup.check();
  await button(page, 'Отменить').click();
  await expect(dedup).not.toBeChecked();
  await button(page, 'Повторить').click();
  await expect(dedup).toBeChecked();
  const request = page.waitForRequest(validate);
  await button(page, 'Проверить').click();
  expect((await request).postDataJSON()).toEqual({
    dsl: {
      ...report,
      title: 'Отгрузки',
      active: true,
      default_period: 'week',
      uses_period: false,
      evaluation,
      history: { days: 3650, max_versions: 10000 },
      dedup: true,
    },
  });
});

test('@F22 свойства архивного отчёта доступны только для чтения', async ({ page }) => {
  await open(page, {}, true);
  for (const name of ['Заголовок', 'Условие доставки (CEL)', 'Срок кэша, мин', 'Шаблон RE2']) {
    await expect(field(page, name)).not.toBeEditable();
  }
  for (const name of [
    'Активен',
    'Использовать период',
    'Живой режим',
    'Пропускать повторную доставку',
  ]) {
    await expect(field(page, name)).toBeDisabled();
  }
});

test('@F22 несколько выходов Lua требуют выбора таблицы', async ({ page }) => {
  await open(page);
  await page
    .getByRole('combobox', { name: 'Источник вариантов', exact: true })
    .selectOption('node');
  await page.getByRole('combobox', { name: 'Узел', exact: true }).selectOption('split');
  await expect(page.getByText('Выберите таблицу.', { exact: true })).toBeVisible();
  await page.getByRole('combobox', { name: 'Таблица', exact: true }).selectOption('areas');
  await field(page, 'Поле').fill('district');
  await button(page, 'JSON').click();
  expect(JSON.parse(await field(page, 'JSON отчёта').inputValue()).parameters).toEqual([
    { ...parameter, options_from: { node: 'split', table: 'areas', field: 'district' } },
  ]);
});

const failure = {
  status: 422,
  json: {
    fields: [
      { path: '/dsl/parameters/0/pattern', message: 'RE2 отклонил выражение', code: 'invalid' },
    ],
  },
};

test('@F22 серверный отказ RE2 ведёт к шаблону и допускает исправление', async ({ page }) => {
  await page.route(validate, (r) => r.fulfill(failure));
  await open(page);
  const pattern = field(page, 'Шаблон RE2');
  await pattern.fill('(?=A)');
  await button(page, 'JSON').click();
  await button(page, 'Проверить').click();
  const issue = page.getByRole('button', { name: /Параметр city.*Шаблон RE2/ });
  await issue.focus();
  await issue.press('Enter');
  await expect(pattern).toBeFocused();
  await expect(pattern).toHaveAccessibleDescription(
    'Проверьте синтаксис регулярного выражения RE2.',
  );
  await expect(pattern).toHaveAttribute('aria-invalid', 'true');
  await expect(pattern).toBeInViewport();
  await expect(pattern).toHaveValue('(?=A)');
  await pattern.fill('^B');
  await expect(page.locator('ol button').filter({ hasText: 'RE2' })).toHaveCount(0);
  await expect(pattern).toHaveValue('^B');
});

test('@F22 запоздалая ошибка RE2 после перестановки не помечает другой параметр', async ({
  page,
}) => {
  let finish!: () => void;
  const wait = new Promise<void>((resolve) => {
    finish = resolve;
  });
  await page.route(validate, async (r) => {
    await wait;
    await r.fulfill(failure);
  });
  const country = { name: 'country', type: 'string' };
  await open(page, { parameters: [parameter, country] });
  const request = page.waitForRequest(validate);
  await button(page, 'Проверить').click();
  await request;
  await page
    .getByRole('group', { name: 'Параметр 2' })
    .getByRole('button', { name: 'Переместить вверх' })
    .click();
  finish();
  await expect(button(page, 'Проверить')).toBeEnabled();
  await expect(page.locator('ol button').filter({ hasText: 'RE2' })).toHaveCount(0);
  await button(page, 'JSON').click();
  expect(JSON.parse(await field(page, 'JSON отчёта').inputValue()).parameters).toEqual([
    country,
    parameter,
  ]);
});

test('@F22 обязательный параметр без умолчания конфликтует с расписанием', async ({ page }) => {
  await open(page, { crons: ['daily'] });
  await expect(page.getByText(/публичную ссылку.*Бот направит в кабинет/)).toBeVisible();
  const daily = page.getByRole('checkbox', { name: /daily/ });
  await expect(daily).toBeChecked();
  await expect(daily).toHaveAccessibleName(/Конфликт/);
  await expect(page.getByRole('checkbox', { name: /weekly/ })).toBeDisabled();
  await daily.uncheck();
  await expect(daily).toBeDisabled();
  await expect(daily).not.toBeChecked();
});

test('@F22 обновление списков сохраняет отсутствующие имена и изменения редактора', async ({
  page,
}) => {
  await open(page, { parameters: [{ ...parameter, default: 'Athens' }] });
  await field(page, 'Заголовок').fill('Отгрузки');
  for (const name of [/team.*Telegram/, /mail.*Email/, /daily.*включено/, /weekly.*выключено/]) {
    await page.getByRole('checkbox', { name }).check();
  }
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [
          { name: 'office', type: 'max', actions: { view: true, use: true }, available: true },
        ],
      },
    }),
  );
  await button(page, 'Обновить списки').click();
  await expect(page.getByRole('checkbox', { name: /office/ })).toBeVisible();
  await expect(page.getByRole('checkbox', { name: /team.*нет в списке/ })).toBeChecked();
  await button(page, 'JSON').click();
  expect(JSON.parse(await field(page, 'JSON отчёта').inputValue())).toMatchObject({
    title: 'Отгрузки',
    recipients: ['team', 'mail'],
    crons: ['daily', 'weekly'],
  });
});

test('@F22 отдельные правки одного параметра отменяются по очереди', async ({ page }) => {
  await open(page);
  const name = field(page, 'Имя параметра');
  await name.fill('area');
  await name.blur();
  await name.fill('town');
  await button(page, 'Отменить').click();
  await expect(name).toHaveValue('area');
});

test('@F22 false и 0 допускают расписание, сбой списка не теряет назначение', async ({ page }) => {
  await open(page, {
    parameters: [
      { name: 'enabled', type: 'boolean', required: true, default: false },
      { name: 'count', type: 'integer', required: true, default: 0 },
    ],
  });
  const daily = page.getByRole('checkbox', { name: /daily/ });
  await daily.check();
  await page.route(
    '**/api/v1/crons?*',
    (r) => r.fulfill({ status: 500, json: { error: 'internal_error' } }),
    { times: 1 },
  );
  await button(page, 'Обновить списки').click();
  await expect(page.getByText(/Обновите списки/)).toBeVisible();
  await expect(daily).toBeChecked();
  await button(page, 'Обновить списки').click();
  await expect(daily).toHaveAccessibleName(/включено/);
  await expect(daily).toBeChecked();
});

test('@F22 неизвестный период из JSON можно заменить на сегодня', async ({ page }) => {
  await open(page, { default_period: 'bogus' });
  const period = page.getByRole('combobox', { name: 'Период по умолчанию' });
  await expect(period).toHaveValue('bogus');
  await period.selectOption('today');
  await button(page, 'JSON').click();
  expect(JSON.parse(await field(page, 'JSON отчёта').inputValue()).default_period).toBe('today');
});

test('@F22 исправление срока кэша сбрасывает серверную и локальную ошибки', async ({ page }) => {
  await open(page);
  await page.route(validate, (r) =>
    r.fulfill({
      status: 422,
      json: {
        fields: [
          { path: '/live/cache_ttl_minutes', code: 'invalid', message: 'Недопустимый срок' },
        ],
      },
    }),
  );
  const ttl = field(page, 'Срок кэша, мин');
  await ttl.fill('0');
  await button(page, 'Проверить').click();
  await expect(ttl).toHaveAccessibleDescription(/от 1 до 1 440 минут/i);
  await ttl.fill('1');
  await expect(ttl).toHaveAttribute('aria-invalid', 'false');
  await expect(ttl).toHaveAccessibleDescription(/от 1 до 1 440 минут/i);
});

test('@F36 возврат из карточки обновляет варианты, сохраняет заголовок и выбор', async ({
  page,
}) => {
  const id = '00000000-0000-4000-8000-000000000002';
  await open(page);
  await field(page, 'Заголовок').fill('Отгрузки');
  await page.getByRole('checkbox', { name: /team.*Telegram/ }).check();
  await page.route('**/api/v1/recipients/' + id, (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: {
        id,
        name: 'team',
        revision: 1,
        actions: { view: true, use: true, edit: false, manage: false },
        type: 'smb',
        remote_path: '/data',
        usages: { reports: [] },
      },
    }),
  );
  await page.getByRole('link', { name: 'Открыть получателя team' }).click();
  await expect(page.getByLabel('Путь SMB')).toHaveValue('/data');
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [
          { id, name: 'office', type: 'max', actions: { view: true, use: true }, available: true },
        ],
      },
    }),
  );
  await page.goBack();
  await button(page, 'Свойства').click();
  await expect(field(page, 'Заголовок')).toHaveValue('Отгрузки');
  await expect(page.getByRole('checkbox', { name: /team.*нет в списке/ })).toBeChecked();
  await expect(page.getByRole('link', { name: 'Открыть получателя office' })).toBeVisible();
});

test('@R16 клавиатурой к параметру и позиции в условии доставки', async ({ page }) => {
  const fields = [
    ...failure.json.fields,
    { path: '/evaluation', code: 'invalid', message: 'Ошибка CEL, строка 2, столбец 2' },
  ];
  await page.route(validate, (r) => r.fulfill({ status: 422, json: { fields } }));
  await open(page, { evaluation: 'true &&\nfalse' });
  await button(page, 'Проверить').click();
  const issues = page.locator('ol li button');
  await issues.last().press('Enter');
  const condition = field(page, 'Условие доставки (CEL)');
  await expect(condition).toBeFocused();
  await expect(condition).toHaveJSProperty('selectionStart', 9);
  await expect(condition).toHaveAccessibleDescription(
    'Ошибка синтаксиса CEL, строка 2, столбец 2. Проверьте код.',
  );
  await issues.first().press('Enter');
  await expect(field(page, 'Шаблон RE2')).toBeFocused();
  await expect(condition).toHaveValue('true &&\nfalse');
  await expect(button(page, 'Отменить')).toBeDisabled();
});

test('@R16 конфликт источников вариантов ведёт к выбору источника', async ({ page }) => {
  const fields = [
    {
      path: '/parameters/0/options_from',
      code: 'parameter_options_conflict',
      message: 'Выберите один источник',
    },
  ];
  await page.route(validate, (r) => r.fulfill({ status: 422, json: { fields } }));
  await open(page, {
    parameters: [{ ...parameter, enum: ['A'], options_from: { node: 'raw', field: 'city' } }],
  });
  await button(page, 'Проверить').click();
  await page.getByRole('button', { name: /Выберите один источник/ }).click();
  const select = page.getByRole('combobox', { name: 'Источник вариантов' });
  await expect(select).toBeFocused();
  await expect(select).toHaveAccessibleDescription('Выберите один источник');
});

test('@G08 активный отчёт открывается без несохранённой правки', async ({ page }) => {
  await open(page, { active: true });
  const active = field(page, 'Активен');
  await expect(active).toBeChecked();
  await expect(button(page, 'Сохранить')).toBeDisabled();
  await active.uncheck();
  await expect(button(page, 'Сохранить')).toBeEnabled();
});

test('@B07 № 109 ограничения у выбранных имён обновляются без потери черновика', async ({
  page,
}) => {
  const recipients = ['Дежурная смена · Демо'];
  const crons = ['Смена в 09:00'];
  await open(page, { parameters: [], recipients, crons });
  const actions = { use: true, view: false };
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({
      json: {
        total: 1,
        items: [
          {
            name: recipients[0],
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
    r.fulfill({ json: { total: 1, items: [{ name: crons[0], actions, enabled: false }] } }),
  );
  await button(page, 'Обновить списки').click();
  await expect(page.getByRole('group', { name: 'Получатели' })).toContainText(
    'даже при ручном запуске',
  );
  await expect(page.getByRole('group', { name: 'Расписания' })).toContainText(
    'не запустит отчёт автоматически',
  );
  const person = page.getByRole('checkbox', { name: /Дежурная смена/ });
  await expect(person).toHaveAccessibleDescription(/даже при ручном запуске/);
  await person.uncheck();
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({
      json: { total: 1, items: [{ name: recipients[0], actions, type: 'tg', available: true }] },
    }),
  );
  await person.check();
  await expect(person).not.toHaveAccessibleDescription(/даже при ручном запуске/);
  await button(page, 'JSON').click();
  expect(JSON.parse(await field(page, 'JSON отчёта').inputValue())).toMatchObject({
    recipients,
    crons,
  });
});

test('@D04 № 145 редактор не подставляет true в условие автора или ручной JSON', async ({
  page,
}) => {
  await page.route(validate, (r) =>
    r.fulfill({ status: 422, json: { fields: [{ path: '/evaluation', code: 'invalid_schema' }] } }),
  );
  await open(page, { evaluation: 'false' });
  const cel = field(page, 'Условие доставки (CEL)');
  await expect(cel).toHaveValue('false');
  await cel.clear();
  for (const value of ['', undefined]) {
    if (value === undefined) {
      await button(page, 'JSON').click();
      await field(page, 'JSON отчёта').fill(JSON.stringify({ ...report, evaluation: undefined }));
      await button(page, 'Применить').click();
      await button(page, 'Свойства').click();
    }
    await expect(cel).toHaveValue('');
    const request = page.waitForRequest(validate);
    await button(page, 'Проверить').click();
    expect((await request).postDataJSON().dsl.evaluation).toBe(value);
    await expect(page.locator('ol button')).toContainText('Условие доставки');
  }
});

test('@D04 № 110 у Shift вкладка «Сейчас» зависит от текущих HTML-выходов и режима', async ({
  page,
}) => {
  const sink = (id: string, ...formats: string[]) => ({
    id,
    component: 'snk.report',
    inputs: ['raw'],
    properties: { formats },
  });
  const shift = { ...report, name: 'Shift', nodes: [report.nodes[0], sink('daily_html', 'text')] };
  await open(page, shift);
  const section = page
    .locator('section')
    .filter({ has: page.getByRole('heading', { name: 'Живой режим и история' }) })
    .last();
  const live = field(page, 'Живой режим');
  await live.check();
  await expect(section).toContainText(/«Сейчас».*не появится/);
  await expect(section).toContainText(/добав.*HTML/i);
  await expect(section).toContainText(/однократн.*просмотр/i);
  await expect(section).toContainText(/параметр.*период/i);
  await expect(section).toContainText(/рассыл/i);
  await expect(button(page, 'Сохранить')).toBeEnabled();
  const outputs = ['daily_html', 'monthly_html'];
  for (const ids of [['daily_html'], outputs, ['monthly_html'], []]) {
    await button(page, 'JSON').click();
    const nodes = [
      report.nodes[0],
      ...outputs.map((id) => sink(id, ids.includes(id) ? 'html' : 'text')),
    ];
    await field(page, 'JSON отчёта').fill(
      JSON.stringify({ ...shift, live: { enabled: true }, nodes }),
    );
    await button(page, 'Применить').click();
    await button(page, 'Свойства').click();
    for (const id of outputs) {
      if (ids.includes(id)) await expect(section).toContainText(id);
      else await expect(section).not.toContainText(id);
    }
    if (ids.length === 2) {
      await live.uncheck();
      await expect(section).toContainText(/включ.*живой режим/i);
      await live.check();
    }
  }
  await expect(section).toContainText(/«Сейчас».*не появится/);
});

const limits = [
  ['Срок кэша, мин', '/live/cache_ttl_minutes', 1440, /от 1 до 1 440 минут/i],
  ['Хранить дней', '/history/days', 3650, /от 1 до 3 650 дней/i],
  ['Максимум версий', '/history/max_versions', 10000, /от 1 до 10 000 версий/i],
] as const;

test('@D04 № 111 диапазоны видны до ввода, обе границы включены', async ({ page }) => {
  await open(page);
  for (const [label, , max, range] of limits) {
    const input = field(page, label);
    await expect(input).toHaveAccessibleDescription(range);
    for (const value of [1, max, max + 1]) {
      await input.fill(String(value));
      await expect(input).toHaveAttribute('aria-invalid', String(value > max));
      await expect(input).toHaveAccessibleDescription(range);
    }
  }
});

test('@D04 @G01 № 111 три ошибки, частичное исправление и поздний ответ', async ({ page }) => {
  await open(page);
  const fields = limits.map(([, path]) => ({
    path,
    code: 'invalid_schema',
    message: 'private_secret',
  }));
  const failure = { status: 422, json: { fields } };
  await page.route(validate, (r) => r.fulfill(failure));
  const ttl = field(page, limits[0][0]);
  await ttl.fill('-2');
  await field(page, limits[1][0]).fill('0');
  await field(page, limits[2][0]).fill('0');
  await button(page, 'Проверить').click();
  const issues = page.locator('ol button');
  await expect(issues).toHaveCount(3);
  for (const [label, , , range] of limits) {
    await expect(issues.filter({ hasText: range })).toHaveCount(1);
    await expect(field(page, label)).toHaveAccessibleDescription(range);
  }
  await expect(page.locator('body')).not.toContainText('private_secret');
  await ttl.fill('1');
  await expect(issues).toHaveCount(2);
  await expect(issues.filter({ hasText: limits[0][3] })).toHaveCount(0);
  await ttl.fill('-2');
  let finish!: () => void;
  const wait = new Promise<void>((resolve) => {
    finish = resolve;
  });
  await page.route(validate, async (r) => {
    await wait;
    await r.fulfill(failure);
  });
  const request = page.waitForRequest(validate);
  await button(page, 'Проверить').click();
  await request;
  await ttl.fill('1');
  finish();
  await expect(button(page, 'Проверить')).toBeEnabled();
  await expect(ttl).toHaveAttribute('aria-invalid', 'false');
  await expect(issues.filter({ hasText: limits[0][3] })).toHaveCount(0);
});

test('@D04 № 111 изменённая схема задаёт пределы поля и ошибки', async ({ page }) => {
  const custom = structuredClone(schema);
  const { live } = custom.properties as { live: { properties: { cache_ttl_minutes: object } } };
  Object.assign(live.properties.cache_ttl_minutes, { minimum: 2, maximum: 60 });
  await open(page, {}, false, custom);
  await page.route(validate, (r) =>
    r.fulfill({
      status: 422,
      json: { fields: [{ path: '/live/cache_ttl_minutes', code: 'invalid_schema' }] },
    }),
  );
  const ttl = field(page, 'Срок кэша, мин');
  await expect(ttl).toHaveAccessibleDescription(/от 2 до 60 минут/i);
  await ttl.fill('1');
  await expect(ttl).toHaveAttribute('aria-invalid', 'true');
  await button(page, 'Проверить').click();
  await expect(page.locator('ol button')).toContainText(/от 2 до 60 минут/i);
  await expect(ttl).toHaveAccessibleDescription(/от 2 до 60 минут/i);
  await expect(page.locator('body')).not.toContainText('1 440 минут');
});

test('@D06 № 115 фокус и история после перестановки параметров', async ({ page }) => {
  const parameters = ['region', 'limit'].map((name) => ({ name, type: 'string' }));
  await open(page, { parameters });
  const up = button(page, 'Переместить вверх');
  const first = field(page, 'Имя параметра').first();
  await up.last().press('Enter');
  await expect(up.first()).toBeFocused();
  await expect(page.getByRole('status').filter({ hasText: 'Позиция 1 из 2' })).toHaveCount(1);
  await page.keyboard.press('Enter');
  await expect(first).toHaveValue('limit');
  await button(page, 'Отменить').click();
  await expect(first).toHaveValue('region');
  await button(page, 'Повторить').click();
  await expect(first).toHaveValue('limit');
  await button(page, 'Удалить параметр region').press('Enter');
  await expect(button(page, 'Удалить параметр limit')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(button(page, 'Добавить параметр')).toBeFocused();
});

test('@D06 № 115 входы и вложенные столбцы второй таблицы Lua', async ({ page }) => {
  await mockLuaAnalysis({ page });
  const columns = ['a', 'b'].map((name) => ({ name, type: 'integer' }));
  await open(page, {
    nodes: [
      { id: 'a', component: 'src.http' },
      { id: 'b', component: 'src.http' },
      {
        id: 'lua',
        component: 'xf.lua',
        inputs: ['a', 'b'],
        properties: {
          script: 'return {}',
          outputs: [
            { name: 'first', columns },
            { name: 'second', columns },
          ],
        },
      },
    ],
  });
  await button(page, 'Схема').click();
  await button(page, 'Выбрать lua').click();
  const input = button(page, 'Поднять вход b');
  await input.press('Enter');
  await expect(input).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(input).toBeDisabled();
  await button(page, 'Поднять столбец 2').last().press('Enter');
  await expect(button(page, 'Поднять столбец 1').last()).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(field(page, 'Имя столбца').nth(2)).toHaveValue('b');
  await button(page, 'Удалить столбец 2').last().press('Enter');
  await expect(button(page, 'Удалить столбец 1').last()).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(button(page, 'Добавить столбец').last()).toBeFocused();
});

test('@D06 № 125 недоступная таблица вариантов не предлагает столбцы первого совпадения', async ({
  page,
}) => {
  const outputs = ['first', 'second'].map((name) => ({
    name: 'summary',
    columns: [{ name, type: 'string' }],
  }));
  await open(page, {
    nodes: [{ id: 'lua', component: 'xf.lua', properties: { script: 'return {}', outputs } }],
    parameters: [{ ...parameter, options_from: { node: 'lua', table: 'summary', field: 'first' } }],
  });
  await expect(field(page, 'Поле')).toHaveValue('first');
  await expect(page.locator('#parameter-columns-0 option')).toHaveCount(0);
});

test('@D10 № 112 список и умолчание следуют за параметром', async ({ page }) => {
  const region = { name: 'region', type: 'string', enum: ['Север', 'Юг'] };
  const neighbor = { name: 'limit', type: 'integer' };
  await open(page, { parameters: [neighbor, region] });
  await field(page, 'Задать умолчание').last().check();
  const fallback = page.getByRole('combobox', { name: 'Умолчание', exact: true });
  await fallback.selectOption({ label: 'Юг' });
  const source = page.getByRole('combobox', { name: 'Источник вариантов', exact: true });
  await source.last().selectOption('node');
  await button(page, 'Переместить вверх').last().click();
  await button(page, 'JSON').click();
  const dsl = async () => JSON.parse(await field(page, 'JSON отчёта').inputValue()).parameters;
  expect(await dsl()).toEqual([
    { name: 'region', type: 'string', default: 'Юг', options_from: { node: '', field: '' } },
    neighbor,
  ]);
  await button(page, 'Свойства').click();
  await source.first().selectOption('enum');
  await expect(fallback).toHaveValue('Юг');
  await button(page, 'Отменить').click();
  await expect(source.first()).toHaveValue('node');
  await button(page, 'Повторить').click();
  await button(page, 'JSON').click();
  expect(await dsl()).toEqual([{ ...region, default: 'Юг' }, neighbor]);
});

test('@D10 № 113 смена типа, отмена и календарь', async ({ page }) => {
  await open(page, {
    parameters: [{ name: 'limit', type: 'integer', default: 8, minimum: 1, maximum: 10 }],
  });
  const type = page.getByRole('combobox', { name: 'Тип параметра', exact: true });
  await type.selectOption('boolean');
  await expect(field(page, 'Задать умолчание')).not.toBeChecked();
  await expect(field(page, 'Минимум')).toHaveCount(0);
  await expect(page.getByText(/несовместимые значения/i)).toBeVisible();
  await button(page, 'Отменить').click();
  await expect(field(page, 'Умолчание')).toHaveValue('8');
  await expect(field(page, 'Минимум')).toHaveValue('1');
  await expect(field(page, 'Максимум')).toHaveValue('10');
  await button(page, 'Повторить').click();
  await field(page, 'Задать умолчание').check();
  await expect(page.getByRole('combobox', { name: 'Умолчание', exact: true })).toHaveValue('false');
  await type.selectOption('date');
  await field(page, 'Задать умолчание').check();
  await expect(field(page, 'Умолчание')).toHaveAttribute('type', 'date');
  await field(page, 'Умолчание').fill('2026-01-02');
  await type.selectOption('datetime');
  await field(page, 'Задать умолчание').check();
  await expect(field(page, 'Умолчание')).toHaveAttribute('type', 'datetime-local');
  await field(page, 'Умолчание').fill('2026-01-02T13:15');
  await expect(page.getByText(/UTC\+03:00/)).toBeVisible();
  await button(page, 'JSON').click();
  expect(JSON.parse(await field(page, 'JSON отчёта').inputValue()).parameters[0].default).toBe(
    '2026-01-02T13:15:00+03:00',
  );
});
