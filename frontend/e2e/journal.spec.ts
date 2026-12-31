import { expect, test, type Page } from '@playwright/test';
import { accountAction } from './account-menu';
import { colors, expectIndicator } from './indicator';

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
  personal_delivery: { email: null, telegram: null },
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
async function selectReport(page: Page) {
  await page.getByLabel('Отчёты', { exact: true }).fill('продаж');
  await page.getByRole('option', { name: run.report_title }).click();
}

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
  await page.route('**/api/v1/runs/filter-options', (r) =>
    r.fulfill({ json: { reports: [{ id: run.report_id, name: run.report_title }], actors: [] } }),
  );
  page.on('request', (r) => {
    const url = new URL(r.url());
    if (!url.pathname.startsWith('/api/v1/')) return;
    expect(r.method()).toBe('GET');
    if (url.pathname === '/api/v1/reports/' + run.report_id) return;
    expect(url.pathname).toMatch(/^\/api\/v1\/(auth\/me$|reports$|runs(?:\/|$))/);
  });
});

for (const role of ['viewer', 'editor']) {
  test('@036.17 запуск набора в журнале и карточке · ' + role, async ({ page }) => {
    const item = {
      ...(role === 'editor'
        ? { ...full, type: 'dataset', deliveries: [], report_version: null, report_revision: null }
        : run),
      mode: 'dataset',
      report_id: null,
      report_title: null,
      period: null,
      dataset_id: run.report_id,
      dataset_name: 'Заказы по регионам',
      dataset_version: 3,
      state: 'failed',
      error: { code: 'dataset_failed', message: 'private-marker', request_id: 'req-123' },
    };
    await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role } }));
    await page.route(list, (r) => r.fulfill({ json: { items: [item], total: 1 } }));
    await page.route(detail, (r) => r.fulfill({ json: item }));
    await page.goto('/runs');
    await page.getByRole('link', { name: /Заказы по регионам.*Набор данных/ }).press('Enter');
    await expect(page.getByRole('heading', { name: item.dataset_name })).toBeVisible();
    await expect(page.getByText('Версия набора')).toBeVisible();
    await expect(page.getByRole('alert')).toContainText('Не удалось выполнить набор данных');
    await expect(page.locator('main')).not.toContainText('private-marker');
    await expect(page.locator('main a[href^="/reports/"]')).toHaveCount(0);
  });
}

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
  await expect(page.getByRole('combobox', { name: 'Авторы', exact: true })).toHaveCount(0);
  await expect(page.locator('a[href="/runs/' + me.id + '"]')).toBeVisible();
  await page.route(detail, (r) => r.fulfill({ status: 404, json: { error: 'not_found' } }));
  await page.getByRole('link', { name: /Динамика продаж/ }).click();
  await expect(page.locator('main')).toContainText(/недоступен|не найден/i);
  await expect(page.locator('body')).not.toContainText(run.report_title);
});

