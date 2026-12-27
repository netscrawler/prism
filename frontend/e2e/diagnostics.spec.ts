import { ownerRights } from './report-rights';
import { expect, test, type Page } from '@playwright/test';
import { contracts } from './contracts';
import { button } from './graph-fixture';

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
const start = '2026-12-01T10:01:00Z';
const common = {
  id: '00000000-0000-4000-8000-000000000001',
  report_id: '42',
  report_title: 'Динамика продаж',
  created_at: start,
  started_at: start,
  finished_at: '2026-12-01T10:01:02Z',
  period: null,
  mode: 'file',
  state: 'partial',
  skip_reason: null,
  error: null,
  artifacts: [],
};
const path = '/runs/' + common.id;
const report = '**/api/v1/reports/42';
const deleted = '00000000-0000-4000-8000-000000000009';
const source = {
  node_id: 'north',
  component: 'src.http',
  state: 'succeeded',
  started_at: start,
  duration_ms: 800,
  tables: [{ name: 'orders', rows: 42 }],
};
const full = {
  ...common,
  type: 'web',
  document_source: 'version',
  actor_id: me.id,
  report_revision: 3,
  report_version: 1,
  scheduled_at: null,
  deadline_at: null,
  nodes: [
    source,
    {
      node_id: 'south',
      component: 'qa.assert',
      state: 'warned',
      started_at: '2026-12-01T10:01:00.400Z',
      duration_ms: 600,
      code: 'assertion_failed',
      message: 'Проверка <b>итогов</b>',
    },
    {
      node_id: 'empty',
      component: 'xf.sql',
      state: 'skipped',
      duration_ms: 0,
      code: 'no_artifacts',
      message: 'Нет готовых файлов',
    },
    {
      node_id: 'export',
      component: 'snk.report',
      state: 'failed',
      started_at: start,
      duration_ms: 0,
      artifacts: [{ name: 'sales.csv', size: 123 }],
    },
    { node_id: 'unused', component: 'xf.sql', state: 'pruned', duration_ms: 0 },
    { node_id: 'last', component: 'xf.lua', state: 'cancelled', duration_ms: 0 },
  ],
  deliveries: ['unknown', 'pending', 'sent', 'failed'].map((state, i) => ({
    id: '00000000-0000-4000-8000-00000000001' + i,
    state,
    target:
      i === 0
        ? { channel: 'tg', chat_id: '-12345', thread_id: 789 }
        : { channel: 'email', addresses: ['sales@example.org'] },
    artifact_ids: [deleted],
    created_at: start,
    updated_at: common.finished_at,
    error_code:
      state === 'unknown' ? 'delivery_unknown' : state === 'failed' ? 'delivery_failed' : null,
  })),
};
const node = (page: Page, name: string) => page.getByRole('button', { name: new RegExp(name) });

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  await page.route('**/api/v1' + path, (r) => r.fulfill({ json: full }));
  page.on('request', (r) => {
    if (new URL(r.url()).pathname.startsWith('/api/')) expect(r.method()).toBe('GET');
  });
});

test('@F31 общая ось, результаты и выбор с клавиатуры', async ({ page }) => {
  await page.goto(path);
  const bar = (name: string) => node(page, name).locator('[style*="width"]');
  await expect(bar('north')).toBeVisible();
  const a = (await bar('north').boundingBox())!;
  const b = (await bar('south').boundingBox())!;
  expect(Math.abs(b.x - a.x - a.width / 2)).toBeLessThan(2);
  expect(Math.abs(b.width - a.width * 0.75)).toBeLessThan(2);
  await expect(bar('empty')).toHaveCount(0);
  await bar('south').click();
  const main = page.locator('main');
  await expect(main).toContainText('Условие не выполнено. Выполнение продолжено.');
  await expect(main).not.toContainText('Проверка <b>итогов</b>');
  await expect(main).toContainText('assertion_failed');
  await button(page, 'Таблица').click();
  await expect(main).toContainText(/01\.12\.2026.*:00,400 GMT/);
  await expect(node(page, 'south')).toHaveAttribute('aria-pressed', 'true');
  for (const [name, state] of Object.entries({
    north: 'Выполнен',
    south: 'Предупреждение',
    empty: 'Пропущен',
    export: 'Ошибка',
    unused: 'Исключён',
    last: 'Отменён',
  })) {
    await expect(page.getByRole('row').filter({ has: node(page, name) })).toContainText(state);
  }
  await node(page, 'export').press('Enter');
  for (const text of ['sales.csv', '123 Б', '0 мс']) await expect(main).toContainText(text);
  await node(page, 'empty').press('Enter');
  await expect(main).toContainText('Нет готовых файлов');
  await node(page, 'north').press('Enter');
  await expect(main).toContainText('orders');
  await expect(main).toContainText('42');
  await button(page, 'Шкала').click();
  await expect(node(page, 'north')).toHaveAttribute('aria-pressed', 'true');
});

