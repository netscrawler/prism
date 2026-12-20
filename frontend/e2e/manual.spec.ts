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
const personal = 'Тестовый запуск';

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
  const report = { id, dsl, version: 3, revision: '9007199254740993', archived };
  await contracts(page);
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
        telegram_linked: true,
        csrf_token: 'csrf',
        report_timezone: 'Europe/Moscow',
      },
    }),
  );
  await page.route('**/api/v1/recipients?*', (r) =>
    r.fulfill({ json: { items: people, total: 2 } }),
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
  await page.goto(path + '/edit');
  await expect(button(page, 'JSON')).toBeVisible();
  return { requests, report };
}

test('@F29 отмена сохраняет черновик, рассылка берёт сохранённую версию целиком', async ({
  page,
}) => {
  const { requests } = await open(page);
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Черновик');
  await expect(button(page, manual)).toBeVisible();
  await button(page, manual).click();
  const dialog = page.getByRole('dialog');
  await expect(button(page, 'Отмена')).toBeFocused();
  for (const name of [
    'Продажи',
    'Версия 3',
    'Несохранённые',
    'Отдел',
    'Telegram',
    'Склад',
    'Email',
  ])
    await expect(dialog).toContainText(name);
  await button(page, 'Отмена').click();
  await expect(title).toHaveValue('Черновик');
  await expect(button(page, manual)).toBeFocused();
  expect(requests).toHaveLength(0);
  await button(page, manual).click();
  await button(page, confirm).dblclick();
  await expect(page).toHaveURL('/runs/' + runId);
  expect(requests).toHaveLength(1);
  const body = requests[0]!.postDataJSON();
  expect(body).not.toHaveProperty('destination');
  expect(body).not.toHaveProperty('export_nodes');
  expect(body).toMatchObject({
    mode: 'manual',
    confirm: true,
    params: {},
  });
  expect(requests[0]!.postData()).toContain('"report_revision":9007199254740993');
  expect(requests[0]!.headers()['x-csrf-token']).toBe('csrf');
});

test('@F29 личный тест выключенного отчёта выбирает выход и Telegram', async ({ page }) => {
  const { requests } = await open(page, false);
  await expect(button(page, manual)).toBeDisabled();
  await button(page, personal).click();
  await expect(page.getByRole('radio', { name: 'Файл' })).toBeChecked();
  await page.getByRole('radio', { name: 'Личный Telegram' }).check();
  await page.getByRole('dialog').getByRole('checkbox', { name: /south/ }).uncheck();
  await button(page, 'Запустить тест').click();
  await expect(page).toHaveURL('/runs/' + runId);
  expect(requests[0]!.postDataJSON()).toMatchObject({
    mode: 'test',
    destination: 'telegram',
    export_nodes: ['north'],
  });
});

test('@F29 HTML без получателей, ревизия изменилась перед подтверждением', async ({ page }) => {
  const { report, requests } = await open(page, true, []);
  await button(page, manual).click();
  await expect(page.getByRole('dialog')).toContainText('Получателей нет');
  await expect(page.getByRole('dialog')).toContainText('HTML');
  report.revision = '2';
  await button(page, confirm).click();
  await expect(page.getByRole('dialog')).toContainText('изменился');
  await expect(button(page, confirm)).toBeDisabled();
  expect(requests).toHaveLength(0);
});

test('@F29 неизвестный получатель блокирует подтверждение', async ({ page }) => {
  await open(page, true, ['Неизвестный']);
  await button(page, manual).click();
  await expect(button(page, 'Обновить данные')).toBeVisible();
  await expect(button(page, confirm)).toBeDisabled();
});

test('@F29 архив и новый документ не запускаются', async ({ page }) => {
  await open(page, true, [], true);
  for (const url of [path + '/edit', '/reports/new']) {
    await page.goto(url);
    await expect(button(page, 'JSON')).toBeVisible();
    await expect(button(page, manual)).toHaveCount(0);
    await expect(button(page, personal)).toHaveCount(0);
  }
});