test('@F10 журнал редактора, все типы, состояния и удалённый отчёт', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  const cases = [
    ['cron', 'queued', 'В очереди', 'clock', 'second'],
    ['manual', 'running', 'Выполняется', 'loader-circle', 'second'],
    ['test', 'succeeded', 'Успешно', 'circle-check', 'good'],
    ['web', 'skipped', 'Пропущен', 'skip-forward', 'second'],
    ['telegram', 'partial', 'Частично', 'triangle-alert', 'warn'],
    ['public', 'failed', 'Ошибка', 'circle-x', 'bad'],
    ['cleanup', 'interrupted', 'Прерван', 'unplug', 'bad'],
    ['preview', 'cancelled', 'Отменён', 'ban', 'second'],
    ['view', 'succeeded', 'Успешно', 'circle-check', 'good'],
  ] as const;
  const items = cases.map(([type, state], i) => ({
    ...full,
    id: '00000000-0000-4000-8000-00000000001' + i,
    type,
    mode: type === 'web' ? 'email' : type,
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
  await expect(main).toContainText('Кабинет · Почта');
  await expect(main).toContainText('Нет получателей');
  const typeFilter = page.getByRole('combobox', { name: 'Тип', exact: true });
  for (const theme of ['dark', 'light'] as const) {
    if (theme === 'light') await accountAction(page, 'Светлая');
    for (const [i, [type, , label, icon, tone]] of cases.entries()) {
      await expect(typeFilter.locator('option[value="' + type + '"]')).toHaveCount(1);
      const row = main
        .getByRole('row')
        .filter({ has: page.locator('a[href="/runs/' + items[i]!.id + '"]') });
      await expectIndicator(row, label, icon, colors[theme][tone]);
    }
  }
});

test('@C09 @F10 выбор отчёта по имени, серверные фильтры, страница и возврат', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  await page.clock.setFixedTime(new Date('2026-12-10T12:00:00Z'));
  await page.route('**/api/v1/runs/filter-options', (r) =>
    r.fulfill({
      json: {
        reports: [{ id: run.report_id, name: run.report_title }],
        actors: [{ id: me.id, name: me.display_name }],
      },
    }),
  );
  await page.route(list, (r) => {
    const params = new URL(r.request().url()).searchParams;
    if (!params.has('report_id')) return r.fulfill({ json: { items: [], total: 0 } });
    expect(params.get('report_id')).toBe(run.report_id);
    expect(params.get('limit')).toBe('50');
    if (params.get('offset') === '50') {
      expect(Object.fromEntries(params)).toMatchObject({
        actor_id: me.id,
        type: 'web',
        state: 'partial',
        from: '2026-12-01T00:00:00.000Z',
        to: '2026-12-03T00:00:00.000Z',
      });
      return r.fulfill({ json: { items: [full], total: 51 } });
    }
    return r.fulfill({
      json: { items: [{ ...full, report_title: 'Первая страница' }], total: 51 },
    });
  });
  await page.route(detail, (r) => r.fulfill({ json: { ...full, deliveries: [] } }));
  await page.goto('/runs');
  await selectReport(page);
  await expect(page.getByRole('button', { name: 'Убрать ' + run.report_title })).toBeVisible();
  await page.getByRole('combobox', { name: 'Авторы', exact: true }).fill('волк');
  await page.getByRole('option', { name: me.display_name }).click();
  await page.getByRole('combobox', { name: 'Тип', exact: true }).selectOption('web');
  await page.getByRole('combobox', { name: 'Состояние', exact: true }).selectOption('partial');
  for (const name of ['Период создания', '1 декабря 2026', '2 декабря 2026', 'Готово'])
    await page.getByRole('button', { name, exact: true }).click();
  await page.getByRole('button', { name: 'Применить' }).click();
  await page.getByRole('button', { name: 'Далее' }).click();
  const link = page.getByRole('link', { name: /Динамика продаж/ });
  await link.click();
  await expect(page).toHaveURL(new RegExp(path + '$'));
  await expect(page.locator('main')).toContainText('Частично');
  await page.goBack();
  await expect(page).toHaveURL(/\/runs$/);
  await expect(link).toBeFocused();
  await expect(page.getByRole('button', { name: 'Убрать ' + me.display_name })).toBeVisible();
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
  await expect(main).not.toContainText(run.error.request_id);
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
  await expectIndicator(status, 'Выполняется', 'loader-circle', colors.dark.second);
  await page.clock.fastForward(2500);
  await expect(status).toHaveText('Выполняется');
  expect(reads).toBe(2);
  await page.clock.fastForward(2000);
  await expectIndicator(status, 'Успешно', 'circle-check', colors.dark.good);
  await page.clock.fastForward(60000);
  expect(reads).toBe(3);
});

test('@UX19.02 при первом 429 ручное чтение ждёт окончания паузы', async ({ page }) => {
  await page.clock.install();
  let reads = 0;
  await page.route(detail, (r) =>
    ++reads === 1
      ? r.fulfill({
          status: 429,
          headers: { 'Retry-After': '10' },
          json: { error: 'rate_limited' },
        })
      : r.fulfill({ json: { ...run, state: 'succeeded', error: null } }),
  );
  await page.goto(path);
  const retry = page.getByRole('button', { name: 'Повторить', exact: true });
  await expect(retry).toBeDisabled();
  await page.clock.fastForward(8000);
  await expect(retry).toBeDisabled();
  await page.clock.fastForward(2500);
  await expect(retry).toBeEnabled();
  expect(reads).toBe(1);
  await retry.click();
  await expect(page.getByText('Успешно')).toBeVisible();
  expect(reads).toBe(2);
});

test('@UX19.02 обрыв и ограничение сохраняют карточку до восстановления связи', async ({
  page,
}) => {
  await page.clock.install();
  let reads = 0;
  await page.route(detail, (r) => {
    reads++;
    if (reads === 2) return r.abort();
    if (reads === 3)
      return r.fulfill({
        status: 429,
        headers: { 'Retry-After': '60' },
        json: { error: 'rate_limited' },
      });
    return r.fulfill({
      json: { ...run, state: reads === 1 ? 'running' : 'succeeded', error: null },
    });
  });
  await page.goto(path);
  const status = page.locator('main header [role="status"]');
  await expect(status).toHaveText('Выполняется');
  await page.clock.fastForward(2500);
  const warning = page.locator('main [role="alert"]');
  await expect(warning).toContainText('Связь потеряна');
  await expect(status).toHaveText('Выполняется');
  await expect(page.getByRole('heading', { name: run.report_title })).toBeVisible();
  await expect(page.getByText(run.id)).toBeVisible();
  const stamp = await warning.locator('time').getAttribute('datetime');
  expect(stamp).toBeTruthy();
  const check = page.getByRole('button', { name: 'Проверить статус' });
  await expect(check).toBeEnabled();
  await page.clock.fastForward(32000);
  await expect(warning).toContainText('60');
  await expect(warning.locator('time')).toHaveAttribute('datetime', stamp!);
  await expect(check).toBeDisabled();
  await page.clock.fastForward(55000);
  expect(reads).toBe(3);
  await page.clock.fastForward(5500);
  await expect(status).toHaveText('Успешно');
  await expect(warning).toHaveCount(0);
  await expect(page.getByRole('button', { name: /Отменить|Остановить/ })).toHaveCount(0);
  await page.clock.fastForward(60000);
  expect(reads).toBe(4);
});

test('@UX19.02 возврат фокуса не сокращает Retry-After', async ({ page }) => {
  await page.clock.install();
  let reads = 0;
  await page.route(detail, (r) => {
    reads++;
    if (reads === 2)
      return r.fulfill({
        status: 429,
        headers: { 'Retry-After': '60' },
        json: { error: 'rate_limited' },
      });
    return r.fulfill({
      json: { ...run, state: reads === 1 ? 'running' : 'succeeded', error: null },
    });
  });
  await page.goto(path);
  await expect(page.getByText('Выполняется')).toBeVisible();
  await page.clock.fastForward(2500);
  await expect(page.locator('main [role="alert"]')).toContainText('60');
  const verified = page.waitForResponse('**/api/v1/auth/me');
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await verified;
  await expect(page.getByText(/после паузы сервера/)).toBeVisible();
  await page.clock.fastForward(55000);
  await expect(page.locator('main')).not.toContainText(run.report_title);
  expect(reads).toBe(2);
  await page.clock.fastForward(5500);
  await expect(page.getByText('Успешно')).toBeVisible();
  expect(reads).toBe(3);
});

test('@UX19.02 потеря сети между проверками видна до восстановления', async ({ page, context }) => {
  await page.clock.install();
  await page.route(detail, (r) => r.fulfill({ json: { ...run, state: 'running', error: null } }), {
    times: 1,
  });
  await page.goto(path);
  await expect(page.getByText('Выполняется')).toBeVisible();
  await context.setOffline(true);
  await page.clock.fastForward(2500);
  await expect(page.locator('main [role="alert"]')).toContainText('Связь потеряна');
  await page.route(detail, (r) => r.fulfill({ json: { ...run, state: 'succeeded', error: null } }));
  await context.setOffline(false);
  await page.clock.fastForward(5000);
  await expect(page.getByText('Успешно')).toBeVisible();
});

test('@UX19.02 ручная проверка после 503 закрывает карточку при отзыве', async ({ page }) => {
  let reads = 0;
  await page.route(detail, (r) => {
    reads++;
    if (reads === 1) {
      return r.fulfill({
        json: { ...run, state: 'queued', started_at: null, finished_at: null, error: null },
      });
    }
    return r.fulfill({
      status: reads === 2 ? 503 : 404,
      json: { error: reads === 2 ? 'unavailable' : 'not_found' },
    });
  });
  await page.goto(path);
  await expect(page.getByText('В очереди', { exact: true })).toBeVisible();
  await expect(page.locator('dt').filter({ hasText: /Ожидание в очереди|Выполнение/ })).toHaveCount(
    0,
  );
  await page.getByRole('button', { name: 'Обновить', exact: true }).click();
  await expect(page.getByText(run.id)).toBeVisible();
  await page.getByRole('button', { name: 'Проверить статус' }).click();
  await expect(page.locator('main')).toContainText(/недоступен|не найден/i);
  await expect(page.locator('body')).not.toContainText(run.report_title);
  await expect(page.getByText(run.id)).toHaveCount(0);
  expect(reads).toBe(3);
});

test('@UX19.02 @G05 № 009 @F15 возврат в журнал прекращает опрос без отмены запуска', async ({
  page,
}) => {
  await page.clock.install();
  let reads = 0;
  await page.route(detail, (r) => {
    reads++;
    return r.fulfill({
      json: { ...run, state: reads === 1 ? 'running' : 'succeeded', error: null },
    });
  });
  await page.route(list, (r) =>
    r.fulfill({ json: { items: [{ ...run, state: 'succeeded', error: null }], total: 1 } }),
  );
  await page.goto(path);
  await expect(page.getByText('Выполняется')).toBeVisible();
  await expect(page.locator('main')).toContainText(/автоматически/);
  await expect(page.locator('main')).toContainText(/не отменяет/);
  await expect(page.getByRole('button', { name: /Отменить|Остановить/ })).toHaveCount(0);
  await page
    .getByRole('navigation', { name: 'Действия страницы' })
    .getByRole('link', { name: 'К журналу' })
    .click();
  await expect(page.getByRole('heading', { name: 'Мои запуски' })).toBeVisible();
  await page.clock.fastForward(60000);
  expect(reads).toBe(1);
  await page.getByRole('link', { name: /Динамика продаж/ }).click();
  await expect(page.locator('main header [role="status"]')).toHaveText('Успешно');
  await expect(page.getByText(run.id)).toBeVisible();
  await expect(page.locator('main')).not.toContainText('автоматически');
  expect(reads).toBe(2);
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

test('@C09 @F10 фильтр журнала не переходит другой учётной записи после перезагрузки', async ({
  page,
}) => {
  await page.route(list, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/runs');
  await selectReport(page);
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(page.getByRole('button', { name: 'Убрать ' + run.report_title })).toBeVisible();
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({ json: { ...me, id: other.id, login: 'other' } }),
  );
  const request = page.waitForRequest(list);
  await page.reload();
  expect(new URL((await request).url()).searchParams.has('report_id')).toBe(false);
  await expect(page.getByRole('button', { name: 'Убрать ' + run.report_title })).toHaveCount(0);
});

test('@R12 фильтры журнала редактора', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  await page.route(list, (r) => r.fulfill({ json: { items: [], total: 0 } }));
  await page.goto('/runs');
  await expect.soft(page.getByLabel('Отчёты', { exact: true })).toBeVisible();
  await expect.soft(page.getByLabel('Авторы', { exact: true })).toBeVisible();
  await expect.soft(page.getByRole('button', { name: /Период создания/ })).toBeVisible();
  await expect(page.getByLabel('Результатов на странице')).toHaveValue('50');
});

test('@R12 сочетание, снятие и сброс именных фильтров', async ({ page }) => {
  const reports = [
    { id: run.report_id, name: run.report_title },
    { id: other.id, name: 'Продажи по регионам' },
  ];
  const actors = [me.id, csv.id].map((id) => ({ id, name: me.display_name }));
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  await page.route('**/api/v1/runs/filter-options', (r) =>
    r.fulfill({ json: { reports, actors } }),
  );
  await page.route(list, (r) => {
    const params = new URL(r.request().url()).searchParams;
    const total = params.getAll('report_id').length === 1 ? 1 : 2;
    return r.fulfill({
      json: {
        items: [full, { ...full, id: other.id, report_title: reports[1]!.name }].slice(0, total),
        total,
      },
    });
  });
  await page.goto('/runs');
  const apply = async (action = 'Применить') => {
    const request = page.waitForRequest(list);
    await page.getByRole('button', { name: action, exact: true }).click();
    const params = new URL((await request).url()).searchParams;
    return [params.getAll('report_id'), params.getAll('actor_id')];
  };
  const pair = async (label: string, search: string) => {
    const field = page.getByLabel(label, { exact: true });
    await field.fill(search);
    const matches = page.getByRole('option').filter({ hasText: new RegExp(search, 'i') });
    await expect(matches).toHaveCount(2);
    expect(new Set(await matches.allTextContents()).size).toBe(2);
    await field.press('ArrowDown');
    await field.press('Enter');
    await field.fill(search);
    await expect(matches).toHaveCount(1);
    await matches.click();
  };
  await pair('Отчёты', 'продаж');
  const ids = reports.map((r) => r.id);
  const authors = actors.map((a) => a.id);
  expect(await apply()).toEqual([ids, []]);
  await pair('Авторы', 'волк');
  expect(await apply()).toEqual([ids, authors]);
  await page.getByRole('button', { name: 'Убрать ' + reports[1]!.name }).click();
  expect(await apply()).toEqual([[run.report_id], authors]);
  await expect(page.getByText('Всего: 1')).toBeVisible();
  await expect(page.locator('tbody tr')).toHaveCount(1);
  await page.getByRole('button', { name: 'Убрать ' + run.report_title }).click();
  expect(await apply()).toEqual([[], authors]);
  expect(await apply('Сбросить')).toEqual([[], []]);
  await expect(page.getByRole('button', { name: /Убрать/ })).toHaveCount(0);
  await expect(page).toHaveURL(/\/runs$/);
});

test('@R12 размер страницы сохраняет применённый отбор и сохраняется при возврате', async ({
  page,
}) => {
  const rows = Array.from({ length: 103 }, (_, i) => ({
    ...run,
    id: run.id.slice(0, -4) + String(i + 1).padStart(4, '0'),
  }));
  await page.route(list, (r) => {
    const params = new URL(r.request().url()).searchParams;
    const start = Number(params.get('offset'));
    const limit = Number(params.get('limit'));
    if (limit !== 50) expect(params.get('state')).toBe('partial');
    return r.fulfill({ json: { items: rows.slice(start, start + limit), total: rows.length } });
  });
  await page.route('**/api/v1/runs/*', (r) => r.fulfill({ json: { ...rows[100] } }));
  await page.goto('/runs');
  const size = page.getByLabel('Результатов на странице');
  const state = page.getByRole('combobox', { name: 'Состояние', exact: true });
  const body = page.locator('tbody tr');
  await expect(body).toHaveCount(50);
  await state.selectOption('partial');
  await page.getByRole('button', { name: 'Применить' }).click();
  await page.getByRole('button', { name: 'Далее' }).click();
  await expect(page.getByText(/Страница 2 из 3/)).toBeVisible();
  await state.selectOption('failed');
  await size.selectOption('100');
  await expect(body).toHaveCount(100);
  await expect(state).toHaveValue('failed');
  await expect(page.getByText('Всего: 103')).toBeVisible();
  await page.getByRole('button', { name: 'Далее' }).click();
  await expect(body).toHaveCount(3);
  const link = body.first().getByRole('link');
  await link.click();
  await expect(page).toHaveURL(new RegExp('/runs/' + rows[100]!.id + '$'));
  await expect(page.locator('main')).toContainText('Europe/Berlin');
  await page.goBack();
  await expect(link).toBeFocused();
  await expect(size).toHaveValue('100');
  await expect(state).toHaveValue('partial');
  await expect(body).toHaveCount(3);
  await size.selectOption('200');
  await expect(body).toHaveCount(103);
  await expect(page.getByText('Всего: 103')).toBeVisible();
});

test('@R12 загрузка, ошибка вариантов и отзыв доступа', async ({ page }) => {
  await page.route(list, (r) => r.fulfill({ json: { items: [run], total: 1 } }));
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  let attempts = 0;
  await page.route('**/api/v1/runs/filter-options', async (r) => {
    if (++attempts === 1) {
      await wait;
      return r.fulfill({
        status: 500,
        headers: { 'X-Request-ID': 'filters-500' },
        json: { error: 'internal' },
      });
    }
    return r.fulfill({ status: 403, json: { error: 'forbidden' } });
  });
  await page.goto('/runs');
  await page.getByRole('combobox', { name: 'Отчёты' }).click();
  await expect(page.getByText('Загрузка…', { exact: true })).toBeVisible();
  release();
  await expect(page.getByRole('button', { name: 'Повторить загрузку фильтров' })).toBeVisible();
  await expect(page.getByText('filters-500')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: 'Повторить загрузку фильтров' }).click();
  await expect(page.getByRole('button', { name: 'Повторить', exact: true })).toBeVisible();
  await expect(page.locator('main')).not.toContainText(run.report_title);
  await expect(page.getByRole('combobox', { name: 'Отчёты' })).toHaveCount(0);
});

test('@G07 № 073 @R12 обновление удаляет недоступное название даже при ответе 200', async ({
  page,
}) => {
  let visible = true;
  await page.route(list, (r) =>
    r.fulfill({ json: visible ? { items: [run], total: 1 } : { items: [], total: 0 } }),
  );
  await page.route('**/api/v1/runs/filter-options', (r) =>
    r.fulfill({
      json: { reports: visible ? [{ id: run.report_id, name: run.report_title }] : [], actors: [] },
    }),
  );
  await page.goto('/runs');
  const reports = page.getByRole('combobox', { name: 'Отчёты' });
  await reports.click();
  await page.getByRole('option', { name: run.report_title }).click();
  let delayed: import('@playwright/test').Route | undefined;
  await page.route(
    list,
    (route) => {
      delayed = route;
    },
    { times: 1 },
  );
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect.poll(() => !!delayed).toBe(true);
  visible = false;
  await reports.click();
  await expect(page.getByRole('button', { name: 'Убрать Недоступно' })).toBeVisible();
  await expect(page.locator('main')).not.toContainText(run.report_title);
  await delayed!.fulfill({ json: { items: [run], total: 1 } });
  await expect(page.getByRole('button', { name: 'Обновить список' })).toBeEnabled();
  await expect(page.locator('main')).not.toContainText(run.report_title);
  await reports.press('Escape');
  await page.getByRole('button', { name: 'Обновить список' }).click();
  await expect(page.getByText('Всего: 0')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Убрать Недоступно' })).toBeVisible();
  visible = true;
  await reports.click();
  await expect(page.getByRole('button', { name: 'Убрать ' + run.report_title })).toBeVisible();
  await reports.press('Escape');
  visible = false;
  await reports.click();
  await expect(page.getByRole('button', { name: 'Убрать Недоступно' })).toBeVisible();
  await expect(page.locator('body')).not.toContainText(run.report_title);
});

test('@R12 возврат на телефоне сохраняет панель, прокрутку и видимый фокус', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  const items = Array.from({ length: 20 }, (_, i) => ({
    ...run,
    id: run.id.slice(0, -2) + String(i + 1).padStart(2, '0'),
  }));
  const target = items[12]!;
  await page.route(list, (r) => r.fulfill({ json: { items, total: items.length } }));
  await page.route('**/api/v1/runs/' + target.id, (r) => r.fulfill({ json: target }));
  await page.goto('/runs');
  const toggle = page.getByRole('button', { name: 'Фильтры' });
  await toggle.click();
  await page.getByRole('combobox', { name: 'Состояние' }).selectOption('partial');
  await page.getByRole('button', { name: 'Применить' }).click();
  const link = page.locator('a[href="/runs/' + target.id + '"]');
  await link.evaluate((el) => window.scrollBy(0, el.getBoundingClientRect().top - 90));
  const scrollY = await page.evaluate(() => window.scrollY);
  await link.click();
  await expect(page).toHaveURL(new RegExp('/runs/' + target.id + '$'));
  await page.goBack();
  await expect(link).toBeFocused();
  await expect(link).toBeInViewport();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  expect(await page.evaluate(() => window.scrollY)).toBe(scrollY);
});

test('@G07 № 073 автор в форме не меняет обновляемую выдачу до успешного применения', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  await page.route('**/api/v1/runs/filter-options', (r) =>
    r.fulfill({
      json: {
        reports: [{ id: run.report_id, name: run.report_title }],
        actors: [{ id: other.id, name: 'admin' }],
      },
    }),
  );
  let fail = true;
  await page.route(list, (r) => {
    const params = new URL(r.request().url()).searchParams;
    if (!params.has('report_id')) return r.fulfill({ json: { items: [], total: 0 } });
    expect(params.get('report_id')).toBe(run.report_id);
    if (!params.has('actor_id')) return r.fulfill({ json: { items: [full], total: 1 } });
    expect(params.get('actor_id')).toBe(other.id);
    expect(params.get('offset')).toBe('0');
    if (fail) return r.fulfill({ status: 500, json: { error: 'internal' } });
    return r.fulfill({ json: { items: [], total: 0 } });
  });
  await page.goto('/runs');
  await page.getByRole('button', { name: 'Фильтры' }).click();
  await selectReport(page);
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(page.getByText('Всего: 1')).toBeVisible();
  await page.getByLabel('Авторы', { exact: true }).fill('admin');
  await page.getByRole('option', { name: 'admin' }).click();
  const toggle = page.getByRole('button', { name: /Фильтры/ });
  await toggle.click();
  const applied = page.getByRole('status', { name: 'Применённые фильтры' });
  const dirty = page.getByText('Есть неприменённые изменения');
  await expect(dirty).toBeVisible();
  await expect(toggle).toHaveText(/Фильтры \(1\)/);
  const rechecked = page.waitForResponse(list);
  await page.evaluate(() => window.dispatchEvent(new Event('focus')));
  await rechecked;
  await expect(dirty).toBeVisible();
  const refresh = page.waitForRequest(list);
  await page.getByRole('button', { name: 'Обновить список' }).click();
  expect(new URL((await refresh).url()).searchParams.has('actor_id')).toBe(false);
  await expect(applied).toContainText(run.report_title);
  await expect(applied).not.toContainText('admin');
  await toggle.click();
  await page.getByRole('button', { name: 'Применить' }).click();
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.getByRole('link', { name: run.report_title })).toBeVisible();
  await expect(page.getByText('Всего: 1')).toBeVisible();
  await expect(dirty).toBeVisible();
  await expect(applied).not.toContainText('admin');
  fail = false;
  await page.getByRole('button', { name: 'Повторить', exact: true }).click();
  await expect(page.getByText('Всего: 0')).toBeVisible();
  await expect(applied).toContainText('admin');
  await expect(dirty).toBeHidden();
  await expect(toggle).toHaveText(/Фильтры \(2\)/);
  await expect(page).toHaveURL(/\/runs$/);
});