test('@F31 исходы доставки, удалённый файл и понижение роли', async ({ page }) => {
  await page.goto(path);
  const main = page.locator('main');
  for (const text of [
    'Исход неизвестен',
    'В ожидании',
    'Отправлено',
    'Ошибка',
    '-12345',
    '789',
    'sales@example.org',
    deleted,
    'delivery_failed',
    'delivery_unknown',
    /повторн/i,
  ])
    await expect(main).toContainText(text);
  await expect(page.getByRole('button', { name: /повтор|скачать/i })).toHaveCount(0);
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'viewer' } }));
  await page.route('**/api/v1' + path, (r) => r.fulfill({ json: common }));
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(main).not.toContainText('sales@example.org');
  await expect(main).toContainText(common.report_title);
  await expect(main).not.toContainText(/north|sales@example.org|Открыть узел/);
});

test('@F31 очистка без узлов, отчёта и доставок', async ({ page }) => {
  const obligation = '00000000-0000-4000-8000-000000000088';
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({
      json: {
        ...full,
        mode: 'cleanup',
        type: 'cleanup',
        report_id: null,
        report_title: null,
        report_version: null,
        report_revision: null,
        nodes: [],
        deliveries: [],
        cleanup_obligation_id: obligation,
      },
    }),
  );
  await page.goto(path);
  await expect(page.locator('main')).toContainText(obligation);
  await expect(page.locator('main')).not.toContainText(
    /Открыть узел|Текущая схема|north|sales@example.org/,
  );
});

test('@C01 № 117 @F31 переименованный узел открывается в исторической схеме только для чтения', async ({
  page,
}) => {
  await contracts(page);
  const dsl = (id: string) => ({
    schema_version: 2,
    name: 'Sales',
    title: 'Продажи',
    active: true,
    nodes: [{ id, component: 'src.http' }],
  });
  const metadata = {
    version: 1,
    author: { id: '17', login: 'irina' },
    comment: 'Снимок',
    created_at: start,
  };
  await page.route(report, (r) =>
    r.fulfill({
      headers: { ETag: '"report:42:4"' },
      json: {
        id: '42',
        version: 2,
        revision: 4,
        active: true,
        archived: false,
        access: { all: false, groups: [] },
        ...ownerRights,
        dsl: dsl('renamed'),
      },
    }),
  );
  await page.route(report + '/versions?*', (r) =>
    r.fulfill({ json: { items: [{ ...metadata, version: 2 }, metadata], total: 2 } }),
  );
  await page.route(report + '/versions/1', (r) =>
    r.fulfill({ json: { ...metadata, dsl: dsl('north') } }),
  );
  await page.goto(path);
  await node(page, 'north').click();
  await page.getByRole('link', { name: 'Текущая схема' }).click();
  await expect(page.getByRole('alert')).toContainText(/north/);
  await expect(button(page, 'Узел renamed, src.http')).toHaveAttribute('aria-pressed', 'false');
  await page.goBack();
  await node(page, 'north').click();
  await button(page, 'Открыть узел').click();
  await expect(page).toHaveURL('/reports/42/versions/1?node_id=north');
  await expect(button(page, 'Узел north, src.http')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.react-flow__node.draggable')).toHaveCount(0);
  await expect(button(page, 'Узел renamed, src.http')).toHaveCount(0);
});

test('@F31 недоступный снимок и запуск без версии оставляют журнал', async ({ page }) => {
  await page.route(report + '/versions/1', (r) =>
    r.fulfill({ status: 404, json: { error: 'not_found', request_id: 'snapshot-404' } }),
  );
  await page.goto(path);
  await node(page, 'north').click();
  await button(page, 'Открыть узел').click();
  await expect(page.locator('main')).toContainText(/недоступ|не найд/i);
  await expect(page).toHaveURL(path);
  await expect(page.getByText('snapshot-404')).toHaveCount(0);
  await page.route(report + '/versions/1', (r) =>
    r.fulfill({
      status: 429,
      headers: { 'Retry-After': '17' },
      json: { error: 'rate_limited', request_id: 'snapshot-429' },
    }),
  );
  await button(page, 'Открыть узел').click();
  await expect(page.getByText('snapshot-429')).toHaveCount(0);
  await expect(page.locator('main')).toContainText('Повторите через 17 с.');
  await expect(node(page, 'north')).toBeVisible();
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({ json: { ...full, report_version: null } }),
  );
  await page.reload();
  await node(page, 'north').click();
  await expect(page.locator('main')).toContainText(/недоступ|нет верси|не указан|не сохран/i);
  await expect(page.getByRole('button', { name: 'Открыть узел', disabled: false })).toHaveCount(0);
});