test('@F29 потеря ответа, повтор исходного файла с прежним ключом и точным числом', async ({
  page,
}) => {
  const { report, requests } = await open(page, false);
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
  await button(page, personal).click();
  await page.getByRole('dialog').getByLabel('Количество').fill('9007199254740995');
  await button(page, 'Запустить тест').click();
  await button(page, 'Повторить исходный запрос').click();
  await expect(page).toHaveURL('/runs/' + runId);
  expect(requests).toHaveLength(2);
  const first = requests[0]!;
  expect(first.postDataJSON()).toMatchObject({ mode: 'test', destination: 'file' });
  expect(first.postData()).toContain('"count":9007199254740995');
  expect(first.postData()).toBe(requests[1]!.postData());
  expect(first.headers()['idempotency-key']).toBeTruthy();
  expect(first.headers()['idempotency-key']).toBe(requests[1]!.headers()['idempotency-key']);
});

test('@F29 конфликт при приёме гасит согласие, завершение сессии закрывает диалог', async ({
  page,
}) => {
  const { requests } = await open(page, true, []);
  await page.route('**/api/v1' + path + '/runs', (r) => {
    requests.push(r.request());
    return r.fulfill({ status: 409, json: { error: 'version_conflict' } });
  });
  await button(page, manual).click();
  await button(page, confirm).click();
  await expect(page.getByRole('dialog')).toContainText('Отчёт изменился');
  await expect(button(page, confirm)).toBeDisabled();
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

test('@F29 ручной запуск без получателей требует HTML', async ({ page }) => {
  const { requests, report } = await open(page, true, []);
  for (const node of report.dsl.nodes) node.properties.formats = ['csv'];
  await button(page, manual).click();
  await expect(page.getByRole('dialog')).toContainText('Добавьте получателя или выход HTML');
  await expect(button(page, confirm)).toBeDisabled();
  expect(requests).toHaveLength(0);
});

for (const [error, message] of [
  ['report_archived', 'Отчёт в архиве.'],
  ['report_inactive', 'Отчёт выключен.'],
] as const) {
  test('@F29 очередь и смена доступности ' + error, async ({ page }) => {
    const { requests } = await open(page, true, []);
    await page.route('**/api/v1' + path + '/runs', (r) => {
      requests.push(r.request());
      return requests.length === 1
        ? r.fulfill({ status: 429, headers: { 'Retry-After': '2' }, json: { error: 'queue_full' } })
        : r.fulfill({ status: 409, json: { error } });
    });
    await button(page, manual).click();
    await button(page, confirm).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toContainText(/Очередь заполнена.*через 2 с/);
    await expect(button(page, confirm)).toBeDisabled();
    await expect(button(page, confirm)).toBeEnabled();
    expect(requests).toHaveLength(1);
    await button(page, confirm).click();
    await expect(dialog).toContainText(message);
    await expect(button(page, confirm)).toBeDisabled();
    expect(requests).toHaveLength(2);
  });
}

test('@F29 исправленное значение теряет серверную ошибку параметра', async ({ page }) => {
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
  await button(page, manual).click();
  const field = page.getByRole('dialog').getByLabel('Регион');
  await field.fill('ABC');
  await button(page, confirm).click();
  await expect(field).toHaveAccessibleDescription(/Введите две буквы/);
  await field.fill('AB');
  await expect(field).not.toHaveAccessibleDescription(/Введите две буквы/);
});

test('@F29 проверка сессии во время POST сохраняет предупреждение о неизвестном результате', async ({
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
  await button(page, manual).click();
  await button(page, confirm).click();
  await expect.poll(() => requests.length).toBe(1);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(page.getByRole('dialog')).toHaveCount(0);
  finish();
  await page.clock.fastForward(360_000);
  await button(page, manual).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('Результат предыдущей отправки неизвестен');
  await expect(dialog.getByRole('link', { name: 'Запуски' })).toHaveAttribute('href', '/runs');
  expect(requests).toHaveLength(1);
});