test('@G07 № 073 поздний ответ не подменяет новый отбор и итог', async ({ page }) => {
  let pending: import('@playwright/test').Route | undefined;
  await page.route(list, (r) => {
    const params = new URL(r.request().url()).searchParams;
    const state = params.get('state');
    if (state) expect(params.get('offset')).toBe('0');
    if (state === 'failed') {
      pending = r;
      return;
    }
    return r.fulfill({ json: state ? { items: [], total: 0 } : { items: [run], total: 51 } });
  });
  await page.goto('/runs');
  await page.getByRole('button', { name: 'Далее' }).click();
  await expect(page.getByText(/Страница 2 из 2/)).toBeVisible();
  const field = page.getByRole('combobox', { name: 'Состояние', exact: true });
  const apply = page.getByRole('button', { name: 'Применить' });
  await field.selectOption('failed');
  await apply.click();
  await expect.poll(() => !!pending).toBe(true);
  await expect(page.getByText('Обновляем список…')).toBeVisible();
  await expect(page.getByText('Всего: 51')).toBeVisible();
  await expect(page.getByText(/Страница 2 из 2/)).toBeVisible();
  await field.selectOption('queued');
  await apply.click();
  await expect(page.getByText('Всего: 0')).toBeVisible();
  await pending!.fulfill({ json: { items: [{ ...run, state: 'failed' }], total: 1 } });
  await expect(page.getByRole('status', { name: 'Применённые фильтры' })).toContainText(
    'В очереди',
  );
  await expect(page.getByText('Всего: 0')).toBeVisible();
});

