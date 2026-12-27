import { readFile } from 'node:fs/promises';
import { expect, test, type Page } from '@playwright/test';
import { button } from './graph-fixture';

async function login(page: Page, role: 'editor' | 'viewer') {
  const response = await page.request.post('/api/v1/auth/login', {
    headers: { Origin: process.env.PRISM_E2E_URL! },
    data: { login: 'sla_' + role, password: process.env.PRISM_SLA_PASSWORD },
  });
  expect(response.status()).toBe(200);
}

async function apply(page: Page, dsl: object) {
  await button(page, 'JSON').click();
  await page.getByLabel('JSON отчёта').fill(JSON.stringify(dsl));
  await button(page, 'Применить').click();
}

async function save(page: Page) {
  await button(page, 'Сохранить').click();
  await button(page, 'Сохранить версию').click();
  await expect(page.getByText('Без изменений')).toBeVisible({ timeout: 20000 });
}

async function runFile(page: Page, expected: string) {
  const path = page.url();
  const accepted = page.waitForResponse('**/api/v1/runs/test');
  await button(page, 'Тестовый запуск').click();
  if (expected === 'Частично') await button(page, 'Запустить тест').click();
  const response = await accepted;
  expect(response.status()).toBe(202);
  const { run_id } = await response.json();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('status').first()).toHaveText(expected, { timeout: 30000 });
  await expect(page).toHaveURL(path);
  if (expected !== 'Ошибка') {
    const result = dialog.frameLocator('iframe').frameLocator('iframe');
    await expect(result.getByRole('cell', { name: '50,00', exact: true })).toBeVisible();
    await expect(result.locator('[data-chart-canvas] :is(canvas, svg)').first()).toBeVisible();
    await button(page, 'Скачать').click();
  }
  return run_id;
}

