import { ownerRights } from './report-rights';
import { expect, test, type Page, type Request } from '@playwright/test';
import { contracts } from './contracts';
import { button } from './graph-fixture';

const id = '00000000-0000-4000-8000-000000000002';
const path = '/reports/' + id;
const runId = '00000000-0000-4000-8000-000000000001';
const statusUrl = '/api/v1/runs/' + runId;
const people = [
  { name: 'Отдел', type: 'tg' },
  { name: 'Склад', type: 'email' },
];
const manual = 'Запустить с рассылкой';
const confirm = 'Подтвердить рассылку';
const withoutDelivery = 'Запустить без отправки';
const personal = 'Тест сохранённой версии';

async function open(page: Page, active = true, recipients = ['Отдел', 'Склад'], archived = false) {
  const requests: Request[] = [];
  const dsl = {
    schema_version: 2,
    name: 'Sales',
    title: 'Продажи',
    active,
    recipients,
    uses_period: false,
    nodes: ['north', 'south'].map((id) => ({
      id,
      component: 'snk.report',
      properties: { title: id, formats: ['csv', 'html'] },
    })),
  };
  const report = {
    ...ownerRights,
    id,
    active,
    dsl,
    version: 3,
    revision: '9007199254740993',
    archived,
  };
  await contracts(page);
  const row = {
    id,
    name: dsl.name,
    title: dsl.title,
    active,
    archived,
    all: true,
    groups: [],
    ...ownerRights,
    updated_at: '2026-12-20T12:00:00Z',
  };
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [row], total: 1 } }));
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
    telegram_linked: true,
    personal_delivery: { email: null, telegram: null },
    csrf_token: 'csrf',
    report_timezone: 'Europe/Moscow',
  };
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  const delivery = { delivery_version: 'v1' };
  await page.route('**/api/v1' + path + '/delivery-version', (r) =>
    r.fulfill({
      body: JSON.stringify({
        ...delivery,
        report_revision: report.revision,
        recipients: people.filter((p) => report.dsl.recipients.includes(p.name)),
      }).replace(JSON.stringify(report.revision), report.revision),
    }),
  );
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      body: JSON.stringify(report).replace(JSON.stringify(report.revision), report.revision),
    }),
  );
  await page.route('**/api/v1' + path + '/runs', (r) => {
    requests.push(r.request());
    return r.fulfill({ status: 202, json: { run_id: runId, status_url: statusUrl } });
  });
  await page.route('**' + statusUrl, (r) => r.fulfill({ status: 404 }));
  await page.goto(archived ? '/reports?archived=true' : '/reports');
  return { requests, report, me, delivery };
}

async function launch(page: Page) {
  await button(page, 'Действия').click();
  await page.getByRole('menuitem', { name: manual }).click();
}

for (const active of [true, false]) {
  test('@R04 в редакторе нет рассылки и ссылки на просмотр, active=' + active, async ({ page }) => {
    await open(page, active);
    await page.getByRole('link', { name: 'Редактировать' }).click();
    for (const tab of ['Свойства', 'JSON', 'Схема', 'Макет']) {
      await button(page, tab).click();
      await expect(button(page, manual)).toHaveCount(0);
      await expect(page.getByRole('link', { name: 'Опубликованный отчёт' })).toHaveCount(0);
    }
  });
}

test('@R04 @F29 отмена сохраняет черновик, рассылка берёт сохранённую версию целиком', async ({
  page,
}) => {
  const { requests } = await open(page);
  await page.getByRole('link', { name: 'Редактировать' }).click();
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Черновик');
  await page.goBack();
  await launch(page);
  const dialog = page.getByRole('dialog');
  await expect(button(page, 'Отмена')).toBeFocused();
  for (const name of [
    'Продажи',
    'Версия 3',
    'north',
    'south',
    'Несохранённые',
    'Отдел',
    'Telegram',
    'Склад',
    'Email',
  ])
    await expect(dialog).toContainText(name);
  await button(page, 'Отмена').click();
  await expect(button(page, 'Действия')).toBeFocused();
  await launch(page);
  await button(page, 'Вернуться к сохранению').click();
  await expect(title).toHaveValue('Черновик');
  await page.goBack();
  expect(requests).toHaveLength(0);
  await launch(page);
  await button(page, confirm).dblclick();
  await expect(page).toHaveURL('/runs/' + runId);
  expect(requests).toHaveLength(1);
  const body = requests[0]!.postDataJSON();
  expect(body).not.toHaveProperty('destination');
  expect(body).not.toHaveProperty('export_nodes');
  expect(body).toMatchObject({
    mode: 'manual',
    confirm: true,
    delivery_version: 'v1',
    params: {},
  });
  expect(requests[0]!.postData()).toContain('"report_revision":9007199254740993');
  expect(requests[0]!.headers()['x-csrf-token']).toBe('csrf');
  await expect(page.locator('main')).toContainText(/недоступен|не найден/i);
  await page.goBack();
  await expect(page.getByRole('link', { name: /Продажи Sales/ })).toBeFocused();
  await page.getByRole('link', { name: 'Редактировать' }).click();
  await expect(title).toHaveValue('Черновик');
});