test('@G07 № 073 сбой обновления сохраняет подпись только до отзыва доступа', async ({ page }) => {
  let status = 200;
  let visible = true;
  await page.route(list, (r) =>
    r.fulfill({
      status,
      json: status === 200 ? { items: [run], total: 1 } : { error: 'unavailable' },
    }),
  );
  await page.route('**/api/v1/runs/filter-options', (r) =>
    r.fulfill({
      status: visible ? status : 200,
      json: { reports: visible ? [{ id: run.report_id, name: run.report_title }] : [], actors: [] },
    }),
  );
  await page.goto('/runs');
  await page.getByLabel('Отчёты', { exact: true }).click();
  await page.getByRole('option', { name: run.report_title }).click();
  const response = page.waitForResponse((r) => r.url().includes('report_id='));
  await page.getByRole('button', { name: 'Применить' }).click();
  await response;
  const summary = page.getByRole('status', { name: 'Применённые фильтры' });
  await expect(summary).toContainText(run.report_title);
  status = 503;
  const refresh = page.getByRole('button', { name: 'Обновить список' });
  await refresh.click();
  await expect(page.getByRole('alert')).toHaveCount(2);
  await expect(summary).toContainText(run.report_title);
  await expect(page.getByRole('link', { name: run.report_title })).toBeVisible();
  visible = false;
  await refresh.click();
  await expect(page.getByRole('button', { name: 'Убрать Недоступно' })).toBeVisible();
  await expect(page.locator('main')).not.toContainText(run.report_title);
  await expect(page.getByText('Всего: 1')).toHaveCount(0);
});