test('@F43 Контроль SLA от предпросмотра источника до истории запуска', async ({
  page,
  browser,
}) => {
  test.skip(
    !process.env.PRISM_SLA_PASSWORD || !process.env.PRISM_E2E_URL,
    'Требуется отдельный стенд SLA',
  );
  test.setTimeout(180000);
  page.setDefaultTimeout(15000);
  expect(new URL(process.env.PRISM_E2E_URL!).hostname).toBe('127.0.0.1');
  await login(page, 'editor');
  await page.goto('/reports/new');
  const tickets = {
    id: 'tickets',
    component: 'src.postgres',
    connection: 'sla_pg',
    output: 'requests',
    properties: {
      query: "SELECT * FROM (VALUES ('support',10),('support',30)) AS t(queue,minutes)",
    },
  };
  const report = {
    schema_version: 2,
    name: 'sla_' + Date.now(),
    title: 'Контроль SLA',
    evaluation: 'true',
    active: false,
    uses_period: false,
    nodes: [tickets],
  };
  await apply(page, report);
  await button(page, 'Схема').click();
  await button(page, 'Предпросмотр узла').click();
  await expect(page.getByRole('cell', { name: '30', exact: true })).toBeVisible({ timeout: 15000 });
  const nodes = [
    tickets,
    {
      id: 'limits',
      component: 'src.postgres',
      connection: 'sla_pg',
      output: 'targets',
      properties: { query: "SELECT 'support' AS queue, 20 AS target" },
    },
    {
      id: 'ratio',
      component: 'xf.sql',
      inputs: ['tickets', 'limits'],
      output: 'results',
      properties: {
        sql: 'SELECT queue, avg(CASE WHEN minutes<=target THEN 100 ELSE 0 END) AS sla FROM requests JOIN targets USING(queue) GROUP BY queue',
      },
    },
    {
      id: 'result',
      component: 'snk.report',
      inputs: ['ratio'],
      properties: {
        title: 'Контроль SLA',
        file_name: 'sla',
        formats: ['html', 'pdf', 'csv'],
        layout: {
          page: { orientation: 'portrait' },
          rows: [
            {
              blocks: [
                { id: 'table', type: 'table', table: 'results', w: 4 },
                {
                  id: 'plot',
                  type: 'chart',
                  kind: 'bar',
                  table: 'results',
                  x: 'queue',
                  series: [{ field: 'sla', title: 'SLA' }],
                  w: 4,
                },
                {
                  id: 'value',
                  type: 'metric',
                  table: 'results',
                  field: 'sla',
                  label: 'SLA, %',
                  w: 4,
                },
              ],
            },
          ],
        },
      },
    },
  ];
  await apply(page, { ...report, nodes });
  const draftRun = await runFile(page, 'Успешно');
  for (const format of ['HTML', 'PDF', 'CSV']) {
    const file = page.getByRole('listitem').filter({ hasText: format });
    const download = page.waitForEvent('download');
    const fileRequest = page.waitForRequest('**/api/v1/runs/' + draftRun + '/artifacts/*');
    await file.getByRole('button', { name: /Скачать/ }).click();
    expect((await fileRequest).method()).toBe('GET');
    const downloaded = await download;
    const data = await readFile(await downloaded.path());
    if (format === 'HTML') expect(data.toString()).toContain('>50,00</td>');
    if (format === 'PDF') expect(data.subarray(0, 5).toString()).toBe('%PDF-');
    if (format === 'CSV') expect(data.toString().trim()).toBe('queue;sla\nsupport;50,00');
  }
  await button(page, 'К редактору').click();
  await save(page);
  await expect(page).toHaveURL(/\/reports\/.+\/edit$/);
  const path = new URL(page.url()).pathname.replace('/edit', '');
  await page.goto(path + '/access');
  await page.getByLabel('sla_trial').check();
  await page.getByLabel('Выбранные группы · Просматривать').check();
  await button(page, 'Сохранить доступ').click();
  await expect(page.getByText('Доступ сохранён.')).toBeVisible({ timeout: 20000 });
  await page.goto(path + '/edit');
  await page.getByLabel('Активен', { exact: true }).check();
  await save(page);
  // На изолированном стенде нет каналов, ручной запуск публикует только HTML в историю.
  const recipients = await page.request.get('/api/v1/recipients');
  expect(await recipients.json()).toMatchObject({ total: 0, items: [] });
  const saved = await page.request.get('/api/v1' + path);
  const { dsl, revision, access } = await saved.json();
  const { items } = await (await page.request.get('/api/v1/groups')).json();
  const group = items.find((item: { name: string }) => item.name === 'sla_trial');
  expect(access).toEqual({ all: false, groups: [group.id] });
  expect(dsl.active).toBe(true);
  expect(dsl.name).toBe(report.name);
  expect(dsl.recipients ?? []).toEqual([]);
  expect(dsl.crons ?? []).toEqual([]);
  await page.goto('/reports');
  await page.getByLabel('Поиск').fill(report.name);
  await page
    .getByRole('row')
    .filter({ hasText: report.name })
    .getByRole('button', { name: 'Действия' })
    .click();
  await page.getByRole('menuitem', { name: 'Запустить с рассылкой' }).click();
  await expect(page.getByRole('dialog')).toContainText(
    'Получателей нет. Внешней доставки не будет.',
  );
  await page.route(
    '**/api/v1' + path + '/runs',
    async (route) => {
      const body = route.request().postDataJSON();
      if (
        body.mode !== 'manual' ||
        !body.delivery_version ||
        !body.confirm ||
        body.report_revision !== revision
      )
        return route.abort();
      await route.continue();
    },
    { times: 1 },
  );
  await button(page, 'Запустить без отправки').click();
  await expect(page.locator('header [role="status"]')).toHaveText('Успешно', { timeout: 30000 });
  const run = page.url();
  const runID = new URL(run).pathname.split('/').pop();
  const viewer = await browser.newPage({ baseURL: process.env.PRISM_E2E_URL });
  try {
    await login(viewer, 'viewer');
    await viewer.goto(path + '/dashboards/result/versions/' + runID);
    const result = viewer.frameLocator('iframe');
    await expect(result.getByRole('cell', { name: 'support', exact: true })).toBeVisible({
      timeout: 20000,
    });
    await expect(result.getByRole('cell', { name: '50,00', exact: true })).toBeVisible();
    await expect(result.locator('.metric-value')).toHaveText('50,00');
    await expect(result.locator('[data-chart-canvas] :is(canvas, svg)').first()).toBeVisible();
  } finally {
    await viewer.close();
  }
  await page.goto(path + '/edit');
  await page.getByLabel('Заголовок', { exact: true }).fill('Новая редакция SLA');
  await save(page);
  const current = await page.request.get('/api/v1' + path);
  expect((await current.json()).dsl.title).toBe('Новая редакция SLA');
  await page.goto(run);
  await page.getByRole('button', { name: /tickets/ }).click();
  await button(page, 'Открыть узел').click();
  await expect(page).toHaveURL(path + '/versions/2?node_id=tickets');
  await expect(button(page, 'Узел tickets, src.postgres')).toHaveAttribute('aria-pressed', 'true');
  await button(page, 'JSON').click();
  expect(JSON.parse(await page.locator('pre').innerText()).title).toBe(report.title);
  const broken = {
    id: 'bad',
    component: 'snk.report',
    inputs: ['ratio'],
    properties: {
      title: 'Ошибка колонки',
      formats: ['html'],
      layout: {
        page: { orientation: 'portrait' },
        rows: [
          {
            blocks: [
              {
                id: 'wrong',
                type: 'metric',
                table: 'results',
                field: 'absent',
                label: 'SLA',
                w: 12,
              },
            ],
          },
        ],
      },
    },
  };
  await page.goto(path + '/edit');
  await apply(page, { ...report, nodes: [...nodes, broken] });
  await runFile(page, 'Частично');
  await expect(
    page.getByRole('dialog').getByRole('alert').filter({ hasText: 'bad' }),
  ).toContainText('Ошибка');
  await expect(page.getByRole('listitem').filter({ hasText: 'CSV' })).toBeVisible();
  await button(page, 'К редактору').click();
  await apply(page, {
    ...report,
    nodes: [{ ...tickets, properties: { query: 'SELECT 1 / 0 AS bad' } }, ...nodes.slice(1)],
  });
  await runFile(page, 'Ошибка');
  await expect(
    page.getByRole('dialog').getByRole('alert').filter({ hasText: 'tickets' }),
  ).toContainText('Ошибка');
});