test('@R04 отзыв прав закрывает подтверждение и скрывает получателей', async ({ page }) => {
  const { me, requests } = await open(page);
  await launch(page);
  await expect(page.getByRole('dialog')).toContainText('Склад');
  me.role = 'viewer';
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByText('Нет доступных отчётов.')).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByText(/Склад/)).toHaveCount(0);
  expect(requests).toHaveLength(0);
});

test('@R04 @F29 личный тест выключенного отчёта выбирает выход и Telegram', async ({ page }) => {
  const { requests } = await open(page, false);
  await button(page, 'Действия').click();
  await expect(page.getByRole('menuitem', { name: 'Копировать' })).toBeVisible();
  await expect(page.getByRole('menuitem', { name: manual })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await page.getByRole('link', { name: 'Редактировать' }).click();
  await button(page, personal).click();
  await expect(page.getByRole('radio', { name: 'Файл' })).toBeChecked();
  await page.getByRole('radio', { name: 'Личный Telegram' }).check();
  await page.getByRole('dialog').getByRole('checkbox', { name: /south/ }).uncheck();
  await button(page, 'Запустить тест').click();
  await expect(page).toHaveURL('/runs/' + runId);
  expect(requests[0]!.postDataJSON()).not.toHaveProperty('delivery_version');
  expect(requests[0]!.postDataJSON()).toMatchObject({
    mode: 'test',
    destination: 'telegram',
    export_nodes: ['north'],
  });
});

test('@G08 @R04 @F29 HTML без получателей, ревизия изменилась перед подтверждением', async ({
  page,
}) => {
  const { report, requests } = await open(page, true, []);
  await launch(page);
  await expect(page.getByRole('dialog')).toContainText('Получателей нет');
  await expect(page.getByRole('dialog')).toContainText('HTML');
  report.revision = '9007199254740994';
  report.version = 4;
  await button(page, withoutDelivery).click();
  await expect(page.getByRole('dialog')).toContainText('изменился');
  await expect(button(page, withoutDelivery)).toBeDisabled();
  await button(page, 'Обновить данные').click();
  await expect(page.getByRole('dialog')).toContainText('Версия 4');
  await expect(button(page, withoutDelivery)).toBeEnabled();
  expect(requests).toHaveLength(0);
});

test('@R04 @F29 неизвестный получатель блокирует подтверждение', async ({ page }) => {
  const { requests, report } = await open(page, true, ['Неизвестный']);
  await launch(page);
  await expect(button(page, 'Обновить данные')).toBeVisible();
  await expect(button(page, confirm)).toBeDisabled();
  await expect(page.getByText('Получателей нет.', { exact: false })).toHaveCount(0);
  report.dsl.recipients = ['Склад'];
  report.revision = '4';
  await button(page, 'Обновить данные').click();
  await expect(page.getByRole('dialog')).toContainText('Склад');
  await expect(button(page, confirm)).toBeEnabled();
  expect(requests).toHaveLength(0);
});

test('@R04 @F29 архив и новый документ не допускают запуска сохранённой версии', async ({
  page,
}) => {
  await open(page, true, [], true);
  for (const url of [path + '/edit', '/reports/new']) {
    await page.goto(url);
    await expect(button(page, 'JSON')).toBeVisible();
    await expect(button(page, manual)).toHaveCount(0);
    await expect(button(page, personal)).toHaveCount(0);
    if (url !== '/reports/new') await expect(button(page, 'Тестовый запуск')).toHaveCount(0);
  }
});

for (const mode of ['manual', 'test']) {
  test(
    '@UX19.01 @R04 @F29 потеря ответа, повтор с прежним ключом и точным числом · ' + mode,
    async ({ page }) => {
      const { report, requests, delivery } = await open(page, mode === 'manual');
      report.dsl.uses_period = true;
      Object.assign(report.dsl, {
        parameters: [{ name: 'count', type: 'integer', title: 'Количество' }],
      });
      await page.route(
        '**/api/v1' + path + '/runs',
        (r) => {
          requests.push(r.request());
          return r.abort();
        },
        { times: 1 },
      );
      if (mode === 'manual') await launch(page);
      else {
        await page.getByRole('link', { name: 'Редактировать' }).click();
        await button(page, personal).click();
      }
      await page.getByRole('dialog').getByLabel('Период').selectOption('yesterday');
      await page.getByRole('dialog').getByLabel('Количество').fill('9007199254740995');
      await button(page, mode === 'manual' ? confirm : 'Запустить тест').click();
      await expect(button(page, 'Проверить исходный запрос')).toBeVisible();
      expect(requests).toHaveLength(1);
      delivery.delivery_version = 'v2';
      await button(page, 'Проверить исходный запрос').click();
      await expect(page).toHaveURL('/runs/' + runId);
      expect(requests).toHaveLength(2);
      const first = requests[0]!;
      expect(first.postDataJSON()).toMatchObject({
        mode,
        period: { preset: 'yesterday' },
        ...(mode === 'manual'
          ? { confirm: true, delivery_version: 'v1' }
          : { destination: 'file' }),
      });
      expect(first.postData()).toContain('"count":9007199254740995');
      expect(first.postData()).toBe(requests[1]!.postData());
      expect(first.headers()['idempotency-key']).toBeTruthy();
      expect(first.headers()['idempotency-key']).toBe(requests[1]!.headers()['idempotency-key']);
    },
  );
}
test('@R04 @F29 конфликт при приёме гасит согласие, завершение сессии закрывает диалог', async ({
  page,
}) => {
  const { requests } = await open(page, true, []);
  await page.route('**/api/v1' + path + '/runs', (r) => {
    requests.push(r.request());
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await launch(page);
  await button(page, withoutDelivery).click();
  await expect(page.getByRole('dialog')).toContainText('Отчёт изменился');
  await expect(button(page, withoutDelivery)).toBeDisabled();
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ status: 401 }));
  await page.evaluate(() => {
    const channel = new BroadcastChannel('prism-session');
    channel.postMessage('ended');
    channel.close();
  });
  await expect(button(page, 'Войти')).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(requests).toHaveLength(1);
});