test('@C02 № 118, 119 две пробы Shift за минуту и старая проба без цели', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  const items = ['stage', 'output', undefined].map((preview_node, i) => ({
    ...full,
    id: [run.id, csv.id, other.id][i],
    report_title: 'Shift',
    type: 'preview',
    mode: 'preview',
    preview_node,
    actor_name: me.display_name,
    created_at: '2026-12-01T10:00:1' + i + 'Z',
    error: null,
  }));
  await page.route(list, (r) => r.fulfill({ json: { items, total: items.length } }));
  await page.route(detail, (r) => r.fulfill({ json: { ...items[0], deliveries: [] } }));
  await page.goto('/runs');
  const rows = page.getByRole('list', { name: 'Список запусков' }).getByRole('listitem');
  await expect(rows).toHaveCount(3);
  for (const [i, item] of items.entries()) {
    const row = rows.nth(i);
    const context = '10:00:1' + i;
    await expect(row.locator('time')).toContainText(context);
    await expect(row.getByRole('link')).toHaveAccessibleName(
      new RegExp('Shift.*' + context + '.*Предпросмотр.*' + (item.preview_node ?? '')),
    );
    expect((await row.innerText()).match(/Предпросмотр/g)).toHaveLength(1);
    if (item.preview_node)
      await expect(row.getByText(item.preview_node, { exact: false })).toBeVisible();
    else await expect(row).not.toContainText(/stage|output/);
  }
  const first = rows.first();
  const width = await first.evaluate((e) => e.clientWidth);
  await first.locator('summary').click();
  await expect(first.getByText(me.display_name, { exact: false })).toBeVisible();
  expect(await first.evaluate((e) => e.clientWidth)).toBe(width);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  await first.getByRole('link').click();
  await expect(page.locator('main')).toContainText('10:00:10');
  await expect(page.locator('main')).toContainText('stage');
  await expect(page.locator('main')).toContainText(me.display_name);
});