test('@F31 смена узла отменяет переход к прежнему снимку', async ({ page }) => {
  const snapshot = report + '/versions/1';
  let release!: () => void;
  const pending = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(snapshot, async (r) => {
    await pending;
    await r.fulfill({ json: { version: 1, dsl: { nodes: [{ id: 'north' }] } } });
  });
  await page.goto(path);
  const started = page.waitForRequest(snapshot);
  await button(page, 'Открыть узел').click();
  await started;
  const cancelled = page.waitForEvent('requestfailed', (r) => r.url().endsWith('/versions/1'));
  await node(page, 'south').click();
  release();
  await cancelled;
  await expect(node(page, 'south')).toHaveAttribute('aria-pressed', 'true');
  await expect(page).toHaveURL(path);
});

for (const [field, invalid] of [
  ['started_at', { nodes: [{ ...source, started_at: [start] }] }],
  ['report_id', { report_id: '42/' }],
] as const) {
  test('@F31 ошибка в ' + field + ' не раскрывает частичную диагностику', async ({ page }) => {
    await page.route('**/api/v1' + path, (r) => r.fulfill({ json: { ...full, ...invalid } }));
    await page.goto(path);
    await expect(page.locator('main')).toContainText('Не удалось прочитать данные запуска');
    await expect(page.locator('main')).not.toContainText('sales@example.org');
  });
}

test('@C01 № 117 текущая схема после успеха и ошибки сохраняет выбор и черновик', async ({
  page,
}) => {
  await contracts(page);
  let state = 'succeeded';
  let reportId = '42';
  await page.route('**/api/v1' + path, (r) =>
    r.fulfill({ json: { ...full, state, report_id: reportId, nodes: [{ ...source, state }] } }),
  );
  await page.route(/\/api\/v1\/reports\/4[23]$/, (r) =>
    r.fulfill({
      headers: { ETag: '"1"' },
      json: {
        id: reportId,
        version: 1,
        revision: 1,
        active: true,
        archived: false,
        ...ownerRights,
        dsl: {
          name: 'Sales',
          title: 'Продажи',
          schema_version: 2,
          active: true,
          nodes: [
            { id: 'first', component: 'src.http' },
            { id: 'north', component: 'src.http' },
          ],
        },
      },
    }),
  );
  await page.goto(path);
  const current = page.getByRole('link', { name: 'Текущая схема' });
  await current.click();
  const north = button(page, 'Узел north, src.http');
  const first = button(page, 'Узел first, src.http');
  await expect(north).toHaveAttribute('aria-pressed', 'true');
  await first.click();
  const checked = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await checked;
  await expect(first).toHaveAttribute('aria-pressed', 'true');
  await button(page, 'Свойства').click();
  const title = page.getByLabel('Заголовок', { exact: true });
  await title.fill('Черновик');
  await button(page, 'JSON').click();
  const json = page.getByLabel('JSON отчёта');
  await json.fill('{');
  state = 'failed';
  await page.goBack();
  await current.click();
  await expect(north).toHaveAttribute('aria-pressed', 'true');
  await button(page, 'JSON').click();
  await expect(json).toHaveValue('{');
  await button(page, 'Свойства').click();
  await expect(title).toHaveValue('Черновик');
  reportId = '43';
  await page.goBack();
  await current.click();
  await button(page, 'Остаться').click();
  await expect(page).toHaveURL(path);
  await current.click();
  await button(page, 'Уйти без сохранения').click();
  await expect(page).toHaveURL('/reports/43/edit?view=graph&node_id=north');
  await expect(north).toHaveAttribute('aria-pressed', 'true');
  await button(page, 'Свойства').click();
  await expect(title).toHaveValue('Продажи');
});

const draft = {
  ...full,
  report_title: 'Shift',
  type: 'test',
  mode: 'test',
  document_source: 'draft',
  report_version: 4,
  nodes: [
    { ...source, node_id: 'stage', component: 'xf.sql' },
    { ...source, node_id: 'output', component: 'snk.report', duration_ms: 0 },
  ],
  deliveries: [],
};
const draft_dsl = JSON.stringify({
  schema_version: 2,
  nodes: [
    { id: 'stage', component: 'xf.sql' },
    { id: 'output', component: 'snk.report', inputs: ['stage'] },
  ],
});