test('@R04 @F29 ручной запуск без получателей требует HTML', async ({ page }) => {
  const { requests, report } = await open(page, true, []);
  for (const node of report.dsl.nodes) node.properties.formats = ['csv'];
  await launch(page);
  await expect(page.getByRole('dialog')).toContainText('Добавьте получателя или выход HTML');
  await expect(button(page, withoutDelivery)).toBeDisabled();
  expect(requests).toHaveLength(0);
});

for (const [error, message] of [
  ['report_archived', 'Отчёт в архиве.'],
  ['report_inactive', 'Отчёт выключен.'],
] as const) {
  test('@R04 @F29 очередь и смена доступности ' + error, async ({ page }) => {
    const { requests } = await open(page, true, []);
    await page.route('**/api/v1' + path + '/runs', (r) => {
      requests.push(r.request());
      return requests.length === 1
        ? r.fulfill({ status: 429, headers: { 'Retry-After': '2' }, json: { error: 'queue_full' } })
        : r.fulfill({ status: 409, json: { error } });
    });
    await launch(page);
    await button(page, withoutDelivery).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toContainText(/Очередь заполнена.*через 2 с/);
    await expect(button(page, withoutDelivery)).toBeDisabled();
    await expect(button(page, withoutDelivery)).toBeEnabled();
    expect(requests).toHaveLength(1);
    await button(page, withoutDelivery).click();
    await expect(dialog).toContainText(message);
    await expect(button(page, withoutDelivery)).toBeDisabled();
    expect(requests).toHaveLength(2);
  });
}

test('@R04 @F29 исправленное значение теряет серверную ошибку параметра', async ({ page }) => {
  const { report } = await open(page);
  Object.assign(report.dsl, { parameters: [{ name: 'region', type: 'string', title: 'Регион' }] });
  await page.route('**/api/v1' + path + '/runs', (r) =>
    r.fulfill({
      status: 422,
      json: {
        error: 'validation_failed',
        fields: [{ path: '/params/region', code: 'param_pattern', message: 'Введите две буквы' }],
      },
    }),
  );
  await launch(page);
  const field = page.getByRole('dialog').getByLabel('Регион');
  await field.fill('ABC');
  await button(page, confirm).click();
  await expect(field).toHaveAccessibleDescription(/Значение не соответствует шаблону/);
  await field.fill('AB');
  await expect(field).not.toHaveAccessibleDescription(/Значение не соответствует шаблону/);
});

test('@R04 @F29 проверка сессии во время POST сохраняет предупреждение о неизвестном результате', async ({
  page,
}) => {
  await page.clock.install();
  const { requests } = await open(page, true, []);
  let finish!: () => void;
  const gate = new Promise<void>((resolve) => {
    finish = resolve;
  });
  await page.route('**/api/v1' + path + '/runs', async (r) => {
    requests.push(r.request());
    await gate;
    await r.fulfill({ status: 202, json: { run_id: runId, status_url: statusUrl } });
  });
  await launch(page);
  await button(page, withoutDelivery).click();
  await expect.poll(() => requests.length).toBe(1);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByRole('dialog')).toHaveCount(0);
  finish();
  await page.clock.fastForward(360_000);
  await launch(page);
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('Результат предыдущей отправки неизвестен');
  await expect(dialog.getByRole('link', { name: 'Запуски' })).toHaveAttribute('href', '/runs');
  expect(requests).toHaveLength(1);
});