test('@C02 № 074 доступ к файлам и срок хранения', async ({ page }) => {
  await page.route('**/api/v1/auth/me', (r) => r.fulfill({ json: { ...me, role: 'editor' } }));
  for (const [actor_id, artifacts_expired, message] of [
    [other.id, false, 'только автору'],
    [me.id, false, 'Нет доступных файлов'],
    [me.id, true, 'Срок хранения файлов истёк'],
  ] as const) {
    await page.route(detail, (r) =>
      r.fulfill({ json: { ...full, actor_id, artifacts_expired, deliveries: [] } }),
    );
    await page.goto(path);
    await expect(page.locator('main')).toContainText(message);
    await expect(page.getByRole('button', { name: /Скачать/ })).toHaveCount(0);
  }
});

test.describe('Хронология', () => {
  test.use({ timezoneId: 'Europe/Moscow' });
  test('@UX19.04 короткий запуск разделяет ожидание и выполнение', async ({ page }) => {
    await page.route(detail, (r) =>
      r.fulfill({
        json: {
          ...run,
          created_at: '2026-12-01T21:00:51.100Z',
          started_at: '2026-12-01T21:00:51.125Z',
          finished_at: '2026-12-01T21:00:51.172Z',
        },
      }),
    );
    await page.goto(path);
    const fields = page.locator('main dl').first();
    await expect(fields).toContainText(
      /Создан.*02\.12\.2026, 00:00:51,100 GMT\+3.*Начат.*02\.12\.2026, 00:00:51,125 GMT.*Завершён.*02\.12\.2026, 00:00:51,172 GMT/,
    );
    await expect(fields).toContainText('Ожидание в очереди25 мс');
    await expect(fields).toContainText('Выполнение47 мс');
  });
});
