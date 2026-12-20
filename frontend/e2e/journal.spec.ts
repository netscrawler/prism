import { expect, test } from '@playwright/test';

const me = {
  id: '00000000-0000-4000-8000-000000000010',
  login: 'anna',
  display_name: 'Анна Волкова',
  email: '',
  role: 'viewer',
  source: 'local',
  permissions: [],
  groups: ['Север'],
  must_change_password: false,
  telegram_linked: false,
  csrf_token: 'csrf',
  report_timezone: 'Europe/Berlin',
};

const list = /\/api\/v1\/runs\?/;
const run = {
  id: '00000000-0000-4000-8000-000000000001',
  report_id: '00000000-0000-4000-8000-000000000002',
  report_title: 'Динамика продаж',
  created_at: '2026-12-01T10:00:00Z',
  started_at: '2026-12-01T10:01:00Z',
  finished_at: '2026-12-01T10:02:00Z',
  period: { from: '2026-10-24T22:00:00Z', to: '2026-10-25T23:00:00Z', timezone: 'Europe/Berlin' },
  mode: 'file',
  state: 'partial',
  skip_reason: null,
  error: { code: 'render_failed', message: 'Report output failed', request_id: 'req-123' },
  artifacts: [],
};
const full = {
  ...run,
  type: 'web',
  actor_id: me.id,
  report_revision: 2,
  report_version: 1,
  scheduled_at: null,
  deadline_at: null,
  nodes: [],
};
const path = '/runs/' + run.id;
const detail = '**/api/v1' + path;
function file(name: string, id: string) {
  return {
    id,
    name,
    format: 'csv',
    export_node: 'sales',
    content_type: 'text/csv',
    size_bytes: 3,
    expires_at: new Date(Date.now() + 3600000).toISOString(),
    download_url: '/api/v1' + path + '/artifacts/' + id,
  };
}
const csv = file('north.csv', '00000000-0000-4000-8000-000000000003');
const other = file('south.csv', '00000000-0000-4000-8000-000000000004');

test.use({ timezoneId: 'UTC' });
test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: me }));
  page.on('request', (r) => {
    const url = new URL(r.url());
    if (!url.pathname.startsWith('/api/v1/')) return;
    expect(r.method()).toBe('GET');
    if (url.pathname === '/api/v1/reports/' + run.report_id) return;
    expect(url.pathname).toMatch(/^\/api\/v1\/(auth\/me$|reports$|runs(?:\/|$))/);
  });
});

test('@F10 зритель открывает свои запуски', async ({ page }) => {
  const view = {
    ...run,
    id: me.id,
    mode: 'view',
    report_title: 'Просмотр',
    state: 'succeeded',
    error: null,
  };
  await page.route(list, (r) => r.fulfill({ json: { items: [run, view], total: 2 } }));
  await page.goto('/runs');
  await expect(page.getByRole('heading', { level: 2, name: 'Мои запуски' })).toBeVisible();
  await expect(page.getByRole('link', { name: /Динамика продаж/ })).toBeVisible();
  await expect(page.getByLabel('ID автора')).toHaveCount(0);
  await expect(page.locator('a[href="/runs/' + me.id + '"]')).toBeVisible();
  await page.route(detail, (r) => r.fulfill({ status: 404, json: { error: 'not_found' } }));
  await page.getByRole('link', { name: /Динамика продаж/ }).click();
  await expect(page.locator('main')).toContainText(/недоступен|не найден/i);
  await expect(page.locator('body')).not.toContainText(run.report_title);
});

test('@F10 журнал редактора, все типы, состояния и удалённый отчёт', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  const cases = [
    ['cron', 'queued', 'В очереди'],
    ['manual', 'running', 'Выполняется'],
    ['test', 'succeeded', 'Успешно'],
    ['web', 'skipped', 'Пропущен'],
    ['telegram', 'partial', 'Частично'],
    ['public', 'failed', 'Ошибка'],
    ['cleanup', 'interrupted', 'Прерван'],
    ['preview', 'cancelled', 'Отменён'],
    ['view', 'succeeded', 'Успешно'],
  ] as const;
  const items = cases.map(([type, state], i) => ({
    ...full,
    id: '00000000-0000-4000-8000-00000000001' + i,
    type,
    mode: type === 'web' ? 'file' : type,
    state,
    skip_reason: state === 'skipped' ? 'no_recipients' : null,
    error: null,
    report_id: type === 'cleanup' ? null : run.report_id,
    report_title: type === 'cleanup' ? null : run.report_title,
    actor_id: null,
  }));
  await page.route(list, (r) => r.fulfill({ json: { items, total: items.length } }));
  await page.goto('/runs');
  await expect(page.getByRole('heading', { name: 'Журнал запусков', level: 2 })).toBeVisible();
  const main = page.locator('main');
  await expect(main).toContainText('Нет получателей');
  const typeFilter = page.getByRole('combobox', { name: 'Тип', exact: true });
  for (const [i, [type, , label]] of cases.entries()) {
    await expect(typeFilter.locator('option[value="' + type + '"]')).toHaveCount(1);
    const row = main
      .getByRole('row')
      .filter({ has: page.locator('a[href="/runs/' + items[i]!.id + '"]') });
    await expect(row).toContainText(label);
  }
});