test('@R04 ошибка чтения настроек скрывает код, обновление той же ревизии сохраняет ввод', async ({
  page,
}) => {
  const { report, requests } = await open(page);
  report.dsl.uses_period = true;
  Object.assign(report.dsl, { parameters: [{ name: 'region', type: 'string', title: 'Регион' }] });
  const failRead = (times = 1) =>
    page.route(
      '**/api/v1' + path,
      (r) =>
        r.fulfill({
          status: 503,
          headers: { 'X-Request-ID': 'read-503' },
        }),
      { times },
    );
  await failRead();
  await launch(page);
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('alert')).toBeVisible();
  await expect(dialog).not.toContainText('read-503');
  await expect(button(page, confirm)).toBeDisabled();
  await button(page, 'Обновить данные').click();
  const period = dialog.getByLabel('Период');
  const region = dialog.getByLabel('Регион');
  await period.selectOption('yesterday');
  await region.fill('Север');
  await failRead(2);
  await button(page, confirm).click();
  await expect(dialog.getByRole('alert')).toBeVisible();
  await expect(dialog).not.toContainText('read-503');
  await button(page, 'Обновить данные').click();
  await expect(dialog.getByRole('alert')).toBeVisible();
  await expect(dialog).not.toContainText('read-503');
  await expect(region).toHaveCount(0);
  await button(page, 'Обновить данные').click();
  await expect(button(page, confirm)).toBeEnabled();
  await expect(period).toHaveValue('yesterday');
  await expect(region).toHaveValue('Север');
  expect(requests).toHaveLength(0);
});

for (const fresh of [true, false]) {
  test(
    '@R05 Тестовый запуск берёт применённый черновик · ' + (fresh ? 'новый' : 'выключенный'),
    async ({ page }) => {
      const { report, requests } = await open(page, false);
      const tests: Request[] = [];
      await page.route('**/api/v1/runs/test', (r) => {
        tests.push(r.request());
        return r.fulfill({ status: 422, json: { error: 'validation_failed' } });
      });
      const url = fresh ? '/reports/new' : path + '/edit';
      await page.goto(url);
      await button(page, 'JSON').click();
      const draft = {
        ...report.dsl,
        nodes: report.dsl.nodes.slice(0, 1),
        title: 'Новый заголовок',
        recipients: [],
        'x-ui': { n: 1 },
      };
      const text = JSON.stringify(draft).replace('"n":1', '"n":9007199254740995');
      const json = page.getByLabel('JSON отчёта');
      await json.fill('{');
      const launch = button(page, 'Тестовый запуск');
      await expect(launch).toBeDisabled({ timeout: 2000 });
      await json.fill(text);
      await expect(launch).toBeDisabled();
      await button(page, 'Применить').click();
      await launch.click();
      await expect(page.getByRole('dialog')).toContainText('Проверьте введённые данные.');
      expect(tests).toHaveLength(1);
      expect(tests[0]!.postData()).toContain('"dsl":' + text);
      const body = tests[0]!.postDataJSON();
      expect(body.mode).toBe('test');
      if (fresh) {
        expect(body).not.toHaveProperty('report_id');
        expect(body).not.toHaveProperty('report_revision');
      } else {
        expect(body.report_id).toBe(id);
        expect(tests[0]!.postData()).toContain('"report_revision":' + report.revision);
      }
      await page.keyboard.press('Escape');
      await expect(launch).toBeFocused();
      await expect(json).toHaveValue(
        JSON.stringify(draft, null, 2).replace('"n": 1', '"n": 9007199254740995'),
      );
      await expect(page).toHaveURL(url);
      expect(requests).toHaveLength(0);
    },
  );
}