test('@C02 № 116 тест Shift открывает исполненные узлы, в том числе до первой записи', async ({
  page,
}) => {
  await contracts(page);
  const versions: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/versions/')) versions.push(r.url());
  });
  for (const id of ['42', null]) {
    await page.route('**/api/v1' + path, (r) =>
      r.fulfill({
        json: {
          ...draft,
          report_id: id,
          report_revision: id ? 3 : null,
          report_version: id ? 4 : null,
          draft_dsl,
        },
      }),
    );
    await page.goto(path);
    await expect(page.getByRole('link', { name: 'Текущая схема' })).toHaveCount(id ? 1 : 0);
    await expect(page.getByText('Тест черновика', { exact: true })).toBeVisible();
    await expect(page.getByText('Базовая версия')).toHaveCount(id ? 1 : 0);
    await expect(page.getByText('Базовая ревизия')).toHaveCount(id ? 1 : 0);
    for (const step of draft.nodes) {
      await page.getByRole('button', { name: new RegExp('^' + step.node_id) }).click();
      await button(page, 'Открыть узел').click();
      await expect(button(page, 'Узел ' + step.node_id + ', ' + step.component)).toHaveAttribute(
        'aria-pressed',
        'true',
      );
      await expect(page.locator('.react-flow__node.draggable')).toHaveCount(0);
      await expect(page.locator('.react-flow__edge')).toHaveCount(1);
    }
    await expect(page).toHaveURL(path);
  }
  expect(versions).toEqual([]);
});

test('@C02 № 116 старый и чужой тест не открывают сохранённую основу', async ({ page }) => {
  for (const fields of [
    { actor_id: 'other' },
    { document_source: 'unknown' },
    { document_source: undefined },
  ]) {
    await page.route('**/api/v1' + path, (r) => r.fulfill({ json: { ...draft, ...fields } }));
    await page.goto(path);
    await expect(page.locator('main')).toContainText(/Схема .*недоступна/);
    await expect(button(page, 'Открыть узел')).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'Текущая схема' })).toBeVisible();
  }
});

test('@C02 № 157 на общей оси шаг 0 мс отмечен только при известном начале', async ({ page }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  const instant = {
    ...source,
    node_id: 'instant',
    duration_ms: 0,
    started_at: '2026-12-01T10:01:00.800Z',
  };
  const skipped = { node_id: 'missing', state: 'skipped', component: 'xf.sql', duration_ms: 0 };
  for (const nodes of [
    [source, instant, skipped],
    [instant, skipped],
  ]) {
    await page.route('**/api/v1' + path, (r) => r.fulfill({ json: { ...full, nodes } }));
    await page.goto(path);
    const point = node(page, 'instant').locator('[style*="margin-left"]');
    await expect(point).toBeVisible();
    await expect(node(page, 'missing').locator('[style*="margin-left"]')).toHaveCount(0);
    const box = (await point.boundingBox())!;
    const track = (await point.locator('..').boundingBox())!;
    const expected = track.x + (nodes.length === 3 ? track.width : 0);
    expect(Math.abs(box.x + box.width / 2 - expected)).toBeLessThan(2);
    await expect(node(page, 'instant')).toContainText('0 мс');
    await button(page, 'Таблица').click();
    await expect(page.getByRole('row').filter({ has: node(page, 'instant') })).toContainText(
      '0 мс',
    );
  }
});

test('@C03 Funnel — отказ PNG, ручной выбор и успешный запуск', async ({ page }) => {
  const output = { ...source, node_id: 'sales', component: 'snk.report' };
  const failed = {
    ...output,
    node_id: 'funnel',
    state: 'failed',
    code: 'renderer_unavailable',
    failed_format: 'png',
    message: 'private-render-marker',
    artifacts: [{ name: 'funnel.html', size: 321 }],
  };
  const run = { ...full, report_title: 'Funnel', nodes: [source, output, failed], deliveries: [] };
  await page.route('**/api/v1' + path, (r) => r.fulfill({ json: run }));
  await page.goto(path);
  const main = page.locator('main');
  await expect(node(page, 'funnel')).toHaveAttribute('aria-pressed', 'true');
  await expect(main).toContainText('Не удалось сформировать PNG');
  await expect(main).toContainText('Сервис рендеринга недоступен. Обратитесь к администратору.');
  await expect(main).toContainText('funnel.html');
  await expect(main).not.toContainText('private-render-marker');
  await node(page, 'sales').click();
  await button(page, 'Обновить').click();
  await expect(button(page, 'Обновить')).toBeEnabled();
  await expect(node(page, 'sales')).toHaveAttribute('aria-pressed', 'true');
  const id = '00000000-0000-4000-8000-000000000008';
  await page.route('**/api/v1/runs/' + id, (r) =>
    r.fulfill({ json: { ...run, id, state: 'succeeded', nodes: [source, output] } }),
  );
  await page.goto('/runs/' + id);
  await expect(node(page, 'north')).toHaveAttribute('aria-pressed', 'true');
  await expect(main).not.toContainText('PNG');
});