test('@F10 переход из каталога, серверные фильтры, страница и возврат', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  const report = {
    id: run.report_id,
    title: run.report_title,
    name: 'sales',
    active: true,
    archived: false,
    all: true,
    groups: [],
    updated_at: run.created_at,
  };
  await page.route('**/api/v1/reports**', (r) =>
    r.fulfill({ json: { items: [report], total: 1 } }),
  );
  await page.route(list, (r) => {
    const params = new URL(r.request().url()).searchParams;
    expect(params.get('report_id')).toBe(run.report_id);
    expect(params.get('limit')).toBe('50');
    if (params.get('offset') === '50') {
      expect(Object.fromEntries(params)).toMatchObject({
        actor_id: me.id,
        type: 'web',
        state: 'partial',
        from: '2026-12-01T00:00:00.000Z',
        to: '2026-12-02T00:00:00.000Z',
      });
      return r.fulfill({ json: { items: [full], total: 51 } });
    }
    return r.fulfill({
      json: { items: [{ ...full, report_title: 'Первая страница' }], total: 51 },
    });
  });
  await page.route(detail, (r) => r.fulfill({ json: { ...full, deliveries: [] } }));
  await page.goto('/reports');
  await page
    .locator('main')
    .getByRole('link', { name: /Запуски|Журнал/i })
    .click();
  await expect(page.getByLabel('ID отчёта')).toHaveValue(run.report_id);
  await page.getByLabel('ID автора').fill(me.id);
  await page.getByRole('combobox', { name: 'Тип', exact: true }).selectOption('web');
  await page.getByRole('combobox', { name: 'Состояние', exact: true }).selectOption('partial');
  await page.getByLabel('Создан от').fill('2026-12-01T00:00');
  await page.getByLabel('Создан до').fill('2026-12-02T00:00');
  await page.getByRole('button', { name: 'Применить' }).click();
  await page.getByRole('button', { name: 'Далее' }).click();
  const link = page.getByRole('link', { name: /Динамика продаж/ });
  await link.click();
  await expect(page).toHaveURL(new RegExp(path + '$'));
  await expect(page.locator('main')).toContainText('Частично');
  await page.goBack();
  await expect(page).toHaveURL(/\/runs$/);
  await expect(link).toBeFocused();
  await expect(page.getByLabel('ID автора')).toHaveValue(me.id);
});

test('@F10 частичный результат, два файла и повтор после сбоя сети', async ({ page }) => {
  await page.route(detail, (r) => r.fulfill({ json: { ...run, artifacts: [csv, other] } }));
  let attempts = 0;
  await page.route('**' + other.download_url, (r) =>
    ++attempts === 1 ? r.abort() : r.fulfill({ contentType: 'text/csv', body: 'abc' }),
  );
  await page.goto(path);
  const main = page.locator('main');
  await expect(main).toContainText('Частично');
  await expect(main).toContainText('Не удалось сформировать результат отчёта');
  await expect(main).toContainText(run.error.request_id);
  await expect(main).toContainText(
    /25.10.2026, 00:00 GMT\+2.*26.10.2026, 00:00 GMT\+1.*Europe\/Berlin/,
  );
  await expect(page.getByRole('button', { name: /Скачать.*north.csv/i })).toBeVisible();
  const button = page.getByRole('button', { name: /Скачать.*south.csv/i });
  await button.click();
  await expect(main).toContainText(/не удалось получить ответ/i);
  await page.evaluate(() => {
    const revoke = URL.revokeObjectURL;
    URL.revokeObjectURL = (url) => {
      revoke(url);
      performance.mark(url);
    };
  });
  const download = page.waitForEvent('download');
  await button.click();
  const file = await download;
  expect(file.suggestedFilename()).toBe(other.name);
  expect(file.url()).toMatch(/^blob:/);
  await expect
    .poll(() =>
      page.evaluate((url) => performance.getEntriesByName(url, 'mark').length, file.url()),
    )
    .toBe(1);
  expect(attempts).toBe(2);
});

test('@F10 администратор не может скачать чужой файл', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'admin' } }));
  await page.route(detail, (r) =>
    r.fulfill({ json: { ...full, actor_id: run.report_id, artifacts: [csv], deliveries: [] } }),
  );
  await page.goto(path);
  await expect(page.locator('main')).toContainText('Частично');
  await expect(page.getByRole('button', { name: /Скачать/ })).toHaveCount(0);
});