test('@R05 Параметры, подмножество выходов и точный повтор после потери 202', async ({ page }) => {
  const { report } = await open(page, false);
  Object.assign(report.dsl, {
    uses_period: true,
    parameters: [{ name: 'count', type: 'integer', title: 'Количество', required: true }],
  });
  const tests: Request[] = [];
  await page.route('**/api/v1/runs/test', (r) => {
    tests.push(r.request());
    return tests.length === 1
      ? r.abort()
      : r.fulfill({ status: 202, json: { run_id: runId, status_url: statusUrl } });
  });
  await page.goto(path + '/edit');
  await button(page, 'Тестовый запуск').click();
  const dialog = page.getByRole('dialog');
  await expect(button(page, 'Запустить тест')).toBeDisabled();
  await dialog.getByLabel('Период').selectOption('yesterday');
  await dialog.getByLabel('Количество').fill('9007199254740995');
  await dialog.getByLabel('south').uncheck();
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(dialog.getByLabel('Количество')).toHaveValue('9007199254740995');
  await expect(dialog.getByLabel('Период')).toHaveValue('yesterday');
  await expect(dialog.getByLabel('south')).not.toBeChecked();
  expect(tests).toHaveLength(0);
  await button(page, 'Запустить тест').click();
  await expect(button(page, 'Проверить исходный запрос')).toBeVisible();
  expect(tests).toHaveLength(1);
  await button(page, 'Проверить исходный запрос').click();
  await expect(dialog).toContainText('Объект недоступен.');
  expect(tests).toHaveLength(2);
  expect(tests[1]!.headers()['idempotency-key']).toBe(tests[0]!.headers()['idempotency-key']);
  expect(tests[1]!.postData()).toBe(tests[0]!.postData());
  expect(tests[0]!.postData()).toContain('"count":9007199254740995');
  expect(tests[0]!.postDataJSON()).toMatchObject({
    export_nodes: ['north'],
    period: { preset: 'yesterday' },
  });
});

test('@C04 № 149, 142 семь файлов выбранного выхода Orders в тесте и журнале', async ({ page }) => {
  const { report } = await open(page, false);
  const formats = ['html', 'csv', 'text', 'xlsx', 'pdf', 'png'];
  report.dsl.name = 'Orders';
  for (const node of report.dsl.nodes) {
    node.properties = { title: node.id === 'north' ? 'Сводка' : 'Детали', formats };
  }
  const tests: Request[] = [];
  await page.route('**/api/v1/runs/test', (r) => {
    tests.push(r.request());
    return r.fulfill({ status: 202, json: { run_id: runId, status_url: statusUrl } });
  });
  const artifacts = ['.html', '.csv', '.txt', '.xlsx', '.pdf', '_p02.png', '_p01.png'].map(
    (suffix, index) => {
      const file = '00000000-0000-4000-8000-00000000001' + index;
      return {
        id: file,
        export_node: 'north',
        name: 'north-Orders' + suffix,
        format: formats[index] ?? 'png',
        size_bytes: 64,
        expires_at: new Date(Date.now() + 3600000),
        download_url: statusUrl + '/artifacts/' + file,
      };
    },
  );
  await page.route('**' + statusUrl, (r) =>
    r.fulfill({
      json: {
        id: runId,
        actor_id: 'editor',
        report_id: id,
        type: 'test',
        mode: 'test',
        state: 'succeeded',
        nodes: [
          {
            node_id: 'north',
            component: 'snk.report',
            state: 'succeeded',
            duration_ms: 20,
            artifacts: [{ name: 'Orders.html', size: 64 }],
          },
        ],
        deliveries: [],
        created_at: new Date(),
        artifacts,
      },
    }),
  );
  await page.route('**' + artifacts[0]!.download_url, (r) =>
    r.fulfill({ contentType: 'text/html', body: '<p>Сводка заказов</p>' }),
  );
  await page.goto(path + '/edit');
  await button(page, 'Тестовый запуск').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByLabel('Сводка · north · ' + formats.join(', '))).toBeChecked();
  await dialog.getByLabel('Детали · south · ' + formats.join(', ')).uncheck();
  await button(page, 'Запустить тест').click();
  await expect(
    dialog.frameLocator('iframe').frameLocator('iframe').getByText('Сводка заказов'),
  ).toBeVisible();
  expect(tests[0]!.postDataJSON().export_nodes).toEqual(['north']);

  async function checkFiles() {
    await expect(page.getByRole('button', { name: /^Скачать / })).toHaveCount(7);
    for (const file of artifacts) {
      const row = page.getByRole('listitem').filter({ hasText: file.name });
      await expect(row).toContainText('Выход north · ' + file.format.toUpperCase());
      if (file.format === 'png')
        await expect(row).toContainText('страница ' + (file.name.includes('p01') ? 1 : 2));
    }
  }
  await checkFiles();
  await dialog.getByRole('link', { name: 'Открыть запуск' }).click();
  await expect(page).toHaveURL('/runs/' + runId);
  await checkFiles();
  await expect(page.getByRole('region', { name: 'Выполнение узлов' })).toContainText(
    'north-Orders.html',
  );
  artifacts.length = 0;
  await button(page, 'Обновить').click();
  await expect(page.getByText('Нет доступных файлов.')).toBeVisible();
  await expect(page.getByRole('button', { name: /^Скачать/ })).toHaveCount(0);
  expect(tests).toHaveLength(1);
});

