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
  const row = {
    id,
    name: dsl.name,
    title: dsl.title,
    active,
    archived,
    all: true,
    groups: [],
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
    csrf_token: 'csrf',
    report_timezone: 'Europe/Moscow',
  };
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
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
  await page.goto(archived ? '/reports?archived=true' : '/reports');
  return { requests, report, me };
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
    params: {},
  });
  expect(requests[0]!.postData()).toContain('"report_revision":9007199254740993');
  expect(requests[0]!.headers()['x-csrf-token']).toBe('csrf');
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
  expect(requests[0]!.postDataJSON()).toMatchObject({
    mode: 'test',
    destination: 'telegram',
    export_nodes: ['north'],
  });
});

test('@R04 @F29 HTML без получателей, ревизия изменилась перед подтверждением', async ({
  page,
}) => {
  const { report, requests } = await open(page, true, []);
  await launch(page);
  await expect(page.getByRole('dialog')).toContainText('Получателей нет');
  await expect(page.getByRole('dialog')).toContainText('HTML');
  report.revision = '9007199254740994';
  report.version = 4;
  await button(page, confirm).click();
  await expect(page.getByRole('dialog')).toContainText('изменился');
  await expect(button(page, confirm)).toBeDisabled();
  await button(page, 'Обновить данные').click();
  await expect(page.getByRole('dialog')).toContainText('Версия 4');
  await expect(button(page, confirm)).toBeEnabled();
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

test('@R04 @F29 архив и новый документ не запускаются', async ({ page }) => {
  await open(page, true, [], true);
  for (const url of [path + '/edit', '/reports/new']) {
    await page.goto(url);
    await expect(button(page, 'JSON')).toBeVisible();
    await expect(button(page, manual)).toHaveCount(0);
    await expect(button(page, personal)).toHaveCount(0);
  }
});

for (const mode of ['manual', 'test']) {
  test(
    '@R04 @F29 потеря ответа, повтор с прежним ключом и точным числом · ' + mode,
    async ({ page }) => {
      const { report, requests } = await open(page, mode === 'manual');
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
      await expect(button(page, 'Повторить исходный запрос')).toBeVisible();
      expect(requests).toHaveLength(1);
      await button(page, 'Повторить исходный запрос').click();
      await expect(page).toHaveURL('/runs/' + runId);
      expect(requests).toHaveLength(2);
      const first = requests[0]!;
      expect(first.postDataJSON()).toMatchObject({
        mode,
        period: { preset: 'yesterday' },
        ...(mode === 'manual' ? { confirm: true } : { destination: 'file' }),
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

test('@R04 @F29 ручной запуск без получателей требует HTML', async ({ page }) => {
  const { requests, report } = await open(page, true, []);
  for (const node of report.dsl.nodes) node.properties.formats = ['csv'];
  await launch(page);
  await expect(page.getByRole('dialog')).toContainText('Добавьте получателя или выход HTML');
  await expect(button(page, confirm)).toBeDisabled();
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
  await expect(field).toHaveAccessibleDescription(/Введите две буквы/);
  await field.fill('AB');
  await expect(field).not.toHaveAccessibleDescription(/Введите две буквы/);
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
  await button(page, confirm).click();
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

test('@R04 ошибка чтения настроек показывает код, обновление той же ревизии сохраняет ввод', async ({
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
  await expect(dialog).toContainText('read-503');
  await expect(button(page, confirm)).toBeDisabled();
  await button(page, 'Обновить данные').click();
  const period = dialog.getByLabel('Период');
  const region = dialog.getByLabel('Регион');
  await period.selectOption('yesterday');
  await region.fill('Север');
  await failRead(2);
  await button(page, confirm).click();
  await expect(dialog).toContainText('read-503');
  await button(page, 'Обновить данные').click();
  await expect(dialog).toContainText('read-503');
  await expect(region).toHaveCount(0);
  await button(page, 'Обновить данные').click();
  await expect(button(page, confirm)).toBeEnabled();
  await expect(period).toHaveValue('yesterday');
  await expect(region).toHaveValue('Север');
  expect(requests).toHaveLength(0);
});