test('@F10 подмена ссылки и истечение срока в открытой вкладке', async ({ page }) => {
  await page.clock.install();
  await page.route(detail, (r) =>
    r.fulfill({
      json: {
        ...run,
        artifacts: [
          csv,
          { ...other, download_url: csv.download_url },
          {
            ...file('external.csv', me.id),
            download_url: 'https://example.invalid' + csv.download_url,
          },
        ],
      },
    }),
  );
  await page.goto(path);
  const buttons = page.getByRole('button', { name: /Скачать/ });
  await expect(buttons).toHaveCount(1);
  await expect(buttons).toHaveAccessibleName(/north.csv/);
  await page.clock.fastForward('01:01:00');
  await expect(buttons).toHaveCount(0);
});

for (const [status, error, message] of [
  [410, 'result_expired', /ист[её]к/i],
  [410, 'result_unavailable', /недоступен/i],
  [404, 'not_found', /недоступен|не найден/i],
] as const) {
  test('@F10 скачивание ' + status + ' ' + error, async ({ page }) => {
    await page.route(detail, (r) => r.fulfill({ json: { ...run, artifacts: [csv] } }));
    await page.route('**' + csv.download_url, (r) => r.fulfill({ status, json: { error } }));
    await page.goto(path);
    const button = page.getByRole('button', { name: /Скачать/ });
    await button.click();
    await expect(page.locator('main')).toContainText(message);
    await expect(button).toHaveCount(0);
  });
}

test('@F15 опрос учитывает Retry-After, увеличивает паузу и завершается', async ({ page }) => {
  await page.clock.install();
  let reads = 0;
  await page.route(detail, (r) => {
    const state = ['queued', 'running', 'succeeded'][reads++];
    return r.fulfill({
      headers: { 'Retry-After': state === 'queued' ? '6' : '1' },
      json: { ...run, state, error: null },
    });
  });
  await page.goto(path);
  const status = page.locator('main header [role="status"]');
  await expect(status).toHaveText('В очереди');
  await page.clock.fastForward(4500);
  await expect(status).toHaveText('В очереди');
  expect(reads).toBe(1);
  await page.clock.fastForward(2000);
  await expect(status).toHaveText('Выполняется');
  await page.clock.fastForward(2500);
  await expect(status).toHaveText('Выполняется');
  expect(reads).toBe(2);
  await page.clock.fastForward(2000);
  await expect(status).toHaveText('Успешно');
  await page.clock.fastForward(60000);
  expect(reads).toBe(3);
});

test('@F15 возврат в журнал прекращает опрос без отмены запуска', async ({ page }) => {
  await page.clock.install();
  let reads = 0;
  await page.route(detail, (r) => {
    reads++;
    return r.fulfill({ json: { ...run, state: 'running', error: null } });
  });
  await page.route(list, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto(path);
  await expect(page.getByText('Выполняется')).toBeVisible();
  await page.getByRole('link', { name: 'К журналу' }).click();
  await expect(page.getByRole('heading', { name: 'Мои запуски' })).toBeVisible();
  await page.clock.fastForward(60000);
  expect(reads).toBe(1);
});

test('@F10 409 возвращает к наблюдению, отзыв прав скрывает данные', async ({ page }) => {
  let denied = false;
  await page.route(detail, (r) =>
    denied
      ? r.fulfill({ status: 404, json: { error: 'not_found' } })
      : r.fulfill({ json: { ...run, artifacts: [csv] } }),
  );
  await page.route('**' + csv.download_url, (r) => {
    denied = true;
    return r.fulfill({ status: 409, json: { error: 'result_not_ready' } });
  });
  await page.goto(path);
  await page.getByRole('button', { name: /Скачать/ }).click();
  await expect(page.locator('main')).toContainText(/недоступен|не найден/i);
  await expect(page.locator('body')).not.toContainText(run.report_title);
  await expect(page.locator('body')).not.toContainText(csv.name);
});

test('@F10 фильтр из отчёта не переходит другой учётной записи после перезагрузки', async ({
  page,
}) => {
  await page.route('**/api/v1/reports/' + run.report_id, (r) =>
    r.fulfill({
      json: {
        id: run.report_id,
        name: 'sales',
        title: run.report_title,
        revision: 1,
        uses_period: false,
        outputs: [],
      },
    }),
  );
  await page.route(list, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/reports/' + run.report_id);
  await page.locator('main').getByRole('link', { name: 'Запуски' }).click();
  await expect(page.getByLabel('ID отчёта')).toHaveValue(run.report_id);
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({ json: { ...me, id: other.id, login: 'other' } }),
  );
  const request = page.waitForRequest(list);
  await page.reload();
  expect(new URL((await request).url()).searchParams.has('report_id')).toBe(false);
  await expect(page.getByLabel('ID отчёта')).toHaveValue('');
});