test('@C04 № 150 @R05 Выходы, скачивание, недоступный HTML и следующий тест из того же редактора', async ({
  page,
}) => {
  const { requests } = await open(page, false);
  let count = 0;
  let state = 'partial';
  const nextId = '00000000-0000-4000-8000-000000000003';
  await page.route('**/api/v1/runs/test', (r) => {
    const run_id = count++ === 0 ? runId : nextId;
    return r.fulfill({ status: 202, json: { run_id, status_url: '/api/v1/runs/' + run_id } });
  });
  const files = ['north', 'south'].map((node, i) => ({
    id: i ? id : runId,
    export_node: node,
    name: node + '-ReviewDraft.html',
    format: 'html',
    size_bytes: 55,
    expires_at: new Date(Date.now() + 3600000).toISOString(),
    download_url: statusUrl + '/artifacts/' + (i ? id : runId),
  }));
  const detail = {
    id: runId,
    actor_id: 'editor',
    report_id: id,
    type: 'test',
    mode: 'test',
    nodes: [
      {
        node_id: 'bad',
        state: 'failed',
        duration_ms: 3,
        component: 'snk.report',
        code: 'render_failed',
      },
    ],
    deliveries: [],
    created_at: new Date().toISOString(),
  };
  await page.route('**' + statusUrl, (r) =>
    r.fulfill({ json: { ...detail, state, artifacts: files } }),
  );
  await page.route('**/api/v1/runs/' + nextId, (r) =>
    r.fulfill({ json: { ...detail, id: nextId, state, artifacts: [] } }),
  );
  let missing = '';
  for (const file of files)
    await page.route('**' + file.download_url, (r) =>
      missing === file.export_node
        ? r.fulfill({ status: 410, json: { error: 'result_unavailable' } })
        : r.fulfill({
            contentType: 'text/html',
            headers: { 'Content-Disposition': 'attachment; filename=' + file.name },
            body: '<p>' + file.export_node + '</p>',
          }),
    );
  await page.goto(path + '/edit');
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Несохранённый');
  await button(page, 'Тестовый запуск').click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('south').uncheck();
  await dialog.getByLabel('north').uncheck();
  await expect(button(page, 'Запустить тест')).toBeDisabled();
  await dialog.getByLabel('north').check();
  await dialog.getByLabel('south').check();
  await button(page, 'Запустить тест').click();
  const frame = dialog.frameLocator('iframe').frameLocator('iframe');
  await expect(dialog).toContainText('Частично');
  await expect(dialog).toContainText('bad · Ошибка');
  await expect(frame.getByText('north')).toBeVisible();
  const output = dialog.getByRole('combobox', { name: 'Выход' });
  await output.selectOption(id);
  await expect(frame.getByText('south')).toBeVisible();
  for (const file of files) {
    const download = page.waitForEvent('download');
    await button(page, 'Скачать ' + file.name + ' · выход ' + file.export_node).click();
    expect((await download).suggestedFilename()).toBe(file.name);
  }
  expect(count).toBe(1);
  missing = 'north';
  await output.selectOption(runId);
  await expect(dialog).toContainText('Файл результата недоступен.');
  await expect(frame.getByText('south')).toBeVisible();
  await expect(button(page, 'Скачать north-ReviewDraft.html · выход north')).toHaveCount(0);
  await page.route(
    '**' + files[1]!.download_url,
    (route) => route.fulfill({ status: 409, json: { error: 'result_not_ready' } }),
    { times: 1 },
  );
  const refresh = page.waitForRequest('**' + statusUrl);
  await button(page, 'Скачать south-ReviewDraft.html · выход south').click();
  expect((await refresh).method()).toBe('GET');
  missing = 'south';
  await button(page, 'Скачать south-ReviewDraft.html · выход south').click();
  await expect(dialog.locator('iframe')).toHaveCount(0);
  await expect(button(page, 'Скачать south-ReviewDraft.html · выход south')).toHaveCount(0);
  expect(count).toBe(1);
  await button(page, 'К редактору').click();
  await expect(title).toHaveValue('Несохранённый');
  state = 'running';
  await button(page, 'Тестовый запуск').click();
  await button(page, 'Запустить тест').click();
  await expect(dialog).toContainText('Выполняется');
  const reread = page.waitForRequest('**/api/v1/runs/' + nextId, { timeout: 5000 });
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  expect((await reread).method()).toBe('GET');
  await expect(dialog).toContainText('Выполняется');
  await expect(dialog.locator('iframe')).toHaveCount(0);
  await expect(dialog.getByRole('button', { name: /Скачать/ })).toHaveCount(0);
  state = 'failed';
  await expect(dialog.getByRole('status')).toHaveText('Ошибка');
  expect(count).toBe(2);
  expect(requests).toHaveLength(0);
});

test('@R05 @UX19.01 После потери ключа проверка журнала предшествует новому намерению', async ({
  page,
}) => {
  await page.clock.install();
  const { report } = await open(page, false);
  report.dsl.nodes.pop();
  let requests = 0;
  await page.route('**/api/v1/runs/test', (route) => {
    requests++;
    return route.abort();
  });
  await page.goto(path + '/edit');
  await button(page, 'Тестовый запуск').click();
  await expect(button(page, 'Проверить исходный запрос')).toBeVisible();
  await page.clock.fastForward(86400000);
  await expect(button(page, 'Проверить исходный запрос')).toBeHidden();
  await expect(
    page.getByRole('dialog').getByRole('link', { name: 'Открыть журнал' }),
  ).toHaveAttribute('href', '/runs');
  await button(page, 'К редактору').click();
  await page.clock.fastForward(6 * 60 * 1000);
  await button(page, 'Тестовый запуск').click();
  await expect(page.getByRole('dialog')).toContainText('Сначала проверьте журнал');
  await expect(button(page, 'Запустить тест')).toBeEnabled();
  expect(requests).toBe(1);
});

test('@G08 нет подтверждения активности перед рассылкой', async ({ page }) => {
  const { report, requests } = await open(page);
  await launch(page);
  await expect(button(page, confirm)).toBeEnabled();
  Reflect.deleteProperty(report, 'active');
  await button(page, confirm).click();
  await expect(page.getByRole('dialog')).toContainText('Не удалось прочитать описание отчёта.');
  await expect(button(page, confirm)).toBeDisabled();
  expect(requests).toHaveLength(0);
});

test('@G08 отключение перед рассылкой', async ({ page }) => {
  const { report, requests } = await open(page);
  await launch(page);
  await expect(button(page, confirm)).toBeEnabled();
  report.active = report.dsl.active = false;
  await button(page, confirm).click();
  await expect(page.getByRole('dialog')).toContainText('Отчёт выключен.');
  await expect(button(page, confirm)).toBeDisabled();
  expect(requests).toHaveLength(0);
});

test('@B07 № 109 @G10 только запуск без DSL предупреждает о скрытом списке адресатов', async ({
  page,
}) => {
  const { requests } = await open(page);
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({
      json: {
        id,
        active: true,
        name: 'Sales',
        title: 'Продажи',
        revision: 4,
        uses_period: false,
        outputs: [{ node_id: 'out', title: 'Итоги', formats: ['pdf'] }],
        group_names: [],
        groups_partial: true,
        actions: { view: false, use: true, edit: false, manage: false },
      },
    }),
  );
  await page.route('**/api/v1' + path + '/delivery-version', (r) =>
    r.fulfill({
      json: {
        report_revision: 4,
        delivery_version: 'v1',
        hidden_disabled_crons: true,
        recipients: [
          { name: 'Отдел', type: 'tg', delivery_issue: { reason: 'unavailable' } },
          people[1],
        ],
      },
    }),
  );
  await launch(page);
  await expect(page.getByRole('dialog')).toContainText('даже при ручном запуске');
  await expect(page.getByRole('dialog')).toContainText('Есть выключенные расписания');
  await expect(page.getByRole('dialog')).not.toContainText('Отдел');
  await button(page, confirm).click();
  await expect.poll(() => requests.length).toBe(1);
  expect(requests[0]!.postDataJSON()).toMatchObject({
    mode: 'manual',
    confirm: true,
    delivery_version: 'v1',
    report_revision: 4,
  });
});

test('@G10 после запрета рассылки скрывает адресатов и перечитывает каталог', async ({ page }) => {
  const { requests } = await open(page);
  await launch(page);
  await expect(page.getByRole('dialog')).toContainText('Отдел');
  await page.route('**/api/v1/reports?*', (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({ status: 404, json: { error: 'not_found' } }),
  );
  await button(page, confirm).click();
  await expect(page.getByText('Объект недоступен.')).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(button(page, 'Действия')).toHaveCount(0);
  await expect(page.getByText('Sales')).toHaveCount(0);
  expect(requests).toHaveLength(0);
});

test('@G10 редактор без запуска не может тестировать сохранённый отчёт и черновик', async ({
  page,
}) => {
  const { report } = await open(page);
  report.actions = { ...report.actions, use: false, manage: false };
  await page.goto(path + '/edit');
  await expect(button(page, 'Проверить')).toBeVisible();
  await expect(button(page, 'Тест сохранённой версии')).toHaveCount(0);
  await expect(button(page, 'Тестовый запуск')).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Доступ', exact: true })).toHaveCount(0);
});

for (const empty of [false, true])
  test(
    '@B07 № 109 выключенное расписание и прежняя версия, пустой состав=' + empty,
    async ({ page }) => {
      const { report, requests } = await open(page, true, empty ? [] : undefined);
      const cron = 'Смена в 09:00';
      Object.assign(report.dsl, { crons: [cron] });
      let paused = false;
      await page.route('**/api/v1' + path + '/delivery-version', (r) =>
        r.fulfill({
          body: JSON.stringify({
            report_revision: report.revision,
            delivery_version: 'v1',
            disabled_crons: [cron],
            recipients: empty
              ? []
              : people.map((p) =>
                  paused && p.type === 'tg' ? { ...p, delivery_issue: { reason: 'bot_left' } } : p,
                ),
          }).replace(JSON.stringify(report.revision), report.revision),
        }),
      );
      await launch(page);
      const dialog = page.getByRole('dialog');
      await expect(dialog).toContainText(/Смена в 09:00.*не запустит отчёт автоматически/);
      if (!empty) {
        paused = true;
        await button(page, confirm).click();
        await expect(dialog).toContainText('Изменились');
        expect(requests).toHaveLength(0);
        await button(page, 'Обновить данные').click();
        await expect(dialog).toContainText(/Отдел.*даже при ручном запуске/);
        await expect(dialog).toContainText('Склад');
      }
      await button(page, empty ? withoutDelivery : confirm).click();
      await expect.poll(() => requests.length).toBe(1);
      expect(Object.keys(requests[0]!.postDataJSON()).sort()).toEqual([
        'confirm',
        'delivery_version',
        'mode',
        'params',
        'report_revision',
      ]);
    },
  );

test('@B07 № 109 отзыв просмотра чата скрывает прежнюю причину и ссылку до обновления', async ({
  page,
}) => {
  const { report, requests } = await open(page);
  let visible = true;
  await page.route('**/api/v1' + path + '/delivery-version', (r) =>
    r.fulfill({
      json: {
        report_revision: report.revision,
        delivery_version: 'v1',
        recipients: people.map((p) =>
          p.type === 'tg'
            ? {
                ...p,
                delivery_issue: visible
                  ? { reason: 'bot_left', chat_id: id }
                  : { reason: 'unavailable' },
              }
            : p,
        ),
      },
    }),
  );
  await launch(page);
  const chat = page.getByRole('link', { name: 'Открыть чат' });
  await expect(chat).toBeVisible();
  visible = false;
  await button(page, confirm).click();
  await expect(page.getByRole('dialog')).toContainText('Изменились условия доставки');
  await expect(chat).toHaveCount(0);
  await expect(page.getByRole('dialog')).not.toContainText('Бот вышел');
  expect(requests).toHaveLength(0);
});

for (const empty of [false, true])
  test('@C09 новое согласие после смены назначения, пустой состав=' + empty, async ({ page }) => {
    const { report, requests, delivery } = await open(page, true, empty ? [] : undefined);
    await launch(page);
    const dialog = page.getByRole('dialog');
    const submit = button(page, empty ? withoutDelivery : confirm);
    if (empty) await expect(dialog).toContainText('истории отчёта');
    await page.route(
      '**/api/v1' + path + '/runs',
      (r) => {
        requests.push(r.request());
        delivery.delivery_version = 'v2';
        if (empty) report.dsl.recipients.push('Отдел');
        return r.fulfill({ status: 409, json: { error: 'delivery_changed' } });
      },
      { times: 1 },
    );
    await submit.click();
    await expect(dialog).toContainText('Изменились условия доставки');
    await expect(submit).toBeDisabled();
    await button(page, 'Обновить данные').click();
    await expect(dialog).toContainText('Отдел');
    await expect(dialog).not.toContainText('Получателей нет');
    expect(requests).toHaveLength(1);
    await button(page, confirm).click();
    await expect(page).toHaveURL('/runs/' + runId);
    expect(requests.map((r) => r.postDataJSON().delivery_version)).toEqual(['v1', 'v2']);
    expect(requests[0]!.headers()['idempotency-key']).not.toBe(
      requests[1]!.headers()['idempotency-key'],
    );
  });

test('@C09 все получатели стали недоступны, HTML нет', async ({ page }) => {
  const { report, requests } = await open(page);
  for (const node of report.dsl.nodes) node.properties.formats = ['csv'];
  await launch(page);
  await page.route(
    '**/api/v1' + path + '/runs',
    (r) => {
      requests.push(r.request());
      return r.fulfill({ status: 409, json: { error: 'delivery_unavailable' } });
    },
    { times: 1 },
  );
  await button(page, confirm).click();
  await expect(page.getByRole('dialog')).toContainText('Все получатели недоступны');
  await expect(button(page, confirm)).toBeDisabled();
  await page.route(
    '**/api/v1' + path + '/delivery-version',
    (r) =>
      r.fulfill({
        json: {
          report_revision: report.revision,
          delivery_version: 'v1',
          recipients: people.map((p) => ({ ...p, delivery_issue: { reason: 'unavailable' } })),
        },
      }),
    { times: 1 },
  );
  await button(page, 'Обновить данные').click();
  await expect(page.getByRole('dialog')).toContainText('Нет выхода HTML');
  await expect(button(page, confirm)).toBeDisabled();
  await button(page, 'Обновить данные').click();
  await expect(button(page, confirm)).toBeEnabled();
  expect(requests).toHaveLength(1);
});
